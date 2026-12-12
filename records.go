package main

import (
	"crypto/rand"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
)

// Record IDs are the persistent links. Paths on rows are projections for
// rendering, drag targets and older versions of the application.
type fileRecord struct {
	Source   string       `json:"source"`
	Previous string       `json:"previous,omitempty"`
	Identity diskIdentity `json:"identity,omitzero"`
	Bookmark string       `json:"bookmark,omitempty"`
	Version  string       `json:"version,omitempty"`
	Storage  string       `json:"storage,omitempty"`
	Name     string       `json:"name,omitempty"`
	Saved    int64        `json:"saved,omitempty"`
}

type diskIdentity struct {
	Volume  uint64
	Index   uint64
	Created int64
}

func copyRoot(statePath string) string { return filepath.Join(filepath.Dir(statePath), "copies") }

// Empty storage keeps legacy copies relative to the state file. Changing
// the destination for future copies must never retarget an existing record.
func storageRoot(statePath, dir string) string {
	if dir == "" {
		return copyRoot(statePath)
	}
	return filepath.Clean(dir)
}

func (r fileRecord) path(statePath string) string {
	if r.Version == "" {
		return r.Source
	}
	return filepath.Join(storageRoot(statePath, r.Storage), r.Version, r.Name)
}

func (r fileRecord) valid() bool {
	if !filepath.IsAbs(r.Source) || r.Storage != "" && !filepath.IsAbs(r.Storage) {
		return false
	}
	if r.Version == "" {
		return r.Saved == 0
	}
	return r.Saved > 0 && validToken(r.Version) && filepath.IsLocal(r.Name) && r.Name != "." && filepath.Base(r.Name) == r.Name
}

func validToken(s string) bool {
	if len(s) < 26 || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c >= 'A' && c <= 'Z' || c >= '2' && c <= '7') {
			return false
		}
	}
	return true
}

func (s *shelfState) restoreRecords(statePath string) {
	s.byPath = make(map[string]string, len(s.Records))
	for id, r := range s.Records {
		if !validToken(id) || !r.valid() {
			delete(s.Records, id)
			continue
		}
		s.byPath[pathKey(r.path(statePath))] = id
	}
	for i, e := range s.Entries {
		if r, ok := s.Records[e.Record]; ok {
			s.Entries[i].Path = r.path(statePath)
		}
	}
	for i, t := range s.Tags {
		if len(t.Records) == 0 {
			continue
		}
		var paths []string
		for _, id := range t.Records {
			if r, ok := s.Records[id]; ok {
				paths = append(paths, r.path(statePath))
			}
		}
		s.Tags[i].Paths = paths
	}
}

func (s *shelfState) recordFor(path string) string {
	key := pathKey(path)
	if id := s.byPath[key]; id != "" {
		return id
	}
	if s.byPath == nil {
		s.byPath = make(map[string]string)
	}
	if s.Records == nil {
		s.Records = make(map[string]fileRecord)
	}
	id := rand.Text()
	s.Records[id] = sourceRecord(path)
	s.byPath[key] = id
	return id
}

func (s *shelfState) linkTag(i int) {
	tag := &s.Tags[i]
	ids := make([]string, len(tag.Paths))
	for j, p := range tag.Paths {
		ids[j] = s.recordFor(p)
	}
	tag.Records = ids
}

// Unlinking the last row releases only ordinary references. A saved version
// remains independently addressable from the copies view.
func (s *shelfState) syncRecords(keeping map[string]bool, undo ...undoEntry) {
	used := make(map[string]bool, len(s.Entries))
	for _, item := range undo {
		used[item.Entry.Record] = true
	}
	for i, e := range s.Entries {
		id := s.recordFor(e.Path)
		s.Entries[i].Record = id
		used[id] = true
	}
	for i := range s.Tags {
		s.linkTag(i)
		for _, id := range s.Tags[i].Records {
			used[id] = true
		}
	}
	for key, id := range s.byPath {
		if !used[id] && !keeping[id] && s.Records[id].Version == "" {
			delete(s.byPath, key)
		}
	}
	s.copyRoots = nil
	for id, r := range s.Records {
		if r.Version != "" && r.Storage != "" {
			if s.copyRoots == nil {
				s.copyRoots = map[string]bool{}
			}
			s.copyRoots[pathKey(r.Storage)] = true
		}
		if !used[id] && !keeping[id] && r.Version == "" {
			delete(s.Records, id)
		}
	}
}

func (s *shelfState) moveRecord(key, path string) {
	id := s.byPath[key]
	if id == "" {
		return
	}
	r := s.Records[id]
	if r.Version != "" {
		return
	}
	delete(s.byPath, key)
	r.Previous, r.Source = r.Source, path
	r.Identity = identifyPath(path)
	r.Bookmark = sourceBookmark(path)
	s.Records[id] = r
	s.byPath[pathKey(path)] = id
}

// Rebind every row, including pending undo, without dropping its batch.
func (a *application) replaceRecord(id string, next fileRecord) bool {
	s := &a.state
	old, ok := s.Records[id]
	if !ok {
		return false
	}
	before, after := old.path(a.statePath), next.path(a.statePath)
	key, newKey := pathKey(before), pathKey(after)
	if other := s.byPath[newKey]; other != "" && other != id {
		return false
	}
	delete(s.byPath, key)
	s.byPath[newKey] = id
	s.Records[id] = next
	for i, e := range s.Entries {
		if e.Record == id {
			s.Entries[i].Path = after
		}
	}
	for i, t := range s.Tags {
		for j, ref := range t.Records {
			if ref == id && j < len(t.Paths) {
				s.Tags[i].Paths[j] = after
			}
		}
	}
	for i, e := range a.undo {
		if e.Entry.Record == id {
			a.undo[i].Entry.Path = after
		}
	}
	for _, paths := range [][]string{a.tagPending, a.transferPaths} {
		for i, p := range paths {
			if pathKey(p) == key {
				paths[i] = after
			}
		}
	}
	if a.shelfSelection().Has(key) {
		a.shelfSelection().Delete(key)
		a.shelfSelection().Add(newKey)
	}
	if a.tagSelection().Has(key) {
		a.tagSelection().Delete(key)
		a.tagSelection().Add(newKey)
	}
	s.tagLabels = nil
	a.forgetMetadata(key)
	a.forgetMetadata(newKey)
	return true
}

func (a *application) recordStatus(path string) string {
	id := a.state.byPath[pathKey(path)]
	if a.keeping[id] {
		return tr("正在保存副本…")
	}
	if r := a.state.Records[id]; r.Version != "" {
		return tr("已保留") + " · " + time.Unix(r.Saved, 0).Local().Format("2006-01-02 15:04")
	}
	return ""
}

func (a *application) recordTip(path string) string {
	if status := a.recordStatus(path); status != "" {
		r := a.state.Records[a.state.byPath[pathKey(path)]]
		return status + "\n" + tr("原件") + " · " + r.Source + "\n" + path
	}
	return path
}

func (a *application) locationLabel(path, location string) string {
	if status := a.recordStatus(path); status != "" {
		return status + " · " + filepath.Dir(a.state.Records[a.state.byPath[pathKey(path)]].Source)
	}
	return location
}

func sourceRecord(path string) fileRecord {
	return fileRecord{Source: path, Identity: identifyPath(path), Bookmark: sourceBookmark(path)}
}

// Never accept a replacement merely because it occupies the old path.
func (r fileRecord) resolve() string {
	if r.Identity.Index == 0 || identifyPath(r.Source) == r.Identity {
		return r.Source
	}
	if found := resolveBookmark(r.Bookmark); found != "" && identifyPath(found) == r.Identity {
		return found
	}
	found := locateIdentity(r.Source, r.Identity)
	if found != "" && identifyPath(found) == r.Identity {
		return found
	}
	return ""
}

func (a *application) resolvePath(path string) string {
	id := a.state.byPath[pathKey(path)]
	r, ok := a.state.Records[id]
	if !ok || r.Version != "" {
		return path
	}
	found := r.resolve()
	if found != "" && found != r.Source {
		r.Previous, r.Source = r.Source, found
		r.Bookmark = sourceBookmark(found)
		if a.replaceRecord(id, r) {
			a.save()
			return found
		}
		found = ""
	}
	if found == "" {
		a.forgetMetadata(pathKey(path))
		a.note(tr("原件不可用，请重新定位"))
	}
	return found
}

func (a *application) resolvePaths(paths []string) []string {
	resolved := make([]string, 0, len(paths))
	for _, path := range paths {
		p := a.resolvePath(path)
		if p == "" {
			return nil
		}
		resolved = append(resolved, p)
	}
	return resolved
}

func (a *application) revealFile(path string) {
	if p := a.resolvePath(path); p != "" {
		mygo.Shell.ShowItemInFolder(p)
	}
}
