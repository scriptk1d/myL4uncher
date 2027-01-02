package app

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"io"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	pkgrec "github.com/scriptk1d/myL4uncher/pkg/screenrec"
	"github.com/scriptk1d/myL4uncher/pkg/sysfallback"
	"github.com/scriptk1d/nothing/desktop"
)

// ScreenRecWorkerFlag runs myL4uncher as an isolated screen-recording and live-annotation
// child process so any Wayland/GTK4/graphics/encoder crash can never terminate the main launcher.
const ScreenRecWorkerFlag = "--internal-screenrec-worker"

// IsScreenRecWorkerArgs reports whether argv requests isolated screen-recording worker mode.
func IsScreenRecWorkerArgs(args []string) bool {
	for _, a := range args {
		if a == ScreenRecWorkerFlag {
			return true
		}
	}
	return false
}

// workerRecordOptions is the JSON-serializable subset of pkgrec.RecordOptions sent over IPC.
type workerRecordOptions struct {
	Mode              screencap.CaptureMode `json:"mode"`
	Region            image.Rectangle       `json:"region"`
	DisplayBounds     image.Rectangle       `json:"display_bounds"`
	MultiDisplay      bool                  `json:"multi_display"`
	ScaleFactor       float64               `json:"scale_factor"`
	AspectRatio       screencap.AspectRatio `json:"aspect_ratio"`
	Format            pkgrec.OutputFormat   `json:"format"`
	FPS               int                   `json:"fps"`
	Quality           pkgrec.QualityPreset  `json:"quality"`
	DelaySec          int                   `json:"delay_sec"`
	IncludeCursor     bool                  `json:"include_cursor"`
	RecordAudio       bool                  `json:"record_audio"`
	OutputDir         string                `json:"output_dir"`
	NameTemplate      string                `json:"name_template"`
	BackendPreference string                `json:"backend_preference,omitempty"`
}

type workerCommand struct {
	Op      string                `json:"op"`
	Start   *workerRecordOptions  `json:"start,omitempty"`
	Ann     *screencap.Annotation `json:"ann,omitempty"`
	Visible *bool                 `json:"visible,omitempty"`
	ShowHUD *bool                 `json:"show_hud,omitempty"`
	Theme   string                `json:"theme,omitempty"`
	Lang    string                `json:"lang,omitempty"`
}

type workerEvent struct {
	Type    string                 `json:"type"`
	State   *pkgrec.StatusSnapshot `json:"state,omitempty"`
	Entry   *pkgrec.RecordingEntry `json:"entry,omitempty"`
	Error   string                 `json:"error,omitempty"`
	Items   []screencap.Annotation `json:"items,omitempty"`
	Visible bool                   `json:"visible,omitempty"`
	CanUndo bool                   `json:"can_undo,omitempty"`
}

type workerTailBuf struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func newWorkerTailBuf(maxBytes int) *workerTailBuf {
	return &workerTailBuf{max: maxBytes}
}

func (b *workerTailBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if len(b.buf) > b.max {
		b.buf = append([]byte(nil), b.buf[len(b.buf)-b.max:]...)
	}
	return len(p), nil
}

func (b *workerTailBuf) Summary() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	lines := strings.Split(strings.TrimSpace(string(b.buf)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		s := strings.TrimSpace(lines[i])
		if s != "" {
			if len(s) > 180 {
				s = s[:180]
			}
			return s
		}
	}
	return ""
}

// RunScreenRecWorker executes the isolated screen recording + live annotation overlay worker process.
// It never acquires the main launcher's single-instance lock and automatically exits on stdin EOF.
func RunScreenRecWorker(args []string) int {
	defer safeRecover("RunScreenRecWorker")

	// On Linux Wayland, isolate transparent overlay surfaces onto Cairo software memory textures
	// unless the user explicitly forced MYGO_GPU, avoiding Vulkan/DMA-BUF transparent surface crashes.
	if runtime.GOOS == "linux" &&
		(strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != "" || strings.EqualFold(strings.TrimSpace(os.Getenv("XDG_SESSION_TYPE")), "wayland")) &&
		strings.TrimSpace(os.Getenv("MYGO_GPU")) == "" {
		_ = os.Setenv("MYGO_GPU", "0")
		_ = os.Setenv("GSK_RENDERER", "cairo")
		_ = os.Setenv("GDK_DISABLE", "vulkan")
	}

	desktop.PrepareLinuxRuntime(desktop.LinuxDesktopEntryOptions{
		Slug:        "io.github.scriptk1d.myl4uncher",
		Name:        "myL4uncher",
		GenericName: "Screen Recording Worker",
		Comment:     "Isolated screen recording and live annotation overlay worker",
		Categories:  "Utility;",
	})
	SyncLinuxRendererEnv()

	// Route any log output to stderr so stdout remains a strict JSON-lines event channel.
	log.SetOutput(os.Stderr)

	var outMu sync.Mutex
	emit := func(ev workerEvent) {
		data, err := json.Marshal(ev)
		if err != nil {
			return
		}
		data = append(data, '\n')
		outMu.Lock()
		_, _ = os.Stdout.Write(data)
		outMu.Unlock()
	}

	layer := pkgrec.NewLiveAnnotationLayer()
	rec := pkgrec.NewRecorder(nil)
	rec.SetFrameCompositor(layer.CompositeOnto)
	overlay := newRecOverlayHost(layer)
	hud := newRecHudHost(rec, overlay)

	emitAnnotations := func() {
		items, vis, canUndo := layer.Snapshot()
		emit(workerEvent{
			Type:    "annotations",
			Items:   items,
			Visible: vis,
			CanUndo: canUndo,
		})
	}
	layer.SetOnChange(func() {
		defer safeRecover("worker.layer.onChange")
		emitAnnotations()
		overlay.Repaint()
	})
	rec.SetCallbacks(
		func(snap pkgrec.StatusSnapshot) {
			defer safeRecover("worker.rec.onState")
			sCopy := snap
			emit(workerEvent{Type: "state", State: &sCopy})
			hud.Sync(snap)
		},
		func(entry pkgrec.RecordingEntry, err error) {
			defer safeRecover("worker.rec.onFinished")
			eCopy := entry
			ev := workerEvent{Type: "finished", Entry: &eCopy}
			if err != nil {
				ev.Error = err.Error()
			}
			emit(ev)
			snap := rec.Snapshot()
			sCopy := snap
			emit(workerEvent{Type: "state", State: &sCopy})
			hud.Sync(snap)
		},
	)

	desktop.App.SetName("myL4uncher Recording Worker")
	_ = desktop.ApplyTransparentCanvasGTKCSS()
	desktop.App.SetActivationPolicy(desktop.ActivationPolicyAccessory)
	desktop.App.OnWindowAllClosed(func() {})

	desktop.App.WhenReady(func() {
		emit(workerEvent{Type: "ready"})
		go func() {
			defer safeRecover("worker.stdinLoop")
			defer func() {
				rec.Cancel()
				overlay.Close()
				hud.Close()
				desktop.RunOnMain(func() { desktop.App.Quit() })
			}()

			scanner := bufio.NewScanner(os.Stdin)
			scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
			for scanner.Scan() {
				line := bytes.TrimSpace(scanner.Bytes())
				if len(line) == 0 {
					continue
				}
				var cmd workerCommand
				if err := json.Unmarshal(line, &cmd); err != nil {
					continue
				}
				switch cmd.Op {
				case "theme":
					if cmd.Theme != "" {
						applyThemeMode(cmd.Theme)
					}
					if cmd.Lang != "" {
						i18n.Set(cmd.Lang)
					}
					if cmd.ShowHUD != nil {
						hud.SetEnabled(*cmd.ShowHUD)
					}
				case "overlay_toggle":
					go func() {
						defer safeRecover("worker.overlayToggle")
						overlay.Toggle()
					}()
				case "overlay_close":
					go func() {
						defer safeRecover("worker.overlayClose")
						overlay.Close()
					}()
				case "ann_add":
					if cmd.Ann != nil {
						layer.AddNormalized(*cmd.Ann)
					}
				case "ann_undo":
					_ = layer.Undo()
				case "ann_redo":
					_ = layer.Redo()
				case "ann_clear":
					layer.Clear()
				case "ann_visible":
					if cmd.Visible != nil {
						layer.SetVisible(*cmd.Visible)
					}
				case "start":
					if cmd.Start == nil {
						continue
					}
					if cmd.ShowHUD != nil {
						hud.SetEnabled(*cmd.ShowHUD)
					}
					opts := pkgrec.RecordOptions{
						Mode:              cmd.Start.Mode,
						Region:            cmd.Start.Region,
						DisplayBounds:     cmd.Start.DisplayBounds,
						MultiDisplay:      cmd.Start.MultiDisplay,
						ScaleFactor:       cmd.Start.ScaleFactor,
						AspectRatio:       cmd.Start.AspectRatio,
						Format:            cmd.Start.Format,
						FPS:               cmd.Start.FPS,
						Quality:           cmd.Start.Quality,
						DelaySec:          cmd.Start.DelaySec,
						IncludeCursor:     cmd.Start.IncludeCursor,
						RecordAudio:       cmd.Start.RecordAudio,
						OutputDir:         cmd.Start.OutputDir,
						NameTemplate:      cmd.Start.NameTemplate,
						BackendPreference: cmd.Start.BackendPreference,
						HasLiveAnnotations: func() bool {
							return layer.Visible() && layer.Count() > 0
						},
					}
					if err := rec.Start(opts); err != nil {
						snap := rec.Snapshot()
						sCopy := snap
						emit(workerEvent{Type: "state", State: &sCopy, Error: err.Error()})
					}
				case "pause":
					rec.Pause()
				case "resume":
					rec.Resume()
				case "stop":
					go func() {
						defer safeRecover("worker.Stop")
						rec.Stop()
					}()
				case "cancel":
					go func() {
						defer safeRecover("worker.Cancel")
						rec.Cancel()
					}()
				case "shutdown":
					return
				}
			}
		}()
	})

	if err := desktop.App.Run(); err != nil {
		log.Printf("screenrec worker exited with error: %v", err)
		return 1
	}
	return 0
}

type activeRecWorker struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stderr *workerTailBuf
	done   chan struct{}
}

// SupervisedScreenRecClient manages an isolated out-of-process screen recording and live-annotation
// worker subprocess. If the worker crashes (SIGSEGV/SIGABRT/Wayland protocol error/panic), the main
// myL4uncher process remains completely unaffected, resets state to idle with a diagnostic message,
// and spawns a fresh worker automatically on the next action.
type SupervisedScreenRecClient struct {
	history    *pkgrec.HistoryStore
	layer      *pkgrec.LiveAnnotationLayer
	cfgStore   *store.ConfigStore
	cmdBuilder func() (*exec.Cmd, error)

	mu           sync.Mutex
	worker       *activeRecWorker
	shuttingDown bool
	snap         pkgrec.StatusSnapshot
	onState      func(pkgrec.StatusSnapshot)
	onFinished   func(pkgrec.RecordingEntry, error)
	onAnnChange  func()
}

func newSupervisedScreenRecClient(
	history *pkgrec.HistoryStore,
	layer *pkgrec.LiveAnnotationLayer,
	cfgStore *store.ConfigStore,
) *SupervisedScreenRecClient {
	return &SupervisedScreenRecClient{
		history:  history,
		layer:    layer,
		cfgStore: cfgStore,
		snap:     pkgrec.StatusSnapshot{State: pkgrec.StateIdle},
		cmdBuilder: func() (*exec.Cmd, error) {
			exe, err := os.Executable()
			if err != nil {
				return nil, err
			}
			cmd := exec.Command(exe, ScreenRecWorkerFlag)
			sysfallback.HideSubprocessWindow(cmd)
			return cmd, nil
		},
	}
}

func (c *SupervisedScreenRecClient) SetCallbacks(onState func(pkgrec.StatusSnapshot), onFinished func(pkgrec.RecordingEntry, error)) {
	c.mu.Lock()
	c.onState = onState
	c.onFinished = onFinished
	c.mu.Unlock()
}

func (c *SupervisedScreenRecClient) SetAnnotationsOnChange(fn func()) {
	c.mu.Lock()
	c.onAnnChange = fn
	c.mu.Unlock()
}

func (c *SupervisedScreenRecClient) Snapshot() pkgrec.StatusSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snap
}

func (c *SupervisedScreenRecClient) AnnotationsSnapshot() ([]screencap.Annotation, bool, bool) {
	if c.layer == nil {
		return nil, false, false
	}
	return c.layer.Snapshot()
}

func (c *SupervisedScreenRecClient) ensureWorkerLocked() (*activeRecWorker, error) {
	if c.shuttingDown {
		return nil, errors.New("screen recording supervisor is shutting down")
	}
	if c.worker != nil {
		return c.worker, nil
	}
	if c.cmdBuilder == nil {
		return nil, errors.New("screen recording worker command builder unavailable")
	}
	cmd, err := c.cmdBuilder()
	if err != nil {
		return nil, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	tail := newWorkerTailBuf(4096)
	cmd.Stderr = tail
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, err
	}
	w := &activeRecWorker{
		cmd:    cmd,
		stdin:  stdin,
		stderr: tail,
		done:   make(chan struct{}),
	}
	c.worker = w

	go c.readWorkerEvents(w, stdout)
	go c.monitorWorker(w)

	// Push current theme, language, and any pre-existing annotations to the newly spawned worker.
	themeMode := "system"
	lang := i18n.LangSignal.Peek()
	if c.cfgStore != nil {
		cfg := c.cfgStore.Get()
		if cfg.ThemeMode != "" {
			themeMode = cfg.ThemeMode
		}
	}
	_ = writeWorkerCommand(w, workerCommand{Op: "theme", Theme: themeMode, Lang: lang})
	if c.layer != nil {
		items, vis, _ := c.layer.Snapshot()
		v := vis
		_ = writeWorkerCommand(w, workerCommand{Op: "ann_visible", Visible: &v})
		for _, it := range items {
			cp := it
			_ = writeWorkerCommand(w, workerCommand{Op: "ann_add", Ann: &cp})
		}
	}
	return w, nil
}

func writeWorkerCommand(w *activeRecWorker, cmd workerCommand) error {
	if w == nil || w.stdin == nil {
		return errors.New("worker stdin closed")
	}
	data, err := json.Marshal(cmd)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	_, err = w.stdin.Write(data)
	return err
}

func (c *SupervisedScreenRecClient) send(cmd workerCommand) error {
	c.mu.Lock()
	w, err := c.ensureWorkerLocked()
	if err != nil {
		c.mu.Unlock()
		return err
	}
	err = writeWorkerCommand(w, cmd)
	c.mu.Unlock()
	return err
}

func (c *SupervisedScreenRecClient) sendIfRunning(cmd workerCommand) bool {
	c.mu.Lock()
	w := c.worker
	if w == nil {
		c.mu.Unlock()
		return false
	}
	err := writeWorkerCommand(w, cmd)
	c.mu.Unlock()
	return err == nil
}

func (c *SupervisedScreenRecClient) readWorkerEvents(w *activeRecWorker, r io.Reader) {
	defer safeRecover("SupervisedScreenRecClient.readWorkerEvents")
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var ev workerEvent
		if err := json.Unmarshal(line, &ev); err != nil {
			continue
		}
		switch ev.Type {
		case "state":
			if ev.State != nil {
				c.mu.Lock()
				if c.worker == w {
					c.snap = *ev.State
				}
				cb := c.onState
				c.mu.Unlock()
				if cb != nil {
					cb(*ev.State)
				}
			}
		case "annotations":
			if c.layer != nil {
				c.layer.ReplaceState(ev.Items, ev.Visible, ev.CanUndo)
			}
			c.mu.Lock()
			cb := c.onAnnChange
			c.mu.Unlock()
			if cb != nil {
				cb()
			}
		case "finished":
			var entry pkgrec.RecordingEntry
			if ev.Entry != nil {
				entry = *ev.Entry
			}
			var finErr error
			if strings.TrimSpace(ev.Error) != "" {
				finErr = errors.New(ev.Error)
			} else if entry.FilePath != "" && c.history != nil {
				c.history.Add(entry)
			}
			c.mu.Lock()
			cb := c.onFinished
			c.mu.Unlock()
			if cb != nil {
				cb(entry, finErr)
			}
		}
	}
}

func (c *SupervisedScreenRecClient) monitorWorker(w *activeRecWorker) {
	defer safeRecover("SupervisedScreenRecClient.monitorWorker")
	err := w.cmd.Wait()
	close(w.done)

	c.mu.Lock()
	wasCurrent := c.worker == w
	if wasCurrent {
		c.worker = nil
	}
	shutting := c.shuttingDown
	prevState := c.snap.State
	onState := c.onState
	onFin := c.onFinished
	if wasCurrent && !shutting {
		c.snap.State = pkgrec.StateIdle
		c.snap.CountdownLeft = 0
		if err != nil || prevState != pkgrec.StateIdle {
			detail := ""
			if err != nil {
				detail = err.Error()
			}
			if tail := w.stderr.Summary(); tail != "" {
				if detail != "" {
					detail += " · " + tail
				} else {
					detail = tail
				}
			}
			if detail == "" {
				detail = "unexpected exit"
			}
			msg := "Isolated recording/annotation worker exited unexpectedly; main app is unaffected and safe to retry (" + detail + ")"
			if i18n.PeekZH() {
				msg = "录屏/标注隔离进程异常退出，主程序未受影响，可安全重试 (" + detail + ")"
			}
			c.snap.LastError = msg
		}
	}
	snap := c.snap
	c.mu.Unlock()

	if !wasCurrent || shutting {
		return
	}
	if onState != nil {
		onState(snap)
	}
	if snap.LastError != "" && onFin != nil {
		onFin(pkgrec.RecordingEntry{}, errors.New(snap.LastError))
	}
}

func (c *SupervisedScreenRecClient) Start(opts pkgrec.RecordOptions) error {
	wOpts := &workerRecordOptions{
		Mode:              opts.Mode,
		Region:            opts.Region,
		DisplayBounds:     opts.DisplayBounds,
		MultiDisplay:      opts.MultiDisplay,
		ScaleFactor:       opts.ScaleFactor,
		AspectRatio:       opts.AspectRatio,
		Format:            opts.Format,
		FPS:               opts.FPS,
		Quality:           opts.Quality,
		DelaySec:          opts.DelaySec,
		IncludeCursor:     opts.IncludeCursor,
		RecordAudio:       opts.RecordAudio,
		OutputDir:         opts.OutputDir,
		NameTemplate:      opts.NameTemplate,
		BackendPreference: opts.BackendPreference,
	}
	var showHUD *bool
	if c.cfgStore != nil {
		v := c.cfgStore.Get().ScreenRec.ShowFloatingHUD
		showHUD = &v
	}
	if err := c.send(workerCommand{Op: "start", Start: wOpts, ShowHUD: showHUD}); err != nil {
		c.mu.Lock()
		c.snap.State = pkgrec.StateIdle
		c.snap.LastError = err.Error()
		snap := c.snap
		cb := c.onState
		c.mu.Unlock()
		if cb != nil {
			cb(snap)
		}
		return err
	}
	return nil
}

func (c *SupervisedScreenRecClient) Pause() bool {
	return c.sendIfRunning(workerCommand{Op: "pause"})
}

func (c *SupervisedScreenRecClient) Resume() bool {
	return c.sendIfRunning(workerCommand{Op: "resume"})
}

func (c *SupervisedScreenRecClient) Stop() {
	c.mu.Lock()
	var notifySnap *pkgrec.StatusSnapshot
	var cb func(pkgrec.StatusSnapshot)
	if c.snap.State == pkgrec.StateRecording || c.snap.State == pkgrec.StatePaused {
		c.snap.State = pkgrec.StateFinalizing
		cp := c.snap
		notifySnap = &cp
		cb = c.onState
	}
	c.mu.Unlock()
	if notifySnap != nil && cb != nil {
		cb(*notifySnap)
	}
	_ = c.sendIfRunning(workerCommand{Op: "stop"})
}

func (c *SupervisedScreenRecClient) Cancel() {
	_ = c.sendIfRunning(workerCommand{Op: "cancel"})
}

func (c *SupervisedScreenRecClient) ToggleOverlay() {
	if err := c.send(workerCommand{Op: "overlay_toggle"}); err != nil {
		c.mu.Lock()
		c.snap.LastError = err.Error()
		snap := c.snap
		cb := c.onState
		c.mu.Unlock()
		if cb != nil {
			cb(snap)
		}
	}
}

func (c *SupervisedScreenRecClient) CloseOverlay() {
	_ = c.sendIfRunning(workerCommand{Op: "overlay_close"})
}

func (c *SupervisedScreenRecClient) AddAnnotation(ann screencap.Annotation) screencap.Annotation {
	var added screencap.Annotation
	if c.layer != nil {
		added = c.layer.AddNormalized(ann)
	}
	cp := ann
	_ = c.sendIfRunning(workerCommand{Op: "ann_add", Ann: &cp})
	c.mu.Lock()
	cb := c.onAnnChange
	c.mu.Unlock()
	if cb != nil {
		cb()
	}
	return added
}

func (c *SupervisedScreenRecClient) UndoAnnotation() bool {
	ok := false
	if c.layer != nil {
		ok = c.layer.Undo()
	}
	_ = c.sendIfRunning(workerCommand{Op: "ann_undo"})
	if ok {
		c.mu.Lock()
		cb := c.onAnnChange
		c.mu.Unlock()
		if cb != nil {
			cb()
		}
	}
	return ok
}

func (c *SupervisedScreenRecClient) RedoAnnotation() bool {
	ok := false
	if c.layer != nil {
		ok = c.layer.Redo()
	}
	_ = c.sendIfRunning(workerCommand{Op: "ann_redo"})
	if ok {
		c.mu.Lock()
		cb := c.onAnnChange
		c.mu.Unlock()
		if cb != nil {
			cb()
		}
	}
	return ok
}

func (c *SupervisedScreenRecClient) ClearAnnotations() {
	if c.layer != nil {
		c.layer.Clear()
	}
	_ = c.sendIfRunning(workerCommand{Op: "ann_clear"})
	c.mu.Lock()
	cb := c.onAnnChange
	c.mu.Unlock()
	if cb != nil {
		cb()
	}
}

func (c *SupervisedScreenRecClient) SetAnnotationsVisible(v bool) {
	if c.layer != nil {
		c.layer.SetVisible(v)
	}
	vv := v
	_ = c.sendIfRunning(workerCommand{Op: "ann_visible", Visible: &vv})
	c.mu.Lock()
	cb := c.onAnnChange
	c.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// Shutdown gracefully terminates the isolated worker subprocess during application exit.
func (c *SupervisedScreenRecClient) Shutdown() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.shuttingDown = true
	w := c.worker
	c.worker = nil
	c.mu.Unlock()
	if w == nil {
		return
	}
	_ = writeWorkerCommand(w, workerCommand{Op: "shutdown"})
	_ = w.stdin.Close()
	select {
	case <-w.done:
	case <-time.After(1200 * time.Millisecond):
		if w.cmd != nil && w.cmd.Process != nil {
			_ = w.cmd.Process.Kill()
		}
	}
}
