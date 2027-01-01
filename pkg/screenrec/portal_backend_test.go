package screenrec

import (
	"context"
	"image"
	"testing"

	"github.com/scriptk1d/myL4uncher/pkg/screencap"
)

func TestChooseRecordingBackend_WaylandPortalPriority(t *testing.T) {
	// 1. Wayland + Portal available + FullScreen MP4 -> native portal-pipewire
	bk, _ := chooseRecordingBackend(
		RecordOptions{Mode: screencap.ModeFullScreen, Format: FormatMP4},
		true, true, "portal-pipewire", "Wayland portal",
	)
	if bk != "portal-pipewire" {
		t.Fatalf("expected portal-pipewire for Wayland FullScreen MP4, got %q", bk)
	}

	// 2. Wayland + Portal available + ActiveWindow GIF -> native portal-pipewire (pops up window picker!)
	bk, _ = chooseRecordingBackend(
		RecordOptions{Mode: screencap.ModeActiveWindow, Format: FormatGIF},
		true, true, "portal-pipewire", "Wayland portal",
	)
	if bk != "portal-pipewire" {
		t.Fatalf("expected portal-pipewire for Wayland ActiveWindow GIF, got %q", bk)
	}

	// 3. Wayland + Portal available + Custom Region MP4 -> ffmpeg-pipe (sub-region crop)
	bk, _ = chooseRecordingBackend(
		RecordOptions{Mode: screencap.ModeRegion, Format: FormatMP4},
		true, true, "portal-pipewire", "Wayland portal",
	)
	if bk != "ffmpeg-pipe" {
		t.Fatalf("expected ffmpeg-pipe for Wayland Custom Region MP4, got %q", bk)
	}

	// 4. Wayland + Portal available + Live Annotations active -> ffmpeg-pipe (compositing)
	bk, _ = chooseRecordingBackend(
		RecordOptions{
			Mode:               screencap.ModeFullScreen,
			Format:             FormatMP4,
			HasLiveAnnotations: func() bool { return true },
		},
		true, true, "portal-pipewire", "Wayland portal",
	)
	if bk != "ffmpeg-pipe" {
		t.Fatalf("expected ffmpeg-pipe when live annotations are active, got %q", bk)
	}

	// 5. Explicit BackendPreference override respected
	bk, _ = chooseRecordingBackend(
		RecordOptions{Mode: screencap.ModeRegion, Format: FormatMP4, BackendPreference: "portal-pipewire"},
		true, true, "portal-pipewire", "Wayland portal",
	)
	if bk != "portal-pipewire" {
		t.Fatalf("expected explicit portal-pipewire preference to win, got %q", bk)
	}

	// 6. Custom FrameSource (tests) always routes to frame-piped backend
	bk, _ = chooseRecordingBackend(
		RecordOptions{
			Mode:   screencap.ModeActiveWindow,
			Format: FormatGIF,
			FrameSource: func(context.Context, screencap.CaptureOptions) (*image.NRGBA, error) {
				return nil, nil
			},
		},
		true, true, "portal-pipewire", "Wayland portal",
	)
	if bk != "builtin-gif" {
		t.Fatalf("expected builtin-gif for custom FrameSource GIF, got %q", bk)
	}
}
