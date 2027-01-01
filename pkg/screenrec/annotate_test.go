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
