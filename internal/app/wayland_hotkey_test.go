package app

import (
	"time"
	"strings"
	"testing"

	"github.com/scriptk1d/nothing/ui"
)

func TestWaylandHotkeysSkipFallbackProbingAndPreservePortalSession(t *testing.T) {
	if shouldProbeFallbackShortcuts(true) {
		t.Fatal("expected Wayland session to disable multi-candidate fallback shortcut probing")
	}
	if !shouldProbeFallbackShortcuts(false) {
		t.Fatal("expected non-Wayland session to retain synchronous fallback probing")
	}

	a := &Application{
		fixedPanelCanvas: true,
		activeMainKey:    "Alt+Space",
		activeSuperKey:   "Alt+Shift+C",
		activeToolKeys:   map[string]string{"clipboard.history": "Ctrl+`"},
		mainCandidates:   []string{"Alt+Space", "Alt+Shift+Space", "Ctrl+Shift+Space"},
		mainProbing:      true,
		portalNoteSig:    ui.NewSignal(""),
	}

	// On Wayland, pauseHotkeys toggles local suppression without touching OS portal sessions.
	a.pauseHotkeys(true)
	if !a.hotkeysPaused || !a.hkPausedAtomic.Load() {
		t.Fatal("expected hotkeysPaused and hkPausedAtomic to be true")
	}
	// Idempotent repeat call must not mutate state.
	a.pauseHotkeys(true)
	a.pauseHotkeys(false)
	if a.hotkeysPaused || a.hkPausedAtomic.Load() {
		t.Fatal("expected hotkeysPaused and hkPausedAtomic to return to false")
	}

	// When the desktop reports bound == "" on Wayland, OnKeys must NOT unregister or cycle
	// fallback candidates, keeping the shortcut ID registered for live OS assignment.
	opts := a.mainShortcutOpts("Alt+Space")
	opts.OnKeys("")
	if a.activeMainKey != "Alt+Space" {
		t.Fatalf("expected activeMainKey to stay Alt+Space on Wayland, got %q", a.activeMainKey)
	}
	if a.mainCandIdx != 0 {
		t.Fatalf("expected mainCandIdx to remain 0 (no fallback loop), got %d", a.mainCandIdx)
	}
	note := a.portalNoteSig.Peek()
	if note == "" {
		t.Fatal("expected non-empty user guidance note when Alt+Space is unbound")
	}
	for _, forbidden := range []string{"Wayland", "portal", "Portal", "KRunner"} {
		if strings.Contains(note, forbidden) {
			t.Fatalf("user-facing shortcut note must not expose technical/third-party term %q: %s", forbidden, note)
		}
	}

	// When the user later assigns or frees the key in System Settings, OnKeys updates live state.
	opts.OnKeys("Alt+Space")
	if a.activeMainKey != "Alt+Space" {
		t.Fatalf("expected activeMainKey Alt+Space, got %q", a.activeMainKey)
	}
	if gotNote := a.portalNoteSig.Peek(); gotNote != "" {
		t.Fatalf("expected shortcut note cleared once bound, got %q", gotNote)
	}
}

func TestDetectSuspendWallJump(t *testing.T) {
	if detectSuspendWallJump(15*time.Second, 15*time.Second) {
		t.Fatal("normal tick must not trigger suspend wake recovery")
	}
	if detectSuspendWallJump(25*time.Second, 15*time.Second) {
		t.Fatal("small 10s NTP drift must not trigger suspend wake recovery")
	}
	if !detectSuspendWallJump(5*time.Minute, 15*time.Second) {
		t.Fatal("5-minute wall jump over 15s monotonic tick must trigger suspend wake recovery")
	}
}
