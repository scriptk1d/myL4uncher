// SPDX-License-Identifier: MIT
// Copyright (c) 2026 scriptk1d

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

	"github.com/scriptk1d/myL4uncher/pkg/sysfallback"
)

// IsPrivilegeError reports whether command output indicates missing or rejected admin privileges.
func IsPrivilegeError(output string) bool {
	if sysfallback.IsPrivilegeEscalationError(output) {
		return true
	}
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
//  2. Explicit sudo password passed via stdin (`sudo -S -p ''` / `doas` / `su`).
//  3. Passwordless `sudo -n` or `doas -n` (NOPASSWD).
//  4. Desktop Polkit prompt (`pkexec`) when running inside an X11/Wayland session.
//  5. Returns ErrElevationRequired when interactive sudo password input is needed.
func RunLinuxPrivilegedScript(ctx context.Context, script string, sudoPassword string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	withPath := sysfallback.PrependStandardPOSIXPath(script)

	// 1. Already running as root.
	if os.Geteuid() == 0 {
		return sysfallback.ExecHostShCommand(ctx, withPath, nil)
	}

	// 2. Explicit sudo password supplied from UI prompt.
	if sudoPassword != "" {
		wrapped := sysfallback.WrapPOSIXPrivilegeCommand(withPath, true, true)
		out, err := sysfallback.ExecHostShCommand(ctx, wrapped, strings.NewReader(sudoPassword+"\n"))
		if err == nil {
			return out, nil
		}
		if IsPrivilegeError(out) {
			return out, fmt.Errorf("%w: %s", ErrElevationRequired, strings.TrimSpace(out))
		}
		return out, err
	}

	// 3. Passwordless sudo / doas (NOPASSWD).
	if out, err := sysfallback.ExecHostShCommand(ctx, sysfallback.WrapPOSIXPrivilegeCommand(withPath, true, false), nil); err == nil {
		return out, nil
	}

	// 4. Desktop Polkit graphical prompt (pkexec) when running in X11/Wayland.
	if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" {
		if pkBin, ok := sysfallback.LookupHostBinary("pkexec"); ok {
			shBin := sysfallback.ResolveHostShCommand()
			cmd := exec.CommandContext(ctx, pkBin, shBin, "-c", withPath)
			sysfallback.HideSubprocessWindow(cmd)
			outBytes, err := cmd.CombinedOutput()
			out := string(outBytes)
			if err == nil {
				return out, nil
			}
			if IsPrivilegeError(out) {
				return out, fmt.Errorf("%w: %s", ErrElevationRequired, strings.TrimSpace(out))
			}
			return out, err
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

// ResolveLinuxSystemPackageBinaryWithStat resolves the authoritative Linux executable path
// after a .deb or .rpm upgrade, preferring system package locations over a deleted /proc/self/exe path.
func ResolveLinuxSystemPackageBinaryWithStat(prevExe string, isExecFn func(string) bool) string {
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
		if isExecFn != nil && isExecFn(cand) {
			return cand
		}
	}
	return cleanPrev
}

// ResolveInstalledLinuxBinary resolves the authoritative executable path on the live filesystem.
func ResolveInstalledLinuxBinary(prevExe string) string {
	isExec := func(cand string) bool {
		st, err := os.Stat(cand)
		return err == nil && !st.IsDir() && st.Mode()&0o111 != 0
	}
	chosen := ResolveLinuxSystemPackageBinaryWithStat(prevExe, isExec)
	if chosen != "" && isExec(chosen) {
		return chosen
	}
	if p, ok := sysfallback.LookupHostBinary(DefaultBinaryName); ok {
		return p
	}
	return CleanExecutablePath(prevExe)
}

func buildLinuxRPMScript(localPath string, allowDowngrade bool) string {
	qPkg := sysfallback.ShellSingleQuote(localPath)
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
	qPkg := sysfallback.ShellSingleQuote(localPath)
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
		osaBin, ok := sysfallback.LookupHostBinary("osascript")
		if !ok {
			return fmt.Errorf("%w: osascript unavailable", ErrElevationRequired)
		}
		shellCmd := fmt.Sprintf("install -m 0755 %s %s", sysfallback.ShellSingleQuote(srcBin), sysfallback.ShellSingleQuote(targetExe))
		appleScript := fmt.Sprintf("do shell script %q with administrator privileges", shellCmd)
		cmd := exec.CommandContext(ctx, osaBin, "-e", appleScript)
		sysfallback.HideSubprocessWindow(cmd)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return formatInstallErr("macOS elevated install", string(out), err)
		}
		return nil
	}
	qSrc := sysfallback.ShellSingleQuote(srcBin)
	qDst := sysfallback.ShellSingleQuote(targetExe)
	qDir := sysfallback.ShellSingleQuote(filepath.Dir(targetExe))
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

// NormalizeWindowsInstallDir normalizes a Windows target directory path without forcing a fixed ProgramFiles path.
func NormalizeWindowsInstallDir(raw string) string {
	s := strings.TrimSpace(strings.Trim(raw, `"`))
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "/", `\`)
	for len(s) > 3 && strings.HasSuffix(s, `\`) {
		s = strings.TrimSuffix(s, `\`)
	}
	return s
}

// BuildWindowsInstallerPowerShell constructs a detached PowerShell upgrade orchestrator for Windows NSIS / MSI updates:
//   - Waits for the outgoing GUI PID to exit so single-instance mutex and file handles close.
//   - Preserves the user's existing installation directory via `/D=<TargetDir>`.
//   - Pre-renames `myl4uncher.exe` -> `myl4uncher.exe.old` before `/S /D=<TargetDir>`, falling back to UAC (`-Verb RunAs`)
//     when ProgramFiles requires elevation, and rolling back `.exe.old` if cancelled.
//   - Automatically relaunches the newly installed `myl4uncher.exe`.
func BuildWindowsInstallerPowerShell(
	pid int,
	format PackageFormat,
	installerPath string,
	targetInstallDir string,
	interactiveSetup bool,
	fallbackRelaunchExe string,
) string {
	psEsc := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	cleanTargetDir := NormalizeWindowsInstallDir(targetInstallDir)
	exeBase := DefaultBinaryName + ".exe"
	regKey := `HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\` + DefaultFlatpakID

	var ps strings.Builder
	fmt.Fprintf(&ps, "for ($i = 0; $i -lt 80; $i++) { if (-not (Get-Process -Id %d -ErrorAction SilentlyContinue)) { break }; Start-Sleep -Milliseconds 150 }; ", pid)
	fmt.Fprintf(&ps, "$targetDir = %s; ", psEsc(cleanTargetDir))
	fmt.Fprintf(&ps, "if (-not $targetDir) { try { $regDir = (Get-ItemProperty -Path %s -Name 'InstallLocation' -ErrorAction SilentlyContinue).InstallLocation; if ($regDir) { $targetDir = $regDir.Trim().Trim('\"') } } catch {} }; ", psEsc(regKey))
	if strings.TrimSpace(fallbackRelaunchExe) != "" {
		fmt.Fprintf(&ps, "if (-not $targetDir) { $targetDir = Split-Path -Parent %s }; ", psEsc(fallbackRelaunchExe))
	}
	ps.WriteString("if ($targetDir -and $targetDir.Length -gt 3) { $targetDir = $targetDir.TrimEnd('\\') }; ")

	if format == FormatWinMSI {
		if interactiveSetup {
			fmt.Fprintf(&ps, "$msiArgs = @('/i', %s); if ($targetDir) { $msiArgs += ('INSTALLDIR=\"' + $targetDir + '\"') }; $p = Start-Process -FilePath 'msiexec.exe' -ArgumentList $msiArgs -Wait -PassThru; ", psEsc(installerPath))
		} else {
			fmt.Fprintf(&ps, "$msiArgs = @('/i', %s, '/passive', '/norestart'); if ($targetDir) { $msiArgs += ('INSTALLDIR=\"' + $targetDir + '\"') }; $p = Start-Process -FilePath 'msiexec.exe' -ArgumentList $msiArgs -Wait -PassThru; ", psEsc(installerPath))
		}
	} else if interactiveSetup {
		ps.WriteString("$wizArgs = if ($targetDir) { '/D=' + $targetDir } else { '' }; ")
		fmt.Fprintf(&ps, "if ($wizArgs) { $p = Start-Process -FilePath %s -ArgumentList $wizArgs -Wait -PassThru } else { $p = Start-Process -FilePath %s -Wait -PassThru }; ",
			psEsc(installerPath), psEsc(installerPath))
	} else {
		ps.WriteString("$needsAdmin = $false; $expectedExe = ''; $oldExe = ''; ")
		ps.WriteString("if ($targetDir) { ")
		ps.WriteString("if (-not (Test-Path -LiteralPath $targetDir)) { try { New-Item -ItemType Directory -Path $targetDir -Force -ErrorAction Stop | Out-Null } catch { $needsAdmin = $true } }; ")
		fmt.Fprintf(&ps, "$expectedExe = Join-Path $targetDir %s; $oldExe = $expectedExe + '.old'; ", psEsc(exeBase))
		ps.WriteString("if (Test-Path -LiteralPath $oldExe) { try { Remove-Item -LiteralPath $oldExe -Force -ErrorAction Stop } catch {} }; ")
		ps.WriteString("if (Test-Path -LiteralPath $expectedExe) { ")
		ps.WriteString("$moved = $false; for ($r = 0; $r -lt 25; $r++) { try { Move-Item -LiteralPath $expectedExe -Destination $oldExe -Force -ErrorAction Stop; $moved = $true; break } catch [System.UnauthorizedAccessException] { $needsAdmin = $true; break } catch { Start-Sleep -Milliseconds 150 } }; ")
		ps.WriteString("if (-not $moved) { $needsAdmin = $true } } }; ")

		ps.WriteString("$silentArgs = if ($targetDir) { '/S /D=' + $targetDir } else { '/S' }; ")
		fmt.Fprintf(&ps, "$p = $null; if (-not $needsAdmin) { try { $p = Start-Process -FilePath %s -ArgumentList $silentArgs -Wait -PassThru -ErrorAction Stop } catch { $needsAdmin = $true } }; ", psEsc(installerPath))
		ps.WriteString("$ok = (-not $needsAdmin -and $null -ne $p -and $p.ExitCode -eq 0 -and (-not $expectedExe -or (Test-Path -LiteralPath $expectedExe))); ")
		fmt.Fprintf(&ps, "if (-not $ok) { try { $p = Start-Process -FilePath %s -ArgumentList $silentArgs -Verb RunAs -Wait -PassThru -ErrorAction Stop } catch {} }; ", psEsc(installerPath))
		ps.WriteString("$ok = ($null -ne $p -and $p.ExitCode -eq 0 -and (-not $expectedExe -or (Test-Path -LiteralPath $expectedExe))); ")
		fmt.Fprintf(&ps, "if (-not $ok) { if ($oldExe -and (Test-Path -LiteralPath $oldExe) -and -not (Test-Path -LiteralPath $expectedExe)) { try { Move-Item -LiteralPath $oldExe -Destination $expectedExe -Force -ErrorAction SilentlyContinue } catch {} }; $wizArgs = if ($targetDir) { '/D=' + $targetDir } else { '' }; if ($wizArgs) { Start-Process -FilePath %s -ArgumentList $wizArgs -Wait | Out-Null } else { Start-Process -FilePath %s -Wait | Out-Null } }; ",
			psEsc(installerPath), psEsc(installerPath))
		ps.WriteString("if ($oldExe -and $expectedExe -and (Test-Path -LiteralPath $expectedExe) -and (Test-Path -LiteralPath $oldExe)) { Remove-Item -LiteralPath $oldExe -Force -ErrorAction SilentlyContinue }; ")
	}

	ps.WriteString("$finalExe = ''; ")
	if !interactiveSetup {
		fmt.Fprintf(&ps, "if ($targetDir) { $cand = Join-Path $targetDir %s; if (Test-Path -LiteralPath $cand) { $finalExe = $cand } }; ", psEsc(exeBase))
	}
	fmt.Fprintf(&ps, "if (-not $finalExe) { try { $instLoc = (Get-ItemProperty -Path %s -Name 'InstallLocation' -ErrorAction SilentlyContinue).InstallLocation; if ($instLoc) { $cand = Join-Path ($instLoc.Trim().Trim('\"')) %s; if (Test-Path -LiteralPath $cand) { $finalExe = $cand } } } catch {} }; ", psEsc(regKey), psEsc(exeBase))
	if interactiveSetup {
		fmt.Fprintf(&ps, "if (-not $finalExe -and $targetDir) { $cand = Join-Path $targetDir %s; if (Test-Path -LiteralPath $cand) { $finalExe = $cand } }; ", psEsc(exeBase))
	}
	if strings.TrimSpace(fallbackRelaunchExe) != "" {
		fmt.Fprintf(&ps, "if (-not $finalExe -and (Test-Path -LiteralPath %s)) { $finalExe = %s }; ", psEsc(fallbackRelaunchExe), psEsc(fallbackRelaunchExe))
	}
	if !interactiveSetup {
		ps.WriteString("if ($finalExe) { Start-Process -FilePath $finalExe }")
	}
	return ps.String()
}
