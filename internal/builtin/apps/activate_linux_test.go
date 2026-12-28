//go:build linux && !android

package apps

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/godbus/dbus/v5"
)

func writeFakeProcEntry(t *testing.T, procRoot string, pid, ppid int, comm, exeTarget string, cmdline []string, env []string) {
	t.Helper()
	dir := filepath.Join(procRoot, strconv.Itoa(pid))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Include spaces and parentheses in comm to exercise /proc/<pid>/stat parser resilience.
	statLine := fmt.Sprintf("%d (%s) S %d 1 1 0 -1 0 0 0 0 0 0 0 0 0 20 0 1 0 100 0 0 0\n", pid, comm, ppid)
	if err := os.WriteFile(filepath.Join(dir, "stat"), []byte(statLine), 0o644); err != nil {
		t.Fatal(err)
	}
	if exeTarget != "" {
		_ = os.Symlink(exeTarget, filepath.Join(dir, "exe"))
	}
	if len(cmdline) > 0 {
		raw := strings.Join(cmdline, "\x00") + "\x00"
		if err := os.WriteFile(filepath.Join(dir, "cmdline"), []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if len(env) > 0 {
		raw := strings.Join(env, "\x00") + "\x00"
		if err := os.WriteFile(filepath.Join(dir, "environ"), []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPopulateLinuxPIDsWrapperAndTerminalIsolation(t *testing.T) {
	procRoot := t.TempDir()

	// Case 1: Vendor wrapper script (PID 7000) -> child JVM GUI (PID 7042).
	writeFakeProcEntry(t, procRoot, 7000, 1, "vitis (wrapper)", "/usr/bin/bash",
		[]string{"/usr/bin/bash", "/tools/Xilinx/Vitis/2025.2/bin/vitis"},
		[]string{"PATH=/usr/bin"},
	)
	writeFakeProcEntry(t, procRoot, 7042, 7000, "java (gui)", "/tools/Xilinx/Vitis/2025.2/tps/lnx64/jre/bin/java",
		[]string{"/tools/Xilinx/Vitis/2025.2/tps/lnx64/jre/bin/java", "-jar", "ide.jar"},
		[]string{"PATH=/usr/bin"},
	)

	// Case 2: Reparented GUI process (PID 8015) whose wrapper PID 8000 exited after GIO launch.
	writeFakeProcEntry(t, procRoot, 8015, 1, "pdm-gui", "/tools/Xilinx/PDM/2025.2/bin/unwrapped/lnx64.o/pdm",
		[]string{"pdm"},
		[]string{
			"GIO_LAUNCHED_DESKTOP_FILE=/home/user/.local/share/applications/PDM 2025.2_1793988255539.desktop",
			"GIO_LAUNCHED_DESKTOP_FILE_PID=8000",
		},
	)

	// Case 3: Terminal emulator Konsole (PID 5000) -> zsh (PID 5001) -> firefox (PID 5002).
	writeFakeProcEntry(t, procRoot, 5000, 1, "konsole", "/usr/bin/konsole",
		[]string{"/usr/bin/konsole"},
		[]string{
			"GIO_LAUNCHED_DESKTOP_FILE=/usr/share/applications/org.kde.konsole.desktop",
			"GIO_LAUNCHED_DESKTOP_FILE_PID=5000",
		},
	)
	writeFakeProcEntry(t, procRoot, 5001, 5000, "zsh", "/usr/bin/zsh",
		[]string{"/usr/bin/zsh"},
		[]string{
			"GIO_LAUNCHED_DESKTOP_FILE=/usr/share/applications/org.kde.konsole.desktop",
			"GIO_LAUNCHED_DESKTOP_FILE_PID=5000",
		},
	)
	writeFakeProcEntry(t, procRoot, 5002, 5001, "firefox", "/usr/lib/firefox/firefox",
		[]string{"/usr/lib/firefox/firefox"},
		[]string{
			"GIO_LAUNCHED_DESKTOP_FILE=/usr/share/applications/org.kde.konsole.desktop",
			"GIO_LAUNCHED_DESKTOP_FILE_PID=5000",
		},
	)

	// Verify Vitis wrapper + JVM descendant matching.
	vitisSpec := BuildAppMatchSpec(mygo.InstalledApp{
		Name: "Vitis 2025.2",
		ID:   "Vitis 2025.2_1793988255523.desktop",
		Path: "/home/user/.local/share/applications/Vitis 2025.2_1793988255523.desktop",
	}, DesktopEntryMeta{
		Name:     "Vitis 2025.2",
		ExecPath: "/tools/Xilinx/Vitis/2025.2/bin/vitis",
		ExecBase: "vitis",
	})
	populateLinuxPIDs(procRoot, -1, &vitisSpec)
	if !vitisSpec.PIDs[7000] || !vitisSpec.DescendantPIDs[7042] {
		t.Fatalf("expected 7000 in PIDs and 7042 in DescendantPIDs, got PIDs=%v Desc=%v", vitisSpec.PIDs, vitisSpec.DescendantPIDs)
	}
	bestVitis, ok := SelectBestWindowCandidate(vitisSpec, []WindowCandidate{
		{ID: "win-firefox", PID: 5002, DesktopFileName: "org.mozilla.firefox", ResourceClass: "firefox"},
		{ID: "win-vitis-jvm", PID: 7042, ResourceClass: "java", Title: "workspace - Eclipse"},
	})
	if !ok || bestVitis.ID != "win-vitis-jvm" {
		t.Fatalf("expected win-vitis-jvm via descendant PID, got ok=%v best=%+v", ok, bestVitis)
	}

	// Verify reparented GIO_LAUNCHED_DESKTOP_FILE matching.
	pdmSpec := BuildAppMatchSpec(mygo.InstalledApp{
		Name: "PDM 2025.2",
		ID:   "PDM 2025.2_1793988255539.desktop",
		Path: "/home/user/.local/share/applications/PDM 2025.2_1793988255539.desktop",
	}, DesktopEntryMeta{Name: "PDM 2025.2"})
	populateLinuxPIDs(procRoot, -1, &pdmSpec)
	if !pdmSpec.DescendantPIDs[8015] {
		t.Fatalf("expected reparented GIO process 8015 in DescendantPIDs, got %v", pdmSpec.DescendantPIDs)
	}

	// Verify TerminalEmulator never claims child GUI apps launched inside its shell.
	konsoleSpec := BuildAppMatchSpec(mygo.InstalledApp{
		Name: "Konsole",
		ID:   "org.kde.konsole.desktop",
		Path: "/usr/share/applications/org.kde.konsole.desktop",
	}, DesktopEntryMeta{
		Name:               "Konsole",
		ExecPath:           "/usr/bin/konsole",
		ExecBase:           "konsole",
		IsTerminalEmulator: true,
	})
	populateLinuxPIDs(procRoot, -1, &konsoleSpec)
	if !konsoleSpec.PIDs[5000] {
		t.Fatalf("expected konsole PID 5000 in direct PIDs")
	}
	if konsoleSpec.PIDs[5002] || konsoleSpec.DescendantPIDs[5002] {
		t.Fatalf("terminal child firefox (5002) must NOT be claimed by konsole: PIDs=%v Desc=%v", konsoleSpec.PIDs, konsoleSpec.DescendantPIDs)
	}
}

type mockKWinScripting struct {
	mu           sync.Mutex
	conn         *dbus.Conn
	windowsJSON  string
	loadedFile   string
	loadedPlugin string
	unloaded     []string
	activatedID  string
}

func (m *mockKWinScripting) LoadScript(filePath, pluginName string) (int32, *dbus.Error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loadedFile = filePath
	m.loadedPlugin = pluginName
	return 0, nil // Exercise scriptID == 0 edge case (valid first script ID in KWin 6).
}

func (m *mockKWinScripting) UnloadScript(pluginName string) (bool, *dbus.Error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.unloaded = append(m.unloaded, pluginName)
	return true, nil
}

type mockKWinScriptObj struct {
	parent *mockKWinScripting
}

var (
	reKWinService = regexp.MustCompile(`var SERVICE = "([^"]+)";`)
	reKWinPath    = regexp.MustCompile(`var PATH = "([^"]+)";`)
	reKWinIface   = regexp.MustCompile(`var IFACE = "([^"]+)";`)
)

func (s *mockKWinScriptObj) Run() *dbus.Error {
	s.parent.mu.Lock()
	jsPath := s.parent.loadedFile
	winPayload := s.parent.windowsJSON
	conn := s.parent.conn
	s.parent.mu.Unlock()

	rawJS, err := os.ReadFile(jsPath)
	if err != nil {
		return dbus.MakeFailedError(err)
	}
	ms := reKWinService.FindStringSubmatch(string(rawJS))
	mp := reKWinPath.FindStringSubmatch(string(rawJS))
	mi := reKWinIface.FindStringSubmatch(string(rawJS))
	if len(ms) < 2 || len(mp) < 2 || len(mi) < 2 {
		return dbus.MakeFailedError(fmt.Errorf("failed to parse callback metadata from JS"))
	}

	go func(service, objPath, iface string) {
		cbObj := conn.Object(service, dbus.ObjectPath(objPath))
		var targetID string
		if err := cbObj.Call(iface+".SelectWindow", 0, winPayload).Store(&targetID); err != nil {
			return
		}
		if targetID != "" {
			s.parent.mu.Lock()
			s.parent.activatedID = targetID
			s.parent.mu.Unlock()
		}
		_ = cbObj.Call(iface+".Activated", 0, targetID).Err
	}(ms[1], mp[1], mi[1])

	return nil
}

func TestLiveKWinDBusScriptingActivation(t *testing.T) {
	dbusBin, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon not installed")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd := exec.CommandContext(ctx, dbusBin, "--session", "--nofork", "--print-address=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		_ = cmd.Wait()
	}()

	sc := bufio.NewScanner(stdout)
	if !sc.Scan() {
		t.Fatalf("failed to read dbus-daemon address")
	}
	busAddr := strings.TrimSpace(sc.Text())
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", busAddr)

	kwinConn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatalf("ConnectSessionBus failed: %v", err)
	}
	defer kwinConn.Close()

	reply, err := kwinConn.RequestName("org.kde.KWin", dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("failed to claim org.kde.KWin: reply=%v err=%v", reply, err)
	}

	mock := &mockKWinScripting{
		conn: kwinConn,
		windowsJSON: `[
			{"id":"{aaaa-1111}","pid":1010,"df":"myl4uncher","rc":"myl4uncher","rn":"myl4uncher","cap":"myL4uncher","min":false,"sec":true},
			{"id":"{bbbb-2222}","pid":4242,"df":"org.mozilla.firefox","rc":"firefox","rn":"Navigator","cap":"GitHub - Mozilla Firefox","min":true,"sec":false},
			{"id":"{cccc-3333}","pid":5151,"df":"org.kde.dolphin","rc":"dolphin","rn":"dolphin","cap":"Downloads — Dolphin","min":false,"sec":false}
		]`,
	}
	if err := kwinConn.ExportWithMap(mock, map[string]string{
		"LoadScript":   "loadScript",
		"UnloadScript": "unloadScript",
	}, "/Scripting", "org.kde.kwin.Scripting"); err != nil {
		t.Fatal(err)
	}
	if err := kwinConn.ExportWithMap(&mockKWinScriptObj{parent: mock}, map[string]string{
		"Run": "run",
	}, "/Scripting/Script0", "org.kde.kwin.Script"); err != nil {
		t.Fatal(err)
	}

	// 1. Hit: Firefox window exists (minimized) -> must be selected & activated.
	ffSpec := BuildAppMatchSpec(mygo.InstalledApp{
		Name: "Firefox",
		ID:   "org.mozilla.firefox.desktop",
		Path: "/usr/share/applications/org.mozilla.firefox.desktop",
	}, DesktopEntryMeta{Name: "Firefox", ExecBase: "firefox"})

	handled, activated := tryActivateKWin(ffSpec)
	if !handled || !activated {
		t.Fatalf("expected KWin hit (true, true), got (%v, %v)", handled, activated)
	}

	mock.mu.Lock()
	gotID := mock.activatedID
	jsFile := mock.loadedFile
	plugin := mock.loadedPlugin
	unloadedCount := len(mock.unloaded)
	mock.mu.Unlock()

	if gotID != "{bbbb-2222}" {
		t.Fatalf("expected activated window {bbbb-2222}, got %q", gotID)
	}
	if unloadedCount != 1 || mock.unloaded[0] != plugin {
		t.Fatalf("expected script %q to be unloaded cleanly, got %v", plugin, mock.unloaded)
	}
	if _, err := os.Stat(jsFile); !os.IsNotExist(err) {
		t.Fatalf("expected temporary KWin JS file %q to be removed", jsFile)
	}

	// 2. Miss: GIMP has no open window -> handled=true, activated=false.
	gimpSpec := BuildAppMatchSpec(mygo.InstalledApp{
		Name: "GIMP",
		ID:   "gimp.desktop",
		Path: "/usr/share/applications/gimp.desktop",
	}, DesktopEntryMeta{Name: "GIMP", ExecBase: "gimp"})

	handled, activated = tryActivateKWin(gimpSpec)
	if !handled || activated {
		t.Fatalf("expected KWin miss (true, false), got (%v, %v)", handled, activated)
	}
}

func TestLiveX11EWMHOpenboxWindowActivation(t *testing.T) {
	for _, bin := range []string{"Xvfb", "openbox", "xmessage"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not installed", bin)
		}
	}
	if err := exec.Command("openbox", "--version").Run(); err != nil {
		t.Skipf("openbox runtime libraries unavailable: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	dispNum := 84
	for d := 84; d < 125; d++ {
		_, err1 := os.Stat(fmt.Sprintf("/tmp/.X%d-lock", d))
		_, err2 := os.Stat(fmt.Sprintf("/tmp/.X11-unix/X%d", d))
		if os.IsNotExist(err1) && os.IsNotExist(err2) {
			dispNum = d
			break
		}
	}
	disp := fmt.Sprintf(":%d", dispNum)
	xvfb := exec.CommandContext(ctx, "Xvfb", disp, "-screen", "0", "1024x768x24", "-ac", "-nolisten", "tcp")
	if err := xvfb.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		_ = xvfb.Wait()
	}()

	sockPath := fmt.Sprintf("/tmp/.X11-unix/X%d", dispNum)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(sockPath); err == nil {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if _, err := os.Stat(sockPath); err != nil {
		t.Skipf("Xvfb socket did not appear: %v", err)
	}

	t.Setenv("DISPLAY", disp)
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("XDG_SESSION_TYPE", "x11")

	wm := exec.CommandContext(ctx, "openbox", "--sm-disable")
	wm.Env = append(os.Environ(), "DISPLAY="+disp)
	if err := wm.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = wm.Wait() }()

	// Wait for Openbox to publish _NET_SUPPORTED on root window.
	ewmhReady := false
	for i := 0; i < 60; i++ {
		if xc, err := dialX11(disp); err == nil {
			atomSupp, _ := xc.internAtom("_NET_SUPPORTED", true)
			supp := xc.getPropUint32s(xc.root, atomSupp)
			xc.Close()
			if len(supp) > 0 {
				ewmhReady = true
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !ewmhReady {
		t.Fatalf("Openbox did not publish _NET_SUPPORTED")
	}

	// Launch Window A ("targeteditor") first, then Window B ("distraction") on top of it.
	winA := exec.CommandContext(ctx, "xmessage", "-name", "targeteditor", "-title", "Target Editor", "Window A")
	winA.Env = append(os.Environ(), "DISPLAY="+disp)
	if err := winA.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = winA.Wait() }()

	time.Sleep(250 * time.Millisecond)

	winB := exec.CommandContext(ctx, "xmessage", "-name", "distraction", "-title", "Distraction App", "Window B")
	winB.Env = append(os.Environ(), "DISPLAY="+disp)
	if err := winB.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = winB.Wait() }()

	// Wait until both windows appear in _NET_CLIENT_LIST.
	var widA, widB uint32
	for i := 0; i < 60; i++ {
		if xc, err := dialX11(disp); err == nil {
			atomList, _ := xc.internAtom("_NET_CLIENT_LIST", true)
			atomWMClass, _ := xc.internAtom("WM_CLASS", true)
			for _, wid := range xc.getPropUint32s(xc.root, atomList) {
				if fmt8, raw, err := xc.getProperty(wid, atomWMClass); err == nil && fmt8 == 8 {
					s := string(raw)
					if strings.Contains(s, "targeteditor") {
						widA = wid
					} else if strings.Contains(s, "distraction") {
						widB = wid
					}
				}
			}
			xc.Close()
		}
		if widA != 0 && widB != 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if widA == 0 || widB == 0 {
		t.Fatalf("failed to observe both X11 test windows: widA=%d widB=%d", widA, widB)
	}

	// Ensure Window B currently holds focus before activating Window A.
	targetB := BuildAppMatchSpec(mygo.InstalledApp{
		Name: "Distraction App",
		ID:   "distraction.desktop",
		Path: "/usr/share/applications/distraction.desktop",
	}, DesktopEntryMeta{Name: "Distraction App", StartupWMClass: "distraction"})
	if h, a := tryActivateX11EWMH(targetB); !h || !a {
		t.Fatalf("failed to focus Window B initially: handled=%v activated=%v", h, a)
	}
	time.Sleep(120 * time.Millisecond)

	// Now activate Window A via tryActivateX11EWMH and verify Openbox updates _NET_ACTIVE_WINDOW to widA.
	targetA := BuildAppMatchSpec(mygo.InstalledApp{
		Name: "Target Editor",
		ID:   "targeteditor.desktop",
		Path: "/usr/share/applications/targeteditor.desktop",
	}, DesktopEntryMeta{Name: "Target Editor", StartupWMClass: "targeteditor"})
	handled, activated := tryActivateX11EWMH(targetA)
	if !handled || !activated {
		t.Fatalf("expected tryActivateX11EWMH(targetA) = (true, true), got (%v, %v)", handled, activated)
	}

	var activeWID uint32
	for i := 0; i < 40; i++ {
		if xc, err := dialX11(disp); err == nil {
			atomActive, _ := xc.internAtom("_NET_ACTIVE_WINDOW", true)
			vals := xc.getPropUint32s(xc.root, atomActive)
			xc.Close()
			if len(vals) > 0 && vals[0] == widA {
				activeWID = vals[0]
				break
			}
			if len(vals) > 0 {
				activeWID = vals[0]
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	if activeWID != widA {
		t.Fatalf("expected _NET_ACTIVE_WINDOW=0x%x (widA), got 0x%x (widB=0x%x)", widA, activeWID, widB)
	}
}
