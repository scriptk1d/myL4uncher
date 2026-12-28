//go:build linux && !android && (amd64 || arm64)

package platformfx

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"
)

var kwinKeepAboveSeq atomic.Uint64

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

type kwinKeepAboveAck struct {
	doneCh chan struct{}
}

func (a *kwinKeepAboveAck) Done() *dbus.Error {
	select {
	case a.doneCh <- struct{}{}:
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

func setKWinKeepAbove(windowTitle string, keepAbove bool) bool {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return false
	}
	defer conn.Close()

	var hasOwner bool
	if err := conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.kde.KWin").Store(&hasOwner); err != nil || !hasOwner {
		return false
	}
	names := conn.Names()
	if len(names) == 0 || names[0] == "" {
		return false
	}

	seq := kwinKeepAboveSeq.Add(1)
	cbPath := dbus.ObjectPath(fmt.Sprintf("/io/myl4uncher/KeepAboveCb_%d", seq))
	const cbIface = "io.myl4uncher.KeepAboveCallback"
	pluginName := fmt.Sprintf("myl4uncher_pin_%d_%d", os.Getpid(), seq)

	ack := &kwinKeepAboveAck{doneCh: make(chan struct{}, 1)}
	if err := conn.Export(ack, cbPath, cbIface); err != nil {
		return false
	}
	defer func() { _ = conn.Export(nil, cbPath, cbIface) }()

	js := fmt.Sprintf(kwinKeepAboveJSTemplate, names[0], string(cbPath), cbIface, os.Getpid(), windowTitle, keepAbove)
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	f, err := os.CreateTemp(dir, "myl4uncher-pin-*.js")
	if err != nil {
		f, err = os.CreateTemp(os.TempDir(), "myl4uncher-pin-*.js")
		if err != nil {
			return false
		}
	}
	scriptPath := f.Name()
	_, _ = f.WriteString(js)
	_ = f.Close()
	defer os.Remove(scriptPath)

	scriptingObj := conn.Object("org.kde.KWin", "/Scripting")
	var scriptID int32 = -1
	if err := scriptingObj.Call("org.kde.kwin.Scripting.loadScript", 0, scriptPath, pluginName).Store(&scriptID); err != nil || scriptID < 0 {
		return false
	}
	defer func() {
		var unloaded bool
		_ = scriptingObj.Call("org.kde.kwin.Scripting.unloadScript", 0, pluginName).Store(&unloaded)
	}()

	runCall := conn.Object("org.kde.KWin", dbus.ObjectPath(fmt.Sprintf("/Scripting/Script%d", scriptID))).Call("org.kde.kwin.Script.run", 0)
	if runCall.Err != nil {
		runCall = conn.Object("org.kde.KWin", dbus.ObjectPath(fmt.Sprintf("/%d", scriptID))).Call("org.kde.kwin.Script.run", 0)
		if runCall.Err != nil {
			return false
		}
	}

	select {
	case <-ack.doneCh:
	case <-time.After(250 * time.Millisecond):
	}
	return true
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
