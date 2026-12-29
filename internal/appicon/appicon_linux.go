//go:build linux && !android && (amd64 || arm64 || loong64)

package appicon

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/scriptk1d/nothing/desktop"
)

const (
	linuxAppSlug      = "myl4uncher"
	linuxAppReverseID = "io.github.scriptk1d.myl4uncher"
)

func sanitizeDesktopSingleLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == 0 || (r < 0x20 && r != '\t') {
			return -1
		}
		return r
	}, s)
}

func quoteDesktopExecPath(execPath string) string {
	clean := sanitizeDesktopSingleLine(strings.TrimSpace(execPath))
	if clean == "" {
		return linuxAppSlug
	}
	pct := strings.ReplaceAll(clean, "%", "%%")
	const reserved = " \t\"'\\><~|&;$*?#()`"
	if !strings.ContainsAny(clean, reserved) {
		return pct
	}
	escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`).Replace(pct)
	return `"` + escaped + `"`
}

func ensureOwnedTempXDGDir() (string, error) {
	uid := os.Getuid()
	cand := filepath.Join(os.TempDir(), fmt.Sprintf("myl4uncher-xdg-data-%d", uid))
	if err := os.MkdirAll(cand, 0o700); err == nil {
		if st, lErr := os.Lstat(cand); lErr == nil && st.IsDir() && st.Mode()&os.ModeSymlink == 0 {
			if sysSt, ok := st.Sys().(*syscall.Stat_t); ok && int(sysSt.Uid) == uid {
				_ = os.Chmod(cand, 0o700)
				return cand, nil
			}
		}
	}
	return os.MkdirTemp("", fmt.Sprintf("myl4uncher-xdg-data-%d-*", uid))
}

func resolveXDGDataHome() string {
	if v := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); v != "" {
		return v
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return filepath.Join(home, ".local", "share")
	}
	return ""
}

func writeFileIfChanged(path string, data []byte, perm os.FileMode) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, data) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, perm)
}

// SeedXDGIconAndDesktopEntry idempotently installs myl4uncher icons into dataHome/icons/hicolor
// and writes dataHome/applications/myl4uncher.desktop so Wayland compositors and GTK4 resolve the icon immediately.
func SeedXDGIconAndDesktopEntry(dataHome, execPath string) (iconsRoot string, err error) {
	dataHome = strings.TrimSpace(dataHome)
	if dataHome == "" {
		return "", nil
	}
	iconsRoot = filepath.Join(dataHome, "icons")
	for _, appName := range []string{linuxAppSlug, linuxAppReverseID} {
		if wErr := writeFileIfChanged(filepath.Join(iconsRoot, "hicolor", "64x64", "apps", appName+".png"), embeddedPNG64, 0o644); wErr != nil {
			return "", wErr
		}
		if wErr := writeFileIfChanged(filepath.Join(iconsRoot, "hicolor", "256x256", "apps", appName+".png"), embeddedPNG256, 0o644); wErr != nil {
			return "", wErr
		}
		if wErr := writeFileIfChanged(filepath.Join(iconsRoot, "hicolor", "scalable", "apps", appName+".svg"), embeddedSVG, 0o644); wErr != nil {
			return "", wErr
		}
	}

	wmClass := linuxAppSlug
	quotedExec := linuxAppSlug
	cleanExec := sanitizeDesktopSingleLine(strings.TrimSpace(execPath))
	if cleanExec != "" {
		base := sanitizeDesktopSingleLine(filepath.Base(cleanExec))
		if base != "" && base != "." && base != "/" && !strings.ContainsAny(base, " \t\"'\\") {
			wmClass = base
		}
		quotedExec = quoteDesktopExecPath(cleanExec)
	}
	if wmClass != "" && wmClass != linuxAppSlug && wmClass != linuxAppReverseID && !strings.HasSuffix(wmClass, ".test") {
		_ = writeFileIfChanged(filepath.Join(iconsRoot, "hicolor", "256x256", "apps", wmClass+".png"), embeddedPNG256, 0o644)
		_ = writeFileIfChanged(filepath.Join(iconsRoot, "hicolor", "scalable", "apps", wmClass+".svg"), embeddedSVG, 0o644)
	}

	if !strings.HasSuffix(wmClass, ".test") {
		desktopBody := strings.Join([]string{
			"[Desktop Entry]",
			"Type=Application",
			"Version=1.0",
			"Name=myL4uncher",
			"GenericName=Productivity Launcher & Developer Workbench",
			"Comment=Desktop Launcher, Calculator, Clipboard History, Password Vault, Notes, and LAN File Sharing",
			"Exec=" + quotedExec,
			"Icon=" + linuxAppSlug,
			"Terminal=false",
			"Categories=Utility;Development;System;Network;",
			"StartupWMClass=" + wmClass,
			"",
		}, "\n")
		_ = writeFileIfChanged(filepath.Join(dataHome, "applications", linuxAppSlug+".desktop"), []byte(desktopBody), 0o644)
		if wmClass != "" && wmClass != linuxAppSlug {
			_ = writeFileIfChanged(filepath.Join(dataHome, "applications", wmClass+".desktop"), []byte(desktopBody), 0o644)
		}
	}
	return iconsRoot, nil
}

func bootstrapPlatformAppIcon() {
	exe, _ := os.Executable()
	resolvedRoot := ""
	if root, err := SeedXDGIconAndDesktopEntry(resolveXDGDataHome(), exe); err == nil && root != "" {
		resolvedRoot = root
	} else if tmpIcons, tErr := ensureOwnedTempXDGDir(); tErr == nil && tmpIcons != "" {
		if root2, err2 := SeedXDGIconAndDesktopEntry(tmpIcons, exe); err2 == nil {
			resolvedRoot = root2
		}
	}
	desktop.RegisterLinuxIconTheme(resolvedRoot, linuxAppSlug)
}

func applyPlatformWindowIcon(win *desktop.Window) {
	desktop.SetWindowIconName(win, linuxAppSlug)
}
