package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCopyDirectoryMigration(t *testing.T) {
	a, j := prepareKept(t)
	a.writer = newStateWriter(a.statePath, nil)
	defer a.writer.close()
	if n, err := a.publishCopies([]keepRequest{j}); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	old := j.after.path(a.statePath)
	if err := os.Remove(j.before.Source); err != nil {
		t.Fatal(err)
	}
	if err := a.setCopyDirectory(filepath.Dir(old)); err == nil {
		t.Fatal("accepted a managed version as storage")
	}
	dir := filepath.Join(t.TempDir(), "新目录")
	if err := a.setCopyDirectory(dir); err != nil {
		t.Fatal(err)
	}
	state, err := loadShelf(a.statePath)
	if err != nil || state.CopyDirectory != dir || state.Entries[0].Path != old {
		t.Fatal(state, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unrelated"), bytes.Repeat([]byte{1}, 1<<20), 0600); err != nil {
		t.Fatal(err)
	}
	a.shelfSelection().Add(pathKey(old))
	jobs := a.migrationJobs()
	if len(jobs) != 1 {
		t.Fatal(jobs)
	}
	if err := stageMigration(t.Context(), a.statePath, dir, jobs); err != nil {
		t.Fatal(err)
	}
	newPath := jobs[0].after.path(a.statePath)
	retired := false
	n, err := a.publishAndRetire(jobs, func(r fileRecord) error {
		// Check the durable state before retiring the old copy. Do not use
		// the user's real recycle bin in tests.
		state, err := loadShelf(a.statePath)
		if err != nil || state.Entries[0].Path != newPath || r != j.after {
			t.Fatal(state, err, r)
		}
		retired = true
		return os.Rename(old, filepath.Join(filepath.Dir(old), "recycled"))
	})
	if n != 1 || err != nil || !retired {
		t.Fatal(n, err, retired)
	}
	data, err := os.ReadFile(newPath)
	if err != nil || string(data) != "内容" || !underPath(dir, newPath) {
		t.Fatal(string(data), newPath, err)
	}
	state, err = loadShelf(a.statePath)
	if err != nil || state.Records[j.id].Saved != j.after.Saved || state.Entries[0].Record != j.id || state.Entries[0].Batch != 17 || state.Tags[0].Paths[0] != newPath || state.Tags[1].Paths[0] != newPath || !a.shelfSelection().Has(pathKey(newPath)) {
		t.Fatal(state, err)
	}
	if !a.moveProtected(newPath) || !a.moveProtected(dir) || a.moveProtected(filepath.Join(dir, "unrelated")) {
		t.Fatal("incorrect move protection")
	}
	if len(a.migrationJobs()) != 0 {
		t.Fatal("migrated again")
	}
	if err := a.setCopyDirectory(""); err != nil || len(a.migrationJobs()) != 1 || !a.moveProtected(newPath) {
		t.Fatal(err)
	}
}

func TestCopyDirectorySharedFolderAndRetirementFailure(t *testing.T) {
	a, j := prepareKept(t)
	if _, err := a.publishCopies([]keepRequest{j}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(j.before.Source)
	if err := a.setCopyDirectory(dir); err != nil {
		t.Fatal(err)
	}
	if a.managedPath(j.before.Source) || !a.moveProtected(dir) {
		t.Fatal("ordinary files should be usable in a shared folder")
	}
	// Saving an unrelated file in a shared folder must not capture the
	// storage root recursively or expose a version as an ordinary file.
	saved, err := captureCopyTo(t.Context(), a.statePath, j.before, dir)
	if err != nil || !a.moveProtected(saved.path(a.statePath)) {
		t.Fatal(saved, err)
	}
	if _, err := captureCopyTo(t.Context(), a.statePath, sourceRecord(dir), dir); err == nil {
		t.Fatal("allowed recursive capture")
	}
	jobs := a.migrationJobs()
	if err := stageMigration(t.Context(), a.statePath, dir, jobs); err != nil {
		t.Fatal(err)
	}
	a.writer = newStateWriter(a.statePath, nil)
	n, err := a.publishAndRetire(jobs, func(fileRecord) error { return os.ErrPermission })
	a.writer.close()
	if n != 1 || !errors.Is(err, os.ErrPermission) {
		t.Fatal(n, err)
	}
	state, err := loadShelf(a.statePath)
	if err != nil || len(state.Records) != 2 || state.Records[j.id] != jobs[0].after || state.byPath[pathKey(j.after.path(a.statePath))] == "" {
		t.Fatal(state, err)
	}
}

func TestCopyDirectoryRollbackAndCancellation(t *testing.T) {
	a, j := prepareKept(t)
	if _, err := a.publishCopies([]keepRequest{j}); err != nil {
		t.Fatal(err)
	}
	old := j.after.path(a.statePath)
	dir := t.TempDir()
	if err := a.setCopyDirectory(dir); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := stageMigration(ctx, a.statePath, dir, a.migrationJobs()); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	jobs := a.migrationJobs()
	absent := j.after
	absent.Name = "missing"
	if err := stageMigration(t.Context(), a.statePath, dir, append(jobs, keepRequest{before: absent})); err == nil {
		t.Fatal("unavailable copy accepted")
	}
	if items, err := os.ReadDir(dir); err != nil || len(items) > 0 {
		t.Fatal(items, err)
	}
	jobs = a.migrationJobs()
	if err := stageMigration(t.Context(), a.statePath, dir, jobs); err != nil {
		t.Fatal(err)
	}
	a.writer = newStateWriter(t.TempDir(), nil)
	defer a.writer.close()
	if n, err := a.publishAndRetire(jobs, func(fileRecord) error { t.Fatal("retired before commit"); return nil }); err == nil || n != 0 {
		t.Fatal(n, err)
	}
	if a.state.Entries[0].Path != old || a.state.Records[j.id] != j.after {
		t.Fatal(a.state)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal(err)
	}
	if items, err := os.ReadDir(dir); err != nil || len(items) > 0 {
		t.Fatal(items, err)
	}
	if err := a.setCopyDirectory(t.TempDir()); err == nil || a.storagePath() != dir {
		t.Fatal(err, a.storagePath())
	}
}

func TestCopyStorageUsageAndIntegrity(t *testing.T) {
	a := testApp(t)
	a.statePath = filepath.Join(t.TempDir(), "shelf.json")
	root := t.TempDir()
	source := t.TempDir()
	data := bytes.Repeat([]byte("test"), 16384)
	if err := os.WriteFile(filepath.Join(source, "file"), data, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := captureCopyTo(t.Context(), a.statePath, sourceRecord(source), root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "other"), data, 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(r.path(a.statePath), "file")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	size, _ := allocatedSize(path, info)
	u := measureCopies(t.Context(), a.statePath, []fileRecord{r})
	if u.bytes != size || u.unavailable != 0 {
		t.Fatal(size, u)
	}
	data[0] = 'x'
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyMigration(t.Context(), source, r.path(a.statePath)); err == nil {
		t.Fatal("failed to detect same-size corruption")
	}
	if err := os.Rename(root, filepath.Join(filepath.Dir(root), "offline")); err != nil {
		t.Fatal(err)
	}
	if u := measureCopies(t.Context(), a.statePath, []fileRecord{r}); u.unavailable != 1 {
		t.Fatal(u)
	}
}

func TestStorageSettingsControls(t *testing.T) {
	a, j := prepareKept(t)
	if _, err := a.publishCopies([]keepRequest{j}); err != nil {
		t.Fatal(err)
	}
	if err := a.setCopyDirectory(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	a.storage.scanned = true
	a.storage.usage.bytes = 4096
	a.settingsTab = "shelf"
	a.openSettings()
	v := newUITester(a.draw, detailMinWidth, 1550)
	if !v.HasText("磁盘占用 · 4.0 KiB") || !v.HasText("已保留 1 项") {
		t.Fatal(v.Texts())
	}
	for _, label := range []string{"选择目录…", "恢复默认目录", "迁移已有副本…", "管理副本…", "刷新磁盘占用"} {
		b, ok := v.Find(label)
		if !ok || b.X < shelfPadding || b.X+b.W > detailMinWidth-shelfPadding {
			t.Fatal(label, b)
		}
	}
	if err := v.Click("迁移已有副本…"); err != nil || !v.HasText("开始迁移") {
		t.Fatal(err, v.Texts())
	}
	if err := v.Click("取消"); err != nil || a.storage.confirm || a.storage.migrating {
		t.Fatal(err)
	}
	if err := v.Click("恢复默认目录"); err != nil || a.state.CopyDirectory != "" || v.HasText("迁移已有副本…") {
		t.Fatal("reset did not refresh storage controls", err, a.state.CopyDirectory)
	}
}
