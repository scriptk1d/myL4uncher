//go:build darwin

package screencap

import (
	"context"
	"encoding/json"
	"image"
	"os/exec"
	"time"
)

const macWindowListJXA = `
ObjC.import('CoreGraphics');
var list = $.CGWindowListCopyWindowInfo($.kCGWindowListOptionOnScreenOnly | $.kCGWindowListExcludeDesktopElements, $.kCGNullWindowID);
var n = $.CFArrayGetCount(list);
var out = [];
for (var i = 0; i < n; i++) {
  var d = ObjC.deepUnwrap(ObjC.castRefToObject($.CFArrayGetValueAtIndex(list, i)));
  if (!d || d.kCGWindowLayer !== 0 || !d.kCGWindowBounds) continue;
  var b = d.kCGWindowBounds;
  if (b.Width >= 24 && b.Height >= 24) {
    out.push({
      title: (d.kCGWindowOwnerName || '') + (d.kCGWindowName ? ' - ' + d.kCGWindowName : ''),
      x: Math.round(b.X),
      y: Math.round(b.Y),
      w: Math.round(b.Width),
      h: Math.round(b.Height),
      pid: d.kCGWindowOwnerPID || 0
    });
  }
}
JSON.stringify(out);
`

func detectVisibleWindowsNative(ctx context.Context, _ image.Rectangle, _ float64, _ int) []DetectedWindow {
	cctx, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(cctx, "osascript", "-l", "JavaScript", "-e", macWindowListJXA).Output()
	if err != nil || len(out) == 0 {
		return nil
	}
	var items []struct {
		Title string `json:"title"`
		X     int    `json:"x"`
		Y     int    `json:"y"`
		W     int    `json:"w"`
		H     int    `json:"h"`
		PID   int    `json:"pid"`
	}
	if err := json.Unmarshal(out, &items); err != nil {
		return nil
	}
	res := make([]DetectedWindow, 0, len(items))
	for _, it := range items {
		res = append(res, DetectedWindow{
			Title:  it.Title,
			Bounds: image.Rect(it.X, it.Y, it.X+it.W, it.Y+it.H),
			PID:    it.PID,
		})
	}
	return res
}
