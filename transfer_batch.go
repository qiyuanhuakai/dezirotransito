package main

import (
	"context"
	"errors"
	"fmt"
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

// One budget for every selected file and every directory walker in the job.
type transferBatch struct {
	chunkFiles, zeroTailFiles         atomic.Int64
	parent                            string
	smart                             bool
	primed                            bool
	roots, ceiling, limit, largeLimit int
	mu                                sync.Mutex
	active, large, peak               int
	changed                           chan struct{}
	window                            time.Time
	completions                       int
	lastRate                          float64
	publishMu                         sync.Mutex
	stageOnce                         sync.Once
	stage                             string
	stageErr                          error
	robo                              *roboScheduler
	copyEntry                         func(context.Context, string, string, bool, int64) error
	copySibling                       func(context.Context, string, string, string, int64) (string, string, error)
	rename                            func(string, string) error
}

func newTransferBatch(parent, engine string) *transferBatch {
	ceiling := min(32, max(8, 2*runtime.GOMAXPROCS(0)))
	if strings.HasPrefix(filepath.VolumeName(parent), `\\`) && !strings.HasPrefix(parent, `\\?\`) || strings.HasPrefix(parent, `\\?\UNC\`) {
		ceiling = 64
	}
	b := &transferBatch{parent: parent, smart: engine != "native", roots: ceiling, ceiling: ceiling, limit: 8, largeLimit: 2, rename: publishCopy}
	if ceiling <= 32 {
		b.roots = min(12, ceiling)
	}
	b.copyEntry = b.copyIndependentEntry
	b.copySibling = b.copyLoose
	if engine == "native" {
		b.copyEntry = func(ctx context.Context, src, dst string, dir bool, _ int64) error {
			return copyNativeFile(ctx, src, dst, dir)
		}
		b.copySibling = nil
		b.roots, b.ceiling, b.limit, b.largeLimit = 1, 4, 4, 4
	}
	if engine == "robocopy" {
		b.robo = newRoboScheduler(b.ceiling)
		b.copySibling = nil
		b.ceiling, b.limit, b.largeLimit = 2, 2, 2
	}
	return b
}
func (b *transferBatch) peakWorkers() int { b.mu.Lock(); defer b.mu.Unlock(); return b.peak }

func (b *transferBatch) close() {
	if b.stage != "" {
		os.RemoveAll(b.stage)
	}
}

func (b *transferBatch) acquire(ctx context.Context, size int64) (func(), error) {
	large := size >= 32<<20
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
		if b.active >= b.limit && b.window.IsZero() {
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
func (b *transferBatch) primeDirectory() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.smart || b.primed || b.ceiling > 32 {
		return
	}
	b.primed = true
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
	if !large && !b.window.IsZero() && b.ceiling > 4 {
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

func (b *transferBatch) transfer(ctx context.Context, item transferItem, n int, conflict string, move bool) transferItem {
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
		return "", "", fmt.Errorf("请选择卷内的文件或目录")
	}
	info, err := os.Lstat(source)
	if err != nil {
		return "", "", err
	}
	if !copyable(info, source) {
		return "", "", fmt.Errorf("不支持传输此链接或特殊文件：%s", source)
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
				return "", "", fmt.Errorf("目标位于源目录内")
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
		dest, skip, err := collisionPath(b.parent, name, info.IsDir(), conflict)
		if err != nil {
			return "", "", err
		}
		if skip {
			return dest, "skipped", nil
		}
	}
	if b.copySibling != nil && !move && !info.IsDir() {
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
	dest, status, err := b.publish(ctx, stage, name, conflict, info.IsDir(), publishCopy)
	if err != nil || status == "skipped" {
		return dest, status, err
	}
	if move {
		if err := b.cleanMovedTree(ctx, source, dest, manifest); err != nil {
			return dest, "retained", fmt.Errorf("目标已发布，源未完全清理：%w", err)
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
		return b.copyEntry(ctx, source, dest, false, root.Size())
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var workers sync.WaitGroup
	type dirTime struct {
		path  string
		mtime time.Time
	}
	var dirs []dirTime
	smallFiles := 0
	visit := func(path, rel string, info os.FileInfo) error {
		if err := ctx.Err(); err != nil {
			return context.Cause(ctx)
		}
		target := filepath.Join(dest, rel)
		if manifest != nil {
			id, err := sourceIdentity(path)
			if err != nil {
				return err
			}
			manifest[rel] = id
		}
		if info.IsDir() {
			release, err := b.acquire(ctx, 0)
			if err != nil {
				return err
			}
			err = b.copyEntry(ctx, path, target, true, 0)
			release()
			if err != nil {
				return err
			}
			dirs = append(dirs, dirTime{target, info.ModTime()})
			return nil
		}
		if smallFiles < 16 && info.Size() <= 256<<10 {
			smallFiles++
			if smallFiles == 16 {
				b.primeDirectory()
			}
		}
		progress.include(info.Size())
		release, err := b.acquire(ctx, info.Size())
		if err != nil {
			return err
		}
		workers.Go(func() {
			defer release()
			if err := b.copyEntry(ctx, path, target, false, info.Size()); err != nil {
				cancel(err)
			}
		})
		return nil
	}
	err := filepath.WalkDir(source, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !copyable(info, path) {
			return fmt.Errorf("不支持传输此链接或特殊文件：%s", path)
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		return visit(path, rel, info)
	})
	progress.endEnumeration()
	if err != nil {
		cancel(err)
	}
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

func (b *transferBatch) publish(ctx context.Context, from, name, conflict string, directory bool, rename func(string, string) error) (string, string, error) {
	b.publishMu.Lock()
	defer b.publishMu.Unlock()
	dest := filepath.Join(b.parent, name)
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
		dest, skipped, err = collisionPath(b.parent, name, directory, conflict)
		if err != nil {
			return "", "", err
		}
		if skipped {
			return dest, "skipped", nil
		}
	}
}
