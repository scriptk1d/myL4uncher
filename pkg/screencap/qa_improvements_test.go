package screencap

import (
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestParseKWinSupportInfo_Plasma6AndWayland(t *testing.T) {
	raw := `
KWin Support Information:
Window: 0x55a1 (WaylandWindow)
  caption: "Browser — Documentation"
  resourceClass: "org.example.browser"
  pid: 4102
  frameGeometry: QRectF(100.0, 80.0 1200.0x800.0)
  minimized: false
  hidden: false
  onAllDesktops: false
  desktops: [1]

Window: 0x55a2 (XdgToplevelWindow)
  caption: "myL4uncher Snip Overlay"
  resourceClass: "myl4uncher"
  pid: 9999
  frameGeometry: QRect(0,0 1920x1080)
  minimized: false

Window: 0x55a3 (WaylandWindow)
  caption: "Terminal"
  resourceClass: "org.example.terminal"
  pid: 4200
  pos: QPoint(240, 160)
  size: QSize(900, 600)
  minimized: false
  hiddenByShowDesktop: false

Window: 0x55a4 (WaylandWindow)
  caption: "Minimized App"
  pid: 4300
  frameGeometry: QRect(10,10 500x400)
  minimized: true
`
	wins := ParseKWinSupportInfo(raw)
	if len(wins) != 3 {
		t.Fatalf("expected 3 non-minimized parsed windows, got %d: %+v", len(wins), wins)
	}
	// ParseKWinSupportInfo reverses KWin's bottom-to-top stacking order so topmost window is index 0.
	if wins[0].PID != 4200 || wins[0].Bounds != image.Rect(240, 160, 1140, 760) {
		t.Fatalf("unexpected topmost parsed window: %+v", wins[0])
	}
	if wins[2].PID != 4102 || wins[2].Bounds != image.Rect(100, 80, 1300, 880) {
		t.Fatalf("unexpected bottommost parsed window: %+v", wins[2])
	}
}

func TestListSystemFontsAndMultilingualBoldItalic(t *testing.T) {
	fonts := ListSystemFonts()
	if len(fonts) == 0 || fonts[0].Name != "Auto" {
		t.Fatalf("expected Auto at index 0 of ListSystemFonts, got %+v", fonts)
	}

	base := NewWhiteboard(420, 160, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	doc := NewDocument(base)
	doc.Add(Annotation{
		Tool:         ToolText,
		X:            20,
		Y:            20,
		Text:         "Hello 中文 日本語 한국어 123",
		Color:        RGBAJSON{R: 220, G: 38, B: 38, A: 255},
		Filled:       true,
		FillColor:    RGBAJSON{R: 20, G: 24, B: 34, A: 230},
		OutlineColor: RGBAJSON{R: 0, G: 0, B: 0, A: 255},
		OutlineWidth: 1,
		FontSizePx:   24,
		FontFamily:   "",
		TextBold:     true,
		TextItalic:   true,
	})
	rendered := doc.Render()
	nonWhite := 0
	for i := 0; i < len(rendered.Pix); i += 4 {
		if rendered.Pix[i] < 250 || rendered.Pix[i+1] < 250 || rendered.Pix[i+2] < 250 {
			nonWhite++
		}
	}
	if nonWhite < 200 {
		t.Fatalf("expected multilingual bold/italic text to render visible pixels, got only %d", nonWhite)
	}
}

func TestBicubicMagnifyAndPanOffset(t *testing.T) {
	// Left half is pure red, right half is pure blue.
	base := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 200; x++ {
			if x < 100 {
				base.SetNRGBA(x, y, color.NRGBA{R: 240, G: 20, B: 20, A: 255})
			} else {
				base.SetNRGBA(x, y, color.NRGBA{R: 20, G: 40, B: 240, A: 255})
			}
		}
	}

	doc := NewDocument(base)
	// Place magnifier on the left (red) side at x=10..70 (center=40).
	added := doc.Add(Annotation{
		Tool:        ToolMagnify,
		X:           10,
		Y:           20,
		W:           60,
		H:           60,
		BrushShape:  BrushRect,
		MagnifyZoom: 2.5,
		Color:       RGBAJSON{R: 255, G: 255, B: 255, A: 255},
	})
	r1 := doc.Render()
	c1 := r1.NRGBAAt(40, 50)
	if c1.R < 200 || c1.B > 60 {
		t.Fatalf("expected unpanned magnifier center to sample red side, got %+v", c1)
	}

	// Pan sampled viewport right by +110px (onto the blue side at x=150) without moving the magnifier frame!
	if !doc.PanMagnifyNoUndo(added.ID, 110, 0) {
		t.Fatalf("expected PanMagnifyNoUndo to succeed")
	}
	r2 := doc.Render()
	c2 := r2.NRGBAAt(40, 50)
	if c2.B < 200 || c2.R > 60 {
		t.Fatalf("expected panned magnifier center to sample blue side, got %+v", c2)
	}
}

func TestSaveImageWithQuality_PNGAndJPEG(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 160, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 160; x++ {
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8((x * 3) % 256),
				G: uint8((y * 5) % 256),
				B: uint8(((x + y) * 7) % 256),
				A: 255,
			})
		}
	}
	dir := t.TempDir()

	pngPath, err := SaveImageWithQuality(img, dir, "shot_png", "png", 100)
	if err != nil {
		t.Fatalf("SaveImageWithQuality PNG failed: %v", err)
	}
	if filepath.Ext(pngPath) != ".png" {
		t.Fatalf("expected .png extension, got %s", pngPath)
	}
	fPNG, err := os.Open(pngPath)
	if err != nil {
		t.Fatalf("open PNG: %v", err)
	}
	if _, err := png.Decode(fPNG); err != nil {
		_ = fPNG.Close()
		t.Fatalf("decode PNG: %v", err)
	}
	_ = fPNG.Close()

	jpgHigh, err := SaveImageWithQuality(img, dir, "shot_q95", "jpg", 95)
	if err != nil {
		t.Fatalf("SaveImageWithQuality JPG 95 failed: %v", err)
	}
	jpgLow, err := SaveImageWithQuality(img, dir, "shot_q55", "jpg", 55)
	if err != nil {
		t.Fatalf("SaveImageWithQuality JPG 55 failed: %v", err)
	}
	stHigh, err := os.Stat(jpgHigh)
	if err != nil {
		t.Fatalf("stat high JPG: %v", err)
	}
	stLow, err := os.Stat(jpgLow)
	if err != nil {
		t.Fatalf("stat low JPG: %v", err)
	}
	fJPG, err := os.Open(jpgLow)
	if err != nil {
		t.Fatalf("open JPG: %v", err)
	}
	if _, err := jpeg.Decode(fJPG); err != nil {
		_ = fJPG.Close()
		t.Fatalf("decode JPG: %v", err)
	}
	_ = fJPG.Close()
	if stLow.Size() >= stHigh.Size() {
		t.Fatalf("expected lower quality JPEG (%d bytes) to be smaller than high quality (%d bytes)", stLow.Size(), stHigh.Size())
	}
}

func TestPinTransparentShadowDefaultAndRenderCacheKey(t *testing.T) {
	base := NewWhiteboard(120, 80, color.NRGBA{R: 40, G: 120, B: 220, A: 255})
	shadowed := ApplyBorderAndShadow(base, DefaultShadowExportStyle())
	if !HasTransparency(shadowed) {
		t.Fatalf("expected shadowed export image to report HasTransparency=true")
	}

	pm := NewPinManager()
	it := pm.AddImagePinAt("shadow", shadowed, 100, 100, 180, 140)
	if it.AlphaBgMode != AlphaBgTransparent {
		t.Fatalf("expected new pin to default to AlphaBgTransparent (no checkerboard), got %q", it.AlphaBgMode)
	}

	// Zoom and opacity changes must preserve RenderCacheKey so GPU texture stays cached.
	key0 := it.RenderCacheKey()
	pm.Update(it.ID, func(p *PinItem) {
		p.ZoomPct = 175
		p.Opacity = 0.72
		p.ScreenX = 320
	})
	itZoomed := pm.Get(it.ID)
	if keyZoom := itZoomed.RenderCacheKey(); keyZoom != key0 {
		t.Fatalf("expected RenderCacheKey stable across zoom/opacity/pos, got %q != %q", keyZoom, key0)
	}

	// Pixel-affecting changes (grayscale/rotate/alpha-bg) must invalidate RenderCacheKey.
	pm.Update(it.ID, func(p *PinItem) {
		p.Grayscale = true
	})
	if keyGray := pm.Get(it.ID).RenderCacheKey(); keyGray == key0 {
		t.Fatalf("expected RenderCacheKey to change when Grayscale toggles")
	}
}
