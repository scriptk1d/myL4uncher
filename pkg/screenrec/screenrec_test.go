package screenrec

import (
	"context"
	"image"
	"image/color"
	"image/gif"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/scriptk1d/myL4uncher/pkg/screencap"
)

func TestBuiltInGIFRecorderLifecyclePauseResumeStopAndCancel(t *testing.T) {
	dir := t.TempDir()
	hs := NewHistoryStore(filepath.Join(dir, "hist"), 10)
	rec := NewRecorder(hs)

	var frameIdx atomic.Int32
	fakeSource := func(_ context.Context, _ screencap.CaptureOptions) (*image.NRGBA, error) {
		n := frameIdx.Add(1)
		c := color.NRGBA{R: uint8((n * 40) % 255), G: 120, B: 220, A: 255}
		return screencap.NewWhiteboard(160, 100, c), nil
	}

	var doneEntry RecordingEntry
	var doneErr error
	doneCh := make(chan struct{}, 1)
	rec.SetCallbacks(nil, func(e RecordingEntry, err error) {
		doneEntry = e
		doneErr = err
		doneCh <- struct{}{}
	})

	err := rec.Start(RecordOptions{
		Mode:        screencap.ModeFullScreen,
		Format:      FormatGIF,
		FPS:         10,
		Quality:     QualityLow,
		OutputDir:   dir,
		FrameSource: fakeSource,
	})
	if err != nil {
		t.Fatalf("Start GIF recording failed: %v", err)
	}

	time.Sleep(180 * time.Millisecond)
	if !rec.Pause() {
		t.Fatalf("expected Pause to succeed on built-in GIF")
	}
	if rec.Snapshot().State != StatePaused {
		t.Fatalf("expected StatePaused, got %s", rec.Snapshot().State)
	}
	time.Sleep(120 * time.Millisecond)
	if !rec.Resume() {
		t.Fatalf("expected Resume to succeed")
	}
	time.Sleep(150 * time.Millisecond)

	rec.Stop()
	select {
	case <-doneCh:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for recording completion")
	}
	if doneErr != nil {
		t.Fatalf("recording finished with error: %v", doneErr)
	}
	if doneEntry.FilePath == "" || doneEntry.SizeBytes <= 0 {
		t.Fatalf("unexpected recording entry: %+v", doneEntry)
	}

	f, err := os.Open(doneEntry.FilePath)
	if err != nil {
		t.Fatalf("open recorded GIF: %v", err)
	}
	defer f.Close()
	decoded, err := gif.DecodeAll(f)
	if err != nil {
		t.Fatalf("decode recorded GIF: %v", err)
	}
	if len(decoded.Image) < 2 {
		t.Fatalf("expected >= 2 GIF frames, got %d", len(decoded.Image))
	}
	if len(hs.List()) != 1 {
		t.Fatalf("expected 1 history entry, got %d", len(hs.List()))
	}

	// Cancel during countdown must leave zero stray files and return to StateIdle.
	err = rec.Start(RecordOptions{
		Format:      FormatGIF,
		FPS:         10,
		DelaySec:    5,
		OutputDir:   dir,
		FrameSource: fakeSource,
	})
	if err != nil {
		t.Fatalf("Start countdown failed: %v", err)
	}
	outPath := rec.Snapshot().OutputPath
	time.Sleep(80 * time.Millisecond)
	rec.Cancel()
	if rec.Snapshot().State != StateIdle {
		t.Fatalf("expected StateIdle after cancel, got %s", rec.Snapshot().State)
	}
	if _, err := os.Stat(outPath); !os.IsNotExist(err) {
		t.Fatalf("expected canceled output file to be cleaned up")
	}
}
