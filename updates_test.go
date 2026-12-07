package main

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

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
	view := ui.NewTester(a.draw, detailMinWidth, 780)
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
