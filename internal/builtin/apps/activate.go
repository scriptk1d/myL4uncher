package apps

import (
	"bufio"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/scriptk1d/nothing/desktop"
)

// DesktopEntryMeta stores parsed metadata from a freedesktop .desktop entry
// used for both localized search indexing and running-window matching.
type DesktopEntryMeta struct {
	Name               string
	NameZH             string
	StartupWMClass     string
	ExecPath           string
	ExecBase           string
	FlatpakID          string
	DBusActivatable    bool
	IsTerminalEmulator bool
	ExtraTokens        []string
}

// AppMatchSpec holds normalized identifiers for matching an installed application
// against currently open desktop windows across Wayland, X11, Windows, and macOS.
type AppMatchSpec struct {
	DesktopFilePath    string
	DesktopFileBase    string
	DesktopIDs         []string
	WMClasses          []string
	AppKeys            []string
	ExecPaths          []string
	ExactTitles        []string
	PIDs               map[int]bool
	DescendantPIDs     map[int]bool
	SelfPID            int
	IsTerminalEmulator bool
}

// WindowCandidate describes an open top-level desktop window reported by the OS or compositor.
type WindowCandidate struct {
	ID              string
	PID             int
	DesktopFileName string
	ResourceClass   string
	ResourceName    string
	ExePath         string
	Title           string
	Minimized       bool
	Secondary       bool
	Skip            bool
}

var genericInterpreterOrToken = map[string]bool{
	"sh":          true,
	"bash":        true,
	"zsh":         true,
	"dash":        true,
	"fish":        true,
	"env":         true,
	"exec":        true,
	"unset":       true,
	"export":      true,
	"source":      true,
	"python":      true,
	"python2":     true,
	"python3":     true,
	"java":        true,
	"javaw":       true,
	"node":        true,
	"nodejs":      true,
	"electron":    true,
	"flatpak":     true,
	"snap":        true,
	"xdg-open":    true,
	"open":        true,
	"wine":        true,
	"wine64":      true,
	"mono":        true,
	"dotnet":      true,
	"cmd":         true,
	"rundll32":    true,
	"conhost":     true,
	"desktop":     true,
	"app":         true,
	"application": true,
	"client":      true,
	"launcher":    true,
	"gui":         true,
	"main":        true,
	"bin":         true,
	"run":         true,
	"start":       true,
	"wrapper":     true,
}

var reverseDNSNamespaceStopwords = map[string]bool{
	"com":         true,
	"org":         true,
	"net":         true,
	"io":          true,
	"dev":         true,
	"app":         true,
	"kde":         true,
	"gnome":       true,
	"freedesktop": true,
	"github":      true,
	"gitlab":      true,
}

// ActivateOrLaunchApp focuses and raises an already-open window belonging to app if one exists,
// or launches app normally when no matching window is open.
func ActivateOrLaunchApp(app desktop.InstalledApp) error {
	var meta DesktopEntryMeta
	if runtime.GOOS == "linux" && strings.HasSuffix(strings.ToLower(app.Path), ".desktop") {
		meta = parseDesktopEntryFile(app.Path)
	}
	return ActivateOrLaunchAppWithMeta(app, meta)
}

// ActivateOrLaunchAppWithMeta focuses an existing window of app using pre-parsed desktop metadata,
// falling back to desktop.Shell.LaunchApp when no existing window is open.
func ActivateOrLaunchAppWithMeta(app desktop.InstalledApp, meta DesktopEntryMeta) error {
	if meta.Name == "" && meta.ExecPath == "" && meta.ExecBase == "" && runtime.GOOS == "linux" && strings.HasSuffix(strings.ToLower(app.Path), ".desktop") {
		meta = parseDesktopEntryFile(app.Path)
	}
	spec := BuildAppMatchSpec(app, meta)
	if tryActivateExistingAppWindow(app, spec) {
		return nil
	}
	return desktop.Shell.LaunchApp(app)
}

// LaunchNewAppInstance explicitly starts a new application instance without focusing an existing window.
func LaunchNewAppInstance(app desktop.InstalledApp) error {
	return launchNewInstancePlatform(app)
}

// parseDesktopEntryFile extracts localized names, keywords, StartupWMClass, Categories, and Exec target from a .desktop file.
func parseDesktopEntryFile(path string) DesktopEntryMeta {
	f, err := os.Open(path)
	if err != nil {
		return DesktopEntryMeta{}
	}
	defer f.Close()

	var meta DesktopEntryMeta
	inEntry := false
	seenEntry := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			if line == "[Desktop Entry]" {
				inEntry = true
				seenEntry = true
			} else {
				if seenEntry {
					break
				}
				inEntry = false
			}
			continue
		}
		if !inEntry {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		switch k {
		case "Name":
			if meta.Name == "" {
				meta.Name = v
			}
		case "Name[zh_CN]", "Name[zh_TW]", "Name[zh]":
			if meta.NameZH == "" {
				meta.NameZH = v
			}
			meta.ExtraTokens = append(meta.ExtraTokens, v)
		case "GenericName", "GenericName[zh_CN]":
			meta.ExtraTokens = append(meta.ExtraTokens, v)
		case "Keywords", "Keywords[zh_CN]":
			for _, kw := range strings.Split(v, ";") {
				if kw = strings.TrimSpace(kw); kw != "" {
					meta.ExtraTokens = append(meta.ExtraTokens, kw)
				}
			}
		case "Categories":
			for _, cat := range strings.Split(v, ";") {
				if strings.EqualFold(strings.TrimSpace(cat), "TerminalEmulator") {
					meta.IsTerminalEmulator = true
				}
			}
		case "StartupWMClass":
			meta.StartupWMClass = v
			meta.ExtraTokens = append(meta.ExtraTokens, v)
		case "X-Flatpak":
			meta.FlatpakID = v
		case "DBusActivatable":
			meta.DBusActivatable = strings.EqualFold(v, "true")
		case "Exec":
			execPath, execBase, flatpakID := parseDesktopExecCommand(v)
			meta.ExecPath = execPath
			meta.ExecBase = execBase
			if meta.FlatpakID == "" && flatpakID != "" {
				meta.FlatpakID = flatpakID
			}
		}
	}
	return meta
}

// splitDesktopExecArgs tokenizes a freedesktop Exec= value respecting quotes and backslash escapes.
func splitDesktopExecArgs(raw string) []string {
	var args []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	escaped := false

	flush := func() {
		if cur.Len() > 0 {
			args = append(args, cur.String())
			cur.Reset()
		}
	}

	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' && !inSingle {
			escaped = true
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if !inSingle && !inDouble && (ch == ' ' || ch == '\t') {
			flush()
			continue
		}
		cur.WriteByte(ch)
	}
	flush()
	return args
}

// splitShellChain splits a `sh -c "..."` script on top-level `;` and `&&` operators outside quotes.
func splitShellChain(script string) []string {
	var parts []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	escaped := false

	flush := func() {
		s := strings.TrimSpace(cur.String())
		cur.Reset()
		if s != "" {
			parts = append(parts, s)
		}
	}

	for i := 0; i < len(script); i++ {
		ch := script[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' && !inSingle {
			escaped = true
			cur.WriteByte(ch)
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			cur.WriteByte(ch)
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			cur.WriteByte(ch)
			continue
		}
		if !inSingle && !inDouble {
			if ch == ';' {
				flush()
				continue
			}
			if ch == '&' && i+1 < len(script) && script[i+1] == '&' {
				flush()
				i++
				continue
			}
		}
		cur.WriteByte(ch)
	}
	flush()
	return parts
}

func isEnvAssignment(tok string) bool {
	eq := strings.IndexByte(tok, '=')
	if eq <= 0 {
		return false
	}
	for i := 0; i < eq; i++ {
		c := tok[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_') {
			return false
		}
	}
	return true
}

func parseDesktopExecCommand(raw string) (execPath, execBase, flatpakID string) {
	tokens := splitDesktopExecArgs(raw)
	i := 0
	for i < len(tokens) {
		t := tokens[i]
		base := strings.ToLower(filepath.Base(t))
		if base == "env" || base == "exec" {
			i++
			continue
		}
		if isEnvAssignment(t) {
			i++
			continue
		}
		break
	}
	if i >= len(tokens) {
		return "", "", ""
	}

	cmd := tokens[i]
	cmdBase := strings.ToLower(strings.TrimSuffix(filepath.Base(cmd), filepath.Ext(cmd)))

	// Handle `flatpak run [options...] <app.id>`.
	if cmdBase == "flatpak" {
		for j := i + 1; j < len(tokens); j++ {
			arg := tokens[j]
			if arg == "run" || strings.HasPrefix(arg, "-") || strings.HasPrefix(arg, "%") {
				continue
			}
			if strings.Contains(arg, ".") {
				return "", "", arg
			}
		}
		return "", "", ""
	}

	// Handle `snap run [options...] <snap-name>`.
	if cmdBase == "snap" {
		for j := i + 1; j < len(tokens); j++ {
			arg := tokens[j]
			if arg == "run" || strings.HasPrefix(arg, "-") || strings.HasPrefix(arg, "%") {
				continue
			}
			return "", strings.ToLower(arg), ""
		}
		return "", "", ""
	}

	// Handle `/bin/sh -c "unset ...; /opt/vendor/tool ..."` or `bash /opt/vendor/tool.sh`.
	if cmdBase == "sh" || cmdBase == "bash" || cmdBase == "zsh" || cmdBase == "dash" {
		for j := i + 1; j < len(tokens); j++ {
			arg := tokens[j]
			if arg == "-c" || arg == "-lc" {
				if j+1 < len(tokens) {
					segments := splitShellChain(tokens[j+1])
					for sIdx := len(segments) - 1; sIdx >= 0; sIdx-- {
						ep, eb, fid := parseDesktopExecCommand(segments[sIdx])
						if ep != "" || eb != "" || fid != "" {
							return ep, eb, fid
						}
					}
				}
				break
			}
			if strings.HasPrefix(arg, "-") {
				continue
			}
			cleanArg := filepath.Clean(arg)
			argBase := strings.ToLower(strings.TrimSuffix(filepath.Base(cleanArg), filepath.Ext(cleanArg)))
			if filepath.IsAbs(cleanArg) {
				execPath = cleanArg
			}
			if !isGenericAppToken(argBase) {
				execBase = argBase
			}
			return execPath, execBase, ""
		}
		return "", "", ""
	}

	cleanCmd := cmd
	if filepath.IsAbs(cmd) {
		cleanCmd = filepath.Clean(cmd)
		if !isGenericAppToken(cmdBase) {
			execPath = cleanCmd
		}
	}
	if !isGenericAppToken(cmdBase) {
		execBase = cmdBase
	}
	return execPath, execBase, ""
}

func isGenericAppToken(tok string) bool {
	tok = strings.ToLower(strings.TrimSpace(tok))
	if len(tok) < 2 {
		return true
	}
	return genericInterpreterOrToken[tok]
}

func normDesktopID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	if strings.ContainsRune(s, '/') || strings.ContainsRune(s, '\\') {
		s = strings.ToLower(filepath.Base(s))
	}
	return strings.TrimSuffix(s, ".desktop")
}

func reverseDNSTailToken(desktopID string) string {
	id := normDesktopID(desktopID)
	if !strings.ContainsRune(id, '.') {
		return ""
	}
	parts := strings.Split(id, ".")
	for idx := len(parts) - 1; idx >= 0; idx-- {
		seg := strings.TrimSpace(parts[idx])
		if seg == "" || isGenericAppToken(seg) || reverseDNSNamespaceStopwords[seg] {
			continue
		}
		return seg
	}
	return ""
}

func appendUniqueLower(dst []string, raw string) []string {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return dst
	}
	for _, existing := range dst {
		if existing == v {
			return dst
		}
	}
	return append(dst, v)
}

func appendUniqueExact(dst []string, raw string) []string {
	v := strings.TrimSpace(raw)
	if len([]rune(v)) < 3 {
		return dst
	}
	for _, existing := range dst {
		if strings.EqualFold(existing, v) {
			return dst
		}
	}
	return append(dst, v)
}

// BuildAppMatchSpec constructs normalized window-matching criteria for app.
func BuildAppMatchSpec(app desktop.InstalledApp, meta DesktopEntryMeta) AppMatchSpec {
	spec := AppMatchSpec{
		PIDs:               map[int]bool{},
		DescendantPIDs:     map[int]bool{},
		SelfPID:            os.Getpid(),
		IsTerminalEmulator: meta.IsTerminalEmulator,
	}

	if app.Path != "" && !strings.HasPrefix(strings.ToLower(app.Path), "shell:") {
		cleanPath := filepath.Clean(app.Path)
		lowerExt := strings.ToLower(filepath.Ext(cleanPath))
		switch lowerExt {
		case ".desktop":
			spec.DesktopFilePath = cleanPath
			spec.DesktopFileBase = strings.ToLower(filepath.Base(cleanPath))
			spec.DesktopIDs = appendUniqueLower(spec.DesktopIDs, normDesktopID(cleanPath))
		case ".exe", ".appimage", "":
			base := strings.ToLower(strings.TrimSuffix(filepath.Base(cleanPath), filepath.Ext(cleanPath)))
			if filepath.IsAbs(cleanPath) && !isGenericAppToken(base) {
				spec.ExecPaths = append(spec.ExecPaths, cleanPath)
			}
			if !isGenericAppToken(base) {
				spec.AppKeys = appendUniqueLower(spec.AppKeys, base)
			}
		case ".app":
			base := strings.ToLower(strings.TrimSuffix(filepath.Base(cleanPath), ".app"))
			if !isGenericAppToken(base) {
				spec.AppKeys = appendUniqueLower(spec.AppKeys, base)
			}
		}
	}

	if app.ID != "" {
		rawID := strings.TrimSpace(app.ID)
		lowerID := strings.ToLower(rawID)
		switch {
		case strings.HasSuffix(lowerID, ".desktop"):
			did := normDesktopID(rawID)
			spec.DesktopIDs = appendUniqueLower(spec.DesktopIDs, did)
			if !isGenericAppToken(did) {
				spec.AppKeys = appendUniqueLower(spec.AppKeys, did)
			}
			if tail := reverseDNSTailToken(did); tail != "" {
				spec.AppKeys = appendUniqueLower(spec.AppKeys, tail)
			}
		case strings.HasSuffix(lowerID, ".exe"):
			winBase := strings.TrimSuffix(filepath.Base(strings.ReplaceAll(rawID, `\`, `/`)), ".exe")
			winBase = strings.TrimSuffix(winBase, ".EXE")
			if !isGenericAppToken(winBase) {
				spec.AppKeys = appendUniqueLower(spec.AppKeys, winBase)
			}
			if !strings.HasPrefix(rawID, "{") && (strings.Contains(rawID, `:\`) || strings.HasPrefix(rawID, "/")) {
				spec.ExecPaths = append(spec.ExecPaths, filepath.Clean(rawID))
			}
		case strings.Contains(rawID, "!") && strings.Contains(rawID, "_"):
			// Windows UWP/MSIX AppUserModelID: "Microsoft.WindowsTerminal_8wekyb3d8bbwe!App".
			pkgFamily, _, _ := strings.Cut(rawID, "!")
			pkgName, _, _ := strings.Cut(pkgFamily, "_")
			spec.DesktopIDs = appendUniqueLower(spec.DesktopIDs, pkgName)
			if tail := reverseDNSTailToken(pkgName); tail != "" {
				spec.AppKeys = appendUniqueLower(spec.AppKeys, tail)
			} else if !isGenericAppToken(pkgName) {
				spec.AppKeys = appendUniqueLower(spec.AppKeys, pkgName)
			}
		default:
			did := normDesktopID(rawID)
			if did != "" && !strings.ContainsAny(did, `/\`) {
				spec.DesktopIDs = appendUniqueLower(spec.DesktopIDs, did)
				if !isGenericAppToken(did) {
					spec.AppKeys = appendUniqueLower(spec.AppKeys, did)
				}
				if tail := reverseDNSTailToken(did); tail != "" {
					spec.AppKeys = appendUniqueLower(spec.AppKeys, tail)
				}
			}
		}
	}

	for _, did := range spec.DesktopIDs {
		if !isGenericAppToken(did) {
			spec.AppKeys = appendUniqueLower(spec.AppKeys, did)
		}
		if tail := reverseDNSTailToken(did); tail != "" {
			spec.AppKeys = appendUniqueLower(spec.AppKeys, tail)
		}
	}

	if meta.FlatpakID != "" {
		fid := normDesktopID(meta.FlatpakID)
		spec.DesktopIDs = appendUniqueLower(spec.DesktopIDs, fid)
		if !isGenericAppToken(fid) {
			spec.AppKeys = appendUniqueLower(spec.AppKeys, fid)
		}
		if tail := reverseDNSTailToken(fid); tail != "" {
			spec.AppKeys = appendUniqueLower(spec.AppKeys, tail)
		}
	}

	if meta.StartupWMClass != "" {
		spec.WMClasses = appendUniqueLower(spec.WMClasses, meta.StartupWMClass)
		if !isGenericAppToken(meta.StartupWMClass) {
			spec.AppKeys = appendUniqueLower(spec.AppKeys, meta.StartupWMClass)
		}
	}

	if meta.ExecPath != "" {
		spec.ExecPaths = append(spec.ExecPaths, meta.ExecPath)
		if resolved, err := filepath.EvalSymlinks(meta.ExecPath); err == nil && resolved != "" && resolved != meta.ExecPath {
			rBase := strings.ToLower(strings.TrimSuffix(filepath.Base(resolved), filepath.Ext(resolved)))
			if !isGenericAppToken(rBase) {
				spec.ExecPaths = append(spec.ExecPaths, resolved)
				spec.AppKeys = appendUniqueLower(spec.AppKeys, rBase)
			}
		}
	}
	if meta.ExecBase != "" && !isGenericAppToken(meta.ExecBase) {
		spec.AppKeys = appendUniqueLower(spec.AppKeys, meta.ExecBase)
	}

	spec.ExactTitles = appendUniqueExact(spec.ExactTitles, app.Name)
	spec.ExactTitles = appendUniqueExact(spec.ExactTitles, meta.Name)
	spec.ExactTitles = appendUniqueExact(spec.ExactTitles, meta.NameZH)

	return spec
}

func containsStr(list []string, target string) bool {
	if target == "" {
		return false
	}
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func pathsEqualFold(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ca := strings.ReplaceAll(filepath.Clean(a), `\`, `/`)
	cb := strings.ReplaceAll(filepath.Clean(b), `\`, `/`)
	return strings.EqualFold(ca, cb)
}

func titleMatchesApp(winTitle, appTitle string) bool {
	wt := strings.TrimSpace(winTitle)
	at := strings.TrimSpace(appTitle)
	if wt == "" || len([]rune(at)) < 3 {
		return false
	}
	if strings.EqualFold(wt, at) {
		return true
	}
	lowerWT := strings.ToLower(wt)
	lowerAT := strings.ToLower(at)
	for _, sep := range []string{" - ", " — ", " – ", " | "} {
		if strings.HasSuffix(lowerWT, sep+lowerAT) {
			return true
		}
	}
	return false
}

// ScoreWindowCandidate scores how strongly w belongs to spec (0 means no match).
func ScoreWindowCandidate(spec AppMatchSpec, w WindowCandidate) int {
	if w.Skip {
		return 0
	}
	if w.PID > 0 && spec.SelfPID > 0 && w.PID == spec.SelfPID {
		return 0
	}
	dfNorm := normDesktopID(w.DesktopFileName)
	clsNorm := strings.ToLower(strings.TrimSpace(w.ResourceClass))
	nameNorm := strings.ToLower(strings.TrimSpace(w.ResourceName))
	if dfNorm == "myl4uncher" || clsNorm == "myl4uncher" || nameNorm == "myl4uncher" {
		return 0
	}

	baseScore := 0

	// Tier 1 (100): Direct process PID match or exact executable path match.
	if w.PID > 0 && spec.PIDs[w.PID] {
		baseScore = 100
	} else if w.ExePath != "" {
		for _, ep := range spec.ExecPaths {
			if pathsEqualFold(w.ExePath, ep) {
				baseScore = 100
				break
			}
		}
	}

	// Tier 1b (96): Child process spawned by a wrapper script / GIO_LAUNCHED_DESKTOP_FILE,
	// provided the window does not explicitly advertise an unrelated desktop entry ID.
	if baseScore < 96 && w.PID > 0 && spec.DescendantPIDs[w.PID] {
		if dfNorm == "" || isGenericAppToken(dfNorm) ||
			containsStr(spec.DesktopIDs, dfNorm) ||
			containsStr(spec.WMClasses, dfNorm) ||
			containsStr(spec.AppKeys, dfNorm) {
			baseScore = 96
		}
	}

	// Tier 2 (95): Exact desktop-entry ID match.
	if baseScore < 95 && dfNorm != "" && containsStr(spec.DesktopIDs, dfNorm) {
		baseScore = 95
	}

	// Tier 3 (90): Exact StartupWMClass match against resourceClass, resourceName, or desktopFileName.
	if baseScore < 90 && len(spec.WMClasses) > 0 {
		if containsStr(spec.WMClasses, clsNorm) || containsStr(spec.WMClasses, nameNorm) || containsStr(spec.WMClasses, dfNorm) {
			baseScore = 90
		}
	}

	// Tier 4 (85): Canonical non-generic application key match.
	if baseScore < 85 && len(spec.AppKeys) > 0 {
		var winTokens []string
		if dfNorm != "" {
			winTokens = append(winTokens, dfNorm)
			if tail := reverseDNSTailToken(dfNorm); tail != "" {
				winTokens = append(winTokens, tail)
			}
		}
		if clsNorm != "" {
			winTokens = append(winTokens, clsNorm)
			if tail := reverseDNSTailToken(clsNorm); tail != "" {
				winTokens = append(winTokens, tail)
			}
		}
		if nameNorm != "" {
			winTokens = append(winTokens, nameNorm)
		}
		if w.ExePath != "" {
			winBase := filepath.Base(strings.ReplaceAll(w.ExePath, `\`, `/`))
			winBase = strings.ToLower(strings.TrimSuffix(winBase, filepath.Ext(winBase)))
			if !isGenericAppToken(winBase) {
				winTokens = append(winTokens, winBase)
			}
		}
		for _, wt := range winTokens {
			if containsStr(spec.AppKeys, wt) {
				baseScore = 85
				break
			}
		}
	}

	// Tier 5 (70): Exact window title or standard "<document> - <App Title>" suffix match.
	if baseScore < 70 && w.Title != "" {
		for _, t := range spec.ExactTitles {
			if titleMatchesApp(w.Title, t) {
				baseScore = 70
				break
			}
		}
	}

	if baseScore == 0 {
		return 0
	}
	if !w.Secondary {
		baseScore += 5
	}
	if !w.Minimized {
		baseScore += 1
	}
	return baseScore
}

// SelectBestWindowCandidate returns the highest-scoring candidate (preserving input stacking order on ties).
func SelectBestWindowCandidate(spec AppMatchSpec, candidates []WindowCandidate) (WindowCandidate, bool) {
	bestScore := 0
	var best WindowCandidate
	for _, c := range candidates {
		sc := ScoreWindowCandidate(spec, c)
		if sc > bestScore {
			bestScore = sc
			best = c
		}
	}
	if bestScore == 0 {
		return WindowCandidate{}, false
	}
	return best, true
}
