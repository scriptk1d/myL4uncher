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
	OpenHistoryIdx  int                     // >= 0 opens directly onto history entry replay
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
	lastSelDIP      ui.Rect
	hasLastSel      bool
	lastDispBounds  image.Rectangle
	lastCaptureMode screencap.CaptureMode
}

func newSnipOverlayHost(deps SnipHostDeps) *snipOverlayHost {
	return &snipOverlayHost{deps: deps}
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
	if existing := h.active; existing != nil {
		h.mu.Unlock()
		if existing.win != nil {
			existing.win.Focus()
		}
		return
	}
	h.mu.Unlock()

	if opts.DelaySec > 0 {
		go func() {
			time.Sleep(time.Duration(opts.DelaySec) * time.Second)
			opts.DelaySec = 0
			h.launchSnipNow(opts)
		}()
		return
	}
	h.launchSnipNow(opts)
}

func (h *snipOverlayHost) launchSnipNow(opts SnipLaunchOptions) {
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
		if capMode == screencap.ModeFullScreen && opts.AutoAction == "" {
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
			if h.deps.NotifyFallback != nil && err != nil {
				h.deps.NotifyFallback(err.Error())
			}
			return
		}
		frozen = res.Image
		if winsCh != nil {
			// Non-blocking check: use windows immediately if already ready, otherwise never delay showing the overlay!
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

	h.mu.Lock()
	h.active = sess
	h.mu.Unlock()

	if desktop.NeedsWaylandCompositorMove() {
		desktop.EnsureWaylandPanelRule(snipOverlayWindowTitle, db.Min.X, db.Min.Y, db.Dx(), db.Dy(), true)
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
		SkipTaskbar:    true,
		DisableShadow:  true,
		Content:        ui.View(sess.buildView()),
	})
	if win == nil {
		h.clearActive(sess)
		return
	}
	sess.win = win
	win.SetFullScreen(true)
	win.SetAlwaysOnTop(true)
	win.OnClosed(func() {
		h.clearActive(sess)
	})
	win.Show()
	win.Focus()

	if needAsyncDetect {
		go func(ch chan []screencap.DetectedWindow, initialWins []screencap.DetectedWindow) {
			wList := initialWins
			if ch != nil {
				wList = <-ch
				if len(wList) > 0 {
					sess.detMu.Lock()
					sess.windows = wList
					sess.detMu.Unlock()
					if sess.win != nil && !sess.win.IsDestroyed() {
						sess.win.Update(func() {
							if !sess.selLocked && sess.hasMouse {
								sess.updateHoverWindow(sess.mouseX, sess.mouseY)
								sess.requestRepaint()
							}
						})
					}
				}
			}
			if len(wList) == 0 {
				return
			}
			elCtx, elCancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
			defer elCancel()
			elems := screencap.DetectUIElements(elCtx, wList, frozen, db, sf, os.Getpid())
			if len(elems) == 0 {
				return
			}
			sess.detMu.Lock()
			sess.elements = elems
			sess.detMu.Unlock()
			if sess.win != nil && !sess.win.IsDestroyed() {
				sess.win.Update(func() {
					if !sess.selLocked && sess.hasMouse {
						sess.updateHoverWindow(sess.mouseX, sess.mouseY)
						sess.requestRepaint()
					}
				})
			}
		}(winsCh, wins)
	}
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

	doc         *screencap.Document
	pal         screencap.PaletteConfig
	magCfg      store.MagnifierConfig
	bmpMu       sync.Mutex
	renderedImg *image.NRGBA
	renderedBmp *ui.Bitmap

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
	lastMoveImg      screencap.PointF
	drawPoints       []screencap.PointF
	swatchDragFrom   int // -1 when not dragging a palette swatch
	editingTextAnnID int // >0 when double-click re-editing an existing ToolText annotation

	// Active tool & contextual style state
	activeTool   screencap.ToolKind
	penSlot      int // 0..PenCount-1 (1..5 tips)
	pattern      screencap.StrokePattern
	filled       bool
	arrowStyle   screencap.ArrowStyle
	arrowDir     screencap.ArrowDirection
	brushShape   screencap.BrushShape
	outlineWidth int
	outlineColor color.NRGBA
	fillColor    color.NRGBA
	magnifyZoom  float64
	mosaicSize   int
	blurRadius   int

	// Inline popovers: floating text box, dimension editor, palette editor, OCR/QR result card
	textEditing    bool
	textPosDIP     ui.Point
	textDraftSig   *ui.Signal[string]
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
	}
	pal.Normalize()

	rendered := doc.Base
	if rendered == nil || len(doc.Annotations) > 0 {
		rendered = doc.Render()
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
		renderedImg:    rendered,
		renderedBmp:    ui.NewBitmap(rendered),
		canvasW:        float32(max(1, dispBounds.Dx())),
		canvasH:        float32(max(1, dispBounds.Dy())),
		sizeUnit:       unit,
		aspectRatio:    screencap.RatioFree,
		cornerRadius:   cornerRad,
		shadowExport:   shadowOn,
		swatchDragFrom: -1,
		activeTool:     screencap.ToolSelect,
		penSlot:        pal.ActiveSlot,
		pattern:        screencap.PatternSolid,
		arrowStyle:     screencap.ArrowClassic,
		arrowDir:       screencap.ArrowForward,
		brushShape:     screencap.BrushRect,
		outlineWidth:   1,
		outlineColor:   color.NRGBA{R: 0, G: 0, B: 0, A: 235},
		fillColor:      color.NRGBA{R: 18, G: 22, B: 32, A: 225},
		magnifyZoom:    2.5,
		mosaicSize:     12,
		blurRadius:     7,
		textDraftSig:   ui.NewSignal(""),
		dimWSig:        ui.NewSignal(""),
		dimHSig:        ui.NewSignal(""),
		dimRadiusSig:   ui.NewSignal(strconv.Itoa(cornerRad)),
		palHexSig:      ui.NewSignal("#38BDF8"),
		palJSONSig:     ui.NewSignal(""),
		extractResSig:  ui.NewSignal(""),
		toolbarSig:     ui.NewSignal[uint64](1),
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

func (ss *snipOverlaySession) rebuildRenderedBitmap() {
	img := ss.doc.Render()
	if ss.transparentBoard {
		img = screencap.CompositeAlphaBackground(img, screencap.AlphaBgCheckerboard)
	}
	bmp := ui.NewBitmap(img)
	ss.bmpMu.Lock()
	ss.renderedImg = img
	ss.renderedBmp = bmp
	ss.bmpMu.Unlock()
}

func (ss *snipOverlaySession) imageScale() (sx, sy float64) {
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

func (ss *snipOverlaySession) onHoverMove(x, y float32) {
	ss.mouseX = x
	ss.mouseY = y
	ss.hasMouse = true
	if !ss.selLocked && ss.gesture == gestureNone {
		ss.updateHoverWindow(x, y)
	}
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
	updated.StrokeWidth = max(1.5, ss.penWidthDIP()*sx)
	updated.Pattern = ss.pattern
	updated.Filled = ss.filled
	updated.FillColor = screencap.FromNRGBA(ss.fillColor)
	updated.OutlineColor = screencap.FromNRGBA(ss.outlineColor)
	updated.OutlineWidth = float64(ss.outlineWidth) * sx
	updated.ArrowStyle = ss.arrowStyle
	updated.ArrowDirection = ss.arrowDir
	updated.BrushShape = ss.brushShape
	if updated.Tool == screencap.ToolText || updated.Tool == screencap.ToolNumber {
		updated.FontScale = max(2, int(math.Round(float64(ss.penSlot+2)*sx)))
	}
	if ss.doc.Update(updated) {
		ss.rebuildRenderedBitmap()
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
	if txt == "" {
		return true
	}
	sx, _ := ss.imageScale()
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
				ss.doc.Update(a)
				ss.rebuildRenderedBitmap()
				return true
			}
		}
	}
	imgPt := ss.dipToImage(ss.textPosDIP.X, ss.textPosDIP.Y)
	ss.doc.Add(screencap.Annotation{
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
	})
	ss.rebuildRenderedBitmap()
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
	ss.doc.Add(screencap.Annotation{
		Tool:        screencap.ToolPolyline,
		Points:      pts,
		Color:       screencap.FromNRGBA(col),
		StrokeWidth: max(1.5, ss.penWidthDIP()*sx),
		Pattern:     ss.pattern,
	})
	ss.rebuildRenderedBitmap()
	return true
}

func (ss *snipOverlaySession) onCanvasScroll(se ui.ScrollEvent) bool {
	if se.DY == 0 {
		return false
	}
	// 1. Before selection is locked: mouse wheel steps UI element parent <-> child hierarchy!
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

	// 2. Alt + Scroll adjusts annotation color opacity (10%..100%) live!
	if se.Mods&ui.Alt != 0 {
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

	// 3. When a drawing tool is active, scroll cycles pen tip slots (1..PenCount)!
	if ss.activeTool != screencap.ToolSelect {
		cnt := ss.pal.EffectivePenCount()
		next := ss.penSlot
		if se.DY < 0 {
			next = min(cnt-1, next+1)
		} else {
			next = max(0, next-1)
		}
		if next != ss.penSlot {
			ss.penSlot = next
			ss.pal.ActiveSlot = next
			ss.persistPalette()
			ss.applyStyleToSelectedAnnotation()
			ss.bumpToolbar()
			return true
		}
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
				ss.textEditing = false
				ss.editingTextAnnID = 0
				ss.textDraftSig.Set("")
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

		// Double-click inside locked selection (in Select mode):
		// if hitting a text annotation, open inline text re-edit; otherwise finish & copy!
		if ss.selLocked && ev.Clicks >= 2 && ss.activeTool == screencap.ToolSelect && rectContains(ss.selRect, ev.X, ev.Y) {
			imgPt := ss.dipToImage(ev.X, ev.Y)
			if hit := ss.doc.HitTest(imgPt.X, imgPt.Y); hit != 0 {
				ss.doc.SelectedID = hit
				if sel := ss.doc.Selected(); sel != nil && sel.Tool == screencap.ToolText {
					ss.editingTextAnnID = sel.ID
					ss.textEditing = true
					ss.textPosDIP = ss.imageToDIP(screencap.PointF{X: sel.X, Y: sel.Y})
					ss.textDraftSig.Set(sel.Text)
					return true
				}
			}
			ss.commitCopy()
			return false
		}

		if !ss.selLocked {
			ss.updateHoverWindow(ev.X, ev.Y)
			ss.gesture = gestureRubberBand
			ss.pressX, ss.pressY = ev.X, ev.Y
			ss.currX, ss.currY = ev.X, ev.Y
			return false
		}

		// 1. Check selected annotation's resize & rotation handles first when in Select mode.
		if ss.activeTool == screencap.ToolSelect {
			if sel := ss.doc.Selected(); sel != nil {
				if annBox, ok := ss.selectedAnnDIPBox(); ok {
					hdl := hitTestAnnHandles(annBox, screencap.CanRotate(sel.Tool), ev.X, ev.Y)
					if hdl == handleRotate {
						ss.gesture = gestureRotateAnn
						ss.dragAnnID = sel.ID
						ss.origAnnRot = sel.RotationDeg
						ss.pressX, ss.pressY = ev.X, ev.Y
						return true
					}
					if hdl != handleNone {
						x0, y0, x1, y1 := screencap.AnnotationBounds(*sel)
						ss.gesture = gestureResizeAnn
						ss.activeHdl = hdl
						ss.dragAnnID = sel.ID
						ss.origAnnBox = [4]float64{x0, y0, x1, y1}
						ss.pressX, ss.pressY = ev.X, ev.Y
						return true
					}
				}
			}
		}

		// 2. Check the 8 outer selection resize handles.
		if hdl := hitTestHandles(ss.selRect, ev.X, ev.Y); hdl != handleNone {
			ss.gesture = gestureResizeSel
			ss.activeHdl = hdl
			ss.pressX, ss.pressY = ev.X, ev.Y
			ss.origSel = ss.selRect
			return true
		}

		// 3. Inside locked selection: either select/move or draw direct annotation on screen!
		if rectContains(ss.selRect, ev.X, ev.Y) {
			imgPt := ss.dipToImage(ev.X, ev.Y)
			if ss.activeTool == screencap.ToolSelect {
				if hit := ss.doc.HitTest(imgPt.X, imgPt.Y); hit != 0 {
					ss.doc.SelectedID = hit
					ss.gesture = gestureMoveAnn
					ss.dragAnnID = hit
					ss.lastMoveImg = imgPt
					return true
				}
				ss.doc.SelectedID = 0
				ss.gesture = gestureMoveSel
				ss.pressX, ss.pressY = ev.X, ev.Y
				ss.origSel = ss.selRect
				return true
			}

			if ss.activeTool == screencap.ToolNumber {
				sx, _ := ss.imageScale()
				ss.doc.Add(screencap.Annotation{
					Tool:      screencap.ToolNumber,
					X:         imgPt.X,
					Y:         imgPt.Y,
					Color:     screencap.FromNRGBA(ss.pal.ColorForTool(screencap.ToolNumber)),
					FontScale: max(2, int(math.Round(float64(ss.penSlot+2)*sx))),
				})
				ss.rebuildRenderedBitmap()
				return true
			}

			if ss.activeTool == screencap.ToolText {
				ss.editingTextAnnID = 0
				ss.textEditing = true
				ss.textPosDIP = ui.Point{X: ev.X, Y: ev.Y}
				ss.textDraftSig.Set("")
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
			ss.currX = max(ss.selRect.X, min(ev.X, ss.selRect.X+ss.selRect.W))
			ss.currY = max(ss.selRect.Y, min(ev.Y, ss.selRect.Y+ss.selRect.H))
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
				ss.doc.MoveBy(ss.dragAnnID, dx, dy)
				ss.lastMoveImg = imgPt
				ss.rebuildRenderedBitmap()
			}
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
				ss.doc.Resize(ss.dragAnnID, x0, y0, x1-x0, y1-y0)
				ss.rebuildRenderedBitmap()
			}
		case gestureRotateAnn:
			if annBox, ok := ss.selectedAnnDIPBox(); ok {
				cx := annBox.X + annBox.W*0.5
				cy := annBox.Y + annBox.H*0.5
				ang := math.Atan2(float64(ev.Y-cy), float64(ev.X-cx))*180.0/math.Pi + 90.0
				if ev.Mods&ui.Shift != 0 {
					ang = math.Round(ang/15.0) * 15.0
				}
				ss.doc.SetRotation(ss.dragAnnID, ang)
				ss.rebuildRenderedBitmap()
			}
		case gestureDrawAnn:
			cx := max(ss.selRect.X, min(ev.X, ss.selRect.X+ss.selRect.W))
			cy := max(ss.selRect.Y, min(ev.Y, ss.selRect.Y+ss.selRect.H))
			// Shift constrains ellipse/circle/rect/marker/mosaic/blur/magnify/eraser to perfect square/circle.
			if ev.Mods&ui.Shift != 0 && ss.activeTool != screencap.ToolPencil {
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
			ss.currX, ss.currY = cx, cy
			if ss.activeTool == screencap.ToolPencil ||
				((ss.activeTool == screencap.ToolMarker || ss.activeTool == screencap.ToolMosaic ||
					ss.activeTool == screencap.ToolBlur || ss.activeTool == screencap.ToolEraser) &&
					ss.brushShape == screencap.BrushFreehand) {
				ss.drawPoints = append(ss.drawPoints, ss.dipToImage(cx, cy))
			}
		}

	case ui.PointerCancel:
		ss.gesture = gestureNone
		ss.drawPoints = nil
		return true

	case ui.PointerRelease:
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
			return true
		case gestureMoveSel, gestureResizeSel, gestureMoveAnn, gestureResizeAnn, gestureRotateAnn:
			return true
		case gestureDrawAnn:
			ss.commitDrawnAnnotation()
			return true
		}
	}
	return rebuildToolbar
}

func (ss *snipOverlaySession) penWidthDIP() float64 {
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

	isBrushTool := t == screencap.ToolMarker || t == screencap.ToolMosaic || t == screencap.ToolBlur || t == screencap.ToolEraser
	if isBrushTool && ss.brushShape == screencap.BrushFreehand && len(ss.drawPoints) >= 2 {
		ss.doc.Add(screencap.Annotation{
			Tool:        t,
			Points:      append([]screencap.PointF(nil), ss.drawPoints...),
			Color:       screencap.FromNRGBA(col),
			StrokeWidth: max(4, ss.penWidthDIP()*2.2*sx),
			BrushShape:  screencap.BrushFreehand,
			MosaicSize:  max(6, int(math.Round(float64(ss.mosaicSize)*sx))),
			BlurRadius:  max(4, int(math.Round(float64(ss.blurRadius)*sx))),
		})
		ss.drawPoints = nil
		ss.rebuildRenderedBitmap()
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
		StrokeWidth:    max(1.5, ss.penWidthDIP()*sx),
		OutlineWidth:   float64(ss.outlineWidth) * sx,
		CornerRadius:   14 * sx,
		Pattern:        ss.pattern,
		ArrowStyle:     ss.arrowStyle,
		ArrowDirection: ss.arrowDir,
		BrushShape:     ss.brushShape,
		Filled:         ss.filled,
		MosaicSize:     max(6, int(math.Round(float64(ss.mosaicSize)*sx))),
		BlurRadius:     max(4, int(math.Round(float64(ss.blurRadius)*sx))),
		MagnifyZoom:    ss.magnifyZoom,
	}
	if t == screencap.ToolLine || t == screencap.ToolArrow {
		ann.Points = []screencap.PointF{p0, p1}
	} else if t == screencap.ToolPencil {
		ann.Points = append([]screencap.PointF(nil), ss.drawPoints...)
	}
	ss.drawPoints = nil
	ss.doc.Add(ann)
	ss.rebuildRenderedBitmap()
}

func (ss *snipOverlaySession) onKey(ev ui.KeyEvent) (handled bool, rebuildToolbar bool) {
	modPrimary := ev.Mods&ui.Ctrl != 0 || ev.Mods&ui.Cmd != 0

	if ss.textEditing {
		if ev.Key == ui.KeyEnter {
			ss.commitPendingText()
			return true, true
		}
		if ev.Key == ui.KeyEscape {
			ss.textEditing = false
			ss.editingTextAnnID = 0
			ss.textDraftSig.Set("")
			return true, true
		}
		return false, false
	}

	if ss.dimEditing || ss.palEditing {
		if ev.Key == ui.KeyEscape {
			ss.dimEditing = false
			ss.palEditing = false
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

	// Precision 1px / 10px keyboard cursor & selection movement (Arrow keys + WASD when unlocked).
	step := float32(1)
	if modPrimary {
		step = 10
	}
	nudge := func(dx, dy float32) bool {
		if !ss.selLocked {
			ss.mouseX = max(0, min(ss.canvasW-1, ss.mouseX+dx))
			ss.mouseY = max(0, min(ss.canvasH-1, ss.mouseY+dy))
			ss.hasMouse = true
			ss.updateHoverWindow(ss.mouseX, ss.mouseY)
			return true
		}
		if ss.doc.SelectedID != 0 && ss.activeTool == screencap.ToolSelect {
			sx, sy := ss.imageScale()
			ss.doc.MoveBy(ss.doc.SelectedID, float64(dx)*sx, float64(dy)*sy)
			ss.rebuildRenderedBitmap()
			return true
		}
		if ev.Mods&ui.Shift != 0 {
			ss.selRect = applyHandleResizeWithRatio(ss.selRect, handleSE, dx, dy, ss.canvasW, ss.canvasH, ss.aspectRatio)
		} else if ev.Mods&ui.Alt != 0 {
			ss.selRect = applyHandleResizeWithRatio(ss.selRect, handleNW, dx, dy, ss.canvasW, ss.canvasH, ss.aspectRatio)
		} else {
			ss.selRect.X = max(0, min(ss.canvasW-ss.selRect.W, ss.selRect.X+dx))
			ss.selRect.Y = max(0, min(ss.canvasH-ss.selRect.H, ss.selRect.Y+dy))
		}
		return true
	}

	switch ev.Key {
	case ui.KeyLeft:
		return nudge(-step, 0), true
	case ui.KeyRight:
		return nudge(step, 0), true
	case ui.KeyUp:
		return nudge(0, -step), true
	case ui.KeyDown:
		return nudge(0, step), true
	case ui.KeyW:
		if !ss.selLocked {
			return nudge(0, -step), false
		}
	case ui.KeyA:
		if !ss.selLocked {
			return nudge(-step, 0), false
		}
	case ui.KeyS:
		if !ss.selLocked {
			return nudge(0, step), false
		}
	case ui.KeyD:
		if !ss.selLocked {
			return nudge(step, 0), false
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
			ss.penSlot = slot
			ss.pal.ActiveSlot = slot
			ss.persistPalette()
			ss.applyStyleToSelectedAnnotation()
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

func (ss *snipOverlaySession) cropFinalSelection() (*image.NRGBA, image.Rectangle) {
	_ = ss.commitPendingText()
	_ = ss.commitActivePolyline()
	targetDIP := ss.effectiveTargetDIP()
	imgRect := ss.dipRectToImageRect(targetDIP)

	var raw *image.NRGBA
	if ss.stitchSess != nil && ss.stitchSess.Composite != nil && ss.stitchSess.Frames > 1 {
		raw = screencap.CloneNRGBA(ss.stitchSess.Composite)
	} else {
		raw = screencap.Crop(ss.doc.Render(), imgRect)
	}

	screenRect := image.Rect(
		ss.dispBounds.Min.X+int(math.Round(float64(targetDIP.X))),
		ss.dispBounds.Min.Y+int(math.Round(float64(targetDIP.Y))),
		ss.dispBounds.Min.X+int(math.Round(float64(targetDIP.X+targetDIP.W))),
		ss.dispBounds.Min.Y+int(math.Round(float64(targetDIP.Y+targetDIP.H))),
	)

	if ss.host != nil {
		ss.host.rememberSelection(targetDIP, ss.dispBounds, ss.captureMode)
		if ss.host.deps.History != nil {
			// Record relative-shifted editable annotations for non-destructive replay!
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
			_, _ = ss.host.deps.History.Record(baseCrop, ss.captureMode, "snip-overlay", relAnns)
		}
	}

	finalImg := ss.applyExportTransforms(raw)
	ss.maybeAutoSave(finalImg)
	return finalImg, screenRect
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
	go func(copyImg *image.NRGBA) {
		_, _ = screencap.SaveImage(copyImg, dir, tpl, fmtStr)
	}(screencap.CloneNRGBA(img))
}

func (ss *snipOverlaySession) runAutoAction(action string) {
	switch action {
	case "pin":
		ss.commitPin()
	case "save":
		ss.commitSave()
	case "copy_file":
		ss.commitCopyAsFile()
	case "ocr":
		ss.runQuickOCR()
	case "qr":
		ss.runQuickQR()
	case "share":
		ss.commitNativeShare()
	case "external":
		ss.commitSendExternal()
	default:
		ss.commitCopy()
	}
}

func (ss *snipOverlaySession) commitCopy() {
	if ss.onRegionPicked != nil {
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
		return
	}
	cropped, screenRect := ss.cropFinalSelection()
	if data, err := screencap.EncodePNG(cropped); err == nil {
		_ = screencap.WriteImageToClipboard(cropped, data, desktop.Clipboard.WriteImage)
	}
	if ss.onTestComplete != nil {
		ss.onTestComplete("copy", cropped, screenRect)
	}
	ss.closeOverlay()
}

func (ss *snipOverlaySession) commitCopyAsFile() {
	cropped, screenRect := ss.cropFinalSelection()
	tmpDir := filepath.Join(os.TempDir(), "myl4uncher-captures")
	if outPath, err := screencap.SaveImage(cropped, tmpDir, "Capture_{date}_{time}_{w}x{h}", "png"); err == nil {
		if err := screencap.WriteFileToClipboard(outPath, desktop.Clipboard.WriteFiles); err != nil && ss.host != nil && ss.host.deps.CopyText != nil {
			ss.host.deps.CopyText(outPath)
		}
		if ss.host != nil && ss.host.deps.NotifyFallback != nil {
			ss.host.deps.NotifyFallback(i18n.T("已复制截图为文件: ", "Copied screenshot as file: ") + outPath)
		}
	}
	if ss.onTestComplete != nil {
		ss.onTestComplete("copy_file", cropped, screenRect)
	}
	ss.closeOverlay()
}

func (ss *snipOverlaySession) commitPin() {
	cropped, screenRect := ss.cropFinalSelection()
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
}

func (ss *snipOverlaySession) commitSave() {
	cropped, screenRect := ss.cropFinalSelection()
	if ss.cliOutputPath != "" {
		dir := filepath.Dir(ss.cliOutputPath)
		base := strings.TrimSuffix(filepath.Base(ss.cliOutputPath), filepath.Ext(ss.cliOutputPath))
		ext := strings.TrimPrefix(filepath.Ext(ss.cliOutputPath), ".")
		if ext == "" {
			ext = "png"
		}
		outPath, err := screencap.SaveImage(cropped, dir, base, ext)
		if err == nil && ss.host != nil && ss.host.deps.NotifyFallback != nil {
			ss.host.deps.NotifyFallback(i18n.T("截图已保存至 ", "Saved screenshot to ") + outPath)
		}
		if ss.onTestComplete != nil {
			ss.onTestComplete("save", cropped, screenRect)
		}
		ss.closeOverlay()
		return
	}
	dir := ""
	tpl := "Capture_{date}_{time}_{w}x{h}"
	fmtStr := "png"
	if ss.host != nil {
		if ss.host.deps.SaveDir != nil {
			dir = ss.host.deps.SaveDir()
		}
		if ss.host.deps.ConfigStore != nil {
			sc := ss.host.deps.ConfigStore.Get().Screenshot
			tpl = sc.QuickSaveTemplate
			fmtStr = sc.QuickSaveFormat
		}
	}
	outPath, err := screencap.SaveImage(cropped, dir, tpl, fmtStr)
	if err == nil && ss.host != nil && ss.host.deps.NotifyFallback != nil {
		ss.host.deps.NotifyFallback(i18n.T("截图已保存至 ", "Saved screenshot to ") + outPath)
	}
	if ss.onTestComplete != nil {
		ss.onTestComplete("save", cropped, screenRect)
	}
	ss.closeOverlay()
}

// commitManualSaveAs opens the native OS Save As file dialog; when HideOnManualSave is enabled,
// hides the full-screen overlay first so file-dialog productivity helpers can attach unobstructed.
func (ss *snipOverlaySession) commitManualSaveAs() {
	cropped, screenRect := ss.cropFinalSelection()
	hideOverlay := true
	defaultDir := ""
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
		defaultName := fmt.Sprintf("Capture_%s.png", time.Now().Format("20060102_150405"))
		defaultPath := defaultName
		if defaultDir != "" {
			defaultPath = filepath.Join(defaultDir, defaultName)
		}
		chosen, err := desktop.Dialog.Save(desktop.SaveDialogOptions{
			Title:       i18n.T("另存截图为", "Save Screenshot As"),
			DefaultPath: defaultPath,
		})
		if err == nil && strings.TrimSpace(chosen) != "" {
			dir := filepath.Dir(chosen)
			ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(chosen)), ".")
			base := strings.TrimSuffix(filepath.Base(chosen), filepath.Ext(chosen))
			if ext == "" {
				ext = "png"
			}
			_, _ = screencap.SaveImage(cropped, dir, base, ext)
			if ss.onTestComplete != nil {
				ss.onTestComplete("save_as", cropped, screenRect)
			}
		}
		if ss.win != nil && !ss.win.IsDestroyed() {
			ss.win.Update(ss.closeOverlay)
		} else {
			ss.closeOverlay()
		}
	}()
}

func (ss *snipOverlaySession) commitNativeShare() {
	cropped, screenRect := ss.cropFinalSelection()
	tmpDir := filepath.Join(os.TempDir(), "myl4uncher-captures")
	outPath, err := screencap.SaveImage(cropped, tmpDir, "Share_{date}_{time}", "png")
	if err == nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_ = screencap.ShareImageNative(ctx, outPath, "myL4uncher Screenshot")
		}()
	}
	if ss.onTestComplete != nil {
		ss.onTestComplete("share", cropped, screenRect)
	}
	ss.closeOverlay()
}

func (ss *snipOverlaySession) commitSendExternal() {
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
		return
	}
	cropped, screenRect := ss.cropFinalSelection()
	tmpDir := filepath.Join(os.TempDir(), "myl4uncher-captures")
	if outPath, err := screencap.SaveImage(cropped, tmpDir, "Send_{date}_{time}", "png"); err == nil {
		go func() {
			_ = screencap.SendToExternalApp(context.Background(), outPath, cmdTpl)
		}()
	}
	if ss.onTestComplete != nil {
		ss.onTestComplete("external", cropped, screenRect)
	}
	ss.closeOverlay()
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
	if ss.host != nil {
		ss.host.clearActive(ss)
	}
	if ss.win != nil {
		w := ss.win
		ss.win = nil
		w.Close()
	}
}

// --- Direct High-FPS GPU Screen-Mask Drawing ---

func (ss *snipOverlaySession) drawCanvas(p *ui.Painter, r ui.Rect) {
	if r.W > 0 && r.H > 0 {
		ss.canvasW = r.W
		ss.canvasH = r.H
	}

	ss.bmpMu.Lock()
	bmp := ss.renderedBmp
	ss.bmpMu.Unlock()
	if bmp != nil {
		p.Image(bmp, r, ui.FillBox)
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
	if ss.selLocked {
		for _, pt := range [][2]float32{
			{targetScr.X, targetScr.Y},
			{targetScr.X + targetScr.W*0.5, targetScr.Y},
			{targetScr.X + targetScr.W, targetScr.Y},
			{targetScr.X + targetScr.W, targetScr.Y + targetScr.H*0.5},
			{targetScr.X + targetScr.W, targetScr.Y + targetScr.H},
			{targetScr.X + targetScr.W*0.5, targetScr.Y + targetScr.H},
			{targetScr.X, targetScr.Y + targetScr.H},
			{targetScr.X, targetScr.Y + targetScr.H*0.5},
		} {
			hr := ui.Rect{X: pt[0] - 4, Y: pt[1] - 4, W: 8, H: 8}
			p.Fill(hr, s.RGB(255, 255, 255), 0)
			p.Border(hr, accent, 1.5, 0)
		}
	}

	// 3. Selected existing annotation frame with 8 resize handles + top rotation knob
	if sel := ss.doc.Selected(); sel != nil {
		if annBox, ok := ss.selectedAnnDIPBox(); ok {
			scrBox := ui.Rect{X: r.X + annBox.X, Y: r.Y + annBox.Y, W: annBox.W, H: annBox.H}
			p.StrokeDashed(scrBox, accent, 0, 1.5)
			for _, pt := range [][2]float32{
				{scrBox.X, scrBox.Y},
				{scrBox.X + scrBox.W, scrBox.Y},
				{scrBox.X + scrBox.W, scrBox.Y + scrBox.H},
				{scrBox.X, scrBox.Y + scrBox.H},
			} {
				hr := ui.Rect{X: pt[0] - 3.5, Y: pt[1] - 3.5, W: 7, H: 7}
				p.Fill(hr, s.RGB(255, 255, 255), 0)
				p.Border(hr, accent, 1.2, 0)
			}
			if screencap.CanRotate(sel.Tool) {
				rx := scrBox.X + scrBox.W*0.5
				ry := scrBox.Y - 22
				p.Line(rx, scrBox.Y, rx, ry+5, 1.5, accent)
				knob := ui.Rect{X: rx - 5, Y: ry - 5, W: 10, H: 10}
				p.Fill(knob, accent, 5)
				p.Border(knob, s.RGB(255, 255, 255), 1.2, 5)
			}
		}
	}

	// 4. Live In-Progress Annotation Stroke Preview
	if ss.gesture == gestureDrawAnn || ss.gesture == gesturePolyline {
		ss.drawLiveAnnotationPreview(p, r)
	}

	// 5. Top-Left Size, Unit, Element Hierarchy & Status Badge on Target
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

	// 6. Customizable / Hideable Pixel Magnifier Loupe
	if ss.magCfg.Enabled && ss.hasMouse && (!ss.selLocked || ss.gesture == gestureRubberBand || ss.gesture == gestureResizeSel) && bmp != nil {
		ss.drawMagnifierLoupe(p, r, bmp)
	}
}

func (ss *snipOverlaySession) drawLiveAnnotationPreview(p *ui.Painter, r ui.Rect) {
	c := ss.pal.ColorForTool(ss.activeTool)
	sc := s.RGBA(c.R, c.G, c.B, float32(c.A)/255.0)
	w := float32(ss.penWidthDIP())
	x0, y0 := r.X+ss.pressX, r.Y+ss.pressY
	x1, y1 := r.X+ss.currX, r.Y+ss.currY
	box := ui.Rect{X: min(x0, x1), Y: min(y0, y1), W: float32(math.Abs(float64(x1 - x0))), H: float32(math.Abs(float64(y1 - y0)))}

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
		if ss.brushShape == screencap.BrushFreehand && len(ss.drawPoints) >= 2 {
			sx, sy := ss.imageScale()
			if sx > 0 && sy > 0 {
				pts := make([][2]float32, len(ss.drawPoints))
				for i, pt := range ss.drawPoints {
					pts[i] = [2]float32{r.X + float32(pt.X/sx), r.Y + float32(pt.Y/sy)}
				}
				p.StrokePolyline(pts, max(10, w*2.2), s.RGBA(c.R, c.G, c.B, 0.42))
			}
		} else {
			rad := float32(0)
			if ss.brushShape == screencap.BrushEllipse {
				rad = min(box.W, box.H) * 0.5
			}
			p.Fill(box, s.RGBA(c.R, c.G, c.B, 0.42), rad)
		}
	case screencap.ToolMosaic, screencap.ToolBlur, screencap.ToolMagnify, screencap.ToolEraser:
		if ss.brushShape == screencap.BrushFreehand && len(ss.drawPoints) >= 2 {
			sx, sy := ss.imageScale()
			if sx > 0 && sy > 0 {
				pts := make([][2]float32, len(ss.drawPoints))
				for i, pt := range ss.drawPoints {
					pts[i] = [2]float32{r.X + float32(pt.X/sx), r.Y + float32(pt.Y/sy)}
				}
				p.StrokePolyline(pts, max(8, w*2), s.Palette.Accent)
			}
		} else {
			rad := float32(0)
			if ss.brushShape == screencap.BrushEllipse {
				rad = min(box.W, box.H) * 0.5
			}
			p.StrokeDashed(box, s.Palette.Accent, rad, 1.5)
		}
	case screencap.ToolLine, screencap.ToolArrow:
		p.Line(x0, y0, x1, y1, w, sc)
	case screencap.ToolPencil, screencap.ToolPolyline:
		if len(ss.drawPoints) >= 1 {
			sx, sy := ss.imageScale()
			if sx > 0 && sy > 0 {
				pts := make([][2]float32, 0, len(ss.drawPoints)+1)
				for _, pt := range ss.drawPoints {
					pts = append(pts, [2]float32{r.X + float32(pt.X/sx), r.Y + float32(pt.Y/sy)})
				}
				if ss.gesture == gesturePolyline {
					pts = append(pts, [2]float32{x1, y1})
				}
				if len(pts) >= 2 {
					p.StrokePolyline(pts, w, sc)
				}
			}
		}
	}
}

func (ss *snipOverlaySession) drawMagnifierLoupe(p *ui.Painter, r ui.Rect, bmp *ui.Bitmap) {
	loupeW := float32(clampInt(ss.magCfg.Size, 120, 240))
	style := ss.magCfg.Style
	if style == "" {
		style = "square"
	}

	loupeGridH := loupeW * 0.72
	footerH := float32(58)
	if style == "compact" {
		loupeGridH = loupeW * 0.62
		footerH = 32
	} else if style == "minimal" {
		loupeGridH = 0
		footerH = 34
	} else if style == "circle" {
		loupeGridH = loupeW
		footerH = 44
	}
	loupeTotalH := loupeGridH + footerH

	lx := r.X + ss.mouseX + 20
	ly := r.Y + ss.mouseY + 20
	if lx+loupeW > r.X+r.W-8 {
		lx = r.X + ss.mouseX - loupeW - 20
	}
	if ly+loupeTotalH > r.Y+r.H-8 {
		ly = r.Y + ss.mouseY - loupeTotalH - 20
	}
	lx = max(r.X+6, lx)
	ly = max(r.Y+6, ly)

	outer := ui.Rect{X: lx, Y: ly, W: loupeW, H: loupeTotalH}
	p.Fill(outer, s.RGB(16, 18, 26), 0)
	p.Border(outer, s.Palette.BorderStrong, 1, 0)

	imgPt := ss.dipToImage(ss.mouseX, ss.mouseY)
	ix, iy := int(imgPt.X), int(imgPt.Y)

	if loupeGridH > 0 {
		zoom := clampInt(ss.magCfg.Zoom, 4, 16)
		radiusPx := max(3, 44/zoom)
		span := float32(radiusPx*2 + 1)
		srcRect := ui.Rect{
			X: float32(max(0, ix-radiusPx)),
			Y: float32(max(0, iy-radiusPx)),
			W: span,
			H: span,
		}
		gridRect := ui.Rect{X: lx + 2, Y: ly + 2, W: loupeW - 4, H: loupeGridH - 2}
		clipRad := float32(0)
		if style == "circle" {
			clipRad = min(gridRect.W, gridRect.H) * 0.5
		}
		p.Clip(gridRect, clipRad, func() {
			p.ImageRegion(bmp, srcRect, gridRect)
			if ss.magCfg.ShowGrid {
				cellW := gridRect.W / span
				cellH := gridRect.H / span
				gridCol := s.RGBA(255, 255, 255, 0.14)
				for i := 1; i < int(span); i++ {
					gx := gridRect.X + float32(i)*cellW
					gy := gridRect.Y + float32(i)*cellH
					p.Line(gx, gridRect.Y, gx, gridRect.Y+gridRect.H, 0.5, gridCol)
					p.Line(gridRect.X, gy, gridRect.X+gridRect.W, gy, 0.5, gridCol)
				}
			}
			if ss.magCfg.ShowCrosshair {
				cx := gridRect.X + gridRect.W*0.5
				cy := gridRect.Y + gridRect.H*0.5
				p.Line(gridRect.X, cy, gridRect.X+gridRect.W, cy, 1, s.Palette.Accent)
				p.Line(cx, gridRect.Y, cx, gridRect.Y+gridRect.H, 1, s.Palette.Accent)
			}
		})
		if style == "circle" {
			p.Border(gridRect, s.Palette.Accent, 1.5, clipRad)
		}
	}

	sample := screencap.SamplePixel(ss.doc.Base, ix, iy)
	colStr := ss.formatSampleColor(sample)
	swR := ui.Rect{X: lx + 8, Y: ly + loupeGridH + 8, W: 14, H: 14}
	p.Fill(swR, s.RGB(sample.RGBA.R, sample.RGBA.G, sample.RGBA.B), 0)
	p.Border(swR, s.RGB(220, 224, 232), 1, 0)

	line1 := p.ShapeText(fmt.Sprintf("%s (%d,%d)", colStr, sample.X, sample.Y), s.Of(s.FontSize(10.5), s.FontWeight(s.Semibold)), loupeW-30)
	if line1 != nil {
		p.Text(line1, lx+26, ly+loupeGridH+8, s.RGB(245, 247, 250))
	}
	if footerH >= 44 {
		hint := i18n.T("C 复制色值 · M 隐藏 · F2 贴图", "C Color · M Hide · F2 Pin")
		line2 := p.ShapeText(hint, s.Of(s.FontSize(9.5)), loupeW-14)
		if line2 != nil {
			p.Text(line2, lx+8, ly+loupeGridH+28, s.RGB(168, 176, 194))
		}
	}
}
