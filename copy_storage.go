package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
)

type copyStorage struct {
	usage     copyUsage
	scanned   bool
	scan      *usageScan
	confirm   bool
	migrating bool
	status    string
}

type usageScan struct{ cancel context.CancelFunc }
type copyUsage struct {
	bytes       int64
	estimated   bool
	unavailable int
}

func (s *copyStorage) invalidate() {
	if s.scan != nil {
		s.scan.cancel()
		s.scan = nil
	}
	s.scanned = false
}
func (s *copyStorage) leave() { s.invalidate(); s.confirm = false }

func (a *application) storagePath() string { return storageRoot(a.statePath, a.state.CopyDirectory) }

func (r fileRecord) checkStorage(statePath string) error {
	if !filepath.IsAbs(statePath) || !r.valid() || r.Version == "" {
		return fs.ErrInvalid
	}
	if err := checkedDir(storageRoot(statePath, r.Storage)); err != nil {
		return err
	}
	return checkedDir(filepath.Dir(r.path(statePath)))
}

// Walk only the versions owned by the library. Do not count unrelated files
// in a custom directory or follow links introduced by an external editor.
func measureCopies(ctx context.Context, statePath string, records []fileRecord) copyUsage {
	var usage copyUsage
	for _, r := range records {
		if ctx.Err() != nil {
			break
		}
		if r.checkStorage(statePath) != nil {
			usage.unavailable++
			continue
		}
		err := filepath.WalkDir(r.path(statePath), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			if !archiveFileAllowed(info, path) {
				return fs.ErrInvalid
			}
			if !info.IsDir() {
				size, exact := allocatedSize(path, info)
				usage.bytes += size
				usage.estimated = usage.estimated || !exact
			}
			return nil
		})
		if err != nil {
			usage.unavailable++
		}
	}
	return usage
}

func (a *application) scanCopies(records []fileRecord) {
	s := &a.storage
	if s.scanned || s.scan != nil || s.migrating || a.shutdown == nil {
		return
	}
	if len(records) == 0 {
		s.usage = copyUsage{}
		s.scanned = true
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	scan := &usageScan{cancel}
	s.scan = scan
	statePath := a.statePath
	go func() {
		defer cancel()
		usage := measureCopies(ctx, statePath, records)
		if ctx.Err() != nil {
			return
		}
		mygo.RunOnMain(func() {
			if s.scan != scan || a.closingApp {
				return
			}
			s.scan = nil
			s.scanned = true
			s.usage = usage
			a.invalidateShelf()
		})
	}()
}

func ensureStorageDir(root string) error {
	if !filepath.IsAbs(root) || root == filepath.Dir(root) {
		return fs.ErrInvalid
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	if err := checkedDir(root); err != nil {
		return err
	}
	probe, err := os.CreateTemp(root, ".deziro-write-*")
	if err != nil {
		return err
	}
	return errors.Join(probe.Close(), os.Remove(probe.Name()))
}

// Directory choice is independent of the placement of previously saved data.
// Store it with the library so resetting visual preferences cannot lose it.
func (a *application) setCopyDirectory(dir string) error {
	if a.copyCancel != nil || a.statePath == "" {
		return fs.ErrInvalid
	}
	root := storageRoot(a.statePath, dir)
	if pathKey(root) == pathKey(a.storagePath()) {
		return nil
	}
	if pathKey(root) == pathKey(copyRoot(a.statePath)) {
		dir = ""
	} else {
		dir = root
	}
	for _, r := range a.state.Records {
		if r.Version != "" && underPath(filepath.Dir(r.path(a.statePath)), root) {
			return errors.New(tr("副本目录与来源重叠"))
		}
	}
	if err := ensureStorageDir(root); err != nil {
		return err
	}
	old := a.state.CopyDirectory
	a.state.CopyDirectory = dir
	if err := a.commitCopies(); err != nil {
		a.state.CopyDirectory = old
		return err
	}
	a.storage.status = ""
	a.storage.invalidate()
	return nil
}

func copyDigest(ctx context.Context, path string) ([sha256.Size]byte, error) {
	var digest [sha256.Size]byte
	f, err := os.Open(path)
	if err != nil {
		return digest, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, probeReader{ctx, f}); err == nil {
		h.Sum(digest[:0])
	}
	return digest, err
}

// Check the copied bytes against the saved version, never the live original.
func verifyMigration(ctx context.Context, from, to string) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		dest := filepath.Join(to, rel)
		src, err := d.Info()
		if err != nil {
			return err
		}
		dst, err := os.Lstat(dest)
		if err != nil {
			return err
		}
		if !archiveFileAllowed(src, path) || !archiveFileAllowed(dst, dest) || src.IsDir() != dst.IsDir() {
			return sourceChanged(path)
		}
		if src.IsDir() {
			return nil
		}
		if src.Size() != dst.Size() {
			return sourceChanged(path)
		}
		x, err := copyDigest(ctx, path)
		if err != nil {
			return err
		}
		y, err := copyDigest(ctx, dest)
		if err != nil {
			return err
		}
		if x != y {
			return sourceChanged(path)
		}
		return nil
	})
}

func cleanupStaged(statePath string, jobs []keepRequest) {
	for _, j := range jobs {
		if j.after.Version != "" && j.after.Version != j.before.Version && j.after.checkStorage(statePath) == nil {
			_ = os.RemoveAll(filepath.Dir(j.after.path(statePath)))
		}
	}
}

func stageMigration(ctx context.Context, statePath, dir string, jobs []keepRequest) error {
	root := storageRoot(statePath, dir)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ensureStorageDir(root); err != nil {
		return err
	}
	target, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	complete := false
	defer func() {
		if !complete {
			cleanupStaged(statePath, jobs)
		}
	}()
	for i, j := range jobs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := j.before.checkStorage(statePath); err != nil {
			return err
		}
		from := j.before.path(statePath)
		parent, err := filepath.EvalSymlinks(filepath.Dir(from))
		if err != nil {
			return err
		}
		if underPath(parent, target) {
			return errors.New(tr("副本目录与来源重叠"))
		}
		next := j.before
		next.Storage, next.Version = dir, rand.Text()
		to := next.path(statePath)
		if err := os.Mkdir(filepath.Dir(to), 0700); err != nil {
			return err
		}
		jobs[i].after = next
		if err := snapshotTree(ctx, from, to); err != nil {
			return err
		}
	}
	for _, j := range jobs {
		if err := verifyMigration(ctx, j.before.path(statePath), j.after.path(statePath)); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	complete = true
	return nil
}

func (a *application) migrationJobs() []keepRequest {
	var jobs []keepRequest
	root := pathKey(a.storagePath())
	for id, r := range a.state.Records {
		if r.Version != "" && pathKey(storageRoot(a.statePath, r.Storage)) != root {
			jobs = append(jobs, keepRequest{id: id, before: r})
		}
	}
	return jobs
}

func (a *application) storageBusy() bool {
	return a.copyCancel != nil || a.dragging || a.archiveCancel != nil || a.cancel != nil || a.pending
}

func (a *application) startMigration() {
	s := &a.storage
	s.confirm = false
	jobs := a.migrationJobs()
	if len(jobs) == 0 || a.storageBusy() {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.copyCancel = cancel
	a.beginBackgroundWork()
	s.invalidate()
	s.migrating = true
	s.status = tr("正在复制并校验副本…")
	if a.keeping == nil {
		a.keeping = make(map[string]bool)
	}
	for _, j := range jobs {
		a.keeping[j.id] = true
	}
	a.invalidateShelf()
	statePath, dir := a.statePath, a.state.CopyDirectory
	go func() {
		err := stageMigration(ctx, statePath, dir, jobs)
		mygo.RunOnMain(func() {
			defer cancel()
			for _, j := range jobs {
				delete(a.keeping, j.id)
			}
			if err == nil {
				err = ctx.Err()
				for _, j := range jobs {
					if a.state.Records[j.id] != j.before || a.state.byPath[pathKey(j.after.path(statePath))] != "" {
						err = sourceChanged(j.before.Name)
						break
					}
				}
				if err != nil {
					cleanupStaged(statePath, jobs)
				}
			}
			count := 0
			if err == nil {
				count, err = a.publishCopies(jobs)
			}
			s.migrating = false
			a.copyCancel = nil
			switch {
			case errors.Is(err, context.Canceled):
				s.status = tr("已取消迁移")
			case err != nil && count == 0:
				s.status = tr("迁移失败：") + err.Error()
			case err != nil:
				s.status = err.Error()
			default:
				s.status = fmt.Sprintf(tr("已迁移 %d 项"), count)
			}
			a.note(s.status)
			a.finishCopyQueue()
		})
	}()
}
