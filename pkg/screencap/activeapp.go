package screencap

import (
	"context"
	"path/filepath"
	"strings"
)

// ActiveAppInfo identifies the currently focused foreground desktop application.
type ActiveAppInfo struct {
	ProcessName string
	WindowTitle string
	PID         int
}

// ActiveApplication queries the currently focused foreground desktop application.
func ActiveApplication(ctx context.Context) (ActiveAppInfo, error) {
	return activeApplicationNative(ctx)
}

// MatchesIgnoreList reports whether app matches any user-configured process name or title pattern.
func MatchesIgnoreList(app ActiveAppInfo, patterns []string) bool {
	if len(patterns) == 0 {
		return false
	}
	procLower := strings.ToLower(strings.TrimSpace(app.ProcessName))
	procBase := strings.ToLower(strings.TrimSuffix(filepath.Base(procLower), ".exe"))
	titleLower := strings.ToLower(strings.TrimSpace(app.WindowTitle))
	if procLower == "" && titleLower == "" {
		return false
	}
	for _, raw := range patterns {
		pat := strings.ToLower(strings.TrimSpace(raw))
		if pat == "" {
			continue
		}
		patNoExe := strings.TrimSuffix(pat, ".exe")
		if procLower != "" && (procLower == pat || procBase == patNoExe || strings.Contains(procLower, patNoExe)) {
			return true
		}
		if titleLower != "" && strings.Contains(titleLower, pat) {
			return true
		}
	}
	return false
}
