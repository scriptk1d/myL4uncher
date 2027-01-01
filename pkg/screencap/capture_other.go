//go:build !linux && !windows && !darwin

package screencap

import (
	"context"
	"errors"
	"image"
)

// ProbeCaptureBackends returns no native backends on unsupported platforms.
func ProbeCaptureBackends() []BackendInfo {
	return nil
}

func captureNative(ctx context.Context, opts CaptureOptions) (*image.NRGBA, string, image.Rectangle, error) {
	return nil, "", image.Rectangle{}, errors.New("screen capture is not supported on this platform")
}
