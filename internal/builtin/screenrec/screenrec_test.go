package screenrec

import (
	"context"
	"image"
	"image/color"
	"sync/atomic"
	"testing"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	pkgrec "github.com/scriptk1d/myL4uncher/pkg/screenrec"
	"github.com/scriptk1d/nothing/ui"
)

type spyOverlayHost struct {
	toggles atomic.Int32
	closes  atomic.Int32
}

func (s *spyOverlayHost) Toggle() { s.toggles.Add(1) }
func (s *spyOverlayHost) Close()  { s.closes.Add(1) }

func TestLocalController_StopAndCancelRecycleLiveAnnotationsAndCloseOverlay(t *testing.T) {
	prov := NewProvider(nil, t.TempDir())
	spy := &spyOverlayHost{}
	prov.SetOverlayHost(spy)
	ctrl := prov.ctrl()

	// Add two live annotations before starting recording.
	ctrl.AddAnnotation(screencap.Annotation{
		Tool:        screencap.ToolRect,
		X:           0.1,
		Y:           0.1,
		W:           0.3,
		H:           0.3,
		Color:       screencap.FromNRGBA(color.NRGBA{R: 255, A: 255}),
		StrokeWidth: 4,
	})
	ctrl.AddAnnotation(screencap.Annotation{
		Tool:        screencap.ToolNumber,
		X:           0.5,
		Y:           0.5,
		Color:       screencap.FromNRGBA(color.NRGBA{G: 255, A: 255}),
		StrokeWidth: 20,
	})
	if items, _, _ := ctrl.AnnotationsSnapshot(); len(items) != 2 {
		t.Fatalf("expected 2 live annotations before recording, got %d", len(items))
	}

	err := ctrl.Start(pkgrec.RecordOptions{
		Mode:      screencap.ModeFullScreen,
		Format:    pkgrec.FormatGIF,
		FPS:       10,
		OutputDir: t.TempDir(),
		FrameSource: func(ctx context.Context, _ screencap.CaptureOptions) (*image.NRGBA, error) {
			return image.NewNRGBA(image.Rect(0, 0, 64, 64)), nil
		},
	})
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	time.Sleep(150 * time.Millisecond)

	// Stop recording: live annotations must be cleared and overlay closed automatically.
	ctrl.Stop()
	if items, _, _ := ctrl.AnnotationsSnapshot(); len(items) != 0 {
		t.Fatalf("expected live annotations recycled to 0 after Stop(), got %d", len(items))
	}
	if spy.closes.Load() < 1 {
		t.Fatalf("expected overlayHost.Close() to be called on Stop(), got %d", spy.closes.Load())
	}

	// Repeat for Cancel(): annotations must also be cleared and overlay closed.
	ctrl.AddAnnotation(screencap.Annotation{
		Tool:        screencap.ToolArrow,
		X:           0.2,
		Y:           0.2,
		W:           0.4,
		H:           0.4,
		Color:       screencap.FromNRGBA(color.NRGBA{B: 255, A: 255}),
		StrokeWidth: 4,
	})
	prevCloses := spy.closes.Load()
	err = ctrl.Start(pkgrec.RecordOptions{
		Mode:      screencap.ModeFullScreen,
		Format:    pkgrec.FormatGIF,
		FPS:       10,
		DelaySec:  5,
		OutputDir: t.TempDir(),
		FrameSource: func(ctx context.Context, _ screencap.CaptureOptions) (*image.NRGBA, error) {
			return image.NewNRGBA(image.Rect(0, 0, 64, 64)), nil
		},
	})
	if err != nil {
		t.Fatalf("Start for Cancel failed: %v", err)
	}
	ctrl.Cancel()
	if items, _, _ := ctrl.AnnotationsSnapshot(); len(items) != 0 {
		t.Fatalf("expected live annotations recycled to 0 after Cancel(), got %d", len(items))
	}
	if spy.closes.Load() <= prevCloses {
		t.Fatalf("expected overlayHost.Close() to be called on Cancel()")
	}
}

func TestScreenRecStudioUI_ZeroUntrackedReadsAndTabSwitch(t *testing.T) {
	dir := t.TempDir()
	cfgStore := store.NewConfigStore(dir)
	prov := NewProvider(cfgStore, dir)
	sess := newScreenRecSession(prov, core.SessionContext{FeatureCode: "screenrec.studio"})
	defer sess.Close()

	tt := ui.NewTester(sess.Render, 1100, 720)
	defer tt.Close()
	tt.Advance(0)
	if unt := tt.Untracked(); len(unt) > 0 {
		t.Fatalf("expected 0 untracked reactive reads on initial Studio render, got %v", unt)
	}

	// Switch left Studio tab from Sources & Audio Mixer -> Encoder & Output and right tab -> Live Annotate.
	sess.leftTabSig.Set("encoder")
	sess.rightTabSig.Set("annotate")
	tt.Advance(0)
	if unt := tt.Untracked(); len(unt) > 0 {
		t.Fatalf("expected 0 untracked reactive reads after switching Studio tabs, got %v", unt)
	}
}
