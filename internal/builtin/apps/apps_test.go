package apps

import (
	"os"
	"path/filepath"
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

func TestParseDesktopEntryAndBuildMatchSpec(t *testing.T) {
	tmp := t.TempDir()

	// 1. Vendor shell-chain desktop entry (such as Xilinx Vitis 2025.2).
	vitisPath := filepath.Join(tmp, "Vitis 2025.2_1793988255523.desktop")
	vitisContent := `[Desktop Entry]
Type=Application
Name=Vitis 2025.2
Exec=/bin/sh -c "unset LD_LIBRARY_PATH; source /tools/Xilinx/settings64.sh && /tools/Xilinx/Vitis/2025.2/bin/vitis"
StartupWMClass=Vitis
`
	if err := os.WriteFile(vitisPath, []byte(vitisContent), 0o600); err != nil {
		t.Fatal(err)
	}
	vitisMeta := parseDesktopEntryFile(vitisPath)
	if vitisMeta.ExecPath != "/tools/Xilinx/Vitis/2025.2/bin/vitis" || vitisMeta.ExecBase != "vitis" {
		t.Fatalf("unexpected Vitis Exec parse: path=%q base=%q", vitisMeta.ExecPath, vitisMeta.ExecBase)
	}
	if vitisMeta.StartupWMClass != "Vitis" {
		t.Fatalf("expected StartupWMClass=Vitis, got %q", vitisMeta.StartupWMClass)
	}
	vitisSpec := BuildAppMatchSpec(mygo.InstalledApp{
		Name: "Vitis 2025.2",
		ID:   filepath.Base(vitisPath),
		Path: vitisPath,
	}, vitisMeta)
	if !containsStr(vitisSpec.ExecPaths, "/tools/Xilinx/Vitis/2025.2/bin/vitis") {
		t.Fatalf("expected Vitis ExecPath in spec: %+v", vitisSpec.ExecPaths)
	}
	if !containsStr(vitisSpec.WMClasses, "vitis") || !containsStr(vitisSpec.AppKeys, "vitis") {
		t.Fatalf("expected vitis in WMClasses/AppKeys: wm=%v keys=%v", vitisSpec.WMClasses, vitisSpec.AppKeys)
	}

	// 2. Flatpak reverse-DNS entry (`org.telegram.desktop.desktop` -> tail `telegram`, stripping generic `desktop`).
	tgPath := filepath.Join(tmp, "org.telegram.desktop.desktop")
	tgContent := `[Desktop Entry]
Type=Application
Name=Telegram Desktop
Name[zh_CN]=电报
Exec=/usr/bin/flatpak run --branch=stable --arch=x86_64 --command=telegram-desktop org.telegram.desktop -- %u
X-Flatpak=org.telegram.desktop
`
	if err := os.WriteFile(tgPath, []byte(tgContent), 0o600); err != nil {
		t.Fatal(err)
	}
	tgMeta := parseDesktopEntryFile(tgPath)
	if tgMeta.FlatpakID != "org.telegram.desktop" {
		t.Fatalf("expected FlatpakID org.telegram.desktop, got %q", tgMeta.FlatpakID)
	}
	tgSpec := BuildAppMatchSpec(mygo.InstalledApp{
		Name: "Telegram Desktop",
		ID:   "org.telegram.desktop.desktop",
		Path: tgPath,
	}, tgMeta)
	if !containsStr(tgSpec.DesktopIDs, "org.telegram.desktop") {
		t.Fatalf("expected org.telegram.desktop in DesktopIDs: %v", tgSpec.DesktopIDs)
	}
	if !containsStr(tgSpec.AppKeys, "telegram") {
		t.Fatalf("expected reverse-DNS tail 'telegram' in AppKeys: %v", tgSpec.AppKeys)
	}
	if containsStr(tgSpec.AppKeys, "desktop") {
		t.Fatalf("generic token 'desktop' must not pollute AppKeys: %v", tgSpec.AppKeys)
	}

	// 3. TerminalEmulator category flag.
	konsolePath := filepath.Join(tmp, "org.kde.konsole.desktop")
	konsoleContent := `[Desktop Entry]
Type=Application
Name=Konsole
Exec=env QT_QPA_PLATFORM=wayland /usr/bin/konsole
Categories=Qt;KDE;System;TerminalEmulator;
`
	if err := os.WriteFile(konsolePath, []byte(konsoleContent), 0o600); err != nil {
		t.Fatal(err)
	}
	konsoleMeta := parseDesktopEntryFile(konsolePath)
	if !konsoleMeta.IsTerminalEmulator {
		t.Fatalf("expected IsTerminalEmulator=true for Konsole")
	}
	if konsoleMeta.ExecPath != "/usr/bin/konsole" {
		t.Fatalf("expected /usr/bin/konsole, got %q", konsoleMeta.ExecPath)
	}

	// 4. Windows UWP AppUserModelID and Win32 .exe ID.
	uwpSpec := BuildAppMatchSpec(mygo.InstalledApp{
		Name: "Windows Terminal",
		ID:   "Microsoft.WindowsTerminal_8wekyb3d8bbwe!App",
		Path: `shell:AppsFolder\Microsoft.WindowsTerminal_8wekyb3d8bbwe!App`,
	}, DesktopEntryMeta{})
	if !containsStr(uwpSpec.AppKeys, "windowsterminal") {
		t.Fatalf("expected windowsterminal in UWP AppKeys: %v", uwpSpec.AppKeys)
	}
}

func TestScoreAndSelectBestWindowCandidate(t *testing.T) {
	codeSpec := BuildAppMatchSpec(mygo.InstalledApp{
		Name: "Visual Studio Code",
		ID:   "code.desktop",
		Path: "/usr/share/applications/code.desktop",
	}, DesktopEntryMeta{
		Name:           "Visual Studio Code",
		StartupWMClass: "Code",
		ExecPath:       "/usr/share/code/code",
		ExecBase:       "code",
	})
	codeSpec.SelfPID = 9999

	// Must never match self PID, myl4uncher windows, or VS Code Insiders.
	cands := []WindowCandidate{
		{ID: "self-pid", PID: 9999, DesktopFileName: "code", ResourceClass: "Code"},
		{ID: "launcher", PID: 1200, DesktopFileName: "myl4uncher", ResourceClass: "myl4uncher", Title: "Visual Studio Code"},
		{ID: "insiders", PID: 2200, DesktopFileName: "code-insiders", ResourceClass: "code-insiders", Title: "main.go - Visual Studio Code - Insiders"},
		{ID: "java-other", PID: 2300, ResourceClass: "java", Title: "Other Java Tool"},
	}
	if _, ok := SelectBestWindowCandidate(codeSpec, cands); ok {
		t.Fatalf("expected zero match when only self, launcher, insiders, and unrelated apps are open")
	}

	// Main unminimized window must beat dialog and minimized window; top-most wins ties.
	cands = append(cands,
		WindowCandidate{ID: "code-dialog", PID: 3100, DesktopFileName: "code", ResourceClass: "Code", Secondary: true},
		WindowCandidate{ID: "code-min", PID: 3101, DesktopFileName: "code", ResourceClass: "Code", Minimized: true},
		WindowCandidate{ID: "code-top", PID: 3102, DesktopFileName: "code", ResourceClass: "Code"},
		WindowCandidate{ID: "code-older", PID: 3103, DesktopFileName: "code", ResourceClass: "Code"},
	)
	best, ok := SelectBestWindowCandidate(codeSpec, cands)
	if !ok || best.ID != "code-top" {
		t.Fatalf("expected code-top to win, got ok=%v id=%q", ok, best.ID)
	}
}
