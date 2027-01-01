//go:build windows

package screencap

import (
	"context"
	"errors"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	procOpenProcess            = modKernel32.NewProc("OpenProcess")
	procQueryFullProcessImageW = modKernel32.NewProc("QueryFullProcessImageNameW")
	procCloseHandle            = modKernel32.NewProc("CloseHandle")
)

const processQueryLimitedInformation = 0x1000

func activeApplicationNative(_ context.Context) (ActiveAppInfo, error) {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return ActiveAppInfo{}, errors.New("no foreground window")
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))

	var title string
	if tLen, _, _ := procGetWindowTextLengthW.Call(hwnd); tLen > 0 && tLen < 512 {
		buf := make([]uint16, tLen+1)
		procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		title = syscall.UTF16ToString(buf)
	}

	var procName string
	if pid > 0 {
		hProc, _, _ := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
		if hProc != 0 {
			defer procCloseHandle.Call(hProc)
			buf := make([]uint16, 512)
			sz := uint32(len(buf))
			if ok, _, _ := procQueryFullProcessImageW.Call(hProc, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&sz))); ok != 0 && sz > 0 {
				procName = filepath.Base(syscall.UTF16ToString(buf[:sz]))
			}
		}
	}

	return ActiveAppInfo{
		ProcessName: procName,
		WindowTitle: title,
		PID:         int(pid),
	}, nil
}
