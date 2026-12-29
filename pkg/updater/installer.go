// SPDX-License-Identifier: MIT

package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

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
// for system packages (.deb / .rpm) and non-writable directories (such as /opt/ or /usr/local/bin/).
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
		out, err := RunLinuxPrivilegedScript(ctx, script, opts.SudoPassword)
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
		out, err := RunLinuxPrivilegedScript(ctx, script, opts.SudoPassword)
		if err != nil {
			return ApplyResult{}, formatInstallErr("RPM upgrade", out, err)
		}
		relaunch := ResolveInstalledLinuxBinary(dl.Env.ExecutablePath)
		return ApplyResult{
			RelaunchBin: relaunch,
			Summary:     "RPM package installed (" + filepath.Base(dl.LocalPath) + ")",
		}, nil

	case FormatDMG:
		if runtime.GOOS == "darwin" {
			if err := exec.Command("open", dl.LocalPath).Start(); err != nil {
				return ApplyResult{}, err
			}
			return ApplyResult{ExternalAsync: true, Summary: "DMG opened"}, nil
		}
		return ApplyResult{}, errors.New("updater: cannot open .dmg on non-macOS platform")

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
