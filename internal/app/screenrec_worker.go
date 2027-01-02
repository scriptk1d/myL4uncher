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

	// Studio encoder, output scaling, auto-remux, and replay buffer fields.
	VideoEncoder     string `json:"video_encoder,omitempty"`
	RateControl      string `json:"rate_control,omitempty"`
	CRF              int    `json:"crf,omitempty"`
	VideoBitrateKbps int    `json:"video_bitrate_kbps,omitempty"`
	KeyframeSec      int    `json:"keyframe_sec,omitempty"`
	EncoderPreset    string `json:"encoder_preset,omitempty"`
	OutputResolution string `json:"output_resolution,omitempty"`
	ScaleFilter      string `json:"scale_filter,omitempty"`
	AutoRemuxMP4     bool   `json:"auto_remux_mp4,omitempty"`
	ReplayBufferSec  int    `json:"replay_buffer_sec,omitempty"`

	// Studio dual-track audio mixer fields.
	RecordSystemAudio bool    `json:"record_system_audio,omitempty"`
	SystemAudioDevice string  `json:"system_audio_device,omitempty"`
	SystemAudioGainDB float64 `json:"system_audio_gain_db,omitempty"`
	RecordMicAudio    bool    `json:"record_mic_audio,omitempty"`
	MicAudioDevice    string  `json:"mic_audio_device,omitempty"`
	MicAudioGainDB    float64 `json:"mic_audio_gain_db,omitempty"`
	MicNoiseSuppress  bool    `json:"mic_noise_suppress,omitempty"`
	AudioSampleRate   int     `json:"audio_sample_rate,omitempty"`
	AudioBitrateKbps  int     `json:"audio_bitrate_kbps,omitempty"`
	AudioCodec        string  `json:"audio_codec,omitempty"`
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
	ConfigureRuntimeMemory()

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
	overlay.onVisibleChange = func(open bool) {
		emit(workerEvent{Type: "overlay", Visible: open})
	}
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
	cleanupLiveAnnotations := func() {
		layer.Clear()
		emitAnnotations()
		go overlay.Close()
		go hud.Close()
		reclaimMemorySoon(300 * time.Millisecond)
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
			if snap.State == pkgrec.StateIdle {
				go overlay.Close()
			}
		},
		func(entry pkgrec.RecordingEntry, err error) {
			defer safeRecover("worker.rec.onFinished")
			// Automatically recycle live video annotations and close the overlay window whenever a recording ends.
			cleanupLiveAnnotations()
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
				layer.Clear()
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
						VideoEncoder:      cmd.Start.VideoEncoder,
						RateControl:       cmd.Start.RateControl,
						CRF:               cmd.Start.CRF,
						VideoBitrateKbps:  cmd.Start.VideoBitrateKbps,
						KeyframeSec:       cmd.Start.KeyframeSec,
						EncoderPreset:     cmd.Start.EncoderPreset,
						OutputResolution:  cmd.Start.OutputResolution,
						ScaleFilter:       cmd.Start.ScaleFilter,
						AutoRemuxMP4:      cmd.Start.AutoRemuxMP4,
						ReplayBufferSec:   cmd.Start.ReplayBufferSec,
						RecordSystemAudio: cmd.Start.RecordSystemAudio,
						SystemAudioDevice: cmd.Start.SystemAudioDevice,
						SystemAudioGainDB: cmd.Start.SystemAudioGainDB,
						RecordMicAudio:    cmd.Start.RecordMicAudio,
						MicAudioDevice:    cmd.Start.MicAudioDevice,
						MicAudioGainDB:    cmd.Start.MicAudioGainDB,
						MicNoiseSuppress:  cmd.Start.MicNoiseSuppress,
						AudioSampleRate:   cmd.Start.AudioSampleRate,
						AudioBitrateKbps:  cmd.Start.AudioBitrateKbps,
						AudioCodec:        cmd.Start.AudioCodec,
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
				case "save_replay":
					go func() {
						defer safeRecover("worker.SaveReplay")
						entry, err := rec.SaveReplay()
						eCopy := entry
						ev := workerEvent{Type: "replay_saved", Entry: &eCopy}
						if err != nil {
							ev.Error = err.Error()
						}
						emit(ev)
					}()
				case "stop":
					go func() {
						defer safeRecover("worker.Stop")
						go overlay.Close()
						rec.Stop()
						cleanupLiveAnnotations()
					}()
				case "cancel":
					go func() {
						defer safeRecover("worker.Cancel")
						cleanupLiveAnnotations()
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
	cmd             *exec.Cmd
	stdin           io.WriteCloser
	stderr          *workerTailBuf
	done            chan struct{}
	intentionalStop bool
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

	mu            sync.Mutex
	worker        *activeRecWorker
	shuttingDown  bool
	idleWorkerTTL time.Duration
	idleReapTimer *time.Timer
	overlayOpen   bool
	snap          pkgrec.StatusSnapshot
	onState       func(pkgrec.StatusSnapshot)
	onFinished    func(pkgrec.RecordingEntry, error)
	onAnnChange   func()
}

func newSupervisedScreenRecClient(
	history *pkgrec.HistoryStore,
	layer *pkgrec.LiveAnnotationLayer,
	cfgStore *store.ConfigStore,
) *SupervisedScreenRecClient {
	return &SupervisedScreenRecClient{
		history:       history,
		layer:         layer,
		cfgStore:      cfgStore,
		idleWorkerTTL: 3 * time.Second,
		snap:          pkgrec.StatusSnapshot{State: pkgrec.StateIdle},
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

func (c *SupervisedScreenRecClient) cancelIdleReapLocked() {
	if c.idleReapTimer != nil {
		c.idleReapTimer.Stop()
		c.idleReapTimer = nil
	}
}

func (c *SupervisedScreenRecClient) scheduleIdleReapLocked() {
	if c.shuttingDown || c.worker == nil || c.snap.State != pkgrec.StateIdle || c.overlayOpen {
		return
	}
	ttl := c.idleWorkerTTL
	if ttl <= 0 {
		return
	}
	w := c.worker
	if c.idleReapTimer != nil {
		c.idleReapTimer.Stop()
	}
	c.idleReapTimer = time.AfterFunc(ttl, func() {
		c.reapIdleWorker(w)
	})
}

// reapIdleWorker gracefully shuts down an idle recording/annotation worker subprocess so its entire
// GTK4/Cairo/PipeWire/encoder RSS is immediately reclaimed by the OS kernel.
func (c *SupervisedScreenRecClient) reapIdleWorker(w *activeRecWorker) {
	defer safeRecover("SupervisedScreenRecClient.reapIdleWorker")
	c.mu.Lock()
	if c.worker != w || c.shuttingDown || c.snap.State != pkgrec.StateIdle || c.overlayOpen {
		c.mu.Unlock()
		return
	}
	c.idleReapTimer = nil
	w.intentionalStop = true
	c.worker = nil
	c.mu.Unlock()

	_ = writeWorkerCommand(w, workerCommand{Op: "shutdown"})
	_ = w.stdin.Close()
	select {
	case <-w.done:
	case <-time.After(1200 * time.Millisecond):
		if w.cmd != nil && w.cmd.Process != nil {
			_ = w.cmd.Process.Kill()
		}
	}
	reclaimMemorySoon(250 * time.Millisecond)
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
		case "overlay":
			c.mu.Lock()
			if c.worker == w {
				c.overlayOpen = ev.Visible
				if ev.Visible {
					c.cancelIdleReapLocked()
				} else {
					c.scheduleIdleReapLocked()
				}
			}
			c.mu.Unlock()
		case "state":
			if ev.State != nil {
				c.mu.Lock()
				if c.worker == w {
					prevState := c.snap.State
					c.snap = *ev.State
					if ev.State.State == pkgrec.StateIdle {
						if prevState != pkgrec.StateIdle {
							c.overlayOpen = false
						}
						c.scheduleIdleReapLocked()
					} else {
						c.cancelIdleReapLocked()
					}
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
			// Recycle local live annotations whenever recording completes or fails.
			if c.layer != nil {
				c.layer.Clear()
			}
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
			if c.worker == w {
				c.overlayOpen = false
				if c.snap.State == pkgrec.StateIdle {
					c.scheduleIdleReapLocked()
				}
			}
			cb := c.onFinished
			annCb := c.onAnnChange
			c.mu.Unlock()
			if annCb != nil {
				annCb()
			}
			if cb != nil {
				cb(entry, finErr)
			}
			reclaimMemorySoon(350 * time.Millisecond)
		case "replay_saved":
			var entry pkgrec.RecordingEntry
			if ev.Entry != nil {
				entry = *ev.Entry
			}
			var repErr error
			if strings.TrimSpace(ev.Error) != "" {
				repErr = errors.New(ev.Error)
			} else if entry.FilePath != "" && c.history != nil {
				c.history.Add(entry)
			}
			c.mu.Lock()
			if entry.FilePath != "" {
				c.snap.LastReplayPath = entry.FilePath
			}
			cb := c.onFinished
			c.mu.Unlock()
			if cb != nil {
				cb(entry, repErr)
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
	intentional := w.intentionalStop
	if wasCurrent {
		c.worker = nil
		c.cancelIdleReapLocked()
		c.overlayOpen = false
	}
	shutting := c.shuttingDown
	prevState := c.snap.State
	onState := c.onState
	onFin := c.onFinished
	onAnn := c.onAnnChange
	if wasCurrent && !shutting && !intentional {
		c.snap.State = pkgrec.StateIdle
		c.snap.CountdownLeft = 0
		c.snap.ReplayActive = false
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

	if !wasCurrent || shutting || intentional {
		reclaimMemorySoon(250 * time.Millisecond)
		return
	}
	if c.layer != nil {
		c.layer.Clear()
		if onAnn != nil {
			onAnn()
		}
	}
	if onState != nil {
		onState(snap)
	}
	if snap.LastError != "" && onFin != nil {
		onFin(pkgrec.RecordingEntry{}, errors.New(snap.LastError))
	}
	reclaimMemorySoon(250 * time.Millisecond)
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
		VideoEncoder:      opts.VideoEncoder,
		RateControl:       opts.RateControl,
		CRF:               opts.CRF,
		VideoBitrateKbps:  opts.VideoBitrateKbps,
		KeyframeSec:       opts.KeyframeSec,
		EncoderPreset:     opts.EncoderPreset,
		OutputResolution:  opts.OutputResolution,
		ScaleFilter:       opts.ScaleFilter,
		AutoRemuxMP4:      opts.AutoRemuxMP4,
		ReplayBufferSec:   opts.ReplayBufferSec,
		RecordSystemAudio: opts.RecordSystemAudio,
		SystemAudioDevice: opts.SystemAudioDevice,
		SystemAudioGainDB: opts.SystemAudioGainDB,
		RecordMicAudio:    opts.RecordMicAudio,
		MicAudioDevice:    opts.MicAudioDevice,
		MicAudioGainDB:    opts.MicAudioGainDB,
		MicNoiseSuppress:  opts.MicNoiseSuppress,
		AudioSampleRate:   opts.AudioSampleRate,
		AudioBitrateKbps:  opts.AudioBitrateKbps,
		AudioCodec:        opts.AudioCodec,
	}
	var showHUD *bool
	if c.cfgStore != nil {
		v := c.cfgStore.Get().ScreenRec.ShowFloatingHUD
		showHUD = &v
	}
	c.mu.Lock()
	c.cancelIdleReapLocked()
	c.mu.Unlock()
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

func (c *SupervisedScreenRecClient) SaveReplay() {
	_ = c.sendIfRunning(workerCommand{Op: "save_replay"})
}

func (c *SupervisedScreenRecClient) Stop() {
	if c.layer != nil {
		c.layer.Clear()
	}
	c.mu.Lock()
	w := c.worker
	var notifySnap *pkgrec.StatusSnapshot
	var cb func(pkgrec.StatusSnapshot)
	annCb := c.onAnnChange
	if c.snap.State == pkgrec.StateRecording || c.snap.State == pkgrec.StatePaused {
		c.snap.State = pkgrec.StateFinalizing
		cp := c.snap
		notifySnap = &cp
		cb = c.onState
	}
	c.mu.Unlock()
	if annCb != nil {
		annCb()
	}
	if notifySnap != nil && cb != nil {
		cb(*notifySnap)
	}
	_ = c.sendIfRunning(workerCommand{Op: "stop"})
	// Watchdog: if the worker fails to finalize within 6s, forcefully terminate it so Stop never hangs.
	if w != nil {
		go c.armStopWatchdog(w, 6*time.Second)
	}
}

func (c *SupervisedScreenRecClient) Cancel() {
	if c.layer != nil {
		c.layer.Clear()
	}
	c.mu.Lock()
	w := c.worker
	annCb := c.onAnnChange
	c.mu.Unlock()
	if annCb != nil {
		annCb()
	}
	_ = c.sendIfRunning(workerCommand{Op: "cancel"})
	// Watchdog: if Cancel doesn't return to idle within 1.5s, kill the worker immediately.
	if w != nil {
		go c.armStopWatchdog(w, 1500*time.Millisecond)
	}
}

func (c *SupervisedScreenRecClient) armStopWatchdog(w *activeRecWorker, timeout time.Duration) {
	defer safeRecover("SupervisedScreenRecClient.armStopWatchdog")
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-w.done:
		return
	case <-timer.C:
	}
	c.mu.Lock()
	stuck := c.worker == w && c.snap.State != pkgrec.StateIdle
	c.mu.Unlock()
	if stuck && w.cmd != nil && w.cmd.Process != nil {
		_ = w.cmd.Process.Kill()
	}
}

func (c *SupervisedScreenRecClient) ToggleOverlay() {
	c.mu.Lock()
	c.cancelIdleReapLocked()
	c.mu.Unlock()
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
	c.mu.Lock()
	c.overlayOpen = false
	c.scheduleIdleReapLocked()
	c.mu.Unlock()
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
	c.cancelIdleReapLocked()
	c.overlayOpen = false
	w := c.worker
	if w != nil {
		w.intentionalStop = true
	}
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
