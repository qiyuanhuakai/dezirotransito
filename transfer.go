package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

type transferJob struct {
	Elapsed       time.Duration  `json:"elapsedNanos,omitempty"`
	ZeroTailFiles int64          `json:"zeroTailFiles,omitempty"`
	ChunkFiles    int64          `json:"chunkFiles,omitempty"`
	PeakWorkers   int            `json:"peakWorkers,omitempty"`
	Active        bool           `json:"active,omitempty"`
	Move          bool           `json:"move,omitempty"`
	BytesTotal    int64          `json:"bytesTotal,omitempty"`
	BytesDone     int64          `json:"bytesDone,omitempty"`
	Measured      bool           `json:"measured,omitempty"`
	Destination   string         `json:"destination"`
	Engine        string         `json:"engine"`
	WindowMode    string         `json:"largeFileWindow,omitempty"`
	Conflict      string         `json:"conflict"`
	Items         []transferItem `json:"items"`
}

type transferItem struct {
	Source      string `json:"source"`
	Destination string `json:"destination,omitempty"`
	Status      string `json:"status,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

func newTransferJob(paths []string, destination, engine, conflict string) transferJob {
	job := transferJob{Destination: destination, Engine: engine, Conflict: conflict}
	for _, path := range paths {
		job.Items = append(job.Items, transferItem{Source: path})
	}
	return job
}

func (j transferJob) snapshot() *transferJob {
	j.Items = slices.Clone(j.Items)
	return &j
}

func (j transferJob) counts() (completed, skipped, attention int) {
	for _, item := range j.Items {
		switch item.Status {
		case "copied", "moved":
			completed++
		case "skipped":
			skipped++
		default:
			attention++
		}
	}
	return
}

func (i transferItem) finished() bool {
	switch i.Status {
	case "copied", "moved", "skipped", "retained", "interrupted":
		return true
	}
	return false
}
func (j transferJob) retryable() bool {
	return slices.ContainsFunc(j.Items, func(i transferItem) bool { return !i.finished() })
}

func (j transferJob) run(ctx context.Context, update func(*transferJob)) {
	j.runWithBatch(ctx, update, newTransferBatch)
}

func (j transferJob) runWithBatch(ctx context.Context, update func(*transferJob), makeBatch func(string, string) *transferBatch) {
	started, prior := time.Now(), j.Elapsed
	// Zero is reserved for legacy history. An immediate failure can finish
	// within a single Windows clock tick.
	elapsed := func() time.Duration { return prior + max(time.Nanosecond, time.Since(started)) }
	meter := meterFrom(ctx)
	parent, err := canonicalDirectory(j.Destination)
	if err != nil {
		for n := range j.Items {
			if !j.Items[n].finished() {
				j.Items[n].Status, j.Items[n].Detail = "failed", err.Error()
			}
		}
		j.Active = false
		j.Elapsed = elapsed()
		update(j.snapshot())
		return
	}
	batch := makeBatch(parent, j.Engine)
	batch.windowMode = j.WindowMode

	// Keep identical target names in input order, even with the skip policy.
	var groups [][]int
	names := map[string]int{}
	selected := map[string]bool{}
	if j.Move {
		for _, i := range j.Items {
			selected[pathKey(i.Source)] = true
		}
	}
	seen := make(map[string]bool)
	for n, i := range j.Items {
		if i.finished() {
			continue
		}
		if j.Move {
			key := pathKey(i.Source)
			if seen[key] {
				j.Items[n].Status, j.Items[n].Detail = "skipped", "重复选择"
				continue
			}
			seen[key] = true
			if hasSelectedParent(i.Source, selected) {
				j.Items[n].Status, j.Items[n].Detail = "skipped", "已选择其父目录"
				continue
			}
		}
		name := pathKey(filepath.Base(i.Source))
		g, ok := names[name]
		if !ok {
			g = len(groups)
			names[name] = g
			groups = append(groups, nil)
		}
		groups[g] = append(groups[g], n)
	}
	batch.multipleRoots = len(groups) > 1
	if batch.native && len(groups) > 1 {
		batch.prepareNative()
	} else if !batch.native && batch.robo == nil && len(groups) > 1 && batch.tuneStorage(len(groups) >= 24 && !j.Move) {
		batch.roots = min(16, batch.ceiling, len(groups))
		batch.limit = batch.roots
	}
	if !j.Move && batch.robo == nil && len(groups) > batch.roots && batch.storage() == seekFast {
		kind := prioritizeMixedRoots(ctx, j.Items, groups, min(4, batch.largeLimit))
		if batch.native && kind == tinyRoots && len(groups) >= 64 {
			batch.roots = min(batch.ceiling, len(groups))
		} else if batch.native && kind == largeRoots {
			batch.largeLimit = min(batch.roots, batch.largeLimit*2)
		} else if !batch.native && kind == mixedRoots && len(groups) >= 24 {
			batch.roots = min(32, batch.ceiling, len(groups))
			batch.limit = batch.roots
			batch.largeLimit = min(6, batch.largeLimit)
		}
	}
	if batch.robo != nil && !j.Move {
		groups = batch.robo.plan(ctx, j.Items, groups, parent, j.Conflict)
	}
	if meter != nil {
		count := 0
		for _, group := range groups {
			count += len(group)
		}
		meter.start(count)
	}
	tasks := make(chan []int)
	type event struct {
		index int
		item  transferItem
	}
	events := make(chan event, 2*min(batch.roots, len(groups)))
	// Workers only read this snapshot. The coordinator owns all visible job state.
	input := slices.Clone(j.Items)
	var workers sync.WaitGroup
	for range min(len(groups), batch.roots) {
		workers.Go(func() {
			for group := range tasks {
				for _, n := range group {
					if ctx.Err() != nil {
						return
					}
					item := input[n]
					item.Status, item.Detail = "copying", ""
					events <- event{n, item}
					itemCtx := ctx
					var progress *itemProgress
					if meter != nil {
						progress = &itemProgress{meter: meter}
						itemCtx = context.WithValue(ctx, itemProgressKey{}, progress)
					}
					item = batch.transfer(itemCtx, item, n, j.Conflict, j.Move)
					if progress != nil {
						progress.endEnumeration()
						progress.finish(item.Status)
					}
					events <- event{n, item}
				}
			}
		})
	}
	go func() {
		defer close(tasks)
		for _, group := range groups {
			select {
			case tasks <- group:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() { workers.Wait(); close(events) }()
	report := func() {
		j.Elapsed = elapsed()
		j.PeakWorkers = batch.peakWorkers()
		j.ChunkFiles = batch.chunkFiles.Load()
		j.ZeroTailFiles = batch.zeroTailFiles.Load()
		if meter != nil {
			p := meter.sample(time.Now())
			j.BytesTotal, j.BytesDone, j.Measured = p.Total, p.Done, p.Ready
		}
		update(j.snapshot())
	}
	var last time.Time
	for e := range events {
		j.Items[e.index] = e.item
		if time.Since(last) >= 150*time.Millisecond {
			report()
			last = time.Now()
		}
	}
	batch.close()
	j.Active = false
	report()
}

type rootWorkload uint8

const (
	otherRoots rootWorkload = iota
	tinyRoots
	largeRoots
	mixedRoots
)

// Limit speculative metadata reads to the first window. Start both size classes
// promptly while keeping groups of colliding destination names intact.
func prioritizeMixedRoots(ctx context.Context, items []transferItem, groups [][]int, largeLimit int) rootWorkload {
	tiny, large := true, true
	initial := groups[:min(96, len(groups))]
	var admitted, short, deferred [][]int
	for _, group := range initial {
		if ctx.Err() != nil {
			return otherRoots
		}
		path := items[group[0]].Source
		// A remote source could add a round trip per hint before any copy starts.
		if strings.HasPrefix(filepath.VolumeName(path), `\\`) {
			return otherRoots
		}
		info, err := os.Lstat(path)
		large = large && err == nil && info.Mode().IsRegular() && info.Size() >= largeTransferSize
		tiny = tiny && err == nil && info.Mode().IsRegular() && info.Size() <= 256<<10
		if err != nil || info.IsDir() || info.Size() < largeTransferSize {
			short = append(short, group)
		} else if len(admitted) < largeLimit {
			admitted = append(admitted, group)
		} else {
			deferred = append(deferred, group)
		}
	}
	if len(short) != 0 && len(admitted) != 0 {
		n := copy(initial, admitted)
		// Keep feeding large streams as the first ones finish, even when
		// dozens of short files are still queued for publication.
		burst := max(4, len(short)/(len(deferred)+1))
		for len(deferred) > 0 && len(short) > 0 {
			take := min(burst, len(short))
			n += copy(initial[n:], short[:take])
			short = short[take:]
			initial[n] = deferred[0]
			n++
			deferred = deferred[1:]
		}
		n += copy(initial[n:], short)
		copy(initial[n:], deferred)
		return mixedRoots
	}
	if tiny {
		return tinyRoots
	}
	if large {
		return largeRoots
	}
	return otherRoots
}

func hasSelectedParent(path string, selected map[string]bool) bool {
	for p := filepath.Dir(path); p != path; p = filepath.Dir(p) {
		if selected[pathKey(p)] {
			return true
		}
		path = p
	}
	return false
}

func canonicalDirectory(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("请选择实际的文件系统目录")
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("目标需要是目录")
	}
	return canonical, nil
}

func collisionPath(ctx context.Context, parent, name string, directory bool, conflict string) (string, bool, error) {
	extension := filepath.Ext(name)
	if directory || extension == name {
		extension = ""
	}
	base := strings.TrimSuffix(name, extension)
	leaf := name
	var known map[string]bool
	for number := 2; ; number++ {
		if err := ctx.Err(); err != nil {
			return "", false, err
		}
		dest := filepath.Join(parent, leaf)
		if !known[leaf] {
			_, err := os.Lstat(dest)
			if errors.Is(err, fs.ErrNotExist) {
				return dest, false, nil
			}
			if err != nil {
				return "", false, err
			}
			if conflict == "skip" {
				return dest, true, nil
			}
		}
		if number == 18 {
			known = collisionNames(ctx, parent, base+" (", ")"+extension)
		}
		leaf = fmt.Sprintf("%s (%d)%s", base, number, extension)
	}
}

// Replace long runs of failed path lookups with a bounded directory read.
// Exact names are hints. Always probe a missing candidate, including on a
// case-insensitive filesystem or when listing the directory is disallowed.
func collisionNames(ctx context.Context, parent, prefix, suffix string) map[string]bool {
	dir, err := os.Open(parent)
	if err != nil {
		return nil
	}
	defer dir.Close()
	names := make(map[string]bool)
	for read := 0; read < 4096 && ctx.Err() == nil; {
		batch, err := dir.Readdirnames(128)
		for _, name := range batch {
			if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, suffix) {
				names[name] = true
			}
		}
		read += len(batch)
		if err != nil || len(batch) == 0 {
			break
		}
	}
	return names
}
