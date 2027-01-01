//go:build linux

package screencap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func activeApplicationNative(ctx context.Context) (ActiveAppInfo, error) {
	cctx, cancel := context.WithTimeout(ctx, 220*time.Millisecond)
	defer cancel()

	// 1. Hyprland activewindow JSON
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
		if bin, err := exec.LookPath("hyprctl"); err == nil {
			if out, err := exec.CommandContext(cctx, bin, "activewindow", "-j").Output(); err == nil {
				var aw struct {
					Class string `json:"class"`
					Title string `json:"title"`
					PID   int    `json:"pid"`
				}
				if json.Unmarshal(out, &aw) == nil && (aw.Class != "" || aw.Title != "") {
					proc := aw.Class
					if proc == "" && aw.PID > 0 {
						proc = readLinuxProcComm(aw.PID)
					}
					return ActiveAppInfo{ProcessName: proc, WindowTitle: aw.Title, PID: aw.PID}, nil
				}
			}
		}
	}

	// 2. X11 xdotool active window
	if os.Getenv("DISPLAY") != "" {
		if bin, err := exec.LookPath("xdotool"); err == nil {
			if widBytes, err := exec.CommandContext(cctx, bin, "getactivewindow").Output(); err == nil {
				wid := strings.TrimSpace(string(widBytes))
				if wid != "" {
					var info ActiveAppInfo
					if nameBytes, err := exec.CommandContext(cctx, bin, "getwindowname", wid).Output(); err == nil {
						info.WindowTitle = strings.TrimSpace(string(nameBytes))
					}
					if pidBytes, err := exec.CommandContext(cctx, bin, "getwindowpid", wid).Output(); err == nil {
						if pid, pErr := strconv.Atoi(strings.TrimSpace(string(pidBytes))); pErr == nil && pid > 0 {
							info.PID = pid
							info.ProcessName = readLinuxProcComm(pid)
						}
					}
					if info.ProcessName != "" || info.WindowTitle != "" {
						return info, nil
					}
				}
			}
		}
	}

	return ActiveAppInfo{}, errors.New("active application unavailable")
}

func readLinuxProcComm(pid int) string {
	if exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid)); err == nil && exe != "" {
		return filepath.Base(exe)
	}
	if b, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid)); err == nil {
		return strings.TrimSpace(string(b))
	}
	return ""
}
