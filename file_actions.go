package main

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
)

func (a *application) removeBatch(batch uint64) {
	keys := make(map[string]bool)
	for _, entry := range a.state.Entries {
		if entry.Batch == batch {
			keys[pathKey(entry.Path)] = true
		}
	}
	delete(a.openBatches, batch)
	a.remove(keys)
}

func (a *application) openFileDialog(options mygo.OpenDialogOptions) ([]string, error) {
	a.dialogOpen = true
	defer func() { a.dialogOpen = false }()
	return mygo.Dialog.Open(options)
}

func (a *application) openFile(path string) {
	path = a.resolvePath(path)
	if path == "" {
		return
	}
	if err := mygo.Shell.OpenPath(path); err != nil {
		a.note(tr("无法打开文件：") + err.Error())
	}
}

func (a *application) compressSelected(keys map[string]bool, stash bool) {
	paths := a.resolvePaths(a.paths(keys, false))
	if len(paths) == 0 || a.archiveCancel != nil || a.dialogOpen {
		return
	}
	var dest string
	var err error
	if stash {
		dest, err = a.archiveShelfPath(paths)
	} else {
		a.dialogOpen = true
		dest, err = mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: a.window, Title: tr("保存 ZIP 压缩包"), DefaultPath: tr("文件架.zip"),
			Filters: []mygo.FileFilter{{Name: "ZIP", Extensions: []string{"zip"}}},
		})
		a.dialogOpen = false
	}
	if err != nil {
		a.note(err.Error())
		return
	}
	if dest == "" {
		return
	}
	if !strings.EqualFold(filepath.Ext(dest), ".zip") {
		dest += ".zip"
	}
	if a.managedPath(dest) {
		a.note(tr("请选择副本目录以外的位置"))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.archiveCancel = cancel
	a.note(tr("正在压缩所选项目…"))
	go func() {
		defer cancel()
		err := writeZIP(ctx, dest, paths)
		if err != nil && stash {
			_ = os.Remove(filepath.Dir(dest))
		}
		mygo.RunOnMain(func() {
			a.archiveCancel = nil
			a.finishBackgroundWork()
			if err != nil {
				a.note(tr("压缩失败：") + err.Error())
			} else if stash {
				if a.view == "" && a.shelfVisible() {
					a.add([]string{dest})
				} else {
					a.collectCopied([]string{dest})
				}
				a.note(tr("已压缩并加入文件架"))
			} else {
				a.note(tr("已保存 ") + filepath.Base(dest))
			}
			if a.pending && a.cancel == nil && a.copyCancel == nil {
				mygo.App.Quit()
			}
		})
	}()
}

// The archive has its own persistent directory so undo and external drag
// recipients can continue to use the path after the shelf reference is removed.
func (a *application) archiveShelfPath(paths []string) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	root := filepath.Join(dir, appName, "archives")
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	unique, err := os.MkdirTemp(root, "zip-")
	if err != nil {
		return "", err
	}
	name := tr("文件架")
	if len(paths) == 1 {
		name = filepath.Base(paths[0])
		if filepath.IsLocal(name) && !strings.ContainsAny(name, "/\\\\:") {
			return filepath.Join(unique, name+".zip"), nil
		}
		name = tr("文件架")
	}
	return filepath.Join(unique, name+".zip"), nil
}

func writeZIP(ctx context.Context, dest string, sources []string) error {
	if len(sources) == 0 {
		return errors.New(tr("没有待压缩项目"))
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(dest))
	if err != nil {
		return err
	}
	dest = filepath.Join(parent, filepath.Base(dest))
	if _, err := os.Lstat(dest); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			return errors.New(tr("目标 ZIP 已存在，请选择新文件名"))
		}
		return err
	}
	// A temporary archive inside a selected directory would write into itself.
	for _, src := range sources {
		real, err := filepath.EvalSymlinks(src)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(pathKey(real), pathKey(dest))
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return errors.New(tr("请将 ZIP 保存到所选项目之外"))
		}
	}
	out, err := os.CreateTemp(parent, ".transito-zip-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	z := zip.NewWriter(out)
	err = archiveSources(ctx, z, sources)
	err = errors.Join(err, z.Close())
	if err == nil {
		err = out.Sync()
	}
	if err = errors.Join(err, out.Close(), ctx.Err()); err != nil {
		return err
	}
	// Use the destination filesystem's atomic no-overwrite operation.
	if runtime.GOOS == "windows" {
		return publishCopy(out.Name(), dest)
	}
	return os.Link(out.Name(), dest)
}

func archiveSources(ctx context.Context, z *zip.Writer, sources []string) error {
	used := make(map[string]bool, len(sources))
	for _, src := range sources {
		root := filepath.Base(src)
		if strings.ContainsAny(root, "\\:/") || root == "." || root == ".." || root == "" {
			return fmt.Errorf(tr("无法压缩该顶层路径：%s"), src)
		}
		ext := filepath.Ext(root)
		stem := strings.TrimSuffix(root, ext)
		for n := 2; used[strings.ToLower(root)]; n++ {
			root = fmt.Sprintf("%s (%d)%s", stem, n, ext)
		}
		used[strings.ToLower(root)] = true
		err := filepath.WalkDir(src, func(name string, d fs.DirEntry, err error) error {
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
			if !archiveFileAllowed(info, name) {
				return fmt.Errorf(tr("无法压缩链接或特殊文件：%s"), name)
			}
			rel, err := filepath.Rel(src, name)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if strings.ContainsAny(rel, "\\:") {
				return fmt.Errorf(tr("ZIP 中不支持该名称：%s"), name)
			}
			h, err := zip.FileInfoHeader(info)
			if err != nil {
				return err
			}
			h.Name = path.Join(root, rel)
			if info.IsDir() {
				h.Name += "/"
			} else {
				h.Method = zip.Deflate
			}
			w, err := z.CreateHeader(h)
			if err != nil || info.IsDir() {
				return err
			}
			f, err := os.Open(name)
			if err != nil {
				return err
			}
			_, err = io.Copy(w, probeReader{ctx, f})
			return errors.Join(err, f.Close())
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func archiveFileAllowed(info os.FileInfo, path string) bool {
	if runtime.GOOS == "windows" {
		return copyable(info, path)
	}
	return info.IsDir() || info.Mode().IsRegular()
}
