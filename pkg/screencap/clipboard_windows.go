//go:build windows

package screencap

import (
	"bytes"
	"errors"
	"image"
	_ "image/png"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")

	procOpenClipboard            = modUser32.NewProc("OpenClipboard")
	procCloseClipboard           = modUser32.NewProc("CloseClipboard")
	procEmptyClipboard           = modUser32.NewProc("EmptyClipboard")
	procSetClipboardData         = modUser32.NewProc("SetClipboardData")
	procRegisterClipboardFormatW = modUser32.NewProc("RegisterClipboardFormatW")

	procGlobalAlloc   = modKernel32.NewProc("GlobalAlloc")
	procGlobalLock    = modKernel32.NewProc("GlobalLock")
	procGlobalUnlock  = modKernel32.NewProc("GlobalUnlock")
	procGlobalFree    = modKernel32.NewProc("GlobalFree")
	procRtlMoveMemory = modKernel32.NewProc("RtlMoveMemory")
)

const (
	cfDIB      = 8
	cfHDROP    = 15
	gmemMove   = 0x0002
	gmemZeroIn = 0x0040
)

func openClipboardWithRetry() error {
	for i := 0; i < 6; i++ {
		ok, _, _ := procOpenClipboard.Call(0)
		if ok != 0 {
			return nil
		}
		time.Sleep(15 * time.Millisecond)
	}
	return errors.New("Windows OpenClipboard failed (clipboard busy)")
}

func setGlobalClipboardBytes(format uintptr, data []byte) error {
	if len(data) == 0 {
		return errors.New("empty clipboard buffer")
	}
	hMem, _, _ := procGlobalAlloc.Call(gmemMove|gmemZeroIn, uintptr(len(data)))
	if hMem == 0 {
		return errors.New("GlobalAlloc failed")
	}
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		procGlobalFree.Call(hMem)
		return errors.New("GlobalLock failed")
	}
	procRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	procGlobalUnlock.Call(hMem)

	res, _, _ := procSetClipboardData.Call(format, hMem)
	if res == 0 {
		procGlobalFree.Call(hMem)
		return errors.New("SetClipboardData failed")
	}
	// Ownership of hMem transfers to Windows once SetClipboardData succeeds.
	return nil
}

func writeImageToClipboardNative(img *image.NRGBA, pngBytes []byte, primaryFallback func([]byte) error) error {
	if img == nil && len(pngBytes) > 0 {
		if decoded, _, err := image.Decode(bytes.NewReader(pngBytes)); err == nil {
			img = ToNRGBA(decoded)
		}
	}

	if err := openClipboardWithRetry(); err != nil {
		if primaryFallback != nil {
			return primaryFallback(pngBytes)
		}
		return err
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()

	wroteAny := false
	// 1. Write registered "PNG" format for full alpha transparency in modern apps.
	if namePtr, err := syscall.UTF16PtrFromString("PNG"); err == nil {
		if pngFmt, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(namePtr))); pngFmt != 0 {
			if err := setGlobalClipboardBytes(pngFmt, pngBytes); err == nil {
				wroteAny = true
			}
		}
	}

	// 2. Write standard CF_DIB (bottom-up 32-bit BGRA) for universal compatibility (Paint, Office, chat apps).
	if img != nil {
		if dib := EncodeCF_DIB(img); len(dib) > 0 {
			if err := setGlobalClipboardBytes(cfDIB, dib); err == nil {
				wroteAny = true
			}
		}
	}

	if wroteAny {
		return nil
	}
	if primaryFallback != nil {
		return primaryFallback(pngBytes)
	}
	return errors.New("failed to write PNG/CF_DIB image to Windows clipboard")
}

func writeFileToClipboardNative(absPath string, primaryFallback func(...string) error) error {
	// DROPFILES header (20 bytes): pFiles=20, pt=(0,0), fNC=0, fWide=1 (UTF-16LE)
	u16 := utf16.Encode([]rune(absPath))
	// Double NUL terminator required by CF_HDROP
	u16 = append(u16, 0, 0)

	buf := make([]byte, 20+len(u16)*2)
	buf[0] = 20 // pFiles = 20
	buf[16] = 1 // fWide = TRUE
	off := 20
	for _, ch := range u16 {
		buf[off+0] = byte(ch)
		buf[off+1] = byte(ch >> 8)
		off += 2
	}

	if err := openClipboardWithRetry(); err != nil {
		if primaryFallback != nil {
			return primaryFallback(absPath)
		}
		return err
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()

	if err := setGlobalClipboardBytes(cfHDROP, buf); err != nil {
		if primaryFallback != nil {
			return primaryFallback(absPath)
		}
		return err
	}
	return nil
}

func readImageFromClipboardNative() ([]byte, error) {
	return nil, errors.New("no image in clipboard")
}

func readTextFromClipboardNative() (string, error) {
	return "", errors.New("no text in clipboard")
}
