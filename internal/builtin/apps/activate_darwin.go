//go:build darwin

package apps

import (
	"os/exec"
	"strings"

	"github.com/scriptk1d/nothing/desktop"
)

// On macOS, desktop.Shell.LaunchApp invokes `NSWorkspace openURL:` on the `.app` bundle,
// which natively activates running applications, switches Spaces if needed, and sends
// `kAEReopenApplication` (`rapp`) to unminimize or reopen windows without spawning duplicates.
func tryActivateExistingAppWindow(_ desktop.InstalledApp, _ AppMatchSpec) bool {
	return false
}

func launchNewInstancePlatform(app desktop.InstalledApp) error {
	if app.Path != "" && strings.HasSuffix(strings.ToLower(app.Path), ".app") {
		return exec.Command("open", "-n", app.Path).Start()
	}
	return desktop.Shell.LaunchApp(app)
}
