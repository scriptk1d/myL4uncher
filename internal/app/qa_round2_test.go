package app

import (
	"image"
	"image/color"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	pkgrec "github.com/scriptk1d/myL4uncher/pkg/screenrec"
	"github.com/scriptk1d/nothing/ui"
)

func TestSnipOverlay_EightHandleHoverShowsPixelLoupeAndSnapsAnchor(t *testing.T) {
	base := image.NewNRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			base.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 255), G: uint8(y % 255), B: 128, A: 255})
		}
	}
	ss := newSnipOverlaySession(nil, base, image.Rect(0, 0, 800, 600), 1.0, nil)
	ss.selLocked = true
	ss.selRect = ui.Rect{X: 100, Y: 120, W: 300, H: 200}
	ss.hasMouse = true

	// Inside the locked selection away from handles -> loupe stays hidden.
	ss.mouseX, ss.mouseY = 250, 220
	if ss.shouldShowMagnifierLoupe() {
		t.Fatal("expected magnifier loupe hidden while hovering interior of locked selection")
	}

	// Hovering over each of the 8 selection resize handles MUST reveal the pixel loupe
	// and snap its sample focus to that exact handle's pixel coordinate.
	cases := []struct {
		name  string
		mx    float32
		my    float32
		wantH snipHandle
		wantX float32
		wantY float32
	}{
		{"NW", 101, 121, handleNW, 100, 120},
		{"N", 250, 121, handleN, 250, 120},
		{"NE", 399, 121, handleNE, 400, 120},
		{"E", 399, 220, handleE, 400, 220},
		{"SE", 399, 319, handleSE, 400, 320},
		{"S", 250, 319, handleS, 250, 320},
		{"SW", 101, 319, handleSW, 100, 320},
		{"W", 101, 220, handleW, 100, 220},
	}
	for _, tc := range cases {
		ss.mouseX, ss.mouseY = tc.mx, tc.my
		if !ss.shouldShowMagnifierLoupe() {
			t.Fatalf("%s: expected pixel-matrix magnifier loupe visible when hovering selection handle", tc.name)
		}
		fx, fy, h := ss.loupeFocusDIP()
		if h != tc.wantH {
			t.Fatalf("%s: expected handle %v, got %v", tc.name, tc.wantH, h)
		}
		if fx != tc.wantX || fy != tc.wantY {
			t.Fatalf("%s: expected snapped anchor (%.0f,%.0f), got (%.0f,%.0f)", tc.name, tc.wantX, tc.wantY, fx, fy)
		}
	}
}

func TestSnipOverlay_FontDropdownSelectAndPersist(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfgStore := store.NewConfigStore(cfgPath)
	t.Cleanup(func() { _ = cfgStore.Flush() })

	host := newSnipOverlayHost(SnipHostDeps{ConfigStore: cfgStore})
	base := image.NewNRGBA(image.Rect(0, 0, 640, 480))
	ss := newSnipOverlaySession(host, base, image.Rect(0, 0, 640, 480), 1.0, nil)

	ss.toggleFontPicker()
	if !ss.fontPickerOpen {
		t.Fatal("expected font picker dropdown to open on toggle")
	}
	if len(ss.fontOptions) == 0 || ss.fontOptions[0].Name != "Auto" {
		t.Fatalf("expected Auto at index 0 of system font options, got %+v", ss.fontOptions)
	}

	// Escape closes the font picker without closing the whole snip session.
	handled, rebuild := ss.onKey(ui.KeyEvent{Key: ui.KeyEscape})
	if !handled || !rebuild || ss.fontPickerOpen {
		t.Fatalf("expected Escape to close font dropdown cleanly, handled=%v rebuild=%v open=%v", handled, rebuild, ss.fontPickerOpen)
	}

	// Selecting a font updates session state and persists into ConfigStore.
	chosen := "DejaVu Sans"
	if len(ss.fontOptions) > 1 {
		chosen = ss.fontOptions[1].Name
	}
	ss.toggleFontPicker()
	ss.selectFontFamily(chosen)
	if ss.fontPickerOpen {
		t.Fatal("expected font dropdown to close after selection")
	}
	if ss.fontFamily != chosen {
		t.Fatalf("expected session fontFamily=%q, got %q", chosen, ss.fontFamily)
	}
	if got := cfgStore.Get().Screenshot.TextFontFamily; got != chosen {
		t.Fatalf("expected persisted TextFontFamily=%q, got %q", chosen, got)
	}

	// Headless UI test: open Text tool + font picker and verify dropdown renders without panic.
	ss.selLocked = true
	ss.selRect = ui.Rect{X: 40, Y: 40, W: 360, H: 240}
	ss.activeTool = screencap.ToolText
	ss.toggleFontPicker()
	tester := ui.NewTester(ss.buildView(), 640, 480)
	defer tester.Close()
	if !ss.fontPickerOpen {
		t.Fatal("expected font picker open during headless render")
	}
}

func TestRecHudHost_SyncIsNonBlockingAndCoalescesSnapshots(t *testing.T) {
	hud := newRecHudHost(nil, nil)

	blockCh := make(chan struct{})
	var mu sync.Mutex
	dispatched := 0
	var lastSeen pkgrec.StatusSnapshot
	hud.dispatchFn = func(fn func()) {
		<-blockCh
		fn()
		mu.Lock()
		dispatched++
		lastSeen = hud.snapSig.Peek()
		mu.Unlock()
	}
	hud.SetEnabled(false) // prevent opening real desktop windows in headless test

	// Firing 25 rapid status snapshots while the main thread is busy MUST NOT block the caller.
	start := time.Now()
	for i := 1; i <= 25; i++ {
		hud.Sync(pkgrec.StatusSnapshot{
			State:      pkgrec.StateRecording,
			FrameCount: i,
		})
	}
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("hud.Sync blocked caller for %v (expected non-blocking coalesced dispatch)", elapsed)
	}

	close(blockCh)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		fc := lastSeen.FrameCount
		mu.Unlock()
		if fc == 25 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	if lastSeen.FrameCount != 25 {
		t.Fatalf("expected latest snapshot FrameCount=25 to be delivered, got %d", lastSeen.FrameCount)
	}
	if dispatched > 5 {
		t.Fatalf("expected rapid snapshots to coalesce aggressively, dispatched=%d times for 25 calls", dispatched)
	}
}

func TestSnipOverlay_EnterKeyCopiesToClipboardByDefault(t *testing.T) {
	base := image.NewNRGBA(image.Rect(0, 0, 640, 480))
	ss := newSnipOverlaySession(nil, base, image.Rect(0, 0, 640, 480), 1.0, nil)
	ss.selLocked = true
	ss.selRect = ui.Rect{X: 80, Y: 60, W: 240, H: 180}

	var gotAction string
	var gotW, gotH int
	ss.onTestComplete = func(action string, img *image.NRGBA, _ image.Rectangle) {
		gotAction = action
		if img != nil {
			gotW, gotH = img.Bounds().Dx(), img.Bounds().Dy()
		}
	}

	handled, _ := ss.onKey(ui.KeyEvent{Key: ui.KeyEnter})
	if !handled {
		t.Fatal("expected Enter key to be handled")
	}
	if gotAction != "copy" || gotW != 240 || gotH != 180 {
		t.Fatalf("expected Enter to commitCopy 240x180, got action=%q size=%dx%d", gotAction, gotW, gotH)
	}

	// Verify numpad Enter (KeyUnknown + CodeNumpadEnter) also commits copy on a fresh session.
	ss2 := newSnipOverlaySession(nil, base, image.Rect(0, 0, 640, 480), 1.0, nil)
	ss2.selLocked = true
	ss2.selRect = ui.Rect{X: 80, Y: 60, W: 240, H: 180}
	gotAction = ""
	ss2.onTestComplete = func(action string, _ *image.NRGBA, _ image.Rectangle) {
		gotAction = action
	}
	handled, _ = ss2.onKey(ui.KeyEvent{Code: ui.CodeNumpadEnter})
	if !handled || gotAction != "copy" {
		t.Fatalf("expected CodeNumpadEnter to commitCopy, handled=%v action=%q", handled, gotAction)
	}
}

func TestSnipOverlay_NumberStylesAndCrispLoupeBitmap(t *testing.T) {
	base := image.NewNRGBA(image.Rect(0, 0, 640, 480))
	for y := 0; y < 480; y++ {
		for x := 0; x < 640; x++ {
			base.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 255), G: uint8(y % 255), B: 90, A: 255})
		}
	}
	ss := newSnipOverlaySession(nil, base, image.Rect(0, 0, 640, 480), 1.0, nil)
	ss.selLocked = true
	ss.selRect = ui.Rect{X: 100, Y: 100, W: 260, H: 180}
	ss.activeTool = screencap.ToolNumber
	ss.numberStyle = screencap.NumberHollowCircle

	// Place a hollow-circle step badge and verify it preserves NumberStyle.
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerPress, Button: 0, X: 160, Y: 150})
	if len(ss.doc.Annotations) != 1 || ss.doc.Annotations[0].NumberStyle != screencap.NumberHollowCircle {
		t.Fatalf("expected placed ToolNumber with NumberHollowCircle, got %+v", ss.doc.Annotations)
	}

	// Switching style updates the selected badge in-place.
	ss.numberStyle = screencap.NumberPin
	ss.applyStyleToSelectedAnnotation()
	if ss.doc.Annotations[0].NumberStyle != screencap.NumberPin {
		t.Fatalf("expected selected ToolNumber updated to NumberPin, got %+v", ss.doc.Annotations[0].NumberStyle)
	}

	// Crisp 1:1 square-pixel loupe bitmap builds and caches cleanly for 8-handle alignment.
	selImg := ss.dipRectToImageRect(ss.selRect)
	bmp1 := ss.buildLoupeBitmap(base, 100, 100, 15, 11, 10, true, true, true, selImg, color.NRGBA{R: 56, G: 189, B: 248, A: 255})
	bmp2 := ss.buildLoupeBitmap(base, 100, 100, 15, 11, 10, true, true, true, selImg, color.NRGBA{R: 56, G: 189, B: 248, A: 255})
	if bmp1 == nil || bmp1 != bmp2 {
		t.Fatal("expected crisp loupe bitmap to build and hit cache for identical coordinates")
	}
}

func TestRecOverlayHost_RichToolsSizingEraserAndReactivity(t *testing.T) {
	layer := pkgrec.NewLiveAnnotationLayer()
	host := newRecOverlayHost(layer)

	if !host.fullscreenSig.Peek() {
		t.Fatal("expected live recording annotation overlay to default to fullscreen mode")
	}
	if !host.adjustActiveSize(1) || host.strokeWidthSig.Peek() != 5.0 {
		t.Fatalf("expected strokeWidth to increment from 4 to 5, got %v", host.strokeWidthSig.Peek())
	}
	host.toolSig.Set(screencap.ToolNumber)
	host.numberStyleSig.Set(screencap.NumberHollowCircle)
	if !host.adjustActiveSize(1) || host.numberDiamSig.Peek() != 26.0 {
		t.Fatalf("expected numberDiam to increment from 24 to 26, got %v", host.numberDiamSig.Peek())
	}
	ann := host.buildStyledAnnotation(screencap.ToolNumber, screencap.PointF{X: 0.5, Y: 0.5}, screencap.PointF{X: 0.5, Y: 0.5}, nil)
	if ann.NumberStyle != screencap.NumberHollowCircle || ann.StrokeWidth != 26.0 {
		t.Fatalf("unexpected styled number annotation: %+v", ann)
	}
	layer.AddNormalized(ann)
	if layer.Count() != 1 {
		t.Fatalf("expected 1 annotation in live layer, got %d", layer.Count())
	}
	if !layer.EraseAtNormalized(0.5, 0.5, 0.03) || layer.Count() != 0 {
		t.Fatalf("expected Eraser to remove hit annotation, remaining=%d", layer.Count())
	}
	if !layer.Undo() || layer.Count() != 1 {
		t.Fatalf("expected Undo to restore erased annotation, count=%d", layer.Count())
	}

	// Render full upgraded overlay headlessly and verify zero untracked reactive signal reads.
	tt := ui.NewTester(host.buildView(), 1280, 720)
	defer tt.Close()
	tt.Advance(0)
	if unt := tt.Untracked(); len(unt) > 0 {
		t.Fatalf("upgraded live recording overlay has untracked signal reads: %v", unt)
	}
}
