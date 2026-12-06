package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
)

var roboProcessIO = kernel32.NewProc("GetProcessIoCounters")

var roboHasSparseSwitch = sync.OnceValue(func() bool {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(system, "robocopy.exe"), "/?")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	// Help can include a nonzero exit code even when it printed the switch list.
	help, _ := cmd.CombinedOutput()
	return bytes.Contains(bytes.ToUpper(help), []byte("/SPARSE"))
})

func sparseSource(info os.FileInfo) bool {
	attrs, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && attrs.FileAttributes&windows.FILE_ATTRIBUTE_SPARSE_FILE != 0
}

type roboScheduler struct {
	storage                                func() seekProfile
	observeProcess                         func(started bool, threads int) // Optional benchmark observer, set before dispatch.
	overrideThreads                        func(files int, size int64) int // Set only by benchmark controls.
	cpuBudget, processes, concurrentGroups int
	groups                                 map[string]*roboGroup
}

type roboGroup struct {
	once        sync.Once
	source, out string
	names       []string
	retry       map[string]*roboGroup
	argSize     int
	sparse      bool
	bytes       int64
	err         error
}

func newRoboScheduler(cpus int) *roboScheduler {
	// Independent children can overlap process startup and filesystem waits even on a small CPU set.
	processes := min(4, max(1, cpus*2))
	return &roboScheduler{cpuBudget: min(32, max(2, cpus*2)), processes: processes, concurrentGroups: processes, groups: make(map[string]*roboGroup)}
}

// Plan only distinct loose selections. Equal destination names keep their original order.
func (r *roboScheduler) plan(ctx context.Context, items []transferItem, groups [][]int, dest, conflict string) [][]int {
	var leaders, followers [][]int
	firstLarge, firstSmall := -1, -1
	type batchKey struct {
		parent string
		large  bool
	}
	current := make(map[batchKey]*roboGroup)
	batchFiles := 256
	if len(groups) >= 128 && r.storage != nil && r.storage() == seekFast {
		// Let more than one process work on a wide single-directory selection.
		batchFiles = 96
	}
	for _, indices := range groups {
		if ctx.Err() != nil {
			return groups
		}
		leaders = append(leaders, indices)
		if len(indices) != 1 {
			continue
		}
		path := filepath.Clean(items[indices[0]].Source)
		if !filepath.IsAbs(path) {
			continue
		}
		info, err := os.Lstat(path)
		if err != nil || info.IsDir() || !copyable(info, path) {
			continue
		}
		parent, name := filepath.Dir(path), filepath.Base(path)
		if conflict == "skip" {
			if _, err := os.Lstat(filepath.Join(dest, name)); !errors.Is(err, fs.ErrNotExist) {
				continue
			}
		}
		key := batchKey{parent, len(groups) >= 8 && info.Size() >= largeTransferSize}
		g := current[key]
		// Leave room below CreateProcessW's UTF-16 command-line limit for paths and switches.
		if g == nil || g.argSize+len(name)+3 > 16000 || len(g.names) >= batchFiles {
			g = &roboGroup{source: parent}
			if key.large && firstLarge < 0 {
				firstLarge = len(leaders) - 1
			} else if !key.large && firstSmall < 0 {
				firstSmall = len(leaders) - 1
			}
			current[key] = g
		} else {
			leaders = leaders[:len(leaders)-1]
			followers = append(followers, indices)
		}
		g.names = append(g.names, name)
		g.argSize += len(name) + 3
		g.bytes += info.Size()
		g.sparse = g.sparse || sparseSource(info)
		r.groups[path] = g
	}
	// Admit independent batches before workers start waiting on the same process.
	r.concurrentGroups = min(r.processes, max(1, len(leaders)))
	if firstLarge >= 0 && firstSmall >= 0 && r.concurrentGroups > 1 {
		// Give both sizes a process before workers start waiting on a batch.
		late := max(firstLarge, firstSmall)
		if late >= r.concurrentGroups {
			group := leaders[late]
			copy(leaders[2:late+1], leaders[1:late])
			leaders[1] = group
		}
	}
	return append(leaders, followers...)
}

func (r *roboScheduler) threads(files int, size int64) int {
	if r.overrideThreads != nil {
		return r.overrideThreads(files, size)
	}
	if files < 2 {
		return 1
	}
	limit := max(4, r.cpuBudget/r.concurrentGroups)
	if size/int64(files) >= 8<<20 {
		streams := 4
		if files >= 8 && (r.concurrentGroups > 1 || size/int64(files) >= 64<<20) && r.storage != nil && r.storage() == seekFast {
			streams = 8
		}
		limit = min(limit, streams)
	}
	return min(limit, files)
}

func (r *roboScheduler) stageItem(ctx context.Context, b *transferBatch, source, stage string, info os.FileInfo, manifest map[string]fileIdentity) (string, error) {
	if info.IsDir() {
		return stage, r.tree(ctx, b, source, stage, manifest)
	}
	progress := progressFrom(ctx)
	progress.include(info.Size())
	progress.endEnumeration()
	if manifest != nil {
		id, err := sourceIdentity(source)
		if err != nil {
			return "", err
		}
		manifest["."] = id
	}
	g := r.groups[source]
	for g != nil && len(g.names) > 1 {
		g.once.Do(func() { g.run(ctx, b, r) })
		if g.err == nil {
			out := filepath.Join(g.out, filepath.Base(source))
			if err := checkRoboEntry(out, info); err == nil {
				progress.add(info.Size())
				return out, nil
			}
		}
		// A failed member must not prevent independent selections from finishing.
		if err := ctx.Err(); err != nil {
			return "", err
		}
		g = g.retry[filepath.Base(source)]
	}
	single := roboGroup{source: filepath.Dir(source), names: []string{filepath.Base(source)}, bytes: info.Size(), sparse: sparseSource(info)}
	single.run(ctx, b, r)
	if single.err != nil {
		return "", single.err
	}
	out := filepath.Join(single.out, single.names[0])
	if err := checkRoboEntry(out, info); err != nil {
		return "", err
	}
	progress.completeData()
	return out, nil
}

func (g *roboGroup) run(ctx context.Context, b *transferBatch, r *roboScheduler) {
	g.out, g.err = os.MkdirTemp(b.stage, "files-")
	if g.err == nil {
		g.err = r.run(ctx, b, g.source, g.out, g.names, len(g.names), g.bytes, g.sparse)
	}
	// Exit bit 8 means a member failed to copy. Isolate failures in small-file
	// batches without starting a process per healthy file or trusting partial data.
	var exit *exec.ExitError
	if len(g.names) >= 8 && g.bytes <= 8<<20 && errors.As(g.err, &exit) && exit.ExitCode() >= 8 && exit.ExitCode() < 16 {
		g.retry = make(map[string]*roboGroup, len(g.names))
		mid := len(g.names) / 2
		for _, names := range [][]string{g.names[:mid], g.names[mid:]} {
			child := &roboGroup{source: g.source, names: names, bytes: g.bytes, sparse: g.sparse}
			for _, name := range names {
				g.retry[name] = child
			}
		}
	}
}

func checkRoboEntry(path string, want os.FileInfo) error {
	got, err := os.Lstat(path)
	if err != nil {
		return err
	}
	return checkRoboInfo(path, got, want)
}
func checkRoboInfo(path string, got, want os.FileInfo) error {
	if !copyable(got, path) || want.IsDir() != got.IsDir() || (!want.IsDir() && want.Size() != got.Size()) {
		return fmt.Errorf(tr("Robocopy 目标与源的类型或大小不同：%s"), path)
	}
	return nil
}

func (r *roboScheduler) tree(ctx context.Context, b *transferBatch, source, stage string, manifest map[string]fileIdentity) error {
	progress := progressFrom(ctx)
	expected := make(map[string]os.FileInfo)
	var size int64
	var files int
	var sparse bool
	err := filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !copyable(info, path) {
			return fmt.Errorf(tr("不支持传输此链接或特殊文件：%s"), path)
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		expected[rel] = info
		if manifest != nil {
			id, err := sourceIdentity(path)
			if err != nil {
				return err
			}
			manifest[rel] = id
		}
		if !info.IsDir() {
			files++
			sparse = sparse || sparseSource(info)
			size += info.Size()
			progress.include(info.Size())
		}
		return nil
	})
	if err != nil {
		return err
	}
	progress.endEnumeration()
	if err := r.run(ctx, b, source, stage, []string{"/E"}, files, size, sparse); err != nil {
		return err
	}
	err = filepath.WalkDir(stage, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(stage, path)
		if err != nil {
			return err
		}
		want := expected[rel]
		if want == nil {
			return fmt.Errorf(tr("Robocopy 目录包含意外项目：%s"), rel)
		}
		got, err := entry.Info()
		if err != nil {
			return err
		}
		if err := checkRoboInfo(path, got, want); err != nil {
			return err
		}
		delete(expected, rel)
		return nil
	})
	if err != nil {
		return err
	}
	if len(expected) != 0 {
		return fmt.Errorf(tr("Robocopy 目标缺少 %d 项"), len(expected))
	}
	progress.completeData()
	return nil
}

func (r *roboScheduler) run(ctx context.Context, b *transferBatch, src, dst string, selection []string, files int, size int64, sparse bool) error {
	release, err := b.acquire(ctx, size)
	if err != nil {
		return err
	}
	defer release()
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	args := append([]string{src, dst}, selection...)
	threads := r.threads(files, size)
	if threads > 1 || r.overrideThreads != nil {
		args = append(args, fmt.Sprintf("/MT:%d", threads))
	}
	args = append(args, "/XJ", "/SL", "/R:0", "/W:0", "/COPY:DAT", "/DCOPY:DAT", "/NP", "/NFL", "/NDL", "/NJH", "/NJS")
	if sparse && roboHasSparseSwitch() {
		args = append(args, "/SPARSE:Y")
	}
	cmd := exec.CommandContext(ctx, filepath.Join(system, "robocopy.exe"), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		return err
	}
	if r.observeProcess != nil {
		r.observeProcess(true, threads)
	}
	// One tree or one file has an unambiguous progress owner. Batched loose files
	// credit each item when its private staging file has been validated.
	done := make(chan struct{})
	var watch sync.WaitGroup
	if p := progressFrom(ctx); p != nil && len(selection) == 1 {
		if h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(cmd.Process.Pid)); e == nil {
			watch.Go(func() {
				defer windows.CloseHandle(h)
				tick := time.NewTicker(120 * time.Millisecond)
				defer tick.Stop()
				var credited int64
				for {
					select {
					case <-done:
						return
					case <-tick.C:
						var counts [6]uint64
						if ok, _, _ := roboProcessIO.Call(uintptr(h), uintptr(unsafe.Pointer(&counts[0]))); ok != 0 {
							current := min(int64(counts[4]), size)
							p.add(current - credited)
							credited = current
						}
					}
				}
			})
		}
	}
	err = cmd.Wait()
	if r.observeProcess != nil {
		r.observeProcess(false, threads)
	}
	close(done)
	watch.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() >= 0 && exit.ExitCode() < 8 {
		return nil
	}
	if err != nil {
		data := bytes.TrimSpace(output.Bytes())
		message := string(data)
		if len(data) > 0 && !utf8.Valid(data) {
			wide := make([]uint16, len(data))
			// Redirected Robocopy diagnostics use the Windows OEM code page.
			if n, e := windows.MultiByteToWideChar(1, 0, &data[0], int32(len(data)), &wide[0], int32(len(wide))); e == nil {
				message = syscall.UTF16ToString(wide[:n])
			}
		}
		return fmt.Errorf("Robocopy: %w %s", err, strings.TrimSpace(message))
	}
	return nil
}
