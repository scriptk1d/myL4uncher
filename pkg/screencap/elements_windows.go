//go:build windows

package screencap

import (
	"context"
	"image"
	"math"
	"sync"
	"syscall"
	"unsafe"
)

var (
	procEnumChildWindows = modUser32.NewProc("EnumChildWindows")
	procGetClassNameW    = modUser32.NewProc("GetClassNameW")

	childEnumMu   sync.Mutex
	childEnumOnce sync.Once
	childEnumCB   uintptr
	childEnumSink func(uintptr) uintptr
)

func enumChildWindows(parent uintptr, fn func(chwnd uintptr) uintptr) {
	childEnumMu.Lock()
	defer childEnumMu.Unlock()
	childEnumOnce.Do(func() {
		childEnumCB = syscall.NewCallback(func(chwnd, _ uintptr) uintptr {
			if childEnumSink != nil {
				return childEnumSink(chwnd)
			}
			return 1
		})
	})
	childEnumSink = fn
	defer func() { childEnumSink = nil }()
	procEnumChildWindows.Call(parent, childEnumCB, 0)
}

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

	type matchedTop struct {
		hwnd uintptr
		idx  int
		pid  int
	}
	var matched []matchedTop

	enumTopLevelWindows(func(hwnd uintptr) uintptr {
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
		if matchedIdx < 0 {
			return 1
		}
		matched = append(matched, matchedTop{hwnd: hwnd, idx: matchedIdx, pid: int(pid)})
		return 1
	})

	for _, m := range matched {
		if len(result[m.idx]) > 0 {
			continue
		}
		var children []UIElement
		seq := 0
		enumChildWindows(m.hwnd, func(chwnd uintptr) uintptr {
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
				PID:    m.pid,
			})
			return 1
		})
		if len(children) > 0 {
			result[m.idx] = children
		}
	}

	return result
}
