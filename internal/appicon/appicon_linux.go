//go:build linux && !android && (amd64 || arm64 || loong64)

package appicon

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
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

func isLegacyUserDesktopEntry(name string) bool {
	if name == "" || name == linuxAppReverseID+".desktop" {
		return false
	}
	return strings.EqualFold(name, linuxAppSlug+".desktop") || strings.EqualFold(name, linuxAppReverseID+".desktop")
}

func systemDesktopMatchesExecutableInDirs(sysDirs []string, desktopFile, cleanExec, quotedExec string) string {
	if cleanExec == "" || desktopFile == "" {
		return ""
	}
	for _, sysDir := range sysDirs {
		cand := filepath.Join(sysDir, desktopFile)
		raw, err := os.ReadFile(cand)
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
				return cand
			}
		}
	}
	return ""
}

func hasValidReverseDNSDesktopID(desktopPath string) bool {
	desktopPath = strings.TrimSpace(desktopPath)
	if desktopPath == "" {
		return false
	}
	base := filepath.Base(desktopPath)
	if !strings.HasSuffix(base, ".desktop") {
		return false
	}
	id := strings.TrimSuffix(base, ".desktop")
	return strings.Contains(id, ".") && id == linuxAppReverseID
}

func shouldOverridePortalDesktopEnv(curEnv string) bool {
	curEnv = strings.TrimSpace(curEnv)
	if curEnv == "" {
		return true
	}
	if !hasValidReverseDNSDesktopID(curEnv) {
		return true
	}
	if _, err := os.Stat(curEnv); err != nil {
		return true
	}
	return false
}

// EnsureLinuxPortalIdentity ensures GIO_LAUNCHED_DESKTOP_FILE points to the
// canonical reverse-DNS desktop entry (io.github.scriptk1d.myl4uncher.desktop)
// required by xdg-desktop-portal Registry.Register on Linux Wayland.
func EnsureLinuxPortalIdentity() {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return
	}
	if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil && resolved != "" {
		exe = resolved
	}
	if strings.HasSuffix(filepath.Base(exe), ".test") {
		return
	}
	dataHome := resolveXDGDataHome()
	desktopPath := ensureCanonicalReverseDesktopFile(dataHome, exe, []string{"/usr/share/applications", "/usr/local/share/applications"})
	if desktopPath != "" && shouldOverridePortalDesktopEnv(os.Getenv("GIO_LAUNCHED_DESKTOP_FILE")) {
		_ = os.Setenv("GIO_LAUNCHED_DESKTOP_FILE", desktopPath)
		_ = os.Setenv("GIO_LAUNCHED_DESKTOP_FILE_PID", strconv.Itoa(os.Getpid()))
	}
	if hint := strings.TrimSpace(os.Getenv("BAMF_DESKTOP_FILE_HINT")); hint != "" && !hasValidReverseDNSDesktopID(hint) {
		_ = os.Unsetenv("BAMF_DESKTOP_FILE_HINT")
	}
	normalizeWaylandGTKIMModule()
}

func isWaylandSessionEnv() bool {
	if backend := strings.ToLower(strings.TrimSpace(os.Getenv("GDK_BACKEND"))); backend != "" {
		if strings.HasPrefix(backend, "x11") {
			return false
		}
		if strings.HasPrefix(backend, "wayland") {
			return true
		}
	}
	return strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != "" ||
		strings.EqualFold(strings.TrimSpace(os.Getenv("XDG_SESSION_TYPE")), "wayland")
}

func hasGTK4IMModuleInRoots(moduleName string, roots []string) bool {
	mod := strings.ToLower(strings.TrimSpace(moduleName))
	if mod == "" {
		return false
	}
	needle := mod
	if needle == "fcitx" {
		needle = "fcitx"
	}
	for _, root := range roots {
		matches, _ := filepath.Glob(filepath.Join(root, "*", "immodules", "*.so"))
		for _, m := range matches {
			base := strings.ToLower(filepath.Base(m))
			if strings.Contains(base, needle) {
				return true
			}
		}
	}
	return false
}

func resolveWaylandGTKIMModule(curModule string, wayland bool, gtk4Roots []string) (next string, change bool) {
	if !wayland {
		return curModule, false
	}
	mod := strings.ToLower(strings.TrimSpace(curModule))
	if mod == "" || mod == "wayland" || mod == "simple" || mod == "none" {
		return curModule, false
	}
	// Legacy X11/GTK3 environment variables such as GTK_IM_MODULE=fcitx or ibus
	// cause GTK4 on Wayland to fall back to gtk-im-context-simple (breaking CJK IME)
	// when the matching GTK4 immodule shared library is not installed.
	if mod == "fcitx" || mod == "fcitx5" || mod == "ibus" {
		if !hasGTK4IMModuleInRoots(mod, gtk4Roots) {
			return "wayland", true
		}
	}
	return curModule, false
}

func normalizeWaylandGTKIMModule() {
	gtk4Roots := []string{
		"/usr/lib/gtk-4.0",
		"/usr/lib64/gtk-4.0",
		"/usr/lib/x86_64-linux-gnu/gtk-4.0",
		"/usr/lib/aarch64-linux-gnu/gtk-4.0",
		"/usr/lib/loongarch64-linux-gnu/gtk-4.0",
		"/usr/local/lib/gtk-4.0",
	}
	if next, change := resolveWaylandGTKIMModule(os.Getenv("GTK_IM_MODULE"), isWaylandSessionEnv(), gtk4Roots); change {
		_ = os.Setenv("GTK_IM_MODULE", next)
	}
}

func ensureCanonicalReverseDesktopFile(dataHome, execPath string, sysDirs []string) string {
	cleanExec := sanitizeDesktopSingleLine(strings.TrimSpace(execPath))
	baseName := linuxAppSlug
	quotedExec := linuxAppSlug
	if cleanExec != "" {
		if b := sanitizeDesktopSingleLine(filepath.Base(cleanExec)); b != "" && b != "." && b != "/" {
			baseName = b
		}
		quotedExec = quoteDesktopExecPath(cleanExec)
	}
	if strings.HasSuffix(baseName, ".test") {
		return ""
	}

	canonicalFilename := linuxAppReverseID + ".desktop"
	appsDir := ""
	if strings.TrimSpace(dataHome) != "" {
		appsDir = filepath.Join(strings.TrimSpace(dataHome), "applications")
	}
	appsChanged := false
	if appsDir != "" {
		if entries, rErr := os.ReadDir(appsDir); rErr == nil {
			for _, ent := range entries {
				if ent.IsDir() {
					continue
				}
				if isLegacyUserDesktopEntry(ent.Name()) {
					if os.Remove(filepath.Join(appsDir, ent.Name())) == nil {
						appsChanged = true
					}
				}
			}
		}
	}

	// If a system-installed reverse-DNS desktop entry already points to this executable,
	// reuse it directly and remove any redundant user copy.
	if sysReverse := systemDesktopMatchesExecutableInDirs(sysDirs, canonicalFilename, cleanExec, quotedExec); sysReverse != "" {
		if appsDir != "" {
			if os.Remove(filepath.Join(appsDir, canonicalFilename)) == nil {
				appsChanged = true
			}
			if appsChanged {
				now := time.Now()
				_ = os.Chtimes(appsDir, now, now)
			}
		}
		return sysReverse
	}

	if appsDir == "" {
		return ""
	}

	// If a system package installed a single-segment myl4uncher.desktop entry for the
	// same executable, mark the user-local reverse-DNS portal entry NoDisplay=true so
	// desktop application menus do not show duplicate launcher icons.
	hasSystemLegacy := systemDesktopMatchesExecutableInDirs(sysDirs, linuxAppSlug+".desktop", cleanExec, quotedExec) != ""

	lines := []string{
		"[Desktop Entry]",
		"Type=Application",
		"Version=1.0",
		"Name=myL4uncher",
		"GenericName=Productivity Launcher & Developer Workbench",
		"Comment=Desktop Launcher, Calculator, Clipboard History, Password Vault, Notes, and LAN File Sharing",
		"Exec=" + quotedExec,
		"Icon=" + linuxAppReverseID,
		"Terminal=false",
		"Categories=Utility;Development;System;Network;",
		"StartupWMClass=" + linuxAppReverseID,
	}
	if hasSystemLegacy {
		lines = append(lines, "NoDisplay=true")
	}
	lines = append(lines, "")

	canonicalDesktopPath := filepath.Join(appsDir, canonicalFilename)
	if changed, _ := writeFileIfChanged(canonicalDesktopPath, []byte(strings.Join(lines, "\n")), 0o644); changed {
		appsChanged = true
	}
	if appsChanged {
		now := time.Now()
		_ = os.Chtimes(appsDir, now, now)
	}
	return canonicalDesktopPath
}

// SeedXDGIconAndDesktopEntry idempotently installs canonical myL4uncher icons across all
// standard hicolor sizes, refreshes the top-level hicolor theme timestamp so desktop icon
// caches invalidate stale artwork, cleans up legacy single-segment and mixed-case .desktop
// duplicates, and ensures a single canonical io.github.scriptk1d.myl4uncher.desktop entry.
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

	_ = ensureCanonicalReverseDesktopFile(dataHome, execPath, []string{"/usr/share/applications", "/usr/local/share/applications"})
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
	desktop.RegisterLinuxIconTheme(resolvedRoot, linuxAppReverseID)
}

func applyPlatformWindowIcon(win *desktop.Window) {
	desktop.SetWindowIconName(win, linuxAppReverseID)
}
