package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

type preferences struct {
	HideTray                bool                  `json:"hideTray,omitempty"`
	DisableOrbRing          bool                  `json:"disableOrbRing,omitempty"`
	MiniIconLimit           int                   `json:"miniIconLimit,omitempty"`
	ShelfBindings           map[string]shelfChord `json:"shelfBindings,omitempty"`
	SilentStart             bool                  `json:"silentStart,omitempty"`
	TrimWindowsWorkingSet   bool                  `json:"trimWindowsWorkingSet,omitempty"`
	WindowsSoftwareRenderer bool                  `json:"windowsSoftwareRenderer,omitempty"`
	ShakeAppMode            string                `json:"shakeAppMode,omitempty"`
	ShakeAllow              []shakeApp            `json:"shakeAllow,omitempty"`
	ShakeBlock              []shakeApp            `json:"shakeBlock,omitempty"`
	InterfaceFont           string                `json:"interfaceFont,omitempty"`
	FrostedGlass            bool                  `json:"frostedGlass,omitempty"`
	ShakeGesture            shakeGesture          `json:"shakeGesture"`
	SurfaceOpacity          float64               `json:"surfaceOpacity"`
	CoveOpacity             float64               `json:"coveOpacity"`
	EdgeOffset              float64               `json:"edgeOffset"`
	CollectCopies           bool                  `json:"collectCopies"`
	KeepOnAdd               bool                  `json:"keepOnAdd,omitempty"`
	KeepOnNewTag            bool                  `json:"keepOnNewTag,omitempty"`
	AutoCheck               bool                  `json:"autoCheck"`
	AutoInstall             bool                  `json:"autoInstall"`
	UpdateChannel           string                `json:"updateChannel,omitempty"`
	ReleaseRenderer         bool                  `json:"releaseRenderer"`
	IdleMinutes             int                   `json:"idleMinutes,omitempty"`
	IdleSeconds             int                   `json:"idleSeconds"`

	Layout          string `json:"layout,omitempty"`
	Material        string `json:"material"`
	Mode            string `json:"mode"`
	Shortcut        string `json:"shortcut"`
	Edge            string `json:"edge"`
	Shake           bool   `json:"shake"`
	Pinned          bool   `json:"pinned"`
	Batches         bool   `json:"batches"`
	HideAfterDrag   bool   `json:"hideAfterDrag"`
	RemoveAfterDrag bool   `json:"removeAfterDrag"`
	Engine          string `json:"engine"`
	KernelChunks    bool   `json:"kernelChunks,omitempty"`
	AdaptiveIOCP    bool   `json:"adaptiveIOCP,omitempty"`
	WindowMode      string `json:"largeFileWindow,omitempty"`
	Conflict        string `json:"conflict"`
}

const defaultIdleSeconds = 300
const defaultMiniIconLimit, maxMiniIconLimit = 5, 8

func (p preferences) miniIconLimit() int {
	if p.MiniIconLimit < 1 {
		return defaultMiniIconLimit
	}
	return min(p.MiniIconLimit, maxMiniIconLimit)
}

func (p preferences) idleSeconds() int {
	if p.IdleSeconds > 0 && p.IdleSeconds <= 1<<31-1 {
		return p.IdleSeconds
	}
	return defaultIdleSeconds
}

type shelfEntry struct {
	Path   string `json:"path"`
	Batch  uint64 `json:"batch"`
	Record string `json:"record,omitempty"`
}

type shelfState struct {
	copyRoots       map[string]bool
	CopyDirectory   string `json:"copyDirectory,omitempty"`
	migratedRecords bool
	Records         map[string]fileRecord `json:"records,omitempty"`
	byPath          map[string]string
	Entries         []shelfEntry     `json:"entries"`
	LastBatch       uint64           `json:"lastBatch"`
	Preferences     preferences      `json:"preferences"`
	Tags            []fileTag        `json:"tags,omitempty"`
	Transfer        *transferJob     `json:"transfer,omitempty"`
	RecentTargets   []string         `json:"recentTargets,omitempty"`
	PinnedTargets   []string         `json:"pinnedTargets,omitempty"`
	History         []transferRecord `json:"history,omitempty"`
	tagLabels       map[string]string
}

type undoEntry struct {
	Entry shelfEntry
	Index int
}

func defaultPreferences() preferences {
	return preferences{
		ShakeGesture: defaultShakeGesture(), EdgeOffset: 50, SurfaceOpacity: 38, CoveOpacity: 100,
		AutoCheck: true, IdleSeconds: defaultIdleSeconds, Material: "macos", Mode: "system", Shortcut: "CmdOrCtrl+Shift+Space",
		Edge: "right", Shake: true, HideAfterDrag: true, Engine: "parallel", WindowMode: "64", Conflict: "rename",
	}
}

func loadShelf(path string) (shelfState, error) {
	state := shelfState{Preferences: defaultPreferences()}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	loaded := state
	loaded.Preferences.IdleSeconds = 0
	if err := json.Unmarshal(data, &loaded); err != nil {
		return state, err
	}
	if loaded.Preferences.ShakeAppMode != "allow" && loaded.Preferences.ShakeAppMode != "block" {
		loaded.Preferences.ShakeAppMode = ""
	}
	loaded.Preferences.ShakeGesture = loaded.Preferences.ShakeGesture.normalized()
	loaded.Preferences.EdgeOffset = min(100, max(0, loaded.Preferences.EdgeOffset))
	loaded.Preferences.SurfaceOpacity = min(100, max(0, loaded.Preferences.SurfaceOpacity))
	loaded.Preferences.CoveOpacity = min(100, max(0, loaded.Preferences.CoveOpacity))
	if loaded.Preferences.IdleSeconds == 0 && loaded.Preferences.IdleMinutes >= 1 && loaded.Preferences.IdleMinutes <= 60 {
		loaded.Preferences.IdleSeconds = 60 * loaded.Preferences.IdleMinutes
	}
	loaded.Preferences.IdleMinutes = 0
	loaded.Preferences.IdleSeconds = loaded.Preferences.idleSeconds()
	if windowRequests(loaded.Preferences.WindowMode) == 0 {
		loaded.Preferences.WindowMode = "64"
	}
	if loaded.Preferences.Engine != "native" && loaded.Preferences.Engine != "robocopy" {
		loaded.Preferences.Engine = "parallel"
	}
	if loaded.Transfer != nil && loaded.Transfer.Engine != "native" && loaded.Transfer.Engine != "robocopy" {
		loaded.Transfer.Engine = "parallel"
	}
	if job := loaded.Transfer; job != nil && job.Move && job.Active {
		for i := range job.Items {
			item := &job.Items[i]
			if !item.finished() {
				item.Status, item.Detail = "interrupted", "移动意外中断，请核对源和目标后重新选择需要移动的项目"
			}
		}
		job.Active = false
	}
	loaded.normalizeTransfers()
	if !filepath.IsAbs(loaded.CopyDirectory) {
		loaded.CopyDirectory = ""
	}
	loaded.migratedRecords = len(loaded.Records) == 0 && (len(loaded.Entries) > 0 || len(loaded.Tags) > 0)
	loaded.restoreRecords(path)
	loaded.normalizeTags()
	seen := make(map[string]bool, len(loaded.Entries))
	loaded.Entries = slices.DeleteFunc(loaded.Entries, func(entry shelfEntry) bool {
		key := pathKey(entry.Path)
		duplicate := seen[key]
		seen[key] = true
		return duplicate || !filepath.IsAbs(entry.Path)
	})
	loaded.syncRecords(nil)
	return loaded, nil
}

func saveShelf(path string, state shelfState) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".shelf-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	writeErr := json.NewEncoder(temp).Encode(state)
	syncErr := temp.Sync()
	closeErr := temp.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

func pathKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return path
}

func (s *shelfState) add(paths []string) (added int, matched map[string]bool) {
	seen := make(map[string]bool, len(s.Entries))
	for _, entry := range s.Entries {
		seen[pathKey(entry.Path)] = true
		s.LastBatch = max(s.LastBatch, entry.Batch)
	}
	batch := s.LastBatch + 1
	matched = make(map[string]bool, len(paths))
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			continue
		}
		path = filepath.Clean(path)
		key := pathKey(path)
		matched[key] = true
		if seen[key] {
			continue
		}
		seen[key] = true
		s.Entries = append(s.Entries, shelfEntry{Path: path, Batch: batch, Record: s.recordFor(path)})
		added++
	}
	if added > 0 {
		s.LastBatch = batch
	}
	return added, matched
}

func (s *shelfState) remove(paths map[string]bool) []undoEntry {
	count := len(s.Entries)
	if paths != nil {
		count = min(count, len(paths))
	}
	if count == 0 {
		return nil
	}
	removed := make([]undoEntry, 0, count)
	kept := make([]shelfEntry, 0, len(s.Entries)-count)
	for index, entry := range s.Entries {
		if paths == nil || paths[pathKey(entry.Path)] {
			removed = append(removed, undoEntry{Entry: entry, Index: index})
		} else {
			kept = append(kept, entry)
		}
	}
	if len(removed) > 0 {
		s.Entries = kept
	}
	return removed
}

func (s *shelfState) undo(entries []undoEntry) {
	if len(entries) == 0 {
		return
	}
	seen := make(map[string]bool, len(s.Entries)+len(entries))
	for _, entry := range s.Entries {
		seen[pathKey(entry.Path)] = true
	}

	// remove records original positions in ascending order. Merge in one
	// pass so each kept entry is copied at most once.
	restored := make([]shelfEntry, 0, len(s.Entries)+len(entries))
	next := 0
	for _, removed := range entries {
		key := pathKey(removed.Entry.Path)
		if seen[key] {
			continue
		}
		end := next + min(removed.Index-len(restored), len(s.Entries)-next)
		restored = append(restored, s.Entries[next:end]...)
		restored = append(restored, removed.Entry)
		seen[key] = true
		next = end
	}
	s.Entries = append(restored, s.Entries[next:]...)
}
