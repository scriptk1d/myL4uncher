package app

import (
	"context"
	"fmt"
	"image"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	"github.com/scriptk1d/nothing/button"
	"github.com/scriptk1d/nothing/desktop"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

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
)

type snipGesture int

const (
	gestureNone snipGesture = iota
	gestureRubberBand
	gestureMoveSel
	gestureResizeSel
	gestureMoveAnn
	gestureDrawAnn
)

// SnipHostDeps wires application services into the full-screen snip & direct annotation overlay.
type SnipHostDeps struct {
	Pins           *screencap.PinManager
	History        *screencap.HistoryStore
	PinWindows     *pinWindowHost
	SaveDir        func() string
	PrepareDesktop func() (targetDisplay desktop.Display, multiDisplay bool)
	CopyText       func(string)
	NotifyFallback func(string)
}

// snipOverlayHost manages the F1 full-screen frozen screen-mask snip & direct on-screen annotation workflow.
type snipOverlayHost struct {
	deps SnipHostDeps

	mu     sync.Mutex
	active *snipOverlaySession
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

// StartSnip hides launcher panels, captures the frozen desktop & visible window bounds, and opens the full-screen mask.
func (h *snipOverlayHost) StartSnip() {
	h.mu.Lock()
	if existing := h.active; existing != nil {
		h.mu.Unlock()
		if existing.win != nil {
			existing.win.Focus()
		}
		return
	}
	h.mu.Unlock()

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

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Enumerate visible window geometries concurrently with screen capture for zero extra latency.
	var wins []screencap.DetectedWindow
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		wins = screencap.DetectVisibleWindows(ctx, db, sf, os.Getpid())
	}()

	res, err := screencap.Capture(ctx, screencap.CaptureOptions{
		Mode:          screencap.ModeFullScreen,
		DisplayBounds: db,
		MultiDisplay:  multi,
		ScaleFactor:   sf,
		IncludeCursor: false,
	})
	wg.Wait()
	if err != nil || res == nil || res.Image == nil {
		if h.deps.NotifyFallback != nil && err != nil {
			h.deps.NotifyFallback(err.Error())
		}
		return
	}

	sess := newSnipOverlaySession(h, res.Image, db, sf, wins)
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
}

func (h *snipOverlayHost) clearActive(sess *snipOverlaySession) {
	h.mu.Lock()
	if h.active == sess {
		h.active = nil
	}
	h.mu.Unlock()
}

// snipOverlaySession holds the state of a single F1 full-screen screen-mask snip & annotation session.
type snipOverlaySession struct {
	host       *snipOverlayHost
	win        *desktop.Window
	dispBounds image.Rectangle
	dispScale  float64
	windows    []screencap.DetectedWindow

	doc         *screencap.Document
	pal         screencap.PaletteConfig
	bmpMu       sync.Mutex
	renderedImg *image.NRGBA
	renderedBmp *ui.Bitmap

	canvasW float32
	canvasH float32

	// Hover & Loupe state
	mouseX       float32
	mouseY       float32
	hasMouse     bool
	showRGBMode  bool
	hoverWin     screencap.DetectedWindow
	hasHoverWin  bool
	statusBanner string

	// Selection state in logical canvas DIPs
	selLocked bool
	selRect   ui.Rect

	// Active pointer gesture state (repainted via canvasEl.Repaint without rebuilding widget nodes)
	gesture     snipGesture
	activeHdl   snipHandle
	pressX      float32
	pressY      float32
	currX       float32
	currY       float32
	origSel     ui.Rect
	dragAnnID   int
	lastMoveImg screencap.PointF
	drawPoints  []screencap.PointF

	// Active tool & floating on-spot text editor
	activeTool     screencap.ToolKind
	penSlot        int // 0=S, 1=M, 2=L
	filled         bool
	arrowStyle     screencap.ArrowStyle
	brushShape     screencap.BrushShape
	textEditing    bool
	textPosDIP     ui.Point
	textDraftSig   *ui.Signal[string]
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
	pal.ActiveSlot = 1
	rendered := doc.Render()
	return &snipOverlaySession{
		host:         host,
		dispBounds:   dispBounds,
		dispScale:    dispScale,
		windows:      wins,
		doc:          doc,
		pal:          pal,
		renderedImg:  rendered,
		renderedBmp:  ui.NewBitmap(rendered),
		canvasW:      float32(max(1, dispBounds.Dx())),
		canvasH:      float32(max(1, dispBounds.Dy())),
		activeTool:   screencap.ToolSelect,
		penSlot:      1,
		arrowStyle:   screencap.ArrowClassic,
		brushShape:   screencap.BrushRect,
		textDraftSig: ui.NewSignal(""),
		toolbarSig:   ui.NewSignal[uint64](1),
	}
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
	if ss.hasHoverWin {
		b := ss.hoverWin.Bounds
		return ui.Rect{X: float32(b.Min.X), Y: float32(b.Min.Y), W: float32(b.Dx()), H: float32(b.Dy())}
	}
	return ui.Rect{X: 0, Y: 0, W: ss.canvasW, H: ss.canvasH}
}

func (ss *snipOverlaySession) updateHoverWindow(x, y float32) {
	w, ok := screencap.HitTestWindow(ss.windows, int(x), int(y), int(ss.canvasW), int(ss.canvasH))
	ss.hoverWin = w
	ss.hasHoverWin = ok || (w.Bounds.Dx() > 0 && w.Bounds.Dy() > 0)
}

func (ss *snipOverlaySession) onHoverMove(x, y float32) {
	ss.mouseX = x
	ss.mouseY = y
	ss.hasMouse = true
	if !ss.selLocked && ss.gesture == gestureNone {
		ss.updateHoverWindow(x, y)
	}
}

func normalizeDIPRect(x0, y0, x1, y1, maxW, maxH float32, square bool) ui.Rect {
	dx := x1 - x0
	dy := y1 - y0
	if square {
		side := max(float32(math.Abs(float64(dx))), float32(math.Abs(float64(dy))))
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
	}
	lx := max(0, min(x0, x1))
	ly := max(0, min(y0, y1))
	rx := min(maxW, max(x0, x1))
	ry := min(maxH, max(y0, y1))
	return ui.Rect{X: lx, Y: ly, W: max(0, rx-lx), H: max(0, ry-ly)}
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

func applyHandleResize(orig ui.Rect, h snipHandle, dx, dy, maxW, maxH float32) ui.Rect {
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
	if r.W < 8 {
		r.W = 8
	}
	if r.H < 8 {
		r.H = 8
	}
	return r
}

func rectContains(r ui.Rect, x, y float32) bool {
	return x >= r.X && x <= r.X+r.W && y >= r.Y && y <= r.Y+r.H
}

func (ss *snipOverlaySession) commitPendingText() bool {
	if !ss.textEditing {
		return false
	}
	txt := strings.TrimSpace(ss.textDraftSig.Peek())
	ss.textEditing = false
	ss.textDraftSig.Set("")
	if txt == "" {
		return true
	}
	sx, _ := ss.imageScale()
	imgPt := ss.dipToImage(ss.textPosDIP.X, ss.textPosDIP.Y)
	col := ss.pal.ColorForTool(screencap.ToolText)
	ss.doc.Add(screencap.Annotation{
		Tool:         screencap.ToolText,
		X:            imgPt.X,
		Y:            imgPt.Y,
		Text:         txt,
		Color:        screencap.FromNRGBA(col),
		Filled:       ss.filled,
		FillColor:    screencap.RGBAJSON{R: 18, G: 22, B: 32, A: 225},
		OutlineColor: screencap.RGBAJSON{R: 0, G: 0, B: 0, A: 230},
		OutlineWidth: max(1, sx),
		FontScale:    max(2, int(math.Round(float64(ss.penSlot+2)*sx))),
	})
	ss.rebuildRenderedBitmap()
	return true
}

func (ss *snipOverlaySession) onCanvasPointer(ev ui.PointerEvent) (rebuildToolbar bool) {
	ss.mouseX = ev.X
	ss.mouseY = ev.Y
	ss.hasMouse = true

	switch ev.Kind {
	case ui.PointerPress:
		// Right-click: step back or exit overlay (classic screen-mask behavior).
		if ev.Button == 1 {
			if ss.textEditing {
				ss.textEditing = false
				ss.textDraftSig.Set("")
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

		// Double-click inside locked selection (in Select mode) finishes & copies immediately.
		if ss.selLocked && ev.Clicks >= 2 && ss.activeTool == screencap.ToolSelect && rectContains(ss.selRect, ev.X, ev.Y) {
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

		// 1. Always check the 8 outer selection resize handles first.
		if hdl := hitTestHandles(ss.selRect, ev.X, ev.Y); hdl != handleNone {
			ss.gesture = gestureResizeSel
			ss.activeHdl = hdl
			ss.pressX, ss.pressY = ev.X, ev.Y
			ss.origSel = ss.selRect
			return true
		}

		// 2. Inside locked selection: either select/move or draw direct annotation on screen!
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
				ss.textEditing = true
				ss.textPosDIP = ui.Point{X: ev.X, Y: ev.Y}
				ss.textDraftSig.Set("")
				return true
			}

			ss.gesture = gestureDrawAnn
			ss.pressX, ss.pressY = ev.X, ev.Y
			ss.currX, ss.currY = ev.X, ev.Y
			ss.drawPoints = []screencap.PointF{imgPt}
			return true
		}

		// 3. Clicking outside locked selection starts a fresh selection box when in Select mode.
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
		case gestureRubberBand:
			ss.currX, ss.currY = ev.X, ev.Y
			if math.Hypot(float64(ev.X-ss.pressX), float64(ev.Y-ss.pressY)) > 4 {
				ss.selLocked = true
				ss.selRect = normalizeDIPRect(ss.pressX, ss.pressY, ev.X, ev.Y, ss.canvasW, ss.canvasH, ev.Mods&ui.Shift != 0)
			}
		case gestureMoveSel:
			dx := ev.X - ss.pressX
			dy := ev.Y - ss.pressY
			nx := max(0, min(ss.origSel.X+dx, ss.canvasW-ss.origSel.W))
			ny := max(0, min(ss.origSel.Y+dy, ss.canvasH-ss.origSel.H))
			ss.selRect = ui.Rect{X: nx, Y: ny, W: ss.origSel.W, H: ss.origSel.H}
		case gestureResizeSel:
			ss.selRect = applyHandleResize(ss.origSel, ss.activeHdl, ev.X-ss.pressX, ev.Y-ss.pressY, ss.canvasW, ss.canvasH)
		case gestureMoveAnn:
			imgPt := ss.dipToImage(ev.X, ev.Y)
			dx := imgPt.X - ss.lastMoveImg.X
			dy := imgPt.Y - ss.lastMoveImg.Y
			if dx != 0 || dy != 0 {
				ss.doc.MoveBy(ss.dragAnnID, dx, dy)
				ss.lastMoveImg = imgPt
				ss.rebuildRenderedBitmap()
			}
		case gestureDrawAnn:
			// Clamp stroke inside the selected screen region so annotations stay clean.
			cx := max(ss.selRect.X, min(ev.X, ss.selRect.X+ss.selRect.W))
			cy := max(ss.selRect.Y, min(ev.Y, ss.selRect.Y+ss.selRect.H))
			ss.currX, ss.currY = cx, cy
			if ss.activeTool == screencap.ToolPencil || ss.activeTool == screencap.ToolPolyline || ss.activeTool == screencap.ToolEraser {
				ss.drawPoints = append(ss.drawPoints, ss.dipToImage(cx, cy))
			}
		}

	case ui.PointerCancel:
		ss.gesture = gestureNone
		ss.drawPoints = nil
		return true

	case ui.PointerRelease:
		if ss.gesture == gestureNone {
			return false
		}
		g := ss.gesture
		ss.gesture = gestureNone
		switch g {
		case gestureRubberBand:
			dist := math.Hypot(float64(ev.X-ss.pressX), float64(ev.Y-ss.pressY))
			if dist <= 4 {
				// Single click locks hovered window (or full screen fallback).
				ss.selRect = ss.effectiveTargetDIP()
				ss.selLocked = true
			} else {
				r := normalizeDIPRect(ss.pressX, ss.pressY, ev.X, ev.Y, ss.canvasW, ss.canvasH, ev.Mods&ui.Shift != 0)
				if r.W >= 8 && r.H >= 8 {
					ss.selRect = r
					ss.selLocked = true
				}
			}
			return true
		case gestureMoveSel, gestureResizeSel, gestureMoveAnn:
			return true
		case gestureDrawAnn:
			ss.commitDrawnAnnotation()
			return true
		}
	}
	return rebuildToolbar
}

func (ss *snipOverlaySession) penWidthDIP() float64 {
	switch ss.penSlot {
	case 0:
		return 2.0
	case 2:
		return 7.0
	default:
		return 4.0
	}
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

	if t == screencap.ToolEraser && len(ss.drawPoints) > 1 {
		// Commit eraser along dragged bounding box or stroke segments.
		minX, minY := p0.X, p0.Y
		maxX, maxY := p0.X, p0.Y
		for _, pt := range ss.drawPoints {
			minX = min(minX, pt.X)
			minY = min(minY, pt.Y)
			maxX = max(maxX, pt.X)
			maxY = max(maxY, pt.Y)
		}
		pad := ss.penWidthDIP() * 3 * sx
		ss.doc.Add(screencap.Annotation{
			Tool:  screencap.ToolEraser,
			X:     minX - pad,
			Y:     minY - pad,
			W:     (maxX - minX) + pad*2,
			H:     (maxY - minY) + pad*2,
			Color: screencap.FromNRGBA(col),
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
		FillColor:      screencap.FromNRGBA(col),
		StrokeWidth:    max(1.5, ss.penWidthDIP()*sx),
		CornerRadius:   12 * sx,
		Pattern:        screencap.PatternSolid,
		ArrowStyle:     ss.arrowStyle,
		ArrowDirection: screencap.ArrowForward,
		BrushShape:     ss.brushShape,
		Filled:         ss.filled,
		MosaicSize:     max(8, int(math.Round(12*sx))),
		BlurRadius:     max(5, int(math.Round(7*sx))),
		MagnifyZoom:    2.5,
	}
	if t == screencap.ToolMarker {
		ann.Color.A = 115
		ann.StrokeWidth = max(12, ss.penWidthDIP()*4.5*sx)
	}
	if t == screencap.ToolLine || t == screencap.ToolArrow {
		ann.Points = []screencap.PointF{p0, p1}
	} else if t == screencap.ToolPencil || t == screencap.ToolPolyline {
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
			ss.textDraftSig.Set("")
			return true, true
		}
		return false, false
	}

	if ev.Key == ui.KeyF2 || (modPrimary && ev.Key == ui.KeyT) {
		ss.commitPin()
		return true, false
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
			ss.commitCopy()
			return true, false
		case ui.KeyS:
			ss.commitSave()
			return true, false
		}
	}

	switch ev.Key {
	case ui.KeyEscape:
		if ss.gesture != gestureNone {
			ss.gesture = gestureNone
			ss.drawPoints = nil
			return true, true
		}
		ss.closeOverlay()
		return true, false
	case ui.KeyEnter:
		ss.commitCopy()
		return true, false
	case ui.KeyDelete, ui.KeyBackspace:
		if ss.doc.SelectedID != 0 && ss.doc.Delete(ss.doc.SelectedID) {
			ss.rebuildRenderedBitmap()
			return true, true
		}
	case ui.KeyTab:
		ss.showRGBMode = !ss.showRGBMode
		return true, false
	case ui.KeyC:
		if !modPrimary && ss.hasMouse {
			imgPt := ss.dipToImage(ss.mouseX, ss.mouseY)
			sample := screencap.SamplePixel(ss.doc.Base, int(imgPt.X), int(imgPt.Y))
			if sample.Valid {
				val := sample.Hex
				if ss.showRGBMode {
					val = sample.RGB
				}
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

func (ss *snipOverlaySession) cropFinalSelection() (*image.NRGBA, image.Rectangle) {
	_ = ss.commitPendingText()
	targetDIP := ss.effectiveTargetDIP()
	imgRect := ss.dipRectToImageRect(targetDIP)
	cropped := screencap.Crop(ss.doc.Render(), imgRect)
	screenRect := image.Rect(
		ss.dispBounds.Min.X+int(math.Round(float64(targetDIP.X))),
		ss.dispBounds.Min.Y+int(math.Round(float64(targetDIP.Y))),
		ss.dispBounds.Min.X+int(math.Round(float64(targetDIP.X+targetDIP.W))),
		ss.dispBounds.Min.Y+int(math.Round(float64(targetDIP.Y+targetDIP.H))),
	)
	if ss.host != nil && ss.host.deps.History != nil {
		_, _ = ss.host.deps.History.Record(cropped, screencap.ModeRegion, "snip-overlay", nil)
	}
	return cropped, screenRect
}

func (ss *snipOverlaySession) commitCopy() {
	cropped, screenRect := ss.cropFinalSelection()
	if data, err := screencap.EncodePNG(cropped); err == nil {
		_ = screencap.WriteImageToClipboard(cropped, data, desktop.Clipboard.WriteImage)
	}
	if ss.onTestComplete != nil {
		ss.onTestComplete("copy", cropped, screenRect)
	}
	ss.closeOverlay()
}

func (ss *snipOverlaySession) commitPin() {
	cropped, screenRect := ss.cropFinalSelection()
	if ss.host != nil && ss.host.deps.Pins != nil {
		it := ss.host.deps.Pins.AddImagePinAt(
			fmt.Sprintf("%dx%d", cropped.Bounds().Dx(), cropped.Bounds().Dy()),
			cropped,
			screenRect.Min.X,
			screenRect.Min.Y,
			max(48, screenRect.Dx()),
			max(36, screenRect.Dy()),
		)
		if ss.host.deps.PinWindows != nil {
			ss.host.deps.PinWindows.OpenOrSyncPin(it)
		}
	}
	if ss.onTestComplete != nil {
		ss.onTestComplete("pin", cropped, screenRect)
	}
	ss.closeOverlay()
}

func (ss *snipOverlaySession) commitSave() {
	cropped, screenRect := ss.cropFinalSelection()
	dir := ""
	if ss.host != nil && ss.host.deps.SaveDir != nil {
		dir = ss.host.deps.SaveDir()
	}
	outPath, err := screencap.SaveImage(cropped, dir, "Capture_{date}_{time}_{w}x{h}", "png")
	if err == nil && ss.host != nil && ss.host.deps.NotifyFallback != nil {
		ss.host.deps.NotifyFallback(i18n.T("截图已保存至 ", "Saved screenshot to ") + outPath)
	}
	if ss.onTestComplete != nil {
		ss.onTestComplete("save", cropped, screenRect)
	}
	ss.closeOverlay()
}

func (ss *snipOverlaySession) runQuickOCR() {
	cropped, _ := ss.cropFinalSelection()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		res, err := screencap.ExtractText(ctx, cropped, "")
		if err == nil && strings.TrimSpace(res.Text) != "" && ss.host != nil && ss.host.deps.CopyText != nil {
			ss.host.deps.CopyText(res.Text)
		}
	}()
	ss.closeOverlay()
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
	// Top strip
	if targetScr.Y > r.Y {
		p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: targetScr.Y - r.Y}, maskCol, 0)
	}
	// Bottom strip
	botY := targetScr.Y + targetScr.H
	if botY < r.Y+r.H {
		p.Fill(ui.Rect{X: r.X, Y: botY, W: r.W, H: (r.Y + r.H) - botY}, maskCol, 0)
	}
	// Left strip
	midH := max(0, targetScr.H)
	if targetScr.X > r.X && midH > 0 {
		p.Fill(ui.Rect{X: r.X, Y: targetScr.Y, W: targetScr.X - r.X, H: midH}, maskCol, 0)
	}
	// Right strip
	rightX := targetScr.X + targetScr.W
	if rightX < r.X+r.W && midH > 0 {
		p.Fill(ui.Rect{X: rightX, Y: targetScr.Y, W: (r.X + r.W) - rightX, H: midH}, maskCol, 0)
	}

	// 2. Crisp Selection Border & 8 Resize Handles
	accent := s.Palette.Accent
	p.Border(targetScr, accent, 2, 0)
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

	// 3. Selected existing annotation frame
	if sel := ss.doc.Selected(); sel != nil {
		sx, sy := ss.imageScale()
		if sx > 0 && sy > 0 {
			ax := r.X + float32(sel.X/sx)
			ay := r.Y + float32(sel.Y/sy)
			aw := float32(sel.W / sx)
			ah := float32(sel.H / sy)
			if aw < 0 {
				ax += aw
				aw = -aw
			}
			if ah < 0 {
				ay += ah
				ah = -ah
			}
			p.StrokeDashed(ui.Rect{X: ax, Y: ay, W: max(8, aw), H: max(8, ah)}, accent, 0, 1.5)
		}
	}

	// 4. Live In-Progress Annotation Stroke Preview (Zero-Lag GPU Feedback While Dragging)
	if ss.gesture == gestureDrawAnn {
		ss.drawLiveAnnotationPreview(p, r)
	}

	// 5. Top-Left Size & Window Title Badge on Target
	imgR := ss.dipRectToImageRect(target)
	dimText := fmt.Sprintf("%d × %d px", imgR.Dx(), imgR.Dy())
	if !ss.selLocked && ss.hasHoverWin && ss.hoverWin.Title != "" {
		title := ss.hoverWin.Title
		if len([]rune(title)) > 28 {
			title = string([]rune(title)[:28]) + "…"
		}
		dimText += " · " + title
	}
	if ss.statusBanner != "" {
		dimText += " · " + ss.statusBanner
	}
	lblLayout := p.ShapeText(dimText, s.Of(s.FontSize(11), s.FontWeight(s.Semibold)), 520)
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

	// 6. Live Pixel Magnifier Loupe (shown while picking window/region or adjusting handle)
	if ss.hasMouse && (!ss.selLocked || ss.gesture == gestureRubberBand || ss.gesture == gestureResizeSel) && bmp != nil {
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
		p.Border(box, sc, w, rad)
	case screencap.ToolEllipse:
		rad := min(box.W, box.H) * 0.5
		if ss.filled {
			p.Fill(box, s.RGBA(c.R, c.G, c.B, 0.35), rad)
		}
		p.Border(box, sc, w, rad)
	case screencap.ToolMarker:
		p.Fill(box, s.RGBA(c.R, c.G, c.B, 0.42), 0)
	case screencap.ToolMosaic, screencap.ToolBlur, screencap.ToolMagnify, screencap.ToolEraser:
		p.StrokeDashed(box, s.Palette.Accent, 0, 1.5)
	case screencap.ToolLine, screencap.ToolArrow:
		p.Line(x0, y0, x1, y1, w, sc)
	case screencap.ToolPencil, screencap.ToolPolyline:
		if len(ss.drawPoints) >= 2 {
			sx, sy := ss.imageScale()
			if sx > 0 && sy > 0 {
				pts := make([][2]float32, len(ss.drawPoints))
				for i, pt := range ss.drawPoints {
					pts[i] = [2]float32{r.X + float32(pt.X/sx), r.Y + float32(pt.Y/sy)}
				}
				p.StrokePolyline(pts, w, sc)
			}
		}
	}
}

func (ss *snipOverlaySession) drawMagnifierLoupe(p *ui.Painter, r ui.Rect, bmp *ui.Bitmap) {
	const loupeW = float32(154)
	const loupeGridH = float32(110)
	const loupeTotalH = float32(172)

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
	const radiusPx = 5
	srcRect := ui.Rect{
		X: float32(max(0, ix-radiusPx)),
		Y: float32(max(0, iy-radiusPx)),
		W: 11,
		H: 11,
	}
	gridRect := ui.Rect{X: lx + 2, Y: ly + 2, W: loupeW - 4, H: loupeGridH}
	p.ImageRegion(bmp, srcRect, gridRect)

	// Center crosshair inside the zoomed pixel preview
	cx := gridRect.X + gridRect.W*0.5
	cy := gridRect.Y + gridRect.H*0.5
	p.Line(gridRect.X, cy, gridRect.X+gridRect.W, cy, 1, s.Palette.Accent)
	p.Line(cx, gridRect.Y, cx, gridRect.Y+gridRect.H, 1, s.Palette.Accent)

	sample := screencap.SamplePixel(ss.doc.Base, ix, iy)
	colStr := sample.Hex
	if ss.showRGBMode {
		colStr = sample.RGB
	}
	swR := ui.Rect{X: lx + 8, Y: ly + loupeGridH + 8, W: 14, H: 14}
	p.Fill(swR, s.RGB(sample.RGBA.R, sample.RGBA.G, sample.RGBA.B), 0)
	p.Border(swR, s.RGB(220, 224, 232), 1, 0)

	line1 := p.ShapeText(fmt.Sprintf("%s  (%d, %d)", colStr, sample.X, sample.Y), s.Of(s.FontSize(11), s.FontWeight(s.Semibold)), loupeW-30)
	if line1 != nil {
		p.Text(line1, lx+28, ly+loupeGridH+8, s.RGB(245, 247, 250))
	}
	hint := i18n.T("C 复制色值 · F2 直接贴图", "C Copy Color · F2 Pin")
	line2 := p.ShapeText(hint, s.Of(s.FontSize(10)), loupeW-16)
	if line2 != nil {
		p.Text(line2, lx+8, ly+loupeGridH+30, s.RGB(168, 176, 194))
	}
}

// --- Floating In-Place Screen Toolbar & On-Spot Text Input ---

func (ss *snipOverlaySession) computeToolbarPlacement(hasStyleRow bool) (rightInset, topY float32) {
	const estW = float32(870)
	tbH := float32(40)
	if hasStyleRow {
		tbH = 74
	}
	sel := ss.selRect
	// Align right edge of toolbar flush with right edge of selection, clamped inside [8 .. canvasW-8].
	rightInset = ss.canvasW - (sel.X + sel.W)
	maxRight := max(8, ss.canvasW-estW-8)
	rightInset = max(8, min(rightInset, maxRight))

	y := sel.Y + sel.H + 8
	if y+tbH > ss.canvasH-8 {
		y = sel.Y - tbH - 8
	}
	if y < 8 {
		y = max(8, min(sel.Y+sel.H-tbH-10, ss.canvasH-tbH-8))
	}
	return rightInset, y
}

func (ss *snipOverlaySession) renderFloatingOverlays() {
	if !ss.selLocked || ss.gesture != gestureNone {
		return
	}

	// 1. On-Spot Floating Text Box placed directly at the clicked screen point
	if ss.textEditing {
		tx := max(8, min(ss.textPosDIP.X, ss.canvasW-230))
		ty := max(8, min(ss.textPosDIP.Y, ss.canvasH-40))
		ui.Row().Style(
			s.Position(s.Absolute), s.Left(tx), s.Top(ty),
			s.Direction(s.Horizontal), s.Padding(4, 6), s.Gap(4), s.Align(s.Center),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Radius(0),
		).Children(func() {
			ui.TextInput(ss.textDraftSig).
				Placeholder(i18n.T("输入标注文字…", "Type label…")).
				AutoFocus().
				Style(s.Width(160), s.Height(26), uikit.SquareInput)
			uikit.PrimaryButtonSM(i18n.T("确定", "OK"), func() {
				ss.commitPendingText()
				ss.requestRepaint()
				ss.bumpToolbar()
			})
		})
	}

	// 2. Floating Screen-Mask Annotation & Commit Toolbar
	hasStyleRow := ss.activeTool != screencap.ToolSelect && ss.activeTool != screencap.ToolMosaic && ss.activeTool != screencap.ToolBlur && ss.activeTool != screencap.ToolMagnify && ss.activeTool != screencap.ToolEraser
	tbRight, tbY := ss.computeToolbarPlacement(hasStyleRow)

	ui.Column().Style(
		s.Position(s.Absolute), s.Right(tbRight), s.Top(tbY), s.MaxWidth(max(320, ss.canvasW-16)),
		s.Gap(4), s.Padding(5, 7),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong), s.Radius(0),
	).Children(func() {
		// Primary Tool + Action Strip
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(3), s.Align(s.Center), s.Wrap(true)).Children(func() {
			tools := []struct {
				k  screencap.ToolKind
				zh string
				en string
			}{
				{screencap.ToolSelect, "移动", "Move"},
				{screencap.ToolRect, "矩形", "Rect"},
				{screencap.ToolEllipse, "椭圆", "Oval"},
				{screencap.ToolArrow, "箭头", "Arrow"},
				{screencap.ToolLine, "直线", "Line"},
				{screencap.ToolPencil, "画笔", "Pen"},
				{screencap.ToolMarker, "荧光", "Mark"},
				{screencap.ToolMosaic, "马赛克", "Mosaic"},
				{screencap.ToolBlur, "模糊", "Blur"},
				{screencap.ToolNumber, "序号", "123"},
				{screencap.ToolText, "文字", "Text"},
				{screencap.ToolEraser, "橡皮", "Erase"},
			}
			for _, item := range tools {
				tk := item.k
				uikit.ChipButton(i18n.T(item.zh, item.en), "", ss.activeTool == tk, func() {
					_ = ss.commitPendingText()
					ss.activeTool = tk
					ss.requestRepaint()
					ss.bumpToolbar()
				})
			}

			uikit.Button(button.Options{
				Label:          "↶",
				Variant:        button.VariantGhost,
				Size:           button.SizeSM,
				Disabled:       !ss.doc.CanUndo(),
				DisabledReason: i18n.T("无撤销项 (Ctrl+Z)", "Nothing to undo"),
				OnClick: func() {
					if ss.doc.Undo() {
						ss.rebuildRenderedBitmap()
						ss.requestRepaint()
						ss.bumpToolbar()
					}
				},
			})
			uikit.Button(button.Options{
				Label:          "↷",
				Variant:        button.VariantGhost,
				Size:           button.SizeSM,
				Disabled:       !ss.doc.CanRedo(),
				DisabledReason: i18n.T("无重做项 (Ctrl+Y)", "Nothing to redo"),
				OnClick: func() {
					if ss.doc.Redo() {
						ss.rebuildRenderedBitmap()
						ss.requestRepaint()
						ss.bumpToolbar()
					}
				},
			})

			uikit.SecondaryButtonSM(i18n.T("贴图 F2", "Pin F2"), ss.commitPin)
			uikit.SecondaryButtonSM(i18n.T("保存", "Save"), ss.commitSave)
			uikit.ChipButton("OCR", i18n.T("识别文字并复制", "Extract text"), false, ss.runQuickOCR)
			uikit.DangerButtonSM("×", ss.closeOverlay)
			uikit.PrimaryButtonSM(i18n.T("✓ 复制", "✓ Copy"), ss.commitCopy)
		})

		// Contextual Pen Width / Fill / Color Strip (auto-expands when drawing tool is active)
		if hasStyleRow {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(4), s.Align(s.Center)).Children(func() {
				for idx, lbl := range []string{"S", "M", "L"} {
					slot := idx
					uikit.ChipButton(lbl, "", ss.penSlot == slot, func() {
						ss.penSlot = slot
						ss.bumpToolbar()
					})
				}
				if ss.activeTool == screencap.ToolRect || ss.activeTool == screencap.ToolEllipse || ss.activeTool == screencap.ToolText {
					uikit.ChipButton(i18n.T("填充", "Fill"), "", ss.filled, func() {
						ss.filled = !ss.filled
						ss.bumpToolbar()
					})
				}
				activeCol := ss.pal.ColorForTool(ss.activeTool)
				for _, sw := range ss.pal.Swatches {
					c := sw.ToNRGBA()
					isCur := c.R == activeCol.R && c.G == activeCol.G && c.B == activeCol.B
					bw := float32(1)
					bc := s.Palette.Border
					if isCur {
						bw = 2
						bc = s.Palette.Accent
					}
					ui.Box().Style(
						s.Width(20), s.Height(20), s.Radius(0),
						s.Background(s.RGB(c.R, c.G, c.B)),
						s.BorderWidth(bw), s.BorderColor(bc),
					).OnClick(func() {
						ss.pal.SetToolColor(ss.activeTool, c)
						ss.bumpToolbar()
					})
				}
			})
		}
	})
}

func (ss *snipOverlaySession) buildView() func() {
	return func() {
		uikit.ApplyRootSurface(ui.Current(), false)
		var canvasEl ui.Element
		ui.Box().
			OnKey(func(ev ui.KeyEvent) bool {
				handled, rebuildToolbar := ss.onKey(ev)
				if handled {
					canvasEl.Repaint()
					if rebuildToolbar {
						ss.bumpToolbar()
					}
				}
				return handled
			}).
			Style(uikit.PageFill, s.Position(s.Relative), s.Overflow(s.Clip), s.Radius(0)).
			Children(func() {
				canvasEl = ui.Box().
					Label("Snip Screen Mask Canvas").
					Focusable().
					AutoFocus().
					OnPointerMove(func(x, y float32) {
						ss.onHoverMove(x, y)
						canvasEl.Repaint()
					}).
					OnPointer(func(ev ui.PointerEvent) {
						rebuildToolbar := ss.onCanvasPointer(ev)
						canvasEl.Repaint()
						if rebuildToolbar {
							ss.bumpToolbar()
						}
					}).
					Draw(func(p *ui.Painter, r ui.Rect) {
						ss.drawCanvas(p, r)
					}).
					Style(s.Width(s.Fill), s.Height(s.Fill), s.Cursor(s.CursorCrosshair), s.Radius(0))
				ss.bindRepaint(func() { canvasEl.Repaint() })

				ui.Dynamic(func() {
					_ = i18n.LangSignal.Get()
					_ = ss.toolbarSig.Get()
					ss.renderFloatingOverlays()
				})
			})
	}
}
