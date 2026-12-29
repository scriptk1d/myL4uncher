//go:build linux && !android

package apps

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/scriptk1d/nothing/desktop"
)

var kwinCallbackSeq atomic.Uint64

func isWaylandSession() bool {
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		return true
	}
	return strings.EqualFold(os.Getenv("XDG_SESSION_TYPE"), "wayland")
}

func tryActivateExistingAppWindow(_ desktop.InstalledApp, spec AppMatchSpec) bool {
	collectMatchingLinuxPIDs(&spec)

	// 1. KDE Plasma 5 & Plasma 6 (KWin Wayland and KWin X11).
	if handled, activated := tryActivateKWin(spec); handled {
		return activated
	}

	// 2. Hyprland (Wayland).
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
		if handled, activated := tryActivateHyprland(spec); handled {
			return activated
		}
	}

	// 3. Sway / i3 IPC.
	if os.Getenv("SWAYSOCK") != "" {
		if handled, activated := tryActivateSwayOrI3("swaymsg", spec); handled {
			return activated
		}
	}
	if os.Getenv("I3SOCK") != "" {
		if handled, activated := tryActivateSwayOrI3("i3-msg", spec); handled {
			return activated
		}
	}

	// 4. Niri (Wayland).
	if os.Getenv("NIRI_SOCKET") != "" {
		if handled, activated := tryActivateNiri(spec); handled {
			return activated
		}
	}

	// 5. GNOME Shell Wayland (if Window Calls D-Bus extension is installed).
	if strings.Contains(strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP")), "gnome") {
		if handled, activated := tryActivateGNOMEWindowsExt(spec); handled {
			return activated
		}
	}

	// 6. Pure X11 EWMH window managers (Openbox, XFCE/Xfwm4, Cinnamon, MATE, Mutter-X11, Awesome, bspwm, etc.).
	if !isWaylandSession() && os.Getenv("DISPLAY") != "" {
		if handled, activated := tryActivateX11EWMH(spec); handled {
			return activated
		}
	}

	return false
}

func launchNewInstancePlatform(app desktop.InstalledApp) error {
	return desktop.Shell.LaunchApp(app)
}

// collectMatchingLinuxPIDs scans /proc for user-owned processes belonging to spec.
func collectMatchingLinuxPIDs(spec *AppMatchSpec) {
	populateLinuxPIDs("/proc", os.Getuid(), spec)
}

// populateLinuxPIDs scans procRoot for processes matching spec's executable paths or GIO_LAUNCHED_DESKTOP_FILE,
// and propagates direct wrapper matches down the child process tree for non-terminal applications.
func populateLinuxPIDs(procRoot string, myUID int, spec *AppMatchSpec) {
	if spec == nil {
		return
	}
	if spec.PIDs == nil {
		spec.PIDs = map[int]bool{}
	}
	if spec.DescendantPIDs == nil {
		spec.DescendantPIDs = map[int]bool{}
	}
	if len(spec.ExecPaths) == 0 && spec.DesktopFilePath == "" && spec.DesktopFileBase == "" {
		return
	}

	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return
	}

	children := make(map[int][]int, 64)

	for _, ent := range entries {
		name := ent.Name()
		if len(name) == 0 || name[0] < '0' || name[0] > '9' {
			continue
		}
		pid, err := strconv.Atoi(name)
		if err != nil || pid <= 0 || pid == spec.SelfPID {
			continue
		}
		pidDir := filepath.Join(procRoot, name)
		if myUID >= 0 {
			info, err := os.Stat(pidDir)
			if err != nil {
				continue
			}
			if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) != myUID {
				continue
			}
		}

		if ppid := readProcPPID(filepath.Join(pidDir, "stat")); ppid > 0 {
			children[ppid] = append(children[ppid], pid)
		}

		matchedDirect := false

		if len(spec.ExecPaths) > 0 {
			if exeLink, err := os.Readlink(filepath.Join(pidDir, "exe")); err == nil && exeLink != "" {
				exeLink = strings.TrimSuffix(exeLink, " (deleted)")
				for _, ep := range spec.ExecPaths {
					if pathsEqualFold(exeLink, ep) {
						spec.PIDs[pid] = true
						matchedDirect = true
						break
					}
				}
			}
			if !matchedDirect {
				if cmdArgs := readProcNulFile(filepath.Join(pidDir, "cmdline"), 8192); len(cmdArgs) > 0 {
					limit := len(cmdArgs)
					if limit > 4 {
						limit = 4
					}
					for idx := 0; idx < limit && !matchedDirect; idx++ {
						arg := strings.TrimSpace(cmdArgs[idx])
						if arg == "" || strings.HasPrefix(arg, "-") {
							continue
						}
						for _, ep := range spec.ExecPaths {
							if pathsEqualFold(arg, ep) {
								spec.PIDs[pid] = true
								matchedDirect = true
								break
							}
						}
					}
				}
			}
		}

		if !matchedDirect && (spec.DesktopFilePath != "" || spec.DesktopFileBase != "") {
			gioFile, gioPID := readProcGIODesktopEnv(filepath.Join(pidDir, "environ"))
			if gioFile != "" {
				fileMatch := (spec.DesktopFilePath != "" && pathsEqualFold(gioFile, spec.DesktopFilePath)) ||
					(spec.DesktopFileBase != "" && strings.EqualFold(filepath.Base(gioFile), spec.DesktopFileBase))
				if fileMatch {
					if gioPID == 0 || gioPID == pid {
						spec.PIDs[pid] = true
					} else if !spec.IsTerminalEmulator {
						spec.DescendantPIDs[pid] = true
					}
				}
			}
		}
	}

	if spec.IsTerminalEmulator || len(spec.PIDs) == 0 {
		return
	}

	type queueItem struct {
		pid   int
		depth int
	}
	var queue []queueItem
	for seedPID := range spec.PIDs {
		queue = append(queue, queueItem{pid: seedPID, depth: 0})
	}
	visited := make(map[int]bool, len(spec.PIDs))
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur.depth >= 6 {
			continue
		}
		for _, childPID := range children[cur.pid] {
			if childPID == spec.SelfPID || spec.PIDs[childPID] || visited[childPID] {
				continue
			}
			visited[childPID] = true
			spec.DescendantPIDs[childPID] = true
			queue = append(queue, queueItem{pid: childPID, depth: cur.depth + 1})
		}
	}
}

func readProcPPID(statPath string) int {
	data, err := os.ReadFile(statPath)
	if err != nil {
		return 0
	}
	rp := bytes.LastIndexByte(data, ')')
	if rp < 0 || rp+2 >= len(data) {
		return 0
	}
	fields := strings.Fields(string(data[rp+1:]))
	if len(fields) < 2 {
		return 0
	}
	ppid, err := strconv.Atoi(fields[1])
	if err != nil || ppid <= 0 {
		return 0
	}
	return ppid
}

func readProcNulFile(path string, maxBytes int64) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	buf, err := io.ReadAll(io.LimitReader(f, maxBytes))
	if err != nil || len(buf) == 0 {
		return nil
	}
	rawParts := bytes.Split(buf, []byte{0})
	out := make([]string, 0, len(rawParts))
	for _, p := range rawParts {
		if len(p) > 0 {
			out = append(out, string(p))
		}
	}
	return out
}

func readProcGIODesktopEnv(environPath string) (desktopFile string, gioPID int) {
	f, err := os.Open(environPath)
	if err != nil {
		return "", 0
	}
	defer f.Close()

	buf, err := io.ReadAll(io.LimitReader(f, 65536))
	if err != nil || len(buf) == 0 {
		return "", 0
	}
	const keyFile = "GIO_LAUNCHED_DESKTOP_FILE="
	const keyPID = "GIO_LAUNCHED_DESKTOP_FILE_PID="
	if !bytes.Contains(buf, []byte(keyFile)) {
		return "", 0
	}
	for _, entry := range bytes.Split(buf, []byte{0}) {
		s := string(entry)
		if strings.HasPrefix(s, keyFile) {
			desktopFile = strings.TrimSpace(s[len(keyFile):])
		} else if strings.HasPrefix(s, keyPID) {
			gioPID, _ = strconv.Atoi(strings.TrimSpace(s[len(keyPID):]))
		}
	}
	return desktopFile, gioPID
}

// kwinWireWindow mirrors the JSON payload serialized by the ephemeral KWin script.
type kwinWireWindow struct {
	ID  string `json:"id"`
	PID int    `json:"pid"`
	DF  string `json:"df"`
	RC  string `json:"rc"`
	RN  string `json:"rn"`
	Cap string `json:"cap"`
	Min bool   `json:"min"`
	Sec bool   `json:"sec"`
}

type kwinDBusReceiver struct {
	spec   AppMatchSpec
	doneCh chan bool
}

func (r *kwinDBusReceiver) SelectWindow(rawJSON string) (string, *dbus.Error) {
	var wire []kwinWireWindow
	if err := json.Unmarshal([]byte(rawJSON), &wire); err != nil {
		select {
		case r.doneCh <- false:
		default:
		}
		return "", nil
	}
	cands := make([]WindowCandidate, 0, len(wire))
	for _, w := range wire {
		cands = append(cands, WindowCandidate{
			ID:              w.ID,
			PID:             w.PID,
			DesktopFileName: w.DF,
			ResourceClass:   w.RC,
			ResourceName:    w.RN,
			Title:           w.Cap,
			Minimized:       w.Min,
			Secondary:       w.Sec,
		})
	}
	best, ok := SelectBestWindowCandidate(r.spec, cands)
	if !ok || best.ID == "" {
		select {
		case r.doneCh <- false:
		default:
		}
		return "", nil
	}
	return best.ID, nil
}

func (r *kwinDBusReceiver) Activated(winID string) *dbus.Error {
	select {
	case r.doneCh <- (winID != ""):
	default:
	}
	return nil
}

const kwinScriptTemplate = `(function () {
  var SERVICE = %q;
  var PATH = %q;
  var IFACE = %q;
  var list = workspace.stackingOrder;
  if (!list) {
    list = workspace.windowList ? workspace.windowList() : (workspace.clientList ? workspace.clientList() : []);
  }
  var wins = [];
  var byId = {};
  for (var i = list.length - 1; i >= 0; i--) {
    var w = list[i];
    if (!w || w.deleted) continue;
    if (w.desktopWindow || w.dock || w.splash || w.toolbar || w.menu ||
        w.dropdownMenu || w.popupMenu || w.tooltip || w.notification ||
        w.criticalNotification || w.appletPopup || w.onScreenDisplay || w.dndIcon) {
      continue;
    }
    if (w.popupWindow && !w.normalWindow && !w.dialog) {
      continue;
    }
    var id = String(w.internalId);
    byId[id] = w;
    wins.push({
      id: id,
      pid: (typeof w.pid === "number") ? w.pid : 0,
      df: String(w.desktopFileName || ""),
      rc: String(w.resourceClass || ""),
      rn: String(w.resourceName || ""),
      cap: String(w.caption || ""),
      min: !!w.minimized,
      sec: !!(w.dialog || w.utility || w.transient || w.skipTaskbar || w.skipSwitcher)
    });
  }
  callDBus(SERVICE, PATH, IFACE, "SelectWindow", JSON.stringify(wins), function (targetId) {
    if (!targetId) {
      callDBus(SERVICE, PATH, IFACE, "Activated", "");
      return;
    }
    var t = byId[String(targetId)];
    if (!t || t.deleted) {
      callDBus(SERVICE, PATH, IFACE, "Activated", "");
      return;
    }
    try {
      if (t.minimized) {
        t.minimized = false;
      }
      if (t.shaded) {
        t.shaded = false;
      }
      if (t.activities && t.activities.length > 0 && workspace.currentActivity) {
        var onAct = false;
        for (var a = 0; a < t.activities.length; a++) {
          if (t.activities[a] === workspace.currentActivity) {
            onAct = true;
            break;
          }
        }
        if (!onAct) {
          workspace.currentActivity = t.activities[0];
        }
      }
      if (!t.onAllDesktops) {
        if (t.desktops && t.desktops.length > 0 && workspace.currentDesktop) {
          var onCur = false;
          for (var d = 0; d < t.desktops.length; d++) {
            if (t.desktops[d] === workspace.currentDesktop) {
              onCur = true;
              break;
            }
          }
          if (!onCur) {
            workspace.currentDesktop = t.desktops[0];
          }
        } else if (typeof t.desktop === "number" && t.desktop > 0 && workspace.currentDesktop !== t.desktop) {
          workspace.currentDesktop = t.desktop;
        }
      }
      if ("activeWindow" in workspace) {
        workspace.activeWindow = t;
      } else {
        workspace.activeClient = t;
      }
      if (workspace.raiseWindow) {
        workspace.raiseWindow(t);
      }
    } catch (err) {}
    callDBus(SERVICE, PATH, IFACE, "Activated", String(targetId));
  });
})();
`

// tryActivateKWin queries and focuses an open window via KDE Plasma KWin's D-Bus Scripting API.
func tryActivateKWin(spec AppMatchSpec) (handled, activated bool) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return false, false
	}
	defer conn.Close()

	var hasOwner bool
	if err := conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.kde.KWin").Store(&hasOwner); err != nil || !hasOwner {
		return false, false
	}

	names := conn.Names()
	if len(names) == 0 || names[0] == "" {
		return false, false
	}
	selfService := names[0]

	seq := kwinCallbackSeq.Add(1)
	cbPath := dbus.ObjectPath(fmt.Sprintf("/io/myl4uncher/KWinCb_%d", seq))
	const cbIface = "io.myl4uncher.KWinCallback"
	pluginName := fmt.Sprintf("myl4uncher_act_%d_%d", os.Getpid(), seq)

	recv := &kwinDBusReceiver{
		spec:   spec,
		doneCh: make(chan bool, 2),
	}
	if err := conn.Export(recv, cbPath, cbIface); err != nil {
		return false, false
	}
	defer func() {
		_ = conn.Export(nil, cbPath, cbIface)
	}()

	scriptPath, err := writeTempKWinScript(fmt.Sprintf(kwinScriptTemplate, selfService, string(cbPath), cbIface))
	if err != nil {
		return false, false
	}
	defer func() {
		_ = os.Remove(scriptPath)
	}()

	scriptingObj := conn.Object("org.kde.KWin", "/Scripting")
	var scriptID int32 = -1
	if err := scriptingObj.Call("org.kde.kwin.Scripting.loadScript", 0, scriptPath, pluginName).Store(&scriptID); err != nil || scriptID < 0 {
		return false, false
	}
	defer func() {
		var unloaded bool
		_ = scriptingObj.Call("org.kde.kwin.Scripting.unloadScript", 0, pluginName).Store(&unloaded)
	}()

	// Plasma 6 exposes /Scripting/Script<id>, whereas Plasma 5 exposes /<id>.
	scriptPath6 := dbus.ObjectPath(fmt.Sprintf("/Scripting/Script%d", scriptID))
	runCall := conn.Object("org.kde.KWin", scriptPath6).Call("org.kde.kwin.Script.run", 0)
	if runCall.Err != nil {
		scriptPath5 := dbus.ObjectPath(fmt.Sprintf("/%d", scriptID))
		runCall = conn.Object("org.kde.KWin", scriptPath5).Call("org.kde.kwin.Script.run", 0)
		if runCall.Err != nil {
			return false, false
		}
	}

	select {
	case ok := <-recv.doneCh:
		return true, ok
	case <-time.After(350 * time.Millisecond):
		return true, false
	}
}

func writeTempKWinScript(js string) (string, error) {
	dirs := []string{os.Getenv("XDG_RUNTIME_DIR"), os.TempDir()}
	var lastErr error
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		f, err := os.CreateTemp(dir, "myl4uncher-kwin-*.js")
		if err != nil {
			lastErr = err
			continue
		}
		name := f.Name()
		if _, err := f.WriteString(js); err != nil {
			_ = f.Close()
			_ = os.Remove(name)
			lastErr = err
			continue
		}
		if err := f.Close(); err != nil {
			_ = os.Remove(name)
			lastErr = err
			continue
		}
		return name, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no writable temp dir")
	}
	return "", lastErr
}

// Hyprland IPC via hyprctl.
type hyprClient struct {
	Address        string `json:"address"`
	Mapped         bool   `json:"mapped"`
	Hidden         bool   `json:"hidden"`
	Class          string `json:"class"`
	InitialClass   string `json:"initialClass"`
	Title          string `json:"title"`
	PID            int    `json:"pid"`
	FocusHistoryID int    `json:"focusHistoryID"`
}

func tryActivateHyprland(spec AppMatchSpec) (handled, activated bool) {
	hyprctl, err := exec.LookPath("hyprctl")
	if err != nil {
		return false, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	out, err := exec.CommandContext(ctx, hyprctl, "clients", "-j").Output()
	if err != nil {
		return false, false
	}
	var clients []hyprClient
	if err := json.Unmarshal(out, &clients); err != nil {
		return false, false
	}

	// Sort by FocusHistoryID ascending (0 = most recently focused in Hyprland).
	for i := 1; i < len(clients); i++ {
		for j := i; j > 0 && clients[j].FocusHistoryID < clients[j-1].FocusHistoryID; j-- {
			clients[j], clients[j-1] = clients[j-1], clients[j]
		}
	}

	cands := make([]WindowCandidate, 0, len(clients))
	for _, c := range clients {
		if !c.Mapped || c.Address == "" {
			continue
		}
		cands = append(cands, WindowCandidate{
			ID:              c.Address,
			PID:             c.PID,
			DesktopFileName: c.Class,
			ResourceClass:   c.Class,
			ResourceName:    c.InitialClass,
			Title:           c.Title,
			Minimized:       c.Hidden,
		})
	}
	best, ok := SelectBestWindowCandidate(spec, cands)
	if !ok {
		return true, false
	}
	actCtx, actCancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer actCancel()
	if err := exec.CommandContext(actCtx, hyprctl, "dispatch", "focuswindow", "address:"+best.ID).Run(); err != nil {
		return true, false
	}
	return true, true
}

// Sway and i3 IPC via swaymsg / i3-msg.
type swayTreeNode struct {
	ID               int64          `json:"id"`
	Name             string         `json:"name"`
	Type             string         `json:"type"`
	PID              int            `json:"pid"`
	AppID            string         `json:"app_id"`
	Focused          bool           `json:"focused"`
	Window           int64          `json:"window"`
	WindowProperties swayWinProps   `json:"window_properties"`
	Nodes            []swayTreeNode `json:"nodes"`
	FloatingNodes    []swayTreeNode `json:"floating_nodes"`
}

type swayWinProps struct {
	Class    string `json:"class"`
	Instance string `json:"instance"`
	Title    string `json:"title"`
}

func collectSwayCandidates(node swayTreeNode, scratchpad bool, focused *[]WindowCandidate, rest *[]WindowCandidate) {
	isScratch := scratchpad || node.Name == "__i3_scratch"
	isLeaf := len(node.Nodes) == 0 && len(node.FloatingNodes) == 0
	if isLeaf && node.ID > 0 && (node.PID > 0 || node.AppID != "" || node.WindowProperties.Class != "" || node.Window > 0) {
		title := node.Name
		if title == "" {
			title = node.WindowProperties.Title
		}
		df := node.AppID
		rc := node.WindowProperties.Class
		if rc == "" {
			rc = node.AppID
		}
		cand := WindowCandidate{
			ID:              strconv.FormatInt(node.ID, 10),
			PID:             node.PID,
			DesktopFileName: df,
			ResourceClass:   rc,
			ResourceName:    node.WindowProperties.Instance,
			Title:           title,
			Minimized:       isScratch,
		}
		if node.Focused {
			*focused = append(*focused, cand)
		} else {
			*rest = append(*rest, cand)
		}
	}
	for _, child := range node.FloatingNodes {
		collectSwayCandidates(child, isScratch, focused, rest)
	}
	for _, child := range node.Nodes {
		collectSwayCandidates(child, isScratch, focused, rest)
	}
}

func tryActivateSwayOrI3(toolName string, spec AppMatchSpec) (handled, activated bool) {
	bin, err := exec.LookPath(toolName)
	if err != nil {
		return false, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	out, err := exec.CommandContext(ctx, bin, "-t", "get_tree").Output()
	if err != nil {
		return false, false
	}
	var root swayTreeNode
	if err := json.Unmarshal(out, &root); err != nil {
		return false, false
	}
	var focused, rest []WindowCandidate
	collectSwayCandidates(root, false, &focused, &rest)
	cands := append(focused, rest...)

	best, ok := SelectBestWindowCandidate(spec, cands)
	if !ok {
		return true, false
	}
	actCtx, actCancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer actCancel()
	if err := exec.CommandContext(actCtx, bin, fmt.Sprintf("[con_id=%s] focus", best.ID)).Run(); err != nil {
		return true, false
	}
	return true, true
}

// Niri Wayland compositor via `niri msg`.
type niriWindow struct {
	ID        uint64 `json:"id"`
	Title     string `json:"title"`
	AppID     string `json:"app_id"`
	PID       int    `json:"pid"`
	IsFocused bool   `json:"is_focused"`
}

func tryActivateNiri(spec AppMatchSpec) (handled, activated bool) {
	niriBin, err := exec.LookPath("niri")
	if err != nil {
		return false, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	out, err := exec.CommandContext(ctx, niriBin, "msg", "-j", "windows").Output()
	if err != nil {
		return false, false
	}
	var wins []niriWindow
	if err := json.Unmarshal(out, &wins); err != nil {
		return false, false
	}
	var focused, rest []WindowCandidate
	for _, w := range wins {
		cand := WindowCandidate{
			ID:              strconv.FormatUint(w.ID, 10),
			PID:             w.PID,
			DesktopFileName: w.AppID,
			ResourceClass:   w.AppID,
			Title:           w.Title,
		}
		if w.IsFocused {
			focused = append(focused, cand)
		} else {
			rest = append(rest, cand)
		}
	}
	best, ok := SelectBestWindowCandidate(spec, append(focused, rest...))
	if !ok {
		return true, false
	}
	actCtx, actCancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer actCancel()
	if err := exec.CommandContext(actCtx, niriBin, "msg", "action", "focus-window", "--id", best.ID).Run(); err != nil {
		return true, false
	}
	return true, true
}

// GNOME Shell Window Calls D-Bus extension (`org.gnome.Shell.Extensions.Windows`).
type gnomeExtWindow struct {
	ID              uint32 `json:"id"`
	WMClass         string `json:"wm_class"`
	WMClassInstance string `json:"wm_class_instance"`
	PID             int    `json:"pid"`
	Title           string `json:"title"`
	Focus           bool   `json:"focus"`
}

func tryActivateGNOMEWindowsExt(spec AppMatchSpec) (handled, activated bool) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return false, false
	}
	defer conn.Close()

	obj := conn.Object("org.gnome.Shell", "/org/gnome/Shell/Extensions/Windows")
	var raw string
	if err := obj.Call("org.gnome.Shell.Extensions.Windows.List", 0).Store(&raw); err != nil || raw == "" {
		return false, false
	}
	var wins []gnomeExtWindow
	if err := json.Unmarshal([]byte(raw), &wins); err != nil {
		return false, false
	}
	var focused, rest []WindowCandidate
	for _, w := range wins {
		if w.ID == 0 {
			continue
		}
		cand := WindowCandidate{
			ID:              strconv.FormatUint(uint64(w.ID), 10),
			PID:             w.PID,
			DesktopFileName: w.WMClass,
			ResourceClass:   w.WMClass,
			ResourceName:    w.WMClassInstance,
			Title:           w.Title,
		}
		if w.Focus {
			focused = append(focused, cand)
		} else {
			rest = append(rest, cand)
		}
	}
	best, ok := SelectBestWindowCandidate(spec, append(focused, rest...))
	if !ok {
		return true, false
	}
	id64, err := strconv.ParseUint(best.ID, 10, 32)
	if err != nil {
		return true, false
	}
	if call := obj.Call("org.gnome.Shell.Extensions.Windows.Activate", 0, uint32(id64)); call.Err != nil {
		return true, false
	}
	return true, true
}

// Pure-Go X11 EWMH client for X11 desktop sessions (CGO_ENABLED=0).

type x11Conn struct {
	conn net.Conn
	root uint32
}

func pad4(n int) int {
	return (n + 3) & ^3
}

func parseX11Display(display string) (socketPath, displayNum string, screenIdx int, ok bool) {
	d := strings.TrimSpace(display)
	if d == "" {
		return "", "", 0, false
	}
	colon := strings.LastIndexByte(d, ':')
	if colon < 0 {
		return "", "", 0, false
	}
	host := d[:colon]
	// Handle systemd/launchd socket paths or local unix:/:N syntax.
	if host != "" && host != "unix" && host != "localhost" {
		if filepath.IsAbs(host) && fileExists(host) {
			return host, "0", 0, true
		}
		return "", "", 0, false
	}
	rest := d[colon+1:]
	dispStr := rest
	if dot := strings.IndexByte(rest, '.'); dot >= 0 {
		dispStr = rest[:dot]
		if s, err := strconv.Atoi(rest[dot+1:]); err == nil && s >= 0 {
			screenIdx = s
		}
	}
	if _, err := strconv.Atoi(dispStr); err != nil {
		return "", "", 0, false
	}
	return filepath.Join("/tmp/.X11-unix", "X"+dispStr), dispStr, screenIdx, true
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func readXAuthorityCookie(displayNum string) (authName, authData []byte) {
	authPath := os.Getenv("XAUTHORITY")
	if authPath == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			authPath = filepath.Join(home, ".Xauthority")
		}
	}
	if authPath == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(authPath)
	if err != nil || len(raw) == 0 {
		return nil, nil
	}

	readField := func(b []byte, pos int) ([]byte, int, bool) {
		if pos+2 > len(b) {
			return nil, pos, false
		}
		n := int(binary.BigEndian.Uint16(b[pos : pos+2]))
		pos += 2
		if pos+n > len(b) {
			return nil, pos, false
		}
		return b[pos : pos+n], pos + n, true
	}

	var fallbackName, fallbackData []byte
	pos := 0
	for pos+2 <= len(raw) {
		family := binary.BigEndian.Uint16(raw[pos : pos+2])
		pos += 2
		var ok bool
		_, pos, ok = readField(raw, pos) // address
		if !ok {
			break
		}
		var num, name, data []byte
		num, pos, ok = readField(raw, pos)
		if !ok {
			break
		}
		name, pos, ok = readField(raw, pos)
		if !ok {
			break
		}
		data, pos, ok = readField(raw, pos)
		if !ok {
			break
		}
		if string(name) != "MIT-MAGIC-COOKIE-1" {
			continue
		}
		if len(num) > 0 && string(num) != displayNum {
			continue
		}
		// FamilyLocal (256) or FamilyWild (65535) with exact display match gets immediate priority.
		if (family == 256 || family == 65535) && string(num) == displayNum {
			return append([]byte(nil), name...), append([]byte(nil), data...)
		}
		if fallbackName == nil {
			fallbackName = append([]byte(nil), name...)
			fallbackData = append([]byte(nil), data...)
		}
	}
	return fallbackName, fallbackData
}

func dialX11(display string) (*x11Conn, error) {
	sockPath, dispNum, screenIdx, ok := parseX11Display(display)
	if !ok {
		return nil, errors.New("non-local X11 display")
	}
	c, err := net.DialTimeout("unix", sockPath, 200*time.Millisecond)
	if err != nil {
		return nil, err
	}
	_ = c.SetDeadline(time.Now().Add(400 * time.Millisecond))

	authName, authData := readXAuthorityCookie(dispNum)
	namePad := pad4(len(authName))
	dataPad := pad4(len(authData))
	setupReq := make([]byte, 12+namePad+dataPad)
	setupReq[0] = 'l'
	binary.LittleEndian.PutUint16(setupReq[2:4], 11)
	binary.LittleEndian.PutUint16(setupReq[4:6], 0)
	binary.LittleEndian.PutUint16(setupReq[6:8], uint16(len(authName)))
	binary.LittleEndian.PutUint16(setupReq[8:10], uint16(len(authData)))
	copy(setupReq[12:], authName)
	copy(setupReq[12+namePad:], authData)

	if _, err := c.Write(setupReq); err != nil {
		_ = c.Close()
		return nil, err
	}

	hdr := make([]byte, 8)
	if _, err := io.ReadFull(c, hdr); err != nil {
		_ = c.Close()
		return nil, err
	}
	extraLen := int(binary.LittleEndian.Uint16(hdr[6:8])) * 4
	body := make([]byte, extraLen)
	if extraLen > 0 {
		if _, err := io.ReadFull(c, body); err != nil {
			_ = c.Close()
			return nil, err
		}
	}
	if hdr[0] != 1 || len(body) < 32 {
		_ = c.Close()
		return nil, errors.New("X11 setup rejected")
	}

	vendorLen := int(binary.LittleEndian.Uint16(body[16:18]))
	numScreens := int(body[20])
	numFormats := int(body[21])
	if numScreens == 0 {
		_ = c.Close()
		return nil, errors.New("X11 setup has zero screens")
	}
	if screenIdx >= numScreens {
		screenIdx = 0
	}

	pos := 32 + pad4(vendorLen) + 8*numFormats
	var rootWin uint32
	for s := 0; s <= screenIdx; s++ {
		if pos+40 > len(body) {
			_ = c.Close()
			return nil, errors.New("truncated X11 screen header")
		}
		rootWin = binary.LittleEndian.Uint32(body[pos : pos+4])
		numDepths := int(body[pos+39])
		pos += 40
		if s < screenIdx {
			for d := 0; d < numDepths; d++ {
				if pos+8 > len(body) {
					_ = c.Close()
					return nil, errors.New("truncated X11 depth header")
				}
				numVisuals := int(binary.LittleEndian.Uint16(body[pos+2 : pos+4]))
				pos += 8 + 24*numVisuals
			}
		}
	}

	return &x11Conn{conn: c, root: rootWin}, nil
}

func (x *x11Conn) Close() {
	if x != nil && x.conn != nil {
		_ = x.conn.Close()
	}
}

func (x *x11Conn) readReply() ([]byte, error) {
	pkt := make([]byte, 32)
	for {
		if _, err := io.ReadFull(x.conn, pkt); err != nil {
			return nil, err
		}
		switch pkt[0] {
		case 0:
			return nil, fmt.Errorf("x11 error code %d", pkt[1])
		case 1:
			extraWords := binary.LittleEndian.Uint32(pkt[4:8])
			if extraWords > 1<<20 {
				return nil, errors.New("x11 reply too large")
			}
			extraBytes := int(extraWords) * 4
			full := make([]byte, 32+extraBytes)
			copy(full[:32], pkt)
			if extraBytes > 0 {
				if _, err := io.ReadFull(x.conn, full[32:]); err != nil {
					return nil, err
				}
			}
			return full, nil
		default:
			// Ignore asynchronous X11 events while waiting for synchronous reply.
		}
	}
}

func (x *x11Conn) internAtom(name string, onlyIfExists bool) (uint32, error) {
	nb := []byte(name)
	padded := pad4(len(nb))
	req := make([]byte, 8+padded)
	req[0] = 16 // InternAtom
	if onlyIfExists {
		req[1] = 1
	}
	binary.LittleEndian.PutUint16(req[2:4], uint16((8+padded)/4))
	binary.LittleEndian.PutUint16(req[4:6], uint16(len(nb)))
	copy(req[8:], nb)
	if _, err := x.conn.Write(req); err != nil {
		return 0, err
	}
	rep, err := x.readReply()
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(rep[8:12]), nil
}

func (x *x11Conn) getProperty(win, prop uint32) (format byte, data []byte, err error) {
	if prop == 0 {
		return 0, nil, nil
	}
	req := make([]byte, 24)
	req[0] = 20 // GetProperty
	req[1] = 0  // delete = false
	binary.LittleEndian.PutUint16(req[2:4], 6)
	binary.LittleEndian.PutUint32(req[4:8], win)
	binary.LittleEndian.PutUint32(req[8:12], prop)
	binary.LittleEndian.PutUint32(req[12:16], 0)     // AnyPropertyType
	binary.LittleEndian.PutUint32(req[16:20], 0)     // offset = 0
	binary.LittleEndian.PutUint32(req[20:24], 16384) // max 64 KiB
	if _, err := x.conn.Write(req); err != nil {
		return 0, nil, err
	}
	rep, err := x.readReply()
	if err != nil {
		return 0, nil, err
	}
	format = rep[1]
	if format != 8 && format != 16 && format != 32 {
		return 0, nil, nil
	}
	nItems := int(binary.LittleEndian.Uint32(rep[16:20]))
	byteLen := nItems * (int(format) / 8)
	if 32+byteLen > len(rep) {
		byteLen = len(rep) - 32
	}
	if byteLen <= 0 {
		return format, nil, nil
	}
	return format, rep[32 : 32+byteLen], nil
}

func (x *x11Conn) getPropUint32s(win, prop uint32) []uint32 {
	format, data, err := x.getProperty(win, prop)
	if err != nil || format != 32 || len(data) < 4 {
		return nil
	}
	n := len(data) / 4
	out := make([]uint32, n)
	for i := 0; i < n; i++ {
		out[i] = binary.LittleEndian.Uint32(data[i*4 : (i+1)*4])
	}
	return out
}

func (x *x11Conn) getPropString(win, prop uint32) string {
	format, data, err := x.getProperty(win, prop)
	if err != nil || format != 8 || len(data) == 0 {
		return ""
	}
	if nul := bytes.IndexByte(data, 0); nul >= 0 {
		data = data[:nul]
	}
	return string(data)
}

func (x *x11Conn) mapWindow(win uint32) error {
	req := make([]byte, 8)
	req[0] = 8 // MapWindow
	binary.LittleEndian.PutUint16(req[2:4], 2)
	binary.LittleEndian.PutUint32(req[4:8], win)
	_, err := x.conn.Write(req)
	return err
}

func (x *x11Conn) sendRootClientMessage(targetWin, msgType uint32, d0, d1, d2 uint32) error {
	req := make([]byte, 44)
	req[0] = 25 // SendEvent
	req[1] = 0  // propagate = false
	binary.LittleEndian.PutUint16(req[2:4], 11)
	binary.LittleEndian.PutUint32(req[4:8], x.root)
	// SubstructureRedirectMask (1<<20) | SubstructureNotifyMask (1<<19) = 0x00180000.
	binary.LittleEndian.PutUint32(req[8:12], 0x00180000)

	ev := req[12:44]
	ev[0] = 33 // ClientMessage
	ev[1] = 32 // format = 32
	binary.LittleEndian.PutUint32(ev[4:8], targetWin)
	binary.LittleEndian.PutUint32(ev[8:12], msgType)
	binary.LittleEndian.PutUint32(ev[12:16], d0)
	binary.LittleEndian.PutUint32(ev[16:20], d1)
	binary.LittleEndian.PutUint32(ev[20:24], d2)

	_, err := x.conn.Write(req)
	return err
}

func (x *x11Conn) syncRoundTrip() {
	req := []byte{43, 0, 1, 0} // GetInputFocus
	if _, err := x.conn.Write(req); err == nil {
		_, _ = x.readReply()
	}
}

func tryActivateX11EWMH(spec AppMatchSpec) (handled, activated bool) {
	display := os.Getenv("DISPLAY")
	if display == "" {
		return false, false
	}
	xc, err := dialX11(display)
	if err != nil {
		return tryActivateXdotoolFallback(spec)
	}
	defer xc.Close()

	atomStacking, _ := xc.internAtom("_NET_CLIENT_LIST_STACKING", true)
	atomList, _ := xc.internAtom("_NET_CLIENT_LIST", true)
	atomActive, _ := xc.internAtom("_NET_ACTIVE_WINDOW", false)
	atomCurDesk, _ := xc.internAtom("_NET_CURRENT_DESKTOP", true)
	atomWinDesk, _ := xc.internAtom("_NET_WM_DESKTOP", true)
	atomPID, _ := xc.internAtom("_NET_WM_PID", true)
	atomWMClass, _ := xc.internAtom("WM_CLASS", true)
	atomGtkAppID, _ := xc.internAtom("_GTK_APPLICATION_ID", true)
	atomNetName, _ := xc.internAtom("_NET_WM_NAME", true)
	atomWMName, _ := xc.internAtom("WM_NAME", true)
	atomWinType, _ := xc.internAtom("_NET_WM_WINDOW_TYPE", true)
	atomWMState, _ := xc.internAtom("_NET_WM_STATE", true)

	if atomActive == 0 {
		return false, false
	}

	skipTypes := map[uint32]bool{}
	for _, n := range []string{
		"_NET_WM_WINDOW_TYPE_DESKTOP",
		"_NET_WM_WINDOW_TYPE_DOCK",
		"_NET_WM_WINDOW_TYPE_SPLASH",
		"_NET_WM_WINDOW_TYPE_TOOLBAR",
		"_NET_WM_WINDOW_TYPE_MENU",
		"_NET_WM_WINDOW_TYPE_DROPDOWN_MENU",
		"_NET_WM_WINDOW_TYPE_POPUP_MENU",
		"_NET_WM_WINDOW_TYPE_TOOLTIP",
		"_NET_WM_WINDOW_TYPE_NOTIFICATION",
		"_NET_WM_WINDOW_TYPE_DND",
	} {
		if a, _ := xc.internAtom(n, true); a != 0 {
			skipTypes[a] = true
		}
	}
	atomDialog, _ := xc.internAtom("_NET_WM_WINDOW_TYPE_DIALOG", true)
	atomUtility, _ := xc.internAtom("_NET_WM_WINDOW_TYPE_UTILITY", true)
	atomHidden, _ := xc.internAtom("_NET_WM_STATE_HIDDEN", true)
	atomSkipTaskbar, _ := xc.internAtom("_NET_WM_STATE_SKIP_TASKBAR", true)
	atomSkipPager, _ := xc.internAtom("_NET_WM_STATE_SKIP_PAGER", true)

	wins := xc.getPropUint32s(xc.root, atomStacking)
	if len(wins) == 0 {
		wins = xc.getPropUint32s(xc.root, atomList)
	}
	if len(wins) == 0 {
		// Verify EWMH support before declaring authoritative miss.
		atomSupp, _ := xc.internAtom("_NET_SUPPORTED", true)
		if len(xc.getPropUint32s(xc.root, atomSupp)) == 0 {
			return false, false
		}
		return true, false
	}

	cands := make([]WindowCandidate, 0, len(wins))
	// Iterate top-to-bottom (EWMH _NET_CLIENT_LIST_STACKING is ordered bottom-to-top).
	for i := len(wins) - 1; i >= 0; i-- {
		wid := wins[i]
		if wid == 0 {
			continue
		}
		skip := false
		secondary := false
		for _, wt := range xc.getPropUint32s(wid, atomWinType) {
			if skipTypes[wt] {
				skip = true
				break
			}
			if (atomDialog != 0 && wt == atomDialog) || (atomUtility != 0 && wt == atomUtility) {
				secondary = true
			}
		}
		if skip {
			continue
		}

		minimized := false
		for _, st := range xc.getPropUint32s(wid, atomWMState) {
			if atomHidden != 0 && st == atomHidden {
				minimized = true
			}
			if (atomSkipTaskbar != 0 && st == atomSkipTaskbar) || (atomSkipPager != 0 && st == atomSkipPager) {
				secondary = true
			}
		}

		var pid int
		if pids := xc.getPropUint32s(wid, atomPID); len(pids) > 0 {
			pid = int(pids[0])
		}

		var resName, resClass string
		if fmt8, clsBytes, err := xc.getProperty(wid, atomWMClass); err == nil && fmt8 == 8 && len(clsBytes) > 0 {
			parts := bytes.Split(bytes.TrimRight(clsBytes, "\x00"), []byte{0})
			if len(parts) >= 1 {
				resName = string(parts[0])
			}
			if len(parts) >= 2 {
				resClass = string(parts[1])
			}
		}

		gtkID := xc.getPropString(wid, atomGtkAppID)
		title := xc.getPropString(wid, atomNetName)
		if title == "" {
			title = xc.getPropString(wid, atomWMName)
		}

		cands = append(cands, WindowCandidate{
			ID:              strconv.FormatUint(uint64(wid), 10),
			PID:             pid,
			DesktopFileName: gtkID,
			ResourceClass:   resClass,
			ResourceName:    resName,
			Title:           title,
			Minimized:       minimized,
			Secondary:       secondary,
		})
	}

	best, ok := SelectBestWindowCandidate(spec, cands)
	if !ok {
		return true, false
	}
	targetU64, err := strconv.ParseUint(best.ID, 10, 32)
	if err != nil || targetU64 == 0 {
		return true, false
	}
	targetWID := uint32(targetU64)

	// Switch virtual desktop first if target window resides on a different specific desktop.
	if atomCurDesk != 0 && atomWinDesk != 0 {
		winDesks := xc.getPropUint32s(targetWID, atomWinDesk)
		curDesks := xc.getPropUint32s(xc.root, atomCurDesk)
		if len(winDesks) > 0 && len(curDesks) > 0 {
			wd := winDesks[0]
			if wd != 0xFFFFFFFF && wd != curDesks[0] {
				_ = xc.sendRootClientMessage(xc.root, atomCurDesk, wd, 0, 0)
			}
		}
	}

	_ = xc.mapWindow(targetWID)
	// Source indication = 2 (pager/taskbar/launcher) per EWMH specification.
	if err := xc.sendRootClientMessage(targetWID, atomActive, 2, 0, 0); err != nil {
		return true, false
	}
	xc.syncRoundTrip()
	return true, true
}

func tryActivateXdotoolFallback(spec AppMatchSpec) (handled, activated bool) {
	xdotool, err := exec.LookPath("xdotool")
	if err != nil {
		return false, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	for _, cls := range append(append([]string(nil), spec.WMClasses...), spec.AppKeys...) {
		if cls == "" {
			continue
		}
		out, err := exec.CommandContext(ctx, xdotool, "search", "--class", "^"+regexpQuoteLiteral(cls)+"$").Output()
		if err != nil || len(bytes.TrimSpace(out)) == 0 {
			continue
		}
		lines := strings.Fields(string(out))
		if len(lines) == 0 {
			continue
		}
		winID := lines[len(lines)-1]
		if exec.CommandContext(ctx, xdotool, "windowactivate", winID).Run() == nil {
			return true, true
		}
	}
	return false, false
}

func regexpQuoteLiteral(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if strings.ContainsRune(`\.+*?()|[]{}^$`, rune(c)) {
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
	return b.String()
}
