//go:build !windows && !linux

package screencap

import (
	"context"
	"image"
)

func detectNativeChildElements(
	_ context.Context,
	_ []DetectedWindow,
	_ image.Rectangle,
	_ float64,
	_ int,
) map[int][]UIElement {
	return nil
}
