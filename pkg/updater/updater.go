// SPDX-License-Identifier: MIT

// Package updater bridges myL4uncher to github.com/scriptk1d/nothing/updater
// with host-aware Linux/macOS privilege elevation (root, NOPASSWD sudo/doas,
// pkexec Polkit prompt, explicit sudo password fallback, and osascript).
package updater

import (
	"context"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	nupdater "github.com/scriptk1d/nothing/updater"
)

const (
	DefaultOwner       = "scriptk1d"
	DefaultRepo        = "myL4uncher"
	DefaultBinaryName  = "myl4uncher"
	DefaultFlatpakID   = "io.github.scriptk1d.myl4uncher"
	DefaultRepoURL     = "https://github.com/scriptk1d/myL4uncher"
	DefaultReleasesURL = "https://github.com/scriptk1d/myL4uncher/releases"
	DefaultTimeout     = 10 * time.Second
)

// Re-exported types and constants from github.com/scriptk1d/nothing/updater.
type (
	Channel          = nupdater.Channel
	Status           = nupdater.Status
	InstallMethod    = nupdater.InstallMethod
	PackageFormat    = nupdater.PackageFormat
	ReleaseAsset     = nupdater.ReleaseAsset
	RuntimeEnv       = nupdater.RuntimeEnv
	CandidateAsset   = nupdater.CandidateAsset
	Result           = nupdater.Result
	DownloadProgress = nupdater.DownloadProgress
	DownloadedUpdate = nupdater.DownloadedUpdate
	ApplyOptions     = nupdater.ApplyOptions
	ApplyResult      = nupdater.ApplyResult
	ParsedChangelog  = nupdater.ParsedChangelog
)

const (
	ChannelStable     = nupdater.ChannelStable
	ChannelPrerelease = nupdater.ChannelPrerelease

	StatusIdle            = nupdater.StatusIdle
	StatusChecking        = nupdater.StatusChecking
	StatusUpToDate        = nupdater.StatusUpToDate
	StatusUpdateAvailable = nupdater.StatusUpdateAvailable
	StatusNoReleaseYet    = nupdater.StatusNoReleaseYet
	StatusError           = nupdater.StatusError

	InstallUnknown  = nupdater.InstallUnknown
	InstallRPM      = nupdater.InstallRPM
	InstallDEB      = nupdater.InstallDEB
	InstallAppImage = nupdater.InstallAppImage
	InstallFlatpak  = nupdater.InstallFlatpak
	InstallPortable = nupdater.InstallPortable
	InstallWinSetup = nupdater.InstallWinSetup
	InstallMacApp   = nupdater.InstallMacApp

	FormatUnknown       = nupdater.FormatUnknown
	FormatRPM           = nupdater.FormatRPM
	FormatDEB           = nupdater.FormatDEB
	FormatAppImage      = nupdater.FormatAppImage
	FormatPortableTar   = nupdater.FormatPortableTar
	FormatStandaloneTar = nupdater.FormatStandaloneTar
	FormatWinSetup      = nupdater.FormatWinSetup
	FormatWinMSI        = nupdater.FormatWinMSI
	FormatPortableZip   = nupdater.FormatPortableZip
	FormatDMG           = nupdater.FormatDMG
	FormatMacAppZip     = nupdater.FormatMacAppZip
	FormatWinExe        = nupdater.FormatWinExe
)

var (
	ErrElevationRequired    = nupdater.ErrElevationRequired
	ErrFlatpakManagedUpdate = nupdater.ErrFlatpakManagedUpdate
)

// DefaultConfig returns the repository Config wired to github.com/scriptk1d/nothing/updater.
func DefaultConfig(channel Channel) nupdater.Config {
	return nupdater.Config{
		Owner:      DefaultOwner,
		Repo:       DefaultRepo,
		AppName:    DefaultRepo,
		BinaryName: DefaultBinaryName,
		FlatpakID:  DefaultFlatpakID,
		Channel:    nupdater.NormalizeChannel(string(channel)),
		Client:     &http.Client{Timeout: DefaultTimeout},
	}
}

func NormalizeChannel(raw string) Channel { return nupdater.NormalizeChannel(raw) }
func NormalizeVersion(raw string) string  { return nupdater.NormalizeVersion(raw) }
func CleanExecutablePath(p string) string { return nupdater.CleanExecutablePath(p) }
func FormatByteSize(n int64) string       { return nupdater.FormatByteSize(n) }
func CleanupStaleUpdateArtifacts()        { nupdater.CleanupStaleUpdateArtifacts() }

// DetectRuntimeEnvironment uses nothing/updater's full host & package-manager probe
// (Flatpak, AppImage, dpkg -S, rpm -qf, /etc/os-release, macOS .app, Windows ProgramFiles).
func DetectRuntimeEnvironment() RuntimeEnv {
	return nupdater.DetectRuntimeEnvironment(DefaultRepo, DefaultBinaryName, DefaultFlatpakID)
}

// CheckLatest queries GitHub Releases for the latest release matching channel.
func CheckLatest(ctx context.Context, currentVersion string, channel Channel) Result {
	return nupdater.CheckLatest(ctx, currentVersion, DefaultConfig(channel))
}

// RequiresElevation reports whether installing dl requires administrator/root privileges.
func RequiresElevation(env RuntimeEnv, format PackageFormat) bool {
	if env.Method == InstallFlatpak {
		return false
	}
	if format == FormatDEB || format == FormatRPM {
		return runtime.GOOS == "linux" && os.Geteuid() != 0
	}
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		if !env.DirWritable && strings.TrimSpace(env.TargetDir) != "" {
			return os.Geteuid() != 0
		}
	}
	return false
}

// DescribeInstallMethod returns a concise label for the detected installation method.
func DescribeInstallMethod(env RuntimeEnv) string {
	switch env.Method {
	case InstallDEB:
		return "DEB"
	case InstallRPM:
		return "RPM"
	case InstallAppImage:
		return "AppImage"
	case InstallFlatpak:
		return "Flatpak"
	case InstallMacApp:
		return "macOS App"
	case InstallWinSetup:
		return "Windows Setup"
	case InstallPortable:
		if env.Ambiguous {
			return "System (" + strings.ToUpper(string(env.PreferredDistroFormat)) + "?)"
		}
		return "Portable"
	default:
		return "Unknown"
	}
}
