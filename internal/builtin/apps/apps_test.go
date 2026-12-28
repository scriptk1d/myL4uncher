package apps

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestMatchesExcludedPattern(t *testing.T) {
	app := mygo.InstalledApp{
		Name: "MyApp Uninstaller",
		Path: "/opt/internal/helper-daemon.desktop",
	}

	if !matchesExcludedPattern(app, "卸载程序", []string{"uninstall"}) {
		t.Fatalf("expected substring match on app name")
	}
	if !matchesExcludedPattern(app, "卸载程序", []string{"*helper*"}) {
		t.Fatalf("expected glob match on path basename/path")
	}
	if !matchesExcludedPattern(app, "卸载程序", []string{"/opt/internal/*"}) {
		t.Fatalf("expected full path glob match")
	}
	if !matchesExcludedPattern(app, "卸载程序", []string{"卸载"}) {
		t.Fatalf("expected match on Chinese app name")
	}
	if matchesExcludedPattern(app, "卸载程序", []string{"firefox", "chrome"}) {
		t.Fatalf("did not expect non-matching patterns to exclude app")
	}
}
