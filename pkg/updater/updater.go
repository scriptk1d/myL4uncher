// SPDX-License-Identifier: MIT

// Package updater implements non-blocking GitHub Release update checking,
// SemVer 2.0.0 comparison, Stable/Pre-release channel selection, platform asset
// matching, SHA-256 verified downloads, and cross-platform installation.
package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultOwner       = "scriptk1d"
	DefaultRepo        = "myL4uncher"
	DefaultRepoURL     = "https://github.com/scriptk1d/myL4uncher"
	DefaultReleasesURL = "https://github.com/scriptk1d/myL4uncher/releases"
	DefaultAPILatest   = "https://api.github.com/repos/scriptk1d/myL4uncher/releases/latest"
	DefaultAPIReleases = "https://api.github.com/repos/scriptk1d/myL4uncher/releases?per_page=15"
	DefaultHTMLLatest  = "https://github.com/scriptk1d/myL4uncher/releases/latest"
	DefaultTimeout     = 10 * time.Second
)

// Channel identifies whether update checks target Stable or Pre-release builds.
type Channel string

const (
	ChannelStable     Channel = "stable"
	ChannelPrerelease Channel = "prerelease"
)

// NormalizeChannel normalizes user/config channel strings.
func NormalizeChannel(raw string) Channel {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "prerelease", "pre-release", "beta", "test", "testing", "preview", "rc", "nightly":
		return ChannelPrerelease
	default:
		return ChannelStable
	}
}

// Status classifies the outcome of an online update check.
type Status string

const (
	StatusIdle            Status = "idle"
	StatusChecking        Status = "checking"
	StatusUpToDate        Status = "up_to_date"
	StatusUpdateAvailable Status = "update_available"
	StatusNoReleaseYet    Status = "no_release_yet"
	StatusError           Status = "error"
)

// InstallMethod identifies how the running binary was installed.
type InstallMethod string

const (
	InstallUnknown  InstallMethod = "unknown"
	InstallFlatpak  InstallMethod = "flatpak"
	InstallDEB      InstallMethod = "deb"
	InstallRPM      InstallMethod = "rpm"
	InstallPortable InstallMethod = "portable"
	InstallWinSetup InstallMethod = "win_setup"
	InstallMacApp   InstallMethod = "mac_app"
)

// PackageFormat classifies a downloadable GitHub Release package artifact.
type PackageFormat string

const (
	FormatUnknown     PackageFormat = "unknown"
	FormatDEB         PackageFormat = "deb"
	FormatRPM         PackageFormat = "rpm"
	FormatPortableTar PackageFormat = "tar.gz"
	FormatWinSetup    PackageFormat = "win-setup"
	FormatPortableZip PackageFormat = "portable.zip"
	FormatDMG         PackageFormat = "dmg"
	FormatMacAppZip   PackageFormat = "app.zip"
	FormatRawBinary   PackageFormat = "binary"
)

// ReleaseAsset describes a downloadable release artifact attached to a GitHub release.
type ReleaseAsset struct {
	Name        string `json:"name"`
	DownloadURL string `json:"browser_download_url"`
	Size        int64  `json:"size"`
	ContentType string `json:"content_type"`
}

// RuntimeEnv describes the active installation environment.
type RuntimeEnv struct {
	GOOS           string
	GOARCH         string
	ExecutablePath string
	TargetDir      string
	AppBundlePath  string
	FlatpakID      string
	Method         InstallMethod
	DirWritable    bool
}

// CandidateAsset pairs a compatible asset with its parsed format.
type CandidateAsset struct {
	Asset       ReleaseAsset
	Format      PackageFormat
	IsUniversal bool
	Recommended bool
}

// Result holds the structured result of an online update check.
type Result struct {
	Status         Status
	Channel        Channel
	CurrentVersion string
	LatestVersion  string
	Prerelease     bool
	ReleaseTitle   string
	ReleaseNotes   string
	PublishedAt    string
	HTMLURL        string
	DownloadURL    string
	AssetName      string
	AssetSize      int64
	MatchedFormat  PackageFormat
	Candidates     []CandidateAsset
	ChecksumsURL   string
	Env            RuntimeEnv
	CheckedAt      string
	ErrorMessage   string
}

// Config configures endpoints and channel for CheckLatestWithConfig.
type Config struct {
	APIReleasesURL string
	ReleasesURL    string
	Channel        Channel
	GOOS           string
	GOARCH         string
	Client         *http.Client
}

type githubReleasePayload struct {
	TagName     string         `json:"tag_name"`
	Name        string         `json:"name"`
	Body        string         `json:"body"`
	HTMLURL     string         `json:"html_url"`
	PublishedAt string         `json:"published_at"`
	Draft       bool           `json:"draft"`
	Prerelease  bool           `json:"prerelease"`
	Assets      []ReleaseAsset `json:"assets"`
}

var semverRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z._-]+))?(?:\+.*)?$`)

type semver struct {
	major int
	minor int
	patch int
	pre   string
	valid bool
}

// NormalizeVersion strips leading "v" and whitespace from a version string.
func NormalizeVersion(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	return strings.TrimSpace(s)
}

func parseSemver(raw string) semver {
	m := semverRe.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return semver{}
	}
	maj, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	pat, _ := strconv.Atoi(m[3])
	return semver{major: maj, minor: min, patch: pat, pre: m[4], valid: true}
}

// CompareVersions compares two SemVer 2.0.0 strings (-1, 0, +1).
func CompareVersions(a, b string) int {
	sa := parseSemver(a)
	sb := parseSemver(b)
	if !sa.valid || !sb.valid {
		return strings.Compare(NormalizeVersion(a), NormalizeVersion(b))
	}
	if sa.major != sb.major {
		if sa.major < sb.major {
			return -1
		}
		return 1
	}
	if sa.minor != sb.minor {
		if sa.minor < sb.minor {
			return -1
		}
		return 1
	}
	if sa.patch != sb.patch {
		if sa.patch < sb.patch {
			return -1
		}
		return 1
	}
	if sa.pre == sb.pre {
		return 0
	}
	if sa.pre == "" {
		return 1
	}
	if sb.pre == "" {
		return -1
	}
	ap := strings.Split(sa.pre, ".")
	bp := strings.Split(sb.pre, ".")
	for i := 0; i < len(ap) && i < len(bp); i++ {
		if ap[i] == bp[i] {
			continue
		}
		an, aErr := strconv.Atoi(ap[i])
		bn, bErr := strconv.Atoi(bp[i])
		switch {
		case aErr == nil && bErr == nil:
			if an < bn {
				return -1
			}
			return 1
		case aErr == nil:
			return -1
		case bErr == nil:
			return 1
		default:
			if ap[i] < bp[i] {
				return -1
			}
			return 1
		}
	}
	if len(ap) < len(bp) {
		return -1
	}
	return 1
}

// DetectRuntimeEnvironment inspects the running executable and host OS to determine install method.
func DetectRuntimeEnvironment() RuntimeEnv {
	exe, _ := os.Executable()
	if realExe, err := filepath.EvalSymlinks(exe); err == nil && strings.TrimSpace(realExe) != "" {
		exe = realExe
	}
	targetDir := filepath.Dir(exe)
	env := RuntimeEnv{
		GOOS:           runtime.GOOS,
		GOARCH:         runtime.GOARCH,
		ExecutablePath: exe,
		TargetDir:      targetDir,
		Method:         InstallPortable,
		DirWritable:    isDirWritable(targetDir),
	}

	if fid := strings.TrimSpace(os.Getenv("FLATPAK_ID")); fid != "" {
		env.FlatpakID = fid
		env.Method = InstallFlatpak
		return env
	}
	if _, err := os.Stat("/.flatpak-info"); err == nil {
		env.FlatpakID = "io.github.scriptk1d.myl4uncher"
		env.Method = InstallFlatpak
		return env
	}

	switch runtime.GOOS {
	case "darwin":
		if idx := strings.Index(exe, ".app/Contents/MacOS/"); idx > 0 {
			env.AppBundlePath = exe[:idx+4]
			env.Method = InstallMacApp
			env.DirWritable = isDirWritable(filepath.Dir(env.AppBundlePath))
		}
	case "windows":
		low := strings.ToLower(exe)
		for _, k := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432"} {
			if pf := strings.ToLower(strings.TrimSpace(os.Getenv(k))); pf != "" && strings.HasPrefix(low, pf) {
				env.Method = InstallWinSetup
				return env
			}
		}
	case "linux":
		if strings.HasPrefix(exe, "/usr/bin/") || strings.HasPrefix(exe, "/usr/local/bin/") {
			if _, err := os.Stat("/var/lib/dpkg/status"); err == nil {
				env.Method = InstallDEB
			} else if _, err := os.Stat("/var/lib/rpm"); err == nil {
				env.Method = InstallRPM
			}
		}
	}
	return env
}

func isDirWritable(dir string) bool {
	if dir == "" {
		return false
	}
	f, err := os.CreateTemp(dir, ".myl4uncher-writecheck-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// CheckLatest queries GitHub Releases for the latest release matching channel.
func CheckLatest(ctx context.Context, currentVersion string, channel Channel) Result {
	return CheckLatestWithConfig(ctx, currentVersion, Config{Channel: channel})
}

// CheckLatestWithConfig performs an online release check with optional overrides.
func CheckLatestWithConfig(ctx context.Context, currentVersion string, cfg Config) Result {
	ch := NormalizeChannel(string(cfg.Channel))
	apiURL := strings.TrimSpace(cfg.APIReleasesURL)
	if apiURL == "" {
		apiURL = DefaultAPIReleases
	}
	releasesURL := strings.TrimSpace(cfg.ReleasesURL)
	if releasesURL == "" {
		releasesURL = DefaultReleasesURL
	}
	curNorm := NormalizeVersion(currentVersion)
	nowText := time.Now().Format("15:04:05")
	env := DetectRuntimeEnvironment()
	if cfg.GOOS != "" {
		env.GOOS = cfg.GOOS
	}
	if cfg.GOARCH != "" {
		env.GOARCH = cfg.GOARCH
	}

	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, DefaultTimeout)
		defer cancel()
	}
	client := cfg.Client
	if client == nil {
		client = &http.Client{Timeout: DefaultTimeout}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return Result{Status: StatusError, Channel: ch, CurrentVersion: curNorm, HTMLURL: releasesURL, Env: env, CheckedAt: nowText, ErrorMessage: err.Error()}
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "myL4uncher-updater/"+curNorm)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")

	resp, err := client.Do(req)
	if err != nil {
		return Result{Status: StatusError, Channel: ch, CurrentVersion: curNorm, HTMLURL: releasesURL, Env: env, CheckedAt: nowText, ErrorMessage: err.Error()}
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	_ = resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return Result{Status: StatusNoReleaseYet, Channel: ch, CurrentVersion: curNorm, HTMLURL: releasesURL, Env: env, CheckedAt: nowText}
	}
	if resp.StatusCode != http.StatusOK {
		return Result{Status: StatusError, Channel: ch, CurrentVersion: curNorm, HTMLURL: releasesURL, Env: env, CheckedAt: nowText, ErrorMessage: fmt.Sprintf("HTTP %d from GitHub Releases API", resp.StatusCode)}
	}
	if readErr != nil {
		return Result{Status: StatusError, Channel: ch, CurrentVersion: curNorm, HTMLURL: releasesURL, Env: env, CheckedAt: nowText, ErrorMessage: readErr.Error()}
	}

	var releases []githubReleasePayload
	if err := json.Unmarshal(body, &releases); err != nil {
		return Result{Status: StatusError, Channel: ch, CurrentVersion: curNorm, HTMLURL: releasesURL, Env: env, CheckedAt: nowText, ErrorMessage: fmt.Sprintf("invalid release json: %v", err)}
	}

	var chosen *githubReleasePayload
	for i := range releases {
		rel := &releases[i]
		if rel.Draft {
			continue
		}
		if ch == ChannelStable && rel.Prerelease {
			continue
		}
		if chosen == nil || CompareVersions(rel.TagName, chosen.TagName) > 0 {
			chosen = rel
		}
	}
	if chosen == nil {
		return Result{Status: StatusNoReleaseYet, Channel: ch, CurrentVersion: curNorm, HTMLURL: releasesURL, Env: env, CheckedAt: nowText}
	}

	latest := NormalizeVersion(chosen.TagName)
	status := StatusUpToDate
	if CompareVersions(latest, curNorm) > 0 {
		status = StatusUpdateAvailable
	}

	var checksumsURL string
	for _, a := range chosen.Assets {
		if strings.EqualFold(path.Base(a.Name), "SHA256SUMS.txt") {
			checksumsURL = a.DownloadURL
			break
		}
	}

	cands := MatchAssets(chosen.Assets, env)
	var dlURL, assetName string
	var assetSize int64
	matchedFmt := FormatUnknown
	if len(cands) > 0 {
		dlURL = cands[0].Asset.DownloadURL
		assetName = cands[0].Asset.Name
		assetSize = cands[0].Asset.Size
		matchedFmt = cands[0].Format
	}

	relHTML := chosen.HTMLURL
	if relHTML == "" {
		relHTML = releasesURL
	}
	return Result{
		Status:         status,
		Channel:        ch,
		CurrentVersion: curNorm,
		LatestVersion:  latest,
		Prerelease:     chosen.Prerelease,
		ReleaseTitle:   strings.TrimSpace(chosen.Name),
		ReleaseNotes:   strings.TrimSpace(chosen.Body),
		PublishedAt:    chosen.PublishedAt,
		HTMLURL:        relHTML,
		DownloadURL:    dlURL,
		AssetName:      assetName,
		AssetSize:      assetSize,
		MatchedFormat:  matchedFmt,
		Candidates:     cands,
		ChecksumsURL:   checksumsURL,
		Env:            env,
		CheckedAt:      nowText,
	}
}

// MatchAssets filters and ranks release assets compatible with env.GOOS/env.GOARCH and env.Method.
func MatchAssets(assets []ReleaseAsset, env RuntimeEnv) []CandidateAsset {
	goos := strings.ToLower(env.GOOS)
	goarch := strings.ToLower(env.GOARCH)
	var archTokens []string
	switch goarch {
	case "amd64":
		archTokens = []string{"amd64", "x86_64", "x64"}
	case "arm64":
		archTokens = []string{"arm64", "aarch64"}
	default:
		archTokens = []string{goarch}
	}

	var out []CandidateAsset
	for _, a := range assets {
		low := strings.ToLower(a.Name)
		if strings.HasSuffix(low, ".txt") || strings.HasSuffix(low, ".sha256") || strings.HasSuffix(low, ".sig") || strings.HasSuffix(low, ".flatpak") {
			continue
		}
		isUniv := strings.Contains(low, "universal")
		osMatch := false
		switch goos {
		case "linux":
			osMatch = strings.Contains(low, "linux") || strings.HasSuffix(low, ".deb") || strings.HasSuffix(low, ".rpm")
		case "darwin":
			osMatch = strings.Contains(low, "darwin") || strings.Contains(low, "macos") || strings.HasSuffix(low, ".dmg") || strings.HasSuffix(low, ".app.zip")
		case "windows":
			osMatch = strings.Contains(low, "windows") || strings.Contains(low, "win") || strings.HasSuffix(low, ".exe")
		}
		if !osMatch {
			continue
		}
		archMatch := isUniv
		for _, tok := range archTokens {
			if strings.Contains(low, tok) {
				archMatch = true
				break
			}
		}
		if !archMatch {
			continue
		}

		pf := FormatUnknown
		switch {
		case strings.HasSuffix(low, ".deb"):
			pf = FormatDEB
		case strings.HasSuffix(low, ".rpm"):
			pf = FormatRPM
		case strings.HasSuffix(low, ".tar.gz"):
			pf = FormatPortableTar
		case strings.HasSuffix(low, ".app.zip"):
			pf = FormatMacAppZip
		case strings.HasSuffix(low, ".dmg"):
			pf = FormatDMG
		case strings.HasSuffix(low, ".zip"):
			pf = FormatPortableZip
		case strings.HasSuffix(low, ".exe") && strings.Contains(low, "setup"):
			pf = FormatWinSetup
		case strings.HasSuffix(low, ".exe"):
			pf = FormatRawBinary
		default:
			if goos == "linux" && !strings.Contains(path.Base(low), ".") {
				pf = FormatRawBinary
			}
		}
		if pf == FormatUnknown {
			continue
		}
		out = append(out, CandidateAsset{
			Asset:       a,
			Format:      pf,
			IsUniversal: isUniv,
		})
	}

	rank := func(c CandidateAsset) int {
		switch env.Method {
		case InstallDEB:
			if c.Format == FormatDEB {
				return 0
			}
		case InstallRPM:
			if c.Format == FormatRPM {
				return 0
			}
		case InstallWinSetup:
			if c.Format == FormatWinSetup {
				return 0
			}
		case InstallMacApp:
			if c.Format == FormatMacAppZip && !c.IsUniversal {
				return 0
			}
			if c.Format == FormatMacAppZip {
				return 1
			}
			if c.Format == FormatDMG {
				return 2
			}
		case InstallPortable:
			if env.GOOS == "linux" && c.Format == FormatPortableTar {
				return 0
			}
			if env.GOOS == "windows" && c.Format == FormatPortableZip {
				return 0
			}
			if env.GOOS == "darwin" && c.Format == FormatMacAppZip && !c.IsUniversal {
				return 0
			}
		}
		switch c.Format {
		case FormatPortableTar, FormatPortableZip, FormatMacAppZip:
			return 5
		case FormatWinSetup, FormatDEB, FormatRPM, FormatDMG:
			return 6
		default:
			return 10
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		return rank(out[i]) < rank(out[j])
	})
	if len(out) > 0 {
		out[0].Recommended = true
	}
	return out
}
