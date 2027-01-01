package screencap

import (
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestUIElementDetectionAndParentChildStack(t *testing.T) {
	// Build a 600x400 window with a top toolbar (height 40) and left sidebar (width 150).
	img := NewWhiteboard(600, 400, color.NRGBA{R: 25, G: 28, B: 36, A: 255})
	fill := func(r image.Rectangle, c color.NRGBA) {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				img.SetNRGBA(x, y, c)
			}
		}
	}
	fill(image.Rect(0, 0, 600, 40), color.NRGBA{R: 60, G: 70, B: 95, A: 255})
	fill(image.Rect(0, 40, 150, 400), color.NRGBA{R: 40, G: 48, B: 66, A: 255})
	fill(image.Rect(150, 40, 600, 400), color.NRGBA{R: 18, G: 20, B: 28, A: 255})

	winRect := image.Rect(0, 0, 600, 400)
	subs := DetectVisualSubElements(img, winRect, 600, 400, "win-0")
	if len(subs) == 0 {
		t.Fatalf("expected visual sub-elements to be detected inside split window")
	}

	root := []UIElement{{
		ID:       "win-0",
		Title:    "App Window",
		Role:     "window",
		Bounds:   image.Rect(10, 10, 580, 380),
		Depth:    1,
		Children: []UIElement{{ID: "ctrl-1", ParentID: "win-0", Title: "Sidebar", Role: "panel", Bounds: image.Rect(10, 50, 150, 380), Depth: 2}},
	}}
	stack := ElementHitStack(root, 80, 120, 600, 400)
	if len(stack) < 3 {
		t.Fatalf("expected [child, window, screen] hit stack of len >= 3, got %d: %+v", len(stack), stack)
	}
	if stack[0].ID != "ctrl-1" || stack[1].ID != "win-0" || stack[2].Role != "screen" {
		t.Fatalf("unexpected hit stack hierarchy: %+v", stack)
	}
}

func TestScrollStitchVerticalAndHorizontal(t *testing.T) {
	// Create a 120x300 tall pattern image and slice two overlapping 120x160 viewports.
	tall := image.NewNRGBA(image.Rect(0, 0, 120, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 120; x++ {
			tall.SetNRGBA(x, y, color.NRGBA{
				R: uint8((y * 3) % 255),
				G: uint8((x*2 + y*5) % 255),
				B: uint8(((y / 7) * 41) % 255),
				A: 255,
			})
		}
	}
	f1 := Crop(tall, image.Rect(0, 0, 120, 160))
	f2 := Crop(tall, image.Rect(0, 80, 120, 240))

	sess := NewScrollStitchSession(f1, ScrollVertical)
	added := sess.Append(f2)
	if added < 70 || added > 90 {
		t.Fatalf("expected ~80px appended on vertical scroll stitch, got %d (total H=%d)", added, sess.Composite.Bounds().Dy())
	}
	if sess.Frames != 2 {
		t.Fatalf("expected Frames=2, got %d", sess.Frames)
	}
	if !sess.UndoFrame() || sess.Frames != 1 || sess.Composite.Bounds().Dy() != 160 {
		t.Fatalf("expected UndoFrame to restore initial 160px frame, got frames=%d h=%d", sess.Frames, sess.Composite.Bounds().Dy())
	}

	// Horizontal stitch check
	wide := image.NewNRGBA(image.Rect(0, 0, 260, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 260; x++ {
			wide.SetNRGBA(x, y, color.NRGBA{
				R: uint8((x * 5) % 255),
				G: uint8((y*3 + x*2) % 255),
				B: uint8(((x / 9) * 37) % 255),
				A: 255,
			})
		}
	}
	h1 := Crop(wide, image.Rect(0, 0, 160, 100))
	h2 := Crop(wide, image.Rect(70, 0, 230, 100))
	stitchedH, addedW := StitchHorizontal(h1, h2)
	if addedW < 60 || addedW > 80 || stitchedH.Bounds().Dx() < 220 {
		t.Fatalf("expected ~70px appended on horizontal stitch, got addedW=%d totalW=%d", addedW, stitchedH.Bounds().Dx())
	}
}

func TestAnnotationsProFeaturesAndRichText(t *testing.T) {
	base := NewWhiteboard(400, 300, color.NRGBA{R: 30, G: 36, B: 48, A: 255})
	doc := NewDocument(base)

	// Test all arrow styles & directions
	for i, st := range []ArrowStyle{ArrowClassic, ArrowOpen, ArrowDiamond, ArrowBlock, ArrowStealth, ArrowCircle, ArrowHollow} {
		a := doc.Add(Annotation{
			Tool:           ToolArrow,
			Points:         []PointF{{X: 20, Y: float64(20 + i*25)}, {X: 160, Y: float64(20 + i*25)}},
			ArrowStyle:     st,
			ArrowDirection: ArrowBidirectional,
			Pattern:        PatternDashed,
			StrokeWidth:    3,
			Color:          RGBAJSON{R: 239, G: 68, B: 68, A: 255},
		})
		if CanRotate(a.Tool) || doc.RotateBy(a.ID, 15) {
			t.Fatalf("line/arrow tool must not be rotatable")
		}
	}

	// Test freehand marker, ellipse mosaic, ellipse blur, freehand eraser
	doc.Add(Annotation{
		Tool:        ToolMarker,
		BrushShape:  BrushFreehand,
		Points:      []PointF{{X: 180, Y: 40}, {X: 240, Y: 55}, {X: 300, Y: 45}},
		Color:       RGBAJSON{R: 250, G: 204, B: 21, A: 140},
		StrokeWidth: 8,
	})
	doc.Add(Annotation{
		Tool:       ToolMosaic,
		BrushShape: BrushEllipse,
		X:          200, Y: 80, W: 80, H: 60,
		MosaicSize: 8,
	})
	doc.Add(Annotation{
		Tool:       ToolBlur,
		BrushShape: BrushEllipse,
		X:          200, Y: 150, W: 80, H: 60,
		BlurRadius: 4,
	})

	// Test Unicode CJK + Latin text with fill, custom stroke outline, and rotation
	txtAnn := doc.Add(Annotation{
		Tool:         ToolText,
		X:            60, Y: 220,
		Text:         "标注测试 Hello",
		Color:        RGBAJSON{R: 255, G: 255, B: 255, A: 255},
		Filled:       true,
		FillColor:    RGBAJSON{R: 15, G: 23, B: 42, A: 220},
		OutlineColor: RGBAJSON{R: 239, G: 68, B: 68, A: 255},
		OutlineWidth: 2,
		FontScale:    2,
		RotationDeg:  15,
	})
	if !CanRotate(txtAnn.Tool) || !doc.SetRotation(txtAnn.ID, 25) {
		t.Fatalf("expected ToolText to support rotation")
	}

	// Test Resize on rect
	rectAnn := doc.Add(Annotation{Tool: ToolRoundRect, X: 20, Y: 20, W: 60, H: 40, Pattern: PatternDotted})
	if !doc.Resize(rectAnn.ID, 25, 25, 110, 70) {
		t.Fatalf("expected Resize to succeed")
	}

	rendered := doc.Render()
	if rendered.Bounds().Dx() != 400 || rendered.Bounds().Dy() != 300 {
		t.Fatalf("unexpected rendered bounds: %v", rendered.Bounds())
	}

	// Palette pen count 1-5, swatch add/move/remove, opacity scroll step, JSON share
	pal := DefaultPaletteConfig()
	pal.PenCount = 3
	pal.Normalize()
	if pal.EffectivePenCount() != 3 {
		t.Fatalf("expected PenCount=3, got %d", pal.EffectivePenCount())
	}
	if !pal.AddSwatch(color.NRGBA{R: 12, G: 34, B: 56, A: 255}) {
		t.Fatalf("expected AddSwatch to succeed")
	}
	if !pal.MoveSwatch(0, 2) {
		t.Fatalf("expected MoveSwatch to succeed")
	}
	if pal.AdjustOpacity(-25) != 75 {
		t.Fatalf("expected opacity 75, got %d", pal.OpacityPct)
	}
	js, err := pal.ExportPaletteJSON()
	if err != nil {
		t.Fatalf("ExportPaletteJSON: %v", err)
	}
	restored, err := ImportPaletteJSON(js)
	if err != nil || restored.PenCount != 3 || restored.OpacityPct != 75 {
		t.Fatalf("ImportPaletteJSON mismatch: %+v err=%v", restored, err)
	}
}

func TestWebImageAndFileCardAndPinGroupsMultiSelect(t *testing.T) {
	// Generate tiny PNG for data URI and local HTTP fetch test
	sample := NewWhiteboard(32, 24, color.NRGBA{R: 56, G: 189, B: 248, A: 255})
	pngBytes, err := EncodePNG(sample)
	if err != nil {
		t.Fatalf("EncodePNG: %v", err)
	}

	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	if got := ExtractImageURLOrDataURI(`<img src="` + dataURI + `">`); got != dataURI {
		t.Fatalf("ExtractImageURLOrDataURI failed for HTML img")
	}
	if img, err := FetchWebImage(context.Background(), dataURI); err != nil || img.Bounds().Dx() != 32 {
		t.Fatalf("FetchWebImage data URI failed: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer srv.Close()
	imgURL := srv.URL + "/demo.png"
	if ExtractImageURLOrDataURI(imgURL) != imgURL {
		t.Fatalf("ExtractImageURLOrDataURI failed for HTTP .png URL")
	}
	if img, err := FetchWebImage(context.Background(), imgURL); err != nil || img.Bounds().Dy() != 24 {
		t.Fatalf("FetchWebImage HTTP failed: %v", err)
	}

	// Test File Card pin
	tmpFile := filepath.Join(t.TempDir(), "hello.txt")
	_ = os.WriteFile(tmpFile, []byte("line 1\nline 2"), 0o644)
	pm := NewPinManager()
	fp := pm.AddFilePin([]string{tmpFile}, true)
	if fp.Kind != PinFile || fp.SourceImage == nil || !fp.AllWorkspaces {
		t.Fatalf("unexpected FilePin: %+v", fp)
	}

	// Test Pin Group management (create, rename, move, delete) and Multi-Select batch ops
	pm.CreateGroup("Design")
	p1 := pm.AddImagePin("P1", sample)
	p2 := pm.AddColorCardPin(color.NRGBA{R: 255, G: 0, B: 128, A: 255})
	if !pm.RenameGroup("Design", "UI") {
		t.Fatalf("expected RenameGroup Design->UI to succeed")
	}
	if pm.Get(p1.ID).Group != "UI" {
		t.Fatalf("expected p1 migrated to UI group, got %q", pm.Get(p1.ID).Group)
	}
	pm.SelectAll("UI", true)
	if len(pm.SelectedItems()) != 2 {
		t.Fatalf("expected 2 selected items, got %d", len(pm.SelectedItems()))
	}
	if n := pm.UpdateSelected(func(p *PinItem) { p.Grayscale = true; p.AlwaysOnTop = false }); n != 2 {
		t.Fatalf("expected 2 pins batch updated, got %d", n)
	}
	if !pm.Get(p2.ID).Grayscale || pm.Get(p2.ID).AlwaysOnTop {
		t.Fatalf("batch update did not mutate p2: %+v", pm.Get(p2.ID))
	}
	if !pm.SetPinDimensions(p1.ID, 64, 48, true) {
		t.Fatalf("SetPinDimensions failed")
	}
	if !pm.DeleteGroup("UI", false) {
		t.Fatalf("DeleteGroup UI failed")
	}
	if pm.Get(p1.ID).Group != "Default" {
		t.Fatalf("expected p1 fallback to Default after DeleteGroup, got %q", pm.Get(p1.ID).Group)
	}
}

func TestActiveAppIgnoreListMatching(t *testing.T) {
	app := ActiveAppInfo{ProcessName: "Code.exe", WindowTitle: "main.go - Visual Studio Code"}
	if !MatchesIgnoreList(app, []string{"mstsc", "code"}) {
		t.Fatalf("expected case-insensitive process match without .exe")
	}
	if !MatchesIgnoreList(app, []string{"visual studio"}) {
		t.Fatalf("expected window title substring match")
	}
	if MatchesIgnoreList(app, []string{"vlc", "notepad"}) {
		t.Fatalf("unexpected match against unrelated apps")
	}
}
