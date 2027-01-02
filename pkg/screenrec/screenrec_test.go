package screenrec

import (
	"context"
	"image"
	"image/color"
	"image/gif"
	"os"
	"path/filepath"
	"strings"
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

func TestParseAVFoundationDevices(t *testing.T) {
	sample := `
[AVFoundation indev @ 0x7f] AVFoundation video devices:
[AVFoundation indev @ 0x7f] [0] FaceTime HD Camera
[AVFoundation indev @ 0x7f] [1] Desk View Camera
[AVFoundation indev @ 0x7f] [2] Capture screen 0
[AVFoundation indev @ 0x7f] [3] Capture screen 1
[AVFoundation indev @ 0x7f] AVFoundation audio devices:
[AVFoundation indev @ 0x7f] [0] MacBook Pro Microphone
`
	v, a := parseAVFoundationDevices(sample)
	if v != "2" || a != "0" {
		t.Fatalf("expected (2, 0), got (%q, %q)", v, a)
	}
}

func TestTailBufferAndValidateRecordedOutput(t *testing.T) {
	tb := newTailBuffer(64)
	_, _ = tb.Write([]byte("line1\nline2\nline3\nfinal error detail\n"))
	summary := tb.LastSummary()
	if summary == "" || summary == "line1" {
		t.Fatalf("unexpected tail summary: %q", summary)
	}

	dir := t.TempDir()
	emptyPath := filepath.Join(dir, "empty.mp4")
	_ = os.WriteFile(emptyPath, nil, 0o644)
	if err := validateRecordedOutput(emptyPath, nil, "encoder failed"); err == nil {
		t.Fatalf("expected empty file to fail validation")
	}
	if _, err := os.Stat(emptyPath); !os.IsNotExist(err) {
		t.Fatalf("expected empty failed output file to be removed")
	}

	okPath := filepath.Join(dir, "ok.mp4")
	_ = os.WriteFile(okPath, []byte("fake-mp4-bytes"), 0o644)
	if err := validateRecordedOutput(okPath, nil, ""); err != nil {
		t.Fatalf("expected non-empty file to validate cleanly, got %v", err)
	}
}

func TestAppendFFmpegCodecArgsPadsOddDimensions(t *testing.T) {
	args := appendFFmpegCodecArgs(nil, FormatMP4, QualityMedium, ffmpegEncoderCaps{mp4Codec: "libx264"})
	foundPad := false
	foundFaststart := false
	for i := 0; i < len(args); i++ {
		if args[i] == "pad=ceil(iw/2)*2:ceil(ih/2)*2" {
			foundPad = true
		}
		if args[i] == "+faststart" {
			foundFaststart = true
		}
	}
	if !foundPad || !foundFaststart {
		t.Fatalf("expected pad filter and faststart in MP4 args: %v", args)
	}
}

func TestAppendFFmpegCodecArgsHardwareEncoders(t *testing.T) {
	containsPair := func(args []string, k, v string) bool {
		for i := 0; i+1 < len(args); i++ {
			if args[i] == k && args[i+1] == v {
				return true
			}
		}
		return false
	}

	cases := []struct {
		name      string
		format    OutputFormat
		caps      ffmpegEncoderCaps
		wantCodec string
		wantVF    string
	}{
		{"nvenc", FormatMP4, ffmpegEncoderCaps{mp4Codec: "h264_nvenc", mp4HWAccel: true}, "h264_nvenc", "pad=ceil(iw/2)*2:ceil(ih/2)*2"},
		{"vaapi_mp4", FormatMP4, ffmpegEncoderCaps{mp4Codec: "h264_vaapi", vaapiDevice: "/dev/dri/renderD128", mp4HWAccel: true}, "h264_vaapi", "pad=ceil(iw/2)*2:ceil(ih/2)*2,format=nv12,hwupload"},
		{"amf", FormatMP4, ffmpegEncoderCaps{mp4Codec: "h264_amf", mp4HWAccel: true}, "h264_amf", "pad=ceil(iw/2)*2:ceil(ih/2)*2"},
		{"qsv_mp4", FormatMP4, ffmpegEncoderCaps{mp4Codec: "h264_qsv", mp4HWAccel: true}, "h264_qsv", "pad=ceil(iw/2)*2:ceil(ih/2)*2"},
		{"videotoolbox", FormatMP4, ffmpegEncoderCaps{mp4Codec: "h264_videotoolbox", mp4HWAccel: true}, "h264_videotoolbox", "pad=ceil(iw/2)*2:ceil(ih/2)*2"},
		{"mf", FormatMP4, ffmpegEncoderCaps{mp4Codec: "h264_mf", mp4HWAccel: true}, "h264_mf", "pad=ceil(iw/2)*2:ceil(ih/2)*2"},
		{"vaapi_webm", FormatWebM, ffmpegEncoderCaps{webmCodec: "vp9_vaapi", vaapiDevice: "/dev/dri/renderD128", webmHWAccel: true}, "vp9_vaapi", "pad=ceil(iw/2)*2:ceil(ih/2)*2,format=nv12,hwupload"},
		{"qsv_webm", FormatWebM, ffmpegEncoderCaps{webmCodec: "vp9_qsv", webmHWAccel: true}, "vp9_qsv", "pad=ceil(iw/2)*2:ceil(ih/2)*2"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := buildFFmpegPipeArgs(RecordOptions{Format: tc.format, Quality: QualityHigh}, 1280, 720, 30, tc.caps, "out.mp4")
			if !containsPair(args, "-c:v", tc.wantCodec) {
				t.Fatalf("expected -c:v %s in %v", tc.wantCodec, args)
			}
			if !containsPair(args, "-vf", tc.wantVF) {
				t.Fatalf("expected -vf %s in %v", tc.wantVF, args)
			}
			if tc.caps.vaapiDevice != "" {
				devIdx, inIdx := -1, -1
				for i, a := range args {
					if a == "-vaapi_device" {
						devIdx = i
					}
					if a == "-i" {
						inIdx = i
					}
				}
				if devIdx < 0 || inIdx < 0 || devIdx > inIdx {
					t.Fatalf("expected -vaapi_device before -i in %v", args)
				}
			}
		})
	}
}

func TestFFmpegPipeRecorderIfFFmpegInstalled(t *testing.T) {
	if _, ok := lookupBin("ffmpeg"); !ok {
		t.Skip("ffmpeg not installed in test environment")
	}
	dir := t.TempDir()
	hs := NewHistoryStore(filepath.Join(dir, "hist"), 10)
	rec := NewRecorder(hs)

	var frameIdx atomic.Int32
	fakeSource := func(_ context.Context, _ screencap.CaptureOptions) (*image.NRGBA, error) {
		n := frameIdx.Add(1)
		// Deliberately use odd dimensions (161x101) to prove clamping & padding work cleanly.
		c := color.NRGBA{R: uint8((n * 35) % 255), G: 90, B: 200, A: 255}
		return screencap.NewWhiteboard(161, 101, c), nil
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
		Format:      FormatMP4,
		FPS:         10,
		Quality:     QualityLow,
		OutputDir:   dir,
		FrameSource: fakeSource,
	})
	if err != nil {
		t.Fatalf("Start ffmpeg-pipe MP4 recording failed: %v", err)
	}
	time.Sleep(250 * time.Millisecond)
	if !rec.Pause() {
		t.Fatalf("expected Pause to succeed on ffmpeg-pipe")
	}
	time.Sleep(80 * time.Millisecond)
	if !rec.Resume() {
		t.Fatalf("expected Resume to succeed on ffmpeg-pipe")
	}
	time.Sleep(200 * time.Millisecond)
	rec.Stop()

	select {
	case <-doneCh:
	case <-time.After(8 * time.Second):
		t.Fatalf("timed out waiting for ffmpeg-pipe completion")
	}
	if doneErr != nil {
		t.Fatalf("ffmpeg-pipe finished with error: %v", doneErr)
	}
	if doneEntry.SizeBytes <= 0 || doneEntry.Width != 160 || doneEntry.Height != 100 {
		t.Fatalf("unexpected ffmpeg-pipe entry: %+v", doneEntry)
	}
}

func TestRecorderRecoversFromFrameSourcePanic(t *testing.T) {
	dir := t.TempDir()
	rec := NewRecorder(nil)

	doneCh := make(chan error, 1)
	rec.SetCallbacks(nil, func(_ RecordingEntry, err error) {
		doneCh <- err
	})

	err := rec.Start(RecordOptions{
		Mode:      screencap.ModeFullScreen,
		Format:    FormatGIF,
		FPS:       10,
		Quality:   QualityLow,
		OutputDir: dir,
		FrameSource: func(context.Context, screencap.CaptureOptions) (*image.NRGBA, error) {
			panic("simulated capture backend crash")
		},
	})
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	select {
	case finErr := <-doneCh:
		if finErr == nil || !strings.Contains(finErr.Error(), "simulated capture backend crash") {
			t.Fatalf("expected recovered panic error, got %v", finErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for recovered panic callback")
	}

	snap := rec.Snapshot()
	if snap.State != StateIdle {
		t.Fatalf("expected recorder to return to StateIdle after panic recovery, got %s", snap.State)
	}
	if !strings.Contains(snap.LastError, "simulated capture backend crash") {
		t.Fatalf("expected LastError to contain panic detail, got %q", snap.LastError)
	}
}

func TestLiveAnnotationSnapshotAndReplaceState(t *testing.T) {
	layer := NewLiveAnnotationLayer()
	layer.AddNormalized(screencap.Annotation{
		Tool:  screencap.ToolRect,
		X:     0.1,
		Y:     0.2,
		W:     0.3,
		H:     0.4,
		Color: screencap.FromNRGBA(color.NRGBA{R: 255, G: 0, B: 0, A: 255}),
	})
	items, vis, canUndo := layer.Snapshot()
	if len(items) != 1 || !vis || !canUndo {
		t.Fatalf("unexpected snapshot: items=%d vis=%v canUndo=%v", len(items), vis, canUndo)
	}

	mirror := NewLiveAnnotationLayer()
	mirror.ReplaceState(items, false, true)
	mItems, mVis, mCanUndo := mirror.Snapshot()
	if len(mItems) != 1 || mVis || !mCanUndo {
		t.Fatalf("unexpected mirrored state: items=%d vis=%v canUndo=%v", len(mItems), mVis, mCanUndo)
	}
}
