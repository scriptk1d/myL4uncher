package screenrec

import (
	"context"
	"image"
	"image/color"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/scriptk1d/myL4uncher/pkg/screencap"
)

func TestRecorder_InstantStopCancelsInFlightFrameGrab(t *testing.T) {
	dir := t.TempDir()
	rec := NewRecorder(nil)

	var statesMu sync.Mutex
	var states []RecordState
	rec.SetCallbacks(func(snap StatusSnapshot) {
		statesMu.Lock()
		states = append(states, snap.State)
		statesMu.Unlock()
	}, nil)

	var calls atomic.Int32
	secondStarted := make(chan struct{}, 1)
	img := image.NewNRGBA(image.Rect(0, 0, 64, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 40, G: 120, B: 220, A: 255})
		}
	}

	err := rec.Start(RecordOptions{
		Mode:      screencap.ModeFullScreen,
		Format:    FormatGIF,
		FPS:       20,
		Quality:   QualityLow,
		DelaySec:  0,
		OutputDir: dir,
		FrameSource: func(ctx context.Context, _ screencap.CaptureOptions) (*image.NRGBA, error) {
			n := calls.Add(1)
			if n == 1 {
				return img, nil
			}
			select {
			case secondStarted <- struct{}{}:
			default:
			}
			// Simulate a slow capture backend that would otherwise hang 5 seconds.
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(5 * time.Second):
				return img, nil
			}
		},
	})
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	select {
	case <-secondStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for second frame capture to start")
	}

	stopStart := time.Now()
	rec.Stop()
	stopDur := time.Since(stopStart)
	if stopDur > 800*time.Millisecond {
		t.Fatalf("Stop() took %v; expected instant cancellation of in-flight grab (<800ms)", stopDur)
	}

	snap := rec.Snapshot()
	if snap.State != StateIdle {
		t.Fatalf("expected StateIdle after Stop, got %s", snap.State)
	}
	if snap.LastError != "" {
		t.Fatalf("unexpected recording error after instant Stop: %s", snap.LastError)
	}
	st, err := os.Stat(snap.OutputPath)
	if err != nil || st.Size() == 0 {
		t.Fatalf("expected valid non-empty GIF output at %q, err=%v", snap.OutputPath, err)
	}

	statesMu.Lock()
	sawFinalizing := false
	for _, s := range states {
		if s == StateFinalizing {
			sawFinalizing = true
			break
		}
	}
	statesMu.Unlock()
	if !sawFinalizing {
		t.Fatalf("expected immediate StateFinalizing transition on Stop, got states=%v", states)
	}
}

func TestLockCaptureOptions_LocksActiveWindowOnce(t *testing.T) {
	resolvedCalls := 0
	lockedRect := image.Rect(120, 80, 920, 680)
	got := lockCaptureOptions(RecordOptions{
		Mode:          screencap.ModeActiveWindow,
		DisplayBounds: image.Rect(0, 0, 1920, 1080),
		ScaleFactor:   1.0,
	}, func(_ image.Rectangle, _ float64) image.Rectangle {
		resolvedCalls++
		return lockedRect
	})
	if resolvedCalls != 1 {
		t.Fatalf("expected window resolver called once, got %d", resolvedCalls)
	}
	if got.Mode != screencap.ModeRegion {
		t.Fatalf("expected ModeActiveWindow locked to ModeRegion, got %s", got.Mode)
	}
	if got.Region != lockedRect {
		t.Fatalf("expected locked region %v, got %v", lockedRect, got.Region)
	}
}

func TestChooseRecordingBackend_WaylandWindowPrefersLockedPortalEvenWithLiveAnnotations(t *testing.T) {
	opts := RecordOptions{
		Mode:               screencap.ModeActiveWindow,
		Format:             FormatMP4,
		HasLiveAnnotations: func() bool { return true },
	}
	backend, detail := chooseRecordingBackend(opts, true, true, "portal-pipewire", "")
	if backend != "portal-pipewire" {
		t.Fatalf("expected portal-pipewire for Wayland window recording with live annotations, got %q (%s)", backend, detail)
	}
}
