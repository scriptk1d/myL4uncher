//go:build linux && !android && (amd64 || arm64 || loong64)

package platformfx

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"
)

var (
	kwinScriptSeq atomic.Uint64

	waylandMoveMu      sync.Mutex
	waylandMoveTitle   string
	waylandMoveX       int
	waylandMoveY       int
	waylandMovePending bool
	waylandMoveRunning bool

	cursorCacheMu sync.Mutex
	cursorCacheX  int
	cursorCacheY  int
	cursorCacheOK bool
	cursorCacheAt time.Time
)

// SetWaylandWindowKeepAbove applies compositor-level always-on-top ("keepAbove" / "pin")
// on Wayland compositors (KDE Plasma KWin 5/6, Hyprland, Sway) where GTK4 xdg_toplevel
// has no client-side keep-above request. Safe to call from any goroutine.
func SetWaylandWindowKeepAbove(windowTitle string, keepAbove bool) {
	if !UseFixedPanelCanvas() || windowTitle == "" {
		return
	}
	go func() {
		if setKWinKeepAbove(windowTitle, keepAbove) {
			return
		}
		if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
			if bin, err := exec.LookPath("hyprctl"); err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
				defer cancel()
				_ = exec.CommandContext(ctx, bin, "dispatch", "pin", "title:^"+regexpEscape(windowTitle)+"$").Run()
				return
			}
		}
		if os.Getenv("SWAYSOCK") != "" {
			if bin, err := exec.LookPath("swaymsg"); err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
				defer cancel()
				mode := "disable"
				if keepAbove {
					mode = "enable"
					_ = exec.CommandContext(ctx, bin, fmt.Sprintf(`[title=%q] floating enable`, windowTitle)).Run()
				}
				_ = exec.CommandContext(ctx, bin, fmt.Sprintf(`[title=%q] sticky %s`, windowTitle, mode)).Run()
			}
		}
	}()
}

// MoveWaylandWindow moves a mapped Wayland xdg_toplevel window to global screen coordinates (x, y)
// on KDE Plasma KWin 5/6, Hyprland, and Sway when gtk4-layer-shell is not active. Rapid updates
// (such as dragging the vertical offset slider in Settings) coalesce onto a single worker goroutine.
func MoveWaylandWindow(windowTitle string, x, y int) {
	if !UseFixedPanelCanvas() || windowTitle == "" {
		return
	}
	waylandMoveMu.Lock()
	waylandMoveTitle = windowTitle
	waylandMoveX = x
	waylandMoveY = y
	waylandMovePending = true
	if waylandMoveRunning {
		waylandMoveMu.Unlock()
		return
	}
	waylandMoveRunning = true
	waylandMoveMu.Unlock()

	go func() {
		for {
			waylandMoveMu.Lock()
			if !waylandMovePending {
				waylandMoveRunning = false
				waylandMoveMu.Unlock()
				return
			}
			title := waylandMoveTitle
			tx, ty := waylandMoveX, waylandMoveY
			waylandMovePending = false
			waylandMoveMu.Unlock()

			applyWaylandWindowMove(title, tx, ty)
		}
	}()
}

func applyWaylandWindowMove(windowTitle string, x, y int) {
	if moveKWinWindow(windowTitle, x, y) {
		return
	}
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
		if bin, err := exec.LookPath("hyprctl"); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 220*time.Millisecond)
			defer cancel()
			spec := fmt.Sprintf("exact %d %d,title:^%s$", x, y, regexpEscape(windowTitle))
			_ = exec.CommandContext(ctx, bin, "dispatch", "movewindowpixel", spec).Run()
			return
		}
	}
	if os.Getenv("SWAYSOCK") != "" {
		if bin, err := exec.LookPath("swaymsg"); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 220*time.Millisecond)
			defer cancel()
			cmd := fmt.Sprintf(`[title=%q] floating enable, move position %d px %d px`, windowTitle, x, y)
			_ = exec.CommandContext(ctx, bin, cmd).Run()
		}
	}
}

// QueryWaylandWindowPos reads the current global screen coordinates of a Wayland xdg_toplevel
// window after an interactive compositor move (gdkToplevelBeginMove).
func QueryWaylandWindowPos(windowTitle string) (int, int, bool) {
	if !UseFixedPanelCanvas() || windowTitle == "" {
		return 0, 0, false
	}
	if x, y, ok := queryKWinWindowPos(windowTitle); ok {
		return x, y, true
	}
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
		if bin, err := exec.LookPath("hyprctl"); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 220*time.Millisecond)
			defer cancel()
			out, err := exec.CommandContext(ctx, bin, "clients", "-j").Output()
			if err == nil {
				var clients []struct {
					PID   int    `json:"pid"`
					Title string `json:"title"`
					At    [2]int `json:"at"`
				}
				if json.Unmarshal(out, &clients) == nil {
					selfPID := os.Getpid()
					for _, cl := range clients {
						if (cl.PID == 0 || cl.PID == selfPID) && cl.Title == windowTitle {
							return cl.At[0], cl.At[1], true
						}
					}
				}
			}
		}
	}
	if os.Getenv("SWAYSOCK") != "" {
		if bin, err := exec.LookPath("swaymsg"); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 220*time.Millisecond)
			defer cancel()
			out, err := exec.CommandContext(ctx, bin, "-t", "get_tree").Output()
			if err == nil {
				var root swayTreeNode
				if json.Unmarshal(out, &root) == nil {
					if x, y, ok := findSwayWindowPos(&root, os.Getpid(), windowTitle); ok {
						return x, y, true
					}
				}
			}
		}
	}
	return 0, 0, false
}

// QueryWaylandCursorPos queries the global pointer position from the Wayland compositor
// (KDE Plasma KWin 5/6 or Hyprland), caching results briefly so rapid layout passes stay fast.
func QueryWaylandCursorPos() (int, int, bool) {
	if !UseFixedPanelCanvas() {
		return 0, 0, false
	}
	cursorCacheMu.Lock()
	if !cursorCacheAt.IsZero() && time.Since(cursorCacheAt) < 75*time.Millisecond {
		x, y, ok := cursorCacheX, cursorCacheY, cursorCacheOK
		cursorCacheMu.Unlock()
		return x, y, ok
	}
	cursorCacheMu.Unlock()

	x, y, ok := queryWaylandCursorPosUncached()

	cursorCacheMu.Lock()
	cursorCacheX, cursorCacheY, cursorCacheOK = x, y, ok
	cursorCacheAt = time.Now()
	cursorCacheMu.Unlock()
	return x, y, ok
}

func queryWaylandCursorPosUncached() (int, int, bool) {
	if x, y, ok := queryKWinCursorPos(); ok {
		return x, y, true
	}
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
		if bin, err := exec.LookPath("hyprctl"); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 180*time.Millisecond)
			defer cancel()
			out, err := exec.CommandContext(ctx, bin, "cursorpos").Output()
			if err == nil {
				parts := strings.Split(strings.TrimSpace(string(out)), ",")
				if len(parts) == 2 {
					px, errX := strconv.Atoi(strings.TrimSpace(parts[0]))
					py, errY := strconv.Atoi(strings.TrimSpace(parts[1]))
					if errX == nil && errY == nil {
						return px, py, true
					}
				}
			}
		}
	}
	return 0, 0, false
}

type swayTreeNode struct {
	PID           int            `json:"pid"`
	Name          string         `json:"name"`
	Rect          swayRect       `json:"rect"`
	Nodes         []swayTreeNode `json:"nodes"`
	FloatingNodes []swayTreeNode `json:"floating_nodes"`
}

type swayRect struct {
	X int `json:"x"`
	Y int `json:"y"`
}

func findSwayWindowPos(n *swayTreeNode, pid int, title string) (int, int, bool) {
	if n == nil {
		return 0, 0, false
	}
	if (n.PID == pid || (n.PID == 0 && len(n.Nodes) == 0 && len(n.FloatingNodes) == 0)) && n.Name == title {
		return n.Rect.X, n.Rect.Y, true
	}
	for i := range n.FloatingNodes {
		if x, y, ok := findSwayWindowPos(&n.FloatingNodes[i], pid, title); ok {
			return x, y, true
		}
	}
	for i := range n.Nodes {
		if x, y, ok := findSwayWindowPos(&n.Nodes[i], pid, title); ok {
			return x, y, true
		}
	}
	return 0, 0, false
}

type kwinScriptCallback struct {
	doneCh chan struct{}
	mu     sync.Mutex
	px, py int
	hasPt  bool
}

func (cb *kwinScriptCallback) Done() *dbus.Error {
	select {
	case cb.doneCh <- struct{}{}:
	default:
	}
	return nil
}

func (cb *kwinScriptCallback) ReportPoint(sx, sy string) *dbus.Error {
	x, errX := strconv.Atoi(strings.TrimSpace(sx))
	y, errY := strconv.Atoi(strings.TrimSpace(sy))
	if errX == nil && errY == nil {
		cb.mu.Lock()
		cb.px, cb.py, cb.hasPt = x, y, true
		cb.mu.Unlock()
	}
	select {
	case cb.doneCh <- struct{}{}:
	default:
	}
	return nil
}

const kwinKeepAboveJSTemplate = `(function () {
  var SERVICE = %q;
  var PATH = %q;
  var IFACE = %q;
  var SELF_PID = %d;
  var TARGET_TITLE = %q;
  var KEEP_ABOVE = %v;
  var list = workspace.stackingOrder;
  if (!list) {
    list = workspace.windowList ? workspace.windowList() : (workspace.clientList ? workspace.clientList() : []);
  }
  for (var i = list.length - 1; i >= 0; i--) {
    var w = list[i];
    if (!w || w.deleted) continue;
    if (typeof w.pid === "number" && w.pid > 0 && w.pid !== SELF_PID) continue;
    var cap = String(w.caption || "");
    if (cap === TARGET_TITLE || cap.indexOf(TARGET_TITLE) === 0) {
      try {
        w.keepAbove = KEEP_ABOVE;
      } catch (e) {}
      break;
    }
  }
  callDBus(SERVICE, PATH, IFACE, "Done");
})();
`

const kwinMoveWindowJSTemplate = `(function () {
  var SERVICE = %q;
  var PATH = %q;
  var IFACE = %q;
  var SELF_PID = %d;
  var TARGET_TITLE = %q;
  var TARGET_X = %d;
  var TARGET_Y = %d;
  var list = workspace.stackingOrder;
  if (!list) {
    list = workspace.windowList ? workspace.windowList() : (workspace.clientList ? workspace.clientList() : []);
  }
  for (var i = list.length - 1; i >= 0; i--) {
    var w = list[i];
    if (!w || w.deleted) continue;
    if (w.moveable === false || w.specialWindow === true) continue;
    if (typeof w.pid === "number" && w.pid > 0 && w.pid !== SELF_PID) continue;
    var cap = String(w.caption || "");
    if (cap === TARGET_TITLE) {
      try {
        var fg = w.frameGeometry || w.geometry;
        if (fg) {
          var rect = { x: TARGET_X, y: TARGET_Y, width: fg.width, height: fg.height };
          try {
            w.frameGeometry = rect;
          } catch (e1) {
            w.geometry = rect;
          }
        }
        w.keepAbove = true;
      } catch (e) {}
      break;
    }
  }
  callDBus(SERVICE, PATH, IFACE, "Done");
})();
`

const kwinQueryWindowPosJSTemplate = `(function () {
  var SERVICE = %q;
  var PATH = %q;
  var IFACE = %q;
  var SELF_PID = %d;
  var TARGET_TITLE = %q;
  var list = workspace.stackingOrder;
  if (!list) {
    list = workspace.windowList ? workspace.windowList() : (workspace.clientList ? workspace.clientList() : []);
  }
  for (var i = list.length - 1; i >= 0; i--) {
    var w = list[i];
    if (!w || w.deleted) continue;
    if (w.moveable === false || w.specialWindow === true) continue;
    if (typeof w.pid === "number" && w.pid > 0 && w.pid !== SELF_PID) continue;
    var cap = String(w.caption || "");
    if (cap === TARGET_TITLE) {
      var fg = w.frameGeometry || w.geometry;
      if (fg && typeof fg.x === "number" && typeof fg.y === "number") {
        callDBus(SERVICE, PATH, IFACE, "ReportPoint", String(Math.round(fg.x)), String(Math.round(fg.y)));
        return;
      }
      break;
    }
  }
  callDBus(SERVICE, PATH, IFACE, "Done");
})();
`

const kwinQueryCursorPosJSTemplate = `(function () {
  var SERVICE = %q;
  var PATH = %q;
  var IFACE = %q;
  var p = workspace.cursorPos;
  if (p && typeof p.x === "number" && typeof p.y === "number") {
    callDBus(SERVICE, PATH, IFACE, "ReportPoint", String(Math.round(p.x)), String(Math.round(p.y)));
    return;
  }
  callDBus(SERVICE, PATH, IFACE, "Done");
})();
`

func runKWinScript(tag string, buildJS func(service, path, iface string) string) (x, y int, hasPoint bool, ok bool) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return 0, 0, false, false
	}
	defer conn.Close()

	var hasOwner bool
	if err := conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.kde.KWin").Store(&hasOwner); err != nil || !hasOwner {
		return 0, 0, false, false
	}
	names := conn.Names()
	if len(names) == 0 || names[0] == "" {
		return 0, 0, false, false
	}

	seq := kwinScriptSeq.Add(1)
	cbPath := dbus.ObjectPath(fmt.Sprintf("/io/myl4uncher/KWinCb_%d", seq))
	const cbIface = "io.myl4uncher.KWinCallback"
	pluginName := fmt.Sprintf("myl4uncher_%s_%d_%d", tag, os.Getpid(), seq)

	cb := &kwinScriptCallback{doneCh: make(chan struct{}, 1)}
	if err := conn.Export(cb, cbPath, cbIface); err != nil {
		return 0, 0, false, false
	}
	defer func() { _ = conn.Export(nil, cbPath, cbIface) }()

	js := buildJS(names[0], string(cbPath), cbIface)
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	f, err := os.CreateTemp(dir, "myl4uncher-kwin-*.js")
	if err != nil {
		f, err = os.CreateTemp(os.TempDir(), "myl4uncher-kwin-*.js")
		if err != nil {
			return 0, 0, false, false
		}
	}
	scriptPath := f.Name()
	_, _ = f.WriteString(js)
	_ = f.Close()
	defer os.Remove(scriptPath)

	scriptingObj := conn.Object("org.kde.KWin", "/Scripting")
	var scriptID int32 = -1
	if err := scriptingObj.Call("org.kde.kwin.Scripting.loadScript", 0, scriptPath, pluginName).Store(&scriptID); err != nil || scriptID < 0 {
		return 0, 0, false, false
	}
	defer func() {
		var unloaded bool
		_ = scriptingObj.Call("org.kde.kwin.Scripting.unloadScript", 0, pluginName).Store(&unloaded)
	}()

	runCall := conn.Object("org.kde.KWin", dbus.ObjectPath(fmt.Sprintf("/Scripting/Script%d", scriptID))).Call("org.kde.kwin.Script.run", 0)
	if runCall.Err != nil {
		runCall = conn.Object("org.kde.KWin", dbus.ObjectPath(fmt.Sprintf("/%d", scriptID))).Call("org.kde.kwin.Script.run", 0)
		if runCall.Err != nil {
			return 0, 0, false, false
		}
	}

	select {
	case <-cb.doneCh:
	case <-time.After(220 * time.Millisecond):
	}
	cb.mu.Lock()
	px, py, got := cb.px, cb.py, cb.hasPt
	cb.mu.Unlock()
	return px, py, got, true
}

func setKWinKeepAbove(windowTitle string, keepAbove bool) bool {
	_, _, _, ok := runKWinScript("pin", func(service, path, iface string) string {
		return fmt.Sprintf(kwinKeepAboveJSTemplate, service, path, iface, os.Getpid(), windowTitle, keepAbove)
	})
	return ok
}

func moveKWinWindow(windowTitle string, x, y int) bool {
	_, _, _, ok := runKWinScript("move", func(service, path, iface string) string {
		return fmt.Sprintf(kwinMoveWindowJSTemplate, service, path, iface, os.Getpid(), windowTitle, x, y)
	})
	return ok
}

func queryKWinWindowPos(windowTitle string) (int, int, bool) {
	px, py, got, _ := runKWinScript("wpos", func(service, path, iface string) string {
		return fmt.Sprintf(kwinQueryWindowPosJSTemplate, service, path, iface, os.Getpid(), windowTitle)
	})
	return px, py, got
}

func queryKWinCursorPos() (int, int, bool) {
	px, py, got, _ := runKWinScript("cpos", func(service, path, iface string) string {
		return fmt.Sprintf(kwinQueryCursorPosJSTemplate, service, path, iface)
	})
	return px, py, got
}

func regexpEscape(s string) string {
	var out []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\\', '.', '+', '*', '?', '(', ')', '|', '[', ']', '{', '}', '^', '$':
			out = append(out, '\\', c)
		default:
			out = append(out, c)
		}
	}
	return string(out)
}
