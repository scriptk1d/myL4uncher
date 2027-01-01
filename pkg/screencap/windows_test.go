package screencap

import (
	"image"
	"testing"
)

func TestParseWaylandAndX11CompositorWindowsAndHitTest(t *testing.T) {
	// 1. KDE Plasma 6 Wayland org.kde.KWin.supportInformation dump
	kwinDump := `
KWin Support Information:
Screens
=======
Windows
=======
Window 0x1001:
  Caption: Desktop — Plasma
  Position: 0,0
  Size: 1920x1080
  Minimized: false
  DesktopWindow: true
  PID: 1200
Window 0x1002:
  Caption: Mozilla Firefox
  Position: 120,80
  Size: 1280x820
  Minimized: false
  PID: 2345
Window 0x1003:
  Caption: Terminal — bash
  Geometry: 420.0,200.0 740x480
  Minimized: false
  PID: 3456
Window 0x1004:
  Caption: Hidden Minimized App
  Position: 200,100
  Size: 600x400
  Minimized: true
  PID: 4567
`
	kwinWins := ParseKWinSupportInfo(kwinDump)
	if len(kwinWins) != 2 {
		t.Fatalf("expected 2 visible normal KWin windows, got %d: %+v", len(kwinWins), kwinWins)
	}
	// Frontmost (last in stacking order) must be Terminal
	if kwinWins[0].Title != "Terminal — bash" || kwinWins[0].Bounds != image.Rect(420, 200, 1160, 680) {
		t.Fatalf("unexpected frontmost KWin window: %+v", kwinWins[0])
	}

	// HitTest overlapping point (500, 300) should pick frontmost Terminal, while (200, 150) picks Firefox
	if hit, ok := HitTestWindow(kwinWins, 500, 300, 1920, 1080); !ok || hit.Title != "Terminal — bash" {
		t.Fatalf("expected Terminal hit at (500,300), got %+v (ok=%v)", hit, ok)
	}
	if hit, ok := HitTestWindow(kwinWins, 200, 150, 1920, 1080); !ok || hit.Title != "Mozilla Firefox" {
		t.Fatalf("expected Firefox hit at (200,150), got %+v (ok=%v)", hit, ok)
	}

	// 2. Hyprland clients -j
	hyprJSON := []byte(`[
		{"title":"Kitty","at":[80,60],"size":[900,600],"mapped":true,"hidden":false,"pid":111},
		{"title":"Unmapped","at":[0,0],"size":[500,500],"mapped":false,"hidden":false,"pid":222}
	]`)
	hyprWins := ParseHyprctlClientsJSON(hyprJSON)
	if len(hyprWins) != 1 || hyprWins[0].Title != "Kitty" || hyprWins[0].Bounds != image.Rect(80, 60, 980, 660) {
		t.Fatalf("unexpected Hyprland parsed windows: %+v", hyprWins)
	}

	// 3. Sway get_tree JSON (floating window must precede tiled window)
	swayJSON := []byte(`{
		"type":"root","nodes":[{
			"type":"output","nodes":[{
				"type":"workspace",
				"nodes":[{"name":"Tiled Editor","type":"con","visible":true,"pid":301,"rect":{"x":0,"y":0,"width":1920,"height":1080}}],
				"floating_nodes":[{"name":"Floating Dialog","type":"floating_con","visible":true,"pid":302,"rect":{"x":400,"y":250,"width":520,"height":340}}]
			}]
		}]
	}`)
	swayWins := ParseSwayTreeJSON(swayJSON)
	if len(swayWins) != 2 || swayWins[0].Title != "Floating Dialog" {
		t.Fatalf("expected Floating Dialog first in Sway windows, got %+v", swayWins)
	}

	// 4. X11 xwininfo -root -children (including candidate window ID extraction)
	xwinOut := `
xwininfo: Window id: 0x400 (the root window) (has no name)
  2 children:
     0x1800003 "Background Browser": ("firefox" "Firefox")  1200x800+50+40  +50+40
     0x2200007 "Top Calculator": ("calc" "Calc")  360x480+300+200  +300+200
`
	xCands := ParseXWinInfoCandidates(xwinOut)
	if len(xCands) != 2 || xCands[0].ID != "0x2200007" || xCands[1].ID != "0x1800003" {
		t.Fatalf("unexpected X11 window IDs: %+v", xCands)
	}
	xWins := ParseXWinInfoChildren(xwinOut)
	if len(xWins) != 2 || xWins[0].Title != "Top Calculator" || xWins[0].Bounds != image.Rect(300, 200, 660, 680) {
		t.Fatalf("unexpected X11 parsed windows: %+v", xWins)
	}
}
