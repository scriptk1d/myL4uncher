//go:build !linux

package screenrec

import (
	"context"
	"errors"
)

// ErrPortalCancelled indicates the user dismissed or cancelled the system screen/window picker dialog.
var ErrPortalCancelled = errors.New("recording cancelled in system screen/window picker")

func hasNativePortalPipeWire() bool {
	return false
}

func (r *Recorder) recordPortalPipeWireNative(_ context.Context, _ <-chan struct{}, _ RecordOptions, _ string) (int, int, error) {
	return 0, 0, errors.New("XDG Portal PipeWire ScreenCast is only available on Linux Wayland")
}
