package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTargetAvailabilityOrderAndPins(t *testing.T) {
	a := testApp(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(src, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if directoryStatus(src) != targetMissing || directoryStatus(dir) != targetReady || directoryStatus(src+".absent") != targetMissing {
		t.Fatal("invalid availability")
	}
	a.transferPaths = []string{src}
	a.targetChecks = map[string]targetStatus{}
	for _, status := range []targetStatus{targetChecking, targetTimeout, targetMissing, targetReady} {
		a.targetChecks[pathKey(dir)] = status
		if a.canSend(dir) != (status == targetReady) {
			t.Fatal(status)
		}
	}
	s := &a.state
	for i := 0; i < 8; i++ {
		path := filepath.Join(dir, fmt.Sprint(i))
		s.rememberTarget(path)
		if s.toggleTarget(path) != (i < pinLimit) {
			t.Fatal(i)
		}
	}
	s.rememberTarget(filepath.Join(dir, "5"))
	if len(s.RecentTargets) != recentLimit || filepath.Base(s.RecentTargets[0]) != "5" || filepath.Base(s.RecentTargets[1]) != "7" {
		t.Fatal(s.RecentTargets)
	}
	if !s.toggleTarget(s.PinnedTargets[1]) || len(s.PinnedTargets) != pinLimit-1 {
		t.Fatal(s.PinnedTargets)
	}
	path := filepath.Join(dir, "state.json")
	w := newStateWriter(path, nil)
	w.save(*s)
	want := slices.Clone(s.PinnedTargets)
	s.toggleTarget(s.PinnedTargets[0])
	w.close()
	loaded, err := loadShelf(path)
	if err != nil || !slices.Equal(loaded.PinnedTargets, want) || !slices.Equal(loaded.RecentTargets, s.RecentTargets) {
		t.Fatal(err, loaded)
	}
}

func TestHistoryBoundedAndRetry(t *testing.T) {
	var s shelfState
	j := transferJob{Destination: t.TempDir()}
	for i := 0; i < 200; i++ {
		j.Items = append(j.Items, transferItem{Source: strings.Repeat("a", 350), Status: "copied"})
	}
	for _, status := range []string{"skipped", "interrupted", "retained", "failed", "canceled", "failed"} {
		j.Items = append(j.Items, transferItem{Source: status, Status: status, Detail: strings.Repeat("x", 1000)})
	}
	for i := 1; i <= 15; i++ {
		j.StartedAt = int64(i)
		s.recordTransfer(&j)
	}
	r := s.History[0]
	if len(s.History) != historyLimit || s.History[9].StartedAt != 6 || r.Done != 200 || r.Review != 2 || r.Skipped != 1 || r.Pending != 1 || r.Failed != 2 || r.total() != len(j.Items) || !slices.Equal(r.failures(), []string{"failed", "failed"}) {
		t.Fatal(r)
	}
	size := 0
	for _, it := range r.Items {
		size += len(it.Source) + len(it.Detail) + len(it.Destination)
	}
	if size > recordBytes || len(r.Items) > recordLimit {
		t.Fatal(size, len(r.Items))
	}
	j.Items[len(j.Items)-1].Status = "copied"
	s.recordTransfer(&j)
	if s.History[0].Failed != 1 || s.History[1].StartedAt != 14 || len(r.failures()) != 2 {
		t.Fatal("invalid retry snapshot")
	}
}

func TestHistoryLegacyMoveAndReload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	j := newTransferJob([]string{filepath.Join(dir, "a")}, dir, "native", "skip")
	j.Move, j.Active = true, true
	if err := saveShelf(path, shelfState{Transfer: &j}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err := loadShelf(path)
		if err != nil || len(s.History) != 1 || s.History[0].Review != 1 || s.History[0].StartedAt != 0 || s.History[0].Items[0].Status != "interrupted" || !slices.Equal(s.RecentTargets, []string{dir}) {
			t.Fatal(s, err)
		}
		if err = saveShelf(path, s); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTransferShortcutsAndHistoryView(t *testing.T) {
	a := testApp(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "sample.txt")
	a.state.rememberTarget(dir)
	j := newTransferJob([]string{src}, dir, "native", "rename")
	j.StartedAt = time.Now().UnixNano()
	j.Items[0].Status = "failed"
	a.state.recordTransfer(&j)
	a.prepareTransfer([]string{src})
	a.targetChecks[pathKey(dir)] = targetReady
	v := ui.NewTester(a.draw, detailMinWidth, 650)
	for _, label := range []string{"快捷目标", "最近使用", "可用", "复制", "移动", "固定", "任务历史"} {
		r, ok := v.Find(label)
		if !ok || r.X < 0 || r.X+r.W > detailMinWidth+1 {
			t.Fatalf("%s: %+v %v", label, r, v.Texts())
		}
	}
	if err := v.Click("固定"); err != nil || len(a.state.PinnedTargets) != 1 {
		t.Fatal(err, v.Texts())
	}
	if _, ok := v.Find("最近使用"); ok {
		t.Fatal("duplicate target")
	}
	if err := v.Click("任务历史"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("查看来源"); err != nil {
		t.Fatal(err, v.Texts())
	}
	for _, label := range []string{src, "复制失败项列表 (1/1)", "打开目标位置"} {
		if _, ok := v.Find(label); !ok {
			t.Fatal(label, v.Texts())
		}
	}
	a.closeDetail()
	a.prepareTransfer(nil)
	if a.transferTab != "history" {
		t.Fatal(a.transferTab)
	}
}

func TestHiddenUpdateScheduling(t *testing.T) {
	a := testApp(t)
	a.shutdown = make(chan struct{})
	a.startUpdates()
	if a.updateState.timer != nil {
		t.Fatal("hidden shelf scheduled network check")
	}
	a.state.Preferences.AutoCheck = false
	a.updateState.timer = time.NewTimer(time.Hour)
	a.scheduleUpdates()
	if a.updateState.timer != nil {
		t.Fatal("update timer retained")
	}
}
