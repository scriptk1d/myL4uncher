package store

import (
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
