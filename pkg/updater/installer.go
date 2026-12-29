// SPDX-License-Identifier: MIT
// Copyright (c) 2026 scriptk1d

package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/scriptk1d/myL4uncher/pkg/sysfallback"
	nupdater "github.com/scriptk1d/nothing/updater"
)

const maxPortableExtractBytes = int64(512 << 20)

// DownloadAndVerify streams cand.Asset via nothing/updater and verifies its SHA-256 checksum.
func DownloadAndVerify(
	ctx context.Context,
	res Result,
	cand CandidateAsset,
	onProgress func(DownloadProgress),
) (DownloadedUpdate, error) {
	if res.Env.Method == InstallFlatpak {
		return DownloadedUpdate{}, ErrFlatpakManagedUpdate
	}
	cfg := DefaultConfig(res.Channel)
	return nupdater.DownloadUpdate(ctx, res, cand, cfg.Client, cfg.Ed25519PubKeyHex, onProgress)
}

// ApplyUpdate installs a verified DownloadedUpdate with automatic privilege elevation
// across Linux (.deb/.rpm/non-writable /opt/), macOS (.app.zip/.dmg/osascript), and Windows (NSIS/MSI/UAC).
func ApplyUpdate(ctx context.Context, dl DownloadedUpdate, opts ApplyOptions) (ApplyResult, error) {
	if dl.Env.Method == InstallFlatpak {
		return ApplyResult{}, ErrFlatpakManagedUpdate
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(dl.LocalPath) == "" {
		return ApplyResult{}, errors.New("updater: local update file path is empty")
	}

	switch dl.Format {
	case FormatDEB:
		if runtime.GOOS != "linux" {
			return ApplyResult{}, errors.New("updater: .deb packages can only be installed on Linux")
		}
		script := buildLinuxDEBScript(dl.LocalPath, opts.AllowDowngrade)
		runner := opts.PrivilegedRunner
		if runner == nil {
			runner = RunLinuxPrivilegedScript
		}
		out, err := runner(ctx, script, opts.SudoPassword)
		if err != nil {
			return ApplyResult{}, formatInstallErr("DEB upgrade", out, err)
		}
		relaunch := ResolveInstalledLinuxBinary(dl.Env.ExecutablePath)
		return ApplyResult{
			RelaunchBin: relaunch,
			Summary:     "DEB package installed (" + filepath.Base(dl.LocalPath) + ")",
		}, nil

	case FormatRPM:
		if runtime.GOOS != "linux" {
			return ApplyResult{}, errors.New("updater: .rpm packages can only be installed on Linux")
		}
		script := buildLinuxRPMScript(dl.LocalPath, opts.AllowDowngrade)
		runner := opts.PrivilegedRunner
		if runner == nil {
			runner = RunLinuxPrivilegedScript
		}
		out, err := runner(ctx, script, opts.SudoPassword)
		if err != nil {
			return ApplyResult{}, formatInstallErr("RPM upgrade", out, err)
		}
		relaunch := ResolveInstalledLinuxBinary(dl.Env.ExecutablePath)
		return ApplyResult{
			RelaunchBin: relaunch,
			Summary:     "RPM package installed (" + filepath.Base(dl.LocalPath) + ")",
		}, nil

	case FormatMacAppZip:
		if runtime.GOOS != "darwin" {
			return ApplyResult{}, errors.New("updater: .app.zip bundles can only be installed on macOS")
		}
		return applyMacAppZip(ctx, dl)

	case FormatDMG:
		if runtime.GOOS != "darwin" {
			return ApplyResult{}, errors.New("updater: cannot open .dmg on non-macOS platform")
		}
		return applyMacDMG(ctx, dl)

	case FormatWinSetup, FormatWinMSI:
		if runtime.GOOS != "windows" {
			return ApplyResult{}, errors.New("updater: Windows installer can only run on Windows")
		}
		return applyWindowsInstaller(dl, opts)

	case FormatPortableTar, FormatStandaloneTar:
		targetExe := CleanExecutablePath(dl.Env.ExecutablePath)
		if runtime.GOOS != "windows" && !dl.Env.DirWritable && os.Geteuid() != 0 {
			extracted, err := extractBinaryFromTarGz(dl.LocalPath, DefaultBinaryName, filepath.Base(targetExe))
			if err != nil {
				return ApplyResult{}, err
			}
			if err := replaceExecutablePrivileged(ctx, extracted, targetExe, opts.SudoPassword); err != nil {
				return ApplyResult{}, err
			}
			return ApplyResult{RelaunchBin: targetExe, Summary: "Portable archive installed with elevation"}, nil
		}
		opts.BinaryName = DefaultBinaryName
		return nupdater.ApplyUpdate(ctx, dl, opts)

	case FormatPortableZip:
		targetExe := CleanExecutablePath(dl.Env.ExecutablePath)
		if runtime.GOOS != "windows" && !dl.Env.DirWritable && os.Geteuid() != 0 {
			extracted, err := extractBinaryFromZip(dl.LocalPath, DefaultBinaryName, filepath.Base(targetExe))
			if err != nil {
				return ApplyResult{}, err
			}
			if err := replaceExecutablePrivileged(ctx, extracted, targetExe, opts.SudoPassword); err != nil {
				return ApplyResult{}, err
			}
			return ApplyResult{RelaunchBin: targetExe, Summary: "Portable zip installed with elevation"}, nil
		}
		opts.BinaryName = DefaultBinaryName
		return nupdater.ApplyUpdate(ctx, dl, opts)

	default:
		opts.BinaryName = DefaultBinaryName
		if opts.PrivilegedRunner == nil {
			opts.PrivilegedRunner = RunLinuxPrivilegedScript
		}
		return nupdater.ApplyUpdate(ctx, dl, opts)
	}
}

func findAppBundleInDir(dir string) (string, error) {
	for _, name := range []string{DefaultRepo + ".app", DefaultBinaryName + ".app"} {
		cand := filepath.Join(dir, name)
		if st, err := os.Stat(cand); err == nil && st.IsDir() {
			return cand, nil
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, ent := range entries {
		if ent.IsDir() && strings.HasSuffix(strings.ToLower(ent.Name()), ".app") {
			return filepath.Join(dir, ent.Name()), nil
		}
	}
	return "", errors.New("updater: no .app bundle found in extracted archive")
}

func applyMacAppZip(ctx context.Context, dl DownloadedUpdate) (ApplyResult, error) {
	extractDir, err := os.MkdirTemp(filepath.Dir(dl.LocalPath), "mac-app-*")
	if err != nil {
		return ApplyResult{}, err
	}
	defer func() { _ = os.RemoveAll(extractDir) }()

	dittoBin, ok := sysfallback.LookupHostBinary("ditto")
	if !ok {
		return ApplyResult{}, errors.New("updater: macOS ditto utility unavailable")
	}
	cmd := exec.CommandContext(ctx, dittoBin, "-x", "-k", dl.LocalPath, extractDir)
	sysfallback.HideSubprocessWindow(cmd)
	if out, dErr := cmd.CombinedOutput(); dErr != nil {
		return ApplyResult{}, fmt.Errorf("updater: ditto extract .app.zip: %s (%w)", strings.TrimSpace(string(out)), dErr)
	}

	stagedApp, err := findAppBundleInDir(extractDir)
	if err != nil {
		return ApplyResult{}, err
	}
	if xattrBin, ok := sysfallback.LookupHostBinary("xattr"); ok {
		xCmd := exec.CommandContext(ctx, xattrBin, "-dr", "com.apple.quarantine", stagedApp)
		sysfallback.HideSubprocessWindow(xCmd)
		_ = xCmd.Run()
	}

	destApp := dl.Env.AppBundlePath
	if destApp == "" {
		destApp = "/Applications/" + DefaultRepo + ".app"
	}
	if err := replaceMacAppBundle(ctx, stagedApp, destApp, dl.Env.DirWritable); err != nil {
		return ApplyResult{}, err
	}
	openBin, _ := sysfallback.LookupHostBinary("open")
	if openBin == "" {
		openBin = "/usr/bin/open"
	}
	return ApplyResult{
		RelaunchBin:  openBin,
		RelaunchArgs: []string{"-n", destApp},
		Summary:      "Updated " + destApp,
	}, nil
}

func applyMacDMG(ctx context.Context, dl DownloadedUpdate) (ApplyResult, error) {
	if dl.Env.AppBundlePath == "" {
		if err := sysfallback.OpenHostURLOrFile(dl.LocalPath); err != nil {
			return ApplyResult{}, err
		}
		return ApplyResult{
			ExternalAsync: true,
			Summary:       "Opened macOS disk image " + filepath.Base(dl.LocalPath),
		}, nil
	}

	mntDir, err := os.MkdirTemp(filepath.Dir(dl.LocalPath), "dmg-mnt-*")
	if err != nil {
		return ApplyResult{}, err
	}
	defer func() { _ = os.RemoveAll(mntDir) }()

	hdiBin, ok := sysfallback.LookupHostBinary("hdiutil")
	if !ok {
		return ApplyResult{}, errors.New("updater: hdiutil not found on macOS")
	}
	attachCmd := exec.CommandContext(ctx, hdiBin, "attach", "-nobrowse", "-readonly", "-mountpoint", mntDir, dl.LocalPath)
	sysfallback.HideSubprocessWindow(attachCmd)
	if out, aErr := attachCmd.CombinedOutput(); aErr != nil {
		return ApplyResult{}, fmt.Errorf("updater: mount .dmg failed: %s (%w)", strings.TrimSpace(string(out)), aErr)
	}
	defer func() {
		detCmd := exec.Command(hdiBin, "detach", "-quiet", mntDir)
		sysfallback.HideSubprocessWindow(detCmd)
		_ = detCmd.Run()
	}()

	srcApp, err := findAppBundleInDir(mntDir)
	if err != nil {
		return ApplyResult{}, err
	}
	if err := replaceMacAppBundle(ctx, srcApp, dl.Env.AppBundlePath, dl.Env.DirWritable); err != nil {
		return ApplyResult{}, err
	}
	openBin, _ := sysfallback.LookupHostBinary("open")
	if openBin == "" {
		openBin = "/usr/bin/open"
	}
	return ApplyResult{
		RelaunchBin:  openBin,
		RelaunchArgs: []string{"-n", dl.Env.AppBundlePath},
		Summary:      "Updated " + dl.Env.AppBundlePath + " from DMG",
	}, nil
}

func replaceMacAppBundle(ctx context.Context, srcApp, destApp string, dirWritable bool) error {
	if dirWritable {
		stageCopy := destApp + ".update-new"
		oldCopy := destApp + ".update-old"
		_ = os.RemoveAll(stageCopy)
		_ = os.RemoveAll(oldCopy)
		dittoBin, _ := sysfallback.LookupHostBinary("ditto")
		if dittoBin == "" {
			dittoBin = "/usr/bin/ditto"
		}
		dittoCmd := exec.CommandContext(ctx, dittoBin, srcApp, stageCopy)
		sysfallback.HideSubprocessWindow(dittoCmd)
		if out, err := dittoCmd.CombinedOutput(); err != nil {
			return fmt.Errorf("updater: copy app bundle: %s (%w)", strings.TrimSpace(string(out)), err)
		}
		if _, err := os.Stat(destApp); err == nil {
			if err := os.Rename(destApp, oldCopy); err != nil {
				_ = os.RemoveAll(stageCopy)
				return err
			}
		}
		if err := os.Rename(stageCopy, destApp); err != nil {
			_ = os.Rename(oldCopy, destApp)
			return err
		}
		_ = os.RemoveAll(oldCopy)
		return nil
	}

	osaBin, ok := sysfallback.LookupHostBinary("osascript")
	if !ok {
		return fmt.Errorf("%w: osascript unavailable for /Applications elevation", ErrElevationRequired)
	}
	shCmd := fmt.Sprintf("rm -rf %s && /usr/bin/ditto %s %s && /usr/bin/xattr -dr com.apple.quarantine %s || true",
		sysfallback.ShellSingleQuote(destApp),
		sysfallback.ShellSingleQuote(srcApp),
		sysfallback.ShellSingleQuote(destApp),
		sysfallback.ShellSingleQuote(destApp),
	)
	appleScript := fmt.Sprintf("do shell script %q with administrator privileges", shCmd)
	osaCmd := exec.CommandContext(ctx, osaBin, "-e", appleScript)
	sysfallback.HideSubprocessWindow(osaCmd)
	out, err := osaCmd.CombinedOutput()
	if err != nil {
		return formatInstallErr("macOS authorization", string(out), err)
	}
	return nil
}

func applyWindowsInstaller(dl DownloadedUpdate, opts ApplyOptions) (ApplyResult, error) {
	pid := os.Getpid()
	relaunchExe := CleanExecutablePath(dl.Env.ExecutablePath)
	targetDir := strings.TrimSpace(opts.TargetInstallDir)
	if targetDir == "" {
		targetDir = dl.Env.TargetDir
	}
	psScript := BuildWindowsInstallerPowerShell(pid, dl.Format, dl.LocalPath, targetDir, opts.InteractiveSetup, relaunchExe)
	if psBin, ok := sysfallback.ResolveHostPowerShell(); ok {
		enc := sysfallback.EncodePowerShellUTF16LEBase64(psScript)
		cmd := exec.Command(psBin, "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-ExecutionPolicy", "Bypass", "-EncodedCommand", enc)
		sysfallback.HideSubprocessWindow(cmd)
		if err := cmd.Start(); err == nil {
			return ApplyResult{
				ExternalAsync: true,
				Summary:       "Launched Windows installer " + filepath.Base(dl.LocalPath),
			}, nil
		}
	}
	return nupdater.ApplyUpdate(context.Background(), dl, opts)
}

// SpawnDetachedRelaunchAfterPIDExit relaunches binPath after the current process exits.
func SpawnDetachedRelaunchAfterPIDExit(pid int, binPath string, args []string) error {
	return nupdater.SpawnDetachedRelaunchAfterPIDExit(pid, binPath, args)
}

func extractBinaryFromTarGz(archivePath, preferredName, fallbackBase string) (string, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", err
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	outDir := filepath.Dir(archivePath)
	var firstExec string
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		base := filepath.Base(hdr.Name)
		match := matchesBinaryCandidate(base, preferredName, fallbackBase)
		isExec := hdr.Mode&0o111 != 0
		if !match && (!isExec || firstExec != "") {
			continue
		}
		dst := filepath.Join(outDir, "extracted-"+base)
		outF, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return "", err
		}
		if _, err := io.Copy(outF, io.LimitReader(tr, maxPortableExtractBytes)); err != nil {
			_ = outF.Close()
			return "", err
		}
		_ = outF.Close()
		if match {
			return dst, nil
		}
		firstExec = dst
	}
	if firstExec != "" {
		return firstExec, nil
	}
	return "", errors.New("updater: no executable binary found in tar.gz archive")
}

func extractBinaryFromZip(archivePath, preferredName, fallbackBase string) (string, error) {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return "", err
	}
	defer func() { _ = zr.Close() }()
	outDir := filepath.Dir(archivePath)
	var firstCandidate string
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := filepath.Base(f.Name)
		match := matchesBinaryCandidate(base, preferredName, fallbackBase)
		isExec := strings.HasSuffix(strings.ToLower(base), ".exe") || f.Mode()&0o111 != 0
		if !match && (!isExec || firstCandidate != "") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		dst := filepath.Join(outDir, "extracted-"+base)
		outF, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			_ = rc.Close()
			return "", err
		}
		_, cpErr := io.Copy(outF, io.LimitReader(rc, maxPortableExtractBytes))
		_ = rc.Close()
		_ = outF.Close()
		if cpErr != nil {
			return "", cpErr
		}
		if match {
			return dst, nil
		}
		firstCandidate = dst
	}
	if firstCandidate != "" {
		return firstCandidate, nil
	}
	return "", errors.New("updater: no executable binary found in zip archive")
}

func matchesBinaryCandidate(base, preferred, fallback string) bool {
	bLow := strings.ToLower(strings.TrimSuffix(base, ".exe"))
	if p := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(preferred), ".exe")); p != "" && bLow == p {
		return true
	}
	if fb := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(fallback), ".exe")); fb != "" && bLow == fb {
		return true
	}
	return false
}
