package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func hasCSVToken(raw, target string) bool {
	target = strings.ToLower(strings.TrimSpace(target))
	if target == "" {
		return false
	}
	for _, part := range strings.Split(raw, ",") {
		if strings.ToLower(strings.TrimSpace(part)) == target {
			return true
		}
	}
	return false
}

func computeLinuxRendererEnvSync(goos string, getenv func(string) string) map[string]string {
	if goos != "linux" || getenv == nil {
		return nil
	}
	if strings.TrimSpace(getenv("MYGO_GPU")) != "" {
		return nil
	}
	gsk := strings.ToLower(strings.TrimSpace(getenv("GSK_RENDERER")))
	vulkanDisabled := gsk == "cairo" ||
		hasCSVToken(getenv("GDK_DISABLE"), "vulkan") ||
		hasCSVToken(getenv("GDK_DEBUG"), "vulkan-disable")
	if !vulkanDisabled {
		return nil
	}
	return map[string]string{"MYGO_GPU": "0"}
}

// ensureKDEScreenshotDesktopPermission appends X-KDE-DBUS-Restricted-Interfaces=org.kde.KWin.ScreenShot2
// to the user's local .desktop entry so KDE Plasma 6 allows zero-latency raw-FD D-Bus capture.
func ensureKDEScreenshotDesktopPermission() {
	if runtime.GOOS != "linux" {
		return
	}
	dataHome := strings.TrimSpace(os.Getenv("XDG_DATA_HOME"))
	if dataHome == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return
		}
		dataHome = filepath.Join(home, ".local", "share")
	}
	p := filepath.Join(dataHome, "applications", linuxAppDesktopSlug+".desktop")
	raw, err := os.ReadFile(p)
	if err != nil {
		return
	}
	txt := string(raw)
	if strings.Contains(txt, "org.kde.KWin.ScreenShot2") {
		return
	}
	if !strings.HasSuffix(txt, "\n") {
		txt += "\n"
	}
	txt += "X-KDE-DBUS-Restricted-Interfaces=org.kde.KWin.ScreenShot2\n"
	_ = os.WriteFile(p, []byte(txt), 0o644)
}

// SyncLinuxRendererEnv keeps the UI GPU probe consistent with GTK4 renderer selection.
// When PrepareLinuxRuntime selects Cairo / disables Vulkan on virtualized displays
// (such as virtio_gpu, vmwgfx, qxl, or headless framebuffers) and the user has not
// explicitly set MYGO_GPU, setting MYGO_GPU=0 prevents loading libvulkan.so.1 /
// libvulkan_virtio.so against a non-Vulkan Cairo surface.
func SyncLinuxRendererEnv() {
	for k, v := range computeLinuxRendererEnvSync(runtime.GOOS, os.Getenv) {
		_ = os.Setenv(k, v)
	}
	ensureKDEScreenshotDesktopPermission()
}
