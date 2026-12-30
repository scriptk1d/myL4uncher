package app

import (
	"strings"
	"testing"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/nothing/desktop"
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
		waylandSession: true,
		activeMainKey:  "Alt+Space",
		activeSuperKey: "Alt+Shift+C",
		activeToolKeys: map[string]string{"clipboard.history": "Ctrl+`"},
		portalNoteSig:  ui.NewSignal(""),
	}

	// On Wayland, pauseHotkeys toggles local suppression without tearing down OS portal sessions.
	a.pauseHotkeys(true)
	if !a.hotkeysPaused || !a.hkPausedAtomic.Load() {
		t.Fatal("expected hotkeysPaused and hkPausedAtomic to be true")
	}
	a.pauseHotkeys(true)
	a.pauseHotkeys(false)
	if a.hotkeysPaused || a.hkPausedAtomic.Load() {
		t.Fatal("expected hotkeysPaused and hkPausedAtomic to return to false")
	}

	// When the desktop reports bound == "" on Wayland, OnKeys keeps the shortcut ID alive without fallback loops.
	opts := a.mainShortcutOpts("Alt+Space")
	opts.OnKeys("")
	if a.activeMainKey != "Alt+Space" {
		t.Fatalf("expected activeMainKey to stay Alt+Space on Wayland, got %q", a.activeMainKey)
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

func TestComputePanelPositionAllFourModesAndSmallDisplayClamping(t *testing.T) {
	// Simulate a 1920x1080 laptop at 150% fractional scale (1280x720 logical, 1280x676 WorkArea).
	// Previously a 580px fixed canvas clamped any vertical offset > 14% to Y=96.
	area := desktop.Rectangle{X: 0, Y: 0, Width: 1280, Height: 676}
	cursor := desktop.Point{X: 900, Y: 400}
	visW, visH, compactH := 720, 56, 56

	// 1. Top-Center at 22% and 65% must move freely without 580px bottom clamping.
	x22, y22 := ComputePanelPosition(store.Config{
		PanelPositionMode: store.PositionTopCenter,
		PanelOffsetYPct:   22,
	}, area, cursor, visW, visH, compactH, false)
	if x22 != (1280-720)/2 {
		t.Fatalf("expected centered X=280, got %d", x22)
	}
	x65, y65 := ComputePanelPosition(store.Config{
		PanelPositionMode: store.PositionTopCenter,
		PanelOffsetYPct:   65,
	}, area, cursor, visW, visH, compactH, false)
	if x65 != 280 || y65 <= y22+200 {
		t.Fatalf("expected 65%% offset Y (%d) significantly below 22%% offset Y (%d)", y65, y22)
	}

	// 2. Top-Center Y must stay identical whether visH is 56 (compact) or 472 (expanded results).
	_, yExpanded := ComputePanelPosition(store.Config{
		PanelPositionMode: store.PositionTopCenter,
		PanelOffsetYPct:   65,
	}, area, cursor, visW, 472, compactH, false)
	if yExpanded != y65 {
		t.Fatalf("expected expanded height not to shift top bar Y: compact=%d expanded=%d", y65, yExpanded)
	}

	// 3. Screen Center
	xCenter, yCenter := ComputePanelPosition(store.Config{
		PanelPositionMode: store.PositionCenter,
	}, area, cursor, visW, visH, compactH, false)
	if xCenter != 280 || yCenter <= y22 {
		t.Fatalf("unexpected Screen Center coords: (%d, %d)", xCenter, yCenter)
	}

	// 4. Near Cursor (normal summon vs Settings preview offset below cursor)
	_, yCurSummon := ComputePanelPosition(store.Config{
		PanelPositionMode: store.PositionCursor,
	}, area, cursor, visW, visH, compactH, false)
	_, yCurPreview := ComputePanelPosition(store.Config{
		PanelPositionMode: store.PositionCursor,
	}, area, cursor, visW, visH, compactH, true)
	if yCurPreview <= cursor.Y || yCurSummon >= cursor.Y {
		t.Fatalf("expected summon Y (%d) above cursor (%d) and preview Y (%d) below cursor", yCurSummon, cursor.Y, yCurPreview)
	}

	// 5. Custom Coordinates + off-screen clamping
	xCust, yCust := ComputePanelPosition(store.Config{
		PanelPositionMode: store.PositionCustom,
		HasCustomPanelPos: true,
		PanelCustomX:      140,
		PanelCustomY:      310,
	}, area, cursor, visW, visH, compactH, false)
	if xCust != 140 || yCust != 310 {
		t.Fatalf("expected exact custom coords (140, 310), got (%d, %d)", xCust, yCust)
	}

	xClamp, yClamp := ComputePanelPosition(store.Config{
		PanelPositionMode: store.PositionCustom,
		HasCustomPanelPos: true,
		PanelCustomX:      9999,
		PanelCustomY:      9999,
	}, area, cursor, visW, visH, compactH, false)
	if xClamp != 1280-720 || yClamp != 676-56 {
		t.Fatalf("expected off-screen custom coords clamped to (%d, %d), got (%d, %d)", 1280-720, 676-56, xClamp, yClamp)
	}
}
