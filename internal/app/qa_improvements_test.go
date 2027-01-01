package app

import (
	"image"
	"image/color"
	"reflect"
	"testing"
	"time"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	"github.com/scriptk1d/nothing/ui"
)

func TestStripInternalLaunchArgs(t *testing.T) {
	in := []string{"myl4uncher", "--relaunch-wait-pid", "4242", "snip", "--copy"}
	got := StripInternalLaunchArgs(in)
	want := []string{"myl4uncher", "snip", "--copy"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("StripInternalLaunchArgs(%v) = %v, want %v", in, got, want)
	}
}

func TestSnipOverlay_CtrlArrowFourEdgeAdjustment(t *testing.T) {
	base := screencap.NewWhiteboard(1000, 800, color.NRGBA{R: 240, G: 240, B: 240, A: 255})
	ss := newSnipOverlaySession(nil, base, image.Rect(0, 0, 1000, 800), 1.0, nil)
	ss.selRect = ui.Rect{X: 200, Y: 200, W: 300, H: 200}
	ss.selLocked = true

	// Plain arrow moves the whole selection box by 1px.
	ss.onKey(ui.KeyEvent{Key: ui.KeyRight})
	if ss.selRect != (ui.Rect{X: 201, Y: 200, W: 300, H: 200}) {
		t.Fatalf("expected plain Right to move box +1px, got %+v", ss.selRect)
	}

	// Ctrl + Left/Right/Up/Down expands each matching edge outward by 1px.
	ss.onKey(ui.KeyEvent{Key: ui.KeyLeft, Mods: ui.Ctrl})
	if ss.selRect != (ui.Rect{X: 200, Y: 200, W: 301, H: 200}) {
		t.Fatalf("expected Ctrl+Left to expand left edge -1px, got %+v", ss.selRect)
	}
	ss.onKey(ui.KeyEvent{Key: ui.KeyRight, Mods: ui.Ctrl})
	if ss.selRect != (ui.Rect{X: 200, Y: 200, W: 302, H: 200}) {
		t.Fatalf("expected Ctrl+Right to expand right edge +1px, got %+v", ss.selRect)
	}
	ss.onKey(ui.KeyEvent{Key: ui.KeyUp, Mods: ui.Ctrl})
	if ss.selRect != (ui.Rect{X: 200, Y: 199, W: 302, H: 201}) {
		t.Fatalf("expected Ctrl+Up to expand top edge -1px, got %+v", ss.selRect)
	}
	ss.onKey(ui.KeyEvent{Key: ui.KeyDown, Mods: ui.Ctrl})
	if ss.selRect != (ui.Rect{X: 200, Y: 199, W: 302, H: 202}) {
		t.Fatalf("expected Ctrl+Down to expand bottom edge +1px, got %+v", ss.selRect)
	}

	// Ctrl + Shift + Arrow shrinks the matching edge inward by 1px.
	ss.onKey(ui.KeyEvent{Key: ui.KeyRight, Mods: ui.Ctrl | ui.Shift})
	if ss.selRect != (ui.Rect{X: 200, Y: 199, W: 301, H: 202}) {
		t.Fatalf("expected Ctrl+Shift+Right to pull right edge inward -1px, got %+v", ss.selRect)
	}
	ss.onKey(ui.KeyEvent{Key: ui.KeyLeft, Mods: ui.Ctrl | ui.Shift})
	if ss.selRect != (ui.Rect{X: 201, Y: 199, W: 300, H: 202}) {
		t.Fatalf("expected Ctrl+Shift+Left to pull left edge inward +1px, got %+v", ss.selRect)
	}
	ss.stopAutoQRScan()
}

func TestSnipOverlay_MagnifierInteriorPanAndSteplessWheel(t *testing.T) {
	base := screencap.NewWhiteboard(800, 600, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	ss := newSnipOverlaySession(nil, base, image.Rect(0, 0, 800, 600), 1.0, nil)
	ss.selRect = ui.Rect{X: 50, Y: 50, W: 700, H: 500}
	ss.selLocked = true
	ss.activeTool = screencap.ToolMagnify

	// Draw a 120x100 magnifier box at (200, 200)..(320, 300).
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerPress, Button: 0, X: 200, Y: 200})
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerMove, Button: 0, X: 320, Y: 300})
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerRelease, Button: 0, X: 320, Y: 300})
	sel := ss.doc.Selected()
	if sel == nil || sel.Tool != screencap.ToolMagnify {
		t.Fatalf("expected newly drawn ToolMagnify to be selected")
	}

	// Scroll wheel steplessly adjusts MagnifyZoom in place (2.5 -> 2.7).
	origZoom := sel.MagnifyZoom
	if !ss.onCanvasScroll(ui.ScrollEvent{DY: -1}) {
		t.Fatalf("expected scroll up to increase MagnifyZoom")
	}
	sel = ss.doc.Selected()
	if sel.MagnifyZoom <= origZoom {
		t.Fatalf("expected MagnifyZoom > %.2f, got %.2f", origZoom, sel.MagnifyZoom)
	}

	// Clicking inside the magnifier interior starts gesturePanMagnify and pans sampled offset opposite to drag.
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerPress, Button: 0, X: 260, Y: 250})
	if ss.gesture != gesturePanMagnify {
		t.Fatalf("expected clicking inside magnifier interior to start gesturePanMagnify, got %v", ss.gesture)
	}
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerMove, Button: 0, X: 287, Y: 223})
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerRelease, Button: 0, X: 287, Y: 223})
	sel = ss.doc.Selected()
	if sel.MagnifyOffsetX >= 0 || sel.MagnifyOffsetY <= 0 {
		t.Fatalf("expected pan right+up to shift source offset negative-X/positive-Y, got (%.2f, %.2f)", sel.MagnifyOffsetX, sel.MagnifyOffsetY)
	}
	if sel.X != 200 || sel.Y != 200 {
		t.Fatalf("panning magnifier interior must not move its frame, got (%.1f, %.1f)", sel.X, sel.Y)
	}

	// Clicking near the outer rim (away from corner/midpoint resize handles) moves the magnifier frame itself.
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerPress, Button: 0, X: 204, Y: 225})
	if ss.gesture != gestureMoveAnn {
		t.Fatalf("expected clicking near magnifier border to start gestureMoveAnn, got %v", ss.gesture)
	}
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerRelease, Button: 0, X: 204, Y: 225})

	// Stepless wheel works for Text, Number, and Shape tools too.
	ss.doc.SelectedID = 0
	ss.activeTool = screencap.ToolText
	origText := ss.textFontDIP
	ss.onCanvasScroll(ui.ScrollEvent{DY: -1})
	if ss.textFontDIP != origText+2 {
		t.Fatalf("expected stepless text font step +2, got %.1f -> %.1f", origText, ss.textFontDIP)
	}
	ss.activeTool = screencap.ToolRect
	origStroke := ss.strokeWidthDIP
	ss.onCanvasScroll(ui.ScrollEvent{DY: -1})
	if ss.strokeWidthDIP <= origStroke {
		t.Fatalf("expected stepless stroke width increase from %.1f, got %.1f", origStroke, ss.strokeWidthDIP)
	}
	ss.stopAutoQRScan()
}

func TestSnipOverlay_DimmedAreaPlacementAndAutoQR(t *testing.T) {
	// Draw a crisp QR code in the center of a 600x500 canvas.
	base := screencap.NewWhiteboard(600, 500, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	qrWriter := qrcode.NewQRCodeWriter()
	bm, err := qrWriter.Encode("https://example.com/myl4-qr-test", gozxing.BarcodeFormat_QR_CODE, 180, 180, nil)
	if err != nil {
		t.Fatalf("encode test QR: %v", err)
	}
	for y := 0; y < bm.GetHeight(); y++ {
		for x := 0; x < bm.GetWidth(); x++ {
			if bm.Get(x, y) {
				base.SetNRGBA(160+x, 120+y, color.NRGBA{R: 0, G: 0, B: 0, A: 255})
			}
		}
	}

	ss := newSnipOverlaySession(nil, base, image.Rect(0, 0, 600, 500), 1.0, nil)
	ss.selRect = ui.Rect{X: 140, Y: 100, W: 220, H: 220}
	ss.selLocked = true

	// Info bar placement must stay strictly above selRect (in top dimmed strip), never occluding selRect.
	bx, by := ss.computeDimmedAreaPlacement(240, 28, true)
	if by+28 > ss.selRect.Y {
		t.Fatalf("expected top info bar strictly in dimmed area above selRect.Y=%.1f, got by=%.1f (bx=%.1f)", ss.selRect.Y, by, bx)
	}

	// Result card must also stay outside selRect (above or right dimmed area).
	rx, ry := ss.computeDimmedAreaPlacement(180, 140, false)
	overlapsSel := rx < ss.selRect.X+ss.selRect.W && rx+180 > ss.selRect.X && ry < ss.selRect.Y+ss.selRect.H && ry+140 > ss.selRect.Y
	if overlapsSel {
		t.Fatalf("expected result card to stay outside capture selRect=%+v, got (%.1f, %.1f)", ss.selRect, rx, ry)
	}

	// Auto-QR scan should automatically detect the QR payload inside selRect.
	ss.scheduleAutoQRScan()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ss.currentAutoQR() != "" {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if got := ss.currentAutoQR(); got != "https://example.com/myl4-qr-test" {
		t.Fatalf("expected auto-QR to decode payload, got %q", got)
	}
	ss.stopAutoQRScan()
}

func TestSnipOverlay_DecoupledTextEditorSignal(t *testing.T) {
	base := screencap.NewWhiteboard(400, 300, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	ss := newSnipOverlaySession(nil, base, image.Rect(0, 0, 400, 300), 1.0, nil)
	ss.selRect = ui.Rect{X: 20, Y: 20, W: 360, H: 260}
	ss.selLocked = true

	ss.openTextEditor(ui.Point{X: 100, Y: 100}, 0, "")
	revBefore := ss.textEditSig.Peek()
	ss.bumpToolbar()
	ss.bumpToolbar()
	if ss.textEditSig.Peek() != revBefore {
		t.Fatalf("bumping toolbarSig must never bump textEditSig (breaks Wayland IME)")
	}
	ss.textDraftSig.Set("中文标注")
	ss.commitPendingText()
	if ss.textEditing {
		t.Fatalf("expected commitPendingText to close text editor")
	}
	if len(ss.doc.Annotations) != 1 || ss.doc.Annotations[0].Text != "中文标注" {
		t.Fatalf("expected committed multilingual text annotation, got %+v", ss.doc.Annotations)
	}
}
