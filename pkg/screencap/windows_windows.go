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
	procEnumWindows              = modUser32.NewProc("EnumWindows")
	procIsWindowVisible          = modUser32.NewProc("IsWindowVisible")
	procIsIconic                 = modUser32.NewProc("IsIconic")
	procGetWindowTextW           = modUser32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW     = modUser32.NewProc("GetWindowTextLengthW")
	procGetWindowThreadProcessId = modUser32.NewProc("GetWindowThreadProcessId")

	winEnumMu   sync.Mutex
	winEnumOnce sync.Once
	winEnumCB   uintptr
	winEnumSink func(uintptr) uintptr
)

const dwmwaCloaked = 14

func enumTopLevelWindows(fn func(hwnd uintptr) uintptr) {
	winEnumMu.Lock()
	defer winEnumMu.Unlock()
	winEnumOnce.Do(func() {
		winEnumCB = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
			if winEnumSink != nil {
				return winEnumSink(hwnd)
			}
			return 1
		})
	})
	winEnumSink = fn
	defer func() { winEnumSink = nil }()
	procEnumWindows.Call(winEnumCB, 0)
}

func detectVisibleWindowsNative(_ context.Context, displayBounds image.Rectangle, scaleFactor float64, excludePID int) []DetectedWindow {
	if scaleFactor <= 0 {
		scaleFactor = 1.0
	}
	var results []DetectedWindow

	enumTopLevelWindows(func(hwnd uintptr) uintptr {
		if vis, _, _ := procIsWindowVisible.Call(hwnd); vis == 0 {
			return 1
		}
		if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
			return 1
		}
		if procDwmGetWindowAttribute.Find() == nil {
			var cloaked uint32
			hr, _, _ := procDwmGetWindowAttribute.Call(
				hwnd,
				dwmwaCloaked,
				uintptr(unsafe.Pointer(&cloaked)),
				uintptr(unsafe.Sizeof(cloaked)),
			)
			if hr == 0 && cloaked != 0 {
				return 1
			}
		}

		var pid uint32
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if excludePID > 0 && int(pid) == excludePID {
			return 1
		}

		var wr winRect
		gotRect := false
		if procDwmGetWindowAttribute.Find() == nil {
			hr, _, _ := procDwmGetWindowAttribute.Call(
				hwnd,
				dwmwaExtendedFrameBounds,
				uintptr(unsafe.Pointer(&wr)),
				uintptr(unsafe.Sizeof(wr)),
			)
			if hr == 0 && wr.Right > wr.Left && wr.Bottom > wr.Top {
				gotRect = true
			}
		}
		if !gotRect {
			if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr))); ok != 0 {
				gotRect = true
			}
		}
		if !gotRect || wr.Right-wr.Left < 32 || wr.Bottom-wr.Top < 32 {
			return 1
		}

		var title string
		if tLen, _, _ := procGetWindowTextLengthW.Call(hwnd); tLen > 0 && tLen < 512 {
			buf := make([]uint16, tLen+1)
			procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
			title = syscall.UTF16ToString(buf)
		}

		x0 := int(math.Round(float64(wr.Left)/scaleFactor)) - displayBounds.Min.X
		y0 := int(math.Round(float64(wr.Top)/scaleFactor)) - displayBounds.Min.Y
		x1 := int(math.Round(float64(wr.Right)/scaleFactor)) - displayBounds.Min.X
		y1 := int(math.Round(float64(wr.Bottom)/scaleFactor)) - displayBounds.Min.Y
		if x1-x0 >= 24 && y1-y0 >= 24 {
			results = append(results, DetectedWindow{
				Title:  title,
				Bounds: image.Rect(x0, y0, x1, y1),
				PID:    int(pid),
			})
		}
		return 1
	})

	return results
}
