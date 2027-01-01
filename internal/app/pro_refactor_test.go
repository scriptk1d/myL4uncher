package app

import (
	"context"
	"image"
	"image/color"
	"path/filepath"
	"testing"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/builtin/screenshot"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/search"
	"github.com/scriptk1d/myL4uncher/internal/store"
	launcherui "github.com/scriptk1d/myL4uncher/internal/ui"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	"github.com/scriptk1d/nothing/desktop"
	"github.com/scriptk1d/nothing/ui"
)

func TestParseCLICommand_RichScreenshotAndPinFlags(t *testing.T) {
	cmd, ok := ParseCLICommand([]string{
		"--snip", "--delay", "3", "--region", "10,20,800,600",
		"--unit", "dip", "--ratio", "16:9", "--round", "16",
		"--cursor", "--shadow", "--output", "/tmp/out.png",
	})
	if !ok || cmd.Action != "snip" {
		t.Fatalf("expected snip action, got %+v ok=%v", cmd, ok)
	}
	if cmd.SnipOpts.DelaySec != 3 || cmd.SnipOpts.InitialRect != image.Rect(10, 20, 810, 620) ||
		cmd.SnipOpts.Unit != screencap.UnitDIP || cmd.SnipOpts.AspectRatio != screencap.Ratio16x9 ||
		cmd.SnipOpts.CornerRadius != 16 || cmd.SnipOpts.IncludeCursor == nil || !*cmd.SnipOpts.IncludeCursor ||
		cmd.SnipOpts.ShadowExport == nil || !*cmd.SnipOpts.ShadowExport ||
		cmd.SnipOpts.AutoAction != "save" || cmd.SnipOpts.OutputPath != "/tmp/out.png" {
		t.Fatalf("unexpected parsed SnipOpts: %+v", cmd.SnipOpts)
	}

	cmdLast, ok := ParseCLICommand([]string{"--snip-last", "--copy-file"})
	if !ok || cmdLast.Action != "snip" || !cmdLast.SnipOpts.RepeatLast || cmdLast.SnipOpts.AutoAction != "copy_file" {
		t.Fatalf("unexpected --snip-last parse: %+v", cmdLast)
	}

	cmdWB, ok := ParseCLICommand([]string{"--transparent-whiteboard", "1024x768"})
	if !ok || cmdWB.SnipOpts.Mode != screencap.ModeTransparentWhiteboard || cmdWB.SnipOpts.CustomW != 1024 || cmdWB.SnipOpts.CustomH != 768 {
		t.Fatalf("unexpected --transparent-whiteboard parse: %+v", cmdWB)
	}

	cmdPin, ok := ParseCLICommand([]string{"--pin", "#38BDF8"})
	if !ok || cmdPin.Action != "pin" || cmdPin.PinArg != "#38BDF8" {
		t.Fatalf("unexpected --pin parse: %+v", cmdPin)
	}
}

func TestHotCornerMonitor_DwellAndRearm(t *testing.T) {
	dir := t.TempDir()
	cs := store.NewConfigStore(filepath.Join(dir, "config.json"))
	hc := store.HotCornersConfig{
		Enabled:  true,
		DwellMs:  200,
		TopLeft:  store.TrayActionSnip,
		TopRight: store.TrayActionPinClipboard,
	}
	var fired []string
	mon := newHotCornerMonitor(cs, func(act string) { fired = append(fired, act) })

	if c := detectScreenCorner(desktop.Point{X: 2, Y: 3}, desktop.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080}, 6); c != cornerTopLeft {
		t.Fatalf("expected cornerTopLeft, got %v", c)
	}
	if c := detectScreenCorner(desktop.Point{X: 1918, Y: 2}, desktop.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080}, 6); c != cornerTopRight {
		t.Fatalf("expected cornerTopRight, got %v", c)
	}

	t0 := time.Now()
	mon.step(t0, cornerTopLeft, hc)
	mon.step(t0.Add(100*time.Millisecond), cornerTopLeft, hc)
	if len(fired) != 0 {
		t.Fatalf("should not fire before dwell delay")
	}
	mon.step(t0.Add(220*time.Millisecond), cornerTopLeft, hc)
	mon.step(t0.Add(400*time.Millisecond), cornerTopLeft, hc) // stays in corner -> must not double fire
	if len(fired) != 1 || fired[0] != store.TrayActionSnip {
		t.Fatalf("expected exactly 1 snip trigger, got %v", fired)
	}
	mon.step(t0.Add(500*time.Millisecond), cornerNone, hc) // leave corner to re-arm
	mon.step(t0.Add(600*time.Millisecond), cornerTopRight, hc)
	mon.step(t0.Add(850*time.Millisecond), cornerTopRight, hc)
	if len(fired) != 2 || fired[1] != store.TrayActionPinClipboard {
		t.Fatalf("expected re-armed cornerTopRight trigger, got %v", fired)
	}
}

func TestShortcutIgnoreInSpecifiedApps(t *testing.T) {
	t.Setenv("MYL4UNCHER_DATA_DIR", t.TempDir())
	a := newApplication(false)
	_ = a.cfgStore.Update(func(c *store.Config) {
		c.ShortcutIgnoreApps["screenshot.snip"] = []string{"mstsc", "vmware"}
		c.ShortcutIgnoreApps["*"] = []string{"fullscreen-game"}
	})
	a.activeAppFn = func(_ context.Context) (screencap.ActiveAppInfo, error) {
		return screencap.ActiveAppInfo{ProcessName: "mstsc.exe", WindowTitle: "Remote Desktop"}, nil
	}
	if !a.shouldIgnoreShortcut("screenshot.snip") {
		t.Fatalf("expected screenshot.snip ignored when mstsc.exe is active")
	}
	if a.shouldIgnoreShortcut("screenshot.pin_clipboard") {
		t.Fatalf("expected screenshot.pin_clipboard NOT ignored for mstsc.exe")
	}

	a.activeAppFn = func(_ context.Context) (screencap.ActiveAppInfo, error) {
		return screencap.ActiveAppInfo{ProcessName: "fullscreen-game", WindowTitle: "Game"}, nil
	}
	if !a.shouldIgnoreShortcut("main") || !a.shouldIgnoreShortcut("screenshot.pin_clipboard") {
		t.Fatalf("expected wildcard '*' ignore rule to block all shortcuts")
	}
}

func TestSnipOverlay_ProFeaturesInteraction(t *testing.T) {
	i18n.Set("zh-CN")
	uikit.ThemeModeSignal.Set("dark")
	uikit.SyncThemeManager()

	tmp := t.TempDir()
	cs := store.NewConfigStore(filepath.Join(tmp, "config.json"))
	pm := screencap.NewPinManager()
	hs := screencap.NewHistoryStore(tmp, 10)
	host := newSnipOverlayHost(SnipHostDeps{
		Pins:        pm,
		History:     hs,
		ConfigStore: cs,
	})

	img, wins := buildMockDesktopFrame(1280, 720)
	disp := image.Rect(0, 0, 1280, 720)
	sess := newSnipOverlaySession(host, img, disp, 1.0, wins)
	sess.elements = screencap.DetectUIElements(context.Background(), wins, img, disp, 1.0, 0)

	tt := ui.NewTester(sess.buildView(), 1280, 720)
	defer tt.Close()
	tt.Advance(0)

	// 1. Precision keyboard cursor control (WASD / Arrow) and magnifier hide toggle (M)
	tt.MoveTo(ui.Point{X: 700, Y: 320})
	tt.Frame()
	if !sess.magCfg.Enabled {
		t.Fatalf("expected magnifier enabled initially")
	}
	tt.Key(0, ui.KeyM)
	if sess.magCfg.Enabled {
		t.Fatalf("expected pressing M to completely hide magnifier")
	}
	prevX := sess.mouseX
	tt.Key(0, ui.KeyD)
	if sess.mouseX != prevX+1 {
		t.Fatalf("expected D key to nudge cursor +1px, got %v -> %v", prevX, sess.mouseX)
	}

	// 2. Unit toggle (U: px <-> dip) and Pen tip slot 1..5 via keys 1..5
	tt.Key(0, ui.KeyU)
	if sess.sizeUnit != screencap.UnitDIP {
		t.Fatalf("expected U key to switch unit to DIP, got %v", sess.sizeUnit)
	}
	tt.Key(0, ui.Key4)
	if sess.penSlot != 3 {
		t.Fatalf("expected Key4 to select pen slot index 3, got %d", sess.penSlot)
	}

	// 3. Drag selection, open Shapes contextual bar, pick RoundRect, draw, select & rotate with ]
	tt.Drag(ui.Point{X: 200, Y: 120}, ui.Point{X: 900, Y: 520})
	if err := tt.Click("矩形"); err != nil {
		t.Fatalf("click 矩形: %v", err)
	}
	if err := tt.Click("圆矩"); err != nil {
		t.Fatalf("click 圆矩: %v", err)
	}
	tt.Drag(ui.Point{X: 250, Y: 180}, ui.Point{X: 420, Y: 290})
	if len(sess.doc.Annotations) != 1 {
		t.Fatalf("expected 1 round_rect annotation, got %d", len(sess.doc.Annotations))
	}
	tt.Key(0, ui.KeyBracketRight)
	if sess.doc.Selected() == nil || sess.doc.Selected().RotationDeg != 15 {
		t.Fatalf("expected ] to rotate selected annotation to 15 deg, got %+v", sess.doc.Selected())
	}

	// 4. Precision selection nudge with Arrow keys & Shift+Arrow resize
	origX := sess.selRect.X
	sess.doc.SelectedID = 0
	tt.Key(0, ui.KeyRight)
	if sess.selRect.X != origX+1 {
		t.Fatalf("expected Right arrow to nudge locked selection +1px")
	}

	if unt := tt.Untracked(); len(unt) > 0 {
		t.Fatalf("untracked signal reads in pro snip overlay test: %v", unt)
	}
}

func TestPinManager_AddImagePinAtAtomicSingleNotify(t *testing.T) {
	pm := screencap.NewPinManager()
	notifyCount := 0
	var observedPos bool
	var observedW, observedH int
	pm.OnChange(func() {
		notifyCount++
		items := pm.Items("")
		if len(items) == 1 {
			observedPos = items[0].HasScreenPos
			observedW = items[0].LogicalW
			observedH = items[0].LogicalH
		}
	})

	img := screencap.NewWhiteboard(400, 300, color.NRGBA{R: 56, G: 189, B: 248, A: 255})
	it := pm.AddImagePinAt("1:1 Pin", img, 120, 80, 200, 150)
	if it == nil {
		t.Fatalf("expected non-nil pin item")
	}
	if notifyCount != 1 {
		t.Fatalf("expected AddImagePinAt to fire OnChange exactly once, got %d", notifyCount)
	}
	if !observedPos || observedW != 200 || observedH != 150 {
		t.Fatalf("expected final position & logical size on first notify, got pos=%v size=%dx%d", observedPos, observedW, observedH)
	}

	// Quiet initial position storage must not trigger additional OnChange notifications.
	pm.SetInitialPositionQuiet(it.ID, 300, 240)
	if notifyCount != 1 {
		t.Fatalf("expected SetInitialPositionQuiet not to notify, got count=%d", notifyCount)
	}
}

func TestSettingsCenter_ScreenshotAndShortcutsPagesRenderCleanly(t *testing.T) {
	tmp := t.TempDir()
	cs := store.NewConfigStore(filepath.Join(tmp, "config.json"))
	fr := search.NewFrecencyTracker(filepath.Join(tmp, "frecency.json"))
	reg := core.NewRegistry(cs, fr)
	reg.Register(screenshot.NewProvider(cs, tmp))

	sc := launcherui.NewSettingsController(cs, reg, launcherui.SettingsHooks{})
	tt := ui.NewTester(sc.View, 960, 680)
	defer tt.Close()
	tt.Advance(0)

	sc.OpenSection("screenshot")
	tt.Advance(16 * time.Millisecond)
	sc.OpenSection("shortcuts")
	tt.Advance(16 * time.Millisecond)

	if unt := tt.Untracked(); len(unt) > 0 {
		t.Fatalf("untracked signal reads in settings screenshot/shortcuts pages: %v", unt)
	}
}
