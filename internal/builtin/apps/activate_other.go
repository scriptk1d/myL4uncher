//go:build (!linux || android) && !windows && !darwin

package apps

import "github.com/scriptk1d/nothing/desktop"

func tryActivateExistingAppWindow(_ desktop.InstalledApp, _ AppMatchSpec) bool {
	return false
}

func launchNewInstancePlatform(app desktop.InstalledApp) error {
	return desktop.Shell.LaunchApp(app)
}
