package screenrec

import (
	"context"
	"image"
	"image/color"
	"image/gif"
	"os"
	"testing"
	"time"

	"github.com/scriptk1d/myL4uncher/pkg/screencap"
)

func TestLiveAnnotationLayer_RealTimeGIFCompositing(t *testing.T) {
	layer := NewLiveAnnotationLayer()
	layer.AddNormalized(screencap.Annotation{
		Tool:        screencap.ToolRect,
		X:           0.1,
		Y:           0.1,
		W:           0.8,
		H:           0.8,
		Filled:      true,
		Color:       screencap.RGBAJSON{R: 255, G: 0, B: 0, A: 255},
		FillColor:   screencap.RGBAJSON{R: 255, G: 0, B: 0, A: 255},
		StrokeWidth: 4,
	})
	if layer.Count() != 1 || !layer.CanUndo() {
		t.Fatalf("expected 1 annotation with Undo available")
	}

	// Verify CompositeOnto actually burns the red annotation onto a dark base frame.
	base := screencap.NewWhiteboard(100, 100, color.NRGBA{R: 10, G: 10, B: 10, A: 255})
	comp := layer.CompositeOnto(base)
	center := comp.NRGBAAt(50, 50)
	if center.R < 200 || center.G > 30 || center.B > 30 {
		t.Fatalf("expected composited red pixel at center, got %+v", center)
	}

	// Verify visibility toggle hides annotations without deleting them.
	layer.SetVisible(false)
	hidden := layer.CompositeOnto(base)
	if c := hidden.NRGBAAt(50, 50); c.R > 30 {
		t.Fatalf("expected original dark pixel when layer hidden, got %+v", c)
	}
	layer.SetVisible(true)

	// Verify end-to-end live GIF recording with SetFrameCompositor.
	tmp := t.TempDir()
	rec := NewRecorder(NewHistoryStore(tmp, 10))
	rec.SetFrameCompositor(layer.CompositeOnto)

	err := rec.Start(RecordOptions{
		Format:    FormatGIF,
		FPS:       10,
		OutputDir: tmp,
		FrameSource: func(_ context.Context, _ screencap.CaptureOptions) (*image.NRGBA, error) {
			return screencap.NewWhiteboard(120, 80, color.NRGBA{R: 15, G: 20, B: 30, A: 255}), nil
		},
	})
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	time.Sleep(250 * time.Millisecond)
	rec.Stop()

	entries := rec.history.List()
	if len(entries) != 1 {
		t.Fatalf("expected 1 recorded GIF entry, got %d", len(entries))
	}
	f, err := os.Open(entries[0].FilePath)
	if err != nil {
		t.Fatalf("open recorded gif: %v", err)
	}
	defer f.Close()
	g, err := gif.DecodeAll(f)
	if err != nil || len(g.Image) == 0 {
		t.Fatalf("decode recorded gif failed: %v", err)
	}
	r, gr, b, _ := g.Image[0].At(60, 40).RGBA()
	if r < 40000 || gr > 15000 || b > 15000 {
		t.Fatalf("expected red annotation burned into recorded GIF frame, got RGBA=(%d,%d,%d)", r, gr, b)
	}

	// Verify Undo / Redo / Clear lifecycle.
	if !layer.Undo() || layer.Count() != 0 {
		t.Fatalf("expected Undo to revert annotation")
	}
	if !layer.Redo() || layer.Count() != 1 {
		t.Fatalf("expected Redo to restore annotation")
	}
	layer.Clear()
	if layer.Count() != 0 {
		t.Fatalf("expected Clear to empty layer")
	}
}

func TestLiveAnnotationLayer_RealPixelMosaicBlurAndText(t *testing.T) {
	// Bright yellow/red checkerboard frame so real mosaic averages to warm orange (never black!).
	frame := image.NewNRGBA(image.Rect(0, 0, 200, 160))
	for y := 0; y < 160; y++ {
		for x := 0; x < 200; x++ {
			if (x/2+y/2)%2 == 0 {
				frame.SetNRGBA(x, y, color.NRGBA{R: 255, G: 220, B: 40, A: 255})
			} else {
				frame.SetNRGBA(x, y, color.NRGBA{R: 245, G: 120, B: 30, A: 255})
			}
		}
	}

	layer := NewLiveAnnotationLayer()
	// Legacy box mosaic with BrushFreehand but empty Points must normalize to BrushRect and render real pixel mosaic.
	layer.AddNormalized(screencap.Annotation{
		Tool:       screencap.ToolMosaic,
		X:          0.1,
		Y:          0.1,
		W:          0.35,
		H:          0.4,
		BrushShape: screencap.BrushFreehand,
		MosaicSize: 12,
	})
	// Freehand mosaic brush stroke.
	layer.AddNormalized(screencap.Annotation{
		Tool:        screencap.ToolMosaic,
		BrushShape:  screencap.BrushFreehand,
		StrokeWidth: 20,
		MosaicSize:  10,
		Points:      []screencap.PointF{{X: 0.6, Y: 0.2}, {X: 0.85, Y: 0.2}},
	})
	// Text annotation that must also be erasable via EraseAtNormalized.
	layer.AddNormalized(screencap.Annotation{
		Tool:       screencap.ToolText,
		X:          0.55,
		Y:          0.65,
		Text:       "DEMO",
		FontSizePx: 20,
		Color:      screencap.RGBAJSON{R: 20, G: 20, B: 20, A: 255},
	})

	comp := layer.CompositeOnto(frame)
	// Inside box mosaic (x=50, y=45): averaged warm color, NOT black!
	p1 := comp.NRGBAAt(50, 45)
	if p1.R < 230 || p1.G < 140 || p1.G > 200 {
		t.Fatalf("expected averaged warm real mosaic pixel (not black), got %+v", p1)
	}
	// Inside freehand mosaic stroke (x=145, y=32): averaged warm color, NOT black!
	p2 := comp.NRGBAAt(145, 32)
	if p2.R < 230 || p2.G < 140 || p2.G > 200 {
		t.Fatalf("expected averaged warm freehand mosaic pixel, got %+v", p2)
	}

	// Verify EraseAtNormalized hits and removes the ToolText annotation.
	if !layer.EraseAtNormalized(0.58, 0.67, 0.03) {
		t.Fatal("expected EraseAtNormalized to hit ToolText annotation")
	}
	if layer.Count() != 2 {
		t.Fatalf("expected 2 remaining annotations after erasing text, got %d", layer.Count())
	}
}
