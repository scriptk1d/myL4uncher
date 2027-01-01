//go:build windows

package screencap

import (
	"context"
	"image"
	"math"
	"syscall"
	"unsafe"
)

var (
	procEnumChildWindows = modUser32.NewProc("EnumChildWindows")
	procGetClassNameW    = modUser32.NewProc("GetClassNameW")
)

func detectNativeChildElements(
	_ context.Context,
	windows []DetectedWindow,
	displayBounds image.Rectangle,
	scaleFactor float64,
	excludePID int,
) map[int][]UIElement {
	if len(windows) == 0 {
		return nil
	}
	if scaleFactor <= 0 {
		scaleFactor = 1.0
	}
	result := make(map[int][]UIElement, len(windows))

	// Match top-level HWNDs to windows by PID and bounds, then enumerate visible child controls.
	winByPID := make(map[int][]int)
	for idx, w := range windows {
		if w.PID > 0 {
			winByPID[w.PID] = append(winByPID[w.PID], idx)
		}
	}

	topCB := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		if vis, _, _ := procIsWindowVisible.Call(hwnd); vis == 0 {
			return 1
		}
		var pid uint32
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if excludePID > 0 && int(pid) == excludePID {
			return 1
		}
		candIdxs, ok := winByPID[int(pid)]
		if !ok || len(candIdxs) == 0 {
			return 1
		}
		var wr winRect
		if okR, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr))); okR == 0 {
			return 1
		}
		topLocal := image.Rect(
			int(math.Round(float64(wr.Left)/scaleFactor))-displayBounds.Min.X,
			int(math.Round(float64(wr.Top)/scaleFactor))-displayBounds.Min.Y,
			int(math.Round(float64(wr.Right)/scaleFactor))-displayBounds.Min.X,
			int(math.Round(float64(wr.Bottom)/scaleFactor))-displayBounds.Min.Y,
		)
		matchedIdx := -1
		for _, idx := range candIdxs {
			if !windows[idx].Bounds.Intersect(topLocal).Empty() {
				matchedIdx = idx
				break
			}
		}
		if matchedIdx < 0 || len(result[matchedIdx]) > 0 {
			return 1
		}

		var children []UIElement
		seq := 0
		childCB := syscall.NewCallback(func(chwnd, _ uintptr) uintptr {
			if len(children) >= 64 {
				return 0
			}
			if vis, _, _ := procIsWindowVisible.Call(chwnd); vis == 0 {
				return 1
			}
			var cr winRect
			if okC, _, _ := procGetWindowRect.Call(chwnd, uintptr(unsafe.Pointer(&cr))); okC == 0 {
				return 1
			}
			b := image.Rect(
				int(math.Round(float64(cr.Left)/scaleFactor))-displayBounds.Min.X,
				int(math.Round(float64(cr.Top)/scaleFactor))-displayBounds.Min.Y,
				int(math.Round(float64(cr.Right)/scaleFactor))-displayBounds.Min.X,
				int(math.Round(float64(cr.Bottom)/scaleFactor))-displayBounds.Min.Y,
			)
			if b.Dx() < 16 || b.Dy() < 16 {
				return 1
			}
			var clsBuf [128]uint16
			nCls, _, _ := procGetClassNameW.Call(chwnd, uintptr(unsafe.Pointer(&clsBuf[0])), uintptr(len(clsBuf)))
			role := "control"
			if nCls > 0 {
				role = syscall.UTF16ToString(clsBuf[:nCls])
			}
			var title string
			if tLen, _, _ := procGetWindowTextLengthW.Call(chwnd); tLen > 0 && tLen < 256 {
				tBuf := make([]uint16, tLen+1)
				procGetWindowTextW.Call(chwnd, uintptr(unsafe.Pointer(&tBuf[0])), uintptr(len(tBuf)))
				title = syscall.UTF16ToString(tBuf)
			}
			seq++
			children = append(children, UIElement{
				ID:     formatElemID("ctrl", seq),
				Title:  title,
				Role:   role,
				Bounds: b,
				Depth:  2,
				PID:    int(pid),
			})
			return 1
		})
		procEnumChildWindows.Call(hwnd, childCB, 0)
		if len(children) > 0 {
			result[matchedIdx] = children
		}
		return 1
	})

	procEnumWindows.Call(topCB, 0)
	return result
}
