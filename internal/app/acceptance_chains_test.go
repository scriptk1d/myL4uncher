package app

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	"github.com/scriptk1d/nothing/desktop"
	"github.com/scriptk1d/nothing/ui"
)

// TestAcceptanceChain_CaptureWorkflowAndDirectManipulation verifies Chain 1 + interaction bugfixes:
// Mixed-DPI HiDPI coordinates -> element parent/child step -> custom dimension input -> px/dip toggle without drift ->
// aspect ratio -> smooth diagonal arrow + direct endpoint handle drag + single-step undo -> freehand eraser default ->
// physical-pixel nudge -> unified CommitCapture (including failed save NOT polluting history!).
func TestAcceptanceChain_CaptureWorkflowAndDirectManipulation(t *testing.T) {
	// Simulate 2x HiDPI 1920x1080 physical capture on a 960x540 DIP display.
	frozen := screencap.NewWhiteboard(1920, 1080, color.NRGBA{R: 30, G: 36, B: 48, A: 255})
	hist := screencap.NewHistoryStore(t.TempDir(), 20)
	pins := screencap.NewPinManager()
	saveDir := t.TempDir()

	host := newSnipOverlayHost(SnipHostDeps{
		Pins:    pins,
		History: hist,
		SaveDir: func() string { return saveDir },
	})
	ss := newSnipOverlaySession(host, frozen, image.Rect(0, 0, 960, 540), 2.0, nil)
	ss.canvasW, ss.canvasH = 960, 540

	// 1. Element parent/child hierarchy stepping via mouse wheel (C17).
	// UIElement.Bounds are in display-local logical DIPs.
	ss.elements = []screencap.UIElement{
		{
			ID:     "parent",
			Title:  "Panel",
			Role:   "window",
			Bounds: image.Rect(50, 50, 400, 300),
			Children: []screencap.UIElement{
				{ID: "child", ParentID: "parent", Title: "Button", Role: "control", Bounds: image.Rect(100, 100, 180, 140), Depth: 1},
			},
		},
	}
	ss.updateHoverWindow(120, 120)
	if len(ss.hoverStack) < 2 {
		t.Fatalf("expected parent+child hoverStack, got %d", len(ss.hoverStack))
	}
	if !ss.onCanvasScroll(ui.ScrollEvent{DY: -1}) {
		t.Fatalf("expected wheel up to step element hierarchy")
	}

	// 2. Lock selection via reverse rubber-band drag (C01 boundary: bottom-right to top-left).
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerPress, Button: 0, X: 500, Y: 400})
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerMove, Button: 0, X: 100, Y: 100})
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerRelease, Button: 0, X: 100, Y: 100})
	if !ss.selLocked || ss.selRect.X != 100 || ss.selRect.Y != 100 || ss.selRect.W != 400 || ss.selRect.H != 300 {
		t.Fatalf("reverse drag failed: locked=%v rect=%+v", ss.selLocked, ss.selRect)
	}

	// 3. Custom dimension input + px/dip toggle round-trip without altering selection (C19/C20).
	ss.openDimEditor()
	ss.dimWSig.Set("600") // 600 physical px = 300 DIP on 2x scale
	ss.dimHSig.Set("400") // 400 physical px = 200 DIP on 2x scale
	ss.applyDimEditor()
	origSel := ss.selRect
	ss.onKey(ui.KeyEvent{Key: ui.KeyU}) // px -> dip
	ss.onKey(ui.KeyEvent{Key: ui.KeyU}) // dip -> px
	if ss.selRect != origSel {
		t.Fatalf("toggling px/dip altered selection: before=%+v after=%+v", origSel, ss.selRect)
	}

	// 4. Precision physical-pixel nudge: 1 tap right moves by 1 physical px = 0.5 DIP on 2x HiDPI (C09).
	ss.onKey(ui.KeyEvent{Key: ui.KeyRight})
	if ss.selRect.X != origSel.X+0.5 {
		t.Fatalf("expected 1 physical px nudge (0.5 DIP at 2x), got dx=%v", ss.selRect.X-origSel.X)
	}

	// 5. Draw diagonal Arrow and IMMEDIATELY drag its tip endpoint handle WITHOUT switching to ToolSelect!
	ss.activeTool = screencap.ToolArrow
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerPress, Button: 0, X: 150, Y: 150})
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerMove, Button: 0, X: 250, Y: 220})
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerRelease, Button: 0, X: 250, Y: 220})
	if len(ss.doc.Annotations) != 1 || ss.doc.SelectedID == 0 {
		t.Fatalf("expected committed & selected arrow, got len=%d sel=%d", len(ss.doc.Annotations), ss.doc.SelectedID)
	}
	// Grab tip endpoint at DIP (250, 220) while ToolArrow is STILL active!
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerPress, Button: 0, X: 250, Y: 220})
	if ss.gesture != gestureDragEndpoint || ss.dragEndpointIdx != 1 {
		t.Fatalf("expected direct endpoint handle drag while ToolArrow active, got gesture=%v idx=%d", ss.gesture, ss.dragEndpointIdx)
	}
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerMove, Button: 0, X: 300, Y: 180})
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerMove, Button: 0, X: 320, Y: 160})
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerRelease, Button: 0, X: 320, Y: 160})
	if pt := ss.doc.Selected().Points[1]; pt.X != 640 || pt.Y != 320 {
		t.Fatalf("endpoint drag did not update physical point to (640,320), got %+v", pt)
	}
	// Single Ctrl+Z reverts the entire endpoint drag in ONE step!
	ss.onKey(ui.KeyEvent{Key: ui.KeyZ, Mods: ui.Ctrl})
	if pt := ss.doc.Selected().Points[1]; pt.X != 500 || pt.Y != 440 {
		t.Fatalf("single Ctrl+Z did not revert endpoint drag back to (500,440), got %+v", pt)
	}

	// 6. Eraser defaults to BrushFreehand, accepts single-point click, and leaves SelectedID == 0 (no selection box!).
	ss.activeTool = screencap.ToolEraser
	if ss.brushShapeFor(screencap.ToolEraser) != screencap.BrushFreehand {
		t.Fatalf("expected ToolEraser default BrushFreehand, got %v", ss.brushShapeFor(screencap.ToolEraser))
	}
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerPress, Button: 0, X: 200, Y: 180})
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerMove, Button: 0, X: 230, Y: 190})
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerRelease, Button: 0, X: 230, Y: 190})
	if len(ss.doc.Annotations) != 2 || ss.doc.Annotations[1].BrushShape != screencap.BrushFreehand {
		t.Fatalf("expected freehand eraser annotation, got %+v", ss.doc.Annotations)
	}
	if ss.doc.SelectedID != 0 {
		t.Fatalf("freehand eraser should not leave a selection box, got SelectedID=%d", ss.doc.SelectedID)
	}

	// 7. Unified CommitCapture: failed quick-save must NOT pollute History (C12/C28)!
	ss.cliOutputPath = filepath.Join(saveDir, "bad\x00file.png")
	if err := ss.CommitCapture(DestQuickSave); err == nil {
		t.Fatalf("expected CommitCapture(DestQuickSave) to fail on invalid output path")
	}
	if len(hist.List()) != 0 {
		t.Fatalf("failed CommitCapture polluted History with %d entries", len(hist.List()))
	}

	// 8. Valid quick-save succeeds, creates file, records History, and remembers LastSelection!
	outFile := filepath.Join(saveDir, "capture_ok.png")
	ss.cliOutputPath = outFile
	if err := ss.CommitCapture(DestQuickSave); err != nil {
		t.Fatalf("expected valid CommitCapture(DestQuickSave) to succeed: %v", err)
	}
	if _, err := os.Stat(outFile); err != nil {
		t.Fatalf("expected output file %s to exist: %v", outFile, err)
	}
	if len(hist.List()) != 1 {
		t.Fatalf("expected 1 history entry after successful commit, got %d", len(hist.List()))
	}
	if _, ok := host.LastSelection(); !ok {
		t.Fatalf("expected host.LastSelection() to be recorded after successful commit")
	}
}

// TestHotCornersMultiMonitorSeamRejection verifies O01: interior monitor seams never trigger hot corners.
func TestHotCornersMultiMonitorSeamRejection(t *testing.T) {
	displays := []desktop.Display{
		{Bounds: desktop.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080}},
		{Bounds: desktop.Rectangle{X: 1920, Y: 0, Width: 1920, Height: 1080}},
	}
	// Outer top-left of left monitor -> cornerTopLeft!
	if c := detectOuterScreenCorner(desktop.Point{X: 2, Y: 2}, displays, 6); c != cornerTopLeft {
		t.Fatalf("expected outer top-left corner, got %v", c)
	}
	// Outer top-right of right monitor -> cornerTopRight!
	if c := detectOuterScreenCorner(desktop.Point{X: 3838, Y: 2}, displays, 6); c != cornerTopRight {
		t.Fatalf("expected outer top-right corner, got %v", c)
	}
	// Interior seam (top-right of left monitor at X=1918, Y=2) -> MUST be cornerNone!
	if c := detectOuterScreenCorner(desktop.Point{X: 1918, Y: 2}, displays, 6); c != cornerNone {
		t.Fatalf("interior seam on left monitor falsely triggered corner %v", c)
	}
	// Interior seam (top-left of right monitor at X=1922, Y=2) -> MUST be cornerNone!
	if c := detectOuterScreenCorner(desktop.Point{X: 1922, Y: 2}, displays, 6); c != cornerNone {
		t.Fatalf("interior seam on right monitor falsely triggered corner %v", c)
	}
}

// TestDelayedSnipCancellation verifies C04: delayed snip countdown can be cancelled cleanly before firing.
func TestDelayedSnipCancellation(t *testing.T) {
	host := newSnipOverlayHost(SnipHostDeps{})
	host.StartSnipWithOptions(SnipLaunchOptions{DelaySec: 5})
	if !host.IsDelayPending() {
		t.Fatalf("expected pending delay timer")
	}
	if !host.CancelPendingDelay() {
		t.Fatalf("expected CancelPendingDelay to return true")
	}
	if host.IsDelayPending() {
		t.Fatalf("expected delay timer to be cleared after cancellation")
	}
}

// TestLiveArrowVectorPreviewNoPanic verifies that smooth vector ui.Path arrow/line/brush previews
// render cleanly across all 7 arrow styles, 3 directions, and 3 stroke patterns.
func TestLiveArrowVectorPreviewNoPanic(t *testing.T) {
	frozen := screencap.NewWhiteboard(400, 300, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	ss := newSnipOverlaySession(nil, frozen, image.Rect(0, 0, 400, 300), 1.0, nil)
	ss.selLocked = true
	ss.selRect = ui.Rect{X: 10, Y: 10, W: 380, H: 280}
	ss.gesture = gestureDrawAnn
	ss.pressX, ss.pressY = 40, 40
	ss.currX, ss.currY = 260, 190
	ss.mouseX, ss.mouseY = 260, 190
	ss.hasMouse = true

	styles := []screencap.ArrowStyle{
		screencap.ArrowClassic, screencap.ArrowOpen, screencap.ArrowDiamond,
		screencap.ArrowBlock, screencap.ArrowStealth, screencap.ArrowCircle, screencap.ArrowHollow,
	}
	dirs := []screencap.ArrowDirection{
		screencap.ArrowForward, screencap.ArrowReverse, screencap.ArrowBidirectional,
	}
	pats := []screencap.StrokePattern{
		screencap.PatternSolid, screencap.PatternDashed, screencap.PatternDotted,
	}
	for _, st := range styles {
		for _, dir := range dirs {
			for _, pat := range pats {
				ss.activeTool = screencap.ToolArrow
				ss.arrowStyle = st
				ss.arrowDir = dir
				ss.pattern = pat
				tester := ui.NewTester(ss.buildView(), 400, 300)
				tester.Close()
			}
		}
	}
}
