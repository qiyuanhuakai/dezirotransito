package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestReleaseCandidateDowngradeGuard(t *testing.T) {
	for _, tc := range []struct {
		offered string
		block   bool
	}{
		{"0.4.0-rc9", true}, {"v0.4.0-rc10+build", true},
		{"0.4.0-rc11", false}, {"0.4.0", false}, {"0.4.1-rc1", false},
	} {
		if olderReleaseCandidate("0.4.0-rc10", tc.offered) != tc.block {
			t.Errorf("unexpected downgrade decision for %s", tc.offered)
		}
	}
}

func TestHideOnlyCancelsOrdinaryScheduledChecks(t *testing.T) {
	for _, tc := range []struct{ automatic, install, cancel bool }{
		{true, false, true}, {false, false, false}, {true, true, false}, {false, true, false},
	} {
		a := testApp(t)
		a.state.Preferences.AutoCheck, a.state.Preferences.AutoInstall = true, tc.install
		ctx, cancel := context.WithCancel(context.Background())
		a.updateState = updateState{automatic: tc.automatic, cancel: cancel, busy: true}
		a.scheduleUpdates()
		canceled := ctx.Err() != nil
		cancel()
		if canceled != tc.cancel || tc.cancel && (a.updateState.cancel != nil || a.updateState.due.IsZero()) {
			t.Fatalf("hidden update %+v canceled=%t", tc, canceled)
		}
	}
}

func TestManualUpdateRequiresConsentEvenWithAutomaticInstall(t *testing.T) {
	a := testApp(t)
	a.view, a.settingsTab = "settings", "system"
	a.state.Preferences.AutoCheck, a.state.Preferences.AutoInstall = true, true
	u := &a.updateState
	u.prompt, u.busy, u.status = true, true, tr("正在检查更新…")
	view := newUITester(a.draw, detailMinWidth, 780)
	if _, ok := view.Find(u.status); !ok {
		t.Fatal("missing immediate feedback", view.Texts())
	}
	next := &mygo.Update{Version: "0.5.0"}
	u.busy = false
	a.offerUpdate(next, true)
	a.invalidateShelf()
	if _, ok := view.Find("下载并安装"); !ok || u.download != nil || u.busy {
		t.Fatal("manual check must offer the new version before downloading", view.Texts())
	}
	view.Key(0, ui.KeyEscape)
	if u.prompt || u.available != next || u.download != nil || a.view != "settings" {
		t.Fatal("dismissal should leave the update available for later")
	}
}

func TestUpdatePromptDoesNotReopenAfterDismissal(t *testing.T) {
	a := testApp(t)
	a.view, a.settingsTab = "settings", "system"
	u := &a.updateState
	u.prompt, u.busy, u.status = true, true, tr("正在检查更新…")
	view := newUITester(a.draw, detailMinWidth, 780)
	view.Key(0, ui.KeyEscape)
	u.busy = false
	a.offerUpdate(&mygo.Update{Version: "0.5.0"}, true)
	a.invalidateShelf()
	if _, ok := view.Find("下载并安装"); ok || u.prompt || u.download != nil {
		t.Fatal("late result reopened a dismissed prompt")
	}
}

func TestUpdateChannelDefaultsAndOverrides(t *testing.T) {
	for _, tc := range []struct{ version, preference, want string }{
		{"0.3.9", "", updateStable},
		{"0.3.9+build-42", "", updateStable},
		{"0.4.0-rc1", "", updatePreview},
		{"0.3.9", updatePreview, updatePreview},
		{"0.4.0-rc1", updateStable, updateStable},
		{"0.4.0", "unknown", updateStable},
	} {
		p := preferences{UpdateChannel: tc.preference}
		if got := p.updateChannel(tc.version); got != tc.want {
			t.Errorf("%s with choice %q uses %q, want %q", tc.version, tc.preference, got, tc.want)
		}
	}
}

func TestSwitchingUpdateChannelClearsOldOfferAndPersists(t *testing.T) {
	a := testApp(t)
	a.view, a.settingsTab = "settings", "system"
	a.state.Preferences.UpdateChannel = updatePreview
	a.updateState.available = &mygo.Update{Version: "0.5.0-rc1"}
	a.updateState.status = "0.5.0-rc1"
	path := filepath.Join(t.TempDir(), "shelf.json")
	a.writer = newStateWriter(path, nil)
	view := newUITester(a.draw, detailMinWidth, 780)
	err := view.Click("仅正式版")
	a.writer.close()
	if err != nil {
		t.Fatal(err)
	}
	if a.updateState.available != nil || a.updateState.status != "" {
		t.Fatal("preview update is still offered after switching to stable")
	}
	s, err := loadShelf(path)
	if err != nil || s.Preferences.updateChannel("0.4.0-rc1") != updateStable {
		t.Fatalf("stable choice did not survive restart: %q (%v)", s.Preferences.UpdateChannel, err)
	}
}
