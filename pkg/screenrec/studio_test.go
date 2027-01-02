package screenrec

import (
	"context"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/scriptk1d/myL4uncher/pkg/screencap"
)

func TestParsePactlSourcesOutput(t *testing.T) {
	raw := `
Source #41
	Name: alsa_output.pci-0000_00_1f.3.analog-stereo.monitor
	Description: Monitor of Built-in Audio Analog Stereo
	Monitor of Sink: alsa_output.pci-0000_00_1f.3.analog-stereo

Source #42
	Name: alsa_output.usb-DAC.stereo.monitor
	Description: Monitor of USB Studio DAC
	Monitor of Sink: alsa_output.usb-DAC.stereo

Source #51
	Name: alsa_input.pci-0000_00_1f.3.analog-stereo
	Description: Built-in Audio Analog Stereo
	Monitor of Sink: n/a

Source #52
	Name: alsa_input.usb-Shure_MV7.mono
	Description: Shure MV7 USB Microphone
	Monitor of Sink: n/a
`
	sys, mics := parsePactlSourcesOutput(raw, "alsa_output.usb-DAC.stereo.monitor", "alsa_input.usb-Shure_MV7.mono")
	if len(sys) != 2 {
		t.Fatalf("expected 2 desktop audio monitors, got %d: %+v", len(sys), sys)
	}
	if len(mics) != 2 {
		t.Fatalf("expected 2 microphones, got %d: %+v", len(mics), mics)
	}
	if !sys[0].IsDefault || sys[0].ID != "alsa_output.usb-DAC.stereo.monitor" {
		t.Fatalf("expected default desktop monitor sorted first, got %+v", sys[0])
	}
	if !mics[0].IsDefault || mics[0].ID != "alsa_input.usb-Shure_MV7.mono" {
		t.Fatalf("expected default mic sorted first, got %+v", mics[0])
	}
}

func TestParseWindowsDShowAudioOutput(t *testing.T) {
	raw := `
[dshow @ 000001] "Integrated Webcam" (video)
[dshow @ 000001]   Alternative name "@device_pnp_..."
[dshow @ 000001] "Microphone (Realtek High Definition Audio)" (audio)
[dshow @ 000001]   Alternative name "@device_cm_..."
[dshow @ 000001] "Stereo Mix (Realtek High Definition Audio)" (audio)
`
	sys, mics := parseWindowsDShowAudioOutput(raw)
	if len(sys) != 1 || sys[0].ID != "audio=Stereo Mix (Realtek High Definition Audio)" {
		t.Fatalf("expected Stereo Mix as desktop loopback, got %+v", sys)
	}
	if len(mics) != 1 || mics[0].ID != "audio=Microphone (Realtek High Definition Audio)" {
		t.Fatalf("expected Realtek mic, got %+v", mics)
	}
}

func TestBuildFFmpegPipeArgsDualAudioShortestAndFilters(t *testing.T) {
	caps := ffmpegEncoderCaps{
		mp4Codec:  "libx264",
		hevcCodec: "libx265",
		webmCodec: "libvpx-vp9",
	}
	tracks := []ResolvedAudioTrack{
		{Role: "system", InputFormat: "pulse", Device: "default.monitor", GainDB: -6},
		{Role: "mic", InputFormat: "pulse", Device: "usb_mic", GainDB: 3, NoiseSuppress: true},
	}

	// 1. MKV + HEVC + CBR + 720p lanczos scaling + dual audio + -shortest (no +faststart on MKV!)
	opts := RecordOptions{
		Format:           FormatMKV,
		FPS:              60,
		VideoEncoder:     "hevc",
		RateControl:      "cbr",
		VideoBitrateKbps: 6000,
		KeyframeSec:      2,
		EncoderPreset:    "fast",
		OutputResolution: "1280x720",
		ScaleFilter:      "lanczos",
		AudioSampleRate:  48000,
		AudioBitrateKbps: 256,
		AudioCodec:       "opus",
	}
	args, codec := buildFFmpegPipeArgsWithAudio(opts, 1920, 1080, 60, caps, tracks, "out.mkv", "", "", 0)
	if codec != "libx265" {
		t.Fatalf("expected libx265 codec, got %q", codec)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"-thread_queue_size 1024",
		"-use_wallclock_as_timestamps 1",
		"-f pulse -i default.monitor",
		"-f pulse -i usb_mic",
		"scale=1280:720:force_original_aspect_ratio=decrease:flags=lanczos,pad=ceil(iw/2)*2:ceil(ih/2)*2",
		"-c:v libx265",
		"-g 120",
		"-b:v 6000k",
		"volume=-6.0dB",
		"highpass=f=80,afftdn=nf=-25,volume=3.0dB",
		"amix=inputs=2:duration=first:dropout_transition=0:normalize=0[aout]",
		"-c:a libopus",
		"-ar 48000",
		"-b:a 256k",
		"-shortest",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in ffmpeg args:\n%s", want, joined)
		}
	}
	if slices.Contains(args, "+faststart") {
		t.Fatalf("MKV container must not emit +faststart: %s", joined)
	}

	// 2. Replay Buffer mode uses segment muxer and omits +faststart even when FormatMP4.
	repOpts := RecordOptions{
		Format:          FormatMP4,
		FPS:             30,
		ReplayBufferSec: 30,
	}
	repArgs, _ := buildFFmpegPipeArgsWithAudio(repOpts, 1280, 720, 30, caps, nil, "ignored.mp4", "/tmp/replay", "mkv", 5)
	repJoined := strings.Join(repArgs, " ")
	for _, want := range []string{
		"-f segment",
		"-segment_time 5",
		"-segment_wrap 8",
		"-reset_timestamps 1",
		filepath.Join("/tmp/replay", "seg_%03d.mkv"),
	} {
		if !strings.Contains(repJoined, want) {
			t.Fatalf("expected %q in replay args:\n%s", want, repJoined)
		}
	}
	if slices.Contains(repArgs, "+faststart") {
		t.Fatalf("segment replay muxer must not emit +faststart: %s", repJoined)
	}
}

func TestRecorderStopNeverHangsOnStalledFrameSource(t *testing.T) {
	rec := NewRecorder(nil)
	frameCalls := 0
	err := rec.Start(RecordOptions{
		Mode:      screencap.ModeFullScreen,
		Format:    FormatGIF,
		FPS:       10,
		OutputDir: t.TempDir(),
		FrameSource: func(ctx context.Context, _ screencap.CaptureOptions) (*image.NRGBA, error) {
			frameCalls++
			if frameCalls == 1 {
				img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
				img.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
				return img, nil
			}
			// Simulate a hung OS capture call that only exits on context cancellation.
			<-ctx.Done()
			return nil, ctx.Err()
		},
	})
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	time.Sleep(150 * time.Millisecond)

	startStop := time.Now()
	rec.Stop()
	elapsed := time.Since(startStop)
	if elapsed > 2*time.Second {
		t.Fatalf("Stop() took too long (%v) on stalled frame source", elapsed)
	}
	if st := rec.Snapshot().State; st != StateIdle {
		t.Fatalf("expected StateIdle after Stop(), got %s", st)
	}
}

func TestRecorderStopDuringCountdownCancelsImmediately(t *testing.T) {
	rec := NewRecorder(nil)
	err := rec.Start(RecordOptions{
		Mode:      screencap.ModeFullScreen,
		Format:    FormatGIF,
		FPS:       10,
		DelaySec:  10,
		OutputDir: t.TempDir(),
		FrameSource: func(ctx context.Context, _ screencap.CaptureOptions) (*image.NRGBA, error) {
			return image.NewNRGBA(image.Rect(0, 0, 32, 32)), nil
		},
	})
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	t0 := time.Now()
	rec.Stop()
	if dt := time.Since(t0); dt > time.Second {
		t.Fatalf("Stop() during countdown took %v (expected immediate cancel)", dt)
	}
	if rec.Snapshot().State != StateIdle {
		t.Fatalf("expected StateIdle after stopping countdown, got %s", rec.Snapshot().State)
	}
}

func TestRemuxToMP4AndReplayBufferIfFFmpegInstalled(t *testing.T) {
	if _, ok := lookupBin("ffmpeg"); !ok {
		t.Skip("ffmpeg not installed in test environment")
	}
	dir := t.TempDir()
	rec := NewRecorder(nil)
	err := rec.Start(RecordOptions{
		Mode:         screencap.ModeFullScreen,
		Format:       FormatMKV,
		FPS:          10,
		AutoRemuxMP4: true,
		OutputDir:    dir,
		FrameSource: func(ctx context.Context, _ screencap.CaptureOptions) (*image.NRGBA, error) {
			img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
			for i := 0; i < len(img.Pix); i += 4 {
				img.Pix[i] = 40
				img.Pix[i+1] = 120
				img.Pix[i+2] = 220
				img.Pix[i+3] = 255
			}
			return img, nil
		},
	})
	if err != nil {
		t.Fatalf("Start MKV failed: %v", err)
	}
	time.Sleep(350 * time.Millisecond)
	rec.Stop()
	outPath := rec.Snapshot().OutputPath
	if filepath.Ext(outPath) != ".mp4" {
		t.Fatalf("expected AutoRemuxMP4 to produce .mp4 output, got %q", outPath)
	}
	if st, err := os.Stat(outPath); err != nil || st.Size() == 0 {
		t.Fatalf("expected non-empty remuxed mp4 at %s: %v", outPath, err)
	}
}
