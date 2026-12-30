//go:build linux && !android && (amd64 || arm64 || loong64)

package appicon

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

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

func writeFileIfChanged(path string, data []byte, perm os.FileMode) (changed bool, err error) {
	if existing, rErr := os.ReadFile(path); rErr == nil && bytes.Equal(existing, data) {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	if err := os.WriteFile(path, data, perm); err != nil {
		return false, err
	}
	return true, nil
}

func isStaleMixedCaseEntry(name, canonicalBase string) bool {
	if name == "" || canonicalBase == "" {
		return false
	}
	if name == canonicalBase {
		return false
	}
	return strings.EqualFold(name, canonicalBase)
}

func systemDesktopMatchesExecutable(cleanExec, quotedExec string) bool {
	if cleanExec == "" {
		return false
	}
	for _, sysDir := range []string{"/usr/share/applications", "/usr/local/share/applications"} {
		raw, err := os.ReadFile(filepath.Join(sysDir, linuxAppSlug+".desktop"))
		if err != nil || len(raw) == 0 {
			continue
		}
		for _, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if !strings.HasPrefix(line, "Exec=") {
				continue
			}
			val := strings.TrimSpace(strings.TrimPrefix(line, "Exec="))
			if val == cleanExec || val == quotedExec || strings.HasPrefix(val, cleanExec+" ") || strings.HasPrefix(val, quotedExec+" ") {
				return true
			}
		}
	}
	return false
}

// SeedXDGIconAndDesktopEntry idempotently installs canonical myl4uncher icons across all
// standard hicolor sizes, refreshes the top-level hicolor theme timestamp so desktop icon
// caches invalidate stale artwork, cleans up legacy mixed-case .desktop duplicates, and
// ensures a single canonical myl4uncher.desktop entry.
func SeedXDGIconAndDesktopEntry(dataHome, execPath string) (iconsRoot string, err error) {
	dataHome = strings.TrimSpace(dataHome)
	if dataHome == "" {
		return "", nil
	}
	iconsRoot = filepath.Join(dataHome, "icons")
	hicolorDir := filepath.Join(iconsRoot, "hicolor")

	type sizeAsset struct {
		dir  string
		ext  string
		data []byte
	}
	assets := []sizeAsset{
		{dir: "32x32", ext: ".png", data: embeddedPNG32},
		{dir: "48x48", ext: ".png", data: embeddedPNG64},
		{dir: "64x64", ext: ".png", data: embeddedPNG64},
		{dir: "128x128", ext: ".png", data: embeddedPNG256},
		{dir: "256x256", ext: ".png", data: embeddedPNG256},
		{dir: "512x512", ext: ".png", data: embeddedPNG256},
		{dir: "scalable", ext: ".svg", data: embeddedSVG},
	}

	iconsChanged := false
	var latestAssetMod time.Time
	for _, appName := range []string{linuxAppSlug, linuxAppReverseID} {
		for _, a := range assets {
			dst := filepath.Join(hicolorDir, a.dir, "apps", appName+a.ext)
			changed, wErr := writeFileIfChanged(dst, a.data, 0o644)
			if wErr != nil {
				return "", wErr
			}
			if changed {
				iconsChanged = true
			}
			if st, sErr := os.Stat(dst); sErr == nil && st.ModTime().After(latestAssetMod) {
				latestAssetMod = st.ModTime()
			}
		}
	}

	// Remove any legacy mixed-case icon files (such as myL4uncher.png / myL4uncher.svg)
	// so icon theme loaders always resolve the canonical lowercase slug.
	for _, a := range assets {
		appsSubdir := filepath.Join(hicolorDir, a.dir, "apps")
		entries, rErr := os.ReadDir(appsSubdir)
		if rErr != nil {
			continue
		}
		target := linuxAppSlug + a.ext
		for _, ent := range entries {
			if !ent.IsDir() && isStaleMixedCaseEntry(ent.Name(), target) {
				if os.Remove(filepath.Join(appsSubdir, ent.Name())) == nil {
					iconsChanged = true
				}
			}
		}
	}

	// Refresh top-level hicolor directory mtime whenever an icon changes or when
	// hicolor's mtime lags behind any seeded icon file, invalidating KIconLoader and GTK caches.
	needTouchHicolor := iconsChanged
	if !needTouchHicolor && !latestAssetMod.IsZero() {
		if hSt, hErr := os.Stat(hicolorDir); hErr == nil && hSt.ModTime().Before(latestAssetMod) {
			needTouchHicolor = true
		}
	}
	if needTouchHicolor {
		now := time.Now()
		_ = os.Chtimes(hicolorDir, now, now)
	}

	cleanExec := sanitizeDesktopSingleLine(strings.TrimSpace(execPath))
	baseName := linuxAppSlug
	quotedExec := linuxAppSlug
	if cleanExec != "" {
		if b := sanitizeDesktopSingleLine(filepath.Base(cleanExec)); b != "" && b != "." && b != "/" {
			baseName = b
		}
		quotedExec = quoteDesktopExecPath(cleanExec)
	}

	if !strings.HasSuffix(baseName, ".test") {
		appsDir := filepath.Join(dataHome, "applications")
		appsChanged := false
		if entries, rErr := os.ReadDir(appsDir); rErr == nil {
			canonicalDesktop := linuxAppSlug + ".desktop"
			for _, ent := range entries {
				if ent.IsDir() {
					continue
				}
				if isStaleMixedCaseEntry(ent.Name(), canonicalDesktop) {
					if os.Remove(filepath.Join(appsDir, ent.Name())) == nil {
						appsChanged = true
					}
				}
			}
		}

		canonicalDesktopPath := filepath.Join(appsDir, linuxAppSlug+".desktop")
		if systemDesktopMatchesExecutable(cleanExec, quotedExec) {
			if os.Remove(canonicalDesktopPath) == nil {
				appsChanged = true
			}
		} else {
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
				"StartupWMClass=" + linuxAppSlug,
				"",
			}, "\n")
			if changed, _ := writeFileIfChanged(canonicalDesktopPath, []byte(desktopBody), 0o644); changed {
				appsChanged = true
			}
		}
		if appsChanged {
			now := time.Now()
			_ = os.Chtimes(appsDir, now, now)
		}
	}
	return iconsRoot, nil
}

func bootstrapPlatformAppIcon() {
	exe, _ := os.Executable()
	if resolved, err := filepath.EvalSymlinks(exe); err == nil && resolved != "" {
		exe = resolved
	}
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
