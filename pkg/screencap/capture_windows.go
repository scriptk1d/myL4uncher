//go:build windows

package screencap

import (
	"context"
	"errors"
	"image"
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
	procDrawIconEx             = modUser32.NewProc("DrawIconEx")
	procDwmGetWindowAttribute  = modDwmAPI.NewProc("DwmGetWindowAttribute")
	procCreateCompatibleDC     = modGdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = modGdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = modGdi32.NewProc("SelectObject")
	procBitBlt                 = modGdi32.NewProc("BitBlt")
	procGetDIBits              = modGdi32.NewProc("GetDIBits")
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

// ProbeCaptureBackends reports native Windows GDI capture availability.
func ProbeCaptureBackends() []BackendInfo {
	return []BackendInfo{
		{Name: "win32-gdi", Available: true, Detail: "Native Windows virtual desktop & window capture"},
	}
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

	rect := image.Rect(vx, vy, vx+vw, vy+vh)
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
				r := image.Rect(int(wr.Left), int(wr.Top), int(wr.Right), int(wr.Bottom)).Intersect(rect)
				if r.Dx() > 0 && r.Dy() > 0 {
					rect = r
				}
			}
		}
	} else if opts.Mode == ModeFullScreen && !opts.DisplayBounds.Empty() {
		sf := opts.ScaleFactor
		if sf <= 0 {
			sf = 1.0
		}
		db := opts.DisplayBounds.Canon()
		r := image.Rect(int(float64(db.Min.X)*sf), int(float64(db.Min.Y)*sf), int(float64(db.Max.X)*sf), int(float64(db.Max.Y)*sf)).Intersect(rect)
		if r.Dx() > 0 && r.Dy() > 0 {
			rect = r
		}
	} else if opts.Mode == ModeRegion && !opts.Region.Empty() {
		r := opts.Region.Canon().Intersect(rect)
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

	hBitmap, _, _ := procCreateCompatibleBitmap.Call(hdcScreen, uintptr(w), uintptr(h))
	if hBitmap == 0 {
		return nil, errors.New("CreateCompatibleBitmap failed")
	}
	defer procDeleteObject.Call(hBitmap)

	oldObj, _, _ := procSelectObject.Call(hdcMem, hBitmap)
	defer procSelectObject.Call(hdcMem, oldObj)

	ok, _, _ := procBitBlt.Call(
		hdcMem, 0, 0, uintptr(w), uintptr(h),
		hdcScreen, uintptr(r.Min.X), uintptr(r.Min.Y),
		srccopy|captureBlt,
	)
	if ok == 0 {
		return nil, errors.New("BitBlt failed")
	}

	if includeCursor {
		var ci cursorInfo
		ci.CbSize = uint32(unsafe.Sizeof(ci))
		if okCur, _, _ := procGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); okCur != 0 && (ci.Flags&cursorShowing) != 0 && ci.HCursor != 0 {
			cx := int(ci.PtScreenPos.X) - r.Min.X
			cy := int(ci.PtScreenPos.Y) - r.Min.Y
			if cx >= -32 && cy >= -32 && cx < w+32 && cy < h+32 {
				procDrawIconEx.Call(hdcMem, uintptr(cx), uintptr(cy), ci.HCursor, 0, 0, 0, 0, diNormal)
			}
		}
	}

	var bi bitmapInfoHeader
	bi.BiSize = uint32(unsafe.Sizeof(bi))
	bi.BiWidth = int32(w)
	bi.BiHeight = -int32(h) // top-down DIB
	bi.BiPlanes = 1
	bi.BiBitCount = 32
	bi.BiCompression = biRGB

	buf := make([]byte, w*h*4)
	lines, _, _ := procGetDIBits.Call(
		hdcMem, hBitmap, 0, uintptr(h),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&bi)),
		dibRGBColors,
	)
	if lines == 0 {
		return nil, errors.New("GetDIBits failed")
	}

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(buf); i += 4 {
		img.Pix[i+0] = buf[i+2] // R
		img.Pix[i+1] = buf[i+1] // G
		img.Pix[i+2] = buf[i+0] // B
		img.Pix[i+3] = 255      // A
	}
	return img, nil
}
