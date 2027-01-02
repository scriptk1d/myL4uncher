package app

import (
	"image"
	"image/color"
	"testing"

	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	pkgrec "github.com/scriptk1d/myL4uncher/pkg/screenrec"
	"github.com/scriptk1d/nothing/ui"
)

func TestSnipOverlay_ZeroFullRebuildsDuringDragResizeRotateAndScroll(t *testing.T) {
	base := image.NewNRGBA(image.Rect(0, 0, 1920, 1080))
	for y := 0; y < 1080; y += 4 {
		for x := 0; x < 1920; x += 4 {
			base.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 255), G: uint8(y % 255), B: 180, A: 255})
		}
	}
	ss := newSnipOverlaySession(nil, base, image.Rect(0, 0, 1920, 1080), 1.0, nil)
	ss.selLocked = true
	ss.selRect = ui.Rect{X: 100, Y: 100, W: 1200, H: 800}

	// 1. Idle hover inside locked selection (Select tool) must NOT request full-screen repaints.
	ss.activeTool = screencap.ToolSelect
	if ss.onHoverMove(500, 400) {
		t.Fatal("expected idle hover inside locked selection to return needsRepaint=false")
	}
	// Hovering one of the 8 selection handles MUST request repaint (to show loupe + highlight handle).
	if !ss.onHoverMove(100, 100) {
		t.Fatal("expected hovering NW selection handle to return needsRepaint=true")
	}

	// 2. Adding annotations uses incremental O(1) appendRenderedAnnotation (0 full rebuilds).
	ss.activeTool = screencap.ToolRect
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerPress, Button: 0, X: 200, Y: 200})
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerMove, Button: 0, X: 420, Y: 360})
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerRelease, Button: 0, X: 420, Y: 360})
	if len(ss.doc.Annotations) != 1 {
		t.Fatalf("expected 1 rect annotation, got %d", len(ss.doc.Annotations))
	}
	if ss.fullRebuildCount != 0 {
		t.Fatalf("expected 0 full rebuilds on incremental rect commit, got %d", ss.fullRebuildCount)
	}

	// 3. Dragging the selected rect across 30 pointer move events MUST trigger 0 full rebuilds.
	ss.activeTool = screencap.ToolSelect
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerPress, Button: 0, X: 300, Y: 280})
	for i := 1; i <= 30; i++ {
		ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerMove, Button: 0, X: float32(300 + i*3), Y: float32(280 + i*2)})
	}
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerRelease, Button: 0, X: 390, Y: 340})
	if ss.fullRebuildCount != 0 {
		t.Fatalf("expected 0 full rebuilds during 30-step drag move of topmost rect, got %d", ss.fullRebuildCount)
	}

	// 4. Add a Magnifier annotation, pan it 20 steps, and scroll-wheel zoom 8 times -> 0 full rebuilds.
	ss.activeTool = screencap.ToolMagnify
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerPress, Button: 0, X: 600, Y: 300})
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerMove, Button: 0, X: 780, Y: 480})
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerRelease, Button: 0, X: 780, Y: 480})
	if len(ss.doc.Annotations) != 2 {
		t.Fatalf("expected 2 annotations after adding magnifier, got %d", len(ss.doc.Annotations))
	}
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerPress, Button: 0, X: 690, Y: 390})
	if ss.gesture != gesturePanMagnify {
		t.Fatalf("expected gesturePanMagnify inside magnifier lens, got %v", ss.gesture)
	}
	for i := 1; i <= 20; i++ {
		ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerMove, Button: 0, X: float32(690 + i*2), Y: float32(390 - i)})
	}
	ss.onCanvasPointer(ui.PointerEvent{Kind: ui.PointerRelease, Button: 0, X: 730, Y: 370})
	for i := 0; i < 8; i++ {
		ss.onCanvasScroll(ui.ScrollEvent{DY: -1})
	}
	if ss.fullRebuildCount != 0 {
		t.Fatalf("expected 0 full rebuilds during magnifier pan + 8x wheel zoom, got %d", ss.fullRebuildCount)
	}

	// 5. Rotate, Undo, Redo, Delete, Mosaic, Blur, Eraser MUST all trigger 0 full-screen rebuilds in GPU retained-layer mode.
	ss.doc.RotateBy(ss.doc.SelectedID, 15)
	ss.rebuildRenderedBitmap()
	ss.doc.Undo()
	ss.rebuildRenderedBitmap()
	ss.doc.Redo()
	ss.rebuildRenderedBitmap()
	ss.doc.Add(screencap.Annotation{Tool: screencap.ToolMosaic, BrushShape: screencap.BrushRect, X: 140, Y: 140, W: 160, H: 120, MosaicSize: 12})
	ss.doc.Add(screencap.Annotation{Tool: screencap.ToolBlur, BrushShape: screencap.BrushEllipse, X: 320, Y: 140, W: 140, H: 120, BlurRadius: 6})
	ss.doc.Add(screencap.Annotation{Tool: screencap.ToolEraser, BrushShape: screencap.BrushRect, X: 160, Y: 160, W: 60, H: 60, RotationDeg: 20})
	ss.doc.Add(screencap.Annotation{Tool: screencap.ToolText, X: 220, Y: 420, Text: "GPU Accelerated", FontSizePx: 22, TextBold: true, TextItalic: true, RotationDeg: 10})
	if ss.fullRebuildCount != 0 {
		t.Fatalf("expected 0 full rebuilds across rotate/undo/redo/mosaic/blur/eraser/text, got %d", ss.fullRebuildCount)
	}

	// 6. Exercise full headless GPU drawCanvas (baseBmp + GPU annotations + GPU Pixelated loupe).
	tt := ui.NewTester(func() {
		ui.Box().Draw(func(p *ui.Painter, r ui.Rect) {
			ss.drawCanvas(p, r)
		})
	}, 1280, 720)
	tt.Advance(0)
	tt.Close()

	// 7. Verify base image remained strictly immutable.
	if base.NRGBAAt(200, 200).R != uint8(200%255) {
		t.Fatal("expected doc.Base to remain strictly immutable across GPU compositing")
	}
}

func TestRecOverlayHost_RealBackdropMosaicBlurTextMagnifyAndZeroUntracked(t *testing.T) {
	layer := pkgrec.NewLiveAnnotationLayer()
	host := newRecOverlayHost(layer)

	// Attach a bright green desktop backdrop so real Mosaic/Blur/Magnify sample actual screen pixels.
	bg := image.NewNRGBA(image.Rect(0, 0, 640, 480))
	for y := 0; y < 480; y++ {
		for x := 0; x < 640; x++ {
			bg.SetNRGBA(x, y, color.NRGBA{R: 40, G: 220, B: 90, A: 255})
		}
	}
	host.SetBackdrop(bg)

	// Draw freehand mosaic stroke, box blur, magnifier, and text annotation.
	host.toolSig.Set(screencap.ToolMosaic)
	host.effectShapeSig.Set(screencap.BrushFreehand)
	mAnn := host.buildStyledAnnotation(
		screencap.ToolMosaic,
		screencap.PointF{X: 0.2, Y: 0.3},
		screencap.PointF{X: 0.6, Y: 0.3},
		[]screencap.PointF{{X: 0.2, Y: 0.3}, {X: 0.4, Y: 0.3}, {X: 0.6, Y: 0.3}},
	)
	if len(mAnn.Points) != 3 || mAnn.BrushShape != screencap.BrushFreehand || mAnn.StrokeWidth < 12 {
		t.Fatalf("unexpected freehand mosaic annotation: %+v", mAnn)
	}
	layer.AddNormalized(mAnn)

	host.toolSig.Set(screencap.ToolBlur)
	host.effectShapeSig.Set(screencap.BrushRect)
	bAnn := host.buildStyledAnnotation(screencap.ToolBlur, screencap.PointF{X: 0.5, Y: 0.5}, screencap.PointF{X: 0.8, Y: 0.8}, nil)
	layer.AddNormalized(bAnn)

	host.toolSig.Set(screencap.ToolText)
	host.openTextEditor(ui.Point{X: 120, Y: 140}, screencap.PointF{X: 0.2, Y: 0.4})
	host.textDraftSig.Set("录制说明")
	if !host.commitPendingText() {
		t.Fatal("expected pending text annotation to commit")
	}
	if layer.Count() != 3 {
		t.Fatalf("expected 3 live annotations (mosaic, blur, text), got %d", layer.Count())
	}

	// Headless UI test across all new tools verifying zero panics and zero untracked reactive reads.
	tt := ui.NewTester(host.buildView(), 1024, 680)
	defer tt.Close()
	for _, tk := range []screencap.ToolKind{
		screencap.ToolMosaic,
		screencap.ToolBlur,
		screencap.ToolText,
		screencap.ToolMagnify,
		screencap.ToolMarker,
		screencap.ToolNumber,
	} {
		host.toolSig.Set(tk)
		tt.Advance(0)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("expected 0 untracked reactive reads in recOverlayHost, got %v", u)
	}

	// Closing the recording overlay must release the 33MB+ backdrop snapshot and GPU bitmap immediately.
	host.closeMain()
	snapAfter, bmpAfter := host.currentBackdrop()
	if snapAfter != nil || bmpAfter != nil {
		t.Fatalf("expected closeMain to release backdrop snapshot and GPU bitmap, got snap=%v bmp=%v", snapAfter != nil, bmpAfter != nil)
	}
}

func TestSnipOverlay_CloseReleasesGPUTextures(t *testing.T) {
	base := image.NewNRGBA(image.Rect(0, 0, 640, 360))
	ss := newSnipOverlaySession(nil, base, image.Rect(0, 0, 640, 360), 1.0, nil)
	if ss.baseBmp == nil || ss.baseBmpPix == nil || ss.doc == nil {
		t.Fatal("expected baseBmp, baseBmpPix, and doc initialized")
	}
	ss.windows = []screencap.DetectedWindow{{Title: "test", Bounds: image.Rect(0, 0, 100, 100)}}
	ss.elements = []screencap.UIElement{{Bounds: image.Rect(10, 10, 40, 30)}}
	ss.closeOverlay()
	if ss.baseBmp != nil || ss.baseBmpPix != nil || ss.baseBmpSrc != nil || ss.loupeCacheBmp != nil {
		t.Fatal("expected closeOverlay to release all retained GPU bitmaps and base references")
	}
	if ss.doc != nil || ss.windows != nil || ss.elements != nil {
		t.Fatal("expected closeOverlay to release doc, windows, and elements slices")
	}
	// Verify native OS heap trim + GPU release + GC pass runs cleanly without panicking.
	runMemoryReclaimPass()
}
