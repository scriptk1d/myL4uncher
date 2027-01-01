package app

import (
	"os"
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

// SyncLinuxRendererEnv keeps the UI GPU probe consistent with GTK4 renderer selection.
// When PrepareLinuxRuntime selects Cairo / disables Vulkan on virtualized displays
// (such as virtio_gpu, vmwgfx, qxl, or headless framebuffers) and the user has not
// explicitly set MYGO_GPU, setting MYGO_GPU=0 prevents loading libvulkan.so.1 /
// libvulkan_virtio.so against a non-Vulkan Cairo surface.
func SyncLinuxRendererEnv() {
	for k, v := range computeLinuxRendererEnvSync(runtime.GOOS, os.Getenv) {
		_ = os.Setenv(k, v)
	}
}
