package screencap

import (
	"context"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
)

func TestWhiteboardAndEffects(t *testing.T) {
	ctx := context.Background()
	res, err := Capture(ctx, CaptureOptions{
		Mode:         ModeWhiteboard,
		BoardWidth:   320,
		BoardHeight:  200,
		BoardColor:   color.NRGBA{R: 40, G: 80, B: 160, A: 255},
		CornerRadius: 16,
	})
	if err != nil {
		t.Fatalf("whiteboard capture failed: %v", err)
	}
	if res.Image.Bounds().Dx() != 320 || res.Image.Bounds().Dy() != 200 {
		t.Fatalf("unexpected dimensions: %v", res.Image.Bounds())
	}
	// Top-left corner pixel must be transparent due to rounded corners.
	if res.Image.NRGBAAt(0, 0).A != 0 {
		t.Fatalf("expected transparent rounded corner pixel, got alpha=%d", res.Image.NRGBAAt(0, 0).A)
	}
	// Center pixel must remain opaque.
	sample := SamplePixel(res.Image, 160, 100)
	if !sample.Valid || sample.Hex != "#2850A0" {
		t.Fatalf("unexpected center pixel sample: %+v", sample)
	}

	framed := ApplyBorderAndShadow(res.Image, DefaultShadowExportStyle())
	if framed.Bounds().Dx() <= 320 || framed.Bounds().Dy() <= 200 {
		t.Fatalf("expected shadow export to expand canvas, got %v", framed.Bounds())
	}

	rot := Rotate90CW(res.Image)
	if rot.Bounds().Dx() != 200 || rot.Bounds().Dy() != 320 {
		t.Fatalf("unexpected rotated bounds: %v", rot.Bounds())
	}
	gray := ToGrayscale(res.Image)
	gc := gray.NRGBAAt(160, 100)
	if gc.R != gc.G || gc.G != gc.B {
		t.Fatalf("expected grayscale pixel, got %+v", gc)
	}
	inv := InvertColors(res.Image)
	ic := inv.NRGBAAt(160, 100)
	if ic.R != 215 || ic.G != 175 || ic.B != 95 {
		t.Fatalf("unexpected inverted pixel: %+v", ic)
	}

	dir := t.TempDir()
	saved, err := SaveImage(framed, dir, "Test_{w}x{h}", "png")
	if err != nil {
		t.Fatalf("SaveImage failed: %v", err)
	}
	if _, err := os.Stat(saved); err != nil {
		t.Fatalf("saved image missing: %v", err)
	}
}

func TestAnnotationDocumentAllToolsUndoRedoAndRefresh(t *testing.T) {
	base := NewWhiteboard(400, 300, color.NRGBA{R: 240, G: 244, B: 250, A: 255})
	doc := NewDocument(base)
	pal := DefaultPaletteConfig()

	// Add representative annotations covering all major Pro tools.
	a1 := doc.Add(Annotation{Tool: ToolRect, X: 20, Y: 20, W: 80, H: 60, Color: FromNRGBA(pal.ColorForTool(ToolRect)), Pattern: PatternDashed, StrokeWidth: 3})
	doc.Add(Annotation{Tool: ToolRoundRect, X: 120, Y: 20, W: 90, H: 60, CornerRadius: 12, Color: FromNRGBA(pal.ColorForTool(ToolRoundRect)), Filled: true, RotationDeg: 15})
	doc.Add(Annotation{Tool: ToolEllipse, X: 230, Y: 20, W: 80, H: 60, Color: FromNRGBA(pal.ColorForTool(ToolEllipse)), Pattern: PatternDotted})
	doc.Add(Annotation{Tool: ToolArrow, Points: []PointF{{20, 120}, {160, 120}}, ArrowStyle: ArrowDiamond, ArrowDirection: ArrowBidirectional, Color: FromNRGBA(pal.ColorForTool(ToolArrow)), StrokeWidth: 4})
	doc.Add(Annotation{Tool: ToolMarker, X: 20, Y: 150, W: 100, H: 30, BrushShape: BrushEllipse, Color: FromNRGBA(pal.ColorForTool(ToolMarker))})
	doc.Add(Annotation{Tool: ToolMosaic, X: 140, Y: 140, W: 60, H: 50, BrushShape: BrushRect, MosaicSize: 8})
	doc.Add(Annotation{Tool: ToolBlur, X: 220, Y: 140, W: 60, H: 50, BrushShape: BrushEllipse, BlurRadius: 4})
	n1 := doc.Add(Annotation{Tool: ToolNumber, X: 320, Y: 160, Color: FromNRGBA(pal.ColorForTool(ToolNumber)), FontScale: 2})
	n2 := doc.Add(Annotation{Tool: ToolNumber, X: 360, Y: 160, Color: FromNRGBA(pal.ColorForTool(ToolNumber)), FontScale: 2})
	doc.Add(Annotation{Tool: ToolMagnify, X: 20, Y: 200, W: 80, H: 80, BrushShape: BrushEllipse, MagnifyZoom: 2.5, Color: FromNRGBA(pal.ColorForTool(ToolMagnify))})
	doc.Add(Annotation{Tool: ToolText, X: 120, Y: 220, Text: "PRO LABEL", Filled: true, FillColor: RGBAJSON{R: 20, G: 24, B: 32, A: 220}, OutlineColor: RGBAJSON{R: 0, G: 0, B: 0, A: 255}, OutlineWidth: 1, Color: FromNRGBA(pal.ColorForTool(ToolText)), FontScale: 2})

	if n1.StepNumber != 1 || n2.StepNumber != 2 {
		t.Fatalf("expected auto-incrementing step numbers 1,2 got %d,%d", n1.StepNumber, n2.StepNumber)
	}

	// Free select hit-test + move + rotate.
	if hit := doc.HitTest(50, 50); hit != a1.ID {
		t.Fatalf("expected hit on rect ID %d, got %d", a1.ID, hit)
	}
	if !doc.MoveBy(a1.ID, 10, 15) {
		t.Fatalf("MoveBy failed")
	}
	if !doc.RotateBy(a1.ID, 30) {
		t.Fatalf("RotateBy failed")
	}

	rendered := doc.Render()
	if rendered.Bounds() != base.Bounds() {
		t.Fatalf("rendered bounds mismatch")
	}

	// Refresh base image must keep all annotations intact.
	annCount := len(doc.Annotations)
	newBase := NewWhiteboard(400, 300, color.NRGBA{R: 30, G: 32, B: 44, A: 255})
	doc.RefreshBaseImage(newBase)
	if len(doc.Annotations) != annCount {
		t.Fatalf("RefreshBaseImage lost annotations: want %d, got %d", annCount, len(doc.Annotations))
	}

	// Undo/Redo parity.
	if !doc.Undo() || !doc.Redo() {
		t.Fatalf("Undo/Redo roundtrip failed")
	}

	// Palette reorder & JSON share roundtrip.
	if !pal.MoveSwatch(0, 3) {
		t.Fatalf("MoveSwatch failed")
	}
	raw, err := pal.ExportPaletteJSON()
	if err != nil {
		t.Fatalf("ExportPaletteJSON failed: %v", err)
	}
	restored, err := ImportPaletteJSON(raw)
	if err != nil || len(restored.Swatches) != len(pal.Swatches) {
		t.Fatalf("ImportPaletteJSON failed: %v", err)
	}
}

func TestPinManagerGroupsSoloAndHistory(t *testing.T) {
	pm := NewPinManager()
	img := NewWhiteboard(120, 80, color.NRGBA{R: 56, G: 189, B: 248, A: 255})
	p1 := pm.AddImagePin("First", img)
	pm.CreateGroup("Design")
	p2 := pm.AddColorCardPin(color.NRGBA{R: 168, G: 85, B: 247, A: 255})

	if len(pm.Items("")) != 2 || len(pm.Items("Design")) != 1 {
		t.Fatalf("unexpected pin group counts")
	}

	// Solo mode isolates p2 and restores visibility when toggled off.
	if !pm.ToggleSolo(p2.ID) {
		t.Fatalf("expected Solo mode active")
	}
	if pm.Get(p1.ID).Visible || !pm.Get(p2.ID).Visible {
		t.Fatalf("Solo mode visibility mismatch")
	}
	if pm.ToggleSolo(p2.ID) {
		t.Fatalf("expected Solo mode deactivated")
	}
	if !pm.Get(p1.ID).Visible {
		t.Fatalf("expected p1 visibility restored after Solo exit")
	}

	// Effective image transforms (thumbnail, grayscale, rotate).
	pm.Update(p1.ID, func(it *PinItem) {
		it.RotationSteps = 1
		it.Grayscale = true
		it.ThumbnailMode = true
		it.ThumbnailW = 100
		it.ThumbnailH = 60
	})
	eff := pm.Get(p1.ID).EffectiveImage()
	if eff.Bounds().Dx() != 100 || eff.Bounds().Dy() != 60 {
		t.Fatalf("unexpected thumbnail dimensions: %v", eff.Bounds())
	}

	// History persistence & replay.
	hs := NewHistoryStore(filepath.Join(t.TempDir(), "hist"), 5)
	entry, err := hs.Record(img, ModeRegion, "test", nil)
	if err != nil {
		t.Fatalf("history Record failed: %v", err)
	}
	hs2 := NewHistoryStore(filepath.Dir(entry.ImagePath), 5)
	if len(hs2.List()) != 1 {
		t.Fatalf("expected 1 persisted history entry, got %d", len(hs2.List()))
	}
	reloaded, err := hs2.LoadImage(hs2.List()[0])
	if err != nil || reloaded.Bounds() != image.Rect(0, 0, 120, 80) {
		t.Fatalf("history reload failed: %v", err)
	}
}
