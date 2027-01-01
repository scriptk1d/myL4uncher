//go:build linux

package screencap

import (
	"context"
	"image"
	"os"
	"os/exec"
	"time"
)

func detectNativeChildElements(
	ctx context.Context,
	windows []DetectedWindow,
	displayBounds image.Rectangle,
	_ float64,
	_ int,
) map[int][]UIElement {
	if len(windows) == 0 || isWaylandSession() || os.Getenv("DISPLAY") == "" {
		return nil
	}
	bin, err := exec.LookPath("xwininfo")
	if err != nil {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(cctx, bin, "-root", "-tree").Output()
	if err != nil || len(out) == 0 {
		return nil
	}
	cands := ParseXWinInfoCandidates(string(out))
	if len(cands) == 0 {
		return nil
	}
	result := make(map[int][]UIElement)
	for idx, w := range windows {
		var children []UIElement
		for _, c := range cands {
			b := c.Window.Bounds.Sub(displayBounds.Min)
			if b.Dx() < 20 || b.Dy() < 20 {
				continue
			}
			if b.In(w.Bounds) && b != w.Bounds {
				children = append(children, UIElement{
					ID:     c.ID,
					Title:  c.Window.Title,
					Role:   "control",
					Bounds: b,
					Depth:  2,
				})
				if len(children) >= 32 {
					break
				}
			}
		}
		if len(children) > 0 {
			result[idx] = children
		}
	}
	return result
}
