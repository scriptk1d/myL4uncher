// SPDX-License-Identifier: MIT
// Copyright (c) 2026 scriptk1d

package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeAndDescribeInstallMethod(t *testing.T) {
	if got := NormalizeChannel("beta"); got != ChannelPrerelease {
		t.Fatalf("expected prerelease, got %s", got)
	}
	if got := NormalizeChannel("stable"); got != ChannelStable {
		t.Fatalf("expected stable, got %s", got)
	}
	if got := NormalizeVersion("v0.4.0"); got != "0.4.0" {
		t.Fatalf("expected 0.4.0, got %s", got)
	}
	if got := DescribeInstallMethod(RuntimeEnv{Method: InstallDEB}); got != "DEB" {
		t.Fatalf("expected DEB, got %s", got)
	}
	if got := DescribeInstallMethod(RuntimeEnv{Method: InstallRPM}); got != "RPM" {
		t.Fatalf("expected RPM, got %s", got)
	}
	if got := DescribeInstallMethod(RuntimeEnv{Method: InstallPortable, Ambiguous: true, PreferredDistroFormat: FormatRPM}); !strings.Contains(got, "RPM") {
		t.Fatalf("expected ambiguous RPM hint, got %s", got)
	}
}

func TestResolveLinuxSystemPackageBinaryWithStat(t *testing.T) {
	existing := map[string]bool{
		"/opt/myl4uncher/myl4uncher": true,
	}
	got := ResolveLinuxSystemPackageBinaryWithStat("/opt/myl4uncher/myl4uncher (deleted)", func(p string) bool {
		return existing[p]
	})
	if got != "/opt/myl4uncher/myl4uncher" {
		t.Fatalf("expected /opt/myl4uncher/myl4uncher, got %q", got)
	}

	existing["/usr/bin/myl4uncher"] = true
	gotUsr := ResolveLinuxSystemPackageBinaryWithStat("/tmp/myl4uncher", func(p string) bool {
		return existing[p]
	})
	if gotUsr != "/usr/bin/myl4uncher" {
		t.Fatalf("expected /usr/bin/myl4uncher precedence, got %q", gotUsr)
	}
}

func TestIsPrivilegeErrorAndScripts(t *testing.T) {
	for _, sample := range []string{
		"sudo: a password is required",
		"Sorry, try again.",
		"Error executing command as another user: Request dismissed",
		"open /opt/myl4uncher/myl4uncher: permission denied",
	} {
		if !IsPrivilegeError(sample) {
			t.Fatalf("expected IsPrivilegeError=true for %q", sample)
		}
	}
	if IsPrivilegeError("package installed cleanly") {
		t.Fatal("expected IsPrivilegeError=false for normal message")
	}

	debScript := buildLinuxDEBScript("/tmp/my pkg.deb", true)
	if !strings.Contains(debScript, "DEBIAN_FRONTEND=noninteractive") || !strings.Contains(debScript, "--allow-downgrades") {
		t.Fatalf("unexpected DEB script: %s", debScript)
	}

	rpmScript := buildLinuxRPMScript("/tmp/my pkg.rpm", true)
	for _, want := range []string{"dnf upgrade", "zypper", "rpm -Uvh --oldpackage --replacepkgs"} {
		if !strings.Contains(rpmScript, want) {
			t.Fatalf("missing %q in RPM script: %s", want, rpmScript)
		}
	}
}

func TestBuildWindowsInstallerPowerShell(t *testing.T) {
	ps := BuildWindowsInstallerPowerShell(4242, FormatWinSetup, `C:\Temp\myL4uncher-setup.exe`, `C:\Program Files\myL4uncher`, false, `C:\Program Files\myL4uncher\myl4uncher.exe`)
	for _, want := range []string{
		"Get-Process -Id 4242",
		`C:\Program Files\myL4uncher`,
		"myl4uncher.exe",
		"/S /D=",
		"-Verb RunAs",
	} {
		if !strings.Contains(ps, want) {
			t.Fatalf("missing %q in generated PowerShell script:\n%s", want, ps)
		}
	}
}

func TestApplyUpdatePrivilegedRunnerAndArchiveExtract(t *testing.T) {
	tmp := t.TempDir()

	// 1. Test tar.gz binary extraction
	tarPath := filepath.Join(tmp, "myl4uncher-linux-amd64.tar.gz")
	tf, err := os.Create(tarPath)
	if err != nil {
		t.Fatal(err)
	}
	gw := gzip.NewWriter(tf)
	tw := tar.NewWriter(gw)
	payload := []byte("#!/bin/sh\necho ok\n")
	if err := tw.WriteHeader(&tar.Header{Name: "bin/myl4uncher", Mode: 0o755, Size: int64(len(payload)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gw.Close()
	_ = tf.Close()

	extractedTar, err := extractBinaryFromTarGz(tarPath, DefaultBinaryName, "myl4uncher")
	if err != nil {
		t.Fatalf("extractBinaryFromTarGz failed: %v", err)
	}
	if raw, err := os.ReadFile(extractedTar); err != nil || string(raw) != string(payload) {
		t.Fatalf("unexpected extracted tar payload: %v %q", err, string(raw))
	}

	// 2. Test zip binary extraction
	zipPath := filepath.Join(tmp, "myl4uncher-windows-amd64.zip")
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w, err := zw.Create("myl4uncher.exe")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(payload)
	_ = zw.Close()
	_ = zf.Close()

	extractedZip, err := extractBinaryFromZip(zipPath, DefaultBinaryName, "myl4uncher.exe")
	if err != nil {
		t.Fatalf("extractBinaryFromZip failed: %v", err)
	}
	if raw, err := os.ReadFile(extractedZip); err != nil || string(raw) != string(payload) {
		t.Fatalf("unexpected extracted zip payload: %v %q", err, string(raw))
	}

	// 3. Test ErrElevationRequired propagation from PrivilegedRunner
	_, err = ApplyUpdate(context.Background(), DownloadedUpdate{
		Version:   "0.5.0",
		Format:    FormatDEB,
		LocalPath: filepath.Join(tmp, "pkg.deb"),
		Env:       RuntimeEnv{GOOS: "linux", GOARCH: "amd64", Method: InstallDEB},
	}, ApplyOptions{
		PrivilegedRunner: func(context.Context, string, string) (string, error) {
			return "sudo: a password is required", ErrElevationRequired
		},
	})
	if !errors.Is(err, ErrElevationRequired) {
		t.Fatalf("expected ErrElevationRequired, got %v", err)
	}
}
