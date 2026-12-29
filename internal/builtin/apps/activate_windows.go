//go:build windows

package apps

import (
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"github.com/scriptk1d/nothing/desktop"
)

var (
	modUser32   = syscall.NewLazyDLL("user32.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")
	modDwmapi   = syscall.NewLazyDLL("dwmapi.dll")

	procFindWindowExW              = modUser32.NewProc("FindWindowExW")
	procIsWindowVisible            = modUser32.NewProc("IsWindowVisible")
	procIsIconic                   = modUser32.NewProc("IsIconic")
	procGetWindow                  = modUser32.NewProc("GetWindow")
	procGetWindowLongW             = modUser32.NewProc("GetWindowLongW")
	procGetWindowRect              = modUser32.NewProc("GetWindowRect")
	procGetWindowTextW             = modUser32.NewProc("GetWindowTextW")
	procGetClassNameW              = modUser32.NewProc("GetClassNameW")
	procGetWindowThreadProcessId   = modUser32.NewProc("GetWindowThreadProcessId")
	procGetForegroundWindow        = modUser32.NewProc("GetForegroundWindow")
	procGetLastActivePopup         = modUser32.NewProc("GetLastActivePopup")
	procShowWindow                 = modUser32.NewProc("ShowWindow")
	procBringWindowToTop           = modUser32.NewProc("BringWindowToTop")
	procSetForegroundWindow        = modUser32.NewProc("SetForegroundWindow")
	procSetFocus                   = modUser32.NewProc("SetFocus")
	procAttachThreadInput          = modUser32.NewProc("AttachThreadInput")
	procOpenProcess                = modKernel32.NewProc("OpenProcess")
	procQueryFullProcessImageNameW = modKernel32.NewProc("QueryFullProcessImageNameW")
	procCloseHandle                = modKernel32.NewProc("CloseHandle")
	procGetCurrentThreadId         = modKernel32.NewProc("GetCurrentThreadId")
	procDwmGetWindowAttribute      = modDwmapi.NewProc("DwmGetWindowAttribute")
)

const (
	gwOwner                        = 4
	wsExToolWindow                 = 0x00000080
	wsExAppWindow                  = 0x00040000
	wsExNoActivate                 = 0x08000000
	swRestore                      = 9
	dwmwaCloaked                   = 14
	dwmCloakedApp                  = 0x1
	processQueryLimitedInformation = 0x1000
)

var gwlExStyleIndex = -20

type winRect struct {
	Left, Top, Right, Bottom int32
}

var excludedWinShellHosts = map[string]bool{
	"textinputhost":           true,
	"searchhost":              true,
	"shellexperiencehost":     true,
	"startmenuexperiencehost": true,
	"lockapp":                 true,
}

func tryActivateExistingAppWindow(app desktop.InstalledApp, spec AppMatchSpec) bool {
	if strings.HasSuffix(strings.ToLower(app.Path), ".lnk") {
		base := strings.ToLower(strings.TrimSuffix(filepath.Base(app.Path), filepath.Ext(app.Path)))
		if !isGenericAppToken(base) {
			spec.AppKeys = appendUniqueLower(spec.AppKeys, base)
		}
	}

	cands := enumerateWin32Windows()
	best, ok := SelectBestWindowCandidate(spec, cands)
	if !ok || best.ID == "" {
		return false
	}
	hwndVal, err := strconv.ParseUint(best.ID, 10, 64)
	if err != nil || hwndVal == 0 {
		return false
	}
	return focusWin32Window(uintptr(hwndVal))
}

func launchNewInstancePlatform(app desktop.InstalledApp) error {
	return desktop.Shell.LaunchApp(app)
}

func enumerateWin32Windows() []WindowCandidate {
	var cands []WindowCandidate
	seen := make(map[uintptr]bool, 128)
	coreWinClass, _ := syscall.UTF16PtrFromString("Windows.UI.Core.CoreWindow")

	var hwnd uintptr
	for iter := 0; iter < 4096; iter++ {
		next, _, _ := procFindWindowExW.Call(0, hwnd, 0, 0)
		if next == 0 || seen[next] {
			break
		}
		hwnd = next
		seen[hwnd] = true

		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			continue
		}

		var cloaked uint32
		hr, _, _ := procDwmGetWindowAttribute.Call(hwnd, dwmwaCloaked, uintptr(unsafe.Pointer(&cloaked)), 4)
		if hr == 0 && (cloaked&dwmCloakedApp) != 0 {
			continue
		}

		exRaw, _, _ := procGetWindowLongW.Call(hwnd, uintptr(gwlExStyleIndex))
		exStyle := uint32(exRaw)
		if (exStyle & wsExNoActivate) != 0 {
			continue
		}
		if (exStyle&wsExToolWindow) != 0 && (exStyle&wsExAppWindow) == 0 {
			continue
		}

		iconic, _, _ := procIsIconic.Call(hwnd)
		if iconic == 0 {
			var r winRect
			if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok != 0 {
				if r.Right-r.Left <= 1 || r.Bottom-r.Top <= 1 {
					continue
				}
			}
		}

		owner, _, _ := procGetWindow.Call(hwnd, gwOwner)
		secondary := owner != 0 && (exStyle&wsExAppWindow) == 0

		clsName := readWinClassName(hwnd)
		title := readWinTitle(hwnd)

		var pid uint32
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))

		// Resolve hosted UWP client PID inside ApplicationFrameHost.exe.
		if clsName == "ApplicationFrameWindow" && coreWinClass != nil {
			child, _, _ := procFindWindowExW.Call(hwnd, 0, uintptr(unsafe.Pointer(coreWinClass)), 0)
			if child != 0 {
				var childPID uint32
				procGetWindowThreadProcessId.Call(child, uintptr(unsafe.Pointer(&childPID)))
				if childPID != 0 && childPID != pid {
					pid = childPID
				}
			}
		}

		exePath := queryProcessExePath(pid)
		if exePath != "" {
			exeBase := strings.ToLower(strings.TrimSuffix(filepath.Base(exePath), filepath.Ext(exePath)))
			if excludedWinShellHosts[exeBase] {
				continue
			}
		} else if title == "" {
			continue
		}

		cands = append(cands, WindowCandidate{
			ID:            strconv.FormatUint(uint64(hwnd), 10),
			PID:           int(pid),
			ResourceClass: clsName,
			ExePath:       exePath,
			Title:         title,
			Minimized:     iconic != 0,
			Secondary:     secondary,
		})
	}
	return cands
}

func readWinClassName(hwnd uintptr) string {
	var buf [256]uint16
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

func readWinTitle(hwnd uintptr) string {
	var buf [512]uint16
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

func queryProcessExePath(pid uint32) string {
	if pid == 0 {
		return ""
	}
	h, _, _ := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if h == 0 {
		return ""
	}
	defer procCloseHandle.Call(h)

	var buf [1024]uint16
	size := uint32(len(buf))
	ok, _, _ := procQueryFullProcessImageNameW.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if ok == 0 || size == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:size])
}

func focusWin32Window(targetHwnd uintptr) bool {
	focusHwnd := targetHwnd
	if popup, _, _ := procGetLastActivePopup.Call(targetHwnd); popup != 0 && popup != targetHwnd {
		if vis, _, _ := procIsWindowVisible.Call(popup); vis != 0 {
			focusHwnd = popup
		}
	}

	if iconic, _, _ := procIsIconic.Call(targetHwnd); iconic != 0 {
		procShowWindow.Call(targetHwnd, swRestore)
	}
	if focusHwnd != targetHwnd {
		if iconic, _, _ := procIsIconic.Call(focusHwnd); iconic != 0 {
			procShowWindow.Call(focusHwnd, swRestore)
		}
	}

	fgHwnd, _, _ := procGetForegroundWindow.Call()
	var fgTid, targetTid uint32
	if fgHwnd != 0 {
		ft, _, _ := procGetWindowThreadProcessId.Call(fgHwnd, 0)
		fgTid = uint32(ft)
	}
	tt, _, _ := procGetWindowThreadProcessId.Call(focusHwnd, 0)
	targetTid = uint32(tt)
	ct, _, _ := procGetCurrentThreadId.Call()
	curTid := uint32(ct)

	attachedFG := false
	attachedTarget := false
	if fgTid != 0 && fgTid != curTid {
		r, _, _ := procAttachThreadInput.Call(uintptr(curTid), uintptr(fgTid), 1)
		attachedFG = r != 0
	}
	if targetTid != 0 && targetTid != curTid && targetTid != fgTid {
		r, _, _ := procAttachThreadInput.Call(uintptr(curTid), uintptr(targetTid), 1)
		attachedTarget = r != 0
	}

	procBringWindowToTop.Call(focusHwnd)
	res, _, _ := procSetForegroundWindow.Call(focusHwnd)
	procSetFocus.Call(focusHwnd)

	if attachedTarget {
		procAttachThreadInput.Call(uintptr(curTid), uintptr(targetTid), 0)
	}
	if attachedFG {
		procAttachThreadInput.Call(uintptr(curTid), uintptr(fgTid), 0)
	}

	if res != 0 {
		return true
	}
	nowFG, _, _ := procGetForegroundWindow.Call()
	return nowFG == focusHwnd || nowFG == targetHwnd
}
