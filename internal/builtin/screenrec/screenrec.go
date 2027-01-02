package screenrec

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	"github.com/scriptk1d/myL4uncher/pkg/screenrec"
	"github.com/scriptk1d/nothing/button"
	"github.com/scriptk1d/nothing/components"
	"github.com/scriptk1d/nothing/desktop"
	"github.com/scriptk1d/nothing/dialog"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

// OverlayHost controls the native always-on-top desktop live annotation overlay window.
type OverlayHost interface {
	Toggle()
	Close()
}

// RecordingHUDHost controls the compact floating recording controller HUD displayed during active recording.
type RecordingHUDHost interface {
	Sync(snap screenrec.StatusSnapshot)
	Close()
}

// Controller abstracts screen recording, live annotations, and floating overlay/HUD windows so production
// runs can isolate them in a supervised child process while tests can use an in-process controller.
type Controller interface {
	Start(opts screenrec.RecordOptions) error
	Pause() bool
	Resume() bool
	SaveReplay()
	Stop()
	Cancel()
	Snapshot() screenrec.StatusSnapshot
	SetCallbacks(onState func(screenrec.StatusSnapshot), onFinished func(screenrec.RecordingEntry, error))
	ToggleOverlay()
	CloseOverlay()
	AddAnnotation(ann screencap.Annotation) screencap.Annotation
	UndoAnnotation() bool
	RedoAnnotation() bool
	ClearAnnotations()
	SetAnnotationsVisible(v bool)
	AnnotationsSnapshot() ([]screencap.Annotation, bool, bool)
	SetAnnotationsOnChange(fn func())
	Shutdown()
}

type localController struct {
	prov       *Provider
	mu         sync.Mutex
	onFinished func(screenrec.RecordingEntry, error)
}

func (l *localController) cleanupLiveAnnotations() {
	if l.prov.annotations != nil {
		l.prov.annotations.Clear()
	}
	if l.prov.overlayHost != nil {
		l.prov.overlayHost.Close()
	}
}

func (l *localController) Start(opts screenrec.RecordOptions) error {
	return l.prov.recorder.Start(opts)
}
func (l *localController) Pause() bool  { return l.prov.recorder.Pause() }
func (l *localController) Resume() bool { return l.prov.recorder.Resume() }
func (l *localController) SaveReplay() {
	go func() {
		defer func() { _ = recover() }()
		entry, err := l.prov.recorder.SaveReplay()
		l.mu.Lock()
		cb := l.onFinished
		l.mu.Unlock()
		if cb != nil {
			cb(entry, err)
		}
	}()
}
func (l *localController) Stop() {
	l.cleanupLiveAnnotations()
	l.prov.recorder.Stop()
}
func (l *localController) Cancel() {
	l.cleanupLiveAnnotations()
	l.prov.recorder.Cancel()
}
func (l *localController) Snapshot() screenrec.StatusSnapshot { return l.prov.recorder.Snapshot() }
func (l *localController) SetCallbacks(onState func(screenrec.StatusSnapshot), onFinished func(screenrec.RecordingEntry, error)) {
	l.mu.Lock()
	l.onFinished = onFinished
	l.mu.Unlock()
	l.prov.recorder.SetCallbacks(
		func(snap screenrec.StatusSnapshot) {
			if l.prov.hudHost != nil {
				l.prov.hudHost.Sync(snap)
			}
			if onState != nil {
				onState(snap)
			}
		},
		func(entry screenrec.RecordingEntry, err error) {
			l.cleanupLiveAnnotations()
			if l.prov.hudHost != nil {
				l.prov.hudHost.Sync(l.prov.recorder.Snapshot())
			}
			if onFinished != nil {
				onFinished(entry, err)
			}
		},
	)
}
func (l *localController) ToggleOverlay() {
	if l.prov.overlayHost != nil {
		l.prov.overlayHost.Toggle()
	}
}
func (l *localController) CloseOverlay() {
	if l.prov.overlayHost != nil {
		l.prov.overlayHost.Close()
	}
}
func (l *localController) AddAnnotation(ann screencap.Annotation) screencap.Annotation {
	return l.prov.annotations.AddNormalized(ann)
}
func (l *localController) UndoAnnotation() bool         { return l.prov.annotations.Undo() }
func (l *localController) RedoAnnotation() bool         { return l.prov.annotations.Redo() }
func (l *localController) ClearAnnotations()            { l.prov.annotations.Clear() }
func (l *localController) SetAnnotationsVisible(v bool) { l.prov.annotations.SetVisible(v) }
func (l *localController) AnnotationsSnapshot() ([]screencap.Annotation, bool, bool) {
	return l.prov.annotations.Snapshot()
}
func (l *localController) SetAnnotationsOnChange(fn func()) { l.prov.annotations.SetOnChange(fn) }
func (l *localController) Shutdown() {
	l.cleanupLiveAnnotations()
	l.prov.recorder.Cancel()
	if l.prov.hudHost != nil {
		l.prov.hudHost.Close()
	}
}

// Provider exposes the built-in Screen Recorder Studio.
type Provider struct {
	cfgStore     *store.ConfigStore
	history      *screenrec.HistoryStore
	recorder     *screenrec.Recorder
	annotations  *screenrec.LiveAnnotationLayer
	overlayHost  OverlayHost
	hudHost      RecordingHUDHost
	controller   Controller
	regionPicker func(onPicked func(image.Rectangle))
}

// NewProvider initializes the Screen Recorder built-in provider with persistent recording history.
func NewProvider(cfgStore *store.ConfigStore, dataDir string) *Provider {
	histDir := ""
	if strings.TrimSpace(dataDir) != "" {
		histDir = filepath.Join(dataDir, "screenrec")
	}
	hs := screenrec.NewHistoryStore(histDir, 50)
	layer := screenrec.NewLiveAnnotationLayer()
	rec := screenrec.NewRecorder(hs)
	rec.SetFrameCompositor(layer.CompositeOnto)
	p := &Provider{
		cfgStore:    cfgStore,
		history:     hs,
		recorder:    rec,
		annotations: layer,
	}
	p.controller = &localController{prov: p}
	return p
}

// Recorder returns the underlying cross-platform screen recorder engine.
func (p *Provider) Recorder() *screenrec.Recorder { return p.recorder }

// History returns the persistent recording history store.
func (p *Provider) History() *screenrec.HistoryStore { return p.history }

// LiveAnnotations returns the shared live recording annotation layer.
func (p *Provider) LiveAnnotations() *screenrec.LiveAnnotationLayer { return p.annotations }

// SetController installs a custom recording controller (e.g. an out-of-process crash-isolated supervisor).
func (p *Provider) SetController(c Controller) {
	if c != nil {
		p.controller = c
	}
}

func (p *Provider) ctrl() Controller {
	if p.controller != nil {
		return p.controller
	}
	return &localController{prov: p}
}

// SetOverlayHost registers the native desktop live annotation overlay window host.
func (p *Provider) SetOverlayHost(h OverlayHost) { p.overlayHost = h }

// SetHUDHost registers the compact floating recording HUD host.
func (p *Provider) SetHUDHost(h RecordingHUDHost) { p.hudHost = h }

// SetRegionPicker registers an interactive full-screen region picker callback.
func (p *Provider) SetRegionPicker(fn func(onPicked func(image.Rectangle))) { p.regionPicker = fn }

// Manifest declares the Screen Recorder Studio feature.
func (p *Provider) Manifest() core.ToolManifest {
	return core.ToolManifest{
		ID:            "screenrec",
		Name:          "Screen Recorder Studio",
		NameZH:        "屏幕录制工作台",
		Description:   "Studio screen recorder with dual-track desktop+mic audio mixer, GPU/HEVC/x264 encoder, MKV auto-remux, replay buffer, and live annotations",
		DescriptionZH: "专业级屏幕录制工作台，支持桌面音频+麦克风双轨混音、GPU/HEVC/x264 编码、MKV 自动转 MP4、回放缓存与实时标注",
		Icon:          uikit.IconRecord,
		Features: []core.FeatureSpec{
			{
				Code:       "screenrec.studio",
				Title:      "Screen Recorder Studio",
				TitleZH:    "屏幕录制工作台",
				Subtitle:   "Record screen, window, or region to MKV/MP4/MOV/WebM/GIF with dual audio mixer, GPU encoder, and replay buffer",
				SubtitleZH: "录制全屏/窗口/区域为 MKV/MP4/MOV/WebM/GIF，支持桌面+麦克风混音、码率控制、自动转封装与回放缓存",
				Keywords:   []string{"record", "recorder", "screenrec", "studio", "gif", "video", "mkv", "replay", "screencast", "luping", "录屏", "录制", "屏幕录制", "回放缓存", "动态图"},
				Mode:       core.ModeWindow,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "record"},
					{Kind: core.TriggerKeyword, Keyword: "screenrec"},
					{Kind: core.TriggerKeyword, Keyword: "luping"},
				},
			},
		},
	}
}

// DynamicCandidates is unused for Screen Recorder.
func (p *Provider) DynamicCandidates(string, core.Payload) []core.Candidate { return nil }

// ExecuteInstant is unused for Screen Recorder.
func (p *Provider) ExecuteInstant(string, string, core.Payload, core.HostContext) bool { return false }

// OpenSession opens the Screen Recorder Studio window.
func (p *Provider) OpenSession(ctx core.SessionContext) core.ToolSession {
	return newScreenRecSession(p, ctx)
}

type screenRecSession struct {
	prov    *Provider
	ctx     core.SessionContext
	confirm *uikit.ConfirmController

	leftTabSig *ui.Signal[string] // "sources" | "encoder"

	// Capture source & display selection
	displayIdxSig *ui.Signal[int] // -1 = cursor display, >=0 = explicit display index
	modeSig       *ui.Signal[screencap.CaptureMode]
	formatSig     *ui.Signal[screenrec.OutputFormat]
	engineSig     *ui.Signal[string]
	fpsSig        *ui.Signal[int]
	qualitySig    *ui.Signal[screenrec.QualityPreset]
	delaySig      *ui.Signal[int]
	cursorSig     *ui.Signal[bool]
	hudSig        *ui.Signal[bool]

	// Studio encoder & scaling
	encoderSig    *ui.Signal[string]
	rateCtrlSig   *ui.Signal[string]
	crfSig        *ui.Signal[int]
	bitrateSig    *ui.Signal[int]
	keyframeSig   *ui.Signal[int]
	presetSig     *ui.Signal[string]
	resolutionSig *ui.Signal[string]
	scaleFltSig   *ui.Signal[string]
	autoRemuxSig  *ui.Signal[bool]
	replaySecSig  *ui.Signal[int]

	// Dual-track Audio Mixer
	sysAudioSig   *ui.Signal[bool]
	sysDevSig     *ui.Signal[string]
	sysGainSig    *ui.Signal[float64]
	micAudioSig   *ui.Signal[bool]
	micDevSig     *ui.Signal[string]
	micGainSig    *ui.Signal[float64]
	micNoiseSig   *ui.Signal[bool]
	audioCodecSig *ui.Signal[string]
	audioRateSig  *ui.Signal[int]
	audioBitrSig  *ui.Signal[int]

	audioMu     sync.RWMutex
	sysDevices  []screenrec.AudioDevice
	micDevices  []screenrec.AudioDevice
	audioRevSig *ui.Signal[uint64]

	// Region & output directory inputs (kept stable outside Dynamic loops)
	regXSig        *ui.Signal[string]
	regYSig        *ui.Signal[string]
	regWSig        *ui.Signal[string]
	regHSig        *ui.Signal[string]
	saveDirSig     *ui.Signal[string]
	backendsMu     sync.RWMutex
	backends       []screenrec.BackendStatus
	backendsRevSig *ui.Signal[uint64]

	snapSig     *ui.Signal[screenrec.StatusSnapshot]
	revSig      *ui.Signal[uint64]
	annRevSig   *ui.Signal[uint64]
	rightTabSig *ui.Signal[string]
	annToolSig  *ui.Signal[screencap.ToolKind]
	annColorSig *ui.Signal[color.NRGBA]

	annDragging   bool
	annDragStart  screencap.PointF
	annDragCurr   screencap.PointF
	annDragPoints []screencap.PointF
	annLastRect   ui.Rect
	padReady      bool
	padEl         ui.Element

	uiMu     sync.Mutex
	uiCtx    *ui.Context
	closed   bool
	stopTick chan struct{}
	stopOnce sync.Once
}

func newScreenRecSession(prov *Provider, ctx core.SessionContext) *screenRecSession {
	backends := screenrec.ProbeBackends()
	backendAvail := func(f screenrec.OutputFormat) bool {
		for _, b := range backends {
			if b.Format == f && b.Available {
				return true
			}
		}
		return false
	}

	rc := store.DefaultScreenRecConfig()
	saveDir := ""
	if prov.cfgStore != nil {
		cfg := prov.cfgStore.Get()
		saveDir = cfg.ScreenRecSaveDir
		rc = cfg.ScreenRec
	}
	defFmt := screenrec.OutputFormat(rc.DefaultFormat)
	if defFmt == "" {
		defFmt = screenrec.FormatMP4
	}
	if !backendAvail(defFmt) {
		defFmt = screenrec.FormatGIF
		if rc.DefaultFPS > 15 {
			rc.DefaultFPS = 12
		}
	}
	defSysAudio := rc.RecordSystemAudio || (rc.RecordAudio && !rc.RecordSystemAudio && !rc.RecordMicAudio)
	defMicAudio := rc.RecordMicAudio

	ctrl := prov.ctrl()
	ss := &screenRecSession{
		prov:           prov,
		ctx:            ctx,
		confirm:        uikit.NewConfirmController(),
		leftTabSig:     ui.NewSignal("sources"),
		displayIdxSig:  ui.NewSignal(-1),
		modeSig:        ui.NewSignal(screencap.ModeFullScreen),
		formatSig:      ui.NewSignal(defFmt),
		engineSig:      ui.NewSignal(rc.BackendPreference),
		fpsSig:         ui.NewSignal(max(2, rc.DefaultFPS)),
		qualitySig:     ui.NewSignal(screenrec.QualityPreset(rc.DefaultQuality)),
		delaySig:       ui.NewSignal(rc.DefaultDelaySec),
		cursorSig:      ui.NewSignal(rc.IncludeCursor),
		hudSig:         ui.NewSignal(rc.ShowFloatingHUD),
		encoderSig:     ui.NewSignal(nonEmptyOr(rc.VideoEncoder, "auto")),
		rateCtrlSig:    ui.NewSignal(nonEmptyOr(rc.RateControl, "crf")),
		crfSig:         ui.NewSignal(rc.CRF),
		bitrateSig:     ui.NewSignal(max(1000, rc.VideoBitrateKbps)),
		keyframeSig:    ui.NewSignal(rc.KeyframeSec),
		presetSig:      ui.NewSignal(nonEmptyOr(rc.EncoderPreset, "veryfast")),
		resolutionSig:  ui.NewSignal(nonEmptyOr(rc.OutputResolution, "native")),
		scaleFltSig:    ui.NewSignal(nonEmptyOr(rc.ScaleFilter, "bicubic")),
		autoRemuxSig:   ui.NewSignal(rc.AutoRemuxMP4),
		replaySecSig:   ui.NewSignal(rc.ReplayBufferSec),
		sysAudioSig:    ui.NewSignal(defSysAudio),
		sysDevSig:      ui.NewSignal(nonEmptyOr(rc.SystemAudioDevice, "default")),
		sysGainSig:     ui.NewSignal(rc.SystemAudioGainDB),
		micAudioSig:    ui.NewSignal(defMicAudio),
		micDevSig:      ui.NewSignal(nonEmptyOr(rc.MicAudioDevice, "default")),
		micGainSig:     ui.NewSignal(rc.MicAudioGainDB),
		micNoiseSig:    ui.NewSignal(rc.MicNoiseSuppress),
		audioCodecSig:  ui.NewSignal(nonEmptyOr(rc.AudioCodec, "aac")),
		audioRateSig:   ui.NewSignal(max(44100, rc.AudioSampleRate)),
		audioBitrSig:   ui.NewSignal(max(128, rc.AudioBitrateKbps)),
		audioRevSig:    ui.NewSignal[uint64](1),
		regXSig:        ui.NewSignal("0"),
		regYSig:        ui.NewSignal("0"),
		regWSig:        ui.NewSignal("1280"),
		regHSig:        ui.NewSignal("720"),
		saveDirSig:     ui.NewSignal(saveDir),
		backends:       backends,
		backendsRevSig: ui.NewSignal[uint64](1),
		snapSig:        ui.NewSignal(ctrl.Snapshot()),
		revSig:         ui.NewSignal[uint64](1),
		annRevSig:      ui.NewSignal[uint64](1),
		rightTabSig:    ui.NewSignal("history"),
		annToolSig:     ui.NewSignal(screencap.ToolPencil),
		annColorSig:    ui.NewSignal(color.NRGBA{R: 239, G: 68, B: 68, A: 255}),
		stopTick:       make(chan struct{}),
	}

	// Probe OS audio devices asynchronously so opening Studio is instant and never stalls UI startup.
	go ss.refreshAudioDevices()

	ctrl.SetCallbacks(
		func(snap screenrec.StatusSnapshot) {
			ss.dispatchUI(func() {
				ss.snapSig.Set(snap)
			})
		},
		func(entry screenrec.RecordingEntry, err error) {
			ss.dispatchUI(func() {
				snap := ctrl.Snapshot()
				ss.snapSig.Set(snap)
				ss.revSig.Set(ss.revSig.Peek() + 1)
				ss.annRevSig.Set(ss.annRevSig.Peek() + 1)
				if err != nil {
					ss.ctx.NotifyError(err.Error())
					return
				}
				if ss.ctx.Toast != nil && entry.FilePath != "" {
					ss.ctx.Toast(i18n.T("已保存视频: ", "Saved video: ") + filepath.Base(entry.FilePath))
				}
			})
		},
	)
	ctrl.SetAnnotationsOnChange(func() {
		ss.dispatchUI(func() {
			ss.annRevSig.Set(ss.annRevSig.Peek() + 1)
			ss.uiMu.Lock()
			ready := ss.padReady
			el := ss.padEl
			ss.uiMu.Unlock()
			if ready {
				el.Repaint()
			}
		})
	})

	go ss.pollElapsed()
	return ss
}

func nonEmptyOr(val, fallback string) string {
	if strings.TrimSpace(val) == "" {
		return fallback
	}
	return val
}

func (ss *screenRecSession) refreshAudioDevices() {
	defer func() { _ = recover() }()
	sysDevs, micDevs := screenrec.ListAudioDevices()
	ss.audioMu.Lock()
	ss.sysDevices = sysDevs
	ss.micDevices = micDevs
	ss.audioMu.Unlock()
	ss.uiMu.Lock()
	closed := ss.closed
	uc := ss.uiCtx
	ss.uiMu.Unlock()
	if closed || uc == nil {
		return
	}
	uc.Post(func() {
		defer func() { _ = recover() }()
		ss.uiMu.Lock()
		isClosed := ss.closed
		ss.uiMu.Unlock()
		if isClosed {
			return
		}
		ss.audioRevSig.Set(ss.audioRevSig.Peek() + 1)
	})
}

func (ss *screenRecSession) persistConfig() {
	if ss.prov.cfgStore == nil {
		return
	}
	_ = ss.prov.cfgStore.Update(func(c *store.Config) {
		c.ScreenRecSaveDir = strings.TrimSpace(ss.saveDirSig.Peek())
		c.ScreenRec.DefaultFormat = string(ss.formatSig.Peek())
		c.ScreenRec.DefaultFPS = ss.fpsSig.Peek()
		c.ScreenRec.DefaultQuality = string(ss.qualitySig.Peek())
		c.ScreenRec.DefaultDelaySec = ss.delaySig.Peek()
		c.ScreenRec.IncludeCursor = ss.cursorSig.Peek()
		c.ScreenRec.ShowFloatingHUD = ss.hudSig.Peek()
		c.ScreenRec.BackendPreference = ss.engineSig.Peek()
		c.ScreenRec.VideoEncoder = ss.encoderSig.Peek()
		c.ScreenRec.RateControl = ss.rateCtrlSig.Peek()
		c.ScreenRec.CRF = ss.crfSig.Peek()
		c.ScreenRec.VideoBitrateKbps = ss.bitrateSig.Peek()
		c.ScreenRec.KeyframeSec = ss.keyframeSig.Peek()
		c.ScreenRec.EncoderPreset = ss.presetSig.Peek()
		c.ScreenRec.OutputResolution = ss.resolutionSig.Peek()
		c.ScreenRec.ScaleFilter = ss.scaleFltSig.Peek()
		c.ScreenRec.AutoRemuxMP4 = ss.autoRemuxSig.Peek()
		c.ScreenRec.ReplayBufferSec = ss.replaySecSig.Peek()
		c.ScreenRec.RecordSystemAudio = ss.sysAudioSig.Peek()
		c.ScreenRec.SystemAudioDevice = ss.sysDevSig.Peek()
		c.ScreenRec.SystemAudioGainDB = ss.sysGainSig.Peek()
		c.ScreenRec.RecordMicAudio = ss.micAudioSig.Peek()
		c.ScreenRec.MicAudioDevice = ss.micDevSig.Peek()
		c.ScreenRec.MicAudioGainDB = ss.micGainSig.Peek()
		c.ScreenRec.MicNoiseSuppress = ss.micNoiseSig.Peek()
		c.ScreenRec.AudioCodec = ss.audioCodecSig.Peek()
		c.ScreenRec.AudioSampleRate = ss.audioRateSig.Peek()
		c.ScreenRec.AudioBitrateKbps = ss.audioBitrSig.Peek()
		c.ScreenRec.RecordAudio = c.ScreenRec.RecordSystemAudio || c.ScreenRec.RecordMicAudio
	})
}

func (ss *screenRecSession) pollElapsed() {
	defer func() { _ = recover() }()
	t := time.NewTicker(350 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ss.stopTick:
			return
		case <-t.C:
			snap := ss.prov.ctrl().Snapshot()
			if snap.State != screenrec.StateIdle {
				ss.dispatchUI(func() {
					ss.snapSig.Set(snap)
				})
			}
		}
	}
}

func (ss *screenRecSession) dispatchUI(fn func()) {
	ss.uiMu.Lock()
	closed := ss.closed
	uc := ss.uiCtx
	ss.uiMu.Unlock()
	if closed {
		return
	}
	safe := func() {
		defer func() { _ = recover() }()
		ss.uiMu.Lock()
		isClosed := ss.closed
		ss.uiMu.Unlock()
		if isClosed {
			return
		}
		fn()
	}
	if uc != nil {
		uc.Post(safe)
		return
	}
	desktop.RunOnMain(safe)
}

func (ss *screenRecSession) ManifestID() string  { return "screenrec" }
func (ss *screenRecSession) FeatureCode() string { return ss.ctx.FeatureCode }
func (ss *screenRecSession) Title() string {
	return i18n.T("屏幕录制工作台", "Screen Recorder Studio")
}
func (ss *screenRecSession) Icon() *ui.SVG                 { return uikit.IconRecord }
func (ss *screenRecSession) PreferredWidth() int           { return 1060 }
func (ss *screenRecSession) PreferredHeight() int          { return 700 }
func (ss *screenRecSession) HideDetachedSearchInput() bool { return true }

func (ss *screenRecSession) Close() {
	ss.uiMu.Lock()
	ss.closed = true
	ss.uiCtx = nil
	ss.padReady = false
	ss.uiMu.Unlock()
	ss.stopOnce.Do(func() { close(ss.stopTick) })
}

func (ss *screenRecSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{
			ID:       "start_stop",
			Title:    i18n.T("开始 / 停止录制", "Start / Stop Recording"),
			Shortcut: "Ctrl+R",
			Run: func() {
				if ss.prov.ctrl().Snapshot().State == screenrec.StateIdle {
					ss.startRecording(false)
				} else {
					go func() {
						defer func() { _ = recover() }()
						ss.prov.ctrl().Stop()
					}()
				}
			},
		},
		{
			ID:       "save_replay",
			Title:    i18n.T("保存回放片段", "Save Replay Clip"),
			Shortcut: "Ctrl+Shift+S",
			Run: func() {
				if ss.prov.ctrl().Snapshot().ReplayActive {
					ss.prov.ctrl().SaveReplay()
				}
			},
		},
	}
}

func (ss *screenRecSession) startRecording(forceReplay bool) {
	ss.persistConfig()

	rx, _ := strconv.Atoi(strings.TrimSpace(ss.regXSig.Peek()))
	ry, _ := strconv.Atoi(strings.TrimSpace(ss.regYSig.Peek()))
	rw, _ := strconv.Atoi(strings.TrimSpace(ss.regWSig.Peek()))
	rh, _ := strconv.Atoi(strings.TrimSpace(ss.regHSig.Peek()))
	if rw <= 0 {
		rw = 1280
	}
	if rh <= 0 {
		rh = 720
	}
	dir := strings.TrimSpace(ss.saveDirSig.Peek())

	var dispBounds image.Rectangle
	var multiDisp bool
	scaleFactor := 1.0
	displays := desktop.Screen.Displays()
	if len(displays) > 0 {
		multiDisp = len(displays) > 1
		selIdx := ss.displayIdxSig.Peek()
		var disp desktop.Display
		if selIdx >= 0 && selIdx < len(displays) {
			disp = displays[selIdx]
		} else {
			disp = desktop.Screen.DisplayNearestPoint(desktop.Screen.CursorScreenPoint())
		}
		if disp.Bounds.Width > 0 && disp.Bounds.Height > 0 {
			dispBounds = image.Rect(disp.Bounds.X, disp.Bounds.Y, disp.Bounds.X+disp.Bounds.Width, disp.Bounds.Y+disp.Bounds.Height)
		}
		if disp.ScaleFactor > 0 {
			scaleFactor = disp.ScaleFactor
		}
	}

	replaySec := 0
	if forceReplay {
		replaySec = ss.replaySecSig.Peek()
		if replaySec <= 0 {
			replaySec = 30
		}
	}

	recSys := ss.sysAudioSig.Peek()
	recMic := ss.micAudioSig.Peek()
	ctrl := ss.prov.ctrl()
	err := ctrl.Start(screenrec.RecordOptions{
		Mode:              ss.modeSig.Peek(),
		Region:            image.Rect(rx, ry, rx+rw, ry+rh),
		DisplayBounds:     dispBounds,
		MultiDisplay:      multiDisp,
		ScaleFactor:       scaleFactor,
		Format:            ss.formatSig.Peek(),
		FPS:               ss.fpsSig.Peek(),
		Quality:           ss.qualitySig.Peek(),
		DelaySec:          ss.delaySig.Peek(),
		IncludeCursor:     ss.cursorSig.Peek(),
		RecordAudio:       recSys || recMic,
		OutputDir:         dir,
		BackendPreference: ss.engineSig.Peek(),
		VideoEncoder:      ss.encoderSig.Peek(),
		RateControl:       ss.rateCtrlSig.Peek(),
		CRF:               ss.crfSig.Peek(),
		VideoBitrateKbps:  ss.bitrateSig.Peek(),
		KeyframeSec:       ss.keyframeSig.Peek(),
		EncoderPreset:     ss.presetSig.Peek(),
		OutputResolution:  ss.resolutionSig.Peek(),
		ScaleFilter:       ss.scaleFltSig.Peek(),
		AutoRemuxMP4:      ss.autoRemuxSig.Peek(),
		ReplayBufferSec:   replaySec,
		RecordSystemAudio: recSys,
		SystemAudioDevice: ss.sysDevSig.Peek(),
		SystemAudioGainDB: ss.sysGainSig.Peek(),
		RecordMicAudio:    recMic,
		MicAudioDevice:    ss.micDevSig.Peek(),
		MicAudioGainDB:    ss.micGainSig.Peek(),
		MicNoiseSuppress:  ss.micNoiseSig.Peek(),
		AudioSampleRate:   ss.audioRateSig.Peek(),
		AudioBitrateKbps:  ss.audioBitrSig.Peek(),
		AudioCodec:        ss.audioCodecSig.Peek(),
		HasLiveAnnotations: func() bool {
			items, vis, _ := ctrl.AnnotationsSnapshot()
			return vis && len(items) > 0
		},
	})
	if err != nil {
		ss.snapSig.Set(ctrl.Snapshot())
		ss.ctx.NotifyError(err.Error())
	}
}

func (ss *screenRecSession) pickRegionOnScreen() {
	if ss.prov.regionPicker == nil {
		return
	}
	ss.prov.regionPicker(func(r image.Rectangle) {
		r = r.Canon()
		if r.Dx() < 16 || r.Dy() < 16 {
			return
		}
		ss.dispatchUI(func() {
			ss.modeSig.Set(screencap.ModeRegion)
			ss.regXSig.Set(strconv.Itoa(r.Min.X))
			ss.regYSig.Set(strconv.Itoa(r.Min.Y))
			ss.regWSig.Set(strconv.Itoa(r.Dx()))
			ss.regHSig.Set(strconv.Itoa(r.Dy()))
			if ss.ctx.Toast != nil {
				ss.ctx.Toast(fmt.Sprintf("%s %d×%d @ (%d,%d)", i18n.T("已选定录制区域:", "Selected recording region:"), r.Dx(), r.Dy(), r.Min.X, r.Min.Y))
			}
		})
	})
}

func (ss *screenRecSession) remuxEntryAsync(ent screenrec.RecordingEntry) {
	go func() {
		defer func() { _ = recover() }()
		mp4Path, err := screenrec.RemuxToMP4(context.Background(), ent.FilePath)
		ss.dispatchUI(func() {
			if err != nil {
				ss.ctx.NotifyError(err.Error())
				return
			}
			var sz int64
			if st, stErr := os.Stat(mp4Path); stErr == nil {
				sz = st.Size()
			}
			ss.prov.history.Add(screenrec.RecordingEntry{
				ID:         fmt.Sprintf("remux-%d", time.Now().UnixNano()),
				FilePath:   mp4Path,
				Format:     screenrec.FormatMP4,
				Width:      ent.Width,
				Height:     ent.Height,
				FPS:        ent.FPS,
				DurationMS: ent.DurationMS,
				SizeBytes:  sz,
				Backend:    ent.Backend + "+remux",
				CreatedAt:  time.Now(),
			})
			ss.revSig.Set(ss.revSig.Peek() + 1)
			if ss.ctx.Toast != nil {
				ss.ctx.Toast(i18n.T("无损转封装完成: ", "Remuxed to MP4: ") + filepath.Base(mp4Path))
			}
		})
	}()
}

// Render builds the Screen Recorder Studio UI without rebuilding TextInputs or ScrollView on 350ms timer ticks.
func (ss *screenRecSession) Render() {
	ss.uiMu.Lock()
	ss.uiCtx = ui.Current()
	ss.uiMu.Unlock()

	ui.Column().Style(uikit.PageFill, s.Padding(10), s.Gap(8), s.Background(s.Palette.Background)).Children(func() {
		// 1. Top Live Status & Primary Transport Controls (only this strip ticks with snapSig)
		ui.Dynamic(func() {
			_ = i18n.LangSignal.Get()
			snap := ss.snapSig.Get()
			replayCfg := ss.replaySecSig.Get()
			isBusy := snap.State != screenrec.StateIdle
			isFinalizing := snap.State == screenrec.StateFinalizing
			ctrl := ss.prov.ctrl()

			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				ui.Row().Style(
					s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(10, 14), s.Gap(6), s.Align(s.Center), s.Wrap(true),
					s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(0),
				).Children(func() {
					var stateLabel string
					stateTone := components.ToneNeutral
					switch snap.State {
					case screenrec.StateCountdown:
						stateLabel = fmt.Sprintf("%s %ds", i18n.T("倒计时", "Countdown"), snap.CountdownLeft)
						stateTone = components.ToneWarning
					case screenrec.StatePicking:
						stateLabel = i18n.T("请在系统弹窗中选择窗口或屏幕…", "Select window/screen in system dialog…")
						stateTone = components.ToneAccent
					case screenrec.StateRecording:
						if snap.ReplayActive {
							stateLabel = fmt.Sprintf("↺ %s %s", i18n.T("回放缓存运行中", "REPLAY BUFFER"), formatDuration(snap.Elapsed))
							stateTone = components.ToneAccent
						} else {
							stateLabel = fmt.Sprintf("● REC %s · %d frames", formatDuration(snap.Elapsed), snap.FrameCount)
							stateTone = components.ToneDanger
						}
					case screenrec.StatePaused:
						stateLabel = fmt.Sprintf("❚❚ %s %s", i18n.T("已暂停", "PAUSED"), formatDuration(snap.Elapsed))
						stateTone = components.ToneWarning
					case screenrec.StateFinalizing:
						stateLabel = i18n.T("正在编码输出…", "Finalizing…")
						stateTone = components.ToneAccent
					default:
						stateLabel = i18n.T("就绪", "Ready")
						stateTone = components.ToneSuccess
					}
					uikit.StatusBadge(stateLabel, stateTone)
					if snap.Backend != "" {
						uikit.StatusBadge(snap.Backend, components.ToneNeutral)
					}
					if snap.ActiveEncoder != "" {
						uikit.StatusBadge(snap.ActiveEncoder, components.ToneAccent)
					}
					if snap.AudioSummary != "" {
						uikit.StatusBadge("♪ "+snap.AudioSummary, components.ToneSuccess)
					}
					ui.Box().Style(s.Grow(1))

					uikit.SecondaryButtonSM(i18n.T("悬浮标注层", "Live Overlay"), func() {
						if ss.prov.controller != nil || ss.prov.overlayHost != nil {
							go func() {
								defer func() { _ = recover() }()
								ctrl.ToggleOverlay()
							}()
						} else {
							ss.rightTabSig.Set("annotate")
						}
					})
					if !isBusy {
						uikit.PrimaryButtonSM(i18n.T("开始录制", "Start Recording"), func() { ss.startRecording(false) })
						repLabel := i18n.T("启动回放缓存", "Replay Buffer")
						if replayCfg > 0 {
							repLabel = fmt.Sprintf("%s (%ds)", i18n.T("启动回放", "Start Replay"), replayCfg)
						}
						uikit.SecondaryButtonSM(repLabel, func() { ss.startRecording(true) })
					} else {
						if snap.ReplayActive && !isFinalizing {
							uikit.PrimaryButtonSM(i18n.T("保存回放片段", "Save Replay"), func() {
								ctrl.SaveReplay()
							})
						}
						if snap.CanPauseResume && !isFinalizing {
							if snap.State == screenrec.StatePaused {
								uikit.SecondaryButtonSM(i18n.T("继续", "Resume"), func() { ctrl.Resume() })
							} else if snap.State == screenrec.StateRecording {
								uikit.SecondaryButtonSM(i18n.T("暂停", "Pause"), func() { ctrl.Pause() })
							}
						}
						stopLbl := i18n.T("停止并保存", "Stop & Save")
						if snap.ReplayActive {
							stopLbl = i18n.T("停止回放缓存", "Stop Replay")
						}
						uikit.Button(button.Options{
							Label:          stopLbl,
							Variant:        button.VariantPrimary,
							Size:           button.SizeSM,
							Disabled:       isFinalizing,
							DisabledReason: i18n.T("正在写入视频文件…", "Finalizing video output…"),
							OnClick: func() {
								go func() {
									defer func() { _ = recover() }()
									ctrl.Stop()
								}()
							},
						})
						cancelLbl := i18n.T("取消", "Cancel")
						if isFinalizing {
							cancelLbl = i18n.T("强制停止", "Force Stop")
						}
						uikit.DangerButtonSM(cancelLbl, func() {
							go func() {
								defer func() { _ = recover() }()
								ctrl.Cancel()
							}()
						})
					}
				})

				if snap.State == screenrec.StateIdle && strings.TrimSpace(snap.LastError) != "" {
					ui.Row().Style(
						s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(8, 12), s.Gap(8), s.Align(s.Center),
						s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Danger), s.Radius(0),
					).Children(func() {
						ui.Text(i18n.T("上次录制失败：", "Last recording error: ")+snap.LastError).
							Style(s.Grow(1), s.FontSize(11), s.TextColor(s.Palette.Danger))
						if ss.formatSig.Peek() != screenrec.FormatGIF {
							uikit.ChipButton(i18n.T("改用内置 GIF", "Switch to Built-in GIF"), "", false, func() {
								ss.formatSig.Set(screenrec.FormatGIF)
							})
						}
					})
				}
			})
		})

		// 2. Main 2-Column Workspace: Left Studio Settings Deck, Right History / Live Annotate Deck
		ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(10)).Children(func() {
			// Left Configuration Deck (static container keeping ScrollView & TextInputs stable while recording)
			ui.Column().Style(
				s.Width(470), s.NoShrink(true), s.Height(s.Fill), s.Padding(12), s.Gap(8),
				s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(0),
			).Children(func() {
				// Left sub-tab selector (Sources & Audio Mixer vs Encoder & Output)
				ui.Dynamic(func() {
					_ = i18n.LangSignal.Get()
					lt := ss.leftTabSig.Get()
					ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
						uikit.ChipButton(i18n.T("采集源与混音器", "Sources & Audio Mixer"), "", lt != "encoder", func() { ss.leftTabSig.Set("sources") })
						uikit.ChipButton(i18n.T("编码器与输出设置", "Encoder & Output"), "", lt == "encoder", func() { ss.leftTabSig.Set("encoder") })
					})
				})

				// Scrollable settings area (outer ScrollView stays mounted across option changes)
				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
					ui.Dynamic(func() {
						_ = i18n.LangSignal.Get()
						lt := ss.leftTabSig.Get()
						if lt == "encoder" {
							ss.renderEncoderSettings()
						} else {
							ss.renderSourcesAndAudioMixer()
						}
					})
				})

				// Stable Region coordinate inputs (never destroyed while typing or recording)
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Dynamic(func() {
						_ = i18n.LangSignal.Get()
						ui.Text(i18n.T("自定义区域坐标 (X / Y / W / H)", "Region Coordinates (X / Y / W / H)")).
							Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					})
					ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(6)).Children(func() {
						ui.TextInput(ss.regXSig).Placeholder("X").Style(s.Grow(1), s.Height(26), uikit.SquareInput)
						ui.TextInput(ss.regYSig).Placeholder("Y").Style(s.Grow(1), s.Height(26), uikit.SquareInput)
						ui.TextInput(ss.regWSig).Placeholder("W").Style(s.Grow(1), s.Height(26), uikit.SquareInput)
						ui.TextInput(ss.regHSig).Placeholder("H").Style(s.Grow(1), s.Height(26), uikit.SquareInput)
					})
				})

				// Stable Save Folder input (never destroyed while typing or recording)
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Dynamic(func() {
						_ = i18n.LangSignal.Get()
						ui.Text(i18n.T("保存目录（留空使用系统视频目录）", "Output Folder (blank = default Videos)")).
							Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					})
					ui.TextInput(ss.saveDirSig).Placeholder("~/Videos/myL4uncher").Style(s.Width(s.Fill), s.Height(28), uikit.SquareInput)
				})
			})

			// Right History & Live Annotation Column (decoupled from 350ms timer ticks)
			ui.Column().Style(
				s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Padding(12), s.Gap(8),
				s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(0),
			).Children(func() {
				ui.Dynamic(func() {
					_ = i18n.LangSignal.Get()
					_ = ss.revSig.Get()
					_ = ss.annRevSig.Get()
					rightTab := ss.rightTabSig.Get()

					entries := ss.prov.history.List()
					annItems, _, _ := ss.prov.ctrl().AnnotationsSnapshot()

					ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
						uikit.ChipButton(i18n.T("录制历史", "History"), "", rightTab != "annotate", func() { ss.rightTabSig.Set("history") })
						uikit.ChipButton(i18n.T("录制中标注", "Live Annotate"), "", rightTab == "annotate", func() { ss.rightTabSig.Set("annotate") })
						ui.Box().Style(s.Grow(1))
						if rightTab == "annotate" {
							uikit.StatusBadge(fmt.Sprintf("%d", len(annItems)), components.ToneAccent)
						} else {
							uikit.StatusBadge(fmt.Sprintf("%d", len(entries)), components.ToneNeutral)
						}
					})
				})

				ui.Dynamic(func() {
					_ = i18n.LangSignal.Get()
					rightTab := ss.rightTabSig.Get()

					if rightTab == "annotate" {
						ss.renderLiveAnnotatePane()
						return
					}

					_ = ss.revSig.Get()
					entries := ss.prov.history.List()
					if len(entries) == 0 {
						ui.Text(i18n.T("暂无录制文件，点击上方「开始录制」或「启动回放缓存」开始。", "No recordings yet. Click Start Recording or Replay Buffer above.")).
							Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						return
					}
					ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							for _, e := range entries {
								ent := e
								ui.Column().Style(uikit.CardBox, s.Padding(10), s.Gap(5)).Children(func() {
									ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
										ui.Text(filepath.Base(ent.FilePath)).Style(s.FontSize(12), s.FontWeight(s.Semibold))
										ui.Box().Style(s.Grow(1))
										uikit.StatusBadge(strings.ToUpper(string(ent.Format)), components.ToneAccent)
									})

									meta := fmt.Sprintf("%dx%d · %dfps · %.1fs · %s · %s",
										ent.Width, ent.Height, ent.FPS, float64(ent.DurationMS)/1000.0, formatBytes(ent.SizeBytes), ent.Backend)
									ui.Text(meta).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))

									ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
										uikit.SecondaryButtonSM(i18n.T("打开", "Open"), func() {
											_ = desktop.Shell.OpenPath(ent.FilePath)
										})
										uikit.ChipButton(i18n.T("定位文件", "Reveal"), "", false, func() {
											desktop.Shell.ShowItemInFolder(ent.FilePath)
										})
										ext := strings.ToLower(filepath.Ext(ent.FilePath))
										if ext == ".mkv" || ext == ".mov" {
											uikit.ChipButton(i18n.T("转封装 MP4", "Remux MP4"), "", false, func() {
												ss.remuxEntryAsync(ent)
											})
										}
										uikit.ChipButton(i18n.T("复制路径", "Copy Path"), "", false, func() {
											if ss.ctx.CopyText != nil {
												ss.ctx.CopyText(ent.FilePath)
											}
											if ss.ctx.Toast != nil {
												ss.ctx.Toast(i18n.T("已复制文件路径", "Copied file path"))
											}
										})
										uikit.DangerButtonSM(i18n.T("删除", "Delete"), func() {
											delID := ent.ID
											delName := filepath.Base(ent.FilePath)
											ss.confirm.Ask(uikit.ConfirmRequest{
												Title:        i18n.T("删除录制文件？", "Delete recording file?"),
												Message:      i18n.T("将从磁盘与历史列表中移除：", "This will permanently remove from disk and history: ") + delName,
												ConfirmLabel: i18n.T("删除", "Delete"),
												CancelLabel:  i18n.T("取消", "Cancel"),
												Severity:     dialog.SeverityDanger,
												OnConfirm: func() {
													ss.prov.history.Delete(delID, true)
													ss.revSig.Set(ss.revSig.Peek() + 1)
												},
											})
										})
									})
								})
							}
						})
					})
				})
			})
		})
	})

	ss.confirm.Mount()
}

func (ss *screenRecSession) renderSourcesAndAudioMixer() {
	mode := ss.modeSig.Get()
	dispIdx := ss.displayIdxSig.Get()
	incCursor := ss.cursorSig.Get()
	showHUD := ss.hudSig.Get()
	delay := ss.delaySig.Get()
	sysOn := ss.sysAudioSig.Get()
	sysDev := ss.sysDevSig.Get()
	sysGain := ss.sysGainSig.Get()
	micOn := ss.micAudioSig.Get()
	micDev := ss.micDevSig.Get()
	micGain := ss.micGainSig.Get()
	micNoise := ss.micNoiseSig.Get()
	audioCodec := ss.audioCodecSig.Get()
	audioRate := ss.audioRateSig.Get()
	audioBitr := ss.audioBitrSig.Get()
	_ = ss.audioRevSig.Get()

	ss.audioMu.RLock()
	sysDevs := append([]screenrec.AudioDevice(nil), ss.sysDevices...)
	micDevs := append([]screenrec.AudioDevice(nil), ss.micDevices...)
	ss.audioMu.RUnlock()

	isBusy := ss.prov.ctrl().Snapshot().State != screenrec.StateIdle
	waylandPortal := screenrec.IsWaylandPortalAvailable()

	ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(0, 2)).Children(func() {
		// Video Source Mode
		ui.Text(i18n.T("视频源与捕获模式", "Video Capture Source")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
		ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(6), s.Wrap(true)).Children(func() {
			winZH, winEN := "活动窗口", "Active Window"
			if waylandPortal {
				winZH, winEN = "选择窗口 (系统弹窗)", "Pick Window (Portal)"
			}
			modes := []struct {
				m  screencap.CaptureMode
				zh string
				en string
			}{
				{screencap.ModeFullScreen, "全屏 / 显示器", "Display"},
				{screencap.ModeActiveWindow, winZH, winEN},
				{screencap.ModeRegion, "自定义区域", "Region"},
			}
			for _, item := range modes {
				cm := item.m
				v := button.VariantSecondary
				if mode == cm {
					v = button.VariantPrimary
				}
				uikit.Button(button.Options{
					Label:          i18n.T(item.zh, item.en),
					Variant:        v,
					Size:           button.SizeSM,
					Disabled:       isBusy,
					DisabledReason: i18n.T("录制过程中不可修改", "Locked while recording"),
					OnClick:        func() { ss.modeSig.Set(cm) },
				})
			}
			if ss.prov.regionPicker != nil {
				uikit.SecondaryButtonSM(i18n.T("框选区域", "Pick Region"), ss.pickRegionOnScreen)
			}
		})

		// Multi-Display Picker when multiple displays are connected
		var displays []desktop.Display
		if desktop.App.IsReady() {
			displays = desktop.Screen.Displays()
		}
		if len(displays) > 1 && mode == screencap.ModeFullScreen {
			ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
				uikit.ChipButton(i18n.T("跟随光标屏", "Cursor Display"), "", dispIdx < 0, func() { ss.displayIdxSig.Set(-1) })
				for i, d := range displays {
					idx := i
					lbl := fmt.Sprintf("#%d (%dx%d)", i+1, d.Bounds.Width, d.Bounds.Height)
					uikit.ChipButton(lbl, "", dispIdx == idx, func() { ss.displayIdxSig.Set(idx) })
				}
			})
		}

		if mode == screencap.ModeRegion {
			ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4)).Children(func() {
				for _, pre := range [][2]string{{"800", "600"}, {"1280", "720"}, {"1920", "1080"}} {
					pw, ph := pre[0], pre[1]
					uikit.ChipButton(pw+"×"+ph, "", false, func() {
						ss.regWSig.Set(pw)
						ss.regHSig.Set(ph)
					})
				}
			})
		}

		// Quick capture toggles & countdown
		ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
			for _, d := range []int{0, 3, 5} {
				dv := d
				uikit.ChipButton(fmt.Sprintf("%s %ds", i18n.T("倒计时", "Delay"), dv), "", delay == dv, func() {
					ss.delaySig.Set(dv)
					ss.persistConfig()
				})
			}
			uikit.ChipButton(i18n.T("录制光标", "Cursor"), "", incCursor, func() {
				ss.cursorSig.Set(!incCursor)
				ss.persistConfig()
			})
			uikit.ChipButton(i18n.T("浮动控制条", "Floating HUD"), "", showHUD, func() {
				ss.hudSig.Set(!showHUD)
				ss.persistConfig()
			})
		})

		// Dual-Track Studio Audio Mixer
		ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(i18n.T("混音器 (桌面音频 + 麦克风)", "Studio Audio Mixer (Desktop + Mic)")).
				Style(s.FontSize(12), s.FontWeight(s.Semibold))
			ui.Box().Style(s.Grow(1))
			uikit.ChipButton(i18n.T("刷新设备", "Refresh"), "", false, func() {
				go ss.refreshAudioDevices()
			})
		})

		// Track 1: Desktop / System Loopback Audio
		ui.Column().Style(uikit.CardBox, s.Padding(8), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
				uikit.ChipButton(i18n.T("桌面音频", "Desktop Audio"), "", sysOn, func() {
					ss.sysAudioSig.Set(!sysOn)
					ss.persistConfig()
				})
				ui.Box().Style(s.Grow(1))
				for _, g := range []float64{-12, -6, 0, 6} {
					gv := g
					lbl := fmt.Sprintf("%+.0fdB", gv)
					if gv == 0 {
						lbl = "0dB"
					}
					uikit.ChipButton(lbl, "", int(sysGain) == int(gv), func() {
						ss.sysGainSig.Set(gv)
						ss.persistConfig()
					})
				}
			})
			if sysOn {
				ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
					uikit.ChipButton(i18n.T("默认输出监听", "Default Output"), "", sysDev == "" || sysDev == "default", func() {
						ss.sysDevSig.Set("default")
						ss.persistConfig()
					})
					for _, dev := range sysDevs {
						d := dev
						name := truncateLabel(d.Name, 26)
						uikit.ChipButton(name, "", sysDev == d.ID, func() {
							ss.sysDevSig.Set(d.ID)
							ss.persistConfig()
						})
					}
				})
			}
		})

		// Track 2: Microphone Input + Noise Suppression
		ui.Column().Style(uikit.CardBox, s.Padding(8), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				uikit.ChipButton(i18n.T("麦克风", "Microphone"), "", micOn, func() {
					ss.micAudioSig.Set(!micOn)
					ss.persistConfig()
				})
				uikit.ChipButton(i18n.T("人声降噪", "Denoise"), "", micNoise, func() {
					ss.micNoiseSig.Set(!micNoise)
					ss.persistConfig()
				})
				ui.Box().Style(s.Grow(1))
				for _, g := range []float64{-6, 0, 6, 12} {
					gv := g
					lbl := fmt.Sprintf("%+.0fdB", gv)
					if gv == 0 {
						lbl = "0dB"
					}
					uikit.ChipButton(lbl, "", int(micGain) == int(gv), func() {
						ss.micGainSig.Set(gv)
						ss.persistConfig()
					})
				}
			})
			if micOn {
				ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
					uikit.ChipButton(i18n.T("默认麦克风", "Default Mic"), "", micDev == "" || micDev == "default", func() {
						ss.micDevSig.Set("default")
						ss.persistConfig()
					})
					for _, dev := range micDevs {
						d := dev
						name := truncateLabel(d.Name, 26)
						uikit.ChipButton(name, "", micDev == d.ID, func() {
							ss.micDevSig.Set(d.ID)
							ss.persistConfig()
						})
					}
				})
			}
		})

		// Audio Codec / Sample Rate / Bitrate
		if sysOn || micOn {
			ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
				for _, ac := range []string{"aac", "opus", "flac"} {
					v := ac
					uikit.ChipButton(strings.ToUpper(v), "", audioCodec == v, func() {
						ss.audioCodecSig.Set(v)
						ss.persistConfig()
					})
				}
				for _, sr := range []int{48000, 44100} {
					v := sr
					uikit.ChipButton(fmt.Sprintf("%.1fkHz", float64(v)/1000.0), "", audioRate == v, func() {
						ss.audioRateSig.Set(v)
						ss.persistConfig()
					})
				}
				for _, br := range []int{128, 192, 256, 320} {
					v := br
					uikit.ChipButton(fmt.Sprintf("%dk", v), "", audioBitr == v, func() {
						ss.audioBitrSig.Set(v)
						ss.persistConfig()
					})
				}
			})
		}
	})
}

func (ss *screenRecSession) renderEncoderSettings() {
	format := ss.formatSig.Get()
	enginePref := ss.engineSig.Get()
	fps := ss.fpsSig.Get()
	qual := ss.qualitySig.Get()
	encoder := ss.encoderSig.Get()
	rateCtrl := ss.rateCtrlSig.Get()
	crf := ss.crfSig.Get()
	bitrate := ss.bitrateSig.Get()
	keySec := ss.keyframeSig.Get()
	preset := ss.presetSig.Get()
	resSpec := ss.resolutionSig.Get()
	scaleFlt := ss.scaleFltSig.Get()
	autoRemux := ss.autoRemuxSig.Get()
	replaySec := ss.replaySecSig.Get()
	_ = ss.backendsRevSig.Get()

	ss.backendsMu.RLock()
	backends := append([]screenrec.BackendStatus(nil), ss.backends...)
	ss.backendsMu.RUnlock()

	isBusy := ss.prov.ctrl().Snapshot().State != screenrec.StateIdle
	waylandPortal := screenrec.IsWaylandPortalAvailable()

	ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(0, 2)).Children(func() {
		// Output container format
		ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(i18n.T("封装格式 (MKV 防损坏推荐)", "Container Format")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
			ui.Box().Style(s.Grow(1))
			uikit.ChipButton(i18n.T("重新检测", "Re-probe"), "", false, func() {
				probed := screenrec.ProbeBackends()
				ss.backendsMu.Lock()
				ss.backends = probed
				ss.backendsMu.Unlock()
				ss.backendsRevSig.Set(ss.backendsRevSig.Peek() + 1)
			})
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
			for _, bk := range backends {
				f := bk.Format
				lbl := strings.ToUpper(string(f))
				if f == screenrec.FormatGIF {
					lbl = "GIF"
				}
				v := button.VariantSecondary
				if format == f {
					v = button.VariantPrimary
				}
				uikit.Button(button.Options{
					Label:          lbl,
					Variant:        v,
					Size:           button.SizeSM,
					Disabled:       isBusy,
					DisabledReason: i18n.T("录制过程中不可修改", "Locked while recording"),
					OnClick: func() {
						ss.formatSig.Set(f)
						ss.persistConfig()
					},
				})
			}
			if format == screenrec.FormatMKV {
				uikit.ChipButton(i18n.T("录完自动转 MP4", "Auto-Remux MP4"), "", autoRemux, func() {
					ss.autoRemuxSig.Set(!autoRemux)
					ss.persistConfig()
				})
			}
		})

		for _, bk := range backends {
			if bk.Format == format {
				tone := components.ToneSuccess
				detail := bk.Detail
				if bk.Format == screenrec.FormatGIF {
					detail = i18n.T("内置 GIF 录制引擎（免外部编码器，支持暂停与实时标注）", "Built-in GIF recorder (no external encoder, supports pause & live annotations)")
				} else if !bk.Available {
					tone = components.ToneWarning
					detail = i18n.T("未检测到可用视频编码器，请安装 gstreamer pipewiresrc 或 ffmpeg", bk.Detail)
				} else if bk.Backend == "portal-pipewire" {
					detail = i18n.T("已就绪 · Wayland Portal + PipeWire Studio 管线", "Ready · Native Wayland Portal + PipeWire Studio")
				} else {
					detail = i18n.T("已就绪 · 编码后端: ", "Ready · Encoder: ") + bk.Backend
				}
				uikit.StatusBadge(detail, tone)
			}
		}

		// Video Encoder selection
		ui.Text(i18n.T("视频编码器与预设", "Video Encoder & Preset")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
		ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
			encs := []struct {
				val string
				lbl string
			}{
				{"auto", i18n.T("自动 GPU", "Auto GPU")},
				{"gpu", "GPU H.264"},
				{"x264", "x264 CPU"},
				{"hevc", "HEVC H.265"},
				{"vp9", "VP9"},
			}
			for _, e := range encs {
				ev := e.val
				uikit.ChipButton(e.lbl, "", encoder == ev, func() {
					ss.encoderSig.Set(ev)
					ss.persistConfig()
				})
			}
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
			for _, p := range []string{"ultrafast", "veryfast", "fast", "medium"} {
				pv := p
				uikit.ChipButton(pv, "", preset == pv, func() {
					ss.presetSig.Set(pv)
					ss.persistConfig()
				})
			}
			for _, kf := range []int{0, 1, 2, 5} {
				kv := kf
				lbl := i18n.T("关键帧自动", "KF Auto")
				if kv > 0 {
					lbl = fmt.Sprintf("KF %ds", kv)
				}
				uikit.ChipButton(lbl, "", keySec == kv, func() {
					ss.keyframeSig.Set(kv)
					ss.persistConfig()
				})
			}
		})

		// Rate Control (CRF / CBR / VBR)
		ui.Text(i18n.T("码率控制与画质", "Rate Control & Bitrate")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
		ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
			for _, rc := range []string{"crf", "cbr", "vbr"} {
				v := rc
				uikit.ChipButton(strings.ToUpper(v), "", rateCtrl == v, func() {
					ss.rateCtrlSig.Set(v)
					ss.persistConfig()
				})
			}
			quals := []struct {
				q  screenrec.QualityPreset
				zh string
				en string
			}{
				{screenrec.QualityLow, "低", "Low"},
				{screenrec.QualityMedium, "标准", "Medium"},
				{screenrec.QualityHigh, "高画质", "High"},
			}
			for _, q := range quals {
				qv := q.q
				uikit.ChipButton(i18n.T(q.zh, q.en), "", qual == qv, func() {
					ss.qualitySig.Set(qv)
					ss.crfSig.Set(0)
					ss.persistConfig()
				})
			}
		})

		if rateCtrl == "crf" {
			ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
				for _, c := range []int{0, 16, 20, 23, 28} {
					cv := c
					lbl := i18n.T("CRF 预设", "CRF Auto")
					if cv > 0 {
						lbl = fmt.Sprintf("CRF %d", cv)
					}
					uikit.ChipButton(lbl, "", crf == cv, func() {
						ss.crfSig.Set(cv)
						ss.persistConfig()
					})
				}
			})
		} else {
			ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
				for _, br := range []int{2500, 4000, 6000, 10000, 16000} {
					bv := br
					uikit.ChipButton(fmt.Sprintf("%d kbps", bv), "", bitrate == bv, func() {
						ss.bitrateSig.Set(bv)
						ss.persistConfig()
					})
				}
			})
		}

		// Resolution Scaling + FPS
		ui.Text(i18n.T("输出分辨率与帧率 (FPS)", "Output Scaling & FPS")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
		ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
			resPresets := []struct {
				val string
				lbl string
			}{
				{"native", i18n.T("原生", "Native")},
				{"2560x1440", "1440p"},
				{"1920x1080", "1080p"},
				{"1280x720", "720p"},
				{"854x480", "480p"},
			}
			for _, rp := range resPresets {
				rv := rp.val
				uikit.ChipButton(rp.lbl, "", resSpec == rv, func() {
					ss.resolutionSig.Set(rv)
					ss.persistConfig()
				})
			}
			if resSpec != "" && resSpec != "native" {
				for _, flt := range []string{"bicubic", "lanczos", "bilinear"} {
					fv := flt
					uikit.ChipButton(fv, "", scaleFlt == fv, func() {
						ss.scaleFltSig.Set(fv)
						ss.persistConfig()
					})
				}
			}
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
			for _, v := range []int{15, 24, 30, 60, 120} {
				fv := v
				uikit.ChipButton(fmt.Sprintf("%d fps", fv), "", fps == fv, func() {
					ss.fpsSig.Set(fv)
					ss.persistConfig()
				})
			}
		})

		// Rolling Replay Buffer
		ui.Text(i18n.T("回放缓存时长 (随时保存过去 N 秒)", "Replay Buffer Window")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
		ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
			for _, sec := range []int{0, 15, 30, 60, 120} {
				sv := sec
				lbl := i18n.T("关闭", "Off")
				if sv > 0 {
					lbl = fmt.Sprintf("%ds", sv)
				}
				uikit.ChipButton(lbl, "", replaySec == sv, func() {
					ss.replaySecSig.Set(sv)
					ss.persistConfig()
				})
			}
		})

		if waylandPortal {
			ui.Text(i18n.T("Wayland 捕获管线", "Wayland Capture Pipeline")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
			ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
				engines := []struct {
					val string
					zh  string
					en  string
				}{
					{"", "自动 (Wayland Portal)", "Auto (Wayland Portal)"},
					{"portal-pipewire", "系统弹窗 (PipeWire)", "System Picker (PipeWire)"},
					{"ffmpeg-pipe", "帧管线 (实时标注)", "Frame Pipe (Live Annotate)"},
				}
				for _, eng := range engines {
					ev := eng.val
					uikit.ChipButton(i18n.T(eng.zh, eng.en), "", enginePref == ev, func() {
						if !isBusy {
							ss.engineSig.Set(ev)
							ss.persistConfig()
						}
					})
				}
			})
		}
	})
}

func truncateLabel(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes-1]) + "…"
}

func (ss *screenRecSession) renderLiveAnnotatePane() {
	var padEl ui.Element
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(8)).Children(func() {
		ui.Dynamic(func() {
			_ = i18n.LangSignal.Get()
			_ = ss.annRevSig.Get()
			tool := ss.annToolSig.Get()
			_ = ss.annColorSig.Get()
			ctrl := ss.prov.ctrl()
			_, vis, _ := ctrl.AnnotationsSnapshot()

			ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true), s.Align(s.Center)).Children(func() {
				tools := []struct {
					k  screencap.ToolKind
					zh string
					en string
				}{
					{screencap.ToolPencil, "画笔", "Pen"},
					{screencap.ToolArrow, "箭头", "Arr"},
					{screencap.ToolRect, "矩形", "Rect"},
					{screencap.ToolEllipse, "椭圆", "Oval"},
					{screencap.ToolMarker, "荧光", "Mark"},
					{screencap.ToolNumber, "序号", "123"},
				}
				for _, t := range tools {
					tk := t.k
					uikit.ChipButton(i18n.T(t.zh, t.en), "", tool == tk, func() { ss.annToolSig.Set(tk) })
				}
				for _, sw := range []color.NRGBA{
					{R: 239, G: 68, B: 68, A: 255},
					{R: 245, G: 158, B: 11, A: 255},
					{R: 34, G: 197, B: 94, A: 255},
					{R: 56, G: 189, B: 248, A: 255},
				} {
					sc := sw
					ui.Box().Style(
						s.Width(16), s.Height(16), s.Radius(0),
						s.Background(s.RGB(sc.R, sc.G, sc.B)),
						s.BorderWidth(1), s.BorderColor(s.Palette.Border),
					).OnClick(func() { ss.annColorSig.Set(sc) })
				}
				uikit.ChipButton(i18n.T("显示", "Show"), "", vis, func() {
					ctrl.SetAnnotationsVisible(!vis)
					ss.annRevSig.Set(ss.annRevSig.Peek() + 1)
					padEl.Repaint()
				})
				uikit.ChipButton(i18n.T("撤销", "Undo"), "", false, func() {
					if ctrl.UndoAnnotation() {
						ss.annRevSig.Set(ss.annRevSig.Peek() + 1)
						padEl.Repaint()
					}
				})
				uikit.ChipButton(i18n.T("清空", "Clear"), "", false, func() {
					ctrl.ClearAnnotations()
					ss.annRevSig.Set(ss.annRevSig.Peek() + 1)
					padEl.Repaint()
				})
			})
		})

		ui.Text(i18n.T("在下方画板或「悬浮标注层」绘制的标注将实时叠加到录制画面中；停止或取消录制时自动清空并回收标注层。", "Annotations drawn below or on the desktop overlay composite live onto recorded frames and are automatically cleared when recording stops.")).
			Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))

		// Stable pure-vector pad (never recreated on pointer release or annotation updates)
		padEl = ui.Box().
			Label("Screen Recorder Live Annotation Pad").
			OnPointer(func(ev ui.PointerEvent) {
				defer func() { _ = recover() }()
				if ss.annLastRect.W <= 0 || ss.annLastRect.H <= 0 {
					return
				}
				ctrl := ss.prov.ctrl()
				tool := ss.annToolSig.Peek()
				col := ss.annColorSig.Peek()
				nx := float64(ev.X) / float64(ss.annLastRect.W)
				ny := float64(ev.Y) / float64(ss.annLastRect.H)
				pt := screencap.PointF{X: nx, Y: ny}
				switch ev.Kind {
				case ui.PointerPress:
					if ev.Button != 0 {
						return
					}
					if tool == screencap.ToolNumber {
						ctrl.AddAnnotation(screencap.Annotation{
							Tool:        screencap.ToolNumber,
							X:           nx,
							Y:           ny,
							Color:       screencap.FromNRGBA(col),
							StrokeWidth: 22,
							FontScale:   2,
						})
						ss.annRevSig.Set(ss.annRevSig.Peek() + 1)
						padEl.Repaint()
						return
					}
					ss.annDragging = true
					ss.annDragStart = pt
					ss.annDragCurr = pt
					ss.annDragPoints = []screencap.PointF{pt}
					padEl.Repaint()
				case ui.PointerMove:
					if !ss.annDragging {
						return
					}
					ss.annDragCurr = pt
					if tool == screencap.ToolPencil {
						ss.annDragPoints = append(ss.annDragPoints, pt)
					}
					padEl.Repaint()
				case ui.PointerCancel:
					ss.annDragging = false
					ss.annDragPoints = nil
					padEl.Repaint()
				case ui.PointerRelease:
					if !ss.annDragging {
						return
					}
					ss.annDragging = false
					ann := screencap.Annotation{
						Tool:           tool,
						X:              ss.annDragStart.X,
						Y:              ss.annDragStart.Y,
						W:              ss.annDragCurr.X - ss.annDragStart.X,
						H:              ss.annDragCurr.Y - ss.annDragStart.Y,
						Color:          screencap.FromNRGBA(col),
						StrokeWidth:    3.5,
						ArrowStyle:     screencap.ArrowClassic,
						ArrowDirection: screencap.ArrowForward,
						BrushShape:     screencap.BrushRect,
					}
					if tool == screencap.ToolArrow {
						ann.Points = []screencap.PointF{ss.annDragStart, ss.annDragCurr}
					} else if tool == screencap.ToolPencil {
						ann.Points = append([]screencap.PointF(nil), ss.annDragPoints...)
					}
					ss.annDragPoints = nil
					ctrl.AddAnnotation(ann)
					ss.annRevSig.Set(ss.annRevSig.Peek() + 1)
					padEl.Repaint()
				}
			}).
			Draw(func(p *ui.Painter, r ui.Rect) {
				defer func() { _ = recover() }()
				ss.annLastRect = r
				p.Fill(r, s.RGB(24, 28, 38), 0)
				items, vis, _ := ss.prov.ctrl().AnnotationsSnapshot()
				uikit.DrawNormalizedAnnotations(
					p, r, items, vis,
					ss.annDragging, ss.annToolSig.Peek(), ss.annColorSig.Peek(),
					ss.annDragStart, ss.annDragCurr, ss.annDragPoints,
				)
			}).
			Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(240), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(0))

		ss.uiMu.Lock()
		ss.padEl = padEl
		ss.padReady = true
		ss.uiMu.Unlock()
	})
}

func formatDuration(d time.Duration) string {
	sec := int(d.Seconds())
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}

func formatBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
