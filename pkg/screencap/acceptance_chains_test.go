package screencap

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func buildTestAnimatedGIF(t *testing.T) []byte {
	t.Helper()
	pal := color.Palette{
		color.NRGBA{0, 0, 0, 0},
		color.NRGBA{255, 0, 0, 255},
		color.NRGBA{0, 255, 0, 255},
		color.NRGBA{0, 0, 255, 255},
	}
	f0 := image.NewPaletted(image.Rect(0, 0, 20, 20), pal)
	f1 := image.NewPaletted(image.Rect(0, 0, 20, 20), pal)
	f2 := image.NewPaletted(image.Rect(0, 0, 20, 20), pal)
	for y := 0; y < 20; y++ {
		for x := 0; x < 20; x++ {
			f0.SetColorIndex(x, y, 1)
			f1.SetColorIndex(x, y, 2)
			f2.SetColorIndex(x, y, 3)
		}
	}
	var buf bytes.Buffer
	err := gif.EncodeAll(&buf, &gif.GIF{
		Image:    []*image.Paletted{f0, f1, f2},
		Delay:    []int{10, 20, 30},
		Disposal: []byte{gif.DisposalNone, gif.DisposalBackground, gif.DisposalPrevious},
		Config:   image.Config{Width: 20, Height: 20, ColorModel: pal},
	})
	if err != nil {
		t.Fatalf("encode gif: %v", err)
	}
	return buf.Bytes()
}

// TestAcceptanceChain_TransparentContent verifies Chain 2:
// Transparent whiteboard -> text stroke & blur -> rounded/border/shadow export -> pin alpha background switch & export.
func TestAcceptanceChain_TransparentContent(t *testing.T) {
	wb := NewTransparentWhiteboard(160, 120)
	if wb.NRGBAAt(10, 10).A != 0 {
		t.Fatalf("expected fully transparent whiteboard, got alpha=%d", wb.NRGBAAt(10, 10).A)
	}

	doc := NewDocument(wb)
	// Text with outline + background fill disabled so interior remains transparent outside glyph strokes.
	doc.Add(Annotation{
		Tool:         ToolText,
		X:            20,
		Y:            20,
		Text:         "OK",
		Color:        RGBAJSON{R: 255, G: 80, B: 80, A: 255},
		OutlineColor: RGBAJSON{R: 0, G: 0, B: 0, A: 255},
		OutlineWidth: 2,
		FontScale:    2,
	})
	// Blur region in a separate corner.
	doc.Add(Annotation{
		Tool:       ToolBlur,
		X:          100,
		Y:          70,
		W:          30,
		H:          30,
		BrushShape: BrushRect,
		BlurRadius: 4,
	})
	rendered := doc.Render()
	// Unannotated interior corner must stay pure alpha=0 (no checkerboard contamination).
	if px := rendered.NRGBAAt(5, 110); px.A != 0 {
		t.Fatalf("transparent whiteboard leaked alpha=%d at unannotated pixel", px.A)
	}

	// Rounded corners + border + shadow export must keep interior transparent (C16/C23/C24).
	style := DefaultShadowExportStyle()
	style.CornerRadius = 12
	style.BorderWidth = 2
	style.BorderColor = color.NRGBA{R: 255, G: 255, B: 255, A: 200}
	exported := ApplyBorderAndShadow(rendered, style)
	if exported.Bounds().Dx() <= rendered.Bounds().Dx() || exported.Bounds().Dy() <= rendered.Bounds().Dy() {
		t.Fatalf("expected shadow/border export to expand canvas, got %v vs %v", exported.Bounds(), rendered.Bounds())
	}
	// Outer corner of the expanded canvas must stay transparent.
	if exported.NRGBAAt(0, 0).A != 0 {
		t.Fatalf("expected outer shadow canvas corner to stay transparent, got alpha=%d", exported.NRGBAAt(0, 0).A)
	}
	// Unannotated pixel inside the original transparent whiteboard interior must remain transparent (not filled by BorderColor!).
	pad := style.Padding
	if style.ShadowRadius > 0 && pad < style.ShadowRadius+absInt(style.ShadowOffset.Y) {
		pad = style.ShadowRadius + absInt(style.ShadowOffset.Y) + 4
	}
	interiorX := pad + style.BorderWidth + 5
	interiorY := pad + style.BorderWidth + 100
	if got := exported.NRGBAAt(interiorX, interiorY); got.A != 0 {
		t.Fatalf("transparent interior contaminated by border/shadow: got %+v at (%d,%d)", got, interiorX, interiorY)
	}

	// Pin background toggle: display shows checkerboard/white, while default ExportImage(false) keeps RGBA alpha=0 (P14).
	pm := NewPinManager()
	pin := pm.AddImagePin("transparent", exported)
	pm.Update(pin.ID, func(p *PinItem) { p.AlphaBgMode = AlphaBgCheckerboard })
	disp := pm.Get(pin.ID).DisplayImage()
	exp := pm.Get(pin.ID).ExportImage(false)
	if disp.NRGBAAt(0, 0).A != 255 {
		t.Fatalf("expected display image with checkerboard to have opaque preview pixel, got alpha=%d", disp.NRGBAAt(0, 0).A)
	}
	if exp.NRGBAAt(0, 0).A != 0 {
		t.Fatalf("expected ExportImage(false) to preserve alpha=0 without checkerboard contamination, got %+v", exp.NRGBAAt(0, 0))
	}

	// Saving as PNG preserves alpha; saving as JPEG composites transparent background cleanly onto white (C16/C23).
	tmpDir := t.TempDir()
	pngPath, err := SaveImage(exp, tmpDir, "trans_out", "png")
	if err != nil {
		t.Fatalf("save png: %v", err)
	}
	fPNG, err := os.Open(pngPath)
	if err != nil {
		t.Fatalf("open png: %v", err)
	}
	defer fPNG.Close()
	decPNG, err := png.Decode(fPNG)
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}
	if _, _, _, a := decPNG.At(0, 0).RGBA(); a != 0 {
		t.Fatalf("expected saved PNG to keep alpha=0 at (0,0), got %d", a)
	}

	jpgPath, err := SaveImage(exp, tmpDir, "trans_out", "jpg")
	if err != nil {
		t.Fatalf("save jpg: %v", err)
	}
	fJPG, err := os.Open(jpgPath)
	if err != nil {
		t.Fatalf("open jpg: %v", err)
	}
	defer fJPG.Close()
	decJPG, err := jpeg.Decode(fJPG)
	if err != nil {
		t.Fatalf("decode jpg: %v", err)
	}
	r, g, b, _ := decJPG.At(0, 0).RGBA()
	if r < 60000 || g < 60000 || b < 60000 {
		t.Fatalf("expected JPEG fallback for transparent corner to composite over white, got rgb=(%d,%d,%d)", r>>8, g>>8, b>>8)
	}
}

// TestAcceptanceChain_PinLifecycleAndBackup verifies Chain 3:
// Groups, reordering, multi-select, fixed/free thumbnails, Solo, hide/restore, click-through recovery,
// closed restore queue vs permanent destroy, GIF playback, inverse-mapped rotated crop/sampling, and atomic backup/restore.
func TestAcceptanceChain_PinLifecycleAndBackup(t *testing.T) {
	pm := NewPinManager()
	pm.CreateGroup("Work")
	pm.CreateGroup("Ref")
	if !pm.ReorderGroup(2, 1) {
		t.Fatalf("expected ReorderGroup(2, 1) to succeed")
	}
	grps, active := pm.Groups()
	if len(grps) != 3 || grps[1] != "Ref" || active != "Ref" {
		t.Fatalf("unexpected groups after reorder: %v active=%s", grps, active)
	}

	// Build a quadrant-colored 100x80 image so rotation/flip inverse coordinate sampling is verifiable.
	img := image.NewNRGBA(image.Rect(0, 0, 100, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 100; x++ {
			switch {
			case x < 50 && y < 40:
				img.SetNRGBA(x, y, color.NRGBA{255, 0, 0, 255}) // TL = Red
			case x >= 50 && y < 40:
				img.SetNRGBA(x, y, color.NRGBA{0, 255, 0, 255}) // TR = Green
			case x < 50 && y >= 40:
				img.SetNRGBA(x, y, color.NRGBA{0, 0, 255, 255}) // BL = Blue
			default:
				img.SetNRGBA(x, y, color.NRGBA{255, 255, 0, 255}) // BR = Yellow
			}
		}
	}

	p1 := pm.AddImagePinAt("quad", img, 120, 140, 100, 80)
	p2 := pm.AddImagePinAt("hidden_before", img, 300, 140, 100, 80)
	pm.Update(p2.ID, func(p *PinItem) { p.Visible = false; p.AlwaysOnTop = false })

	// Editable Color Card (P18) with multi-format parsing.
	cc := pm.AddColorCardPin(color.NRGBA{R: 56, G: 189, B: 248, A: 255})
	pm.Update(cc.ID, func(p *PinItem) {
		if !p.SetColorText("rgb(16, 185, 129)") {
			t.Fatalf("failed to parse rgb() color text")
		}
	})
	if got := pm.Get(cc.ID).FormattedColor(); got != "rgb(16, 185, 129)" {
		t.Fatalf("expected rgb formatted color, got %q", got)
	}

	// GIF Pin playback, speed, frame stepping (P19).
	gifPin, err := pm.AddGIFPin("anim.gif", buildTestAnimatedGIF(t))
	if err != nil {
		t.Fatalf("AddGIFPin failed: %v", err)
	}
	if len(gifPin.Frames) != 3 {
		t.Fatalf("expected 3 GIF frames, got %d", len(gifPin.Frames))
	}
	if idx := pm.StepFrame(gifPin.ID, 1); idx != 1 {
		t.Fatalf("expected frame index 1, got %d", idx)
	}
	if !pm.ToggleAnimPause(gifPin.ID) {
		t.Fatalf("expected GIF to become paused")
	}
	if sp := pm.SetAnimSpeed(gifPin.ID, 10.0); sp != 4.0 {
		t.Fatalf("expected speed clamped to 4.0, got %v", sp)
	}

	// Shared Document annotation on Pin + inverse coordinate sampling after 90° CW + FlipH (P03/P08/P21).
	pm.Update(p1.ID, func(p *PinItem) {
		p.Document().Add(Annotation{
			Tool:        ToolRect,
			X:           10,
			Y:           10,
			W:           20,
			H:           20,
			Color:       RGBAJSON{R: 255, G: 255, B: 255, A: 255},
			StrokeWidth: 2,
		})
		p.RotationSteps = 1 // 90 CW: original TL (red) moves to TR; then FlipH moves TR back to TL!
		p.FlipH = true
		p.Opacity = 0.25 // Must NOT affect SampleSourcePixel!
	})
	sample, srcPt, ok := pm.Get(p1.ID).SampleSourcePixel(5, 5, 80, 100)
	if !ok || !sample.Valid {
		t.Fatalf("expected valid inverse-mapped sample")
	}
	// After 90° CW + FlipH, window (5, 5) maps near original (5, 5) = Red quadrant!
	if srcPt.X >= 50 || srcPt.Y >= 40 || sample.RGBA.R != 255 || sample.RGBA.A != 255 {
		t.Fatalf("inverse mapping mismatch: srcPt=%v sample=%+v", srcPt, sample)
	}

	// Fixed thumbnail -> exit restores exact pre-thumbnail size/position/zoom (P04/P07).
	pm.Update(p1.ID, func(p *PinItem) { p.ZoomPct = 150; p.ScreenX = 222; p.ScreenY = 333 })
	if !pm.ToggleFixedThumbnail(p1.ID, 120) {
		t.Fatalf("expected entering fixed thumbnail")
	}
	if pm.ToggleFixedThumbnail(p1.ID, 120) {
		t.Fatalf("expected exiting fixed thumbnail")
	}
	restoredP1 := pm.Get(p1.ID)
	if restoredP1.ZoomPct != 150 || restoredP1.ScreenX != 222 || restoredP1.ScreenY != 333 {
		t.Fatalf("pre-thumbnail state not restored: zoom=%d pos=(%d,%d)", restoredP1.ZoomPct, restoredP1.ScreenX, restoredP1.ScreenY)
	}

	// Solo mode + exiting Solo must NOT show previously hidden p2 (P12).
	if !pm.ToggleSolo(p1.ID) {
		t.Fatalf("expected Solo mode active")
	}
	if pm.Get(gifPin.ID).Visible || !pm.Get(p1.ID).Visible {
		t.Fatalf("Solo isolation failed")
	}
	if pm.ToggleSolo(p1.ID) {
		t.Fatalf("expected Solo mode off")
	}
	if pm.Get(p2.ID).Visible {
		t.Fatalf("exiting Solo overwrote prior hidden state of p2!")
	}
	if !pm.Get(gifPin.ID).Visible {
		t.Fatalf("exiting Solo did not restore visible gifPin")
	}

	// Click-through global recovery & ToggleAllVisible preserving prior hidden p2 (P20).
	pm.Update(p1.ID, func(p *PinItem) { p.ClickThrough = true })
	if n := pm.DisableAllClickThrough(); n != 1 || pm.Get(p1.ID).ClickThrough {
		t.Fatalf("DisableAllClickThrough failed: n=%d", n)
	}
	pm.ToggleAllVisible() // hide all
	if pm.Get(p1.ID).Visible {
		t.Fatalf("ToggleAllVisible(hide) left p1 visible")
	}
	pm.ToggleAllVisible() // restore prior visibility
	if !pm.Get(p1.ID).Visible || pm.Get(p2.ID).Visible {
		t.Fatalf("ToggleAllVisible(restore) corrupted visibility: p1=%v p2=%v", pm.Get(p1.ID).Visible, pm.Get(p2.ID).Visible)
	}

	// ClosePin -> RestoreLastClosed vs DestroyPin (P20).
	if !pm.ClosePin(cc.ID) || pm.ClosedCount() != 1 || pm.Get(cc.ID) != nil {
		t.Fatalf("ClosePin failed")
	}
	// Put p1 far off-screen to test unplugged-monitor clamping during RestoreBackup (P22).
	pm.Update(p1.ID, func(p *PinItem) { p.ScreenX = 5000; p.ScreenY = 3000 })

	backupDir := t.TempDir()
	if err := pm.SaveBackup(backupDir); err != nil {
		t.Fatalf("SaveBackup failed: %v", err)
	}

	// Restore into a fresh PinManager on a single 1920x1080 display (simulating unplugged 2nd monitor).
	pm2 := NewPinManager()
	restoredCnt, warns, err := pm2.RestoreBackup(backupDir, []image.Rectangle{image.Rect(0, 0, 1920, 1080)})
	if err != nil {
		t.Fatalf("RestoreBackup failed: %v", err)
	}
	if restoredCnt < 3 || len(warns) != 0 {
		t.Fatalf("unexpected restore count=%d warns=%v", restoredCnt, warns)
	}
	g2, act2 := pm2.Groups()
	if len(g2) != 3 || g2[1] != "Ref" || act2 != "Ref" {
		t.Fatalf("group order not restored: %v active=%s", g2, act2)
	}
	rp1 := pm2.Get(p1.ID)
	if rp1 == nil || rp1.ScreenX >= 1920 || rp1.ScreenY >= 1080 {
		t.Fatalf("off-screen pin not clamped onto active display: %+v", rp1)
	}
	if rp1.Doc == nil || len(rp1.Doc.Annotations) != 1 {
		t.Fatalf("pin annotations not restored from docs/<id>.json")
	}
	if pm2.Get(p2.ID).Visible {
		t.Fatalf("restored hidden pin became visible")
	}
	// Restore closed color card from persisted restore queue!
	reopened := pm2.RestoreLastClosed()
	if reopened == nil || reopened.ID != cc.ID || reopened.FormattedColor() != "rgb(16, 185, 129)" {
		t.Fatalf("closed restore queue not persisted/reopened cleanly: %+v", reopened)
	}
	// DestroyPin bypasses restore queue permanently.
	if !pm2.DestroyPin(reopened.ID) || pm2.ClosedCount() != 0 {
		t.Fatalf("DestroyPin should permanently remove without queueing")
	}

	// Boundary test: corrupt pins.json produces an error cleanly without panicking (P22).
	corruptDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(corruptDir, "pins.json"), []byte("{not valid json"), 0o600)
	pm3 := NewPinManager()
	if _, _, err := pm3.RestoreBackup(corruptDir, nil); err == nil {
		t.Fatalf("expected error on corrupt pins.json")
	}
}

// TestAcceptanceChain_ExternalAppAndAnnotations covers C27 argv handling + A01-A25 freehand eraser/single-step undo.
func TestAcceptanceChain_ExternalAppAndAnnotations(t *testing.T) {
	// C27: Spaces & Unicode in path, argv execution without shell concatenation, launch failure, and temp cleanup.
	tmpDir := t.TempDir()
	uniPath := filepath.Join(tmpDir, "测试 截图 image.png")
	if err := os.WriteFile(uniPath, []byte("png"), 0o600); err != nil {
		t.Fatalf("write temp: %v", err)
	}
	// Launch failure on nonexistent executable returns error cleanly.
	if err := SendToExternalAppWithOptions(context.Background(), uniPath, "/nonexistent-binary-xyz {file}", true, false); err == nil {
		t.Fatalf("expected error when external binary does not exist")
	}
	if runtime.GOOS != "windows" {
		// Verify argv array passes spaces & Unicode intact AND cleans up temp file when requested.
		marker := filepath.Join(tmpDir, "copied_out.png")
		cmdTpl := `cp "{file}" "` + marker + `"`
		if err := SendToExternalAppWithOptions(context.Background(), uniPath, cmdTpl, true, true); err != nil {
			t.Fatalf("SendToExternalAppWithOptions cp failed: %v", err)
		}
		if _, err := os.Stat(marker); err != nil {
			t.Fatalf("expected external command to receive exact Unicode path with spaces: %v", err)
		}
		if _, err := os.Stat(uniPath); !os.IsNotExist(err) {
			t.Fatalf("expected temp file cleanup after wait=true, cleanupTemp=true")
		}
	}

	// A07/A18/A25: Freehand eraser default + single-point dab + BeginEdit single-step undo!
	base := NewWhiteboard(120, 120, color.NRGBA{R: 240, G: 240, B: 240, A: 255})
	doc := NewDocument(base)
	rectAnn := doc.Add(Annotation{
		Tool:        ToolRect,
		X:           20,
		Y:           20,
		W:           60,
		H:           60,
		Color:       RGBAJSON{R: 220, G: 30, B: 30, A: 255},
		Filled:      true,
		StrokeWidth: 2,
	})
	// Dragging with BeginEdit + multiple MoveByNoUndo calls must collapse into ONE undo step!
	doc.BeginEdit()
	for i := 0; i < 15; i++ {
		doc.MoveByNoUndo(rectAnn.ID, 1, 1)
	}
	if doc.Annotations[0].X != 35 {
		t.Fatalf("expected X=35 after 15px drag, got %v", doc.Annotations[0].X)
	}
	if !doc.Undo() {
		t.Fatalf("expected single Undo to succeed")
	}
	if doc.Annotations[0].X != 20 {
		t.Fatalf("expected single Undo to revert entire drag back to X=20, got %v", doc.Annotations[0].X)
	}

	// Freehand eraser default on ToolEraser + single-point erase restores base pixel at (50, 50).
	_ = doc.Add(Annotation{
		Tool:        ToolEraser,
		Points:      []PointF{{X: 50, Y: 50}},
		StrokeWidth: 20,
	})
	if doc.Annotations[len(doc.Annotations)-1].BrushShape != BrushFreehand {
		t.Fatalf("expected ToolEraser to default to BrushFreehand, got %v", doc.Annotations[len(doc.Annotations)-1].BrushShape)
	}
	out := doc.Render()
	erasedPx := out.NRGBAAt(50, 50)
	if erasedPx.R != 240 || erasedPx.G != 240 || erasedPx.B != 240 {
		t.Fatalf("expected single-point freehand eraser to restore base pixel (240,240,240), got %+v", erasedPx)
	}

	// Arrow SetEndpointNoUndo moves endpoint smoothly without corrupting undo stack.
	arrAnn := doc.Add(Annotation{
		Tool:        ToolArrow,
		Points:      []PointF{{X: 10, Y: 10}, {X: 80, Y: 60}},
		Color:       RGBAJSON{R: 0, G: 120, B: 255, A: 255},
		StrokeWidth: 3,
	})
	doc.BeginEdit()
	doc.SetEndpointNoUndo(arrAnn.ID, 1, PointF{X: 95, Y: 25})
	doc.SetEndpointNoUndo(arrAnn.ID, 1, PointF{X: 100, Y: 30})
	if doc.Selected().Points[1].X != 100 || doc.Selected().Points[1].Y != 30 {
		t.Fatalf("SetEndpointNoUndo did not update endpoint: %+v", doc.Selected().Points)
	}
	doc.Undo()
	if doc.Selected().Points[1].X != 80 || doc.Selected().Points[1].Y != 60 {
		t.Fatalf("single Undo did not revert endpoint drag: %+v", doc.Selected().Points)
	}

	// SaveImage to non-writable path fails cleanly without leaving temp files (C11/C12).
	if _, err := SaveImage(base, filepath.Join(tmpDir, "missing\x00bad"), "x", "png"); err == nil {
		t.Fatalf("expected SaveImage to reject invalid path")
	}
	// ParseColorText covers #RGB, #RRGGBB, #RRGGBBAA, rgb, rgba, hsl and rejects junk (P18).
	for _, sample := range []string{"#f0a", "#112233", "#11223380", "rgb(10, 20, 30)", "rgba(10, 20, 30, 0.5)", "hsl(120, 100%, 50%)"} {
		if _, _, ok := ParseColorText(sample); !ok {
			t.Fatalf("expected ParseColorText(%q) to succeed", sample)
		}
	}
	if _, _, ok := ParseColorText("not-a-color"); ok || strings.Contains(FormatColor(color.NRGBA{1, 2, 3, 255}, "hex"), "NaN") {
		t.Fatalf("expected invalid color text to fail cleanly")
	}
}
