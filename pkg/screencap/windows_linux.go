//go:build linux

package screencap

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"
)

var kwinWinProbeSeq atomic.Uint64

func detectVisibleWindowsNative(ctx context.Context, _ image.Rectangle, _ float64, _ int) []DetectedWindow {
	cctx, cancel := context.WithTimeout(ctx, 1400*time.Millisecond)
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

		// 3. KDE Plasma 5 / 6 Wayland:
		// First try live KWin Scripting workspace.windowList() over in-process D-Bus callback (exact Z-order & geometry on Plasma 5/6).
		if wins := detectKWinWindowsViaScripting(cctx); len(wins) > 0 {
			return wins
		}
		// Fallback to in-process D-Bus org.kde.KWin.supportInformation (zero gdbus subprocess spawn).
		if conn := getSessionDBus(); conn != nil {
			var dump string
			obj := conn.Object("org.kde.KWin", dbus.ObjectPath("/KWin"))
			if err := obj.CallWithContext(cctx, "org.kde.KWin.supportInformation", 0).Store(&dump); err == nil && len(dump) > 0 {
				if wins := ParseKWinSupportInfo(dump); len(wins) > 0 {
					return wins
				}
			}
		}
	}

	// 4. wmctrl -lGp (fast X11 / XWayland window bounds)
	if os.Getenv("DISPLAY") != "" {
		if bin, err := exec.LookPath("wmctrl"); err == nil {
			if out, err := exec.CommandContext(cctx, bin, "-lGp").Output(); err == nil {
				if wins := parseWmctrlOutput(string(out)); len(wins) > 0 {
					return wins
				}
			}
		}
	}

	// 5. X11 / XWayland fallback (`xwininfo -root -children` filtered to Map State: IsViewable)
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

type kwinWinReceiver struct {
	ch chan string
}

func (r *kwinWinReceiver) Report(payload string) *dbus.Error {
	select {
	case r.ch <- payload:
	default:
	}
	return nil
}

// detectKWinWindowsViaScripting queries KDE Plasma 5/6 KWin's live stackingOrder/windowList
// directly over in-process D-Bus without spawning external tools, returning frontmost-first windows.
func detectKWinWindowsViaScripting(ctx context.Context) []DetectedWindow {
	desk := strings.ToLower(strings.TrimSpace(os.Getenv("XDG_CURRENT_DESKTOP")))
	if !strings.Contains(desk, "kde") && !strings.Contains(desk, "plasma") && strings.TrimSpace(os.Getenv("KDE_FULL_SESSION")) == "" {
		return nil
	}
	conn := getSessionDBus()
	if conn == nil {
		return nil
	}
	names := conn.Names()
	if len(names) == 0 {
		return nil
	}
	busName := names[0]
	seq := kwinWinProbeSeq.Add(1)
	objPath := dbus.ObjectPath(fmt.Sprintf("/io/github/scriptk1d/myl4uncher/winprobe/%d_%d", os.Getpid(), seq))
	iface := "io.github.scriptk1d.myl4uncher.WinProbe"
	recv := &kwinWinReceiver{ch: make(chan string, 1)}
	if err := conn.Export(recv, objPath, iface); err != nil {
		return nil
	}
	defer func() { _ = conn.Export(nil, objPath, iface) }()

	js := fmt.Sprintf(`(function(){
var list = (typeof workspace.stackingOrder !== "undefined" && workspace.stackingOrder) ? workspace.stackingOrder : ((typeof workspace.windowList === "function") ? workspace.windowList() : workspace.clientList());
var out = [];
for (var i = 0; i < list.length; i++) {
  var w = list[i];
  if (!w || w.minimized || w.deleted || w.desktopWindow || w.dock || w.skipTaskbar && w.popupWindow) continue;
  if (typeof w.onCurrentDesktop !== "undefined" && !w.onCurrentDesktop) continue;
  var g = w.frameGeometry || w.geometry;
  if (!g || g.width < 24 || g.height < 24) continue;
  out.push({
    t: String(w.caption || w.resourceClass || ""),
    x: Math.round(g.x),
    y: Math.round(g.y),
    w: Math.round(g.width),
    h: Math.round(g.height),
    p: Number(w.pid || 0)
  });
}
callDBus(%q, %q, %q, "Report", JSON.stringify(out));
})();`, busName, string(objPath), iface)

	tmp, err := os.CreateTemp("", "myl4-kwin-wins-*.js")
	if err != nil {
		return nil
	}
	tmpPath := tmp.Name()
	_, _ = tmp.WriteString(js)
	_ = tmp.Close()
	defer os.Remove(tmpPath)

	scriptName := fmt.Sprintf("myl4_winprobe_%d_%d", os.Getpid(), seq)
	scripting := conn.Object("org.kde.KWin", dbus.ObjectPath("/Scripting"))
	var scriptID int32
	if err := scripting.CallWithContext(ctx, "org.kde.kwin.Scripting.loadScript", 0, tmpPath, scriptName).Store(&scriptID); err != nil {
		return nil
	}
	defer func() {
		_, _ = scripting.Call("org.kde.kwin.Scripting.unloadScript", 0, scriptName).Body, error(nil)
	}()

	// Plasma 6 exposes /Scripting/Script<id>; Plasma 5 exposes /<id>.
	runPaths := []dbus.ObjectPath{
		dbus.ObjectPath(fmt.Sprintf("/Scripting/Script%d", scriptID)),
		dbus.ObjectPath(fmt.Sprintf("/%d", scriptID)),
	}
	ran := false
	for _, rp := range runPaths {
		if err := conn.Object("org.kde.KWin", rp).CallWithContext(ctx, "org.kde.kwin.Script.run", 0).Err; err == nil {
			ran = true
			break
		}
	}
	if !ran {
		return nil
	}

	select {
	case payload := <-recv.ch:
		return parseKWinScriptWindowJSON([]byte(payload))
	case <-time.After(450 * time.Millisecond):
		return nil
	case <-ctx.Done():
		return nil
	}
}

func parseKWinScriptWindowJSON(data []byte) []DetectedWindow {
	var raw []struct {
		T string `json:"t"`
		X int    `json:"x"`
		Y int    `json:"y"`
		W int    `json:"w"`
		H int    `json:"h"`
		P int    `json:"p"`
	}
	if err := json.Unmarshal(data, &raw); err != nil || len(raw) == 0 {
		return nil
	}
	// stackingOrder is bottom-to-top, so reverse to frontmost-first.
	out := make([]DetectedWindow, 0, len(raw))
	for i := len(raw) - 1; i >= 0; i-- {
		r := raw[i]
		if r.W < 24 || r.H < 24 {
			continue
		}
		out = append(out, DetectedWindow{
			Title:  r.T,
			Bounds: image.Rect(r.X, r.Y, r.X+r.W, r.Y+r.H),
			PID:    r.P,
		})
	}
	return out
}

func parseWmctrlOutput(raw string) []DetectedWindow {
	var out []DetectedWindow
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 8 {
			continue
		}
		pid, _ := strconv.Atoi(fields[2])
		x, errX := strconv.Atoi(fields[3])
		y, errY := strconv.Atoi(fields[4])
		w, errW := strconv.Atoi(fields[5])
		h, errH := strconv.Atoi(fields[6])
		if errX != nil || errY != nil || errW != nil || errH != nil || w < 24 || h < 24 {
			continue
		}
		title := strings.Join(fields[8:], " ")
		out = append(out, DetectedWindow{
			Title:  title,
			Bounds: image.Rect(x, y, x+w, y+h),
			PID:    pid,
		})
	}
	return out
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
