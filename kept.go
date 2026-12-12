package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo"
)

type keepRequest struct {
	id            string
	before, after fileRecord
	err           error
}

func (a *application) keepCopies(paths []string, update bool) {
	if a.pending || a.statePath == "" {
		a.note(tr("无法保存副本"))
		return
	}
	if a.keeping == nil {
		a.keeping = make(map[string]bool)
	}
	for _, p := range paths {
		id := a.state.byPath[pathKey(p)]
		if id != "" && !a.keeping[id] && (a.state.Records[id].Version != "") == update {
			a.keeping[id] = true
			a.keepQueue = append(a.keepQueue, id)
		}
	}
	if len(a.keepQueue) == 0 {
		return
	}
	a.note(tr("正在保存副本…"))
	if a.copyCancel == nil {
		a.startCopies()
	}
}

func (a *application) startCopies() {
	jobs := make([]keepRequest, 0, len(a.keepQueue))
	for _, id := range a.keepQueue {
		jobs = append(jobs, keepRequest{id: id, before: a.state.Records[id]})
	}
	a.keepQueue = nil
	ctx, cancel := context.WithCancel(context.Background())
	a.copyCancel = cancel
	a.beginBackgroundWork()
	statePath, dir := a.statePath, a.state.CopyDirectory
	go func() {
		defer cancel()
		for i := range jobs {
			target := dir
			if jobs[i].before.Version != "" {
				target = jobs[i].before.Storage
			}
			jobs[i].after, jobs[i].err = captureCopyTo(ctx, statePath, jobs[i].before, target)
		}
		mygo.RunOnMain(func() {
			a.copyCancel = nil
			for _, job := range jobs {
				delete(a.keeping, job.id)
			}
			count, err := a.publishCopies(jobs)
			if err != nil {
				a.note(fmt.Sprintf(tr("已保留 %d 项，部分副本未保存：%s"), count, err))
			} else {
				a.note(fmt.Sprintf(tr("已保留 %d 项"), count))
			}
			a.finishCopyQueue()
		})
	}()
}

func (a *application) finishCopyQueue() {
	if len(a.keepQueue) > 0 && !a.pending {
		a.startCopies()
		return
	}
	a.finishBackgroundWork()
	if a.pending && a.cancel == nil && a.archiveCancel == nil {
		mygo.App.Quit()
	}
}

func (a *application) commitCopies() error {
	if a.statePath == "" {
		return fs.ErrInvalid
	}
	if a.writer != nil {
		return a.writer.commit(a.state)
	}
	return saveShelf(a.statePath, a.state)
}

func (a *application) publishCopies(jobs []keepRequest) (int, error) {
	return a.publishAndRetire(jobs, a.recycleVersion)
}

func (a *application) publishAndRetire(jobs []keepRequest, retire func(fileRecord) error) (int, error) {
	var failed error
	var ready []keepRequest
	for _, j := range jobs {
		if j.err != nil {
			if failed == nil {
				failed = fmt.Errorf("%s · %w", filepath.Base(j.before.Source), j.err)
			}
			continue
		}
		if !j.after.valid() || j.after.Version == "" || j.after.Version == j.before.Version || a.statePath == "" {
			failed = fs.ErrInvalid
			continue
		}
		if a.state.Records[j.id] != j.before || !a.replaceRecord(j.id, j.after) {
			failed = sourceChanged(j.before.Source)
			cleanupStaged(a.statePath, []keepRequest{j})
			continue
		}
		ready = append(ready, j)
	}
	a.state.syncRecords(a.keeping, a.undo...)
	if len(ready) > 0 {
		a.storage.invalidate()
		if err := a.commitCopies(); err != nil {
			for _, j := range ready {
				a.replaceRecord(j.id, j.before)
			}
			cleanupStaged(a.statePath, ready)
			a.save()
			return 0, err
		}
		for _, j := range ready {
			if j.before.Version == "" {
				continue
			}
			if err := retire(j.before); err != nil {
				// If the OS cannot recycle a large version, keep it accessible.
				id := rand.Text()
				a.state.Records[id] = j.before
				a.state.byPath[pathKey(j.before.path(a.statePath))] = id
				a.save()
				failed = fmt.Errorf(tr("旧副本仍保留在列表中：%w"), err)
			}
		}
	}
	notifyModel(a.edgeRevision)
	a.invalidateShelf()
	return len(ready), failed
}

func (a *application) recycleVersion(r fileRecord) error {
	if a.statePath == "" || r.Version == "" || !r.valid() {
		return fs.ErrInvalid
	}
	// A transfer or drag may have started while the new version was copying.
	if a.dragging || a.archiveCancel != nil || a.cancel != nil {
		return fs.ErrPermission
	}
	path := r.path(a.statePath)
	for _, dir := range []string{storageRoot(a.statePath, r.Storage), filepath.Dir(path)} {
		if err := checkedDir(dir); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !archiveFileAllowed(info, path) {
		return fs.ErrInvalid
	}
	if err := mygo.Shell.TrashItem(path); err != nil {
		return err
	}
	_ = os.Remove(filepath.Dir(path))
	return nil
}

func (a *application) recordLinked(id string) bool {
	for _, e := range a.state.Entries {
		if e.Record == id {
			return true
		}
	}
	for _, t := range a.state.Tags {
		if slices.Contains(t.Records, id) {
			return true
		}
	}
	for _, e := range a.undo {
		if e.Entry.Record == id {
			return true
		}
	}
	return false
}

func (a *application) discardVersion(id string) {
	a.discardCopy = ""
	r := a.state.Records[id]
	if a.keeping[id] || r.Version == "" || a.cancel != nil || a.dragging || a.archiveCancel != nil {
		return
	}
	// Never merge links into an unrelated replacement occupying the old path.
	if other := a.state.byPath[pathKey(r.Source)]; other != "" && other != id && r.Identity.Index != 0 && r.Identity != a.state.Records[other].Identity && a.recordLinked(id) {
		if found := r.resolve(); found != "" && found != r.Source {
			r.Previous, r.Source = r.Source, found
			r.Bookmark = sourceBookmark(found)
			a.state.Records[id] = r
		} else {
			a.note(tr("原件不可用，请重新定位"))
			return
		}
	}
	if err := a.recycleVersion(r); err != nil {
		a.note(err.Error())
		return
	}
	a.releaseVersion(id)
	a.save()
	notifyModel(a.edgeRevision)
	a.note(tr("已移除副本，原件不受影响"))
}

// Unlink the managed version, merging links if the original was added again.
func (a *application) releaseVersion(id string) {
	a.storage.invalidate()
	r := a.state.Records[id]
	oldKey := pathKey(r.path(a.statePath))
	if !a.recordLinked(id) {
		delete(a.state.byPath, oldKey)
		delete(a.state.Records, id)
		a.forgetMetadata(oldKey)
		return
	}
	r.Version, r.Name, r.Saved = "", "", 0
	r.Storage = ""
	if !a.replaceRecord(id, r) {
		other := a.state.byPath[pathKey(r.Source)]
		delete(a.state.byPath, oldKey)
		delete(a.state.Records, id)
		a.shelfSelection().Delete(oldKey)
		a.tagSelection().Delete(oldKey)
		a.forgetMetadata(oldKey)
		seen := false
		a.state.Entries = slices.DeleteFunc(a.state.Entries, func(e shelfEntry) bool {
			if e.Record != id && e.Record != other {
				return false
			}
			duplicate := seen
			seen = true
			return duplicate
		})
		for i, e := range a.state.Entries {
			if e.Record == id {
				a.state.Entries[i].Path = r.Source
			}
		}
		for i, t := range a.state.Tags {
			for j, ref := range t.Records {
				if ref == id {
					t.Paths[j] = r.Source
				}
			}
			a.state.Tags[i].Paths = mergeTagPaths(t.Paths, nil)
		}
		a.state.tagLabels = nil
		for i, e := range a.undo {
			if e.Entry.Record == id {
				a.undo[i].Entry.Path = r.Source
				a.undo[i].Entry.Record = other
			}
		}
	}
	a.state.syncRecords(a.keeping, a.undo...)
}
