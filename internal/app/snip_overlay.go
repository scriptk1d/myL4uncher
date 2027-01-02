package app

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	"github.com/scriptk1d/nothing/desktop"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

const snipOverlayWindowTitle = "myL4uncher Snip Overlay"

type snipHandle int

const (
	handleNone snipHandle = iota
	handleNW
	handleN
	handleNE
	handleE
	handleSE
	handleS
	handleSW
	handleW
	handleRotate
)

type snipGesture int

const (
	gestureNone snipGesture = iota
	gestureRubberBand
	gestureMoveSel
	gestureResizeSel
	gestureMoveAnn
	gestureResizeAnn
	gestureRotateAnn
	gestureDragEndpoint
	gesturePanMagnify
	gestureDrawAnn
	gesturePolyline
)

// SnipLaunchOptions customizes how the F1 full-screen snip overlay starts.
type SnipLaunchOptions struct {
	Mode            screencap.CaptureMode // default ModeFullScreen; supports ModeActiveWindow, ModeWhiteboard, ModeTransparentWhiteboard
	DelaySec        int
	RepeatLast      bool
	InitialRect     image.Rectangle // optional pre-locked DIP selection
	CustomW         int             // optional custom capture width
	CustomH         int             // optional custom capture height
	Unit            screencap.SizeUnit
	AspectRatio     screencap.AspectRatio
	CornerRadius    int
	IncludeCursor   *bool
	ShadowExport    *bool
	SuperSnip       bool   // launch directly into Super Snip / scroll-stitch assisted mode
	AutoAction      string // optional CLI headless commit: "copy", "copy_file", "save", "pin", "ocr", "qr", "external", "share"
	OutputPath      string // optional explicit file output path for CLI
	ExternalCmd     string // optional override command for CLI --external
	OpenHistoryIdx  int    // >= 0 opens directly onto history entry replay
	HasHistoryIndex bool
	OnRegionPicked  func(r image.Rectangle) // optional callback when used as an interactive region picker
}

// SnipHostDeps wires application services into the full-screen snip & direct annotation overlay.
type SnipHostDeps struct {
	Pins           *screencap.PinManager
	History        *screencap.HistoryStore
	PinWindows     *pinWindowHost
	ConfigStore    *store.ConfigStore
	SaveDir        func() string
	PrepareDesktop func() (targetDisplay desktop.Display, multiDisplay bool)
	CopyText       func(string)
	NotifyFallback func(string)
}

// snipOverlayHost manages the F1 full-screen frozen screen-mask snip & direct on-screen annotation workflow.
type snipOverlayHost struct {
	deps SnipHostDeps

	mu              sync.Mutex
	active          *snipOverlaySession
	capturing       bool
	warmWin         *desktop.Window
	warmDisp        image.Rectangle
	warmRevSig      *ui.Signal[uint64]
	warmCanvasEl    ui.Element
	idleCloseTimer  *time.Timer
	delayCancel     context.CancelFunc
	lastSelDIP      ui.Rect
	hasLastSel      bool
	lastDispBounds  image.Rectangle
	lastCaptureMode screencap.CaptureMode
}

func newSnipOverlayHost(deps SnipHostDeps) *snipOverlayHost {
	return &snipOverlayHost{
		deps:       deps,
		warmRevSig: ui.NewSignal[uint64](1),
	}
}

func (h *snipOverlayHost) currentActive() *snipOverlaySession {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	sess := h.active
	h.mu.Unlock()
	return sess
}

func (h *snipOverlayHost) buildWarmView() func() {
	return func() {
		uikit.ApplyRootSurface(ui.Current(), false)
		ui.Box().
			OnKey(func(ev ui.KeyEvent) bool {
				ss := h.currentActive()
				if ss == nil {
					return false
				}
				handled, rebuildToolbar := ss.onKey(ev)
				if handled {
					h.warmCanvasEl.Repaint()
					if rebuildToolbar {
						ss.bumpToolbar()
					}
				}
				return handled
			}).
			Style(uikit.PageFill, s.Position(s.Relative), s.Overflow(s.Clip), s.Radius(0)).
			Children(func() {
				h.warmCanvasEl = ui.Box().
					Label("Snip Screen Mask Canvas").
					Focusable().
					AutoFocus().
					OnPointerMove(func(x, y float32) {
						ss := h.currentActive()
						if ss == nil {
							return
						}
						if ss.onHoverMove(x, y) {
							h.warmCanvasEl.Repaint()
						}
					}).
					OnPointer(func(ev ui.PointerEvent) {
						ss := h.currentActive()
						if ss == nil {
							return
						}
						rebuildToolbar := ss.onCanvasPointer(ev)
						if ev.Kind != ui.PointerMove || ss.gesture != gestureNone || !ss.selLocked || rebuildToolbar {
							h.warmCanvasEl.Repaint()
						}
						if rebuildToolbar {
							ss.bumpToolbar()
						}
					}).
					OnScroll(func(se ui.ScrollEvent) bool {
						ss := h.currentActive()
						if ss == nil {
							return false
						}
						if ss.onCanvasScroll(se) {
							h.warmCanvasEl.Repaint()
							return true
						}
						return false
					}).
					Draw(func(p *ui.Painter, r ui.Rect) {
						if ss := h.currentActive(); ss != nil {
							ss.drawCanvas(p, r)
						}
					}).
					Style(s.Width(s.Fill), s.Height(s.Fill), s.Cursor(s.CursorCrosshair), s.Radius(0))

				ui.Dynamic(func() {
					_ = i18n.LangSignal.Get()
					_ = h.warmRevSig.Get()
					ss := h.currentActive()
					if ss == nil {
						return
					}
					_ = ss.toolbarSig.Get()
					ss.renderFloatingOverlays()
				})

				// Dedicated reactive island for the on-spot floating text input so toolbar/status
				// redraws never unmount GtkIMContext or break Wayland IME (Fcitx5/IBus) composition.
				ui.Dynamic(func() {
					_ = h.warmRevSig.Get()
					ss := h.currentActive()
					if ss == nil {
						return
					}
					_ = ss.textEditSig.Get()
					ss.renderFloatingTextEditor()
				})
			})
	}
}

func (h *snipOverlayHost) cancelWarmIdleReleaseLocked() {
	if h.idleCloseTimer != nil {
		h.idleCloseTimer.Stop()
		h.idleCloseTimer = nil
	}
}

func (h *snipOverlayHost) scheduleWarmIdleRelease() {
	if h == nil {
		return
	}
	const idleTTL = 500 * time.Millisecond
	h.mu.Lock()
	h.cancelWarmIdleReleaseLocked()
	h.idleCloseTimer = time.AfterFunc(idleTTL, func() {
		h.mu.Lock()
		h.idleCloseTimer = nil
		if h.active != nil || h.capturing {
			h.mu.Unlock()
			return
		}
		w := h.warmWin
		h.warmWin = nil
		h.mu.Unlock()
		if w != nil && !w.IsDestroyed() {
			w.Update(func() {
				if !w.IsDestroyed() {
					w.Close()
				}
			})
		}
		reclaimMemorySoon(350 * time.Millisecond)
	})
	h.mu.Unlock()
}

func (h *snipOverlayHost) ensureWarmWindow(db image.Rectangle) *desktop.Window {
	h.mu.Lock()
	h.cancelWarmIdleReleaseLocked()
	w := h.warmWin
	h.mu.Unlock()
	if w != nil && !w.IsDestroyed() {
		return w
	}
	if db.Empty() {
		disp := desktop.Screen.PrimaryDisplay()
		db = image.Rect(disp.Bounds.X, disp.Bounds.Y, disp.Bounds.X+disp.Bounds.Width, disp.Bounds.Y+disp.Bounds.Height)
		if db.Empty() {
			db = image.Rect(0, 0, 1920, 1080)
		}
	}
	if desktop.NeedsWaylandCompositorMove() {
		// Prime placement rule asynchronously so window creation never stalls on compositor script IPC.
		go desktop.EnsureWaylandPanelRule(snipOverlayWindowTitle, db.Min.X, db.Min.Y, db.Dx(), db.Dy(), true)
	}
	win := desktop.NewWindow(desktop.WindowOptions{
		Title:          snipOverlayWindowTitle,
		Position:       &desktop.Point{X: db.Min.X, Y: db.Min.Y},
		Width:          db.Dx(),
		Height:         db.Dy(),
		UseContentSize: true,
		Frameless:      true,
		FullScreen:     true,
		AlwaysOnTop:    true,
		// Keep a normal XDG Toplevel on Wayland so KWin/GNOME binds zwp_text_input_v3 IME (Fcitx5/IBus).
		SkipTaskbar:   !desktop.IsWaylandSession(),
		DisableShadow: true,
		Hidden:        true,
		Content:       ui.View(h.buildWarmView()),
	})
	if win == nil {
		return nil
	}
	win.OnClose(func(e *desktop.CloseEvent) {
		if !e.Quitting {
			h.mu.Lock()
			isTrackedWarm := h.warmWin == win
			h.mu.Unlock()
			if !isTrackedWarm {
				return
			}
			e.PreventDefault()
			if ss := h.currentActive(); ss != nil {
				ss.closeOverlay()
			} else {
				win.Hide()
			}
		}
	})
	win.OnClosed(func() {
		h.mu.Lock()
		if h.warmWin == win {
			h.warmWin = nil
		}
		h.active = nil
		h.mu.Unlock()
	})
	h.mu.Lock()
	h.warmWin = win
	h.warmDisp = db
	h.mu.Unlock()
	return win
}

// Prewarm creates the hidden reusable full-screen overlay window ahead of time on the UI thread
// so pressing F1 wakes up immediately without GTK/GPU surface creation latency.
func (h *snipOverlayHost) Prewarm() {
	if h == nil {
		return
	}
	disp := desktop.Screen.PrimaryDisplay()
	db := image.Rect(disp.Bounds.X, disp.Bounds.Y, disp.Bounds.X+disp.Bounds.Width, disp.Bounds.Y+disp.Bounds.Height)
	_ = h.ensureWarmWindow(db)
}

// Shutdown destroys the pre-warmed overlay window cleanly on application exit.
func (h *snipOverlayHost) Shutdown() {
	if h == nil {
		return
	}
	h.CancelPendingDelay()
	h.mu.Lock()
	h.cancelWarmIdleReleaseLocked()
	w := h.warmWin
	h.warmWin = nil
	h.active = nil
	h.mu.Unlock()
	if w != nil && !w.IsDestroyed() {
		w.Close()
	}
}

// CancelPendingDelay cancels any in-flight delayed-snip countdown and returns true if one was active (C04).
func (h *snipOverlayHost) CancelPendingDelay() bool {
	h.mu.Lock()
	cancel := h.delayCancel
	h.delayCancel = nil
	h.mu.Unlock()
	if cancel != nil {
		cancel()
		return true
	}
	return false
}

// IsDelayPending reports whether a delayed-snip countdown is currently running (C04).
func (h *snipOverlayHost) IsDelayPending() bool {
	h.mu.Lock()
	ok := h.delayCancel != nil
	h.mu.Unlock()
	return ok
}

func (h *snipOverlayHost) IsActive() bool {
	h.mu.Lock()
	ok := h.active != nil
	h.mu.Unlock()
	return ok
}

// LastSelection returns the last committed DIP selection rect, if any.
func (h *snipOverlayHost) LastSelection() (ui.Rect, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.lastSelDIP, h.hasLastSel
}

func (h *snipOverlayHost) rememberSelection(sel ui.Rect, disp image.Rectangle, mode screencap.CaptureMode) {
	if sel.W < 4 || sel.H < 4 {
		return
	}
	h.mu.Lock()
	h.lastSelDIP = sel
	h.hasLastSel = true
	h.lastDispBounds = disp
	h.lastCaptureMode = mode
	h.mu.Unlock()
}

// PinActiveSelection commits the active snip overlay selection as a 1:1 floating pin window (used when F2 is pressed during F1 snip).
func (h *snipOverlayHost) PinActiveSelection() bool {
	h.mu.Lock()
	sess := h.active
	h.mu.Unlock()
	if sess == nil {
		return false
	}
	sess.commitPin()
	return true
}

// StartSnip launches the standard F1 full-screen snip overlay.
func (h *snipOverlayHost) StartSnip() {
	h.StartSnipWithOptions(SnipLaunchOptions{})
}

// StartRepeatLast launches the F1 snip overlay pre-locked to the last captured region.
func (h *snipOverlayHost) StartRepeatLast() {
	h.StartSnipWithOptions(SnipLaunchOptions{RepeatLast: true})
}

// StartDelayedSnip launches a delayed snip using configured default delay (or 3s if 0).
func (h *snipOverlayHost) StartDelayedSnip(delaySec int) {
	if delaySec <= 0 {
		delaySec = 3
		if h.deps.ConfigStore != nil {
			if d := h.deps.ConfigStore.Get().Screenshot.DefaultDelaySec; d > 0 {
				delaySec = d
			}
		}
	}
	h.StartSnipWithOptions(SnipLaunchOptions{DelaySec: delaySec})
}

// StartActiveWindowSnip captures the currently active window directly into the snip overlay.
func (h *snipOverlayHost) StartActiveWindowSnip() {
	h.StartSnipWithOptions(SnipLaunchOptions{Mode: screencap.ModeActiveWindow})
}

// StartWhiteboardSnip opens the F1 annotation overlay onto a solid or transparent whiteboard canvas.
func (h *snipOverlayHost) StartWhiteboardSnip(transparent bool) {
	mode := screencap.ModeWhiteboard
	if transparent {
		mode = screencap.ModeTransparentWhiteboard
	}
	h.StartSnipWithOptions(SnipLaunchOptions{Mode: mode})
}

// StartSuperSnip opens the F1 overlay with Super Snip scroll-stitching and element detection ready.
func (h *snipOverlayHost) StartSuperSnip() {
	h.StartSnipWithOptions(SnipLaunchOptions{SuperSnip: true})
}

func (h *snipOverlayHost) currentConfig() store.Config {
	if h.deps.ConfigStore != nil {
		return h.deps.ConfigStore.Get()
	}
	return store.DefaultConfig()
}

// StartSnipWithOptions hides launcher panels, optionally waits DelaySec, captures desktop/whiteboard
// & UI element hierarchy, and opens the full-screen interactive overlay (or runs AutoAction headlessly).
func (h *snipOverlayHost) StartSnipWithOptions(opts SnipLaunchOptions) {
	h.mu.Lock()
	if h.capturing {
		h.mu.Unlock()
		return
	}
	if existing := h.active; existing != nil {
		// Re-pressing F1 while snipping must cleanly hide the current overlay, wait for compositor unmap,
		// and capture a brand-new desktop frame instead of stacking overlays on top of each other.
		if h.delayCancel != nil {
			h.delayCancel()
			h.delayCancel = nil
		}
		h.mu.Unlock()
		existing.closeOverlay()
		time.AfterFunc(95*time.Millisecond, func() {
			desktop.RunOnMain(func() {
				defer safeRecover("snipOverlayHost.relaunch")
				h.StartSnipWithOptions(opts)
			})
		})
		return
	}
	// Cancel any prior pending delay timer before starting a new countdown or immediate capture (C04).
	if h.delayCancel != nil {
		h.delayCancel()
		h.delayCancel = nil
	}
	if opts.DelaySec > 0 {
		ctx, cancel := context.WithCancel(context.Background())
		h.delayCancel = cancel
		h.mu.Unlock()
		go func(waitSec int, o SnipLaunchOptions) {
			timer := time.NewTimer(time.Duration(waitSec) * time.Second)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				h.mu.Lock()
				h.delayCancel = nil
				h.mu.Unlock()
				o.DelaySec = 0
				h.launchSnipNow(o)
			}
		}(opts.DelaySec, opts)
		return
	}
	h.mu.Unlock()
	h.launchSnipNow(opts)
}

func (h *snipOverlayHost) launchSnipNow(opts SnipLaunchOptions) {
	h.mu.Lock()
	if h.capturing || h.active != nil {
		h.mu.Unlock()
		return
	}
	h.capturing = true
	warmWin := h.warmWin
	h.mu.Unlock()

	cfg := h.currentConfig()
	scCfg := cfg.Screenshot

	var disp desktop.Display
	multi := false
	if h.deps.PrepareDesktop != nil {
		disp, multi = h.deps.PrepareDesktop()
	}
	if disp.Bounds.Width <= 0 || disp.Bounds.Height <= 0 {
		disp = desktop.Screen.PrimaryDisplay()
	}
	db := image.Rect(disp.Bounds.X, disp.Bounds.Y, disp.Bounds.X+disp.Bounds.Width, disp.Bounds.Y+disp.Bounds.Height)
	if db.Empty() {
		db = image.Rect(0, 0, 1920, 1080)
	}
	sf := disp.ScaleFactor
	if sf <= 0 {
		sf = 1.0
	}

	// Ensure the reusable window exists on the UI thread BEFORE spawning the background capture goroutine,
	// so presentation can happen immediately via warmWin.Update(...) without blocking the UI thread during capture.
	if opts.AutoAction == "" && (warmWin == nil || warmWin.IsDestroyed()) {
		warmWin = h.ensureWarmWindow(db)
	}

	runCapture := func() {
		defer func() {
			h.mu.Lock()
			h.capturing = false
			h.mu.Unlock()
		}()

		incCursor := scCfg.IncludeCursor
		if opts.IncludeCursor != nil {
			incCursor = *opts.IncludeCursor
		}

		mode := opts.Mode
		if mode == "" {
			mode = screencap.ModeFullScreen
		}

		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()

		var frozen *image.NRGBA
		var wins []screencap.DetectedWindow
		var winsCh chan []screencap.DetectedWindow
		var initAnnotations []screencap.Annotation
		isTransparentBoard := false
		needAsyncDetect := false

		switch {
		case opts.HasHistoryIndex && h.deps.History != nil:
			entries := h.deps.History.List()
			if opts.OpenHistoryIdx >= 0 && opts.OpenHistoryIdx < len(entries) {
				ent := entries[opts.OpenHistoryIdx]
				if img, err := h.deps.History.LoadImage(ent); err == nil && img != nil {
					frozen = img
					initAnnotations = append([]screencap.Annotation(nil), ent.Annotations...)
				}
			}
		case mode == screencap.ModeWhiteboard:
			bw, bh := opts.CustomW, opts.CustomH
			if bw <= 0 {
				bw = db.Dx()
			}
			if bh <= 0 {
				bh = db.Dy()
			}
			frozen = screencap.NewWhiteboard(bw, bh, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		case mode == screencap.ModeTransparentWhiteboard:
			bw, bh := opts.CustomW, opts.CustomH
			if bw <= 0 {
				bw = db.Dx()
			}
			if bh <= 0 {
				bh = db.Dy()
			}
			frozen = screencap.NewTransparentWhiteboard(bw, bh)
			isTransparentBoard = true
		default:
			capMode := screencap.ModeFullScreen
			if mode == screencap.ModeActiveWindow {
				capMode = screencap.ModeActiveWindow
			}
			if capMode == screencap.ModeFullScreen && opts.AutoAction == "" && scCfg.AutoDetectWindows {
				winsCh = make(chan []screencap.DetectedWindow, 1)
				needAsyncDetect = true
				go func() {
					bgCtx, bgCancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
					defer bgCancel()
					winsCh <- screencap.DetectVisibleWindows(bgCtx, db, sf, os.Getpid())
				}()
			}

			res, err := screencap.Capture(ctx, screencap.CaptureOptions{
				Mode:          capMode,
				DisplayBounds: db,
				MultiDisplay:  multi,
				ScaleFactor:   sf,
				IncludeCursor: incCursor,
			})
			if err != nil || res == nil || res.Image == nil {
				h.scheduleWarmIdleRelease()
				if h.deps.NotifyFallback != nil && err != nil {
					h.deps.NotifyFallback(err.Error())
				}
				return
			}
			frozen = res.Image
			if winsCh != nil {
				select {
				case w := <-winsCh:
					wins = w
					winsCh = nil
				default:
				}
			}
		}

		if frozen == nil {
			return
		}

		sess := newSnipOverlaySession(h, frozen, db, sf, wins)
		sess.captureMode = mode
		sess.includeCursor = incCursor
		sess.multiDisplay = multi
		sess.transparentBoard = isTransparentBoard
		sess.superSnipActive = opts.SuperSnip
		if len(initAnnotations) > 0 {
			sess.doc.Annotations = initAnnotations
		}
		if isTransparentBoard {
			sess.rebuildRenderedBitmap()
		}

		// Apply launch options overrides.
		if opts.Unit != "" {
			sess.sizeUnit = opts.Unit
		}
		if opts.AspectRatio != "" {
			sess.aspectRatio = opts.AspectRatio
		}
		if opts.CornerRadius > 0 {
			sess.cornerRadius = opts.CornerRadius
		}
		if opts.ShadowExport != nil {
			sess.shadowExport = *opts.ShadowExport
		}
		if opts.OutputPath != "" {
			sess.cliOutputPath = opts.OutputPath
		}
		if opts.ExternalCmd != "" {
			sess.cliExternalCmd = opts.ExternalCmd
		}
		if opts.OnRegionPicked != nil {
			sess.onRegionPicked = opts.OnRegionPicked
		}

		// Apply pre-locked selection for repeat-last, custom size, initial rect, whiteboard, or active window.
		if opts.RepeatLast {
			if lastSel, ok := h.LastSelection(); ok {
				sess.selRect = clampDIPRect(lastSel, sess.canvasW, sess.canvasH)
				sess.selLocked = true
			}
		} else if !opts.InitialRect.Empty() {
			r := opts.InitialRect.Canon()
			sess.selRect = clampDIPRect(ui.Rect{
				X: float32(r.Min.X),
				Y: float32(r.Min.Y),
				W: float32(r.Dx()),
				H: float32(r.Dy()),
			}, sess.canvasW, sess.canvasH)
			sess.selLocked = true
		} else if opts.CustomW > 0 && opts.CustomH > 0 {
			w := min(float32(opts.CustomW), sess.canvasW)
			hgt := min(float32(opts.CustomH), sess.canvasH)
			sess.selRect = ui.Rect{
				X: max(0, (sess.canvasW-w)*0.5),
				Y: max(0, (sess.canvasH-hgt)*0.5),
				W: w,
				H: hgt,
			}
			sess.selLocked = true
		} else if mode == screencap.ModeActiveWindow || mode == screencap.ModeWhiteboard || mode == screencap.ModeTransparentWhiteboard {
			sess.selRect = ui.Rect{
				X: max(0, (sess.canvasW-min(sess.canvasW, float32(frozen.Bounds().Dx())/float32(sf)))*0.5),
				Y: max(0, (sess.canvasH-min(sess.canvasH, float32(frozen.Bounds().Dy())/float32(sf)))*0.5),
				W: min(sess.canvasW, float32(frozen.Bounds().Dx())/float32(sf)),
				H: min(sess.canvasH, float32(frozen.Bounds().Dy())/float32(sf)),
			}
			if mode == screencap.ModeActiveWindow {
				sess.selRect = ui.Rect{X: 0, Y: 0, W: sess.canvasW, H: sess.canvasH}
			}
			sess.selLocked = true
		}

		// Headless CLI AutoAction path: commit immediately without opening an interactive mask window.
		if opts.AutoAction != "" {
			if !sess.selLocked {
				sess.selRect = ui.Rect{X: 0, Y: 0, W: sess.canvasW, H: sess.canvasH}
				sess.selLocked = true
			}
			sess.runAutoAction(opts.AutoAction)
			return
		}

		present := func() {
			win := warmWin
			if win == nil || win.IsDestroyed() {
				win = h.ensureWarmWindow(db)
			}
			if win == nil {
				h.clearActive(sess)
				return
			}
			sess.win = win
			sess.bindRepaint(func() { h.warmCanvasEl.Repaint() })
			sess.focusCanvasFn = func() {
				h.warmCanvasEl.Focus()
			}
			h.mu.Lock()
			h.active = sess
			movedDisp := h.warmDisp != db
			if movedDisp {
				h.warmDisp = db
			}
			h.mu.Unlock()
			if movedDisp {
				win.SetPosition(db.Min.X, db.Min.Y)
				win.SetSize(db.Dx(), db.Dy())
				if desktop.NeedsWaylandCompositorMove() {
					go desktop.UpdateWaylandPanelPosition(snipOverlayWindowTitle, db.Min.X, db.Min.Y, db.Dx(), db.Dy(), true)
				}
			}
			h.warmRevSig.Set(h.warmRevSig.Peek() + 1)
			h.warmCanvasEl.Repaint()
			win.SetFullScreen(true)
			win.SetAlwaysOnTop(true)
			win.Show()
			win.Focus()
			h.warmCanvasEl.Focus()
			if desktop.IsWaylandSession() {
				time.AfterFunc(40*time.Millisecond, func() {
					desktop.RunOnMain(func() {
						defer safeRecover("snipOverlay.waylandFocus")
						if h.currentActive() == sess && !sess.textEditing && !sess.dimEditing && !sess.palEditing && !sess.fontPickerOpen && !win.IsDestroyed() {
							win.Focus()
							h.warmCanvasEl.Focus()
						}
					})
				})
			}

			if needAsyncDetect {
				go func(ch chan []screencap.DetectedWindow, initialWins []screencap.DetectedWindow) {
					wList := initialWins
					if ch != nil {
						wList = <-ch
						if h.currentActive() != sess {
							return
						}
						if len(wList) > 0 {
							sess.detMu.Lock()
							sess.windows = wList
							sess.detMu.Unlock()
							if !win.IsDestroyed() {
								win.Update(func() {
									if h.currentActive() != sess {
										return
									}
									if !sess.selLocked && sess.hasMouse {
										sess.updateHoverWindow(sess.mouseX, sess.mouseY)
										sess.requestRepaint()
									}
								})
							}
						}
					}
					if len(wList) == 0 || h.currentActive() != sess {
						return
					}
					elCtx, elCancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
					defer elCancel()
					elems := screencap.DetectUIElements(elCtx, wList, frozen, db, sf, os.Getpid())
					if len(elems) == 0 || h.currentActive() != sess {
						return
					}
					sess.detMu.Lock()
					sess.elements = elems
					sess.detMu.Unlock()
					if !win.IsDestroyed() {
						win.Update(func() {
							if h.currentActive() != sess {
								return
							}
							if !sess.selLocked && sess.hasMouse {
								sess.updateHoverWindow(sess.mouseX, sess.mouseY)
								sess.requestRepaint()
							}
						})
					}
				}(winsCh, wins)
			}
		}

		if warmWin != nil && !warmWin.IsDestroyed() {
			warmWin.Update(present)
		} else {
			present()
		}
	}

	if opts.AutoAction == "" && warmWin != nil && !warmWin.IsDestroyed() {
		// Offload screen capture & bitmap prep to a goroutine so the F1 hotkey returns immediately (<1ms).
		go runCapture()
		return
	}
	runCapture()
}

func (h *snipOverlayHost) clearActive(sess *snipOverlaySession) {
	h.mu.Lock()
	if h.active == sess {
		h.active = nil
	}
	h.mu.Unlock()
}

func clampDIPRect(r ui.Rect, maxW, maxH float32) ui.Rect {
	w := max(8, min(r.W, maxW))
	h := max(8, min(r.H, maxH))
	x := max(0, min(r.X, maxW-w))
	y := max(0, min(r.Y, maxH-h))
	return ui.Rect{X: x, Y: y, W: w, H: h}
}

// snipOverlaySession holds the state of a single F1 full-screen screen-mask snip & annotation session.
type snipOverlaySession struct {
	host       *snipOverlayHost
	win        *desktop.Window
	dispBounds image.Rectangle
	dispScale  float64
	detMu      sync.RWMutex
	windows    []screencap.DetectedWindow
	elements   []screencap.UIElement

	captureMode      screencap.CaptureMode
	includeCursor    bool
	multiDisplay     bool
	transparentBoard bool
	superSnipActive  bool
	stitchSess       *screencap.ScrollStitchSession
	historyIdx       int // -1 = live capture, >=0 = replaying HistoryStore entry
	cliOutputPath    string
	cliExternalCmd   string
	onRegionPicked   func(r image.Rectangle)

	doc           *screencap.Document
	pal           screencap.PaletteConfig
	magCfg        store.MagnifierConfig
	bmpMu         sync.Mutex
	baseBmp       *ui.Bitmap
	baseBmpPix    *ui.Bitmap
	baseBmpSrc    *image.NRGBA
	baseBmpTransp bool
	gpuCache      *uikit.RecDrawCache

	canvasW float32
	canvasH float32

	// Hover, UI element parent/child stack & Loupe state
	mouseX       float32
	mouseY       float32
	hasMouse     bool
	colorFormat  string // "hex" | "rgb" | "hsl"
	hoverWin     screencap.DetectedWindow
	hasHoverWin  bool
	hoverStack   []screencap.UIElement
	hoverDepth   int // index in hoverStack (defaults to window level; wheel/Tab steps child <-> parent)
	statusBanner string

	// Selection & capture modifier state in logical canvas DIPs
	selLocked    bool
	selRect      ui.Rect
	sizeUnit     screencap.SizeUnit
	aspectRatio  screencap.AspectRatio
	cornerRadius int
	shadowExport bool

	// Active pointer gesture state (repainted via canvasEl.Repaint without rebuilding widget nodes)
	gesture          snipGesture
	activeHdl        snipHandle
	pressX           float32
	pressY           float32
	currX            float32
	currY            float32
	origSel          ui.Rect
	dragAnnID        int
	origAnnBox       [4]float64 // x0, y0, x1, y1 in image space for resize
	origAnnRot       float64
	dragEndpointIdx  int
	lastMoveImg      screencap.PointF
	drawPoints       []screencap.PointF
	swatchDragFrom   int // -1 when not dragging a palette swatch
	editingTextAnnID int // >0 when double-click re-editing an existing ToolText annotation

	// Active tool & contextual style state
	activeTool     screencap.ToolKind
	penSlot        int // 0..PenCount-1 (1..5 quick preset tips)
	strokeWidthDIP float64
	brushDiamDIP   float64
	textFontDIP    float64
	numberDiamDIP  float64
	numberStyle    screencap.NumberStyle
	fontFamily     string
	fontOptions    []screencap.FontOption
	textBold       bool
	textItalic     bool
	exportFormat   string
	exportQuality  int
	pattern        screencap.StrokePattern
	filled         bool
	arrowStyle     screencap.ArrowStyle
	arrowDir       screencap.ArrowDirection
	brushShapes    map[screencap.ToolKind]screencap.BrushShape
	outlineWidth   int
	outlineColor   color.NRGBA
	fillColor      color.NRGBA
	magnifyZoom    float64
	mosaicSize     int
	blurRadius     int

	// Cached crisp nearest-neighbor pixel-matrix bitmap for the unit-testable software loupe helper
	loupeCacheKey    string
	loupeCacheBmp    *ui.Bitmap
	lastHoverHdl     snipHandle
	fullRebuildCount int

	// Automatic background QR/barcode detection for the active selection
	autoDetectQR bool
	autoQRMu     sync.Mutex
	autoQRText   string
	autoQRGen    uint64
	autoQRTimer  *time.Timer

	// Inline popovers: floating text box, dimension editor, palette editor, font dropdown, OCR/QR result card
	textEditing    bool
	textPosDIP     ui.Point
	textDraftSig   *ui.Signal[string]
	textEditSig    *ui.Signal[uint64]
	textInputEl    ui.Element
	focusCanvasFn  func()
	fontPickerOpen bool
	fontFilterSig  *ui.Signal[string]
	dimEditing     bool
	dimWSig        *ui.Signal[string]
	dimHSig        *ui.Signal[string]
	dimRadiusSig   *ui.Signal[string]
	palEditing     bool
	moreToolsOpen  bool
	palHexSig      *ui.Signal[string]
	palJSONSig     *ui.Signal[string]
	extractResSig  *ui.Signal[string]
	toolbarSig     *ui.Signal[uint64]
	repaintFn      func()
	onTestComplete func(action string, img *image.NRGBA, screenRect image.Rectangle)
}

func (ss *snipOverlaySession) brushShapeFor(t screencap.ToolKind) screencap.BrushShape {
	if ss.brushShapes != nil {
		if sh, ok := ss.brushShapes[t]; ok && sh != "" {
			return sh
		}
	}
	switch t {
	case screencap.ToolEraser, screencap.ToolMarker, screencap.ToolMosaic, screencap.ToolBlur:
		return screencap.BrushFreehand
	case screencap.ToolMagnify:
		return screencap.BrushEllipse
	default:
		return screencap.BrushRect
	}
}

func (ss *snipOverlaySession) setBrushShapeFor(t screencap.ToolKind, sh screencap.BrushShape) {
	if ss.brushShapes == nil {
		ss.brushShapes = map[screencap.ToolKind]screencap.BrushShape{}
	}
	ss.brushShapes[t] = sh
}

func (ss *snipOverlaySession) brushDiameterDIP(t screencap.ToolKind) float64 {
	switch t {
	case screencap.ToolPencil:
		return max(1.0, ss.penWidthDIP())
	case screencap.ToolEraser, screencap.ToolMarker, screencap.ToolMosaic, screencap.ToolBlur:
		if ss.brushDiamDIP > 0 {
			return ss.brushDiamDIP
		}
		return max(12, ss.penWidthDIP()*4.0)
	default:
		return max(1.0, ss.penWidthDIP())
	}
}

func newSnipOverlaySession(
	host *snipOverlayHost,
	frozen *image.NRGBA,
	dispBounds image.Rectangle,
	dispScale float64,
	wins []screencap.DetectedWindow,
) *snipOverlaySession {
	doc := screencap.NewDocument(frozen)
	pal := screencap.DefaultPaletteConfig()
	magCfg := store.DefaultMagnifierConfig()
	unit := screencap.UnitPX
	cornerRad := 0
	shadowOn := false
	incCur := false
	fontFam := "Auto"
	exportFmt := "png"
	exportQual := 100
	defaultTextSz := 22.0
	defaultStrokeW := 0.0
	defaultOutlineW := 1
	autoDetectQR := true
	if host != nil && host.deps.ConfigStore != nil {
		sc := host.deps.ConfigStore.Get().Screenshot
		if sc.Palette != nil {
			pal = sc.Palette.Clone()
		}
		magCfg = sc.Magnifier
		if sc.DefaultUnit == "dip" {
			unit = screencap.UnitDIP
		}
		cornerRad = sc.CornerRadius
		shadowOn = sc.ShadowEnabled
		incCur = sc.IncludeCursor
		if strings.TrimSpace(sc.TextFontFamily) != "" {
			fontFam = strings.TrimSpace(sc.TextFontFamily)
		}
		if strings.TrimSpace(sc.QuickSaveFormat) != "" {
			exportFmt = strings.ToLower(strings.TrimSpace(sc.QuickSaveFormat))
		}
		if sc.ExportQuality >= 50 && sc.ExportQuality <= 100 {
			exportQual = sc.ExportQuality
		}
		if sc.DefaultTextSize >= 10 && sc.DefaultTextSize <= 96 {
			defaultTextSz = float64(sc.DefaultTextSize)
		}
		if sc.DefaultStrokeWidth >= 1 && sc.DefaultStrokeWidth <= 24 {
			defaultStrokeW = float64(sc.DefaultStrokeWidth)
		}
		if sc.DefaultOutlineWidth >= 0 && sc.DefaultOutlineWidth <= 5 {
			defaultOutlineW = sc.DefaultOutlineWidth
		}
		autoDetectQR = sc.AutoDetectQR
	}
	pal.Normalize()
	initPen := pal.ActivePenSize()
	if defaultStrokeW >= 1 {
		initPen = defaultStrokeW
	}
	if initPen < 1 {
		initPen = 3
	}

	var baseBmp, baseBmpPix *ui.Bitmap
	if doc.Base != nil {
		baseBmp = ui.NewBitmap(doc.Base)
		baseRef := doc.Base
		baseBmp.ReleasePixelsWith(func() (image.Image, error) { return baseRef, nil })
		baseBmpPix = baseBmp.Pixelated()
	}
	ss := &snipOverlaySession{
		host:           host,
		dispBounds:     dispBounds,
		dispScale:      dispScale,
		windows:        wins,
		captureMode:    screencap.ModeFullScreen,
		includeCursor:  incCur,
		historyIdx:     -1,
		doc:            doc,
		pal:            pal,
		magCfg:         magCfg,
		colorFormat:    magCfg.ColorFormat,
		baseBmp:        baseBmp,
		baseBmpPix:     baseBmpPix,
		baseBmpSrc:     doc.Base,
		gpuCache:       uikit.NewRecDrawCache(),
		canvasW:        float32(max(1, dispBounds.Dx())),
		canvasH:        float32(max(1, dispBounds.Dy())),
		sizeUnit:       unit,
		aspectRatio:    screencap.RatioFree,
		cornerRadius:   cornerRad,
		shadowExport:   shadowOn,
		swatchDragFrom: -1,
		activeTool:     screencap.ToolSelect,
		penSlot:        pal.ActiveSlot,
		strokeWidthDIP: initPen,
		brushDiamDIP:   max(16, initPen*5.0),
		textFontDIP:    defaultTextSz,
		numberDiamDIP:  22,
		numberStyle:    screencap.NumberFilledCircle,
		fontFamily:     fontFam,
		exportFormat:   exportFmt,
		exportQuality:  exportQual,
		pattern:        screencap.PatternSolid,
		arrowStyle:     screencap.ArrowClassic,
		arrowDir:       screencap.ArrowForward,
		brushShapes: map[screencap.ToolKind]screencap.BrushShape{
			screencap.ToolEraser:  screencap.BrushFreehand,
			screencap.ToolMarker:  screencap.BrushFreehand,
			screencap.ToolMosaic:  screencap.BrushFreehand,
			screencap.ToolBlur:    screencap.BrushFreehand,
			screencap.ToolMagnify: screencap.BrushEllipse,
		},
		outlineWidth:  defaultOutlineW,
		outlineColor:  color.NRGBA{R: 0, G: 0, B: 0, A: 235},
		fillColor:     color.NRGBA{R: 18, G: 22, B: 32, A: 225},
		magnifyZoom:   2.5,
		mosaicSize:    12,
		blurRadius:    7,
		autoDetectQR:  autoDetectQR,
		textDraftSig:  ui.NewSignal(""),
		textEditSig:   ui.NewSignal[uint64](1),
		fontFilterSig: ui.NewSignal(""),
		dimWSig:       ui.NewSignal(""),
		dimHSig:       ui.NewSignal(""),
		dimRadiusSig:  ui.NewSignal(strconv.Itoa(cornerRad)),
		palHexSig:     ui.NewSignal("#38BDF8"),
		palJSONSig:    ui.NewSignal(""),
		extractResSig: ui.NewSignal(""),
		toolbarSig:    ui.NewSignal[uint64](1),
	}
	if ss.colorFormat == "" {
		ss.colorFormat = "hex"
	}
	return ss
}

func (ss *snipOverlaySession) persistPalette() {
	if ss.host == nil || ss.host.deps.ConfigStore == nil {
		return
	}
	cp := ss.pal.Clone()
	_ = ss.host.deps.ConfigStore.Update(func(c *store.Config) {
		c.Screenshot.Palette = &cp
	})
}

func (ss *snipOverlaySession) bindRepaint(fn func()) {
	ss.repaintFn = fn
}

func (ss *snipOverlaySession) requestRepaint() {
	if ss.repaintFn != nil {
		ss.repaintFn()
	}
}

func (ss *snipOverlaySession) bumpToolbar() {
	ss.toolbarSig.Set(ss.toolbarSig.Peek() + 1)
}

func (ss *snipOverlaySession) refocusCanvas() {
	if ss == nil || ss.textEditing || ss.dimEditing || ss.palEditing || ss.fontPickerOpen {
		return
	}
	if ss.focusCanvasFn != nil {
		ss.focusCanvasFn()
	}
}

func (ss *snipOverlaySession) bumpTextEditor() {
	if ss.textEditSig != nil {
		ss.textEditSig.Set(ss.textEditSig.Peek() + 1)
	}
}

func (ss *snipOverlaySession) openTextEditor(pos ui.Point, editID int, initial string) {
	ss.editingTextAnnID = editID
	ss.textPosDIP = pos
	ss.textEditing = true
	ss.textDraftSig.Set(initial)
	ss.bumpTextEditor()
}

func (ss *snipOverlaySession) cancelTextEditor() {
	if !ss.textEditing {
		return
	}
	ss.textEditing = false
	ss.editingTextAnnID = 0
	ss.textDraftSig.Set("")
	ss.bumpTextEditor()
	if ss.focusCanvasFn != nil {
		ss.focusCanvasFn()
	}
}

func (ss *snipOverlaySession) currentAutoQR() string {
	ss.autoQRMu.Lock()
	defer ss.autoQRMu.Unlock()
	return ss.autoQRText
}

func (ss *snipOverlaySession) stopAutoQRScan() {
	ss.autoQRMu.Lock()
	ss.autoQRGen++
	if ss.autoQRTimer != nil {
		ss.autoQRTimer.Stop()
		ss.autoQRTimer = nil
	}
	ss.autoQRText = ""
	ss.autoQRMu.Unlock()
}

// scheduleAutoQRScan debounces a fast pure-Go QR/barcode scan on the current locked selection
// so recognized QR codes appear automatically in the dimmed-area top info bar without blocking UI.
func (ss *snipOverlaySession) scheduleAutoQRScan() {
	if !ss.autoDetectQR || !ss.selLocked || ss.doc == nil || ss.doc.Base == nil {
		ss.stopAutoQRScan()
		return
	}
	imgRect := ss.dipRectToImageRect(ss.selRect)
	if imgRect.Dx() < 24 || imgRect.Dy() < 24 {
		ss.stopAutoQRScan()
		return
	}
	ss.autoQRMu.Lock()
	ss.autoQRGen++
	gen := ss.autoQRGen
	if ss.autoQRTimer != nil {
		ss.autoQRTimer.Stop()
	}
	crop := screencap.Crop(ss.doc.Base, imgRect)
	ss.autoQRTimer = time.AfterFunc(160*time.Millisecond, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		defer cancel()
		res, err := screencap.DecodeBarcode(ctx, crop)
		found := ""
		if err == nil {
			found = strings.TrimSpace(res.Text)
		}
		ss.autoQRMu.Lock()
		if ss.autoQRGen != gen {
			ss.autoQRMu.Unlock()
			return
		}
		changed := ss.autoQRText != found
		ss.autoQRText = found
		ss.autoQRMu.Unlock()
		if !changed {
			return
		}
		apply := func() {
			ss.bumpToolbar()
		}
		if ss.win != nil && !ss.win.IsDestroyed() {
			ss.win.Update(apply)
		} else {
			apply()
		}
	})
	ss.autoQRMu.Unlock()
}

func (ss *snipOverlaySession) effectiveFontFamily() string {
	f := strings.TrimSpace(ss.fontFamily)
	if f == "" || strings.EqualFold(f, "auto") {
		return ""
	}
	return f
}

func (ss *snipOverlaySession) displayFontLabel() string {
	f := strings.TrimSpace(ss.fontFamily)
	if f == "" || strings.EqualFold(f, "auto") {
		return i18n.T("自动字体", "Auto")
	}
	runes := []rune(f)
	if len(runes) > 12 {
		return string(runes[:12]) + "…"
	}
	return f
}

func (ss *snipOverlaySession) ensureFontOptions() []screencap.FontOption {
	if len(ss.fontOptions) == 0 {
		ss.fontOptions = screencap.ListSystemFonts()
	}
	return ss.fontOptions
}

func (ss *snipOverlaySession) toggleFontPicker() {
	ss.ensureFontOptions()
	ss.fontPickerOpen = !ss.fontPickerOpen
	if ss.fontFilterSig != nil {
		ss.fontFilterSig.Set("")
	}
	if ss.fontPickerOpen {
		ss.dimEditing = false
		ss.palEditing = false
	}
	ss.bumpToolbar()
}

func (ss *snipOverlaySession) selectFontFamily(family string) {
	fam := strings.TrimSpace(family)
	if fam == "" {
		fam = "Auto"
	}
	ss.fontFamily = fam
	ss.fontPickerOpen = false
	if ss.fontFilterSig != nil {
		ss.fontFilterSig.Set("")
	}
	if ss.host != nil && ss.host.deps.ConfigStore != nil {
		_ = ss.host.deps.ConfigStore.Update(func(c *store.Config) {
			c.Screenshot.TextFontFamily = fam
		})
	}
	ss.applyStyleToSelectedAnnotation()
	ss.statusBanner = fmt.Sprintf("%s %s", i18n.T("字体", "Font"), ss.displayFontLabel())
	ss.requestRepaint()
	ss.bumpToolbar()
	if ss.focusCanvasFn != nil {
		ss.focusCanvasFn()
	}
}

func (ss *snipOverlaySession) cycleFontFamily(step int) {
	opts := ss.ensureFontOptions()
	if len(opts) == 0 {
		return
	}
	cur := strings.TrimSpace(ss.fontFamily)
	idx := 0
	for i, opt := range opts {
		if strings.EqualFold(opt.Name, cur) || (i == 0 && (cur == "" || strings.EqualFold(cur, "auto"))) {
			idx = i
			break
		}
	}
	next := (idx + step) % len(opts)
	if next < 0 {
		next += len(opts)
	}
	ss.selectFontFamily(opts[next].Name)
}

type exportQualityPreset struct {
	Format  string
	Quality int
	Label   string
}

var snipQualityPresets = []exportQualityPreset{
	{Format: "png", Quality: 100, Label: "PNG 无损"},
	{Format: "jpg", Quality: 95, Label: "JPG 95%"},
	{Format: "jpg", Quality: 85, Label: "JPG 85%"},
	{Format: "jpg", Quality: 70, Label: "JPG 70%"},
}

func (ss *snipOverlaySession) exportQualityLabel() string {
	ext := strings.ToLower(strings.TrimSpace(ss.exportFormat))
	if ext == "jpg" || ext == "jpeg" {
		q := ss.exportQuality
		if q < 50 || q > 100 {
			q = 92
		}
		return fmt.Sprintf("JPG %d%%", q)
	}
	return i18n.T("PNG 无损", "PNG Lossless")
}

func (ss *snipOverlaySession) cycleExportQuality() {
	ext := strings.ToLower(strings.TrimSpace(ss.exportFormat))
	curIdx := 0
	for i, p := range snipQualityPresets {
		if p.Format == ext && (p.Format == "png" || p.Quality == ss.exportQuality) {
			curIdx = i
			break
		}
	}
	next := snipQualityPresets[(curIdx+1)%len(snipQualityPresets)]
	ss.exportFormat = next.Format
	ss.exportQuality = next.Quality
	if ss.host != nil && ss.host.deps.ConfigStore != nil {
		_ = ss.host.deps.ConfigStore.Update(func(c *store.Config) {
			c.Screenshot.QuickSaveFormat = next.Format
			c.Screenshot.ExportQuality = next.Quality
		})
	}
	ss.statusBanner = fmt.Sprintf("%s %s", i18n.T("画质", "Quality"), ss.exportQualityLabel())
	ss.requestRepaint()
	ss.bumpToolbar()
}

func (ss *snipOverlaySession) selectPenSlot(slot int) {
	cnt := ss.pal.EffectivePenCount()
	slot = clampInt(slot, 0, cnt-1)
	ss.penSlot = slot
	ss.pal.ActiveSlot = slot
	sz := ss.pal.ActivePenSize()
	if sz < 1 {
		sz = 2
	}
	ss.strokeWidthDIP = sz
	ss.brushDiamDIP = max(10, sz*5.0)
	ss.textFontDIP = float64(14 + slot*5)
	ss.numberDiamDIP = float64(18 + slot*4)
	ss.magnifyZoom = math.Round((1.5+float64(slot)*0.75)*10) / 10
	ss.mosaicSize = 6 + slot*4
	ss.blurRadius = 3 + slot*3
	ss.persistPalette()
	ss.applyStyleToSelectedAnnotation()
}

func (ss *snipOverlaySession) activeParamTool() screencap.ToolKind {
	if sel := ss.doc.Selected(); sel != nil {
		return sel.Tool
	}
	return ss.activeTool
}

func (ss *snipOverlaySession) syncStyleFromSelected() {
	sel := ss.doc.Selected()
	if sel == nil {
		return
	}
	sx, _ := ss.imageScale()
	if sx <= 0 {
		sx = 1
	}
	switch sel.Tool {
	case screencap.ToolMagnify:
		if sel.MagnifyZoom >= 1.1 {
			ss.magnifyZoom = math.Round(sel.MagnifyZoom*10) / 10
		}
	case screencap.ToolText:
		if sel.FontSizePx > 0 {
			ss.textFontDIP = math.Round(sel.FontSizePx / sx)
		}
		if sel.FontFamily != "" {
			ss.fontFamily = sel.FontFamily
		} else {
			ss.fontFamily = "Auto"
		}
		ss.textBold = sel.TextBold
		ss.textItalic = sel.TextItalic
	case screencap.ToolNumber:
		if sel.StrokeWidth > 0 {
			ss.numberDiamDIP = math.Round(sel.StrokeWidth / sx)
		}
		if sel.NumberStyle != "" {
			ss.numberStyle = sel.NumberStyle
		} else {
			ss.numberStyle = screencap.NumberFilledCircle
		}
	case screencap.ToolMosaic:
		if sel.MosaicSize > 0 {
			ss.mosaicSize = clampInt(int(math.Round(float64(sel.MosaicSize)/sx)), 4, 48)
		}
		if sel.StrokeWidth > 0 {
			ss.brushDiamDIP = max(8, math.Round(sel.StrokeWidth/sx))
		}
	case screencap.ToolBlur:
		if sel.BlurRadius > 0 {
			ss.blurRadius = clampInt(int(math.Round(float64(sel.BlurRadius)/sx)), 2, 36)
		}
		if sel.StrokeWidth > 0 {
			ss.brushDiamDIP = max(8, math.Round(sel.StrokeWidth/sx))
		}
	case screencap.ToolMarker, screencap.ToolEraser:
		if sel.StrokeWidth > 0 {
			ss.brushDiamDIP = max(8, math.Round(sel.StrokeWidth/sx))
		}
	default:
		if sel.StrokeWidth > 0 {
			ss.strokeWidthDIP = max(1, math.Round((sel.StrokeWidth/sx)*2)/2)
		}
	}
}

// adjustActiveParam steplessly adjusts the active or selected annotation's size/zoom/intensity in place.
func (ss *snipOverlaySession) adjustActiveParam(stepSign int) bool {
	if stepSign == 0 {
		return false
	}
	t := ss.activeParamTool()
	if t == screencap.ToolSelect {
		return false
	}
	dir := 1.0
	if stepSign < 0 {
		dir = -1.0
	}
	switch t {
	case screencap.ToolMagnify:
		next := math.Round((ss.magnifyZoom+dir*0.2)*10) / 10
		next = max(1.2, min(8.0, next))
		if next == ss.magnifyZoom {
			return false
		}
		ss.magnifyZoom = next
		ss.statusBanner = fmt.Sprintf("%s %.1f×", i18n.T("放大倍率", "Magnify"), ss.magnifyZoom)
	case screencap.ToolText:
		next := max(10.0, min(120.0, ss.textFontDIP+dir*2.0))
		if next == ss.textFontDIP {
			return false
		}
		ss.textFontDIP = next
		ss.statusBanner = fmt.Sprintf("%s %.0fpx", i18n.T("字号", "Font"), ss.textFontDIP)
	case screencap.ToolNumber:
		next := max(14.0, min(72.0, ss.numberDiamDIP+dir*2.0))
		if next == ss.numberDiamDIP {
			return false
		}
		ss.numberDiamDIP = next
		ss.statusBanner = fmt.Sprintf("%s Ø%.0fpx", i18n.T("序号尺寸", "Badge"), ss.numberDiamDIP)
	case screencap.ToolMosaic:
		nextM := clampInt(ss.mosaicSize+stepSign*2, 4, 48)
		nextB := max(8.0, min(120.0, ss.brushDiamDIP+dir*4.0))
		if nextM == ss.mosaicSize && nextB == ss.brushDiamDIP {
			return false
		}
		ss.mosaicSize = nextM
		ss.brushDiamDIP = nextB
		ss.statusBanner = fmt.Sprintf("%s %dpx · %s %.0fpx", i18n.T("马赛克", "Mosaic"), ss.mosaicSize, i18n.T("笔刷", "Brush"), ss.brushDiamDIP)
	case screencap.ToolBlur:
		nextR := clampInt(ss.blurRadius+stepSign*2, 2, 36)
		nextB := max(8.0, min(120.0, ss.brushDiamDIP+dir*4.0))
		if nextR == ss.blurRadius && nextB == ss.brushDiamDIP {
			return false
		}
		ss.blurRadius = nextR
		ss.brushDiamDIP = nextB
		ss.statusBanner = fmt.Sprintf("%s %dpx · %s %.0fpx", i18n.T("模糊", "Blur"), ss.blurRadius, i18n.T("笔刷", "Brush"), ss.brushDiamDIP)
	case screencap.ToolMarker, screencap.ToolEraser:
		nextB := max(8.0, min(120.0, ss.brushDiamDIP+dir*4.0))
		if nextB == ss.brushDiamDIP {
			return false
		}
		ss.brushDiamDIP = nextB
		ss.statusBanner = fmt.Sprintf("%s %.0fpx", i18n.T("笔刷", "Brush"), ss.brushDiamDIP)
	default:
		step := 1.0
		if ss.strokeWidthDIP < 6 || (ss.strokeWidthDIP == 6 && dir < 0) {
			step = 0.5
		}
		nextW := math.Round((ss.strokeWidthDIP+dir*step)*2) / 2
		nextW = max(1.0, min(48.0, nextW))
		if nextW == ss.strokeWidthDIP {
			return false
		}
		ss.strokeWidthDIP = nextW
		ss.statusBanner = fmt.Sprintf("%s %s", i18n.T("线宽", "Width"), formatCompactDIP(ss.strokeWidthDIP))
	}
	ss.applyStyleToSelectedAnnotation()
	ss.requestRepaint()
	ss.bumpToolbar()
	return true
}

func formatCompactDIP(v float64) string {
	if math.Abs(v-math.Round(v)) < 0.05 {
		return fmt.Sprintf("%.0fpx", math.Round(v))
	}
	return fmt.Sprintf("%.1fpx", v)
}

func (ss *snipOverlaySession) activeParamLabel() string {
	switch ss.activeParamTool() {
	case screencap.ToolMagnify:
		return fmt.Sprintf("%.1f×", ss.magnifyZoom)
	case screencap.ToolText:
		return fmt.Sprintf("%.0fpx", ss.textFontDIP)
	case screencap.ToolNumber:
		return fmt.Sprintf("Ø%.0f", ss.numberDiamDIP)
	case screencap.ToolMosaic:
		return fmt.Sprintf("%dpx", ss.mosaicSize)
	case screencap.ToolBlur:
		return fmt.Sprintf("%dpx", ss.blurRadius)
	case screencap.ToolMarker, screencap.ToolEraser:
		return fmt.Sprintf("%.0fpx", ss.brushDiamDIP)
	default:
		return formatCompactDIP(ss.penWidthDIP())
	}
}

func (ss *snipOverlaySession) invalidateEditCache() {
	if ss.gpuCache != nil {
		ss.gpuCache.Invalidate()
	}
}

// rebuildRenderedBitmap only uploads the immutable base GPU texture when doc.Base or transparentBoard
// actually changes (e.g. F5 refresh or history replay). Annotation edits, Undo/Redo, rotation, and deletes
// composite directly on GPU in drawCanvas with zero full-screen CPU renders or texture re-uploads.
func (ss *snipOverlaySession) rebuildRenderedBitmap() {
	if ss.doc == nil || ss.doc.Base == nil {
		return
	}
	ss.bmpMu.Lock()
	unchanged := ss.baseBmp != nil && ss.baseBmpSrc == ss.doc.Base && ss.baseBmpTransp == ss.transparentBoard
	ss.bmpMu.Unlock()
	if unchanged {
		return
	}
	disp := ss.doc.Base
	if ss.transparentBoard {
		disp = screencap.CompositeAlphaBackground(ss.doc.Base, screencap.AlphaBgCheckerboard)
	}
	bmp := ui.NewBitmap(disp)
	dispRef := disp
	bmp.ReleasePixelsWith(func() (image.Image, error) { return dispRef, nil })
	pix := bmp.Pixelated()
	ss.bmpMu.Lock()
	ss.baseBmp = bmp
	ss.baseBmpPix = pix
	ss.baseBmpSrc = ss.doc.Base
	ss.baseBmpTransp = ss.transparentBoard
	ss.fullRebuildCount++
	ss.bmpMu.Unlock()
	if ss.gpuCache != nil {
		ss.gpuCache.Invalidate()
	}
}

// appendRenderedAnnotation is O(1) in GPU retained-layer mode: new annotations composite live on GPU.
func (ss *snipOverlaySession) appendRenderedAnnotation(_ screencap.Annotation) {}

// beginInteractiveAnnEdit is O(1) in GPU retained-layer mode (no CPU backdrop snapshot needed).
func (ss *snipOverlaySession) beginInteractiveAnnEdit(_ int) {}

// refreshInteractiveAnnOverlay is O(1) in GPU retained-layer mode (GPU recomposites live on Repaint).
func (ss *snipOverlaySession) refreshInteractiveAnnOverlay(_ bool, _ bool) {}

// flushEditCacheToRendered is O(1) in GPU retained-layer mode.
func (ss *snipOverlaySession) flushEditCacheToRendered() {}

func (ss *snipOverlaySession) imageScale() (sx, sy float64) {
	if ss == nil || ss.doc == nil || ss.doc.Base == nil {
		return 1, 1
	}
	bw := float64(ss.doc.Base.Bounds().Dx())
	bh := float64(ss.doc.Base.Bounds().Dy())
	cw := float64(max(1, ss.canvasW))
	ch := float64(max(1, ss.canvasH))
	return bw / cw, bh / ch
}

func (ss *snipOverlaySession) dipToImage(x, y float32) screencap.PointF {
	sx, sy := ss.imageScale()
	return screencap.PointF{
		X: float64(x) * sx,
		Y: float64(y) * sy,
	}
}

func (ss *snipOverlaySession) imageToDIP(pt screencap.PointF) ui.Point {
	sx, sy := ss.imageScale()
	if sx <= 0 {
		sx = 1
	}
	if sy <= 0 {
		sy = 1
	}
	return ui.Point{
		X: float32(pt.X / sx),
		Y: float32(pt.Y / sy),
	}
}

func (ss *snipOverlaySession) dipRectToImageRect(r ui.Rect) image.Rectangle {
	sx, sy := ss.imageScale()
	x0 := int(math.Round(float64(r.X) * sx))
	y0 := int(math.Round(float64(r.Y) * sy))
	x1 := int(math.Round(float64(r.X+r.W) * sx))
	y1 := int(math.Round(float64(r.Y+r.H) * sy))
	res := image.Rect(x0, y0, x1, y1).Intersect(ss.doc.Base.Bounds())
	if res.Empty() {
		return ss.doc.Base.Bounds()
	}
	return res
}

func (ss *snipOverlaySession) effectiveTargetDIP() ui.Rect {
	if ss.selLocked && ss.selRect.W >= 4 && ss.selRect.H >= 4 {
		return ss.selRect
	}
	if len(ss.hoverStack) > 0 {
		idx := clampInt(ss.hoverDepth, 0, len(ss.hoverStack)-1)
		b := ss.hoverStack[idx].Bounds
		if b.Dx() > 0 && b.Dy() > 0 {
			return ui.Rect{X: float32(b.Min.X), Y: float32(b.Min.Y), W: float32(b.Dx()), H: float32(b.Dy())}
		}
	}
	if ss.hasHoverWin {
		b := ss.hoverWin.Bounds
		return ui.Rect{X: float32(b.Min.X), Y: float32(b.Min.Y), W: float32(b.Dx()), H: float32(b.Dy())}
	}
	return ui.Rect{X: 0, Y: 0, W: ss.canvasW, H: ss.canvasH}
}

func (ss *snipOverlaySession) updateHoverWindow(x, y float32) {
	ss.detMu.RLock()
	elems := ss.elements
	wins := ss.windows
	ss.detMu.RUnlock()

	if len(elems) > 0 {
		stack := screencap.ElementHitStack(elems, int(x), int(y), int(ss.canvasW), int(ss.canvasH))
		ss.hoverStack = stack
		// Default to the window layer so single-click reliably snaps the full window;
		// scrolling mouse wheel or pressing Tab/[/] steps cleanly into child elements or up to full screen.
		winIdx := 0
		for i, el := range stack {
			if el.Role == "window" {
				winIdx = i
				break
			}
		}
		ss.hoverDepth = winIdx
		if len(stack) > 0 {
			el := stack[winIdx]
			ss.hoverWin = screencap.DetectedWindow{Title: el.Title, Bounds: el.Bounds, PID: el.PID}
			ss.hasHoverWin = true
			return
		}
	}
	w, ok := screencap.HitTestWindow(wins, int(x), int(y), int(ss.canvasW), int(ss.canvasH))
	ss.hoverWin = w
	ss.hasHoverWin = ok || (w.Bounds.Dx() > 0 && w.Bounds.Dy() > 0)
	ss.hoverStack = nil
	ss.hoverDepth = 0
}

// stepElementHierarchy moves between child (delta < 0) and parent/window/screen (delta > 0) UI elements.
func (ss *snipOverlaySession) stepElementHierarchy(delta int) bool {
	if ss.selLocked || len(ss.hoverStack) <= 1 {
		return false
	}
	next := clampInt(ss.hoverDepth+delta, 0, len(ss.hoverStack)-1)
	if next == ss.hoverDepth {
		return false
	}
	ss.hoverDepth = next
	el := ss.hoverStack[next]
	ss.hoverWin = screencap.DetectedWindow{Title: el.Title, Bounds: el.Bounds, PID: el.PID}
	ss.hasHoverWin = true
	return true
}

func (ss *snipOverlaySession) onHoverMove(x, y float32) bool {
	ss.mouseX = x
	ss.mouseY = y
	ss.hasMouse = true
	if !ss.selLocked && ss.gesture == gestureNone {
		ss.updateHoverWindow(x, y)
		return true
	}
	if ss.gesture != gestureNone {
		return true
	}
	hdl := hitTestHandles(ss.selRect, x, y)
	hdlChanged := hdl != ss.lastHoverHdl
	ss.lastHoverHdl = hdl
	if hdlChanged || hdl != handleNone {
		return true
	}
	return ss.isFreehandPaintTool(ss.activeTool)
}

func aspectRatioValue(r screencap.AspectRatio) float32 {
	switch r {
	case screencap.Ratio1x1:
		return 1.0
	case screencap.Ratio4x3:
		return 4.0 / 3.0
	case screencap.Ratio3x2:
		return 3.0 / 2.0
	case screencap.Ratio16x9:
		return 16.0 / 9.0
	case screencap.Ratio21x9:
		return 21.0 / 9.0
	default:
		return 0
	}
}

func normalizeDIPRectWithRatio(x0, y0, x1, y1, maxW, maxH float32, ratio screencap.AspectRatio, forceSquare bool) ui.Rect {
	dx := x1 - x0
	dy := y1 - y0
	targetRatio := aspectRatioValue(ratio)
	if forceSquare {
		targetRatio = 1.0
	}
	if targetRatio > 0 {
		absX := float32(math.Abs(float64(dx)))
		absY := float32(math.Abs(float64(dy)))
		if targetRatio == 1.0 {
			side := max(absX, absY)
			if dx < 0 {
				x1 = x0 - side
			} else {
				x1 = x0 + side
			}
			if dy < 0 {
				y1 = y0 - side
			} else {
				y1 = y0 + side
			}
		} else {
			h := absX / targetRatio
			if h < 1 {
				h = 1
			}
			if dy < 0 {
				y1 = y0 - h
			} else {
				y1 = y0 + h
			}
		}
	}
	lx := max(0, min(x0, x1))
	ly := max(0, min(y0, y1))
	rx := min(maxW, max(x0, x1))
	ry := min(maxH, max(y0, y1))
	return ui.Rect{X: lx, Y: ly, W: max(0, rx-lx), H: max(0, ry-ly)}
}

func normalizeDIPRect(x0, y0, x1, y1, maxW, maxH float32, square bool) ui.Rect {
	return normalizeDIPRectWithRatio(x0, y0, x1, y1, maxW, maxH, screencap.RatioFree, square)
}

func hitTestHandles(sel ui.Rect, x, y float32) snipHandle {
	const tol = 8.0
	pts := []struct {
		h  snipHandle
		hx float32
		hy float32
	}{
		{handleNW, sel.X, sel.Y},
		{handleNE, sel.X + sel.W, sel.Y},
		{handleSE, sel.X + sel.W, sel.Y + sel.H},
		{handleSW, sel.X, sel.Y + sel.H},
		{handleN, sel.X + sel.W*0.5, sel.Y},
		{handleE, sel.X + sel.W, sel.Y + sel.H*0.5},
		{handleS, sel.X + sel.W*0.5, sel.Y + sel.H},
		{handleW, sel.X, sel.Y + sel.H*0.5},
	}
	for _, p := range pts {
		if float32(math.Abs(float64(x-p.hx))) <= tol && float32(math.Abs(float64(y-p.hy))) <= tol {
			return p.h
		}
	}
	return handleNone
}

func hitTestAnnHandles(box ui.Rect, canRotate bool, x, y float32) snipHandle {
	if canRotate {
		rx := box.X + box.W*0.5
		ry := box.Y - 22
		if math.Hypot(float64(x-rx), float64(y-ry)) <= 10 {
			return handleRotate
		}
	}
	return hitTestHandles(box, x, y)
}

func applyHandleResizeWithRatio(orig ui.Rect, h snipHandle, dx, dy, maxW, maxH float32, ratio screencap.AspectRatio) ui.Rect {
	x0, y0, x1, y1 := orig.X, orig.Y, orig.X+orig.W, orig.Y+orig.H
	switch h {
	case handleNW:
		x0 += dx
		y0 += dy
	case handleN:
		y0 += dy
	case handleNE:
		x1 += dx
		y0 += dy
	case handleE:
		x1 += dx
	case handleSE:
		x1 += dx
		y1 += dy
	case handleS:
		y1 += dy
	case handleSW:
		x0 += dx
		y1 += dy
	case handleW:
		x0 += dx
	}
	r := normalizeDIPRect(x0, y0, x1, y1, maxW, maxH, false)
	if target := aspectRatioValue(ratio); target > 0 {
		if h == handleN || h == handleS {
			r.W = min(maxW-r.X, r.H*target)
		} else {
			r.H = min(maxH-r.Y, r.W/target)
		}
	}
	if r.W < 8 {
		r.W = 8
	}
	if r.H < 8 {
		r.H = 8
	}
	return r
}

func applyHandleResize(orig ui.Rect, h snipHandle, dx, dy, maxW, maxH float32) ui.Rect {
	return applyHandleResizeWithRatio(orig, h, dx, dy, maxW, maxH, screencap.RatioFree)
}

func rectContains(r ui.Rect, x, y float32) bool {
	return x >= r.X && x <= r.X+r.W && y >= r.Y && y <= r.Y+r.H
}

func (ss *snipOverlaySession) isFreehandPaintTool(t screencap.ToolKind) bool {
	if t == screencap.ToolPencil {
		return true
	}
	if t == screencap.ToolMarker || t == screencap.ToolMosaic || t == screencap.ToolBlur || t == screencap.ToolEraser {
		return ss.brushShapeFor(t) == screencap.BrushFreehand
	}
	return false
}

func (ss *snipOverlaySession) hitTestLineEndpoints(sel *screencap.Annotation, x, y float32) int {
	if sel == nil || (sel.Tool != screencap.ToolLine && sel.Tool != screencap.ToolArrow) || len(sel.Points) < 2 {
		return -1
	}
	const tol = 10.0
	for i := 0; i < 2; i++ {
		pt := ss.imageToDIP(sel.Points[i])
		if math.Hypot(float64(x-pt.X), float64(y-pt.Y)) <= tol {
			return i
		}
	}
	return -1
}

func snapAngle45(x0, y0, x1, y1 float32) (float32, float32) {
	dx := float64(x1 - x0)
	dy := float64(y1 - y0)
	dist := math.Hypot(dx, dy)
	if dist < 1e-3 {
		return x1, y1
	}
	ang := math.Atan2(dy, dx)
	snapped := math.Round(ang/(math.Pi/4.0)) * (math.Pi / 4.0)
	return x0 + float32(dist*math.Cos(snapped)), y0 + float32(dist*math.Sin(snapped))
}

func (ss *snipOverlaySession) selectedAnnDIPBox() (ui.Rect, bool) {
	sel := ss.doc.Selected()
	if sel == nil {
		return ui.Rect{}, false
	}
	x0, y0, x1, y1 := screencap.AnnotationBounds(*sel)
	p0 := ss.imageToDIP(screencap.PointF{X: x0, Y: y0})
	p1 := ss.imageToDIP(screencap.PointF{X: x1, Y: y1})
	return ui.Rect{X: p0.X, Y: p0.Y, W: max(12, p1.X-p0.X), H: max(12, p1.Y-p0.Y)}, true
}

func (ss *snipOverlaySession) applyStyleToSelectedAnnotation() {
	sel := ss.doc.Selected()
	if sel == nil {
		return
	}
	updated := *sel
	sx, _ := ss.imageScale()
	if sx <= 0 {
		sx = 1
	}
	updated.Color = screencap.FromNRGBA(ss.pal.ColorForTool(updated.Tool))
	if ss.isFreehandPaintTool(updated.Tool) && updated.Tool != screencap.ToolPencil {
		updated.StrokeWidth = max(6, ss.brushDiameterDIP(updated.Tool)*sx)
	} else {
		updated.StrokeWidth = max(1.0, ss.penWidthDIP()*sx)
	}
	updated.Pattern = ss.pattern
	updated.Filled = ss.filled
	updated.FillColor = screencap.FromNRGBA(ss.fillColor)
	updated.OutlineColor = screencap.FromNRGBA(ss.outlineColor)
	updated.OutlineWidth = float64(ss.outlineWidth) * sx
	updated.ArrowStyle = ss.arrowStyle
	updated.ArrowDirection = ss.arrowDir
	updated.BrushShape = ss.brushShapeFor(updated.Tool)
	switch updated.Tool {
	case screencap.ToolText:
		updated.FontSizePx = max(10, ss.textFontDIP) * sx
		updated.FontFamily = ss.effectiveFontFamily()
		updated.TextBold = ss.textBold
		updated.TextItalic = ss.textItalic
		updated.FontScale = max(2, int(math.Round(float64(ss.penSlot+2)*sx)))
	case screencap.ToolNumber:
		updated.StrokeWidth = max(14, ss.numberDiamDIP) * sx
		updated.FontScale = max(1, int(math.Round(float64(ss.penSlot+1)*sx)))
		updated.NumberStyle = ss.numberStyle
	case screencap.ToolMagnify:
		updated.MagnifyZoom = ss.magnifyZoom
	case screencap.ToolMosaic:
		updated.MosaicSize = max(4, int(math.Round(float64(ss.mosaicSize)*sx)))
	case screencap.ToolBlur:
		updated.BlurRadius = max(2, int(math.Round(float64(ss.blurRadius)*sx)))
	}
	if ss.doc.Update(updated) {
		ss.beginInteractiveAnnEdit(updated.ID)
		ss.refreshInteractiveAnnOverlay(true, false)
		ss.requestRepaint()
	}
}

func (ss *snipOverlaySession) commitPendingText() bool {
	if !ss.textEditing {
		return false
	}
	txt := strings.TrimSpace(ss.textDraftSig.Peek())
	editID := ss.editingTextAnnID
	ss.textEditing = false
	ss.editingTextAnnID = 0
	ss.textDraftSig.Set("")
	ss.bumpTextEditor()
	if ss.focusCanvasFn != nil {
		ss.focusCanvasFn()
	}
	if txt == "" {
		return true
	}
	sx, _ := ss.imageScale()
	if sx <= 0 {
		sx = 1
	}
	col := ss.pal.ColorForTool(screencap.ToolText)
	if editID > 0 {
		for _, a := range ss.doc.Annotations {
			if a.ID == editID {
				a.Text = txt
				a.Color = screencap.FromNRGBA(col)
				a.Filled = ss.filled
				a.FillColor = screencap.FromNRGBA(ss.fillColor)
				a.OutlineColor = screencap.FromNRGBA(ss.outlineColor)
				a.OutlineWidth = float64(ss.outlineWidth) * sx
				a.FontSizePx = max(10, ss.textFontDIP) * sx
				a.FontFamily = ss.effectiveFontFamily()
				a.TextBold = ss.textBold
				a.TextItalic = ss.textItalic
				ss.doc.Update(a)
				ss.rebuildRenderedBitmap()
				return true
			}
		}
	}
	imgPt := ss.dipToImage(ss.textPosDIP.X, ss.textPosDIP.Y)
	added := ss.doc.Add(screencap.Annotation{
		Tool:         screencap.ToolText,
		X:            imgPt.X,
		Y:            imgPt.Y,
		Text:         txt,
		Color:        screencap.FromNRGBA(col),
		Filled:       ss.filled,
		FillColor:    screencap.FromNRGBA(ss.fillColor),
		OutlineColor: screencap.FromNRGBA(ss.outlineColor),
		OutlineWidth: float64(ss.outlineWidth) * sx,
		FontScale:    max(2, int(math.Round(float64(ss.penSlot+2)*sx))),
		FontSizePx:   max(10, ss.textFontDIP) * sx,
		FontFamily:   ss.effectiveFontFamily(),
		TextBold:     ss.textBold,
		TextItalic:   ss.textItalic,
	})
	ss.appendRenderedAnnotation(added)
	return true
}

func (ss *snipOverlaySession) commitActivePolyline() bool {
	if ss.gesture != gesturePolyline {
		return false
	}
	ss.gesture = gestureNone
	pts := append([]screencap.PointF(nil), ss.drawPoints...)
	ss.drawPoints = nil
	if len(pts) < 2 {
		return false
	}
	sx, _ := ss.imageScale()
	if sx <= 0 {
		sx = 1
	}
	col := ss.pal.ColorForTool(screencap.ToolPolyline)
	added := ss.doc.Add(screencap.Annotation{
		Tool:        screencap.ToolPolyline,
		Points:      pts,
		Color:       screencap.FromNRGBA(col),
		StrokeWidth: max(1.0, ss.penWidthDIP()*sx),
		Pattern:     ss.pattern,
	})
	ss.appendRenderedAnnotation(added)
	return true
}

func (ss *snipOverlaySession) onCanvasScroll(se ui.ScrollEvent) bool {
	if se.DY == 0 {
		return false
	}
	// 1. Before selection is locked: mouse wheel steps UI element parent <-> child hierarchy.
	if !ss.selLocked {
		delta := 1 // step up to parent
		if se.DY > 0 {
			delta = -1 // step down to child
		}
		if ss.stepElementHierarchy(delta) {
			return true
		}
		return false
	}

	// 2. Ctrl/Alt + Scroll adjusts annotation color opacity (10%..100%) live.
	if se.Mods&ui.Alt != 0 || se.Mods&ui.Ctrl != 0 || se.Mods&ui.Cmd != 0 {
		delta := 5
		if se.DY > 0 {
			delta = -5
		}
		ss.pal.AdjustOpacity(delta)
		ss.persistPalette()
		ss.applyStyleToSelectedAnnotation()
		ss.statusBanner = fmt.Sprintf("%s %d%%", i18n.T("透明度", "Opacity"), ss.pal.OpacityPct)
		ss.bumpToolbar()
		return true
	}

	// 3. Stepless in-place parameter adjustment for any active tool or selected annotation
	// (magnifier zoom, text font size, step badge diameter, brush width, stroke thickness).
	if ss.activeTool != screencap.ToolSelect || ss.doc.SelectedID != 0 {
		stepSign := 1
		if se.DY > 0 {
			stepSign = -1
		}
		return ss.adjustActiveParam(stepSign)
	}
	return false
}

func (ss *snipOverlaySession) onCanvasPointer(ev ui.PointerEvent) (rebuildToolbar bool) {
	ss.mouseX = ev.X
	ss.mouseY = ev.Y
	ss.hasMouse = true

	switch ev.Kind {
	case ui.PointerPress:
		// Right-click: finish active polyline, close popovers, step back, or exit overlay.
		if ev.Button == 1 {
			if ss.gesture == gesturePolyline {
				ss.commitActivePolyline()
				return true
			}
			if ss.textEditing {
				ss.cancelTextEditor()
				return true
			}
			if ss.dimEditing || ss.palEditing {
				ss.dimEditing = false
				ss.palEditing = false
				return true
			}
			if ss.selLocked {
				if ss.activeTool != screencap.ToolSelect {
					ss.activeTool = screencap.ToolSelect
					return true
				}
				if ss.doc.SelectedID != 0 {
					ss.flushEditCacheToRendered()
					ss.doc.SelectedID = 0
					return true
				}
				ss.flushEditCacheToRendered()
				ss.selLocked = false
				ss.selRect = ui.Rect{}
				ss.doc.SelectedID = 0
				ss.updateHoverWindow(ev.X, ev.Y)
				return true
			}
			ss.closeOverlay()
			return false
		}
		if ev.Button != 0 {
			return false
		}

		// Commit any active floating text box when clicking back on the canvas.
		if ss.commitPendingText() {
			rebuildToolbar = true
		}

		// Polyline multi-vertex click continuation.
		if ss.gesture == gesturePolyline {
			cx := max(ss.selRect.X, min(ev.X, ss.selRect.X+ss.selRect.W))
			cy := max(ss.selRect.Y, min(ev.Y, ss.selRect.Y+ss.selRect.H))
			if ev.Mods&ui.Shift != 0 && len(ss.drawPoints) > 0 {
				prevDIP := ss.imageToDIP(ss.drawPoints[len(ss.drawPoints)-1])
				cx, cy = snapAngle45(prevDIP.X, prevDIP.Y, cx, cy)
				cx = max(ss.selRect.X, min(cx, ss.selRect.X+ss.selRect.W))
				cy = max(ss.selRect.Y, min(cy, ss.selRect.Y+ss.selRect.H))
			}
			pt := ss.dipToImage(cx, cy)
			if ev.Clicks >= 2 {
				ss.drawPoints = append(ss.drawPoints, pt)
				ss.commitActivePolyline()
				return true
			}
			ss.drawPoints = append(ss.drawPoints, pt)
			ss.currX, ss.currY = cx, cy
			return false
		}

		// Double-click inside locked selection:
		// if hitting a text annotation, open inline text re-edit; otherwise finish & copy.
		if ss.selLocked && ev.Clicks >= 2 && rectContains(ss.selRect, ev.X, ev.Y) {
			imgPt := ss.dipToImage(ev.X, ev.Y)
			if hit := ss.doc.HitTest(imgPt.X, imgPt.Y); hit != 0 {
				ss.doc.SelectedID = hit
				ss.syncStyleFromSelected()
				if sel := ss.doc.Selected(); sel != nil && sel.Tool == screencap.ToolText {
					ss.openTextEditor(ss.imageToDIP(screencap.PointF{X: sel.X, Y: sel.Y}), sel.ID, sel.Text)
					return true
				}
			}
			if ss.activeTool != screencap.ToolNumber && !ss.isFreehandPaintTool(ss.activeTool) {
				ss.commitCopy()
				return false
			}
		}

		if !ss.selLocked {
			ss.updateHoverWindow(ev.X, ev.Y)
			ss.gesture = gestureRubberBand
			ss.pressX, ss.pressY = ev.X, ev.Y
			ss.currX, ss.currY = ev.X, ev.Y
			return false
		}

		// 1. Direct manipulation: check the selected annotation's endpoint, rotation & 8 resize handles
		// FIRST regardless of activeTool, so users can immediately tweak a just-drawn shape without switching tools.
		if sel := ss.doc.Selected(); sel != nil && !ss.isFreehandPaintTool(ss.activeTool) {
			if ep := ss.hitTestLineEndpoints(sel, ev.X, ev.Y); ep >= 0 {
				ss.doc.BeginEdit()
				ss.gesture = gestureDragEndpoint
				ss.dragAnnID = sel.ID
				ss.dragEndpointIdx = ep
				ss.pressX, ss.pressY = ev.X, ev.Y
				ss.beginInteractiveAnnEdit(sel.ID)
				return true
			}
			if sel.Tool != screencap.ToolLine && sel.Tool != screencap.ToolArrow {
				if annBox, ok := ss.selectedAnnDIPBox(); ok {
					hdl := hitTestAnnHandles(annBox, screencap.CanRotate(sel.Tool), ev.X, ev.Y)
					if hdl == handleRotate {
						ss.doc.BeginEdit()
						ss.gesture = gestureRotateAnn
						ss.dragAnnID = sel.ID
						ss.origAnnRot = sel.RotationDeg
						ss.pressX, ss.pressY = ev.X, ev.Y
						ss.beginInteractiveAnnEdit(sel.ID)
						return true
					}
					if hdl != handleNone {
						ss.doc.BeginEdit()
						x0, y0, x1, y1 := screencap.AnnotationBounds(*sel)
						ss.gesture = gestureResizeAnn
						ss.activeHdl = hdl
						ss.dragAnnID = sel.ID
						ss.origAnnBox = [4]float64{x0, y0, x1, y1}
						ss.pressX, ss.pressY = ev.X, ev.Y
						ss.beginInteractiveAnnEdit(sel.ID)
						return true
					}
				}
			}
		}

		// 2. Check the 8 outer selection resize handles.
		if hdl := hitTestHandles(ss.selRect, ev.X, ev.Y); hdl != handleNone {
			ss.flushEditCacheToRendered()
			ss.gesture = gestureResizeSel
			ss.activeHdl = hdl
			ss.pressX, ss.pressY = ev.X, ev.Y
			ss.origSel = ss.selRect
			return true
		}

		// 3. Inside locked selection: pan magnifier viewport, move selected annotation, select/move, or draw new annotation directly on screen.
		if rectContains(ss.selRect, ev.X, ev.Y) {
			imgPt := ss.dipToImage(ev.X, ev.Y)
			chooseAnnGesture := func(hit int) snipGesture {
				sel := ss.doc.Selected()
				if sel != nil && sel.ID == hit && sel.Tool == screencap.ToolMagnify && ev.Mods&ui.Alt == 0 {
					if annBox, ok := ss.selectedAnnDIPBox(); ok {
						const rimMargin = float32(10)
						inInterior := annBox.W > rimMargin*2+8 && annBox.H > rimMargin*2+8 &&
							ev.X > annBox.X+rimMargin && ev.X < annBox.X+annBox.W-rimMargin &&
							ev.Y > annBox.Y+rimMargin && ev.Y < annBox.Y+annBox.H-rimMargin
						if inInterior {
							return gesturePanMagnify
						}
					}
				}
				return gestureMoveAnn
			}

			if ss.activeTool == screencap.ToolSelect {
				if hit := ss.doc.HitTest(imgPt.X, imgPt.Y); hit != 0 {
					if ss.doc.SelectedID != hit {
						ss.flushEditCacheToRendered()
					}
					ss.doc.SelectedID = hit
					ss.syncStyleFromSelected()
					ss.doc.BeginEdit()
					ss.gesture = chooseAnnGesture(hit)
					ss.dragAnnID = hit
					ss.lastMoveImg = imgPt
					ss.beginInteractiveAnnEdit(hit)
					return true
				}
				ss.flushEditCacheToRendered()
				ss.doc.SelectedID = 0
				ss.gesture = gestureMoveSel
				ss.pressX, ss.pressY = ev.X, ev.Y
				ss.origSel = ss.selRect
				return true
			}

			// Allow direct dragging/panning of the currently selected shape/arrow/magnifier/text even while a drawing tool is active.
			if ss.doc.SelectedID != 0 && !ss.isFreehandPaintTool(ss.activeTool) && ss.activeTool != screencap.ToolNumber {
				if hit := ss.doc.HitTest(imgPt.X, imgPt.Y); hit == ss.doc.SelectedID {
					ss.syncStyleFromSelected()
					ss.doc.BeginEdit()
					ss.gesture = chooseAnnGesture(hit)
					ss.dragAnnID = hit
					ss.lastMoveImg = imgPt
					ss.beginInteractiveAnnEdit(hit)
					return true
				}
			}

			ss.flushEditCacheToRendered()

			if ss.activeTool == screencap.ToolNumber {
				sx, _ := ss.imageScale()
				if sx <= 0 {
					sx = 1
				}
				added := ss.doc.Add(screencap.Annotation{
					Tool:        screencap.ToolNumber,
					X:           imgPt.X,
					Y:           imgPt.Y,
					Color:       screencap.FromNRGBA(ss.pal.ColorForTool(screencap.ToolNumber)),
					StrokeWidth: max(14, ss.numberDiamDIP) * sx,
					FontScale:   max(1, int(math.Round(float64(ss.penSlot+1)*sx))),
					NumberStyle: ss.numberStyle,
				})
				ss.appendRenderedAnnotation(added)
				return true
			}

			if ss.activeTool == screencap.ToolText {
				ss.openTextEditor(ui.Point{X: ev.X, Y: ev.Y}, 0, "")
				return true
			}

			if ss.activeTool == screencap.ToolPolyline {
				ss.gesture = gesturePolyline
				ss.pressX, ss.pressY = ev.X, ev.Y
				ss.currX, ss.currY = ev.X, ev.Y
				ss.drawPoints = []screencap.PointF{imgPt}
				return true
			}

			ss.gesture = gestureDrawAnn
			ss.pressX, ss.pressY = ev.X, ev.Y
			ss.currX, ss.currY = ev.X, ev.Y
			ss.drawPoints = []screencap.PointF{imgPt}
			return true
		}

		// 4. Clicking outside locked selection starts a fresh selection box when in Select mode.
		if ss.activeTool == screencap.ToolSelect {
			ss.flushEditCacheToRendered()
			ss.doc.SelectedID = 0
			ss.gesture = gestureRubberBand
			ss.pressX, ss.pressY = ev.X, ev.Y
			ss.currX, ss.currY = ev.X, ev.Y
			return true
		}

	case ui.PointerMove:
		switch ss.gesture {
		case gestureNone:
			if !ss.selLocked {
				ss.updateHoverWindow(ev.X, ev.Y)
			}
		case gesturePolyline:
			cx := max(ss.selRect.X, min(ev.X, ss.selRect.X+ss.selRect.W))
			cy := max(ss.selRect.Y, min(ev.Y, ss.selRect.Y+ss.selRect.H))
			if ev.Mods&ui.Shift != 0 && len(ss.drawPoints) > 0 {
				prevDIP := ss.imageToDIP(ss.drawPoints[len(ss.drawPoints)-1])
				cx, cy = snapAngle45(prevDIP.X, prevDIP.Y, cx, cy)
				cx = max(ss.selRect.X, min(cx, ss.selRect.X+ss.selRect.W))
				cy = max(ss.selRect.Y, min(cy, ss.selRect.Y+ss.selRect.H))
			}
			ss.currX, ss.currY = cx, cy
		case gestureRubberBand:
			ss.currX, ss.currY = ev.X, ev.Y
			if math.Hypot(float64(ev.X-ss.pressX), float64(ev.Y-ss.pressY)) > 4 {
				ss.selLocked = true
				ss.selRect = normalizeDIPRectWithRatio(ss.pressX, ss.pressY, ev.X, ev.Y, ss.canvasW, ss.canvasH, ss.aspectRatio, ev.Mods&ui.Shift != 0)
			}
		case gestureMoveSel:
			dx := ev.X - ss.pressX
			dy := ev.Y - ss.pressY
			nx := max(0, min(ss.origSel.X+dx, ss.canvasW-ss.origSel.W))
			ny := max(0, min(ss.origSel.Y+dy, ss.canvasH-ss.origSel.H))
			ss.selRect = ui.Rect{X: nx, Y: ny, W: ss.origSel.W, H: ss.origSel.H}
		case gestureResizeSel:
			ss.selRect = applyHandleResizeWithRatio(ss.origSel, ss.activeHdl, ev.X-ss.pressX, ev.Y-ss.pressY, ss.canvasW, ss.canvasH, ss.aspectRatio)
		case gestureMoveAnn:
			imgPt := ss.dipToImage(ev.X, ev.Y)
			dx := imgPt.X - ss.lastMoveImg.X
			dy := imgPt.Y - ss.lastMoveImg.Y
			if dx != 0 || dy != 0 {
				ss.doc.MoveByNoUndo(ss.dragAnnID, dx, dy)
				ss.lastMoveImg = imgPt
				ss.refreshInteractiveAnnOverlay(false, true)
			}
		case gesturePanMagnify:
			imgPt := ss.dipToImage(ev.X, ev.Y)
			dx := imgPt.X - ss.lastMoveImg.X
			dy := imgPt.Y - ss.lastMoveImg.Y
			if dx != 0 || dy != 0 {
				zoom := ss.magnifyZoom
				if sel := ss.doc.Selected(); sel != nil && sel.ID == ss.dragAnnID && sel.MagnifyZoom >= 1.15 {
					zoom = sel.MagnifyZoom
				}
				if zoom < 1.15 {
					zoom = 2.0
				}
				// Pan source opposite to pointer drag so magnified pixels follow the hand 1:1.
				ss.doc.PanMagnifyNoUndo(ss.dragAnnID, -dx/zoom, -dy/zoom)
				ss.lastMoveImg = imgPt
				ss.refreshInteractiveAnnOverlay(false, true)
			}
		case gestureDragEndpoint:
			cx := max(ss.selRect.X, min(ev.X, ss.selRect.X+ss.selRect.W))
			cy := max(ss.selRect.Y, min(ev.Y, ss.selRect.Y+ss.selRect.H))
			if ev.Mods&ui.Shift != 0 {
				if sel := ss.doc.Selected(); sel != nil && len(sel.Points) >= 2 {
					other := ss.imageToDIP(sel.Points[1-ss.dragEndpointIdx])
					cx, cy = snapAngle45(other.X, other.Y, cx, cy)
					cx = max(ss.selRect.X, min(cx, ss.selRect.X+ss.selRect.W))
					cy = max(ss.selRect.Y, min(cy, ss.selRect.Y+ss.selRect.H))
				}
			}
			ss.doc.SetEndpointNoUndo(ss.dragAnnID, ss.dragEndpointIdx, ss.dipToImage(cx, cy))
			ss.refreshInteractiveAnnOverlay(false, true)
		case gestureResizeAnn:
			sx, sy := ss.imageScale()
			dx := float64(ev.X-ss.pressX) * sx
			dy := float64(ev.Y-ss.pressY) * sy
			x0, y0, x1, y1 := ss.origAnnBox[0], ss.origAnnBox[1], ss.origAnnBox[2], ss.origAnnBox[3]
			switch ss.activeHdl {
			case handleNW:
				x0 += dx
				y0 += dy
			case handleN:
				y0 += dy
			case handleNE:
				x1 += dx
				y0 += dy
			case handleE:
				x1 += dx
			case handleSE:
				x1 += dx
				y1 += dy
			case handleS:
				y1 += dy
			case handleSW:
				x0 += dx
				y1 += dy
			case handleW:
				x0 += dx
			}
			if x0 > x1 {
				x0, x1 = x1, x0
			}
			if y0 > y1 {
				y0, y1 = y1, y0
			}
			if x1-x0 >= 8 && y1-y0 >= 8 {
				ss.doc.ResizeNoUndo(ss.dragAnnID, x0, y0, x1-x0, y1-y0)
				ss.refreshInteractiveAnnOverlay(false, true)
			}
		case gestureRotateAnn:
			if annBox, ok := ss.selectedAnnDIPBox(); ok {
				cx := annBox.X + annBox.W*0.5
				cy := annBox.Y + annBox.H*0.5
				ang := math.Atan2(float64(ev.Y-cy), float64(ev.X-cx))*180.0/math.Pi + 90.0
				if ev.Mods&ui.Shift != 0 {
					ang = math.Round(ang/15.0) * 15.0
				}
				ss.doc.SetRotationNoUndo(ss.dragAnnID, ang)
				ss.refreshInteractiveAnnOverlay(false, true)
			}
		case gestureDrawAnn:
			cx := max(ss.selRect.X, min(ev.X, ss.selRect.X+ss.selRect.W))
			cy := max(ss.selRect.Y, min(ev.Y, ss.selRect.Y+ss.selRect.H))
			if ev.Mods&ui.Shift != 0 {
				if ss.activeTool == screencap.ToolLine || ss.activeTool == screencap.ToolArrow {
					cx, cy = snapAngle45(ss.pressX, ss.pressY, cx, cy)
					cx = max(ss.selRect.X, min(cx, ss.selRect.X+ss.selRect.W))
					cy = max(ss.selRect.Y, min(cy, ss.selRect.Y+ss.selRect.H))
				} else if ss.isFreehandPaintTool(ss.activeTool) {
					// Shift draws a crisp straight horizontal or vertical brush/marker line.
					if math.Abs(float64(cx-ss.pressX)) >= math.Abs(float64(cy-ss.pressY)) {
						cy = ss.pressY
					} else {
						cx = ss.pressX
					}
				} else {
					// Shift constrains rect/round-rect/ellipse/magnify/box-mosaic to perfect square/circle.
					dx := cx - ss.pressX
					dy := cy - ss.pressY
					side := max(float32(math.Abs(float64(dx))), float32(math.Abs(float64(dy))))
					if dx < 0 {
						cx = ss.pressX - side
					} else {
						cx = ss.pressX + side
					}
					if dy < 0 {
						cy = ss.pressY - side
					} else {
						cy = ss.pressY + side
					}
				}
			}
			ss.currX, ss.currY = cx, cy
			if ss.isFreehandPaintTool(ss.activeTool) {
				imgPt := ss.dipToImage(cx, cy)
				if ev.Mods&ui.Shift != 0 && len(ss.drawPoints) >= 1 {
					ss.drawPoints = []screencap.PointF{ss.drawPoints[0], imgPt}
				} else if len(ss.drawPoints) == 0 || math.Hypot(imgPt.X-ss.drawPoints[len(ss.drawPoints)-1].X, imgPt.Y-ss.drawPoints[len(ss.drawPoints)-1].Y) >= 1.5 {
					ss.drawPoints = append(ss.drawPoints, imgPt)
				}
			}
		}

	case ui.PointerCancel:
		ss.gesture = gestureNone
		ss.drawPoints = nil
		ss.flushEditCacheToRendered()
		return true

	case ui.PointerRelease:
		ss.refocusCanvas()
		if ss.gesture == gestureNone || ss.gesture == gesturePolyline {
			return false
		}
		g := ss.gesture
		ss.gesture = gestureNone
		switch g {
		case gestureRubberBand:
			dist := math.Hypot(float64(ev.X-ss.pressX), float64(ev.Y-ss.pressY))
			if dist <= 4 {
				ss.selRect = ss.effectiveTargetDIP()
				ss.selLocked = true
			} else {
				r := normalizeDIPRectWithRatio(ss.pressX, ss.pressY, ev.X, ev.Y, ss.canvasW, ss.canvasH, ss.aspectRatio, ev.Mods&ui.Shift != 0)
				if r.W >= 8 && r.H >= 8 {
					ss.selRect = r
					ss.selLocked = true
				}
			}
			if ss.selLocked {
				ss.scheduleAutoQRScan()
			}
			return true
		case gestureMoveSel, gestureResizeSel:
			ss.scheduleAutoQRScan()
			return true
		case gestureMoveAnn, gestureResizeAnn, gestureRotateAnn, gestureDragEndpoint, gesturePanMagnify:
			// Refresh final crisp quality (Catmull-Rom bicubic for magnifier) and bake into renderedImg once.
			ss.flushEditCacheToRendered()
			return true
		case gestureDrawAnn:
			ss.commitDrawnAnnotation()
			return true
		}
	}
	return rebuildToolbar
}

func (ss *snipOverlaySession) penWidthDIP() float64 {
	if ss.strokeWidthDIP >= 1 {
		return ss.strokeWidthDIP
	}
	ss.pal.ActiveSlot = clampInt(ss.penSlot, 0, ss.pal.EffectivePenCount()-1)
	return ss.pal.ActivePenSize()
}

func (ss *snipOverlaySession) commitDrawnAnnotation() {
	sx, _ := ss.imageScale()
	if sx <= 0 {
		sx = 1.0
	}
	p0 := ss.dipToImage(ss.pressX, ss.pressY)
	p1 := ss.dipToImage(ss.currX, ss.currY)
	t := ss.activeTool
	col := ss.pal.ColorForTool(t)
	sh := ss.brushShapeFor(t)

	isBrushTool := t == screencap.ToolMarker || t == screencap.ToolMosaic || t == screencap.ToolBlur || t == screencap.ToolEraser
	if isBrushTool && sh == screencap.BrushFreehand && len(ss.drawPoints) >= 1 {
		pts := append([]screencap.PointF(nil), ss.drawPoints...)
		added := ss.doc.Add(screencap.Annotation{
			Tool:        t,
			Points:      pts,
			Color:       screencap.FromNRGBA(col),
			StrokeWidth: max(6, ss.brushDiameterDIP(t)*sx),
			BrushShape:  screencap.BrushFreehand,
			MosaicSize:  max(4, int(math.Round(float64(ss.mosaicSize)*sx))),
			BlurRadius:  max(2, int(math.Round(float64(ss.blurRadius)*sx))),
		})
		// Freehand brush & eraser strokes should not leave a distracting selection box while painting.
		ss.doc.SelectedID = 0
		ss.drawPoints = nil
		ss.appendRenderedAnnotation(added)
		return
	}

	if t != screencap.ToolPencil && math.Hypot(p1.X-p0.X, p1.Y-p0.Y) < 3 {
		ss.drawPoints = nil
		return
	}

	ann := screencap.Annotation{
		Tool:           t,
		X:              p0.X,
		Y:              p0.Y,
		W:              p1.X - p0.X,
		H:              p1.Y - p0.Y,
		Color:          screencap.FromNRGBA(col),
		FillColor:      screencap.FromNRGBA(ss.fillColor),
		OutlineColor:   screencap.FromNRGBA(ss.outlineColor),
		StrokeWidth:    max(1.0, ss.penWidthDIP()*sx),
		OutlineWidth:   float64(ss.outlineWidth) * sx,
		CornerRadius:   14 * sx,
		Pattern:        ss.pattern,
		ArrowStyle:     ss.arrowStyle,
		ArrowDirection: ss.arrowDir,
		BrushShape:     sh,
		Filled:         ss.filled,
		MosaicSize:     max(4, int(math.Round(float64(ss.mosaicSize)*sx))),
		BlurRadius:     max(2, int(math.Round(float64(ss.blurRadius)*sx))),
		MagnifyZoom:    ss.magnifyZoom,
	}
	if t == screencap.ToolLine || t == screencap.ToolArrow {
		ann.Points = []screencap.PointF{p0, p1}
	} else if t == screencap.ToolPencil {
		ann.Points = append([]screencap.PointF(nil), ss.drawPoints...)
	}
	ss.drawPoints = nil
	added := ss.doc.Add(ann)
	if t == screencap.ToolPencil {
		ss.doc.SelectedID = 0
	}
	ss.appendRenderedAnnotation(added)
}

func (ss *snipOverlaySession) onKey(ev ui.KeyEvent) (handled bool, rebuildToolbar bool) {
	if ss == nil || ss.doc == nil {
		return false, false
	}
	modPrimary := ev.Mods&ui.Ctrl != 0 || ev.Mods&ui.Cmd != 0

	if ss.textEditing {
		if ev.Key == ui.KeyEscape {
			ss.cancelTextEditor()
			return true, true
		}
		// Let ui.TextInput and the system IME (Fcitx5/IBus) handle all text, navigation, and Enter events natively.
		return false, false
	}

	if ss.dimEditing || ss.palEditing || ss.fontPickerOpen {
		if ev.Key == ui.KeyEscape {
			ss.dimEditing = false
			ss.palEditing = false
			ss.fontPickerOpen = false
			if ss.fontFilterSig != nil {
				ss.fontFilterSig.Set("")
			}
			return true, true
		}
		return false, false
	}

	if ev.Key == ui.KeyF2 || (modPrimary && ev.Key == ui.KeyT) {
		ss.commitPin()
		return true, false
	}

	if ev.Key == ui.KeyF5 || (modPrimary && ev.Key == ui.KeyR) {
		ss.refreshBaseCapture()
		return true, true
	}

	if modPrimary {
		switch ev.Key {
		case ui.KeyA:
			ss.selRect = ui.Rect{X: 0, Y: 0, W: ss.canvasW, H: ss.canvasH}
			ss.selLocked = true
			return true, true
		case ui.KeyZ:
			if ev.Mods&ui.Shift != 0 {
				if ss.doc.Redo() {
					ss.rebuildRenderedBitmap()
				}
			} else if ss.doc.Undo() {
				ss.rebuildRenderedBitmap()
			}
			return true, true
		case ui.KeyY:
			if ss.doc.Redo() {
				ss.rebuildRenderedBitmap()
			}
			return true, true
		case ui.KeyC:
			if ev.Mods&ui.Shift != 0 {
				ss.commitCopyAsFile()
			} else {
				ss.commitCopy()
			}
			return true, false
		case ui.KeyS:
			if ev.Mods&ui.Shift != 0 {
				ss.commitManualSaveAs()
			} else {
				ss.commitSave()
			}
			return true, false
		case ui.KeyG:
			if ss.selLocked {
				ss.openDimEditor()
				return true, true
			}
		}
	}

	// Precision 1 physical px keyboard cursor & selection movement + Ctrl+Arrow 4-edge fine adjustment.
	sx, sy := ss.imageScale()
	if sx <= 0 {
		sx = 1
	}
	if sy <= 0 {
		sy = 1
	}
	stepX := float32(1.0 / sx)
	stepY := float32(1.0 / sy)
	nudge := func(dirX, dirY float32) bool {
		if !ss.selLocked {
			mult := float32(1.0)
			if modPrimary {
				mult = 10.0
			}
			dx, dy := dirX*stepX*mult, dirY*stepY*mult
			ss.mouseX = max(0, min(ss.canvasW-stepX, ss.mouseX+dx))
			ss.mouseY = max(0, min(ss.canvasH-stepY, ss.mouseY+dy))
			ss.hasMouse = true
			ss.updateHoverWindow(ss.mouseX, ss.mouseY)
			return true
		}
		if ss.doc.SelectedID != 0 && !ss.isFreehandPaintTool(ss.activeTool) {
			mult := 1.0
			if modPrimary {
				mult = 10.0
			}
			ss.doc.MoveBy(ss.doc.SelectedID, float64(dirX)*mult, float64(dirY)*mult)
			ss.rebuildRenderedBitmap()
			return true
		}
		dx, dy := dirX*stepX, dirY*stepY
		if modPrimary {
			// Ctrl + Arrow adjusts the matching edge outward by 1 physical px;
			// Ctrl + Shift + Arrow pulls that edge inward by 1 physical px.
			inward := ev.Mods&ui.Shift != 0
			switch {
			case dirX < 0: // Left edge
				delta := -stepX
				if inward {
					delta = stepX
				}
				ss.selRect = applyHandleResizeWithRatio(ss.selRect, handleW, delta, 0, ss.canvasW, ss.canvasH, ss.aspectRatio)
			case dirX > 0: // Right edge
				delta := stepX
				if inward {
					delta = -stepX
				}
				ss.selRect = applyHandleResizeWithRatio(ss.selRect, handleE, delta, 0, ss.canvasW, ss.canvasH, ss.aspectRatio)
			case dirY < 0: // Top edge
				delta := -stepY
				if inward {
					delta = stepY
				}
				ss.selRect = applyHandleResizeWithRatio(ss.selRect, handleN, 0, delta, ss.canvasW, ss.canvasH, ss.aspectRatio)
			case dirY > 0: // Bottom edge
				delta := stepY
				if inward {
					delta = -stepY
				}
				ss.selRect = applyHandleResizeWithRatio(ss.selRect, handleS, 0, delta, ss.canvasW, ss.canvasH, ss.aspectRatio)
			}
		} else if ev.Mods&ui.Shift != 0 {
			ss.selRect = applyHandleResizeWithRatio(ss.selRect, handleSE, dx, dy, ss.canvasW, ss.canvasH, ss.aspectRatio)
		} else if ev.Mods&ui.Alt != 0 {
			ss.selRect = applyHandleResizeWithRatio(ss.selRect, handleNW, dx, dy, ss.canvasW, ss.canvasH, ss.aspectRatio)
		} else {
			ss.selRect.X = max(0, min(ss.canvasW-ss.selRect.W, ss.selRect.X+dx))
			ss.selRect.Y = max(0, min(ss.canvasH-ss.selRect.H, ss.selRect.Y+dy))
		}
		ss.scheduleAutoQRScan()
		return true
	}

	switch ev.Key {
	case ui.KeyLeft:
		return nudge(-1, 0), true
	case ui.KeyRight:
		return nudge(1, 0), true
	case ui.KeyUp:
		return nudge(0, -1), true
	case ui.KeyDown:
		return nudge(0, 1), true
	case ui.KeyW:
		if !ss.selLocked {
			return nudge(0, -1), false
		}
	case ui.KeyA:
		if !ss.selLocked {
			return nudge(-1, 0), false
		}
	case ui.KeyS:
		if !ss.selLocked {
			return nudge(0, 1), false
		}
	case ui.KeyD:
		if !ss.selLocked {
			return nudge(1, 0), false
		}
	case ui.KeyEscape:
		if ss.gesture == gesturePolyline {
			ss.commitActivePolyline()
			return true, true
		}
		if ss.gesture != gestureNone {
			ss.gesture = gestureNone
			ss.drawPoints = nil
			return true, true
		}
		ss.closeOverlay()
		return true, false
	case ui.KeyF1:
		if ss.host != nil {
			ss.host.StartSnip()
		}
		return true, false
	case ui.KeySpace:
		if !ss.selLocked {
			ss.selRect = ss.effectiveTargetDIP()
			ss.selLocked = true
			ss.scheduleAutoQRScan()
			return true, true
		}
	case ui.KeyEnter:
		if ss.gesture == gesturePolyline {
			ss.commitActivePolyline()
			return true, true
		}
		ss.commitCopy()
		return true, false
	case ui.KeyDelete, ui.KeyBackspace:
		if ss.doc.SelectedID != 0 && ss.doc.Delete(ss.doc.SelectedID) {
			ss.rebuildRenderedBitmap()
			return true, true
		}
	case ui.KeyTab:
		if !ss.selLocked && len(ss.hoverStack) > 1 {
			if ev.Mods&ui.Shift != 0 {
				ss.stepElementHierarchy(-1)
			} else {
				ss.stepElementHierarchy(1)
			}
			return true, false
		}
		ss.cycleColorFormat()
		return true, false
	case ui.KeyBracketLeft:
		if !ss.selLocked {
			ss.stepElementHierarchy(1)
			return true, false
		}
		if ss.doc.SelectedID != 0 && ss.doc.RotateBy(ss.doc.SelectedID, -15) {
			ss.rebuildRenderedBitmap()
			return true, true
		}
	case ui.KeyBracketRight:
		if !ss.selLocked {
			ss.stepElementHierarchy(-1)
			return true, false
		}
		if ss.doc.SelectedID != 0 && ss.doc.RotateBy(ss.doc.SelectedID, 15) {
			ss.rebuildRenderedBitmap()
			return true, true
		}
	case ui.KeyMinus:
		if ss.selLocked && ss.adjustActiveParam(-1) {
			return true, true
		}
	case ui.KeyEqual:
		if ss.selLocked && ss.adjustActiveParam(1) {
			return true, true
		}
	case ui.KeyComma:
		ss.stepHistoryReplay(1)
		return true, true
	case ui.KeyPeriod:
		ss.stepHistoryReplay(-1)
		return true, true
	case ui.KeyM:
		ss.magCfg.Enabled = !ss.magCfg.Enabled
		return true, true
	case ui.KeyU:
		if ss.sizeUnit == screencap.UnitPX {
			ss.sizeUnit = screencap.UnitDIP
		} else {
			ss.sizeUnit = screencap.UnitPX
		}
		return true, true
	case ui.KeyR:
		if !modPrimary && ss.host != nil {
			if lastSel, ok := ss.host.LastSelection(); ok {
				ss.selRect = clampDIPRect(lastSel, ss.canvasW, ss.canvasH)
				ss.selLocked = true
				return true, true
			}
		}
	case ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5:
		slot := int(ev.Key - ui.Key1)
		if slot < ss.pal.EffectivePenCount() {
			ss.selectPenSlot(slot)
			return true, true
		}
	case ui.KeyC:
		if !modPrimary && ss.hasMouse {
			imgPt := ss.dipToImage(ss.mouseX, ss.mouseY)
			sample := screencap.SamplePixel(ss.doc.Base, int(imgPt.X), int(imgPt.Y))
			if sample.Valid {
				val := ss.formatSampleColor(sample)
				if ss.host.deps.CopyText != nil {
					ss.host.deps.CopyText(val)
				}
				ss.statusBanner = i18n.T("已复制色值 ", "Copied ") + val
				return true, false
			}
		}
	}
	if !modPrimary && (ev.Code == ui.CodeEnter || ev.Code == ui.CodeNumpadEnter) {
		if ss.gesture == gesturePolyline {
			ss.commitActivePolyline()
			return true, true
		}
		ss.commitCopy()
		return true, false
	}
	return false, false
}

func (ss *snipOverlaySession) cycleColorFormat() {
	switch ss.colorFormat {
	case "hex":
		ss.colorFormat = "rgb"
	case "rgb":
		ss.colorFormat = "hsl"
	default:
		ss.colorFormat = "hex"
	}
}

func (ss *snipOverlaySession) formatSampleColor(sample screencap.ColorSample) string {
	switch ss.colorFormat {
	case "rgb":
		return sample.RGB
	case "hsl":
		return sample.HSL
	default:
		return sample.Hex
	}
}

func (ss *snipOverlaySession) openDimEditor() {
	target := ss.effectiveTargetDIP()
	imgR := ss.dipRectToImageRect(target)
	w, h := imgR.Dx(), imgR.Dy()
	if ss.sizeUnit == screencap.UnitDIP {
		w, h = int(math.Round(float64(target.W))), int(math.Round(float64(target.H)))
	}
	ss.dimWSig.Set(strconv.Itoa(w))
	ss.dimHSig.Set(strconv.Itoa(h))
	ss.dimRadiusSig.Set(strconv.Itoa(ss.cornerRadius))
	ss.dimEditing = true
}

func (ss *snipOverlaySession) applyDimEditor() {
	w, errW := strconv.Atoi(strings.TrimSpace(ss.dimWSig.Peek()))
	h, errH := strconv.Atoi(strings.TrimSpace(ss.dimHSig.Peek()))
	if rad, errR := strconv.Atoi(strings.TrimSpace(ss.dimRadiusSig.Peek())); errR == nil && rad >= 0 && rad <= 64 {
		ss.cornerRadius = rad
	}
	if errW == nil && errH == nil && w >= 8 && h >= 8 {
		dw, dh := float32(w), float32(h)
		if ss.sizeUnit == screencap.UnitPX {
			sx, sy := ss.imageScale()
			if sx > 0 {
				dw = float32(float64(w) / sx)
			}
			if sy > 0 {
				dh = float32(float64(h) / sy)
			}
		}
		cur := ss.effectiveTargetDIP()
		ss.selRect = clampDIPRect(ui.Rect{X: cur.X, Y: cur.Y, W: dw, H: dh}, ss.canvasW, ss.canvasH)
		ss.selLocked = true
	}
	ss.dimEditing = false
	ss.requestRepaint()
	ss.bumpToolbar()
}

// refreshBaseCapture temporarily hides the overlay, re-captures live pixels, and restores selection + annotations intact.
func (ss *snipOverlaySession) refreshBaseCapture() {
	if ss.transparentBoard || ss.captureMode == screencap.ModeWhiteboard {
		return
	}
	if ss.win != nil && !ss.win.IsDestroyed() {
		ss.win.Hide()
	}
	go func() {
		time.Sleep(90 * time.Millisecond)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		res, err := screencap.Capture(ctx, screencap.CaptureOptions{
			Mode:          screencap.ModeFullScreen,
			DisplayBounds: ss.dispBounds,
			MultiDisplay:  ss.multiDisplay,
			ScaleFactor:   ss.dispScale,
			IncludeCursor: ss.includeCursor,
		})
		finish := func() {
			if err == nil && res != nil && res.Image != nil {
				ss.doc.RefreshBaseImage(res.Image)
				ss.rebuildRenderedBitmap()
				ss.statusBanner = i18n.T("已刷新底图", "Refreshed")
			}
			if ss.win != nil && !ss.win.IsDestroyed() {
				ss.win.Show()
				ss.win.Focus()
			}
			ss.requestRepaint()
			ss.bumpToolbar()
		}
		if ss.win != nil && !ss.win.IsDestroyed() {
			ss.win.Update(finish)
		} else {
			finish()
		}
	}()
}

// appendScrollStitchFrame captures a fresh frame of the locked selection and stitches it below the current Super Snip composite.
func (ss *snipOverlaySession) appendScrollStitchFrame() {
	targetDIP := ss.effectiveTargetDIP()
	imgRect := ss.dipRectToImageRect(targetDIP)
	if ss.stitchSess == nil {
		baseCrop := screencap.Crop(ss.doc.Base, imgRect)
		ss.stitchSess = screencap.NewScrollStitchSession(baseCrop, screencap.ScrollVertical)
	}
	if ss.win != nil && !ss.win.IsDestroyed() {
		ss.win.Hide()
	}
	go func() {
		time.Sleep(180 * time.Millisecond)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		res, err := screencap.Capture(ctx, screencap.CaptureOptions{
			Mode:          screencap.ModeFullScreen,
			DisplayBounds: ss.dispBounds,
			MultiDisplay:  ss.multiDisplay,
			ScaleFactor:   ss.dispScale,
			IncludeCursor: ss.includeCursor,
		})
		finish := func() {
			if err == nil && res != nil && res.Image != nil {
				nextCrop := screencap.Crop(res.Image, imgRect)
				added := ss.stitchSess.Append(nextCrop)
				ss.statusBanner = fmt.Sprintf("%s: %d帧 (+%dpx, 总高%dpx)",
					i18n.T("长截屏拼接", "Scroll Stitch"),
					ss.stitchSess.Frames, added, ss.stitchSess.Composite.Bounds().Dy())
			}
			if ss.win != nil && !ss.win.IsDestroyed() {
				ss.win.Show()
				ss.win.Focus()
			}
			ss.requestRepaint()
			ss.bumpToolbar()
		}
		if ss.win != nil && !ss.win.IsDestroyed() {
			ss.win.Update(finish)
		} else {
			finish()
		}
	}()
}

// stepHistoryReplay navigates capture history directly inside the F1 overlay (delta > 0 = older, delta < 0 = newer).
func (ss *snipOverlaySession) stepHistoryReplay(delta int) {
	if ss.host == nil || ss.host.deps.History == nil {
		return
	}
	entries := ss.host.deps.History.List()
	if len(entries) == 0 {
		ss.statusBanner = i18n.T("暂无截图历史", "No capture history")
		return
	}
	next := ss.historyIdx + delta
	if next < 0 {
		next = 0
	}
	if next >= len(entries) {
		next = len(entries) - 1
	}
	ent := entries[next]
	img, err := ss.host.deps.History.LoadImage(ent)
	if err != nil || img == nil {
		return
	}
	ss.historyIdx = next
	ss.doc = screencap.NewDocument(img)
	ss.doc.Annotations = append([]screencap.Annotation(nil), ent.Annotations...)
	ss.selRect = ui.Rect{X: 0, Y: 0, W: ss.canvasW, H: ss.canvasH}
	ss.selLocked = true
	ss.rebuildRenderedBitmap()
	ss.statusBanner = fmt.Sprintf("%s #%d/%d (%s)",
		i18n.T("历史重放", "History"), next+1, len(entries), ent.CapturedAt.Format("15:04:05"))
	ss.requestRepaint()
	ss.bumpToolbar()
}

func (ss *snipOverlaySession) applyExportTransforms(img *image.NRGBA) *image.NRGBA {
	if img == nil {
		return nil
	}
	if ss.shadowExport {
		style := screencap.DefaultShadowExportStyle()
		if ss.host != nil && ss.host.deps.ConfigStore != nil {
			sc := ss.host.deps.ConfigStore.Get().Screenshot
			style.ShadowRadius = sc.ShadowRadius
			style.BorderWidth = sc.ShadowBorderWidth
		}
		if ss.cornerRadius > 0 {
			style.CornerRadius = ss.cornerRadius
		}
		return screencap.ApplyBorderAndShadow(img, style)
	}
	if ss.cornerRadius > 0 {
		return screencap.ApplyRoundedCorners(img, ss.cornerRadius)
	}
	return img
}

// CaptureDestination identifies the target sink for unified CommitCapture(dest) (C28).
type CaptureDestination string

const (
	DestCopy         CaptureDestination = "copy"
	DestCopyFile     CaptureDestination = "copy_file"
	DestPin          CaptureDestination = "pin"
	DestQuickSave    CaptureDestination = "save"
	DestManualSaveAs CaptureDestination = "save_as"
	DestNativeShare  CaptureDestination = "share"
	DestExternalApp  CaptureDestination = "external"
)

func (ss *snipOverlaySession) renderFinalSelection() (finalImg *image.NRGBA, screenRect image.Rectangle, targetDIP ui.Rect, imgRect image.Rectangle) {
	_ = ss.commitPendingText()
	_ = ss.commitActivePolyline()
	targetDIP = ss.effectiveTargetDIP()
	imgRect = ss.dipRectToImageRect(targetDIP)

	var raw *image.NRGBA
	if ss.stitchSess != nil && ss.stitchSess.Composite != nil && ss.stitchSess.Frames > 1 {
		raw = screencap.CloneNRGBA(ss.stitchSess.Composite)
	} else {
		raw = screencap.Crop(ss.doc.Render(), imgRect)
	}

	screenRect = image.Rect(
		ss.dispBounds.Min.X+int(math.Round(float64(targetDIP.X))),
		ss.dispBounds.Min.Y+int(math.Round(float64(targetDIP.Y))),
		ss.dispBounds.Min.X+int(math.Round(float64(targetDIP.X+targetDIP.W))),
		ss.dispBounds.Min.Y+int(math.Round(float64(targetDIP.Y+targetDIP.H))),
	)
	finalImg = ss.applyExportTransforms(raw)
	return finalImg, screenRect, targetDIP, imgRect
}

func (ss *snipOverlaySession) recordCommitSideEffects(finalImg *image.NRGBA, targetDIP ui.Rect, imgRect image.Rectangle, dest CaptureDestination) {
	if ss.host != nil {
		ss.host.rememberSelection(targetDIP, ss.dispBounds, ss.captureMode)
		if ss.host.deps.History != nil {
			relAnns := make([]screencap.Annotation, 0, len(ss.doc.Annotations))
			ox, oy := float64(imgRect.Min.X), float64(imgRect.Min.Y)
			for _, a := range ss.doc.Annotations {
				ca := a
				ca.X -= ox
				ca.Y -= oy
				if len(a.Points) > 0 {
					ca.Points = make([]screencap.PointF, len(a.Points))
					for i, pt := range a.Points {
						ca.Points[i] = screencap.PointF{X: pt.X - ox, Y: pt.Y - oy}
					}
				}
				relAnns = append(relAnns, ca)
			}
			baseCrop := screencap.Crop(ss.doc.Base, imgRect)
			_, _ = ss.host.deps.History.Record(baseCrop, ss.captureMode, string(dest), relAnns)
		}
	}
	// Trigger AutoSave on copy/pin/copy_file commits (avoid duplicate write when user explicitly saved).
	if dest != DestQuickSave && dest != DestManualSaveAs {
		ss.maybeAutoSave(finalImg)
	}
}

func (ss *snipOverlaySession) maybeAutoSave(img *image.NRGBA) {
	if img == nil || ss.host == nil || ss.host.deps.ConfigStore == nil {
		return
	}
	cfg := ss.host.deps.ConfigStore.Get()
	if !cfg.Screenshot.AutoSave {
		return
	}
	dir := cfg.Screenshot.AutoSaveDir
	if strings.TrimSpace(dir) == "" {
		dir = cfg.ScreenshotSaveDir
	}
	tpl := cfg.Screenshot.AutoSaveTemplate
	fmtStr := cfg.Screenshot.AutoSaveFormat
	qual := ss.exportQuality
	if qual < 50 || qual > 100 {
		qual = cfg.Screenshot.ExportQuality
	}
	go func(copyImg *image.NRGBA) {
		_, _ = screencap.SaveImageWithQuality(copyImg, dir, tpl, fmtStr, qual)
	}(screencap.CloneNRGBA(img))
}

func (ss *snipOverlaySession) runAutoAction(action string) {
	switch action {
	case "pin":
		_ = ss.CommitCapture(DestPin)
	case "save":
		_ = ss.CommitCapture(DestQuickSave)
	case "copy_file":
		_ = ss.CommitCapture(DestCopyFile)
	case "ocr":
		ss.runQuickOCR()
	case "qr":
		ss.runQuickQR()
	case "share":
		_ = ss.CommitCapture(DestNativeShare)
	case "external":
		_ = ss.CommitCapture(DestExternalApp)
	default:
		_ = ss.CommitCapture(DestCopy)
	}
}

// CommitCapture executes the unified capture commit pipeline for dest (C28).
// History, LastSelection, and AutoSave side effects are recorded only after dest succeeds.
func (ss *snipOverlaySession) CommitCapture(dest CaptureDestination) error {
	if dest == DestCopy && ss.onRegionPicked != nil {
		cb := ss.onRegionPicked
		targetDIP := ss.effectiveTargetDIP()
		imgRect := ss.dipRectToImageRect(targetDIP)
		sf := ss.dispScale
		if sf <= 0 {
			sf = 1.0
		}
		ox := int(math.Round(float64(ss.dispBounds.Min.X) * sf))
		oy := int(math.Round(float64(ss.dispBounds.Min.Y) * sf))
		picked := image.Rect(ox+imgRect.Min.X, oy+imgRect.Min.Y, ox+imgRect.Max.X, oy+imgRect.Max.Y)
		ss.closeOverlay()
		cb(picked)
		return nil
	}

	switch dest {
	case DestCopy:
		cropped, screenRect, targetDIP, imgRect := ss.renderFinalSelection()
		if ss.onTestComplete != nil {
			ss.recordCommitSideEffects(cropped, targetDIP, imgRect, dest)
			ss.onTestComplete("copy", cropped, screenRect)
			ss.closeOverlay()
			return nil
		}
		data, err := screencap.EncodePNG(cropped)
		if err != nil {
			ss.statusBanner = i18n.T("复制失败: ", "Copy failed: ") + err.Error()
			ss.requestRepaint()
			return err
		}
		ss.recordCommitSideEffects(cropped, targetDIP, imgRect, dest)
		ss.closeOverlay()
		// Dispatch clipboard write off the UI main thread so desktop.Clipboard.WriteImage
		// (which marshals via onMain) can never deadlock inside a GTK key/click handler.
		go func(img *image.NRGBA, pngBytes []byte) {
			defer safeRecover("snipOverlay.copyClipboard")
			_ = screencap.WriteImageToClipboard(img, pngBytes, desktop.Clipboard.WriteImage)
		}(cropped, data)
		return nil

	case DestCopyFile:
		cropped, screenRect, targetDIP, imgRect := ss.renderFinalSelection()
		tmpDir := filepath.Join(os.TempDir(), "myl4uncher-captures")
		outPath, err := screencap.SaveImageWithQuality(cropped, tmpDir, "Capture_{date}_{time}_{w}x{h}", ss.exportFormat, ss.exportQuality)
		if err != nil {
			ss.statusBanner = i18n.T("保存临时文件失败: ", "Temp save failed: ") + err.Error()
			ss.requestRepaint()
			return err
		}
		ss.recordCommitSideEffects(cropped, targetDIP, imgRect, dest)
		if ss.onTestComplete != nil {
			ss.onTestComplete("copy_file", cropped, screenRect)
			ss.closeOverlay()
			return nil
		}
		host := ss.host
		ss.closeOverlay()
		go func(path string) {
			defer safeRecover("snipOverlay.copyFileClipboard")
			if err := screencap.WriteFileToClipboard(path, desktop.Clipboard.WriteFiles); err != nil && host != nil && host.deps.CopyText != nil {
				host.deps.CopyText(path)
			}
			if host != nil && host.deps.NotifyFallback != nil {
				host.deps.NotifyFallback(i18n.T("已复制截图为文件: ", "Copied screenshot as file: ") + path)
			}
		}(outPath)
		return nil

	case DestPin:
		cropped, screenRect, targetDIP, imgRect := ss.renderFinalSelection()
		ss.recordCommitSideEffects(cropped, targetDIP, imgRect, dest)
		host := ss.host
		onDone := ss.onTestComplete
		// Close the full-screen always-on-top F1 mask BEFORE opening the pin window
		// so the floating pin immediately receives top stacking & focus cleanly.
		ss.closeOverlay()
		if host != nil && host.deps.Pins != nil {
			it := host.deps.Pins.AddImagePinAt(
				fmt.Sprintf("%dx%d", cropped.Bounds().Dx(), cropped.Bounds().Dy()),
				cropped,
				screenRect.Min.X,
				screenRect.Min.Y,
				max(48, screenRect.Dx()),
				max(36, screenRect.Dy()),
			)
			if host.deps.ConfigStore != nil && it != nil {
				sc := host.deps.ConfigStore.Get().Screenshot
				host.deps.Pins.Update(it.ID, func(p *screencap.PinItem) {
					p.AllWorkspaces = sc.PinAllWorkspaces
					p.ThumbnailW = sc.DefaultThumbW
					p.ThumbnailH = sc.DefaultThumbH
				})
				it = host.deps.Pins.Get(it.ID)
			}
			if host.deps.PinWindows != nil {
				host.deps.PinWindows.OpenOrSyncPin(it)
			}
		}
		if onDone != nil {
			onDone("pin", cropped, screenRect)
		}
		return nil

	case DestQuickSave:
		cropped, screenRect, targetDIP, imgRect := ss.renderFinalSelection()
		var outPath string
		var err error
		qual := ss.exportQuality
		if ss.cliOutputPath != "" {
			dir := filepath.Dir(ss.cliOutputPath)
			base := strings.TrimSuffix(filepath.Base(ss.cliOutputPath), filepath.Ext(ss.cliOutputPath))
			ext := strings.TrimPrefix(filepath.Ext(ss.cliOutputPath), ".")
			if ext == "" {
				ext = ss.exportFormat
			}
			if ext == "" {
				ext = "png"
			}
			outPath, err = screencap.SaveImageWithQuality(cropped, dir, base, ext, qual)
		} else {
			dir := ""
			tpl := "Capture_{date}_{time}_{w}x{h}"
			fmtStr := ss.exportFormat
			if ss.host != nil {
				if ss.host.deps.SaveDir != nil {
					dir = ss.host.deps.SaveDir()
				}
				if ss.host.deps.ConfigStore != nil {
					sc := ss.host.deps.ConfigStore.Get().Screenshot
					tpl = sc.QuickSaveTemplate
					if fmtStr == "" {
						fmtStr = sc.QuickSaveFormat
					}
				}
			}
			if fmtStr == "" {
				fmtStr = "png"
			}
			outPath, err = screencap.SaveImageWithQuality(cropped, dir, tpl, fmtStr, qual)
		}
		if err != nil {
			// Do not mark saved or pollute history when writing fails (C12/C28).
			ss.statusBanner = i18n.T("保存失败: ", "Save failed: ") + err.Error()
			ss.requestRepaint()
			return err
		}
		if ss.host != nil && ss.host.deps.NotifyFallback != nil {
			ss.host.deps.NotifyFallback(i18n.T("截图已保存至 ", "Saved screenshot to ") + outPath)
		}
		ss.recordCommitSideEffects(cropped, targetDIP, imgRect, dest)
		if ss.onTestComplete != nil {
			ss.onTestComplete("save", cropped, screenRect)
		}
		ss.closeOverlay()
		return nil

	case DestManualSaveAs:
		ss.commitManualSaveAsAsync()
		return nil

	case DestNativeShare:
		cropped, screenRect, targetDIP, imgRect := ss.renderFinalSelection()
		tmpDir := filepath.Join(os.TempDir(), "myl4uncher-captures")
		outPath, err := screencap.SaveImage(cropped, tmpDir, "Share_{date}_{time}", "png")
		if err != nil {
			ss.statusBanner = i18n.T("分享准备失败: ", "Share prep failed: ") + err.Error()
			ss.requestRepaint()
			return err
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_ = screencap.ShareImageNative(ctx, outPath, "myL4uncher Screenshot")
		}()
		ss.recordCommitSideEffects(cropped, targetDIP, imgRect, dest)
		if ss.onTestComplete != nil {
			ss.onTestComplete("share", cropped, screenRect)
		}
		ss.closeOverlay()
		return nil

	case DestExternalApp:
		cmdTpl := ss.cliExternalCmd
		if cmdTpl == "" && ss.host != nil && ss.host.deps.ConfigStore != nil {
			cfg := ss.host.deps.ConfigStore.Get()
			cmdTpl = cfg.ScreenshotExtCmd
			if cmdTpl == "" && len(cfg.Screenshot.ExternalApps) > 0 {
				cmdTpl = cfg.Screenshot.ExternalApps[0].Command
			}
		}
		if strings.TrimSpace(cmdTpl) == "" {
			ss.statusBanner = i18n.T("请先在设置中配置外部程序命令", "Configure external app command in Settings")
			ss.requestRepaint()
			return fmt.Errorf("external app command not configured")
		}
		cropped, screenRect, targetDIP, imgRect := ss.renderFinalSelection()
		tmpDir := filepath.Join(os.TempDir(), "myl4uncher-captures")
		outPath, err := screencap.SaveImage(cropped, tmpDir, "Send_{date}_{time}", "png")
		if err != nil {
			ss.statusBanner = i18n.T("发送准备失败: ", "External prep failed: ") + err.Error()
			ss.requestRepaint()
			return err
		}
		if err := screencap.SendToExternalApp(context.Background(), outPath, cmdTpl); err != nil {
			_ = os.Remove(outPath)
			ss.statusBanner = i18n.T("外部程序启动失败: ", "Launch failed: ") + err.Error()
			ss.requestRepaint()
			return err
		}
		ss.recordCommitSideEffects(cropped, targetDIP, imgRect, dest)
		if ss.onTestComplete != nil {
			ss.onTestComplete("external", cropped, screenRect)
		}
		ss.closeOverlay()
		return nil
	}
	return fmt.Errorf("unknown capture destination: %s", dest)
}

func (ss *snipOverlaySession) commitCopy()         { _ = ss.CommitCapture(DestCopy) }
func (ss *snipOverlaySession) commitCopyAsFile()   { _ = ss.CommitCapture(DestCopyFile) }
func (ss *snipOverlaySession) commitPin()          { _ = ss.CommitCapture(DestPin) }
func (ss *snipOverlaySession) commitSave()         { _ = ss.CommitCapture(DestQuickSave) }
func (ss *snipOverlaySession) commitManualSaveAs() { _ = ss.CommitCapture(DestManualSaveAs) }
func (ss *snipOverlaySession) commitNativeShare()  { _ = ss.CommitCapture(DestNativeShare) }
func (ss *snipOverlaySession) commitSendExternal() { _ = ss.CommitCapture(DestExternalApp) }

// commitManualSaveAsAsync opens the native OS Save As dialog; when HideOnManualSave is enabled,
// hides the overlay first so file-dialog helpers attach cleanly. Cancelling restores the overlay
// with selection, annotations, and active tool intact without polluting history (C26/C28).
func (ss *snipOverlaySession) commitManualSaveAsAsync() {
	cropped, screenRect, targetDIP, imgRect := ss.renderFinalSelection()
	hideOverlay := true
	defaultDir := ""
	defaultExt := ss.exportFormat
	if defaultExt != "jpg" && defaultExt != "jpeg" {
		defaultExt = "png"
	}
	qual := ss.exportQuality
	if ss.host != nil {
		if ss.host.deps.SaveDir != nil {
			defaultDir = ss.host.deps.SaveDir()
		}
		if ss.host.deps.ConfigStore != nil {
			hideOverlay = ss.host.deps.ConfigStore.Get().Screenshot.HideOnManualSave
		}
	}
	if hideOverlay && ss.win != nil && !ss.win.IsDestroyed() {
		ss.win.Hide()
	}
	go func() {
		defaultName := fmt.Sprintf("Capture_%s.%s", time.Now().Format("20060102_150405"), defaultExt)
		defaultPath := defaultName
		if defaultDir != "" {
			defaultPath = filepath.Join(defaultDir, defaultName)
		}
		chosen, err := desktop.Dialog.Save(desktop.SaveDialogOptions{
			Title:       i18n.T("另存截图为", "Save Screenshot As"),
			DefaultPath: defaultPath,
		})
		savedOK := false
		if err == nil && strings.TrimSpace(chosen) != "" {
			dir := filepath.Dir(chosen)
			ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(chosen)), ".")
			base := strings.TrimSuffix(filepath.Base(chosen), filepath.Ext(chosen))
			if ext == "" {
				ext = defaultExt
			}
			if _, saveErr := screencap.SaveImageWithQuality(cropped, dir, base, ext, qual); saveErr == nil {
				savedOK = true
			}
		}
		finish := func() {
			if savedOK {
				ss.recordCommitSideEffects(cropped, targetDIP, imgRect, DestManualSaveAs)
				if ss.onTestComplete != nil {
					ss.onTestComplete("save_as", cropped, screenRect)
				}
				ss.closeOverlay()
				return
			}
			// User cancelled or save failed: restore overlay state (selection, annotations, active tool) intact (C26).
			if hideOverlay && ss.win != nil && !ss.win.IsDestroyed() {
				ss.win.Show()
				ss.win.Focus()
			}
			ss.requestRepaint()
			ss.bumpToolbar()
		}
		if ss.win != nil && !ss.win.IsDestroyed() {
			ss.win.Update(finish)
		} else {
			finish()
		}
	}()
}

func (ss *snipOverlaySession) runQuickOCR() {
	targetDIP := ss.effectiveTargetDIP()
	imgRect := ss.dipRectToImageRect(targetDIP)
	cropped := screencap.Crop(ss.doc.Render(), imgRect)
	ss.statusBanner = i18n.T("正在识别文字…", "Running OCR…")
	ss.requestRepaint()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		res, err := screencap.ExtractText(ctx, cropped, "chi_sim+eng")
		apply := func() {
			if err != nil {
				msg := err.Error()
				if res.Warning != "" {
					msg = res.Warning
				}
				ss.extractResSig.Set(msg)
				ss.statusBanner = i18n.T("OCR 失败", "OCR failed")
			} else {
				ss.extractResSig.Set(res.Text)
				if strings.TrimSpace(res.Text) != "" && ss.host != nil && ss.host.deps.CopyText != nil {
					ss.host.deps.CopyText(res.Text)
				}
				ss.statusBanner = i18n.T("OCR 已识别并复制", "OCR copied")
			}
			ss.requestRepaint()
			ss.bumpToolbar()
		}
		if ss.win != nil && !ss.win.IsDestroyed() {
			ss.win.Update(apply)
		} else {
			apply()
		}
	}()
}

func (ss *snipOverlaySession) runQuickQR() {
	targetDIP := ss.effectiveTargetDIP()
	imgRect := ss.dipRectToImageRect(targetDIP)
	cropped := screencap.Crop(ss.doc.Render(), imgRect)
	ss.statusBanner = i18n.T("正在扫描二维码…", "Scanning QR/Barcode…")
	ss.requestRepaint()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		res, err := screencap.DecodeBarcode(ctx, cropped)
		apply := func() {
			if err != nil {
				msg := err.Error()
				if res.Warning != "" {
					msg = res.Warning
				}
				ss.extractResSig.Set(msg)
				ss.statusBanner = i18n.T("未识别到码", "No QR/Barcode")
			} else {
				ss.extractResSig.Set(res.Text)
				if strings.TrimSpace(res.Text) != "" && ss.host != nil && ss.host.deps.CopyText != nil {
					ss.host.deps.CopyText(res.Text)
				}
				ss.statusBanner = i18n.T("二维码已识别并复制", "QR/Barcode copied")
			}
			ss.requestRepaint()
			ss.bumpToolbar()
		}
		if ss.win != nil && !ss.win.IsDestroyed() {
			ss.win.Update(apply)
		} else {
			apply()
		}
	}()
}

func (ss *snipOverlaySession) closeOverlay() {
	ss.stopAutoQRScan()
	var warmRev *ui.Signal[uint64]
	var warmCanvas ui.Element
	var w *desktop.Window
	if ss.host != nil {
		ss.host.mu.Lock()
		ss.host.cancelWarmIdleReleaseLocked()
		if ss.host.active == ss {
			ss.host.active = nil
		}
		if ss.win != nil && ss.win == ss.host.warmWin {
			// Detach warmWin BEFORE calling Close() so OnClose does not PreventDefault()
			// and mygo's Vulkan/GTK4 renderer immediately calls r.Release() to free 4K swapchain & textures.
			ss.host.warmWin = nil
			ss.host.warmDisp = image.Rectangle{}
		}
		warmRev = ss.host.warmRevSig
		warmCanvas = ss.host.warmCanvasEl
		ss.host.mu.Unlock()
	}
	ss.invalidateEditCache()
	if ss.gpuCache != nil {
		ss.gpuCache.Invalidate()
		ss.gpuCache = nil
	}
	ss.bmpMu.Lock()
	ss.baseBmp = nil
	ss.baseBmpPix = nil
	ss.baseBmpSrc = nil
	ss.loupeCacheBmp = nil
	ss.loupeCacheKey = ""
	ss.bmpMu.Unlock()
	ss.detMu.Lock()
	ss.windows = nil
	ss.elements = nil
	ss.detMu.Unlock()
	ss.doc = nil
	if ss.win != nil {
		w = ss.win
		ss.win = nil
	}
	if warmRev != nil {
		warmRev.Set(warmRev.Peek() + 1)
	}
	if w != nil && !w.IsDestroyed() {
		warmCanvas.Repaint()
		w.Close()
	}
	reclaimMemorySoon(250 * time.Millisecond)
}

// --- Direct High-FPS GPU Screen-Mask Drawing ---

func (ss *snipOverlaySession) drawCanvas(p *ui.Painter, r ui.Rect) {
	if ss == nil || ss.doc == nil {
		return
	}
	if r.W > 0 && r.H > 0 {
		ss.canvasW = r.W
		ss.canvasH = r.H
	}

	ss.bmpMu.Lock()
	bmp := ss.baseBmp
	bmpPix := ss.baseBmpPix
	ss.bmpMu.Unlock()

	if bmp != nil {
		p.Image(bmp, r, ui.FillBox)
	}
	if ss.doc != nil && len(ss.doc.Annotations) > 0 {
		uikit.DrawDocumentAnnotationsGPU(p, r, ss.doc.Base, bmp, ss.gpuCache, ss.doc.Annotations)
	}

	target := ss.effectiveTargetDIP()
	targetScr := ui.Rect{X: r.X + target.X, Y: r.Y + target.Y, W: target.W, H: target.H}

	// 1. 4-Quadrant Dimmed Screen Mask leaving the active target/selection crystal clear.
	maskAlpha := float32(0.46)
	if ss.selLocked {
		maskAlpha = 0.52
	}
	maskCol := s.RGBA(0, 0, 0, maskAlpha)
	if targetScr.Y > r.Y {
		p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: targetScr.Y - r.Y}, maskCol, 0)
	}
	botY := targetScr.Y + targetScr.H
	if botY < r.Y+r.H {
		p.Fill(ui.Rect{X: r.X, Y: botY, W: r.W, H: (r.Y + r.H) - botY}, maskCol, 0)
	}
	midH := max(0, targetScr.H)
	if targetScr.X > r.X && midH > 0 {
		p.Fill(ui.Rect{X: r.X, Y: targetScr.Y, W: targetScr.X - r.X, H: midH}, maskCol, 0)
	}
	rightX := targetScr.X + targetScr.W
	if rightX < r.X+r.W && midH > 0 {
		p.Fill(ui.Rect{X: rightX, Y: targetScr.Y, W: (r.X + r.W) - rightX, H: midH}, maskCol, 0)
	}

	// 2. Crisp Selection Border (showing rounded corner preview when CornerRadius > 0) & 8 Resize Handles
	accent := s.Palette.Accent
	p.Border(targetScr, accent, 2, float32(ss.cornerRadius))
	activeSelHandle := ss.activeSelectionHandle()
	if ss.selLocked {
		handlePts := [8]struct {
			h snipHandle
			x float32
			y float32
		}{
			{handleNW, targetScr.X, targetScr.Y},
			{handleN, targetScr.X + targetScr.W*0.5, targetScr.Y},
			{handleNE, targetScr.X + targetScr.W, targetScr.Y},
			{handleE, targetScr.X + targetScr.W, targetScr.Y + targetScr.H*0.5},
			{handleSE, targetScr.X + targetScr.W, targetScr.Y + targetScr.H},
			{handleS, targetScr.X + targetScr.W*0.5, targetScr.Y + targetScr.H},
			{handleSW, targetScr.X, targetScr.Y + targetScr.H},
			{handleW, targetScr.X, targetScr.Y + targetScr.H*0.5},
		}
		for _, hp := range handlePts {
			if hp.h == activeSelHandle {
				hr := ui.Rect{X: hp.x - 5, Y: hp.y - 5, W: 10, H: 10}
				p.Fill(hr, accent, 0)
				p.Border(hr, s.RGB(255, 255, 255), 1.5, 0)
			} else {
				hr := ui.Rect{X: hp.x - 4, Y: hp.y - 4, W: 8, H: 8}
				p.Fill(hr, s.RGB(255, 255, 255), 0)
				p.Border(hr, accent, 1.5, 0)
			}
		}
	}

	// 3. Selected existing annotation handles: 2 circular endpoints for Line/Arrow, or 8 handles + rotation knob for shapes.
	if sel := ss.doc.Selected(); sel != nil {
		if (sel.Tool == screencap.ToolLine || sel.Tool == screencap.ToolArrow) && len(sel.Points) >= 2 {
			for i := 0; i < 2; i++ {
				pt := ss.imageToDIP(sel.Points[i])
				var ep ui.Path
				ep.Circle(r.X+pt.X, r.Y+pt.Y, 5)
				p.FillPath(&ep, s.RGB(255, 255, 255))
				p.StrokePath(&ep, 1.8, accent)
			}
		} else if annBox, ok := ss.selectedAnnDIPBox(); ok {
			scrBox := ui.Rect{X: r.X + annBox.X, Y: r.Y + annBox.Y, W: annBox.W, H: annBox.H}
			p.StrokeDashed(scrBox, accent, 0, 1.5)
			if sel.Tool == screencap.ToolMagnify {
				// Draw dashed sampled source viewport indicator + pan center guide (click inside lens to pan).
				zoom := sel.MagnifyZoom
				if zoom < 1.15 {
					zoom = 2.0
				}
				x0, y0, x1, y1 := screencap.AnnotationBounds(*sel)
				srcCX := (x0+x1)*0.5 + sel.MagnifyOffsetX
				srcCY := (y0+y1)*0.5 + sel.MagnifyOffsetY
				srcHW := (x1 - x0) * 0.5 / zoom
				srcHH := (y1 - y0) * 0.5 / zoom
				sp0 := ss.imageToDIP(screencap.PointF{X: srcCX - srcHW, Y: srcCY - srcHH})
				sp1 := ss.imageToDIP(screencap.PointF{X: srcCX + srcHW, Y: srcCY + srcHH})
				srcScr := ui.Rect{X: r.X + sp0.X, Y: r.Y + sp0.Y, W: max(6, sp1.X-sp0.X), H: max(6, sp1.Y-sp0.Y)}
				p.StrokeDashed(srcScr, s.RGBA(140, 148, 165, 0.85), 0, 1.0)
				// Subtle center pan crosshair inside the magnifier frame
				mcx := scrBox.X + scrBox.W*0.5
				mcy := scrBox.Y + scrBox.H*0.5
				p.Line(mcx-7, mcy, mcx+7, mcy, 1.2, s.RGBA(255, 255, 255, 0.85))
				p.Line(mcx, mcy-7, mcx, mcy+7, 1.2, s.RGBA(255, 255, 255, 0.85))
			}
			for _, pt := range [][2]float32{
				{scrBox.X, scrBox.Y},
				{scrBox.X + scrBox.W*0.5, scrBox.Y},
				{scrBox.X + scrBox.W, scrBox.Y},
				{scrBox.X + scrBox.W, scrBox.Y + scrBox.H*0.5},
				{scrBox.X + scrBox.W, scrBox.Y + scrBox.H},
				{scrBox.X + scrBox.W*0.5, scrBox.Y + scrBox.H},
				{scrBox.X, scrBox.Y + scrBox.H},
				{scrBox.X, scrBox.Y + scrBox.H*0.5},
			} {
				hr := ui.Rect{X: pt[0] - 3.5, Y: pt[1] - 3.5, W: 7, H: 7}
				p.Fill(hr, s.RGB(255, 255, 255), 0)
				p.Border(hr, accent, 1.2, 0)
			}
			if screencap.CanRotate(sel.Tool) {
				rx := scrBox.X + scrBox.W*0.5
				ry := scrBox.Y - 22
				var stem ui.Path
				stem.MoveTo(rx, scrBox.Y)
				stem.LineTo(rx, ry+5)
				p.StrokePath(&stem, 1.5, accent)
				var knob ui.Path
				knob.Circle(rx, ry, 5)
				p.FillPath(&knob, accent)
				p.StrokePath(&knob, 1.2, s.RGB(255, 255, 255))
			}
		}
	}

	// 4. Live In-Progress Annotation Stroke Preview
	if ss.gesture == gestureDrawAnn || ss.gesture == gesturePolyline {
		ss.drawLiveAnnotationPreview(p, r)
	}

	// 4b. Live Circular Brush Cursor Ring for Pencil & Freehand Eraser/Marker/Mosaic/Blur
	if ss.selLocked && ss.hasMouse && ss.isFreehandPaintTool(ss.activeTool) && rectContains(ss.selRect, ss.mouseX, ss.mouseY) {
		ss.drawBrushCursor(p, r)
	}

	// 5. Top-Left Size, Unit & Element Hierarchy Badge (shown while hovering or actively dragging selection;
	// once locked & idle, renderSelectionInfoBar draws the interactive dimmed-area bar outside the capture box).
	if !ss.selLocked || (ss.gesture != gestureNone && ss.gesture != gesturePolyline) {
		imgR := ss.dipRectToImageRect(target)
		dimText := screencap.FormatDimension(imgR.Dx(), imgR.Dy(), ss.sizeUnit, ss.dispScale)
		if ss.cornerRadius > 0 {
			dimText += fmt.Sprintf(" · R%d", ss.cornerRadius)
		}
		if ss.aspectRatio != screencap.RatioFree {
			dimText += " · " + string(ss.aspectRatio)
		}
		if !ss.selLocked {
			if len(ss.hoverStack) > 0 {
				el := ss.hoverStack[clampInt(ss.hoverDepth, 0, len(ss.hoverStack)-1)]
				if el.Title != "" {
					title := el.Title
					if len([]rune(title)) > 24 {
						title = string([]rune(title)[:24]) + "…"
					}
					dimText += " · " + title
				}
				if len(ss.hoverStack) > 1 {
					dimText += fmt.Sprintf(" [%d/%d Tab/滚轮]", ss.hoverDepth+1, len(ss.hoverStack))
				}
			} else if ss.hasHoverWin && ss.hoverWin.Title != "" {
				title := ss.hoverWin.Title
				if len([]rune(title)) > 24 {
					title = string([]rune(title)[:24]) + "…"
				}
				dimText += " · " + title
			}
		}
		if ss.statusBanner != "" {
			dimText += " · " + ss.statusBanner
		}
		lblLayout := p.ShapeText(dimText, s.Of(s.FontSize(11), s.FontWeight(s.Semibold)), 640)
		if lblLayout != nil {
			bw := lblLayout.Width + 14
			bh := float32(22)
			bx := max(r.X+4, min(targetScr.X, r.X+r.W-bw-4))
			by := targetScr.Y - bh - 4
			if by < r.Y+4 {
				by = targetScr.Y + 4
			}
			badgeR := ui.Rect{X: bx, Y: by, W: bw, H: bh}
			p.Fill(badgeR, s.RGB(18, 20, 28), 0)
			p.Border(badgeR, accent, 1, 0)
			p.Text(lblLayout, bx+7, by+4, s.RGB(245, 247, 250))
		}
	}

	// 6. Customizable / Hideable GPU Pixel-Matrix Magnifier Loupe (also shown when hovering or dragging any of the 8 selection handles)
	if ss.shouldShowMagnifierLoupe() && bmp != nil {
		ss.drawMagnifierLoupe(p, r, bmpPix)
	}
}

func (ss *snipOverlaySession) drawBrushCursor(p *ui.Painter, r ui.Rect) {
	cx := r.X + ss.mouseX
	cy := r.Y + ss.mouseY
	rad := float32(ss.brushDiameterDIP(ss.activeTool) * 0.5)
	if rad < 3 {
		rad = 3
	}
	var outer ui.Path
	outer.Circle(cx, cy, rad)
	p.StrokePath(&outer, 2.0, s.RGBA(255, 255, 255, 0.92))
	var inner ui.Path
	inner.Circle(cx, cy, max(1.5, rad-1.0))
	if ss.activeTool == screencap.ToolEraser {
		p.StrokePath(&inner, 1.2, s.RGBA(18, 22, 32, 0.9))
	} else {
		c := ss.pal.ColorForTool(ss.activeTool)
		p.StrokePath(&inner, 1.2, s.RGBA(c.R, c.G, c.B, 0.95))
	}
}

func drawLiveArrowHead(p *ui.Painter, tipX, tipY, ang float64, headLen, strokeW float32, st screencap.ArrowStyle, col s.Color) {
	hl := float64(headLen)
	halfW := hl * 0.42
	bx := tipX - hl*math.Cos(ang)
	by := tipY - hl*math.Sin(ang)
	nx := -math.Sin(ang)
	ny := math.Cos(ang)

	switch st {
	case screencap.ArrowOpen:
		var wing ui.Path
		wing.MoveTo(float32(bx+nx*halfW), float32(by+ny*halfW))
		wing.LineTo(float32(tipX), float32(tipY))
		wing.LineTo(float32(bx-nx*halfW), float32(by-ny*halfW))
		p.StrokePath(&wing, max(1.5, strokeW), col)
	case screencap.ArrowDiamond:
		midX := tipX - hl*0.5*math.Cos(ang)
		midY := tipY - hl*0.5*math.Sin(ang)
		var tri ui.Path
		tri.MoveTo(float32(tipX), float32(tipY))
		tri.LineTo(float32(midX+nx*halfW*0.85), float32(midY+ny*halfW*0.85))
		tri.LineTo(float32(bx), float32(by))
		tri.LineTo(float32(midX-nx*halfW*0.85), float32(midY-ny*halfW*0.85))
		tri.Close()
		p.FillPath(&tri, col)
	case screencap.ArrowCircle:
		var circ ui.Path
		circ.Circle(float32(tipX-hl*0.35*math.Cos(ang)), float32(tipY-hl*0.35*math.Sin(ang)), float32(hl*0.38))
		p.FillPath(&circ, col)
	case screencap.ArrowHollow:
		var tri ui.Path
		tri.MoveTo(float32(tipX), float32(tipY))
		tri.LineTo(float32(bx+nx*halfW), float32(by+ny*halfW))
		tri.LineTo(float32(bx-nx*halfW), float32(by-ny*halfW))
		tri.Close()
		p.StrokePath(&tri, max(1.5, strokeW*0.85), col)
	case screencap.ArrowStealth:
		notchX := tipX - hl*0.72*math.Cos(ang)
		notchY := tipY - hl*0.72*math.Sin(ang)
		var tri ui.Path
		tri.MoveTo(float32(tipX), float32(tipY))
		tri.LineTo(float32(bx+nx*halfW), float32(by+ny*halfW))
		tri.LineTo(float32(notchX), float32(notchY))
		tri.LineTo(float32(bx-nx*halfW), float32(by-ny*halfW))
		tri.Close()
		p.FillPath(&tri, col)
	case screencap.ArrowBlock:
		var tri ui.Path
		tri.MoveTo(float32(tipX), float32(tipY))
		tri.LineTo(float32(bx+nx*halfW*1.15), float32(by+ny*halfW*1.15))
		tri.LineTo(float32(bx-nx*halfW*1.15), float32(by-ny*halfW*1.15))
		tri.Close()
		p.FillPath(&tri, col)
	default: // ArrowClassic
		var tri ui.Path
		tri.MoveTo(float32(tipX), float32(tipY))
		tri.LineTo(float32(bx+nx*halfW), float32(by+ny*halfW))
		tri.LineTo(float32(bx-nx*halfW), float32(by-ny*halfW))
		tri.Close()
		p.FillPath(&tri, col)
	}
}

func drawLiveArrowOrLine(p *ui.Painter, x0, y0, x1, y1, w float32, col s.Color, pat screencap.StrokePattern, isArrow bool, aStyle screencap.ArrowStyle, aDir screencap.ArrowDirection) {
	dx := float64(x1 - x0)
	dy := float64(y1 - y0)
	dist := math.Hypot(dx, dy)
	if dist < 1.0 {
		return
	}
	ang := math.Atan2(dy, dx)
	headLen := max(float32(12), w*3.8)
	if float64(headLen) > dist*0.55 {
		headLen = float32(dist * 0.55)
	}

	sx0, sy0, sx1, sy1 := float64(x0), float64(y0), float64(x1), float64(y1)
	drawFwd := isArrow && (aDir == screencap.ArrowForward || aDir == screencap.ArrowBidirectional || aDir == "")
	drawRev := isArrow && (aDir == screencap.ArrowReverse || aDir == screencap.ArrowBidirectional)
	shorten := float64(headLen) * 0.72
	if aStyle == screencap.ArrowOpen {
		shorten = float64(w) * 0.5
	}
	if drawFwd && dist > shorten+2 {
		sx1 -= shorten * math.Cos(ang)
		sy1 -= shorten * math.Sin(ang)
	}
	if drawRev && dist > shorten+2 {
		sx0 += shorten * math.Cos(ang)
		sy0 += shorten * math.Sin(ang)
	}

	var shaft ui.Path
	shaft.MoveTo(float32(sx0), float32(sy0))
	shaft.LineTo(float32(sx1), float32(sy1))
	switch pat {
	case screencap.PatternDashed:
		shaft.Dash(0, max(6, w*3.2), max(4, w*2.2))
	case screencap.PatternDotted:
		shaft.Dash(0, max(1.5, w*0.9), max(4, w*2.2))
	}
	p.StrokePath(&shaft, max(1.5, w), col)

	if drawFwd {
		drawLiveArrowHead(p, float64(x1), float64(y1), ang, headLen, w, aStyle, col)
	}
	if drawRev {
		drawLiveArrowHead(p, float64(x0), float64(y0), ang+math.Pi, headLen, w, aStyle, col)
	}
}

func (ss *snipOverlaySession) drawLiveAnnotationPreview(p *ui.Painter, r ui.Rect) {
	c := ss.pal.ColorForTool(ss.activeTool)
	sc := s.RGBA(c.R, c.G, c.B, float32(c.A)/255.0)
	w := float32(ss.penWidthDIP())
	x0, y0 := r.X+ss.pressX, r.Y+ss.pressY
	x1, y1 := r.X+ss.currX, r.Y+ss.currY
	box := ui.Rect{X: min(x0, x1), Y: min(y0, y1), W: float32(math.Abs(float64(x1 - x0))), H: float32(math.Abs(float64(y1 - y0)))}
	sh := ss.brushShapeFor(ss.activeTool)

	buildStrokePath := func(extraEnd bool) (*ui.Path, int) {
		sx, sy := ss.imageScale()
		if sx <= 0 || sy <= 0 || len(ss.drawPoints) == 0 {
			return nil, 0
		}
		var path ui.Path
		p0x := r.X + float32(ss.drawPoints[0].X/sx)
		p0y := r.Y + float32(ss.drawPoints[0].Y/sy)
		path.MoveTo(p0x, p0y)
		count := 1
		for _, pt := range ss.drawPoints[1:] {
			path.LineTo(r.X+float32(pt.X/sx), r.Y+float32(pt.Y/sy))
			count++
		}
		if extraEnd {
			path.LineTo(x1, y1)
			count++
		}
		return &path, count
	}

	switch ss.activeTool {
	case screencap.ToolRect, screencap.ToolRoundRect:
		rad := float32(0)
		if ss.activeTool == screencap.ToolRoundRect {
			rad = 10
		}
		if ss.filled {
			p.Fill(box, s.RGBA(c.R, c.G, c.B, 0.35), rad)
		}
		if ss.pattern != screencap.PatternSolid {
			p.StrokeDashed(box, sc, rad, w)
		} else {
			p.Border(box, sc, w, rad)
		}
	case screencap.ToolEllipse:
		rad := min(box.W, box.H) * 0.5
		if ss.filled {
			p.Fill(box, s.RGBA(c.R, c.G, c.B, 0.35), rad)
		}
		if ss.pattern != screencap.PatternSolid {
			p.StrokeDashed(box, sc, rad, w)
		} else {
			p.Border(box, sc, w, rad)
		}
	case screencap.ToolMarker:
		if sh == screencap.BrushFreehand {
			bw := float32(ss.brushDiameterDIP(screencap.ToolMarker))
			if path, cnt := buildStrokePath(false); path != nil {
				if cnt == 1 {
					var dot ui.Path
					dot.Circle(x0, y0, bw*0.5)
					p.FillPath(&dot, s.RGBA(c.R, c.G, c.B, 0.42))
				} else {
					p.StrokePath(path, bw, s.RGBA(c.R, c.G, c.B, 0.42))
				}
			}
		} else {
			rad := float32(0)
			if sh == screencap.BrushEllipse {
				rad = min(box.W, box.H) * 0.5
			}
			p.Fill(box, s.RGBA(c.R, c.G, c.B, 0.42), rad)
		}
	case screencap.ToolMosaic, screencap.ToolBlur, screencap.ToolMagnify, screencap.ToolEraser:
		if sh == screencap.BrushFreehand {
			bw := float32(ss.brushDiameterDIP(ss.activeTool))
			col := s.RGBA(56, 189, 248, 0.42)
			if ss.activeTool == screencap.ToolEraser {
				col = s.RGBA(255, 255, 255, 0.55)
			}
			if path, cnt := buildStrokePath(false); path != nil {
				if cnt == 1 {
					var dot ui.Path
					dot.Circle(x0, y0, bw*0.5)
					p.FillPath(&dot, col)
				} else {
					p.StrokePath(path, bw, col)
				}
			}
		} else {
			rad := float32(0)
			if sh == screencap.BrushEllipse {
				rad = min(box.W, box.H) * 0.5
			}
			p.StrokeDashed(box, s.Palette.Accent, rad, 1.5)
		}
	case screencap.ToolLine:
		drawLiveArrowOrLine(p, x0, y0, x1, y1, w, sc, ss.pattern, false, ss.arrowStyle, ss.arrowDir)
	case screencap.ToolArrow:
		drawLiveArrowOrLine(p, x0, y0, x1, y1, w, sc, ss.pattern, true, ss.arrowStyle, ss.arrowDir)
	case screencap.ToolPencil, screencap.ToolPolyline:
		if path, cnt := buildStrokePath(ss.gesture == gesturePolyline); path != nil {
			switch ss.pattern {
			case screencap.PatternDashed:
				path.Dash(0, max(6, w*3.2), max(4, w*2.2))
			case screencap.PatternDotted:
				path.Dash(0, max(1.5, w*0.9), max(4, w*2.2))
			}
			if cnt == 1 {
				var dot ui.Path
				dot.Circle(x0, y0, max(1.5, w*0.5))
				p.FillPath(&dot, sc)
			} else {
				p.StrokePath(path, max(1.5, w), sc)
			}
		}
	}
}

func (ss *snipOverlaySession) activeSelectionHandle() snipHandle {
	if !ss.selLocked {
		return handleNone
	}
	if ss.gesture == gestureResizeSel {
		return ss.activeHdl
	}
	if ss.gesture == gestureNone && ss.hasMouse {
		return hitTestHandles(ss.selRect, ss.mouseX, ss.mouseY)
	}
	return handleNone
}

func (ss *snipOverlaySession) shouldShowMagnifierLoupe() bool {
	if !ss.magCfg.Enabled || !ss.hasMouse {
		return false
	}
	if !ss.selLocked || ss.gesture == gestureRubberBand || ss.gesture == gestureResizeSel {
		return true
	}
	return ss.activeSelectionHandle() != handleNone
}

// loupeFocusDIP returns the logical DIP point that the pixel-matrix loupe centers on.
// When hovering or dragging one of the 8 selection handles, it snaps to that exact corner or edge
// so the user sees the exact pixel boundary being aligned.
func (ss *snipOverlaySession) loupeFocusDIP() (float32, float32, snipHandle) {
	h := ss.activeSelectionHandle()
	if h == handleNone || !ss.selLocked {
		return ss.mouseX, ss.mouseY, handleNone
	}
	sel := ss.selRect
	dragging := ss.gesture == gestureResizeSel
	clampX := max(sel.X, min(ss.mouseX, sel.X+sel.W))
	clampY := max(sel.Y, min(ss.mouseY, sel.Y+sel.H))
	switch h {
	case handleNW:
		return sel.X, sel.Y, h
	case handleN:
		if dragging {
			return clampX, sel.Y, h
		}
		return sel.X + sel.W*0.5, sel.Y, h
	case handleNE:
		return sel.X + sel.W, sel.Y, h
	case handleE:
		if dragging {
			return sel.X + sel.W, clampY, h
		}
		return sel.X + sel.W, sel.Y + sel.H*0.5, h
	case handleSE:
		return sel.X + sel.W, sel.Y + sel.H, h
	case handleS:
		if dragging {
			return clampX, sel.Y + sel.H, h
		}
		return sel.X + sel.W*0.5, sel.Y + sel.H, h
	case handleSW:
		return sel.X, sel.Y + sel.H, h
	case handleW:
		if dragging {
			return sel.X, clampY, h
		}
		return sel.X, sel.Y + sel.H*0.5, h
	default:
		return ss.mouseX, ss.mouseY, handleNone
	}
}

func (ss *snipOverlaySession) buildLoupeBitmap(
	baseImg *image.NRGBA,
	ix, iy int,
	cols, rows, cellPx int,
	showGrid, showCrosshair bool,
	hasSelCut bool,
	selImg image.Rectangle,
	accentCol color.NRGBA,
) *ui.Bitmap {
	key := fmt.Sprintf("%d,%d|%dx%d@%d|%v,%v|%v:%d,%d,%d,%d|%d,%d,%d",
		ix, iy, cols, rows, cellPx, showGrid, showCrosshair, hasSelCut,
		selImg.Min.X, selImg.Min.Y, selImg.Max.X, selImg.Max.Y,
		accentCol.R, accentCol.G, accentCol.B,
	)
	if ss.loupeCacheKey == key && ss.loupeCacheBmp != nil {
		return ss.loupeCacheBmp
	}

	gw := cols * cellPx
	gh := rows * cellPx
	buf := image.NewNRGBA(image.Rect(0, 0, gw, gh))
	halfC := cols / 2
	halfR := rows / 2

	setPx := func(x, y int, c color.NRGBA) {
		if x < 0 || y < 0 || x >= gw || y >= gh {
			return
		}
		off := buf.PixOffset(x, y)
		buf.Pix[off+0] = c.R
		buf.Pix[off+1] = c.G
		buf.Pix[off+2] = c.B
		buf.Pix[off+3] = 255
	}
	blendPx := func(x, y int, c color.NRGBA) {
		if x < 0 || y < 0 || x >= gw || y >= gh || c.A == 0 {
			return
		}
		off := buf.PixOffset(x, y)
		a := int(c.A)
		inv := 255 - a
		buf.Pix[off+0] = uint8((int(c.R)*a + int(buf.Pix[off+0])*inv) / 255)
		buf.Pix[off+1] = uint8((int(c.G)*a + int(buf.Pix[off+1])*inv) / 255)
		buf.Pix[off+2] = uint8((int(c.B)*a + int(buf.Pix[off+2])*inv) / 255)
		buf.Pix[off+3] = 255
	}

	var b image.Rectangle
	if baseImg != nil {
		b = baseImg.Bounds()
	}

	// 1. Fill exact 1:1 square pixel blocks (zero fractional stretch, zero overlap artifacts).
	for ry := 0; ry < rows; ry++ {
		py := iy + (ry - halfR)
		y0 := ry * cellPx
		for rx := 0; rx < cols; rx++ {
			px := ix + (rx - halfC)
			x0 := rx * cellPx
			col := color.NRGBA{R: 16, G: 18, B: 24, A: 255}
			inBounds := baseImg != nil && px >= b.Min.X && px < b.Max.X && py >= b.Min.Y && py < b.Max.Y
			if inBounds {
				off := baseImg.PixOffset(px, py)
				col = color.NRGBA{R: baseImg.Pix[off], G: baseImg.Pix[off+1], B: baseImg.Pix[off+2], A: 255}
				// When aligning any of the 8 selection handles, subtly dim pixels outside the capture rect
				// so the crop boundary stands out cleanly inside the pixel matrix.
				if hasSelCut && (px < selImg.Min.X || px >= selImg.Max.X || py < selImg.Min.Y || py >= selImg.Max.Y) {
					col.R = uint8(int(col.R) * 58 / 100)
					col.G = uint8(int(col.G) * 58 / 100)
					col.B = uint8(int(col.B) * 58 / 100)
				}
			} else if (rx+ry)%2 == 1 {
				col = color.NRGBA{R: 22, G: 25, B: 33, A: 255}
			}
			for dy := 0; dy < cellPx; dy++ {
				rowOff := buf.PixOffset(x0, y0+dy)
				for dx := 0; dx < cellPx; dx++ {
					o := rowOff + dx*4
					buf.Pix[o+0] = col.R
					buf.Pix[o+1] = col.G
					buf.Pix[o+2] = col.B
					buf.Pix[o+3] = 255
				}
			}
		}
	}

	// 2. Crisp 1px integer grid hairlines on exact cell boundaries.
	if showGrid && cellPx >= 6 {
		gridCol := color.NRGBA{R: 255, G: 255, B: 255, A: 26}
		for rx := 1; rx < cols; rx++ {
			gx := rx * cellPx
			for y := 0; y < gh; y++ {
				blendPx(gx, y, gridCol)
			}
		}
		for ry := 1; ry < rows; ry++ {
			gy := ry * cellPx
			for x := 0; x < gw; x++ {
				blendPx(x, gy, gridCol)
			}
		}
	}

	// 3. Draw exact selection crop boundary line inside the pixel matrix when hovering/dragging 8 handles.
	if hasSelCut {
		cutCol := color.NRGBA{R: accentCol.R, G: accentCol.G, B: accentCol.B, A: 220}
		drawCutV := func(imgX int) {
			rx := imgX - (ix - halfC)
			if rx <= 0 || rx >= cols {
				return
			}
			gx := rx * cellPx
			yStart := max(0, (selImg.Min.Y-(iy-halfR))*cellPx)
			yEnd := min(gh, (selImg.Max.Y-(iy-halfR))*cellPx)
			for y := yStart; y < yEnd; y++ {
				setPx(gx, y, cutCol)
			}
		}
		drawCutH := func(imgY int) {
			ry := imgY - (iy - halfR)
			if ry <= 0 || ry >= rows {
				return
			}
			gy := ry * cellPx
			xStart := max(0, (selImg.Min.X-(ix-halfC))*cellPx)
			xEnd := min(gw, (selImg.Max.X-(ix-halfC))*cellPx)
			for x := xStart; x < xEnd; x++ {
				setPx(x, gy, cutCol)
			}
		}
		drawCutV(selImg.Min.X)
		drawCutV(selImg.Max.X)
		drawCutH(selImg.Min.Y)
		drawCutH(selImg.Max.Y)
	}

	// 4. Clean translucent center-row/column crosshair + crisp 1px center-pixel highlight box.
	if showCrosshair {
		cx0 := halfC * cellPx
		cy0 := halfR * cellPx
		cx1 := cx0 + cellPx - 1
		cy1 := cy0 + cellPx - 1
		beamCol := color.NRGBA{R: accentCol.R, G: accentCol.G, B: accentCol.B, A: 85}
		for x := 0; x < gw; x++ {
			if x >= cx0 && x <= cx1 {
				continue
			}
			blendPx(x, cy0, beamCol)
			blendPx(x, cy1, beamCol)
		}
		for y := 0; y < gh; y++ {
			if y >= cy0 && y <= cy1 {
				continue
			}
			blendPx(cx0, y, beamCol)
			blendPx(cx1, y, beamCol)
		}
		// High-contrast 1px white inner + 1px accent outer frame on the exact center pixel.
		white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
		for x := cx0; x <= cx1; x++ {
			setPx(x, cy0, accentCol)
			setPx(x, cy1, accentCol)
		}
		for y := cy0; y <= cy1; y++ {
			setPx(cx0, y, accentCol)
			setPx(cx1, y, accentCol)
		}
		if cellPx >= 6 {
			for x := cx0 + 1; x <= cx1-1; x++ {
				setPx(x, cy0+1, white)
				setPx(x, cy1-1, white)
			}
			for y := cy0 + 1; y <= cy1-1; y++ {
				setPx(cx0+1, y, white)
				setPx(cx1-1, y, white)
			}
		}
	}

	bmp := ui.NewBitmap(buf)
	ss.loupeCacheKey = key
	ss.loupeCacheBmp = bmp
	return bmp
}

func (ss *snipOverlaySession) drawMagnifierLoupe(p *ui.Painter, r ui.Rect, baseBmpPix *ui.Bitmap) {
	targetW := clampInt(ss.magCfg.Size, 120, 240)
	style := ss.magCfg.Style
	if style == "" {
		style = "square"
	}

	zoom := clampInt(ss.magCfg.Zoom, 4, 16)
	cols := 15
	rows := 11
	switch {
	case zoom >= 14:
		cols, rows = 9, 7
	case zoom >= 10:
		cols, rows = 13, 9
	case zoom <= 5:
		cols, rows = 19, 13
	}
	footerH := float32(48)
	if style == "compact" {
		rows = max(7, rows-2)
		footerH = 30
	} else if style == "minimal" {
		rows = 0
		footerH = 34
	} else if style == "circle" {
		rows = cols
		footerH = 42
	}

	cellPx := max(6, (targetW-4)/cols)
	gridW := float32(cols * cellPx)
	gridH := float32(rows * cellPx)
	loupeW := gridW + 4
	if style == "minimal" {
		loupeW = float32(max(150, targetW))
	}
	loupeTotalH := gridH + footerH + 4
	if rows == 0 {
		loupeTotalH = footerH + 2
	}

	focusX, focusY, activeHdl := ss.loupeFocusDIP()

	// Offset cleanly away from cursor/handle and snap to whole integer DIPs to prevent subpixel blur.
	lx := float32(math.Round(float64(r.X + ss.mouseX + 24)))
	ly := float32(math.Round(float64(r.Y + ss.mouseY + 24)))
	if lx+loupeW > r.X+r.W-8 {
		lx = float32(math.Round(float64(r.X + ss.mouseX - loupeW - 24)))
	}
	if ly+loupeTotalH > r.Y+r.H-8 {
		ly = float32(math.Round(float64(r.Y + ss.mouseY - loupeTotalH - 24)))
	}
	lx = max(float32(math.Round(float64(r.X+6))), lx)
	ly = max(float32(math.Round(float64(r.Y+6))), ly)

	outer := ui.Rect{X: lx, Y: ly, W: loupeW, H: loupeTotalH}
	p.Fill(outer, s.RGB(18, 20, 28), 0)
	p.Border(outer, s.Palette.BorderStrong, 1, 0)

	imgPt := ss.dipToImage(focusX, focusY)
	ix, iy := int(math.Round(imgPt.X)), int(math.Round(imgPt.Y))
	baseImg := ss.doc.Base
	var imgBounds image.Rectangle
	if baseImg != nil {
		imgBounds = baseImg.Bounds()
		if imgBounds.Dx() > 0 && imgBounds.Dy() > 0 {
			ix = clampInt(ix, imgBounds.Min.X, imgBounds.Max.X-1)
			iy = clampInt(iy, imgBounds.Min.Y, imgBounds.Max.Y-1)
		}
	}

	if rows > 0 && gridH > 0 {
		gridRect := ui.Rect{X: lx + 2, Y: ly + 2, W: gridW, H: gridH}
		hasSelCut := activeHdl != handleNone && ss.selLocked
		var selImg image.Rectangle
		if hasSelCut {
			selImg = ss.dipRectToImageRect(ss.selRect)
		}
		clipRad := float32(0)
		if style == "circle" {
			clipRad = min(gridRect.W, gridRect.H) * 0.5
		}

		renderGPULoupe := func() {
			p.Fill(gridRect, s.RGB(18, 20, 28), 0)
			halfC := cols / 2
			halfR := rows / 2
			srcX0 := ix - halfC
			srcY0 := iy - halfR
			srcX1 := srcX0 + cols
			srcY1 := srcY0 + rows

			// 1. Hardware nearest-neighbor pixel matrix via GPU ImageRegion (0 CPU allocations, 0 texture uploads).
			if baseBmpPix != nil && imgBounds.Dx() > 0 && imgBounds.Dy() > 0 {
				cx0 := max(srcX0, imgBounds.Min.X)
				cy0 := max(srcY0, imgBounds.Min.Y)
				cx1 := min(srcX1, imgBounds.Max.X)
				cy1 := min(srcY1, imgBounds.Max.Y)
				if cx1 > cx0 && cy1 > cy0 {
					srcR := ui.Rect{
						X: float32(cx0 - imgBounds.Min.X),
						Y: float32(cy0 - imgBounds.Min.Y),
						W: float32(cx1 - cx0),
						H: float32(cy1 - cy0),
					}
					dstR := ui.Rect{
						X: gridRect.X + float32((cx0-srcX0)*cellPx),
						Y: gridRect.Y + float32((cy0-srcY0)*cellPx),
						W: float32((cx1 - cx0) * cellPx),
						H: float32((cy1 - cy0) * cellPx),
					}
					p.ImageRegion(baseBmpPix, srcR, dstR)
				}
			}

			// 2. When aligning 8 selection handles, subtly dim pixels outside the capture rect & draw exact 1px cut edge.
			accentCol := s.RGB(56, 189, 248)
			if hasSelCut {
				sx0 := gridRect.X + float32((selImg.Min.X-srcX0)*cellPx)
				sy0 := gridRect.Y + float32((selImg.Min.Y-srcY0)*cellPx)
				sx1 := gridRect.X + float32((selImg.Max.X-srcX0)*cellPx)
				sy1 := gridRect.Y + float32((selImg.Max.Y-srcY0)*cellPx)
				csx0 := max(gridRect.X, min(gridRect.X+gridRect.W, sx0))
				csy0 := max(gridRect.Y, min(gridRect.Y+gridRect.H, sy0))
				csx1 := max(gridRect.X, min(gridRect.X+gridRect.W, sx1))
				csy1 := max(gridRect.Y, min(gridRect.Y+gridRect.H, sy1))
				dimCol := s.RGBA(0, 0, 0, 0.42)
				if csy0 > gridRect.Y {
					p.Fill(ui.Rect{X: gridRect.X, Y: gridRect.Y, W: gridRect.W, H: csy0 - gridRect.Y}, dimCol, 0)
				}
				if csy1 < gridRect.Y+gridRect.H {
					p.Fill(ui.Rect{X: gridRect.X, Y: csy1, W: gridRect.W, H: gridRect.Y + gridRect.H - csy1}, dimCol, 0)
				}
				midH := csy1 - csy0
				if midH > 0 {
					if csx0 > gridRect.X {
						p.Fill(ui.Rect{X: gridRect.X, Y: csy0, W: csx0 - gridRect.X, H: midH}, dimCol, 0)
					}
					if csx1 < gridRect.X+gridRect.W {
						p.Fill(ui.Rect{X: csx1, Y: csy0, W: gridRect.X + gridRect.W - csx1, H: midH}, dimCol, 0)
					}
				}
				cutCol := s.RGBA(56, 189, 248, 0.88)
				if sx0 > gridRect.X && sx0 < gridRect.X+gridRect.W && midH > 0 {
					p.Fill(ui.Rect{X: sx0, Y: csy0, W: 1, H: midH}, cutCol, 0)
				}
				if sx1 > gridRect.X && sx1 < gridRect.X+gridRect.W && midH > 0 {
					p.Fill(ui.Rect{X: sx1, Y: csy0, W: 1, H: midH}, cutCol, 0)
				}
				midW := csx1 - csx0
				if sy0 > gridRect.Y && sy0 < gridRect.Y+gridRect.H && midW > 0 {
					p.Fill(ui.Rect{X: csx0, Y: sy0, W: midW, H: 1}, cutCol, 0)
				}
				if sy1 > gridRect.Y && sy1 < gridRect.Y+gridRect.H && midW > 0 {
					p.Fill(ui.Rect{X: csx0, Y: sy1, W: midW, H: 1}, cutCol, 0)
				}
			}

			// 3. Crisp 1px integer grid hairlines on exact cell boundaries.
			if ss.magCfg.ShowGrid && cellPx >= 6 {
				gridCol := s.RGBA(255, 255, 255, 0.11)
				for rx := 1; rx < cols; rx++ {
					p.Fill(ui.Rect{X: gridRect.X + float32(rx*cellPx), Y: gridRect.Y, W: 1, H: gridRect.H}, gridCol, 0)
				}
				for ry := 1; ry < rows; ry++ {
					p.Fill(ui.Rect{X: gridRect.X, Y: gridRect.Y + float32(ry*cellPx), W: gridRect.W, H: 1}, gridCol, 0)
				}
			}

			// 4. Clean translucent center crosshair beams + crisp center-pixel highlight frame.
			if ss.magCfg.ShowCrosshair {
				cx0 := gridRect.X + float32(halfC*cellPx)
				cy0 := gridRect.Y + float32(halfR*cellPx)
				cf := float32(cellPx)
				beamCol := s.RGBA(56, 189, 248, 0.34)
				if cx0 > gridRect.X {
					p.Fill(ui.Rect{X: gridRect.X, Y: cy0, W: cx0 - gridRect.X, H: 1}, beamCol, 0)
					p.Fill(ui.Rect{X: gridRect.X, Y: cy0 + cf - 1, W: cx0 - gridRect.X, H: 1}, beamCol, 0)
				}
				if cx0+cf < gridRect.X+gridRect.W {
					p.Fill(ui.Rect{X: cx0 + cf, Y: cy0, W: gridRect.X + gridRect.W - (cx0 + cf), H: 1}, beamCol, 0)
					p.Fill(ui.Rect{X: cx0 + cf, Y: cy0 + cf - 1, W: gridRect.X + gridRect.W - (cx0 + cf), H: 1}, beamCol, 0)
				}
				if cy0 > gridRect.Y {
					p.Fill(ui.Rect{X: cx0, Y: gridRect.Y, W: 1, H: cy0 - gridRect.Y}, beamCol, 0)
					p.Fill(ui.Rect{X: cx0 + cf - 1, Y: gridRect.Y, W: 1, H: cy0 - gridRect.Y}, beamCol, 0)
				}
				if cy0+cf < gridRect.Y+gridRect.H {
					p.Fill(ui.Rect{X: cx0, Y: cy0 + cf, W: 1, H: gridRect.Y + gridRect.H - (cy0 + cf)}, beamCol, 0)
					p.Fill(ui.Rect{X: cx0 + cf - 1, Y: cy0 + cf, W: 1, H: gridRect.Y + gridRect.H - (cy0 + cf)}, beamCol, 0)
				}
				centerCell := ui.Rect{X: cx0, Y: cy0, W: cf, H: cf}
				p.Border(centerCell, accentCol, 1, 0)
				if cellPx >= 6 {
					p.Border(ui.Rect{X: cx0 + 1, Y: cy0 + 1, W: cf - 2, H: cf - 2}, s.RGB(255, 255, 255), 1, 0)
				}
			}
		}

		if clipRad > 0 {
			p.Clip(gridRect, clipRad, renderGPULoupe)
			p.Border(gridRect, s.Palette.Accent, 1.5, clipRad)
		} else {
			p.Clip(gridRect, 0, renderGPULoupe)
			p.Border(gridRect, s.RGB(44, 48, 62), 1, 0)
		}
	}

	sample := screencap.SamplePixel(ss.doc.Base, ix, iy)
	colStr := ss.formatSampleColor(sample)
	footY := ly + gridH + 6
	if rows == 0 {
		footY = ly + 6
	}
	swR := ui.Rect{X: lx + 8, Y: footY + 1, W: 13, H: 13}
	p.Fill(swR, s.RGB(sample.RGBA.R, sample.RGBA.G, sample.RGBA.B), 0)
	p.Border(swR, s.RGB(220, 224, 232), 1, 0)

	line1 := p.ShapeText(fmt.Sprintf("%s  (%d, %d)", colStr, sample.X, sample.Y), s.Of(s.FontSize(10.5), s.FontWeight(s.Semibold)), loupeW-30)
	if line1 != nil {
		p.Text(line1, lx+26, footY, s.RGB(245, 247, 250))
	}
	if footerH >= 42 {
		var hint string
		if activeHdl != handleNone && ss.selLocked {
			selImg := ss.dipRectToImageRect(ss.selRect)
			hint = fmt.Sprintf("%s · %s", screencap.FormatDimension(selImg.Dx(), selImg.Dy(), ss.sizeUnit, ss.dispScale), i18n.T("精确像素边界", "1px edge align"))
		} else {
			hint = i18n.T("C 复制色值 · M 隐藏 · Enter 确认", "C Color · M Hide · Enter Copy")
		}
		line2 := p.ShapeText(hint, s.Of(s.FontSize(9.5)), loupeW-14)
		if line2 != nil {
			p.Text(line2, lx+8, footY+19, s.RGB(168, 176, 194))
		}
	}
}
