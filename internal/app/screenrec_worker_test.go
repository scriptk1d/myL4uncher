package app

import (
	"bufio"
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	pkgrec "github.com/scriptk1d/myL4uncher/pkg/screenrec"
	"github.com/scriptk1d/nothing/ui"
)

// TestHelperScreenRecWorker acts as a real child OS process for crash-isolation testing.
// It only executes when GO_WANT_SCREENREC_HELPER=1 is set in the subprocess environment.
func TestHelperScreenRecWorker(t *testing.T) {
	if os.Getenv("GO_WANT_SCREENREC_HELPER") != "1" {
		return
	}
	crashOnOverlay := os.Getenv("GO_HELPER_CRASH_ON_OVERLAY") == "1"

	emit := func(ev workerEvent) {
		b, _ := json.Marshal(ev)
		_, _ = os.Stdout.Write(append(b, '\n'))
	}
	emit(workerEvent{Type: "ready"})

	var items []screencap.Annotation
	visible := true
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var cmd workerCommand
		if err := json.Unmarshal(scanner.Bytes(), &cmd); err != nil {
			continue
		}
		switch cmd.Op {
		case "overlay_toggle":
			if crashOnOverlay {
				fmt.Fprintln(os.Stderr, "wayland compositor error: simulated fatal surface crash")
				os.Exit(139)
			}
			st := pkgrec.StatusSnapshot{State: pkgrec.StateIdle}
			emit(workerEvent{Type: "state", State: &st})
		case "ann_add":
			if cmd.Ann != nil {
				ann := *cmd.Ann
				ann.ID = len(items) + 1
				items = append(items, ann)
				emit(workerEvent{
					Type:    "annotations",
					Items:   items,
					Visible: visible,
					CanUndo: len(items) > 0,
				})
			}
		case "start":
			st := pkgrec.StatusSnapshot{State: pkgrec.StateRecording, Backend: "builtin-gif", FrameCount: 3}
			emit(workerEvent{Type: "state", State: &st})
		case "stop":
			ent := pkgrec.RecordingEntry{
				ID:        "rec-isolated-1",
				FilePath:  filepath.Join(os.TempDir(), "isolated-test.gif"),
				Format:    pkgrec.FormatGIF,
				Width:     320,
				Height:    200,
				FPS:       10,
				SizeBytes: 1024,
				Backend:   "builtin-gif",
			}
			emit(workerEvent{Type: "finished", Entry: &ent})
			st := pkgrec.StatusSnapshot{State: pkgrec.StateIdle}
			emit(workerEvent{Type: "state", State: &st})
		case "shutdown":
			os.Exit(0)
		}
	}
	os.Exit(0)
}

func TestSupervisedScreenRecClient_IsolatesChildCrashAndRespawns(t *testing.T) {
	dir := t.TempDir()
	hs := pkgrec.NewHistoryStore(filepath.Join(dir, "hist"), 10)
	layer := pkgrec.NewLiveAnnotationLayer()

	var spawnMu sync.Mutex
	spawnCount := 0

	client := newSupervisedScreenRecClient(hs, layer, nil)
	client.cmdBuilder = func() (*exec.Cmd, error) {
		spawnMu.Lock()
		spawnCount++
		n := spawnCount
		spawnMu.Unlock()

		cmd := exec.Command(os.Args[0], "-test.run=^TestHelperScreenRecWorker$")
		env := append(os.Environ(), "GO_WANT_SCREENREC_HELPER=1")
		if n == 1 {
			// First worker simulates a fatal Wayland/GTK4 crash when overlay opens.
			env = append(env, "GO_HELPER_CRASH_ON_OVERLAY=1")
		}
		cmd.Env = env
		return cmd, nil
	}
	defer client.Shutdown()

	crashCh := make(chan error, 4)
	finCh := make(chan pkgrec.RecordingEntry, 4)
	client.SetCallbacks(nil, func(entry pkgrec.RecordingEntry, err error) {
		if err != nil {
			crashCh <- err
			return
		}
		finCh <- entry
	})

	// 1. Trigger overlay on first worker -> child exits with code 139 (SIGSEGV-equivalent).
	// The main process must stay completely alive and report a clean diagnostic error.
	client.ToggleOverlay()

	select {
	case crashErr := <-crashCh:
		if !strings.Contains(crashErr.Error(), "simulated fatal surface crash") {
			t.Fatalf("expected stderr diagnostic in crash error, got: %v", crashErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for isolated worker crash notification")
	}

	if snap := client.Snapshot(); snap.State != pkgrec.StateIdle || snap.LastError == "" {
		t.Fatalf("expected idle state with LastError after worker crash, got %+v", snap)
	}

	// 2. Subsequent operations must automatically respawn a clean second worker and succeed.
	annCh := make(chan struct{}, 4)
	client.SetAnnotationsOnChange(func() {
		select {
		case annCh <- struct{}{}:
		default:
		}
	})

	client.ToggleOverlay()
	client.AddAnnotation(screencap.Annotation{
		Tool:  screencap.ToolArrow,
		X:     0.1,
		Y:     0.1,
		W:     0.5,
		H:     0.4,
		Color: screencap.FromNRGBA(color.NRGBA{R: 239, G: 68, B: 68, A: 255}),
	})

	if err := client.Start(pkgrec.RecordOptions{Format: pkgrec.FormatGIF, FPS: 10}); err != nil {
		t.Fatalf("Start on respawned worker failed: %v", err)
	}
	time.Sleep(120 * time.Millisecond)
	client.Stop()

	select {
	case ent := <-finCh:
		if ent.ID != "rec-isolated-1" {
			t.Fatalf("unexpected finished entry from respawned worker: %+v", ent)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for respawned worker recording completion")
	}

	if got := hs.List(); len(got) != 1 || got[0].ID != "rec-isolated-1" {
		t.Fatalf("expected HistoryStore to record entry from worker, got %+v", got)
	}

	spawnMu.Lock()
	totalSpawns := spawnCount
	spawnMu.Unlock()
	if totalSpawns != 2 {
		t.Fatalf("expected exactly 2 worker spawns (1 crashed + 1 healthy respawn), got %d", totalSpawns)
	}
}

func TestRecOverlayHost_PureVectorDrawingAllToolsNoPanic(t *testing.T) {
	layer := pkgrec.NewLiveAnnotationLayer()
	host := newRecOverlayHost(layer)

	tester := ui.NewTester(host.buildView(), 960, 580)
	defer tester.Close()

	tools := []screencap.ToolKind{
		screencap.ToolPencil,
		screencap.ToolArrow,
		screencap.ToolRect,
		screencap.ToolEllipse,
		screencap.ToolMarker,
		screencap.ToolNumber,
	}
	for i, tk := range tools {
		ann := screencap.Annotation{
			Tool:        tk,
			X:           0.1 + float64(i)*0.1,
			Y:           0.2,
			W:           0.15,
			H:           0.15,
			Color:       screencap.FromNRGBA(color.NRGBA{R: 239, G: 68, B: 68, A: 255}),
			StrokeWidth: 3.5,
		}
		if tk == screencap.ToolPencil || tk == screencap.ToolArrow {
			ann.Points = []screencap.PointF{{X: 0.1, Y: 0.2}, {X: 0.4, Y: 0.6}}
		}
		layer.AddNormalized(ann)
	}

	host.toolSig.Set(screencap.ToolArrow)
	host.dragging = true
	host.dragStart = screencap.PointF{X: 0.2, Y: 0.2}
	host.dragCurr = screencap.PointF{X: 0.7, Y: 0.7}
	host.revSig.Set(host.revSig.Peek() + 1)
	tester.Advance(0)
	if unt := tester.Untracked(); len(unt) > 0 {
		t.Fatalf("unexpected untracked reads: %v", unt)
	}

	if layer.Count() != len(tools) {
		t.Fatalf("expected %d annotations, got %d", len(tools), layer.Count())
	}
	if !IsScreenRecWorkerArgs([]string{"myl4uncher", ScreenRecWorkerFlag}) {
		t.Fatal("expected IsScreenRecWorkerArgs to match worker flag")
	}
	if IsScreenRecWorkerArgs([]string{"myl4uncher", "--snip"}) {
		t.Fatal("expected IsScreenRecWorkerArgs to ignore non-worker flags")
	}
}

func TestSupervisedScreenRecClient_ReapsIdleWorkerAfterFinish(t *testing.T) {
	dir := t.TempDir()
	hs := pkgrec.NewHistoryStore(filepath.Join(dir, "hist"), 10)
	layer := pkgrec.NewLiveAnnotationLayer()

	var spawnMu sync.Mutex
	spawnCount := 0

	client := newSupervisedScreenRecClient(hs, layer, nil)
	client.idleWorkerTTL = 150 * time.Millisecond
	client.cmdBuilder = func() (*exec.Cmd, error) {
		spawnMu.Lock()
		spawnCount++
		spawnMu.Unlock()
		cmd := exec.Command(os.Args[0], "-test.run=^TestHelperScreenRecWorker$")
		cmd.Env = append(os.Environ(), "GO_WANT_SCREENREC_HELPER=1")
		return cmd, nil
	}
	defer client.Shutdown()

	finCh := make(chan pkgrec.RecordingEntry, 4)
	errCh := make(chan error, 4)
	client.SetCallbacks(nil, func(entry pkgrec.RecordingEntry, err error) {
		if err != nil {
			errCh <- err
			return
		}
		finCh <- entry
	})

	// 1. Run a first recording and stop it.
	if err := client.Start(pkgrec.RecordOptions{Format: pkgrec.FormatGIF, FPS: 10}); err != nil {
		t.Fatalf("first Start failed: %v", err)
	}
	time.Sleep(80 * time.Millisecond)
	client.Stop()

	select {
	case <-finCh:
	case err := <-errCh:
		t.Fatalf("unexpected error on first recording: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for first recording completion")
	}

	// 2. Wait past idleWorkerTTL; the idle worker must be automatically reaped with zero LastError.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		client.mu.Lock()
		w := client.worker
		client.mu.Unlock()
		if w == nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	client.mu.Lock()
	reaped := client.worker == nil
	lastErr := client.snap.LastError
	client.mu.Unlock()
	if !reaped {
		t.Fatal("expected idle recording worker subprocess to be reaped automatically after idleWorkerTTL")
	}
	if lastErr != "" {
		t.Fatalf("expected clean idle worker reap without LastError, got %q", lastErr)
	}
	select {
	case err := <-errCh:
		t.Fatalf("unexpected error callback on intentional idle reap: %v", err)
	default:
	}

	// 3. Starting a second recording must transparently respawn a fresh worker and finish cleanly.
	if err := client.Start(pkgrec.RecordOptions{Format: pkgrec.FormatGIF, FPS: 10}); err != nil {
		t.Fatalf("second Start after reap failed: %v", err)
	}
	time.Sleep(80 * time.Millisecond)
	client.Stop()

	select {
	case <-finCh:
	case err := <-errCh:
		t.Fatalf("unexpected error on second recording: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for second recording completion")
	}

	spawnMu.Lock()
	totalSpawns := spawnCount
	spawnMu.Unlock()
	if totalSpawns != 2 {
		t.Fatalf("expected 2 worker spawns (initial + post-reap respawn), got %d", totalSpawns)
	}
}
