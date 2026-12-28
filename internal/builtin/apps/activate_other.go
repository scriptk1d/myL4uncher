//go:build (!linux || android) && !windows && !darwin

package apps

import "github.com/egoist/mygo"

func tryActivateExistingAppWindow(_ mygo.InstalledApp, _ AppMatchSpec) bool {
	return false
}

func launchNewInstancePlatform(app mygo.InstalledApp) error {
	return mygo.Shell.LaunchApp(app)
}
