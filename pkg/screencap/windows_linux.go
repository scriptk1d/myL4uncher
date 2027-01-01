//go:build linux

package screencap

import (
	"context"
	"image"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func detectVisibleWindowsNative(ctx context.Context, _ image.Rectangle, _ float64, _ int) []DetectedWindow {
	cctx, cancel := context.WithTimeout(ctx, 350*time.Millisecond)
	defer cancel()

	if isWaylandSession() {
		// 1. Hyprland (wlroots JSON IPC)
		if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
			if bin, err := exec.LookPath("hyprctl"); err == nil {
				if out, err := exec.CommandContext(cctx, bin, "clients", "-j").Output(); err == nil {
					if wins := ParseHyprctlClientsJSON(out); len(wins) > 0 {
						return wins
					}
				}
			}
		}

		// 2. Sway (wlroots JSON tree)
		if os.Getenv("SWAYSOCK") != "" {
			if bin, err := exec.LookPath("swaymsg"); err == nil {
				if out, err := exec.CommandContext(cctx, bin, "-t", "get_tree").Output(); err == nil {
					if wins := ParseSwayTreeJSON(out); len(wins) > 0 {
						return wins
					}
				}
			}
		}

		// 3. KDE Plasma 5 / 6 Wayland (synchronous KWin D-Bus supportInformation)
		if bin, err := exec.LookPath("gdbus"); err == nil {
			out, err := exec.CommandContext(cctx, bin, "call", "--session",
				"--dest", "org.kde.KWin",
				"--object-path", "/KWin",
				"--method", "org.kde.KWin.supportInformation",
			).Output()
			if err == nil && len(out) > 0 {
				unescaped := unescapeGDBusTupleString(string(out))
				if wins := ParseKWinSupportInfo(unescaped); len(wins) > 0 {
					return wins
				}
			}
		}
	}

	// 4. X11 / XWayland fallback (`xwininfo -root -children` filtered to Map State: IsViewable)
	if os.Getenv("DISPLAY") != "" {
		if bin, err := exec.LookPath("xwininfo"); err == nil {
			if out, err := exec.CommandContext(cctx, bin, "-root", "-children").Output(); err == nil {
				cands := ParseXWinInfoCandidates(string(out))
				var wins []DetectedWindow
				for _, c := range cands {
					if detail, dErr := exec.CommandContext(cctx, bin, "-id", c.ID).Output(); dErr == nil {
						if !strings.Contains(string(detail), "IsViewable") {
							continue
						}
					}
					wins = append(wins, c.Window)
				}
				if len(wins) > 0 {
					return wins
				}
			}
		}
	}
	return nil
}

// unescapeGDBusTupleString extracts the string payload from gdbus `('...\n...',)` output.
func unescapeGDBusTupleString(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "(")
	s = strings.TrimSuffix(s, ")")
	s = strings.TrimSuffix(s, ",")
	s = strings.TrimSpace(s)
	if len(s) >= 2 && ((s[0] == '\'' && s[len(s)-1] == '\'') || (s[0] == '"' && s[len(s)-1] == '"')) {
		quote := s[0]
		inner := s[1 : len(s)-1]
		if quote == '"' {
			if u, err := strconv.Unquote(s); err == nil {
				return u
			}
		}
		replacer := strings.NewReplacer(`\n`, "\n", `\t`, "\t", `\'`, "'", `\"`, `"`, `\\`, `\`)
		return replacer.Replace(inner)
	}
	return strings.ReplaceAll(s, `\n`, "\n")
}
