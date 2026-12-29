//go:build linux && !android && (amd64 || arm64 || loong64)

package platformfx

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/sys/unix"
)

var linuxRuntimeOnce sync.Once

// virtualOrDisplayOnlyDRMDrivers lists virtualized or display-only Linux DRM drivers
// that expose /sys/class/drm/renderD* without a hardware Vulkan physical device.
var virtualOrDisplayOnlyDRMDrivers = map[string]bool{
	"simpledrm":          true,
	"simple-framebuffer": true,
	"bochs":              true,
	"bochs-drm":          true,
	"cirrus":             true,
	"cirrus-qemu":        true,
	"vboxvideo":          true,
	"vmwgfx":             true,
	"virtio_gpu":         true,
	"virtio-pci":         true,
	"qxl":                true,
	"hyperv_drm":         true,
	"xen_drm_front":      true,
	"ast":                true,
	"mgag200":            true,
	"udl":                true,
	"vkms":               true,
	"evdi":               true,
}

// PrepareLinuxRuntime runs before mygo.App.Run. On real hardware Vulkan GPUs it leaves
// GSK_RENDERER, GDK_DISABLE, and GDK_BACKEND untouched so MyGo's official Linux backend
// runs unmodified. Only on virtualized VMs without a hardware Vulkan ICD does it select
// Cairo + disable GL/Vulkan.
func PrepareLinuxRuntime() {
	linuxRuntimeOnce.Do(func() {
		ensureUserDesktopEntry()
		if os.Getenv("GSK_RENDERER") == "" && os.Getenv("GDK_DISABLE") == "" && os.Getenv("GDK_DEBUG") == "" {
			if !hasHardwareVulkanCapableGPU() {
				_ = os.Setenv("GSK_RENDERER", "cairo")
				_ = os.Setenv("GDK_DISABLE", "gl,vulkan")
			}
		}
		installLinuxGTKStderrWarningFilter()
	})
}

// UseFixedPanelCanvas reports whether the active Linux session runs on Wayland, where
// xdg_toplevel surfaces recenter vertically on resize unless the OS surface keeps a
// fixed transparent canvas height paired with dynamic input-region clipping.
func UseFixedPanelCanvas() bool {
	if backend := strings.ToLower(strings.TrimSpace(os.Getenv("GDK_BACKEND"))); backend != "" {
		if strings.HasPrefix(backend, "x11") {
			return false
		}
		if strings.HasPrefix(backend, "wayland") {
			return true
		}
	}
	return os.Getenv("WAYLAND_DISPLAY") != "" || strings.EqualFold(os.Getenv("XDG_SESSION_TYPE"), "wayland")
}

func hasHardwareVulkanCapableGPU() bool {
	if os.Getenv("MYGO_GPU") == "0" {
		return false
	}
	var hwDrivers []string
	if m, _ := filepath.Glob("/dev/nvidia*"); len(m) > 0 {
		hwDrivers = append(hwDrivers, "nvidia")
	}
	nodes, _ := filepath.Glob("/sys/class/drm/renderD*")
	for _, node := range nodes {
		target, err := os.Readlink(filepath.Join(node, "device", "driver"))
		if err != nil {
			continue
		}
		drv := strings.ToLower(filepath.Base(target))
		if drv == "" || virtualOrDisplayOnlyDRMDrivers[drv] {
			continue
		}
		hwDrivers = append(hwDrivers, drv)
	}
	if _, err := os.Stat("/dev/dxg"); err == nil && os.Getenv("GALLIUM_DRIVER") == "d3d12" {
		hwDrivers = append(hwDrivers, "d3d12")
	}
	if len(hwDrivers) == 0 {
		return false
	}
	return hasInstalledHardwareVulkanICD(hwDrivers)
}

func hasInstalledHardwareVulkanICD(hwDrivers []string) bool {
	for _, envKey := range []string{"VK_DRIVER_FILES", "VK_ICD_FILENAMES"} {
		if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
			for _, p := range filepath.SplitList(v) {
				if p != "" && !strings.Contains(strings.ToLower(filepath.Base(p)), "lvp") {
					if _, err := os.Stat(p); err == nil {
						return true
					}
				}
			}
		}
	}
	icdDirs := []string{
		"/usr/share/vulkan/icd.d",
		"/etc/vulkan/icd.d",
		"/usr/local/share/vulkan/icd.d",
	}
	var icdNames []string
	for _, dir := range icdDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
				continue
			}
			lower := strings.ToLower(e.Name())
			if strings.Contains(lower, "lvp") || strings.Contains(lower, "lavapipe") {
				continue
			}
			icdNames = append(icdNames, lower)
		}
	}
	if len(icdNames) == 0 {
		return false
	}
	for _, drv := range hwDrivers {
		for _, icd := range icdNames {
			switch {
			case drv == "nvidia" && strings.Contains(icd, "nvidia"):
				return true
			case (drv == "i915" || drv == "xe") && strings.Contains(icd, "intel"):
				return true
			case (drv == "amdgpu" || drv == "radeon") && (strings.Contains(icd, "radeon") || strings.Contains(icd, "amd")):
				return true
			case drv == "nouveau" && (strings.Contains(icd, "nouveau") || strings.Contains(icd, "nvk")):
				return true
			case drv == "d3d12" && strings.Contains(icd, "dzn"):
				return true
			case !strings.Contains(icd, "intel") && !strings.Contains(icd, "radeon") && !strings.Contains(icd, "nvidia"):
				return true
			}
		}
	}
	return false
}

func isBenignLinuxGTKStartupWarning(line string) bool {
	if strings.Contains(line, `No property named "-gtk-icon-effect"`) ||
		strings.Contains(line, `No property named "-gtk-icon-source"`) ||
		strings.Contains(line, `No property named "-gtk-icon-shadow"`) ||
		strings.Contains(line, `No property named "-gtk-outline-radius"`) {
		return true
	}
	return false
}

func installLinuxGTKStderrWarningFilter() {
	if os.Getenv("MYL4_RAW_GTK_STDERR") == "1" {
		return
	}
	origFD, err := unix.Dup(2)
	if err != nil || origFD < 0 {
		return
	}
	rPipe, wPipe, err := os.Pipe()
	if err != nil {
		_ = unix.Close(origFD)
		return
	}
	if err := unix.Dup2(int(wPipe.Fd()), 2); err != nil {
		_ = rPipe.Close()
		_ = wPipe.Close()
		_ = unix.Close(origFD)
		return
	}
	_ = wPipe.Close()
	origOut := os.NewFile(uintptr(origFD), "stderr-real")

	go func() {
		defer origOut.Close()
		defer rPipe.Close()
		br := bufio.NewReaderSize(rPipe, 16*1024)
		skipBlank := false
		for {
			line, rErr := br.ReadString('\n')
			if len(line) > 0 {
				if isBenignLinuxGTKStartupWarning(line) {
					skipBlank = true
				} else if skipBlank && strings.TrimSpace(line) == "" {
					skipBlank = false
				} else {
					skipBlank = false
					_, _ = io.WriteString(origOut, line)
				}
			}
			if rErr != nil {
				return
			}
		}
	}()
}

func writeDesktopFileIfChanged(path string, content []byte) {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, content) {
		return
	}
	_ = os.WriteFile(path, content, 0o644)
}

func ensureUserDesktopEntry() {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil && resolved != "" {
		exe = resolved
	}
	base := filepath.Base(exe)
	if base == "" {
		return
	}

	dataHome := os.Getenv("XDG_DATA_HOME")
	if dataHome == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return
		}
		dataHome = filepath.Join(home, ".local", "share")
	}
	appsDir := filepath.Join(dataHome, "applications")
	if err := os.MkdirAll(appsDir, 0o755); err != nil {
		return
	}

	quotedExec := strings.ReplaceAll(exe, `\`, `\\`)
	quotedExec = strings.ReplaceAll(quotedExec, `"`, `\"`)
	quotedExec = strings.ReplaceAll(quotedExec, `$`, `\$`)
	quotedExec = strings.ReplaceAll(quotedExec, "`", "\\`")
	quotedExec = strings.ReplaceAll(quotedExec, "%", "%%")
	if strings.ContainsAny(quotedExec, " \t") {
		quotedExec = `"` + quotedExec + `"`
	}
	buildEntry := func(wmClass string) []byte {
		return []byte(fmt.Sprintf(`[Desktop Entry]
Type=Application
Version=1.0
Name=myL4uncher
Comment=Pure-Go Cross-Platform Productivity Launcher
Exec=%s --toggle
Icon=myl4uncher
StartupWMClass=%s
Terminal=false
Categories=Utility;
`, quotedExec, wmClass))
	}

	// Maintain a canonical myL4uncher.desktop entry so Wayland xdg-desktop-portal
	// GlobalShortcuts keeps a stable session token across binary renames or updates.
	canonicalPath := filepath.Join(appsDir, "myL4uncher.desktop")
	writeDesktopFileIfChanged(canonicalPath, buildEntry(base))
	if base != "myL4uncher" {
		writeDesktopFileIfChanged(filepath.Join(appsDir, base+".desktop"), buildEntry(base))
	}

	if os.Getenv("GIO_LAUNCHED_DESKTOP_FILE") == "" {
		_ = os.Setenv("GIO_LAUNCHED_DESKTOP_FILE", canonicalPath)
		_ = os.Setenv("GIO_LAUNCHED_DESKTOP_FILE_PID", strconv.Itoa(os.Getpid()))
	}
}
