package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

func underPath(root, path string) bool {
	rel, err := filepath.Rel(pathKey(root), pathKey(path))
	return err == nil && filepath.IsLocal(rel)
}

func (a *application) managedPath(path string) bool {
	return a.statePath != "" && underPath(copyRoot(a.statePath), path)
}

func (a *application) moveProtected(path string) bool {
	return a.statePath != "" && (a.managedPath(path) || underPath(path, copyRoot(a.statePath)))
}

func checkedDir(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || !archiveFileAllowed(info, path) {
		return &os.PathError{Op: "stat", Path: path, Err: fs.ErrInvalid}
	}
	return nil
}

// Never follow links out of the selected tree. On Windows use the existing
// native copier to retain alternate streams such as Zone.Identifier.
func saveSnapshotFile(ctx context.Context, src, dest string, info os.FileInfo) error {
	if runtime.GOOS == "windows" {
		return copyNativeEntry(ctx, src, dest, info)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	actual, err := in.Stat()
	if err != nil {
		return err
	}
	if !sameSnapshotEntry(info, actual) {
		return sourceChanged(src)
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	n, err := io.Copy(out, probeReader{ctx, in})
	if err == nil && n != info.Size() {
		err = sourceChanged(src)
	}
	if err == nil {
		err = out.Sync()
	}
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	return os.Chtimes(dest, info.ModTime(), info.ModTime())
}

func sourceChanged(path string) error {
	return fmt.Errorf(tr("保存时来源发生变化：%s"), path)
}

func sameSnapshotEntry(before, after os.FileInfo) bool {
	return before != nil && before.Mode() == after.Mode() && before.Size() == after.Size() &&
		before.ModTime().Equal(after.ModTime()) && os.SameFile(before, after)
}

// A second walk detects additions, removals and ordinary edits during the
// copy. This is a consistency check, not a filesystem-wide atomic snapshot.
func snapshotTree(ctx context.Context, src, dest string) error {
	seen := make(map[string]os.FileInfo)
	for _, verify := range []bool{false, true} {
		err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err = ctx.Err(); err != nil {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			if !archiveFileAllowed(info, path) {
				return fmt.Errorf(tr("无法保留链接或特殊文件：%s"), path)
			}
			if verify {
				if !sameSnapshotEntry(seen[path], info) {
					return sourceChanged(path)
				}
				delete(seen, path)
				return nil
			}
			seen[path] = info
			rel, err := filepath.Rel(src, path)
			if err != nil {
				return err
			}
			target := filepath.Join(dest, rel)
			if info.IsDir() {
				return os.Mkdir(target, 0700)
			}
			return saveSnapshotFile(ctx, path, target, info)
		})
		if err != nil {
			return err
		}
	}
	if len(seen) != 0 {
		return sourceChanged(src)
	}
	return ctx.Err()
}

func captureCopy(ctx context.Context, statePath string, r fileRecord) (fileRecord, error) {
	if err := ctx.Err(); err != nil {
		return r, err
	}
	if !filepath.IsAbs(statePath) || !filepath.IsAbs(r.Source) {
		return r, fs.ErrInvalid
	}
	source := r.resolve()
	if source == "" {
		return r, errors.New(tr("原件不可用，请重新定位"))
	}
	next := r
	if source != r.Source {
		next.Previous = r.Source
	}
	next.Source = source
	next.Name = filepath.Base(source)
	next.Version = rand.Text()
	next.Saved = time.Now().Unix()
	if !next.valid() {
		return r, fs.ErrInvalid
	}
	root := copyRoot(statePath)
	if underPath(source, root) || underPath(root, source) {
		return r, errors.New(tr("副本目录与来源重叠"))
	}
	real, err := filepath.EvalSymlinks(source)
	if err != nil {
		return r, err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return r, err
	}
	if err = checkedDir(root); err != nil {
		return r, err
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return r, err
	}
	if underPath(real, resolved) || underPath(resolved, real) {
		return r, errors.New(tr("副本目录与来源重叠"))
	}
	next.Identity = identifyPath(source)
	next.Bookmark = sourceBookmark(source)
	if r.Identity.Index != 0 && next.Identity != r.Identity {
		return r, sourceChanged(source)
	}
	dest := next.path(statePath)
	dir := filepath.Dir(dest)
	if err = os.Mkdir(dir, 0700); err != nil {
		return r, err
	}
	err = snapshotTree(ctx, source, dest)
	if err == nil && next.Identity.Index != 0 && identifyPath(source) != next.Identity {
		err = sourceChanged(source)
	}
	if err != nil {
		return r, errors.Join(err, os.RemoveAll(dir))
	}
	next.Saved = time.Now().Unix()
	return next, nil
}
