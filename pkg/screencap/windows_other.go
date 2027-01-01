//go:build !linux && !windows && !darwin

package screencap

import (
	"context"
	"image"
)

func detectVisibleWindowsNative(_ context.Context, _ image.Rectangle, _ float64, _ int) []DetectedWindow {
	return nil
}
