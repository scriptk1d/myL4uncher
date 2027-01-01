package screenrec

import (
	"fmt"
	"image"
	"image/color"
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
	prov *Provider
}

func (l *localController) Start(opts screenrec.RecordOptions) error {
	return l.prov.recorder.Start(opts)
}
func (l *localController) Pause() bool                        { return l.prov.recorder.Pause() }
func (l *localController) Resume() bool                       { return l.prov.recorder.Resume() }
func (l *localController) Stop()                              { l.prov.recorder.Stop() }
func (l *localController) Cancel()                            { l.prov.recorder.Cancel() }
func (l *localController) Snapshot() screenrec.StatusSnapshot { return l.prov.recorder.Snapshot() }
func (l *localController) SetCallbacks(onState func(screenrec.StatusSnapshot), onFinished func(screenrec.RecordingEntry, error)) {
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
func (l *localController) UndoAnnotation() bool          { return l.prov.annotations.Undo() }
func (l *localController) RedoAnnotation() bool          { return l.prov.annotations.Redo() }
func (l *localController) ClearAnnotations()             { l.prov.annotations.Clear() }
func (l *localController) SetAnnotationsVisible(v bool)  { l.prov.annotations.SetVisible(v) }
func (l *localController) AnnotationsSnapshot() ([]screencap.Annotation, bool, bool) {
	return l.prov.annotations.Snapshot()
}
func (l *localController) SetAnnotationsOnChange(fn func()) { l.prov.annotations.SetOnChange(fn) }
func (l *localController) Shutdown() {
	l.prov.recorder.Cancel()
	if l.prov.overlayHost != nil {
		l.prov.overlayHost.Close()
	}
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
		Name:          "Screen Recorder",
		NameZH:        "屏幕录制工作台",
		Description:   "Record full screen, active window, or custom regions to built-in GIF, MP4, or WebM with countdown and history",
		DescriptionZH: "支持全屏、活动窗口与自定义区域录屏，内置免依赖 GIF 录制并支持 MP4/WebM 输出、倒计时与历史管理",
		Icon:          uikit.IconRecord,
		Features: []core.FeatureSpec{
			{
				Code:       "screenrec.studio",
				Title:      "Screen Recorder Studio",
				TitleZH:    "屏幕录制工作台",
				Subtitle:   "Record screen or region to GIF, MP4, or WebM with FPS, quality, countdown, and pause/resume controls",
				SubtitleZH: "录制全屏或指定区域为 GIF / MP4 / WebM，支持帧率、画质、倒计时、暂停继续与历史回看",
				Keywords:   []string{"record", "recorder", "screenrec", "gif", "video", "screencast", "luping", "录屏", "录制", "屏幕录制", "动态图"},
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

	modeSig        *ui.Signal[screencap.CaptureMode]
	formatSig      *ui.Signal[screenrec.OutputFormat]
	engineSig      *ui.Signal[string]
	fpsSig         *ui.Signal[int]
	qualitySig     *ui.Signal[screenrec.QualityPreset]
	delaySig       *ui.Signal[int]
	cursorSig      *ui.Signal[bool]
	audioSig       *ui.Signal[bool]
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

	saveDir := ""
	defFmt := screenrec.FormatMP4
	defEngine := ""
	defFPS := 24
	defQual := screenrec.QualityMedium
	defDelay := 3
	defCursor := true
	defAudio := false
	if prov.cfgStore != nil {
		cfg := prov.cfgStore.Get()
		saveDir = cfg.ScreenRecSaveDir
		rc := cfg.ScreenRec
		if rc.DefaultFormat != "" {
			defFmt = screenrec.OutputFormat(rc.DefaultFormat)
		}
		defEngine = rc.BackendPreference
		if rc.DefaultFPS >= 2 && rc.DefaultFPS <= 60 {
			defFPS = rc.DefaultFPS
		}
		if rc.DefaultQuality != "" {
			defQual = screenrec.QualityPreset(rc.DefaultQuality)
		}
		if rc.DefaultDelaySec >= 0 && rc.DefaultDelaySec <= 10 {
			defDelay = rc.DefaultDelaySec
		}
		defCursor = rc.IncludeCursor
		defAudio = rc.RecordAudio
	}
	if !backendAvail(defFmt) {
		defFmt = screenrec.FormatGIF
		if defFPS > 15 {
			defFPS = 12
		}
	}

	ctrl := prov.ctrl()
	ss := &screenRecSession{
		prov:           prov,
		ctx:            ctx,
		confirm:        uikit.NewConfirmController(),
		modeSig:        ui.NewSignal(screencap.ModeFullScreen),
		formatSig:      ui.NewSignal(defFmt),
		engineSig:      ui.NewSignal(defEngine),
		fpsSig:         ui.NewSignal(defFPS),
		qualitySig:     ui.NewSignal(defQual),
		delaySig:       ui.NewSignal(defDelay),
		cursorSig:      ui.NewSignal(defCursor),
		audioSig:       ui.NewSignal(defAudio),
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
				if err != nil {
					ss.ctx.NotifyError(err.Error())
					return
				}
				if ss.ctx.Toast != nil && entry.FilePath != "" {
					ss.ctx.Toast(i18n.T("录制完成: ", "Recording saved: ") + filepath.Base(entry.FilePath))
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
func (ss *screenRecSession) PreferredWidth() int           { return 980 }
func (ss *screenRecSession) PreferredHeight() int          { return 640 }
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
					ss.startRecording()
				} else {
					go func() {
						defer func() { _ = recover() }()
						ss.prov.ctrl().Stop()
					}()
				}
			},
		},
	}
}

func (ss *screenRecSession) startRecording() {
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
	if ss.prov.cfgStore != nil && dir != ss.prov.cfgStore.Get().ScreenRecSaveDir {
		_ = ss.prov.cfgStore.Update(func(c *store.Config) { c.ScreenRecSaveDir = dir })
	}

	var dispBounds image.Rectangle
	var multiDisp bool
	scaleFactor := 1.0
	displays := desktop.Screen.Displays()
	if len(displays) > 0 {
		multiDisp = len(displays) > 1
		disp := desktop.Screen.DisplayNearestPoint(desktop.Screen.CursorScreenPoint())
		if disp.Bounds.Width > 0 && disp.Bounds.Height > 0 {
			dispBounds = image.Rect(disp.Bounds.X, disp.Bounds.Y, disp.Bounds.X+disp.Bounds.Width, disp.Bounds.Y+disp.Bounds.Height)
		}
		if disp.ScaleFactor > 0 {
			scaleFactor = disp.ScaleFactor
		}
	}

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
		RecordAudio:       ss.audioSig.Peek(),
		OutputDir:         dir,
		BackendPreference: ss.engineSig.Peek(),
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
			isBusy := snap.State != screenrec.StateIdle
			isFinalizing := snap.State == screenrec.StateFinalizing
			ctrl := ss.prov.ctrl()

			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				ui.Row().Style(
					s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(10, 14), s.Gap(8), s.Align(s.Center),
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
						stateLabel = fmt.Sprintf("● REC %s · %d frames", formatDuration(snap.Elapsed), snap.FrameCount)
						stateTone = components.ToneDanger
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
						uikit.PrimaryButtonSM(i18n.T("开始录制", "Start Recording"), ss.startRecording)
					} else {
						if snap.CanPauseResume && !isFinalizing {
							if snap.State == screenrec.StatePaused {
								uikit.SecondaryButtonSM(i18n.T("继续", "Resume"), func() { ctrl.Resume() })
							} else if snap.State == screenrec.StateRecording {
								uikit.SecondaryButtonSM(i18n.T("暂停", "Pause"), func() { ctrl.Pause() })
							}
						}
						uikit.Button(button.Options{
							Label:          i18n.T("停止并保存", "Stop & Save"),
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
						uikit.Button(button.Options{
							Label:          i18n.T("取消", "Cancel"),
							Variant:        button.VariantDanger,
							Size:           button.SizeSM,
							Disabled:       isFinalizing,
							DisabledReason: i18n.T("正在写入视频文件…", "Finalizing video output…"),
							OnClick: func() {
								go func() {
									defer func() { _ = recover() }()
									ctrl.Cancel()
								}()
							},
						})
					}
				})

				if snap.State == screenrec.StateIdle && strings.TrimSpace(snap.LastError) != "" {
					ui.Row().Style(
						s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(8, 12), s.Gap(8), s.Align(s.Center),
						s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Danger), s.Radius(0),
					).Children(func() {
						ui.Text(i18n.T("上次录制失败：", "Last recording error: ") + snap.LastError).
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

		// 2. Main 2-Column Workspace: Left Settings Deck, Right History / Live Annotate Deck
		ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(10)).Children(func() {
			// Left Configuration Deck (static container keeping TextInputs stable while recording)
			ui.Column().Style(
				s.Width(420), s.NoShrink(true), s.Height(s.Fill), s.Padding(12), s.Gap(10),
				s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(0),
			).Children(func() {
				// Mode + Format + FPS + Quality + Options chips
				ui.Dynamic(func() {
					_ = i18n.LangSignal.Get()
					mode := ss.modeSig.Get()
					format := ss.formatSig.Get()
					enginePref := ss.engineSig.Get()
					fps := ss.fpsSig.Get()
					qual := ss.qualitySig.Get()
					delay := ss.delaySig.Get()
					incCursor := ss.cursorSig.Get()
					recAudio := ss.audioSig.Get()
					_ = ss.backendsRevSig.Get()
					ss.backendsMu.RLock()
					backends := append([]screenrec.BackendStatus(nil), ss.backends...)
					ss.backendsMu.RUnlock()
					isBusy := ss.prov.ctrl().Snapshot().State != screenrec.StateIdle
					waylandPortal := screenrec.IsWaylandPortalAvailable()

					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						ui.Text(i18n.T("录制源与区域", "Capture Source")).Style(s.FontSize(13), s.FontWeight(s.Semibold))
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
								{screencap.ModeFullScreen, "全屏 / 屏幕选择", "Full Screen"},
								{screencap.ModeActiveWindow, winZH, winEN},
								{screencap.ModeRegion, "自定义区域", "Custom Region"},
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

						ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
							ui.Text(i18n.T("输出格式与编码后端", "Output Format")).Style(s.FontSize(13), s.FontWeight(s.Semibold))
							ui.Box().Style(s.Grow(1))
							uikit.ChipButton(i18n.T("重新检测", "Re-probe"), "", false, func() {
								probed := screenrec.ProbeBackends()
								ss.backendsMu.Lock()
								ss.backends = probed
								ss.backendsMu.Unlock()
								ss.backendsRevSig.Set(ss.backendsRevSig.Peek() + 1)
							})
						})

						ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(6)).Children(func() {
							for _, bk := range backends {
								f := bk.Format
								lbl := strings.ToUpper(string(f))
								if f == screenrec.FormatGIF {
									lbl = i18n.T("GIF (内置)", "GIF (Built-in)")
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
									OnClick:        func() { ss.formatSig.Set(f) },
								})
							}
						})

						if waylandPortal {
							ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
								engines := []struct {
									val string
									zh  string
									en  string
								}{
									{"", "引擎: 自动 (Wayland 原生)", "Engine: Auto (Wayland Portal)"},
									{"portal-pipewire", "系统窗口选择器 (PipeWire)", "System Picker (PipeWire)"},
									{"ffmpeg-pipe", "帧管线 (支持实时标注)", "Frame Pipe (Live Annotate)"},
								}
								for _, eng := range engines {
									ev := eng.val
									uikit.ChipButton(i18n.T(eng.zh, eng.en), "", enginePref == ev, func() {
										if !isBusy {
											ss.engineSig.Set(ev)
										}
									})
								}
							})
						}

						for _, bk := range backends {
							if bk.Format == format {
								tone := components.ToneSuccess
								detail := bk.Detail
								if bk.Format == screenrec.FormatGIF {
									if waylandPortal && mode == screencap.ModeActiveWindow {
										detail = i18n.T("Wayland 原生窗口选择器 (PipeWire) -> 自动转高清 GIF", "Wayland Portal window picker (PipeWire) -> optimized GIF")
									} else {
										detail = i18n.T("内置 GIF 录制引擎（免外部编码器，支持暂停与实时标注）", "Built-in GIF recorder (no external encoder, supports pause & live annotations)")
									}
								} else if !bk.Available {
									tone = components.ToneWarning
									detail = i18n.T("未检测到可用视频编码器，请安装 gstreamer pipewiresrc 或 ffmpeg", bk.Detail)
								} else if bk.Backend == "portal-pipewire" {
									detail = i18n.T("已就绪 · Wayland 原生弹窗 (XDG Portal + PipeWire)", "Ready · Native Wayland Portal + PipeWire")
								} else {
									detail = i18n.T("已就绪 · 编码后端: ", "Ready · Encoder: ") + bk.Backend
								}
								uikit.StatusBadge(detail, tone)
							}
						}

						ui.Text(i18n.T("帧率 (FPS) 与画质", "Frame Rate & Quality")).Style(s.FontSize(13), s.FontWeight(s.Semibold))
						ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4)).Children(func() {
							for _, v := range []int{10, 15, 24, 30, 60} {
								fv := v
								uikit.ChipButton(fmt.Sprintf("%d", fv), "", fps == fv, func() { ss.fpsSig.Set(fv) })
							}
						})

						ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(6)).Children(func() {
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
								uikit.ChipButton(i18n.T(q.zh, q.en), "", qual == qv, func() { ss.qualitySig.Set(qv) })
							}
						})

						ui.Text(i18n.T("倒计时与选项", "Countdown & Options")).Style(s.FontSize(13), s.FontWeight(s.Semibold))
						ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(6), s.Wrap(true)).Children(func() {
							for _, d := range []int{0, 3, 5} {
								dv := d
								uikit.ChipButton(fmt.Sprintf("%ds", dv), "", delay == dv, func() { ss.delaySig.Set(dv) })
							}
							uikit.ChipButton(i18n.T("录制光标", "Cursor"), "", incCursor, func() { ss.cursorSig.Set(!incCursor) })
							uikit.ChipButton(i18n.T("录制音频", "Audio"), "", recAudio, func() { ss.audioSig.Set(!recAudio) })
						})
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
						ui.Text(i18n.T("暂无录制文件，点击上方「开始录制」创建首段录屏。", "No recordings yet. Click Start Recording above.")).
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

									ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4)).Children(func() {
										uikit.SecondaryButtonSM(i18n.T("打开", "Open"), func() {
											_ = desktop.Shell.OpenPath(ent.FilePath)
										})
										uikit.ChipButton(i18n.T("定位文件", "Reveal"), "", false, func() {
											desktop.Shell.ShowItemInFolder(ent.FilePath)
										})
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

		ui.Text(i18n.T("在下方画板或「悬浮标注层」绘制的标注将实时叠加到 GIF / MP4 / WebM 录制画面中（独立隔离进程运行，保障主程序稳定）。", "Annotations drawn below or on the desktop overlay composite live onto recorded GIF / MP4 / WebM frames in an isolated worker process.")).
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
