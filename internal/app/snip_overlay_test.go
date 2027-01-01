package app

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	"github.com/scriptk1d/nothing/ui"
)

func buildMockDesktopFrame(w, h int) (*image.NRGBA, []screencap.DetectedWindow) {
	img := screencap.NewWhiteboard(w, h, color.NRGBA{R: 22, G: 27, B: 38, A: 255})
	// Draw two simulated desktop application windows so screenshots & hover tests look realistic.
	fillRect := func(r image.Rectangle, c color.NRGBA) {
		for y := max(0, r.Min.Y); y < min(h, r.Max.Y); y++ {
			for x := max(0, r.Min.X); x < min(w, r.Max.X); x++ {
				img.SetNRGBA(x, y, c)
			}
		}
	}
	// Window 1: Code Editor (left-center)
	w1 := image.Rect(90, 70, 760, 520)
	fillRect(w1, color.NRGBA{R: 34, G: 42, B: 58, A: 255})
	fillRect(image.Rect(w1.Min.X, w1.Min.Y, w1.Max.X, w1.Min.Y+32), color.NRGBA{R: 48, G: 58, B: 80, A: 255})
	fillRect(image.Rect(130, 140, 460, 158), color.NRGBA{R: 88, G: 166, B: 255, A: 255})
	fillRect(image.Rect(130, 176, 620, 192), color.NRGBA{R: 152, G: 195, B: 121, A: 255})
	fillRect(image.Rect(130, 210, 540, 226), color.NRGBA{R: 229, G: 192, B: 123, A: 255})

	// Window 2: Terminal (frontmost overlapping right)
	w2 := image.Rect(520, 180, 1180, 650)
	fillRect(w2, color.NRGBA{R: 17, G: 20, B: 28, A: 255})
	fillRect(image.Rect(w2.Min.X, w2.Min.Y, w2.Max.X, w2.Min.Y+30), color.NRGBA{R: 38, G: 44, B: 58, A: 255})
	fillRect(image.Rect(556, 244, 920, 260), color.NRGBA{R: 56, G: 189, B: 248, A: 255})
	fillRect(image.Rect(556, 280, 1060, 296), color.NRGBA{R: 203, G: 213, B: 225, A: 255})

	wins := []screencap.DetectedWindow{
		{Title: "Terminal — zsh", Bounds: w2, PID: 9002},
		{Title: "Editor — main.go", Bounds: w1, PID: 9001},
	}
	return img, wins
}

func saveTesterPNG(t *testing.T, outDir, filename string, tt *ui.Tester) {
	t.Helper()
	tt.Advance(0)
	img := tt.Image()
	if img == nil {
		t.Fatalf("nil image for %s", filename)
	}
	f, err := os.Create(filepath.Join(outDir, filename))
	if err != nil {
		t.Fatalf("create %s: %v", filename, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode %s: %v", filename, err)
	}
	t.Logf("captured %s (%dx%d)", filename, img.Bounds().Dx(), img.Bounds().Dy())
}

func TestSnipOverlay_EndToEndWindowHoverDragAnnotateAndF2Pin(t *testing.T) {
	i18n.Set("zh-CN")
	uikit.ThemeModeSignal.Set("dark")
	uikit.ThemeSchemeSignal.Set("Catppuccin Mocha")
	uikit.SyncThemeManager()

	outDir := os.Getenv("MYL4UNCHER_CAPTURE_NEW_DIR")
	if outDir != "" {
		_ = os.MkdirAll(outDir, 0o755)
	}

	tmp := t.TempDir()
	pm := screencap.NewPinManager()
	hs := screencap.NewHistoryStore(tmp, 10)
	copiedColor := ""
	host := newSnipOverlayHost(SnipHostDeps{
		Pins:    pm,
		History: hs,
		CopyText: func(s string) {
			copiedColor = s
		},
	})

	// High-DPI simulation: 2560x1440 physical image displayed on a 1280x720 logical DIP screen (ScaleFactor = 2.0)!
	physImg, logicalWins := buildMockDesktopFrame(1280, 720)
	hiDPIImg := screencap.ResizeBilinear(physImg, 2560, 1440)
	dispBounds := image.Rect(100, 50, 1380, 770) // Multi-monitor offset (+100, +50)

	sess := newSnipOverlaySession(host, hiDPIImg, dispBounds, 2.0, logicalWins)
	var lastAction string
	var lastCropped *image.NRGBA
	var lastScreenRect image.Rectangle
	sess.onTestComplete = func(action string, img *image.NRGBA, screenRect image.Rectangle) {
		lastAction = action
		lastCropped = img
		lastScreenRect = screenRect
	}

	tt := ui.NewTester(sess.buildView(), 1280, 720)
	defer tt.Close()
	tt.Advance(0)

	// 1. Phase 1: Move mouse over frontmost Terminal window -> verify window hover snap & pixel loupe + C color copy!
	tt.MoveTo(ui.Point{X: 700, Y: 320})
	tt.Frame()
	if !sess.hasHoverWin || sess.hoverWin.Title != "Terminal — zsh" {
		t.Fatalf("expected hover over Terminal — zsh, got %+v", sess.hoverWin)
	}
	if outDir != "" {
		saveTesterPNG(t, outDir, "snip-overlay-phase1-window-hover.png", tt)
	}
	tt.Key(0, ui.KeyC)
	if copiedColor == "" {
		t.Fatalf("expected pressing C during hover to copy pixel HEX color")
	}

	// 2. Single-click locks the hovered Terminal window (520,180)-(1180,650), then right-click unlocks back to hover!
	tt.ClickAt(ui.Point{X: 700, Y: 320})
	if !sess.selLocked || sess.selRect.W != 660 || sess.selRect.H != 470 {
		t.Fatalf("expected single click to lock Terminal window 660x470, got locked=%v rect=%+v", sess.selLocked, sess.selRect)
	}
	tt.RightClickAt(ui.Point{X: 700, Y: 320})
	if sess.selLocked {
		t.Fatalf("expected right-click in Select mode to unlock selection back to window picking")
	}

	// 3. Drag custom selection box (180, 110) -> (980, 560) and resize SE corner handle to (1020, 580)
	tt.Drag(ui.Point{X: 180, Y: 110}, ui.Point{X: 980, Y: 560})
	if !sess.selLocked || sess.selRect.W != 800 || sess.selRect.H != 450 {
		t.Fatalf("expected dragged selection 800x450, got %+v", sess.selRect)
	}
	tt.Drag(ui.Point{X: 980, Y: 560}, ui.Point{X: 1020, Y: 580})
	if sess.selRect.W != 840 || sess.selRect.H != 470 {
		t.Fatalf("expected 8-handle SE resize to 840x470, got %+v", sess.selRect)
	}

	// 4. Select Annotation Tools on the floating toolbar and ACTUALLY DRAG on the screen mask!
	//    Verify pointer capture NEVER drops and annotations are baked into ss.doc!
	if err := tt.Click("矩形"); err != nil {
		t.Fatalf("click 矩形 on floating toolbar: %v", err)
	}
	tt.Drag(ui.Point{X: 240, Y: 160}, ui.Point{X: 520, Y: 310})

	if err := tt.Click("箭头"); err != nil {
		t.Fatalf("click 箭头 on floating toolbar: %v", err)
	}
	tt.Drag(ui.Point{X: 535, Y: 250}, ui.Point{X: 740, Y: 360})

	if err := tt.Click("序号"); err != nil {
		t.Fatalf("click 序号 on floating toolbar: %v", err)
	}
	tt.ClickAt(ui.Point{X: 765, Y: 370})

	if err := tt.Click("画笔"); err != nil {
		t.Fatalf("click 画笔 on floating toolbar: %v", err)
	}
	tt.Drag(ui.Point{X: 260, Y: 420}, ui.Point{X: 460, Y: 460})

	if len(sess.doc.Annotations) != 4 {
		t.Fatalf("expected all 4 on-screen annotations to commit without dropping pointer capture, got %d", len(sess.doc.Annotations))
	}

	// Test Undo & Redo directly on the screen mask
	tt.Key(ui.Ctrl, ui.KeyZ)
	if len(sess.doc.Annotations) != 3 {
		t.Fatalf("expected Ctrl+Z to undo to 3 annotations, got %d", len(sess.doc.Annotations))
	}
	tt.Key(ui.Ctrl, ui.KeyY)
	if len(sess.doc.Annotations) != 4 {
		t.Fatalf("expected Ctrl+Y to redo back to 4 annotations, got %d", len(sess.doc.Annotations))
	}

	tt.Frame()
	if unt := tt.Untracked(); len(unt) > 0 {
		t.Fatalf("untracked signal reads on snip screen mask: %v", unt)
	}
	if outDir != "" {
		saveTesterPNG(t, outDir, "snip-overlay-phase2-annotate-dark.png", tt)
		uikit.ThemeModeSignal.Set("light")
		uikit.ThemeSchemeSignal.Set("Catppuccin Latte")
		uikit.SyncThemeManager()
		tt.Frame()
		saveTesterPNG(t, outDir, "snip-overlay-phase2-annotate-light.png", tt)
		uikit.ThemeModeSignal.Set("dark")
		uikit.ThemeSchemeSignal.Set("Catppuccin Mocha")
		uikit.SyncThemeManager()
	}

	// 5. Press F2 directly inside the Snip Mask -> verify full 2x HiDPI crop & 1:1 exact screen coordinates Pin!
	tt.Key(0, ui.KeyF2)
	if lastAction != "pin" || lastCropped == nil {
		t.Fatalf("expected F2 to commit pin action, got action=%q", lastAction)
	}
	// Selection was 840x470 DIPs at ScaleFactor 2.0 -> cropped output MUST be full native 1680x940 physical pixels!
	if lastCropped.Bounds().Dx() != 1680 || lastCropped.Bounds().Dy() != 940 {
		t.Fatalf("expected full 2x physical HiDPI cropped output 1680x940, got %dx%d", lastCropped.Bounds().Dx(), lastCropped.Bounds().Dy())
	}
	// And screen placement MUST account for multi-monitor offset (+100,+50) + selection (180,110) = (280,160) with 840x470 DIPs!
	wantScreen := image.Rect(280, 160, 1120, 630)
	if lastScreenRect != wantScreen {
		t.Fatalf("expected 1:1 screen placement %v, got %v", wantScreen, lastScreenRect)
	}
	pins := pm.Items("")
	if len(pins) != 1 || !pins[0].HasScreenPos || pins[0].ScreenX != 280 || pins[0].ScreenY != 160 || pins[0].LogicalW != 840 || pins[0].LogicalH != 470 {
		t.Fatalf("unexpected created F2 PinItem geometry: %+v", pins)
	}
}
