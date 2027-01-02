//go:build windows

package screencap

import (
	"context"
	"errors"
	"image"
	"math"
	"sync"
	"syscall"
	"unsafe"
)

var (
	modUser32 = syscall.NewLazyDLL("user32.dll")
	modGdi32  = syscall.NewLazyDLL("gdi32.dll")
	modDwmAPI = syscall.NewLazyDLL("dwmapi.dll")

	procGetDC                  = modUser32.NewProc("GetDC")
	procReleaseDC              = modUser32.NewProc("ReleaseDC")
	procGetSystemMetrics       = modUser32.NewProc("GetSystemMetrics")
	procGetForegroundWindow    = modUser32.NewProc("GetForegroundWindow")
	procGetWindowRect          = modUser32.NewProc("GetWindowRect")
	procGetCursorInfo          = modUser32.NewProc("GetCursorInfo")
	procGetIconInfo            = modUser32.NewProc("GetIconInfo")
	procDrawIconEx             = modUser32.NewProc("DrawIconEx")
	procEnumDisplayMonitors    = modUser32.NewProc("EnumDisplayMonitors")
	procGetMonitorInfoW        = modUser32.NewProc("GetMonitorInfoW")
	procDwmGetWindowAttribute  = modDwmAPI.NewProc("DwmGetWindowAttribute")
	procCreateCompatibleDC     = modGdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = modGdi32.NewProc("CreateCompatibleBitmap")
	procCreateDIBSection       = modGdi32.NewProc("CreateDIBSection")
	procSelectObject           = modGdi32.NewProc("SelectObject")
	procBitBlt                 = modGdi32.NewProc("BitBlt")
	procGetDIBits              = modGdi32.NewProc("GetDIBits")
	procGdiFlush               = modGdi32.NewProc("GdiFlush")
	procDeleteObject           = modGdi32.NewProc("DeleteObject")
	procDeleteDC               = modGdi32.NewProc("DeleteDC")
)

const (
	smXVirtualScreen         = 76
	smYVirtualScreen         = 77
	smCXVirtualScreen        = 78
	smCYVirtualScreen        = 79
	srccopy                  = 0x00CC0020
	captureBlt               = 0x40000000
	biRGB                    = 0
	dibRGBColors             = 0
	dwmwaExtendedFrameBounds = 9
	cursorShowing            = 0x00000001
	diNormal                 = 0x0003
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type winPoint struct {
	X, Y int32
}

type cursorInfo struct {
	CbSize      uint32
	Flags       uint32
	HCursor     uintptr
	PtScreenPos winPoint
}

type iconInfo struct {
	FIcon    uint32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

type monitorInfoWin struct {
	CbSize    uint32
	RcMonitor winRect
	RcWork    winRect
	DwFlags   uint32
}

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]uint32
}

// ProbeCaptureBackends reports native Windows GDI capture availability.
func ProbeCaptureBackends() []BackendInfo {
	return []BackendInfo{
		{Name: "win32-gdi", Available: true, Detail: "Native Windows virtual desktop & window capture"},
	}
}

var (
	monEnumMu   sync.Mutex
	monEnumOnce sync.Once
	monEnumCB   uintptr
	monEnumSink func(image.Rectangle)
)

func enumPhysicalMonitors() []image.Rectangle {
	monEnumMu.Lock()
	defer monEnumMu.Unlock()
	monEnumOnce.Do(func() {
		monEnumCB = syscall.NewCallback(func(hMon, _, _, _ uintptr) uintptr {
			var mi monitorInfoWin
			mi.CbSize = uint32(unsafe.Sizeof(mi))
			if ok, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
				r := image.Rect(int(mi.RcMonitor.Left), int(mi.RcMonitor.Top), int(mi.RcMonitor.Right), int(mi.RcMonitor.Bottom))
				if r.Dx() > 0 && r.Dy() > 0 && monEnumSink != nil {
					monEnumSink(r)
				}
			}
			return 1
		})
	})
	var mons []image.Rectangle
	monEnumSink = func(r image.Rectangle) {
		mons = append(mons, r)
	}
	defer func() { monEnumSink = nil }()
	procEnumDisplayMonitors.Call(0, 0, monEnumCB, 0)
	return mons
}

func resolveWindowsDisplayRect(virtRect, dispBounds image.Rectangle, multiDisplay bool, scaleFactor float64) image.Rectangle {
	if !multiDisplay || dispBounds.Empty() {
		return virtRect
	}
	if scaleFactor <= 0 {
		scaleFactor = 1.0
	}
	db := dispBounds.Canon()
	wantW := int(math.Round(float64(db.Dx()) * scaleFactor))
	wantH := int(math.Round(float64(db.Dy()) * scaleFactor))
	estX := int(math.Round(float64(db.Min.X) * scaleFactor))
	estY := int(math.Round(float64(db.Min.Y) * scaleFactor))

	// Match against real physical Win32 monitor rectangles so mixed-DPI multi-monitor setups never mis-crop.
	if mons := enumPhysicalMonitors(); len(mons) > 0 {
		bestIdx := -1
		bestScore := int64(1 << 60)
		for i, m := range mons {
			dw := int64(m.Dx() - wantW)
			if dw < 0 {
				dw = -dw
			}
			dh := int64(m.Dy() - wantH)
			if dh < 0 {
				dh = -dh
			}
			dx := int64(m.Min.X - estX)
			if dx < 0 {
				dx = -dx
			}
			dy := int64(m.Min.Y - estY)
			if dy < 0 {
				dy = -dy
			}
			score := (dw+dh)*4 + dx + dy
			if score < bestScore {
				bestScore = score
				bestIdx = i
			}
		}
		if bestIdx >= 0 {
			r := mons[bestIdx].Intersect(virtRect)
			if r.Dx() > 0 && r.Dy() > 0 {
				return r
			}
		}
	}

	r := image.Rect(estX, estY, estX+wantW, estY+wantH).Intersect(virtRect)
	if r.Dx() > 0 && r.Dy() > 0 {
		return r
	}
	return virtRect
}

func captureNative(ctx context.Context, opts CaptureOptions) (*image.NRGBA, string, image.Rectangle, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", image.Rectangle{}, err
	}

	x0, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
	y0, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
	w0, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
	h0, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)

	vx, vy := int(int32(x0)), int(int32(y0))
	vw, vh := int(int32(w0)), int(int32(h0))
	if vw <= 0 || vh <= 0 {
		return nil, "", image.Rectangle{}, errors.New("windows virtual screen dimensions unavailable")
	}

	virtRect := image.Rect(vx, vy, vx+vw, vy+vh)
	rect := virtRect
	if opts.Mode == ModeActiveWindow {
		if hwnd, _, _ := procGetForegroundWindow.Call(); hwnd != 0 {
			var wr winRect
			gotRect := false
			// Prefer DWMWA_EXTENDED_FRAME_BOUNDS on Windows 10/11 to avoid invisible drop-shadow borders.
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
			if gotRect {
				r := image.Rect(int(wr.Left), int(wr.Top), int(wr.Right), int(wr.Bottom)).Intersect(virtRect)
				if r.Dx() > 0 && r.Dy() > 0 {
					rect = r
				}
			}
		}
	} else if opts.Mode == ModeFullScreen && !opts.DisplayBounds.Empty() {
		rect = resolveWindowsDisplayRect(virtRect, opts.DisplayBounds, opts.MultiDisplay, opts.ScaleFactor)
	} else if opts.Mode == ModeRegion && !opts.Region.Empty() {
		r := opts.Region.Canon().Intersect(virtRect)
		if r.Dx() > 0 && r.Dy() > 0 {
			rect = r
		}
	}

	img, err := captureWin32Rect(rect, opts.IncludeCursor)
	if err != nil {
		return nil, "", image.Rectangle{}, err
	}
	return img, "win32-gdi", rect, nil
}

func drawWin32Cursor(hdcMem uintptr, r image.Rectangle) {
	var ci cursorInfo
	ci.CbSize = uint32(unsafe.Sizeof(ci))
	if okCur, _, _ := procGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); okCur == 0 || (ci.Flags&cursorShowing) == 0 || ci.HCursor == 0 {
		return
	}
	hotX, hotY := 0, 0
	var ii iconInfo
	if okInfo, _, _ := procGetIconInfo.Call(ci.HCursor, uintptr(unsafe.Pointer(&ii))); okInfo != 0 {
		hotX = int(ii.XHotspot)
		hotY = int(ii.YHotspot)
		if ii.HbmMask != 0 {
			procDeleteObject.Call(ii.HbmMask)
		}
		if ii.HbmColor != 0 {
			procDeleteObject.Call(ii.HbmColor)
		}
	}
	cx := int(ci.PtScreenPos.X) - r.Min.X - hotX
	cy := int(ci.PtScreenPos.Y) - r.Min.Y - hotY
	w, h := r.Dx(), r.Dy()
	if cx >= -64 && cy >= -64 && cx < w+64 && cy < h+64 {
		procDrawIconEx.Call(hdcMem, uintptr(cx), uintptr(cy), ci.HCursor, 0, 0, 0, 0, diNormal)
	}
}

func bitBltScreen(hdcMem, hdcScreen uintptr, r image.Rectangle) bool {
	w, h := r.Dx(), r.Dy()
	ok, _, _ := procBitBlt.Call(
		hdcMem, 0, 0, uintptr(w), uintptr(h),
		hdcScreen, uintptr(r.Min.X), uintptr(r.Min.Y),
		srccopy|captureBlt,
	)
	if ok != 0 {
		return true
	}
	// Fallback without CAPTUREBLT for restricted RDP or layered-window edge cases.
	ok, _, _ = procBitBlt.Call(
		hdcMem, 0, 0, uintptr(w), uintptr(h),
		hdcScreen, uintptr(r.Min.X), uintptr(r.Min.Y),
		srccopy,
	)
	return ok != 0
}

func captureWin32Rect(r image.Rectangle, includeCursor bool) (*image.NRGBA, error) {
	w, h := r.Dx(), r.Dy()
	if w <= 0 || h <= 0 {
		return nil, errors.New("invalid capture rectangle")
	}
	hdcScreen, _, _ := procGetDC.Call(0)
	if hdcScreen == 0 {
		return nil, errors.New("GetDC failed")
	}
	defer procReleaseDC.Call(0, hdcScreen)

	hdcMem, _, _ := procCreateCompatibleDC.Call(hdcScreen)
	if hdcMem == 0 {
		return nil, errors.New("CreateCompatibleDC failed")
	}
	defer procDeleteDC.Call(hdcMem)

	var bi bitmapInfo
	bi.Header.BiSize = uint32(unsafe.Sizeof(bi.Header))
	bi.Header.BiWidth = int32(w)
	bi.Header.BiHeight = -int32(h) // top-down DIB
	bi.Header.BiPlanes = 1
	bi.Header.BiBitCount = 32
	bi.Header.BiCompression = biRGB

	// Primary path: CreateDIBSection maps a top-down 32-bit BGRA buffer directly into hdcMem
	// so BitBlt writes straight into our memory with zero GetDIBits call and zero extra copy.
	var bitsPtr unsafe.Pointer
	hDIB, _, _ := procCreateDIBSection.Call(
		hdcScreen,
		uintptr(unsafe.Pointer(&bi)),
		dibRGBColors,
		uintptr(unsafe.Pointer(&bitsPtr)),
		0,
		0,
	)
	if hDIB != 0 && bitsPtr != nil {
		defer procDeleteObject.Call(hDIB)
		oldObj, _, _ := procSelectObject.Call(hdcMem, hDIB)
		if !bitBltScreen(hdcMem, hdcScreen, r) {
			procSelectObject.Call(hdcMem, oldObj)
			return nil, errors.New("BitBlt failed")
		}
		if includeCursor {
			drawWin32Cursor(hdcMem, r)
		}
		procGdiFlush.Call()
		procSelectObject.Call(hdcMem, oldObj)

		totalBytes := w * h * 4
		raw := unsafe.Slice((*byte)(bitsPtr), totalBytes)
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		bgraToOpaqueNRGBARow(img.Pix, raw)
		return img, nil
	}

	// Fallback path: CreateCompatibleBitmap + BitBlt + MUST deselect hBitmap BEFORE GetDIBits.
	hBitmap, _, _ := procCreateCompatibleBitmap.Call(hdcScreen, uintptr(w), uintptr(h))
	if hBitmap == 0 {
		return nil, errors.New("CreateCompatibleBitmap failed")
	}
	defer procDeleteObject.Call(hBitmap)

	oldObj, _, _ := procSelectObject.Call(hdcMem, hBitmap)
	if !bitBltScreen(hdcMem, hdcScreen, r) {
		procSelectObject.Call(hdcMem, oldObj)
		return nil, errors.New("BitBlt failed")
	}
	if includeCursor {
		drawWin32Cursor(hdcMem, r)
	}
	// Per Win32 GetDIBits contract, hBitmap must NOT be selected into any DC when calling GetDIBits.
	procSelectObject.Call(hdcMem, oldObj)

	buf := make([]byte, w*h*4)
	lines, _, _ := procGetDIBits.Call(
		hdcScreen, hBitmap, 0, uintptr(h),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&bi)),
		dibRGBColors,
	)
	if lines == 0 {
		return nil, errors.New("GetDIBits failed")
	}

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	bgraToOpaqueNRGBARow(img.Pix, buf)
	return img, nil
}
