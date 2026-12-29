// SPDX-License-Identifier: MIT

package updater

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const standardPOSIXPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

func prependStandardPOSIXPath(script string) string {
	return `PATH="` + standardPOSIXPath + `:${PATH:-}"; export PATH; ` + script
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func lookupHostBin(name string) (string, bool) {
	if p, err := exec.LookPath(name); err == nil && p != "" {
		return p, true
	}
	for _, dir := range []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin", "/usr/local/bin"} {
		cand := filepath.Join(dir, name)
		if st, err := os.Stat(cand); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return cand, true
		}
	}
	return "", false
}

// IsPrivilegeError reports whether command output indicates missing/rejected admin privileges.
func IsPrivilegeError(output string) bool {
	low := strings.ToLower(output)
	for _, marker := range []string{
		"password is required",
		"a password is required",
		"incorrect password",
		"sorry, try again",
		"authentication failure",
		"not authorized",
		"authorization required",
		"dismissed",
		"permission denied",
		"operation not permitted",
		"you need to be root",
		"must be root",
		"requested operation requires superuser",
		"requires root",
		"read-only file system",
		"sudo: no tty",
	} {
		if strings.Contains(low, marker) {
			return true
		}
	}
	return false
}

// RunLinuxPrivilegedScript executes a shell script as root on Linux using the fallback chain:
//  1. Current process already has euid 0.
//  2. Explicit sudo password passed via stdin (`sudo -S -p ""`).
//  3. Passwordless `sudo -n` or `doas -n` (NOPASSWD).
//  4. Desktop Polkit prompt (`pkexec`) when running inside an X11/Wayland session.
//  5. Returns ErrElevationRequired when interactive sudo password input is needed.
func RunLinuxPrivilegedScript(ctx context.Context, script string, sudoPassword string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	withPath := prependStandardPOSIXPath(script)
	shBin := "/bin/sh"
	if p, ok := lookupHostBin("sh"); ok {
		shBin = p
	}

	// 1. Already running as root.
	if os.Geteuid() == 0 {
		cmd := exec.CommandContext(ctx, shBin, "-c", withPath)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	// 2. Explicit sudo password supplied from UI prompt.
	if sudoPassword != "" {
		if sudoBin, ok := lookupHostBin("sudo"); ok {
			cmd := exec.CommandContext(ctx, sudoBin, "-S", "-p", "", shBin, "-c", withPath)
			cmd.Stdin = strings.NewReader(sudoPassword + "\n")
			out, err := cmd.CombinedOutput()
			if err == nil {
				return string(out), nil
			}
			if IsPrivilegeError(string(out)) {
				return string(out), fmt.Errorf("%w: %s", ErrElevationRequired, strings.TrimSpace(string(out)))
			}
			return string(out), err
		}
		if doasBin, ok := lookupHostBin("doas"); ok {
			cmd := exec.CommandContext(ctx, doasBin, shBin, "-c", withPath)
			cmd.Stdin = strings.NewReader(sudoPassword + "\n")
			out, err := cmd.CombinedOutput()
			if err == nil {
				return string(out), nil
			}
			if IsPrivilegeError(string(out)) {
				return string(out), fmt.Errorf("%w: %s", ErrElevationRequired, strings.TrimSpace(string(out)))
			}
			return string(out), err
		}
		return "", fmt.Errorf("%w: sudo/doas not found", ErrElevationRequired)
	}

	// 3. Passwordless sudo / doas (NOPASSWD).
	if sudoBin, ok := lookupHostBin("sudo"); ok {
		cmd := exec.CommandContext(ctx, sudoBin, "-n", shBin, "-c", withPath)
		if out, err := cmd.CombinedOutput(); err == nil {
			return string(out), nil
		}
	}
	if doasBin, ok := lookupHostBin("doas"); ok {
		cmd := exec.CommandContext(ctx, doasBin, "-n", shBin, "-c", withPath)
		if out, err := cmd.CombinedOutput(); err == nil {
			return string(out), nil
		}
	}

	// 4. Desktop Polkit graphical prompt (pkexec) when running in X11/Wayland.
	if (os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "") {
		if pkBin, ok := lookupHostBin("pkexec"); ok {
			cmd := exec.CommandContext(ctx, pkBin, shBin, "-c", withPath)
			out, err := cmd.CombinedOutput()
			if err == nil {
				return string(out), nil
			}
			if IsPrivilegeError(string(out)) {
				return string(out), fmt.Errorf("%w: %s", ErrElevationRequired, strings.TrimSpace(string(out)))
			}
			return string(out), err
		}
	}

	return "", ErrElevationRequired
}

func formatInstallErr(stage, out string, err error) error {
	trimmed := strings.TrimSpace(out)
	if errors.Is(err, ErrElevationRequired) || IsPrivilegeError(trimmed) {
		if trimmed != "" {
			return fmt.Errorf("%w: %s", ErrElevationRequired, trimmed)
		}
		return ErrElevationRequired
	}
	if trimmed != "" {
		return fmt.Errorf("%s failed: %s", stage, trimmed)
	}
	return fmt.Errorf("%s failed: %w", stage, err)
}

// ResolveInstalledLinuxBinary resolves the authoritative executable path after a .deb or .rpm upgrade.
// System install paths (/usr/bin/myl4uncher, /opt/myl4uncher/myl4uncher) take precedence over prevExe
// so upgrading from a deleted /proc/self/exe path always relaunches the newly installed binary.
func ResolveInstalledLinuxBinary(prevExe string) string {
	cleanPrev := CleanExecutablePath(prevExe)
	candidates := []string{
		"/usr/bin/" + DefaultBinaryName,
		"/opt/" + DefaultBinaryName + "/" + DefaultBinaryName,
		"/opt/" + DefaultRepo + "/" + DefaultBinaryName,
		cleanPrev,
		"/usr/local/bin/" + DefaultBinaryName,
	}
	for _, cand := range candidates {
		if strings.TrimSpace(cand) == "" {
			continue
		}
		if st, err := os.Stat(cand); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return cand
		}
	}
	if p, ok := lookupHostBin(DefaultBinaryName); ok {
		return p
	}
	return cleanPrev
}

func buildLinuxRPMScript(localPath string, allowDowngrade bool) string {
	qPkg := shellSingleQuote(localPath)
	dnfTail := ""
	zypperFlags := ""
	yumTail := ""
	rpmOldFlag := ""
	if allowDowngrade {
		dnfTail = ` || dnf downgrade -y "$TMP_PKG"`
		zypperFlags += " --oldpackage"
		yumTail = ` || yum downgrade -y "$TMP_PKG"`
		rpmOldFlag = " --oldpackage"
	}
	return fmt.Sprintf(
		`TMP_PKG=$(mktemp /tmp/myl4uncher-pkg.XXXXXXXX.rpm) && trap 'rm -f "$TMP_PKG"' EXIT && cp -f -- %s "$TMP_PKG" && chmod 0644 "$TMP_PKG" && `+
			`if command -v dnf >/dev/null 2>&1; then dnf upgrade -y "$TMP_PKG" || dnf install -y "$TMP_PKG"%s; `+
			`elif command -v zypper >/dev/null 2>&1; then zypper --non-interactive install%s "$TMP_PKG"; `+
			`elif command -v yum >/dev/null 2>&1; then yum localinstall -y "$TMP_PKG"%s; `+
			`else rpm -Uvh%s --replacepkgs "$TMP_PKG"; fi`,
		qPkg, dnfTail, zypperFlags, yumTail, rpmOldFlag,
	)
}

func buildLinuxDEBScript(localPath string, allowDowngrade bool) string {
	qPkg := shellSingleQuote(localPath)
	aptFlags := ""
	if allowDowngrade {
		aptFlags = " --allow-downgrades"
	}
	return fmt.Sprintf(
		`export DEBIAN_FRONTEND=noninteractive; `+
			`TMP_PKG=$(mktemp /tmp/myl4uncher-pkg.XXXXXXXX.deb) && trap 'rm -f "$TMP_PKG"' EXIT && cp -f -- %s "$TMP_PKG" && chmod 0644 "$TMP_PKG" && `+
			`if command -v apt-get >/dev/null 2>&1; then apt-get install -y%s "$TMP_PKG"; `+
			`else dpkg -i "$TMP_PKG" || (apt-get install -f -y && dpkg -i "$TMP_PKG"); fi`,
		qPkg, aptFlags,
	)
}

func replaceExecutablePrivileged(ctx context.Context, srcBin, targetExe, sudoPassword string) error {
	if runtime.GOOS == "darwin" {
		osaBin, ok := lookupHostBin("osascript")
		if !ok {
			return fmt.Errorf("%w: osascript unavailable", ErrElevationRequired)
		}
		shellCmd := fmt.Sprintf("install -m 0755 %s %s", shellSingleQuote(srcBin), shellSingleQuote(targetExe))
		appleScript := fmt.Sprintf("do shell script %q with administrator privileges", shellCmd)
		out, err := exec.CommandContext(ctx, osaBin, "-e", appleScript).CombinedOutput()
		if err != nil {
			return formatInstallErr("macOS elevated install", string(out), err)
		}
		return nil
	}
	qSrc := shellSingleQuote(srcBin)
	qDst := shellSingleQuote(targetExe)
	qDir := shellSingleQuote(filepath.Dir(targetExe))
	script := fmt.Sprintf(
		`mkdir -p -- %s && TMP_BIN=$(mktemp %s/.myl4uncher-new.XXXXXXXX) && trap 'rm -f "$TMP_BIN"' EXIT && cp -f -- %s "$TMP_BIN" && chmod 0755 "$TMP_BIN" && mv -f -- "$TMP_BIN" %s`,
		qDir, qDir, qSrc, qDst,
	)
	out, err := RunLinuxPrivilegedScript(ctx, script, sudoPassword)
	if err != nil {
		return formatInstallErr("Elevated binary replace", out, err)
	}
	return nil
}
