package store

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestConfigStoreCloneAndExcludedPatterns(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cs := NewConfigStore(path)

	err := cs.Update(func(cfg *Config) {
		cfg.CustomAliases["codec.json"] = []string{"j", "fmt"}
		cfg.FeatureShortcuts["codec.json"] = "Alt+J"
		cfg.ExcludedAppPatterns = []string{"uninstall", "*helper*"}
	})
	if err != nil {
		t.Fatalf("Update failed: %v", err)
	}

	got := cs.Get()
	if got.FeatureShortcuts["codec.json"] != "Alt+J" {
		t.Fatalf("expected FeatureShortcuts[codec.json]=Alt+J, got %q", got.FeatureShortcuts["codec.json"])
	}
	if _, leaked := got.FeatureShortcuts["nonexistent"]; leaked {
		t.Fatalf("unexpected leaked key in FeatureShortcuts")
	}
	if !slices.Equal(got.ExcludedAppPatterns, []string{"uninstall", "*helper*"}) {
		t.Fatalf("unexpected ExcludedAppPatterns: %v", got.ExcludedAppPatterns)
	}

	// Reload from disk to verify persistence.
	_ = cs.Flush()
	reloaded := NewConfigStore(path).Get()
	if !slices.Equal(reloaded.ExcludedAppPatterns, []string{"uninstall", "*helper*"}) {
		t.Fatalf("reloaded ExcludedAppPatterns mismatch: %v", reloaded.ExcludedAppPatterns)
	}
	if !slices.Equal(reloaded.CustomAliases["codec.json"], []string{"j", "fmt"}) {
		t.Fatalf("reloaded CustomAliases mismatch: %v", reloaded.CustomAliases["codec.json"])
	}
}

func TestConfigMigration_LegacyStudioF1MigratesToSnip(t *testing.T) {
	for _, ver := range []string{"5", "6"} {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.json")
		raw := `{
  "config_version": ` + ver + `,
  "feature_shortcuts": {
    "screenshot.studio": "F1",
    "clipboard.history": "Alt+V"
  }
}`
		if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		got := NewConfigStore(path).Get()
		if got.ConfigVersion != 9 {
			t.Fatalf("ver=%s: expected ConfigVersion=9, got %d", ver, got.ConfigVersion)
		}
		if got.FeatureShortcuts["screenshot.snip"] != "F1" {
			t.Fatalf("ver=%s: expected screenshot.snip=F1, got %+v", ver, got.FeatureShortcuts)
		}
		if _, exists := got.FeatureShortcuts["screenshot.studio"]; exists {
			t.Fatalf("ver=%s: expected legacy screenshot.studio F1 removed, got %+v", ver, got.FeatureShortcuts)
		}
		if got.FeatureShortcuts["clipboard.history"] != "Alt+V" {
			t.Fatalf("ver=%s: expected custom clipboard.history=Alt+V preserved, got %+v", ver, got.FeatureShortcuts)
		}
		if !got.Screenshot.HideOnManualSave || !got.Screenshot.PinAllWorkspaces || !got.ThemeFollowSystemAccent {
			t.Fatalf("ver=%s: expected v8 defaults initialized, got %+v", ver, got.Screenshot)
		}
		if !got.Screenshot.AutoDetectQR || !got.Screenshot.AutoDetectWindows || got.ScreenRec.DefaultFormat != "mp4" || !got.ScreenRec.ShowFloatingHUD {
			t.Fatalf("ver=%s: expected v9 defaults initialized, got screenshot=%+v screenrec=%+v", ver, got.Screenshot, got.ScreenRec)
		}
	}
}

func TestClipboardStoreOnChangeUnsubscribeAndTrim(t *testing.T) {
	dir := t.TempDir()
	cs := NewClipboardStore(dir, 3)
	t.Cleanup(cs.Flush)

	calls := 0
	unsub := cs.OnChange(func() { calls++ })
	cs.AddText("one")
	if calls != 1 {
		t.Fatalf("expected 1 callback, got %d", calls)
	}

	unsub()
	cs.AddText("two")
	if calls != 1 {
		t.Fatalf("expected no callbacks after unsubscribe, got %d", calls)
	}

	// Pin "one", add more items beyond maxItems=3, verify pinned item is preserved.
	items := cs.List()
	var oneID string
	for _, it := range items {
		if it.Text == "one" {
			oneID = it.ID
		}
	}
	if oneID == "" {
		t.Fatalf("could not find 'one' in clipboard store")
	}
	cs.TogglePin(oneID)
	cs.AddText("three")
	cs.AddText("four")
	cs.AddText("five")

	after := cs.List()
	foundPinned := false
	for _, it := range after {
		if it.ID == oneID && it.Pinned {
			foundPinned = true
		}
	}
	if !foundPinned {
		t.Fatalf("pinned item was unexpectedly trimmed")
	}
	if len(after) > 4 { // 1 pinned + up to 3 unpinned
		t.Fatalf("expected unpinned items trimmed to capacity, got %d items", len(after))
	}
}
