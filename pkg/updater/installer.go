// SPDX-License-Identifier: MIT

package updater

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const maxPortableExtractBytes = int64(512 << 20)

// ErrFlatpakManagedUpdate indicates updates are handled by Flatpak.
var ErrFlatpakManagedUpdate = errors.New("updates are managed by Flatpak; run: flatpak update io.github.scriptk1d.myl4uncher")

// DownloadProgress reports live streaming download status.
type DownloadProgress struct {
	Downloaded  int64
	Total       int64
	BytesPerSec int64
	Percent     float64
	Verifying   bool
}

// DownloadedUpdate represents a verified local update package ready to apply.
type DownloadedUpdate struct {
	Version   string
	Asset     ReleaseAsset
	Format    PackageFormat
	LocalPath string
	SHA256    string
}

// DownloadAndVerify downloads the selected release asset and verifies its SHA-256 against SHA256SUMS.txt.
func DownloadAndVerify(ctx context.Context, res Result, onProgress func(DownloadProgress)) (DownloadedUpdate, error) {
	if res.Env.Method == InstallFlatpak {
		return DownloadedUpdate{}, ErrFlatpakManagedUpdate
	}
	if res.DownloadURL == "" || res.AssetName == "" {
		return DownloadedUpdate{}, errors.New("no compatible release asset found for this platform")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	tmpDir, err := os.MkdirTemp("", "myl4uncher-update-*")
	if err != nil {
		return DownloadedUpdate{}, err
	}
	localPath := filepath.Join(tmpDir, filepath.Base(res.AssetName))

	client := &http.Client{Timeout: 0}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, res.DownloadURL, nil)
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		return DownloadedUpdate{}, err
	}
	req.Header.Set("User-Agent", "myL4uncher-updater/"+res.CurrentVersion)

	resp, err := client.Do(req)
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		return DownloadedUpdate{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_ = os.RemoveAll(tmpDir)
		return DownloadedUpdate{}, fmt.Errorf("download failed: HTTP %d", resp.StatusCode)
	}

	outFile, err := os.OpenFile(localPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		return DownloadedUpdate{}, err
	}

	total := resp.ContentLength
	if total <= 0 {
		total = res.AssetSize
	}
	hasher := sha256.New()
	var downloaded int64
	start := time.Now()
	lastReport := time.Time{}
	buf := make([]byte, 64*1024)
	for {
		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := outFile.Write(buf[:n]); wErr != nil {
				_ = outFile.Close()
				_ = os.RemoveAll(tmpDir)
				return DownloadedUpdate{}, wErr
			}
			_, _ = hasher.Write(buf[:n])
			downloaded += int64(n)
			if onProgress != nil && time.Since(lastReport) >= 120*time.Millisecond {
				lastReport = time.Now()
				elapsed := time.Since(start).Seconds()
				var bps int64
				if elapsed > 0 {
					bps = int64(float64(downloaded) / elapsed)
				}
				pct := 0.0
				if total > 0 {
					pct = float64(downloaded) * 100 / float64(total)
				}
				onProgress(DownloadProgress{Downloaded: downloaded, Total: total, BytesPerSec: bps, Percent: pct})
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			_ = outFile.Close()
			_ = os.RemoveAll(tmpDir)
			return DownloadedUpdate{}, rErr
		}
	}
	if err := outFile.Close(); err != nil {
		_ = os.RemoveAll(tmpDir)
		return DownloadedUpdate{}, err
	}
	gotHex := hex.EncodeToString(hasher.Sum(nil))

	if onProgress != nil {
		onProgress(DownloadProgress{Downloaded: downloaded, Total: total, Percent: 100, Verifying: true})
	}
	if res.ChecksumsURL != "" {
		wantHex, err := fetchExpectedSHA256(ctx, client, res.ChecksumsURL, res.AssetName, res.CurrentVersion)
		if err != nil {
			_ = os.RemoveAll(tmpDir)
			return DownloadedUpdate{}, fmt.Errorf("checksum verification failed: %w", err)
		}
		if subtle.ConstantTimeCompare([]byte(strings.ToLower(gotHex)), []byte(strings.ToLower(wantHex))) != 1 {
			_ = os.RemoveAll(tmpDir)
			return DownloadedUpdate{}, fmt.Errorf("SHA-256 mismatch for %s: got %s, want %s", res.AssetName, gotHex, wantHex)
		}
	}

	return DownloadedUpdate{
		Version:   res.LatestVersion,
		Asset:     res.AssetNameToAsset(res),
		Format:    res.MatchedFormat,
		LocalPath: localPath,
		SHA256:    gotHex,
	}, nil
}

func (r Result) AssetNameToAsset(res Result) ReleaseAsset {
	for _, c := range res.Candidates {
		if c.Asset.Name == res.AssetName {
			return c.Asset
		}
	}
	return ReleaseAsset{Name: res.AssetName, DownloadURL: res.DownloadURL, Size: res.AssetSize}
}

func fetchExpectedSHA256(ctx context.Context, client *http.Client, url, assetName, curVer string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "myL4uncher-updater/"+curVer)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d fetching SHA256SUMS.txt", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return "", err
	}
	target := strings.ToLower(path.Base(assetName))
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		fname := strings.ToLower(path.Base(strings.TrimPrefix(fields[1], "*")))
		if fname == target {
			if len(fields[0]) == 64 {
				return fields[0], nil
			}
		}
	}
	return "", fmt.Errorf("asset %s not found in SHA256SUMS.txt", assetName)
}

// ApplyUpdate installs a verified DownloadedUpdate and returns true if the caller should quit to complete relaunch.
func ApplyUpdate(upd DownloadedUpdate, env RuntimeEnv) (bool, error) {
	if env.Method == InstallFlatpak {
		return false, ErrFlatpakManagedUpdate
	}
	switch upd.Format {
	case FormatDEB:
		if _, err := exec.LookPath("pkexec"); err != nil {
			return false, errors.New("pkexec is required to install .deb package")
		}
		cmd := exec.Command("pkexec", "dpkg", "-i", upd.LocalPath)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return false, fmt.Errorf("dpkg install failed: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		return false, nil
	case FormatRPM:
		if _, err := exec.LookPath("pkexec"); err != nil {
			return false, errors.New("pkexec is required to install .rpm package")
		}
		cmd := exec.Command("pkexec", "rpm", "-Uvh", "--replacepkgs", upd.LocalPath)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return false, fmt.Errorf("rpm install failed: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		return false, nil
	case FormatWinSetup:
		cmd := exec.Command(upd.LocalPath)
		configureDetachedSession(cmd)
		if err := cmd.Start(); err != nil {
			return false, err
		}
		return true, nil
	case FormatDMG:
		if runtime.GOOS == "darwin" {
			return false, exec.Command("open", upd.LocalPath).Start()
		}
		return false, errors.New("cannot open .dmg on non-macOS platform")
	case FormatPortableTar:
		newBin, err := extractBinaryFromTarGz(upd.LocalPath)
		if err != nil {
			return false, err
		}
		return replaceAndRelaunch(env.ExecutablePath, newBin)
	case FormatPortableZip:
		newBin, err := extractBinaryFromZip(upd.LocalPath)
		if err != nil {
			return false, err
		}
		return replaceAndRelaunch(env.ExecutablePath, newBin)
	case FormatRawBinary:
		return replaceAndRelaunch(env.ExecutablePath, upd.LocalPath)
	default:
		return false, fmt.Errorf("unsupported in-app update format %q; download manually from GitHub Releases", upd.Format)
	}
}

func replaceAndRelaunch(targetExe, newBin string) (bool, error) {
	if targetExe == "" {
		return false, errors.New("cannot determine current executable path")
	}
	if runtime.GOOS == "windows" {
		oldPath := targetExe + ".old"
		_ = os.Remove(oldPath)
		if err := os.Rename(targetExe, oldPath); err != nil {
			return false, err
		}
		if err := copyFile(newBin, targetExe, 0o755); err != nil {
			_ = os.Rename(oldPath, targetExe)
			return false, err
		}
		cmd := exec.Command(targetExe)
		configureDetachedSession(cmd)
		return true, cmd.Start()
	}

	dir := filepath.Dir(targetExe)
	staged := filepath.Join(dir, ".myl4uncher-new-*")
	tmp, err := os.CreateTemp(dir, filepath.Base(staged))
	if err != nil {
		return false, fmt.Errorf("target directory is not writable: %w", err)
	}
	tmpName := tmp.Name()
	_ = tmp.Close()
	if err := copyFile(newBin, tmpName, 0o755); err != nil {
		_ = os.Remove(tmpName)
		return false, err
	}
	if err := os.Rename(tmpName, targetExe); err != nil {
		_ = os.Remove(tmpName)
		return false, err
	}
	cmd := exec.Command(targetExe)
	configureDetachedSession(cmd)
	return true, cmd.Start()
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func extractBinaryFromTarGz(archivePath string) (string, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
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
		base := strings.ToLower(path.Base(hdr.Name))
		if base == "myl4uncher" || base == "myl4uncher.exe" {
			data, err := io.ReadAll(io.LimitReader(tr, maxPortableExtractBytes))
			if err != nil {
				return "", err
			}
			outPath := filepath.Join(filepath.Dir(archivePath), base)
			if err := os.WriteFile(outPath, data, 0o755); err != nil {
				return "", err
			}
			return outPath, nil
		}
	}
	return "", errors.New("myl4uncher binary not found inside .tar.gz archive")
}

func extractBinaryFromZip(archivePath string) (string, error) {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	for _, zf := range zr.File {
		base := strings.ToLower(path.Base(zf.Name))
		if base != "myl4uncher" && base != "myl4uncher.exe" {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return "", err
		}
		var buf bytes.Buffer
		_, err = io.Copy(&buf, io.LimitReader(rc, maxPortableExtractBytes))
		_ = rc.Close()
		if err != nil {
			return "", err
		}
		outPath := filepath.Join(filepath.Dir(archivePath), base)
		if err := os.WriteFile(outPath, buf.Bytes(), 0o755); err != nil {
			return "", err
		}
		return outPath, nil
	}
	return "", errors.New("myl4uncher binary not found inside .zip archive")
}
