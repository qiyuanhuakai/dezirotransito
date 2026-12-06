package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const largeTransferSize = 32 << 20

type seekProfile uint8

const (
	seekUnknown seekProfile = iota
	seekRotational
	seekFast
	seekRemote
)

// One budget for every selected file and every directory walker in the job.
type transferBatch struct {
	independentIO, adaptiveIOCP          bool
	chunkFiles, zeroTailFiles, iocpFiles atomic.Int64
	parent                               string
	primed, remote, native               bool
	multipleRoots                        bool
	wideStream                           atomic.Bool
	windowMode                           string
	storage                              func() seekProfile
	roots, ceiling, limit, largeLimit    int
	mu                                   sync.Mutex
	active, large, peak                  int
	changed                              chan struct{}
	window                               time.Time
	completions                          int
	lastRate                             float64
	publishMu                            sync.RWMutex
	nameTurns                            map[int]nameTurn
	nativeOnce, stageOnce                sync.Once
	stage                                string
	stageErr                             error
	robo                                 *roboScheduler
	copyEntry                            func(context.Context, string, string, os.FileInfo) error
	copySibling                          func(context.Context, string, string, string, int64) (string, string, error)
	rename                               func(string, string) error
}

// An absent or unknown setting uses the established four-request queue.
func windowRequests(mode string) uint32 {
	switch mode {
	case "256":
		return 16
	case "512":
		return 32
	case "1024", "adaptive":
		return 64
	}
	return 0
}

func newTransferBatch(parent, engine string) *transferBatch {
	ceiling := min(32, max(8, 2*runtime.GOMAXPROCS(0)))
	remote := strings.HasPrefix(filepath.VolumeName(parent), `\\`) && !strings.HasPrefix(parent, `\\?\`) || strings.HasPrefix(parent, `\\?\UNC\`)
	storage := sync.OnceValue(func() seekProfile {
		if remote {
			return seekRemote
		}
		return volumeSeekProfile(parent)
	})
	if remote {
		ceiling = 64
	}
	b := &transferBatch{parent: parent, remote: remote, storage: storage, roots: ceiling, ceiling: ceiling, limit: 8, largeLimit: 2, rename: publishCopy}
	if !remote {
		b.roots = min(12, ceiling)
	}
	b.copyEntry = func(ctx context.Context, src, dst string, info os.FileInfo) error {
		return b.copyIndependentEntry(ctx, src, dst, info.IsDir(), info.Size())
	}
	b.copySibling = b.copyLoose
	if engine == "native" {
		b.native = true
		// A top-level loose file also has its own final rename. A directory
		// publishes once and can feed a wider set of system copy calls.
		b.roots = min(8, max(2, min(runtime.NumCPU(), runtime.GOMAXPROCS(0))))
		b.ceiling, b.limit, b.largeLimit = 1, 1, 1
		b.copyEntry = copyNativeEntry
		b.copySibling = nil
	}
	if engine == "robocopy" {
		b.robo = newRoboScheduler(min(runtime.GOMAXPROCS(0), runtime.NumCPU()))
		b.robo.storage = storage
		b.copySibling = nil
		n := b.robo.processes
		b.ceiling, b.limit, b.largeLimit = n, n, n
	}
	return b
}

// CopyFile2 owns each complete file. Its admission policy is fixed for a job
// once a second independent input (or a directory) makes concurrency possible.
func (b *transferBatch) prepareNative() {
	b.nativeOnce.Do(func() {
		cpus := min(runtime.NumCPU(), runtime.GOMAXPROCS(0))
		width, large := min(4, cpus*2), 1
		switch b.storage() {
		case seekRemote:
			width = min(8, cpus*2)
		case seekFast:
			width, large = min(64, cpus*3), min(4, max(1, cpus/2))
		case seekRotational:
			width = 2
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		b.limit = width
		b.ceiling, b.largeLimit = b.limit, min(b.limit, large)
	})
}

func (b *transferBatch) peakWorkers() int { b.mu.Lock(); defer b.mu.Unlock(); return b.peak }

func (b *transferBatch) close() {
	if b.stage != "" {
		os.RemoveAll(b.stage)
	}
}

func (b *transferBatch) acquire(ctx context.Context, size int64) (func(), error) {
	large := size >= largeTransferSize
	for {
		b.mu.Lock()
		if err := ctx.Err(); err != nil {
			b.mu.Unlock()
			return nil, err
		}
		if b.active < b.limit && (!large || b.large < b.largeLimit) {
			b.active++
			b.peak = max(b.peak, b.active)
			if large {
				b.large++
			}
			b.mu.Unlock()
			return func() { b.release(large) }, nil
		}
		if !b.native && b.active >= b.limit && b.window.IsZero() {
			b.window = time.Now()
			b.completions = 0
		}
		if b.changed == nil {
			b.changed = make(chan struct{})
		}
		ch := b.changed
		b.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ch:
		}
	}
}

// A long queue behind one directory publish can sustain more concurrent
// creates than loose files, each of which also needs its own final rename.
// Called before dispatch or under b.mu. A single loose file needs no storage query.
func (b *transferBatch) tuneStorage(widen bool) bool {
	switch b.storage() {
	case seekRotational:
		// Several queued seeks can overwhelm a rotating destination. Existing
		// requests finish normally when a tree discovers the device mid-copy.
		b.ceiling = min(4, b.ceiling)
		b.limit = min(b.limit, b.ceiling)
		b.largeLimit = 1
		return false
	case seekUnknown, seekRemote:
		return false
	}
	b.largeLimit = min(8, max(1, runtime.GOMAXPROCS(0)/2))
	if !widen {
		return false
	}
	b.ceiling = min(64, max(8, 3*runtime.GOMAXPROCS(0)))
	return true
}

func (b *transferBatch) primeDirectory() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.primed || b.remote || b.native || b.robo != nil {
		return
	}
	b.primed = true
	if !b.tuneStorage(true) {
		return
	}
	b.limit = b.ceiling
	b.window = time.Time{}
	b.lastRate = 0
	if b.changed != nil {
		close(b.changed)
		b.changed = nil
	}
}

func (b *transferBatch) release(large bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.active--
	if large {
		b.large--
	}
	// Sample under contention. Small-file completion rate is more useful than
	// bytes/sec here, and large streams already have a separate concurrency cap.
	if !b.native && !large && !b.window.IsZero() && b.ceiling > 4 {
		b.completions++
		elapsed := time.Since(b.window)
		if elapsed >= 50*time.Millisecond && b.completions >= b.limit {
			rate := float64(b.completions) / elapsed.Seconds()
			if rate < b.lastRate*0.8 {
				b.limit = max(4, b.limit/2)
			} else if rate >= b.lastRate*0.95 {
				b.limit = min(b.ceiling, b.limit+4)
			}
			b.window = time.Time{}
			b.lastRate = rate
		}
	}
	if b.changed != nil {
		close(b.changed)
		b.changed = nil
	}
}

type fileIdentity struct {
	volume, high, low uint32
	mtime, size       int64
}

type nameTurnKey struct{}

// Stage equal-basename selections concurrently, then publish them in input
// order. A failed staging operation must also pass its predecessor's turn.
type nameTurn struct {
	previous <-chan struct{}
	done     chan struct{}
}

func (turn nameTurn) wait(ctx context.Context) error {
	if turn.previous == nil {
		return ctx.Err()
	}
	select {
	case <-turn.previous:
		return ctx.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (b *transferBatch) stageNameGroups(groups [][]int) [][]int {
	var total int
	for _, g := range groups {
		total += len(g)
	}
	if total == len(groups) {
		return groups
	}
	if b.native {
		b.prepareNative()
	}
	b.nameTurns = make(map[int]nameTurn)
	staged := make([][]int, 0, total)
	for _, g := range groups {
		if len(g) == 1 {
			staged = append(staged, g)
			continue
		}
		var previous chan struct{}
		for at, n := range g {
			done := make(chan struct{})
			b.nameTurns[n] = nameTurn{previous, done}
			staged = append(staged, g[at:at+1])
			previous = done
		}
	}
	return staged
}

func (b *transferBatch) transfer(ctx context.Context, item transferItem, n int, conflict string, move bool) transferItem {
	if turn, ok := b.nameTurns[n]; ok {
		defer func() { turn.wait(ctx); close(turn.done) }()
	}
	dest, status, err := b.entry(ctx, item.Source, n, conflict, move)
	item.Destination, item.Status = dest, status
	if err != nil {
		item.Detail = err.Error()
		if status == "" {
			item.Status = "failed"
			if errors.Is(err, context.Canceled) {
				item.Status = "canceled"
			}
		}
	}
	if status == "skipped" {
		item.Detail = "已跳过同名项目"
	}
	return item
}

func (b *transferBatch) entry(ctx context.Context, source string, n int, conflict string, move bool) (string, string, error) {
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	source = filepath.Clean(source)
	if !filepath.IsAbs(source) || filepath.Dir(source) == source {
		return "", "", fmt.Errorf("%s", tr("请选择卷内的文件或目录"))
	}
	info, err := os.Lstat(source)
	if err != nil {
		return "", "", err
	}
	if !copyable(info, source) {
		return "", "", fmt.Errorf(tr("不支持传输此链接或特殊文件：%s"), source)
	}
	if info.IsDir() || move {
		real, err := filepath.EvalSymlinks(source)
		if err != nil {
			return "", "", err
		}
		if move && pathKey(filepath.Dir(real)) == pathKey(b.parent) {
			return real, "skipped", nil
		}
		if info.IsDir() {
			rel, err := filepath.Rel(pathKey(real), pathKey(b.parent))
			if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return "", "", fmt.Errorf("%s", tr("目标位于源目录内"))
			}
		}
	}
	name := filepath.Base(source)

	if move {
		dest, status, err := b.publish(ctx, source, name, conflict, info.IsDir(), b.rename)
		if err == nil {
			if status == "" {
				status = "moved"
			}
			return dest, status, nil
		}
		if !crossDevice(err) {
			return "", "", err
		}
	}
	if conflict == "skip" {
		dest, skip, err := collisionPath(ctx, b.parent, name, info.IsDir(), conflict)
		if err != nil {
			return "", "", err
		}
		if skip {
			return dest, "skipped", nil
		}
	}
	if b.copySibling != nil && !move && !info.IsDir() {
		if turn, ok := b.nameTurns[n]; ok {
			ctx = context.WithValue(ctx, nameTurnKey{}, turn)
		}
		return b.copySibling(ctx, source, name, conflict, info.Size())
	}
	b.stageOnce.Do(func() { b.stage, b.stageErr = os.MkdirTemp(b.parent, ".dezirotransito-*") })
	if b.stageErr != nil {
		return "", "", b.stageErr
	}
	stage := filepath.Join(b.stage, strconv.Itoa(n))
	var manifest map[string]fileIdentity
	if move {
		manifest = make(map[string]fileIdentity)
	}
	if b.robo != nil {
		stage, err = b.robo.stageItem(ctx, b, source, stage, info, manifest)
	} else {
		err = b.copyTree(ctx, source, stage, info, manifest)
	}
	if err != nil {
		return "", "", err
	}
	if turn, ok := b.nameTurns[n]; ok {
		if err := turn.wait(ctx); err != nil {
			return "", "", err
		}
	}
	dest, status, err := b.publish(ctx, stage, name, conflict, info.IsDir(), publishCopy)
	if err != nil || status == "skipped" {
		return dest, status, err
	}
	if move {
		if err := b.cleanMovedTree(ctx, source, dest, manifest); err != nil {
			return dest, "retained", fmt.Errorf(tr("目标已发布，源未完全清理：%w"), err)
		}
		return dest, "moved", nil
	}
	return dest, "copied", nil
}

func (b *transferBatch) copyTree(ctx context.Context, source, dest string, root os.FileInfo, manifest map[string]fileIdentity) error {
	progress := progressFrom(ctx)
	if !root.IsDir() {
		if manifest != nil {
			id, err := sourceIdentity(source)
			if err != nil {
				return err
			}
			manifest["."] = id
		}
		progress.include(root.Size())
		progress.endEnumeration()
		release, err := b.acquire(ctx, root.Size())
		if err != nil {
			return err
		}
		defer release()
		return b.copyEntry(ctx, source, dest, root)
	}
	if b.native {
		b.prepareNative()
	} else {
		b.mu.Lock()
		b.tuneStorage(false)
		b.mu.Unlock()
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var workers sync.WaitGroup
	type dirTime struct {
		path  string
		mtime time.Time
	}
	var dirs []dirTime
	var mu sync.Mutex
	var smallFiles atomic.Int32
	var walkers sync.WaitGroup
	var walkSlots chan struct{}
	if !b.native || b.storage() == seekFast {
		walkSlots = make(chan struct{}, min(7, runtime.GOMAXPROCS(0)-1))
	}
	var walk func(path, rel string, info os.FileInfo) error
	walk = func(path, rel string, info os.FileInfo) error {
		if err := ctx.Err(); err != nil {
			return context.Cause(ctx)
		}
		if !copyable(info, path) {
			return fmt.Errorf(tr("不支持传输此链接或特殊文件：%s"), path)
		}
		target := filepath.Join(dest, rel)
		if manifest != nil {
			id, err := sourceIdentity(path)
			if err != nil {
				return err
			}
			mu.Lock()
			manifest[rel] = id
			mu.Unlock()
		}
		if !info.IsDir() {
			if !b.native && info.Size() <= 256<<10 && smallFiles.Load() < 16 && smallFiles.Add(1) == 16 {
				b.primeDirectory()
			}
			progress.include(info.Size())
			release, err := b.acquire(ctx, info.Size())
			if err != nil {
				return err
			}
			workers.Go(func() {
				defer release()
				if err := b.copyEntry(ctx, path, target, info); err != nil {
					cancel(err)
				}
			})
			return nil
		}
		release, err := b.acquire(ctx, 0)
		if err != nil {
			return err
		}
		err = b.copyEntry(ctx, path, target, info)
		release()
		if err != nil {
			return err
		}
		mu.Lock()
		dirs = append(dirs, dirTime{target, info.ModTime()})
		mu.Unlock()
		// Close the enumeration handle before descending on this walker.
		// This bounds open directory buffers even on very deep trees.
		var pending []os.FileInfo
		err = enumerateChildren(path, func(child os.FileInfo) error {
			if ctx.Err() != nil {
				return context.Cause(ctx)
			}
			name := child.Name()
			childPath, childRel := filepath.Join(path, name), filepath.Join(rel, name)
			if !child.IsDir() {
				return walk(childPath, childRel, child)
			}
			select {
			case walkSlots <- struct{}{}:
				walkers.Go(func() {
					defer func() { <-walkSlots }()
					if err := walk(childPath, childRel, child); err != nil {
						cancel(err)
					}
				})
			default:
				pending = append(pending, child)
			}
			return nil
		})
		if err != nil {
			return err
		}
		for _, child := range pending {
			if err := walk(filepath.Join(path, child.Name()), filepath.Join(rel, child.Name()), child); err != nil {
				return err
			}
		}
		return nil
	}
	err := walk(source, ".", root)
	if err != nil {
		cancel(err)
	}
	walkers.Wait()
	progress.endEnumeration()
	workers.Wait()
	if err := context.Cause(ctx); err != nil {
		return err
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Chtimes(dirs[i].path, time.Time{}, dirs[i].mtime); err != nil {
			return err
		}
	}
	return nil
}

// Stream file information in filesystem order; no full listing or name sort is
// needed to construct a private destination tree.
func enumerateChildren(path string, visit func(os.FileInfo) error) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	for {
		entries, readErr := dir.Readdir(128)
		for _, entry := range entries {
			if err := visit(entry); err != nil {
				return err
			}
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

func (b *transferBatch) publishSibling(ctx context.Context, from, name, conflict string, directory bool, rename func(string, string) error) (string, string, error) {
	dest := filepath.Join(b.parent, name)
	// No-replace rename resolves the common case atomically. Collision naming
	// still has one coordinator, including names generated by different groups.
	b.publishMu.RLock()
	err := ctx.Err()
	if err == nil {
		err = rename(from, dest)
	}
	b.publishMu.RUnlock()
	if err == nil {
		return dest, "", nil
	}
	if !errors.Is(err, fs.ErrExist) {
		if _, statErr := os.Lstat(dest); statErr != nil {
			return "", "", err
		}
	}
	return b.publish(ctx, from, name, conflict, directory, rename)
}

func (b *transferBatch) publish(ctx context.Context, from, name, conflict string, directory bool, rename func(string, string) error) (string, string, error) {
	dest := filepath.Join(b.parent, name)
	b.publishMu.Lock()
	defer b.publishMu.Unlock()
	for {
		if err := ctx.Err(); err != nil {
			return "", "", err
		}
		err := rename(from, dest)
		if err == nil {
			return dest, "", nil
		}
		if !errors.Is(err, fs.ErrExist) {
			if _, statErr := os.Lstat(dest); statErr != nil {
				return "", "", err
			}
		}
		var skipped bool
		dest, skipped, err = collisionPath(ctx, b.parent, name, directory, conflict)
		if err != nil {
			return "", "", err
		}
		if skipped {
			return dest, "skipped", nil
		}
	}
}
