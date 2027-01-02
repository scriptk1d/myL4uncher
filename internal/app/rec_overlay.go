package app

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"log"
	"math"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	pkgrec "github.com/scriptk1d/myL4uncher/pkg/screenrec"
	"github.com/scriptk1d/nothing/components"
	"github.com/scriptk1d/nothing/desktop"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

const (
	recOverlayToolbarH      = 34
	recOverlayToolbarTotalH = 74
	recOverlayWindowTitle   = "Live Recording Annotations"
)

// safeRecover logs any unexpected Go panic in UI or worker callbacks without crashing the host process.
func safeRecover(scope string) {
	if r := recover(); r != nil {
		log.Printf("myL4uncher recovered panic in %s: %v", scope, r)
	}
}

var recOverlayPalette = []color.NRGBA{
	{R: 239, G: 68, B: 68, A: 255},   // Red
	{R: 249, G: 115, B: 22, A: 255},  // Orange
	{R: 250, G: 204, B: 21, A: 255},  // Yellow
	{R: 34, G: 197, B: 94, A: 255},   // Green
	{R: 20, G: 184, B: 166, A: 255},  // Teal
	{R: 56, G: 189, B: 248, A: 255},  // Sky
	{R: 59, G: 130, B: 246, A: 255},  // Blue
	{R: 168, G: 85, B: 247, A: 255},  // Purple
	{R: 248, G: 250, B: 252, A: 255}, // White
	{R: 24, G: 24, B: 37, A: 255},    // Ink
}

// recOverlayHost manages an always-on-top frameless transparent desktop annotation window
// (supporting both full-screen and movable windowed modes) that reuses the screenshot annotation
// engine (freehand/rect/ellipse real pixel mosaic, blur, magnifier, text, shapes, arrows, numbers).
type recOverlayHost struct {
	layer *pkgrec.LiveAnnotationLayer

	mu              sync.Mutex
	win             *desktop.Window
	canvasReady     bool
	canvasEl        ui.Element
	repaintPending  bool
	bgSnapMu        sync.RWMutex
	bgSnap          *image.NRGBA
	bgBmp           *ui.Bitmap
	drawCache       *uikit.RecDrawCache
	revSig          *ui.Signal[uint64]
	toolSig         *ui.Signal[screencap.ToolKind]
	colorSig        *ui.Signal[color.NRGBA]
	opacityPctSig   *ui.Signal[int]
	strokeWidthSig  *ui.Signal[float64]
	brushDiamSig    *ui.Signal[float64]
	numberDiamSig   *ui.Signal[float64]
	mosaicSizeSig   *ui.Signal[int]
	blurRadiusSig   *ui.Signal[int]
	magnifyZoomSig  *ui.Signal[float64]
	textFontSig     *ui.Signal[float64]
	textBoldSig     *ui.Signal[bool]
	filledSig       *ui.Signal[bool]
	patternSig      *ui.Signal[screencap.StrokePattern]
	arrowStyleSig   *ui.Signal[screencap.ArrowStyle]
	arrowDirSig     *ui.Signal[screencap.ArrowDirection]
	markerShapeSig  *ui.Signal[screencap.BrushShape]
	effectShapeSig  *ui.Signal[screencap.BrushShape]
	magnifyShapeSig *ui.Signal[screencap.BrushShape]
	numberStyleSig  *ui.Signal[screencap.NumberStyle]
	fullscreenSig   *ui.Signal[bool]
	clickThroughSig *ui.Signal[bool]

	// Inline floating text input state (isolated in its own reactive island to preserve IME).
	textEditing  bool
	textPosDIP   ui.Point
	textPosNorm  screencap.PointF
	textDraftSig *ui.Signal[string]
	textEditSig  *ui.Signal[uint64]

	dragging   bool
	hasHover   bool
	hoverX     float32
	hoverY     float32
	dragStart  screencap.PointF
	dragCurr   screencap.PointF
	dragPoints []screencap.PointF
	lastRect   ui.Rect

	onVisibleChange func(bool)
}

func newRecOverlayHost(layer *pkgrec.LiveAnnotationLayer) *recOverlayHost {
	return &recOverlayHost{
		layer:           layer,
		drawCache:       uikit.NewRecDrawCache(),
		revSig:          ui.NewSignal[uint64](1),
		toolSig:         ui.NewSignal(screencap.ToolPencil),
		colorSig:        ui.NewSignal(recOverlayPalette[0]),
		opacityPctSig:   ui.NewSignal(100),
		strokeWidthSig:  ui.NewSignal(4.0),
		brushDiamSig:    ui.NewSignal(24.0),
		numberDiamSig:   ui.NewSignal(24.0),
		mosaicSizeSig:   ui.NewSignal(14),
		blurRadiusSig:   ui.NewSignal(8),
		magnifyZoomSig:  ui.NewSignal(2.4),
		textFontSig:     ui.NewSignal(22.0),
		textBoldSig:     ui.NewSignal(false),
		filledSig:       ui.NewSignal(false),
		patternSig:      ui.NewSignal(screencap.PatternSolid),
		arrowStyleSig:   ui.NewSignal(screencap.ArrowClassic),
		arrowDirSig:     ui.NewSignal(screencap.ArrowForward),
		markerShapeSig:  ui.NewSignal(screencap.BrushFreehand),
		effectShapeSig:  ui.NewSignal(screencap.BrushFreehand),
		magnifyShapeSig: ui.NewSignal(screencap.BrushEllipse),
		numberStyleSig:  ui.NewSignal(screencap.NumberFilledCircle),
		fullscreenSig:   ui.NewSignal(true),
		clickThroughSig: ui.NewSignal(false),
		textDraftSig:    ui.NewSignal(""),
		textEditSig:     ui.NewSignal[uint64](1),
	}
}

// SetBackdrop updates the live desktop pixel snapshot used by real Mosaic, Blur, and GPU Magnify overlays.
func (h *recOverlayHost) SetBackdrop(img *image.NRGBA) {
	if h == nil {
		return
	}
	var bmp *ui.Bitmap
	if img != nil {
		bmp = ui.NewBitmap(img)
		srcRef := img
		bmp.ReleasePixelsWith(func() (image.Image, error) { return srcRef, nil })
	}
	h.bgSnapMu.Lock()
	h.bgSnap = img
	h.bgBmp = bmp
	h.bgSnapMu.Unlock()
	if h.drawCache != nil {
		h.drawCache.Invalidate()
	}
}

func (h *recOverlayHost) currentBackdrop() (*image.NRGBA, *ui.Bitmap) {
	if h == nil {
		return nil, nil
	}
	h.bgSnapMu.RLock()
	img := h.bgSnap
	bmp := h.bgBmp
	h.bgSnapMu.RUnlock()
	return img, bmp
}

func (h *recOverlayHost) captureBackdropSnapshot(disp desktop.Display) *image.NRGBA {
	db := image.Rect(disp.Bounds.X, disp.Bounds.Y, disp.Bounds.X+disp.Bounds.Width, disp.Bounds.Y+disp.Bounds.Height)
	scale := disp.ScaleFactor
	if scale <= 0 {
		scale = 1.0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	res, err := screencap.Capture(ctx, screencap.CaptureOptions{
		Mode:          screencap.ModeFullScreen,
		DisplayBounds: db,
		ScaleFactor:   scale,
	})
	if err != nil || res == nil || res.Image == nil {
		return nil
	}
	return res.Image
}

// RefreshBackdrop briefly hides the live overlay, captures fresh desktop pixels underneath,
// and restores the overlay so real Mosaic / Blur / Magnify stay synced with screen changes.
func (h *recOverlayHost) RefreshBackdrop() {
	if h == nil {
		return
	}
	go func() {
		defer safeRecover("recOverlayHost.RefreshBackdrop")
		var disp desktop.Display
		desktop.RunOnMain(func() {
			defer safeRecover("recOverlayHost.RefreshBackdrop.hide")
			disp = desktop.Screen.DisplayNearestPoint(desktop.Screen.CursorScreenPoint())
			if disp.Bounds.Width <= 0 || disp.Bounds.Height <= 0 {
				disp = desktop.Screen.PrimaryDisplay()
			}
			h.mu.Lock()
			w := h.win
			h.mu.Unlock()
			if w != nil && !w.IsDestroyed() {
				w.Hide()
			}
		})
		time.Sleep(80 * time.Millisecond)
		img := h.captureBackdropSnapshot(disp)
		if img != nil {
			h.SetBackdrop(img)
		}
		desktop.RunOnMain(func() {
			defer safeRecover("recOverlayHost.RefreshBackdrop.show")
			h.mu.Lock()
			w := h.win
			ready := h.canvasReady
			el := h.canvasEl
			h.mu.Unlock()
			if w != nil && !w.IsDestroyed() {
				w.Show()
				if ready {
					el.Repaint()
				}
			}
			h.revSig.Set(h.revSig.Peek() + 1)
		})
	}()
}

func (h *recOverlayHost) brushShapeFor(tool screencap.ToolKind) screencap.BrushShape {
	switch tool {
	case screencap.ToolMarker:
		return h.markerShapeSig.Peek()
	case screencap.ToolMosaic, screencap.ToolBlur:
		return h.effectShapeSig.Peek()
	case screencap.ToolMagnify:
		return h.magnifyShapeSig.Peek()
	default:
		return screencap.BrushRect
	}
}

func (h *recOverlayHost) isFreehandTool(tool screencap.ToolKind) bool {
	if tool == screencap.ToolPencil {
		return true
	}
	if tool == screencap.ToolMarker || tool == screencap.ToolMosaic || tool == screencap.ToolBlur {
		return h.brushShapeFor(tool) == screencap.BrushFreehand
	}
	return false
}

func (h *recOverlayHost) effectiveColor() color.NRGBA {
	c := h.colorSig.Peek()
	pct := clampInt(h.opacityPctSig.Peek(), 20, 100)
	c.A = uint8(clampInt(int(math.Round(255.0*float64(pct)/100.0)), 25, 255))
	return c
}

// adjustActiveSize steplessly adjusts the active tool's stroke width, brush size, zoom, font size, number diameter, or effect intensity.
func (h *recOverlayHost) adjustActiveSize(delta int) bool {
	if h == nil || delta == 0 {
		return false
	}
	step := float64(delta)
	switch h.toolSig.Peek() {
	case screencap.ToolNumber:
		cur := h.numberDiamSig.Peek()
		next := max(14.0, min(64.0, cur+step*2.0))
		if next == cur {
			return false
		}
		h.numberDiamSig.Set(next)
		return true
	case screencap.ToolMosaic:
		curM := h.mosaicSizeSig.Peek()
		nextM := clampInt(curM+delta*2, 6, 40)
		curB := h.brushDiamSig.Peek()
		nextB := max(10.0, min(120.0, curB+step*4.0))
		if nextM == curM && nextB == curB {
			return false
		}
		h.mosaicSizeSig.Set(nextM)
		h.brushDiamSig.Set(nextB)
		return true
	case screencap.ToolBlur:
		curR := h.blurRadiusSig.Peek()
		nextR := clampInt(curR+delta*2, 2, 24)
		curB := h.brushDiamSig.Peek()
		nextB := max(10.0, min(120.0, curB+step*4.0))
		if nextR == curR && nextB == curB {
			return false
		}
		h.blurRadiusSig.Set(nextR)
		h.brushDiamSig.Set(nextB)
		return true
	case screencap.ToolMagnify:
		cur := h.magnifyZoomSig.Peek()
		next := math.Round((cur+step*0.2)*10) / 10
		next = max(1.2, min(8.0, next))
		if next == cur {
			return false
		}
		h.magnifyZoomSig.Set(next)
		return true
	case screencap.ToolText:
		cur := h.textFontSig.Peek()
		next := max(12.0, min(96.0, cur+step*2.0))
		if next == cur {
			return false
		}
		h.textFontSig.Set(next)
		return true
	default:
		cur := h.strokeWidthSig.Peek()
		inc := 1.0
		if cur >= 10 || (cur == 10 && delta > 0) {
			inc = 2.0
		}
		next := max(1.0, min(48.0, cur+step*inc))
		if next == cur {
			return false
		}
		h.strokeWidthSig.Set(next)
		return true
	}
}

func (h *recOverlayHost) activeSizeLabel() string {
	switch h.toolSig.Peek() {
	case screencap.ToolNumber:
		return fmt.Sprintf("Ø%.0f", h.numberDiamSig.Peek())
	case screencap.ToolMosaic:
		return fmt.Sprintf("%dpx", h.mosaicSizeSig.Peek())
	case screencap.ToolBlur:
		return fmt.Sprintf("%dpx", h.blurRadiusSig.Peek())
	case screencap.ToolMagnify:
		return fmt.Sprintf("%.1f×", h.magnifyZoomSig.Peek())
	case screencap.ToolText:
		return fmt.Sprintf("%.0fpx", h.textFontSig.Peek())
	default:
		return fmt.Sprintf("%.0fpx", h.strokeWidthSig.Peek())
	}
}

func (h *recOverlayHost) applySizePreset(px float64) {
	switch h.toolSig.Peek() {
	case screencap.ToolNumber:
		h.numberDiamSig.Set(max(16.0, min(56.0, px*2.6+12)))
	case screencap.ToolMosaic:
		h.mosaicSizeSig.Set(clampInt(int(px*2.0+6), 6, 40))
		h.brushDiamSig.Set(max(12.0, min(96.0, px*4.5+8)))
	case screencap.ToolBlur:
		h.blurRadiusSig.Set(clampInt(int(px*1.3+3), 2, 24))
		h.brushDiamSig.Set(max(12.0, min(96.0, px*4.5+8)))
	case screencap.ToolMagnify:
		h.magnifyZoomSig.Set(max(1.4, min(6.0, 1.4+px*0.25)))
	case screencap.ToolText:
		h.textFontSig.Set(max(14.0, min(72.0, px*3.0+10)))
	default:
		h.strokeWidthSig.Set(max(1.0, min(48.0, px)))
	}
}

func (h *recOverlayHost) adjustOpacity(deltaPct int) {
	cur := h.opacityPctSig.Peek()
	next := clampInt(cur+deltaPct, 20, 100)
	h.opacityPctSig.Set(next)
}

func (h *recOverlayHost) openTextEditor(dipPos ui.Point, normPos screencap.PointF) {
	h.textPosDIP = dipPos
	h.textPosNorm = normPos
	h.textEditing = true
	h.textDraftSig.Set("")
	h.textEditSig.Set(h.textEditSig.Peek() + 1)
}

func (h *recOverlayHost) cancelTextEditor() {
	if !h.textEditing {
		return
	}
	h.textEditing = false
	h.textDraftSig.Set("")
	h.textEditSig.Set(h.textEditSig.Peek() + 1)
}

func (h *recOverlayHost) commitPendingText() bool {
	if !h.textEditing {
		return false
	}
	txt := strings.TrimSpace(h.textDraftSig.Peek())
	h.textEditing = false
	h.textDraftSig.Set("")
	h.textEditSig.Set(h.textEditSig.Peek() + 1)
	if txt == "" || h.layer == nil {
		return true
	}
	col := h.effectiveColor()
	h.layer.AddNormalized(screencap.Annotation{
		Tool:         screencap.ToolText,
		X:            h.textPosNorm.X,
		Y:            h.textPosNorm.Y,
		Text:         txt,
		Color:        screencap.FromNRGBA(col),
		FillColor:    screencap.FromNRGBA(color.NRGBA{R: 18, G: 22, B: 32, A: 225}),
		OutlineColor: screencap.FromNRGBA(color.NRGBA{R: 0, G: 0, B: 0, A: 230}),
		OutlineWidth: 1,
		Filled:       h.filledSig.Peek(),
		FontSizePx:   h.textFontSig.Peek(),
		TextBold:     h.textBoldSig.Peek(),
	})
	return true
}

func (h *recOverlayHost) buildStyledAnnotation(tool screencap.ToolKind, start, curr screencap.PointF, pts []screencap.PointF) screencap.Annotation {
	col := h.effectiveColor()
	sh := h.brushShapeFor(tool)
	ann := screencap.Annotation{
		Tool:           tool,
		X:              start.X,
		Y:              start.Y,
		W:              curr.X - start.X,
		H:              curr.Y - start.Y,
		Color:          screencap.FromNRGBA(col),
		StrokeWidth:    h.strokeWidthSig.Peek(),
		CornerRadius:   12,
		Pattern:        h.patternSig.Peek(),
		ArrowStyle:     h.arrowStyleSig.Peek(),
		ArrowDirection: h.arrowDirSig.Peek(),
		BrushShape:     sh,
		Filled:         h.filledSig.Peek(),
		MosaicSize:     h.mosaicSizeSig.Peek(),
		BlurRadius:     h.blurRadiusSig.Peek(),
		MagnifyZoom:    h.magnifyZoomSig.Peek(),
		NumberStyle:    h.numberStyleSig.Peek(),
	}
	switch tool {
	case screencap.ToolLine, screencap.ToolArrow:
		ann.Points = []screencap.PointF{start, curr}
	case screencap.ToolPencil:
		ann.Points = append([]screencap.PointF(nil), pts...)
	case screencap.ToolMarker:
		if sh == screencap.BrushFreehand {
			ann.Points = append([]screencap.PointF(nil), pts...)
		}
	case screencap.ToolMosaic, screencap.ToolBlur:
		if sh == screencap.BrushFreehand {
			ann.Points = append([]screencap.PointF(nil), pts...)
			ann.StrokeWidth = max(12.0, h.brushDiamSig.Peek())
		}
	case screencap.ToolNumber:
		ann.StrokeWidth = h.numberDiamSig.Peek()
		ann.FontScale = 2
	}
	return ann
}

func (h *recOverlayHost) applyFullscreenMain(w *desktop.Window, full bool) {
	if w == nil || w.IsDestroyed() {
		return
	}
	defer safeRecover("recOverlayHost.applyFullscreenMain")
	disp := desktop.Screen.DisplayNearestPoint(desktop.Screen.CursorScreenPoint())
	if disp.Bounds.Width <= 0 || disp.Bounds.Height <= 0 {
		disp = desktop.Screen.PrimaryDisplay()
	}
	if full {
		if disp.Bounds.Width > 0 && disp.Bounds.Height > 0 {
			w.SetPosition(disp.Bounds.X, disp.Bounds.Y)
			w.SetSize(disp.Bounds.Width, disp.Bounds.Height)
		}
		w.SetFullScreen(true)
		w.SetAlwaysOnTop(true)
	} else {
		w.SetFullScreen(false)
		w.SetSize(960, 580)
		if disp.Bounds.Width > 0 && disp.Bounds.Height > 0 {
			cx := disp.Bounds.X + max(0, (disp.Bounds.Width-960)/2)
			cy := disp.Bounds.Y + max(0, (disp.Bounds.Height-580)/2)
			w.SetPosition(cx, cy)
		}
		w.SetAlwaysOnTop(true)
	}
	if h.clickThroughSig.Peek() {
		h.applyClickThrough(w, true)
	}
}

// ToggleFullscreen switches the live recording annotation overlay between full-screen and floating windowed mode.
func (h *recOverlayHost) ToggleFullscreen() {
	if h == nil {
		return
	}
	desktop.RunOnMain(func() {
		defer safeRecover("recOverlayHost.ToggleFullscreen")
		next := !h.fullscreenSig.Peek()
		h.fullscreenSig.Set(next)
		h.mu.Lock()
		w := h.win
		h.mu.Unlock()
		h.applyFullscreenMain(w, next)
		h.revSig.Set(h.revSig.Peek() + 1)
	})
}

// Repaint requests a non-blocking coalesced repaint of the live recording overlay window if open.
// Safe to call from any goroutine or from inside GTK pointer/key handlers without deadlocking.
func (h *recOverlayHost) Repaint() {
	if h == nil {
		return
	}
	h.mu.Lock()
	w := h.win
	if w == nil || w.IsDestroyed() || h.repaintPending {
		h.mu.Unlock()
		return
	}
	h.repaintPending = true
	h.mu.Unlock()

	go func() {
		defer safeRecover("recOverlayHost.Repaint.async")
		desktop.RunOnMain(func() {
			defer safeRecover("recOverlayHost.Repaint.main")
			h.mu.Lock()
			h.repaintPending = false
			curW := h.win
			ready := h.canvasReady
			el := h.canvasEl
			h.mu.Unlock()
			if curW == nil || curW.IsDestroyed() {
				return
			}
			if ready {
				el.Repaint()
			}
			h.revSig.Set(h.revSig.Peek() + 1)
		})
	}()
}

func (h *recOverlayHost) applyClickThrough(w *desktop.Window, enabled bool) {
	if w == nil || w.IsDestroyed() {
		return
	}
	defer safeRecover("recOverlayHost.applyClickThrough")
	if enabled {
		// Keep the top floating toolbar clickable while passing clicks on the drawing area through to desktop apps.
		width := max(640, int(h.lastRect.W))
		if width < 640 {
			width = 960
		}
		w.SetInputRegion([]desktop.Rectangle{{X: 0, Y: 0, Width: width, Height: recOverlayToolbarTotalH + 16}})
		return
	}
	w.SetInputRegion(nil)
}

func (h *recOverlayHost) buildView() func() {
	return func() {
		defer safeRecover("recOverlayHost.buildView")
		uikit.ApplyRootSurface(ui.Current(), true)
		var canvasEl ui.Element

		repaintNow := func() {
			canvasEl.Repaint()
		}

		ui.Box().
			Focusable().
			OnKey(func(ev ui.KeyEvent) bool {
				defer safeRecover("recOverlayHost.OnKey")
				if h.textEditing {
					if ev.Key == ui.KeyEscape {
						h.cancelTextEditor()
						repaintNow()
						return true
					}
					return false
				}
				modPrimary := ev.Mods&ui.Ctrl != 0 || ev.Mods&ui.Cmd != 0
				if modPrimary && ev.Key == ui.KeyZ {
					if ev.Mods&ui.Shift != 0 {
						if h.layer != nil && h.layer.Redo() {
							repaintNow()
							h.revSig.Set(h.revSig.Peek() + 1)
						}
					} else if h.layer != nil && h.layer.Undo() {
						repaintNow()
						h.revSig.Set(h.revSig.Peek() + 1)
					}
					return true
				}
				if modPrimary && ev.Key == ui.KeyY {
					if h.layer != nil && h.layer.Redo() {
						repaintNow()
						h.revSig.Set(h.revSig.Peek() + 1)
					}
					return true
				}
				switch ev.Key {
				case ui.KeyBracketLeft, ui.KeyMinus:
					if h.adjustActiveSize(-1) {
						repaintNow()
					}
					return true
				case ui.KeyBracketRight, ui.KeyEqual:
					if h.adjustActiveSize(1) {
						repaintNow()
					}
					return true
				case ui.KeyF5:
					h.RefreshBackdrop()
					return true
				case ui.KeyF11:
					go h.ToggleFullscreen()
					return true
				case ui.KeyEscape:
					// Defer close to next main-loop tick so we never re-enter RunOnMain inside GTK key dispatch.
					go h.Close()
					return true
				}
				return false
			}).
			Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative), s.Background(s.Transparent), s.Radius(0)).
			Children(func() {
				// 1. Full-bleed transparent vector & real-effect drawing canvas (underneath the floating top toolbar)
				canvasEl = ui.Box().
					Label("Live Recording Annotation Surface").
					OnPointerMove(func(x, y float32) {
						defer safeRecover("recOverlayHost.OnPointerMove")
						h.hasHover = true
						h.hoverX = x
						h.hoverY = y
						t := h.toolSig.Peek()
						if h.isFreehandTool(t) || t == screencap.ToolEraser {
							repaintNow()
						}
					}).
					OnScroll(func(se ui.ScrollEvent) bool {
						defer safeRecover("recOverlayHost.OnScroll")
						if se.DY == 0 {
							return false
						}
						step := 1
						if se.DY > 0 {
							step = -1
						}
						if h.adjustActiveSize(step) {
							repaintNow()
							return true
						}
						return false
					}).
					OnPointer(func(ev ui.PointerEvent) {
						defer safeRecover("recOverlayHost.OnPointer")
						if h.layer == nil || h.lastRect.W <= 0 || h.lastRect.H <= 0 {
							return
						}
						tool := h.toolSig.Peek()
						nx := float64(ev.X) / float64(h.lastRect.W)
						ny := float64(ev.Y) / float64(h.lastRect.H)
						pt := screencap.PointF{X: nx, Y: ny}
						h.hasHover = true
						h.hoverX = ev.X
						h.hoverY = ev.Y

						constrainPoint := func(start, cur screencap.PointF, shift bool) screencap.PointF {
							if !shift {
								return cur
							}
							switch tool {
							case screencap.ToolLine, screencap.ToolArrow:
								sx, sy := float32(start.X)*h.lastRect.W, float32(start.Y)*h.lastRect.H
								cx, cy := float32(cur.X)*h.lastRect.W, float32(cur.Y)*h.lastRect.H
								snx, sny := snapAngle45(sx, sy, cx, cy)
								return screencap.PointF{X: float64(snx) / float64(h.lastRect.W), Y: float64(sny) / float64(h.lastRect.H)}
							case screencap.ToolRect, screencap.ToolRoundRect, screencap.ToolEllipse, screencap.ToolMagnify, screencap.ToolMosaic, screencap.ToolBlur:
								if h.isFreehandTool(tool) {
									if math.Abs(cur.X-start.X) >= math.Abs(cur.Y-start.Y) {
										return screencap.PointF{X: cur.X, Y: start.Y}
									}
									return screencap.PointF{X: start.X, Y: cur.Y}
								}
								dxPx := (cur.X - start.X) * float64(h.lastRect.W)
								dyPx := (cur.Y - start.Y) * float64(h.lastRect.H)
								side := math.Max(math.Abs(dxPx), math.Abs(dyPx))
								sx := side
								if dxPx < 0 {
									sx = -side
								}
								sy := side
								if dyPx < 0 {
									sy = -side
								}
								return screencap.PointF{
									X: start.X + sx/float64(h.lastRect.W),
									Y: start.Y + sy/float64(h.lastRect.H),
								}
							}
							return cur
						}

						switch ev.Kind {
						case ui.PointerPress:
							if ev.Button != 0 {
								return
							}
							if h.commitPendingText() {
								repaintNow()
							}
							if tool == screencap.ToolEraser {
								h.dragging = true
								radNorm := max(0.014, (h.strokeWidthSig.Peek()*1.8)/float64(max(320, h.lastRect.W)))
								if h.layer.EraseAtNormalized(nx, ny, radNorm) {
									repaintNow()
								}
								return
							}
							if tool == screencap.ToolNumber {
								h.layer.AddNormalized(h.buildStyledAnnotation(screencap.ToolNumber, pt, pt, nil))
								repaintNow()
								return
							}
							if tool == screencap.ToolText {
								h.openTextEditor(ui.Point{X: ev.X, Y: ev.Y}, pt)
								return
							}
							h.dragging = true
							h.dragStart = pt
							h.dragCurr = pt
							h.dragPoints = []screencap.PointF{pt}
							repaintNow()
						case ui.PointerMove:
							if !h.dragging {
								return
							}
							if tool == screencap.ToolEraser {
								radNorm := max(0.014, (h.strokeWidthSig.Peek()*1.8)/float64(max(320, h.lastRect.W)))
								if h.layer.EraseAtNormalized(nx, ny, radNorm) {
									repaintNow()
								}
								return
							}
							h.dragCurr = constrainPoint(h.dragStart, pt, ev.Mods&ui.Shift != 0)
							if h.isFreehandTool(tool) {
								if ev.Mods&ui.Shift != 0 && len(h.dragPoints) >= 1 {
									h.dragPoints = []screencap.PointF{h.dragPoints[0], h.dragCurr}
								} else if len(h.dragPoints) == 0 || math.Hypot((h.dragCurr.X-h.dragPoints[len(h.dragPoints)-1].X)*float64(h.lastRect.W), (h.dragCurr.Y-h.dragPoints[len(h.dragPoints)-1].Y)*float64(h.lastRect.H)) >= 1.5 {
									h.dragPoints = append(h.dragPoints, h.dragCurr)
								}
							}
							repaintNow()
						case ui.PointerCancel:
							h.dragging = false
							h.dragPoints = nil
							repaintNow()
						case ui.PointerRelease:
							if !h.dragging {
								return
							}
							h.dragging = false
							if tool == screencap.ToolEraser {
								h.dragPoints = nil
								repaintNow()
								return
							}
							ann := h.buildStyledAnnotation(tool, h.dragStart, h.dragCurr, h.dragPoints)
							h.dragPoints = nil
							h.layer.AddNormalized(ann)
							repaintNow()
						}
					}).
					Draw(func(p *ui.Painter, r ui.Rect) {
						defer safeRecover("recOverlayHost.Draw")
						h.lastRect = r
						if !h.fullscreenSig.Peek() {
							p.Border(r, s.Palette.Accent, 2, 0)
						}
						var items []screencap.Annotation
						vis := true
						if h.layer != nil {
							items, vis, _ = h.layer.Snapshot()
						}
						var preview *screencap.Annotation
						tool := h.toolSig.Peek()
						if h.dragging && tool != screencap.ToolEraser && tool != screencap.ToolNumber && tool != screencap.ToolText {
							pa := h.buildStyledAnnotation(tool, h.dragStart, h.dragCurr, h.dragPoints)
							preview = &pa
						}
						bgSnap, bgBmp := h.currentBackdrop()
						uikit.DrawNormalizedAnnotationsWithGPU(p, r, bgSnap, bgBmp, h.drawCache, items, vis, preview)

						// Crisp live brush/eraser cursor ring so the user immediately sees the exact stroke size.
						if h.hasHover && (h.isFreehandTool(tool) || tool == screencap.ToolEraser) {
							rad := float32(h.strokeWidthSig.Peek() * 0.5)
							switch tool {
							case screencap.ToolMarker:
								rad = max(float32(5), float32(h.strokeWidthSig.Peek()*1.2))
							case screencap.ToolMosaic, screencap.ToolBlur:
								rad = max(float32(6), float32(h.brushDiamSig.Peek()*0.5))
							case screencap.ToolEraser:
								rad = max(float32(8), float32(h.strokeWidthSig.Peek()*1.6))
							}
							if rad < 2.5 {
								rad = 2.5
							}
							var outer ui.Path
							outer.Circle(r.X+h.hoverX, r.Y+h.hoverY, rad)
							p.StrokePath(&outer, 1.8, s.RGBA(255, 255, 255, 0.9))
							var inner ui.Path
							inner.Circle(r.X+h.hoverX, r.Y+h.hoverY, max(1.5, rad-1.0))
							c := h.colorSig.Peek()
							if tool == screencap.ToolEraser {
								p.StrokePath(&inner, 1.2, s.RGBA(24, 28, 40, 0.9))
							} else if tool == screencap.ToolMosaic || tool == screencap.ToolBlur {
								p.StrokePath(&inner, 1.2, s.Palette.Accent)
							} else {
								p.StrokePath(&inner, 1.2, s.RGBA(c.R, c.G, c.B, 0.95))
							}
						}
					}).
					Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Transparent), s.Cursor(s.CursorCrosshair), s.Radius(0))

				h.mu.Lock()
				h.canvasEl = canvasEl
				h.canvasReady = true
				h.mu.Unlock()

				// 2. Compact 2-Row Floating Industrial Annotation Toolbar (centered at top edge in fullscreen, draggable in windowed mode)
				ui.Dynamic(func() {
					defer safeRecover("recOverlayHost.toolbar")
					_ = i18n.LangSignal.Get()
					_ = h.revSig.Get()
					tool := h.toolSig.Get()
					activeCol := h.colorSig.Get()
					opPct := h.opacityPctSig.Get()
					_ = h.strokeWidthSig.Get()
					_ = h.brushDiamSig.Get()
					_ = h.numberDiamSig.Get()
					_ = h.mosaicSizeSig.Get()
					_ = h.blurRadiusSig.Get()
					_ = h.magnifyZoomSig.Get()
					_ = h.textFontSig.Get()
					tBold := h.textBoldSig.Get()
					filled := h.filledSig.Get()
					pat := h.patternSig.Get()
					aStyle := h.arrowStyleSig.Get()
					aDir := h.arrowDirSig.Get()
					mShape := h.markerShapeSig.Get()
					eShape := h.effectShapeSig.Get()
					magShape := h.magnifyShapeSig.Get()
					numStyle := h.numberStyleSig.Get()
					isFull := h.fullscreenSig.Get()
					ct := h.clickThroughSig.Get()

					topPad := float32(6)
					if isFull {
						topPad = 62 // sit neatly below the top floating recording HUD bar in fullscreen mode!
					}

					ui.Row().Style(
						s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(topPad),
						s.Direction(s.Horizontal), s.Justify(s.Center),
					).Children(func() {
						ui.Column().Style(
							s.Gap(3), s.Align(s.Center), s.Radius(0),
						).Children(func() {
							// Row 1: 13 Screenshot-Parity Annotation Tools + Undo/Redo/Clear + Refresh/Ghost/Fullscreen/Close
							row1 := ui.Row().Style(
								s.Direction(s.Horizontal), s.Padding(2, 4), s.Gap(2), s.Align(s.Center),
								s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Radius(0),
							)
							if !isFull {
								row1 = row1.DragWindow()
							}
							row1.Children(func() {
								tools := []struct {
									k    screencap.ToolKind
									icon *ui.SVG
									a11y string
									zh   string
									en   string
								}{
									{screencap.ToolPencil, snipIconPencil, "画笔", "画笔（滚轮调粗细）", "Pencil (Scroll size)"},
									{screencap.ToolLine, snipIconLine, "直线", "直线（Shift 45°）", "Line (Shift 45°)"},
									{screencap.ToolArrow, snipIconArrow, "箭头", "箭头（7种样式 / 双向 / 反向）", "Arrow (7 styles / Bi / Rev)"},
									{screencap.ToolRect, snipIconRect, "矩形", "矩形（Shift 正方形）", "Rectangle (Shift square)"},
									{screencap.ToolRoundRect, snipIconRoundRect, "圆矩", "圆角矩形", "Rounded Rect"},
									{screencap.ToolEllipse, snipIconEllipse, "椭圆", "椭圆 / 正圆 (Shift)", "Ellipse / Circle (Shift)"},
									{screencap.ToolMarker, snipIconMarker, "荧光", "荧光笔（自由涂抹 / 矩形 / 椭圆）", "Highlighter (Freehand / Rect / Oval)"},
									{screencap.ToolMosaic, snipIconMosaic, "马赛克", "真实像素马赛克（自由笔刷 / 矩形 / 椭圆）", "Real Pixel Mosaic (Freehand / Rect / Oval)"},
									{screencap.ToolBlur, snipIconBlur, "模糊", "高斯模糊（自由笔刷 / 矩形 / 椭圆）", "Gaussian Blur (Freehand / Rect / Oval)"},
									{screencap.ToolText, snipIconText, "文字", "文字标注（点击输入，滚轮调字号）", "Text Annotation (Click to type)"},
									{screencap.ToolMagnify, snipIconMagnify, "放大镜", "局部放大镜（滚轮调倍率）", "Magnifier Lens (Scroll zoom)"},
									{screencap.ToolNumber, snipIconNumber, "序号", "序号标注（6种样式）", "Step Number (6 styles)"},
									{screencap.ToolEraser, snipIconEraser, "橡皮", "对象橡皮擦（滑动擦除标注）", "Eraser (Drag over strokes)"},
								}
								for _, t := range tools {
									tk := t.k
									snipIconBtn(t.icon, t.a11y, i18n.T(t.zh, t.en), tool == tk, false, func() {
										h.toolSig.Set(tk)
										repaintNow()
									})
								}

								snipDivider()

								snipIconBtn(snipIconUndo, "撤销", i18n.T("撤销 (Ctrl+Z)", "Undo (Ctrl+Z)"), false, false, func() {
									if h.layer != nil && h.layer.Undo() {
										repaintNow()
										h.revSig.Set(h.revSig.Peek() + 1)
									}
								})
								snipIconBtn(snipIconRedo, "重做", i18n.T("重做 (Ctrl+Y)", "Redo (Ctrl+Y)"), false, false, func() {
									if h.layer != nil && h.layer.Redo() {
										repaintNow()
										h.revSig.Set(h.revSig.Peek() + 1)
									}
								})
								snipIconBtn(snipIconTrash, "清空", i18n.T("清空全部标注", "Clear All"), false, false, func() {
									if h.layer != nil {
										h.layer.Clear()
									}
									repaintNow()
									h.revSig.Set(h.revSig.Peek() + 1)
								})
								snipIconBtn(snipIconRefresh, "刷新底图", i18n.T("刷新马赛克/模糊采样底图 (F5)", "Refresh Mosaic/Blur Backdrop (F5)"), false, false, func() {
									h.RefreshBackdrop()
								})

								snipDivider()

								uikit.ChipButton(i18n.T("穿透", "Ghost"), i18n.T("开启后仅工具栏可点击，画布区域穿透到下方应用", "Pass canvas clicks through to desktop apps"), ct, func() {
									next := !ct
									h.clickThroughSig.Set(next)
									h.mu.Lock()
									w := h.win
									h.mu.Unlock()
									h.applyClickThrough(w, next)
								})

								fsIcon := snipIconFullscreen
								fsTip := i18n.T("切换全屏标注 (F11)", "Enter Fullscreen Annotation (F11)")
								if isFull {
									fsIcon = snipIconExitFullscreen
									fsTip = i18n.T("退出全屏为浮动窗口 (F11)", "Exit Fullscreen to Floating Window (F11)")
								}
								snipIconBtn(fsIcon, "全屏", fsTip, isFull, false, func() {
									go h.ToggleFullscreen()
								})
								snipIconBtn(snipIconClose, "关闭", i18n.T("关闭标注层 (Esc)", "Close Live Overlay (Esc)"), false, false, func() {
									go h.Close()
								})
							})

							// Row 2: Contextual Size Stepper + Quick Presets + Tool-Specific Style Controls + 10-Color Palette & Opacity
							ui.Row().Style(
								s.Direction(s.Horizontal), s.Padding(2, 6), s.Gap(3), s.Align(s.Center),
								s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong), s.Radius(0),
							).Children(func() {
								// 4 Quick Size Dots (2 / 4 / 8 / 14px)
								presets := []float64{2, 4, 8, 14}
								for i, px := range presets {
									pVal := px
									dotSVG := snipDotIcons[min(i, len(snipDotIcons)-1)]
									isCur := math.Abs(h.strokeWidthSig.Peek()-pVal) < 0.6 &&
										tool != screencap.ToolNumber && tool != screencap.ToolMosaic &&
										tool != screencap.ToolBlur && tool != screencap.ToolMagnify && tool != screencap.ToolText
									snipSubIconBtn(dotSVG, fmt.Sprintf("粗细%.0f", pVal), fmt.Sprintf("%s %.0fpx", i18n.T("快捷尺寸", "Size"), pVal), isCur, func() {
										h.applySizePreset(pVal)
										repaintNow()
									})
								}

								// Stepless - [size] + Stepper (also supports scroll wheel!)
								ui.Row().
									OnScroll(func(se ui.ScrollEvent) bool {
										if se.DY == 0 {
											return false
										}
										delta := 1
										if se.DY > 0 {
											delta = -1
										}
										if h.adjustActiveSize(delta) {
											repaintNow()
											return true
										}
										return false
									}).
									Style(
										s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(1),
										s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong), s.Radius(0),
									).
									Children(func() {
										ui.Box().
											Label("减小").
											Tooltip(i18n.T("减小尺寸（画布滚轮或 [ 键）", "Decrease size (scroll or [)")).
											OnClick(func() {
												if h.adjustActiveSize(-1) {
													repaintNow()
												}
											}).
											Style(s.Width(18), s.Height(22), s.Justify(s.Center), s.Align(s.Center), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Cursor(s.CursorPointer), s.Radius(0)).
											Children(func() { ui.Text("−").Style(s.FontSize(12), s.FontWeight(s.Bold)) })
										ui.Box().
											Tooltip(i18n.T("画布任意位置滚轮可无极调节大小", "Scroll anywhere on canvas to adjust size")).
											Style(s.Padding(0, 5), s.Height(22), s.Justify(s.Center), s.Align(s.Center), s.Radius(0)).
											Children(func() {
												ui.Text(h.activeSizeLabel()).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
											})
										ui.Box().
											Label("增大").
											Tooltip(i18n.T("增大尺寸（画布滚轮或 ] 键）", "Increase size (scroll or ])")).
											OnClick(func() {
												if h.adjustActiveSize(1) {
													repaintNow()
												}
											}).
											Style(s.Width(18), s.Height(22), s.Justify(s.Center), s.Align(s.Center), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Cursor(s.CursorPointer), s.Radius(0)).
											Children(func() { ui.Text("+").Style(s.FontSize(12), s.FontWeight(s.Bold)) })
									})

								// Tool-specific style controls
								switch tool {
								case screencap.ToolRect, screencap.ToolRoundRect, screencap.ToolEllipse:
									snipDivider()
									snipSubIconBtn(snipIconHatch, "填充", i18n.T("切换空心 / 半透明填充", "Toggle Hollow / Translucent Fill"), filled, func() {
										h.filledSig.Set(!filled)
									})
								case screencap.ToolArrow:
									snipDivider()
									snipSubIconBtn(snipIconArrow, "箭头样式", fmt.Sprintf("%s: %s", i18n.T("切换箭头样式", "Arrow Style"), aStyle), aStyle != screencap.ArrowClassic, func() {
										order := []screencap.ArrowStyle{
											screencap.ArrowClassic, screencap.ArrowOpen, screencap.ArrowDiamond,
											screencap.ArrowBlock, screencap.ArrowStealth, screencap.ArrowCircle, screencap.ArrowHollow,
										}
										for i, st := range order {
											if st == aStyle {
												h.arrowStyleSig.Set(order[(i+1)%len(order)])
												break
											}
										}
									})
									dirIcon := snipIconArrowFwd
									if aDir == screencap.ArrowBidirectional {
										dirIcon = snipIconArrowBi
									} else if aDir == screencap.ArrowReverse {
										dirIcon = snipIconArrowRev
									}
									snipSubIconBtn(dirIcon, "箭头方向", i18n.T("切换正向 / 双向 / 反向", "Toggle Forward / Bi / Reverse"), aDir != screencap.ArrowForward, func() {
										switch aDir {
										case screencap.ArrowForward:
											h.arrowDirSig.Set(screencap.ArrowBidirectional)
										case screencap.ArrowBidirectional:
											h.arrowDirSig.Set(screencap.ArrowReverse)
										default:
											h.arrowDirSig.Set(screencap.ArrowForward)
										}
									})
								case screencap.ToolMarker:
									snipDivider()
									snipSubIconBtn(snipIconFreehand, "自由荧光", i18n.T("自由涂抹荧光笔", "Freehand Highlighter"), mShape == screencap.BrushFreehand, func() {
										h.markerShapeSig.Set(screencap.BrushFreehand)
									})
									snipSubIconBtn(snipIconRect, "矩形高亮", i18n.T("矩形高亮区域", "Rectangle Highlight"), mShape == screencap.BrushRect, func() {
										h.markerShapeSig.Set(screencap.BrushRect)
									})
									snipSubIconBtn(snipIconEllipse, "椭圆高亮", i18n.T("椭圆高亮区域", "Ellipse Highlight"), mShape == screencap.BrushEllipse, func() {
										h.markerShapeSig.Set(screencap.BrushEllipse)
									})
								case screencap.ToolMosaic, screencap.ToolBlur:
									snipDivider()
									snipSubIconBtn(snipIconFreehand, "自由涂抹", i18n.T("自由笔刷涂抹", "Freehand Brush"), eShape == screencap.BrushFreehand, func() {
										h.effectShapeSig.Set(screencap.BrushFreehand)
									})
									snipSubIconBtn(snipIconRect, "矩形区域", i18n.T("矩形区域遮罩", "Rectangle Region"), eShape == screencap.BrushRect, func() {
										h.effectShapeSig.Set(screencap.BrushRect)
									})
									snipSubIconBtn(snipIconEllipse, "椭圆区域", i18n.T("椭圆区域遮罩", "Ellipse Region"), eShape == screencap.BrushEllipse, func() {
										h.effectShapeSig.Set(screencap.BrushEllipse)
									})
								case screencap.ToolMagnify:
									snipDivider()
									snipSubIconBtn(snipIconEllipse, "圆形镜片", i18n.T("圆形/椭圆放大镜", "Circular/Ellipse Lens"), magShape == screencap.BrushEllipse, func() {
										h.magnifyShapeSig.Set(screencap.BrushEllipse)
									})
									snipSubIconBtn(snipIconRect, "矩形镜片", i18n.T("矩形放大镜", "Rectangular Lens"), magShape == screencap.BrushRect, func() {
										h.magnifyShapeSig.Set(screencap.BrushRect)
									})
								case screencap.ToolText:
									snipDivider()
									uikit.ChipButton("B", i18n.T("粗体", "Bold"), tBold, func() {
										h.textBoldSig.Set(!tBold)
									})
									snipSubIconBtn(snipIconHatch, "文字底框", i18n.T("切换文字背景填充", "Toggle Text Background Fill"), filled, func() {
										h.filledSig.Set(!filled)
									})
								case screencap.ToolNumber:
									snipDivider()
									numOpts := []struct {
										st   screencap.NumberStyle
										icon *ui.SVG
										zh   string
										en   string
									}{
										{screencap.NumberFilledCircle, snipIconNumFilledCircle, "实心圆数字", "Filled Circle"},
										{screencap.NumberHollowCircle, snipIconNumHollowCircle, "空心圆数字", "Hollow Circle"},
										{screencap.NumberFilledSquare, snipIconNumFilledSquare, "实心方数字", "Filled Square"},
										{screencap.NumberHollowSquare, snipIconNumHollowSquare, "空心方数字", "Hollow Square"},
										{screencap.NumberPin, snipIconNumPin, "水滴图钉", "Pin Marker"},
										{screencap.NumberPlain, snipIconNumPlain, "纯数字描边", "Plain Outlined"},
									}
									for _, opt := range numOpts {
										sv := opt.st
										snipSubIconBtn(opt.icon, opt.zh, i18n.T(opt.zh, opt.en), numStyle == sv, func() {
											h.numberStyleSig.Set(sv)
										})
									}
									uikit.ChipButton("#1", i18n.T("重置序号从 1 开始", "Reset counter to 1"), false, func() {
										if h.layer != nil {
											h.layer.ResetNumberCounter()
										}
									})
								}

								// Stroke pattern (Solid / Dashed / Dotted) for stroke-capable tools
								switch tool {
								case screencap.ToolPencil, screencap.ToolLine, screencap.ToolArrow, screencap.ToolRect, screencap.ToolRoundRect, screencap.ToolEllipse:
									patIcon := snipIconSolid
									if pat == screencap.PatternDashed {
										patIcon = snipIconDashed
									} else if pat == screencap.PatternDotted {
										patIcon = snipIconDotted
									}
									snipSubIconBtn(patIcon, "线型", i18n.T("切换实线 / 虚线 / 点线", "Cycle Solid / Dashed / Dotted"), pat != screencap.PatternSolid, func() {
										switch pat {
										case screencap.PatternSolid:
											h.patternSig.Set(screencap.PatternDashed)
										case screencap.PatternDashed:
											h.patternSig.Set(screencap.PatternDotted)
										default:
											h.patternSig.Set(screencap.PatternSolid)
										}
									})
								}

								snipDivider()

								// 10-Color Rich Swatch Palette + Opacity control (scroll on palette to adjust opacity!)
								ui.Row().
									OnScroll(func(se ui.ScrollEvent) bool {
										if se.DY == 0 {
											return false
										}
										if se.DY < 0 {
											h.adjustOpacity(10)
										} else {
											h.adjustOpacity(-10)
										}
										return true
									}).
									Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(3)).
									Children(func() {
										for _, sw := range recOverlayPalette {
											sc := sw
											selected := sc.R == activeCol.R && sc.G == activeCol.G && sc.B == activeCol.B
											bw := float32(1)
											bc := s.Palette.BorderStrong
											if selected {
												bw = 2
												bc = s.Palette.Accent
											}
											ui.Box().
												Tooltip(i18n.T("点击选色（滚轮可调不透明度）", "Click to pick color (scroll for opacity)")).
												OnClick(func() {
													h.colorSig.Set(sc)
													repaintNow()
												}).
												Style(
													s.Width(16), s.Height(16), s.Radius(0),
													s.Background(s.RGB(sc.R, sc.G, sc.B)),
													s.BorderWidth(bw), s.BorderColor(bc),
													s.Cursor(s.CursorPointer),
												)
										}
										uikit.ChipButton(fmt.Sprintf("%d%%", opPct), i18n.T("点击循环不透明度 (100/75/50/30%)", "Cycle opacity (100/75/50/30%)"), opPct < 100, func() {
											switch {
											case opPct > 85:
												h.opacityPctSig.Set(75)
											case opPct > 60:
												h.opacityPctSig.Set(50)
											case opPct > 35:
												h.opacityPctSig.Set(30)
											default:
												h.opacityPctSig.Set(100)
											}
										})
									})
							})
						})
					})
				})

				// 3. Dedicated reactive island for floating on-spot text annotation input (preserves IME composition).
				ui.Dynamic(func() {
					defer safeRecover("recOverlayHost.textEditor")
					_ = h.textEditSig.Get()
					if !h.textEditing {
						return
					}
					px := max(float32(12), min(h.textPosDIP.X, max(12, h.lastRect.W-260)))
					py := max(float32(recOverlayToolbarTotalH+16), min(h.textPosDIP.Y, max(recOverlayToolbarTotalH+16, h.lastRect.H-56)))
					ui.Row().
						Style(
							s.Position(s.Absolute), s.Left(px), s.Top(py),
							s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Padding(4, 6),
							s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Radius(0),
						).
						Children(func() {
							inp := ui.TextInput(h.textDraftSig).
								Placeholder(i18n.T("输入文字，回车确认…", "Type text, Enter to place…")).
								OnSubmit(func() {
									if h.commitPendingText() {
										repaintNow()
									}
								}).
								AutoFocus().
								Style(s.Width(210), s.Height(26), uikit.SquareInput)
							inp.Focus()
							uikit.PrimaryButtonSM(i18n.T("确定", "OK"), func() {
								if h.commitPendingText() {
									repaintNow()
								}
							})
						})
				})
			})
	}
}

func (h *recOverlayHost) notifyVisible(open bool) {
	if h == nil {
		return
	}
	h.mu.Lock()
	cb := h.onVisibleChange
	h.mu.Unlock()
	if cb != nil {
		cb(open)
	}
}

func (h *recOverlayHost) closeMain() {
	defer safeRecover("recOverlayHost.closeMain")
	h.mu.Lock()
	w := h.win
	h.win = nil
	h.canvasReady = false
	h.repaintPending = false
	h.mu.Unlock()
	h.SetBackdrop(nil)
	if w != nil && !w.IsDestroyed() {
		w.Close()
	}
	h.notifyVisible(false)
	reclaimMemorySoon(350 * time.Millisecond)
}

func (h *recOverlayHost) toggleMain() {
	defer safeRecover("recOverlayHost.toggleMain")
	h.mu.Lock()
	existing := h.win
	h.mu.Unlock()
	if existing != nil && !existing.IsDestroyed() {
		// Call closeMain directly (never h.Close -> desktop.RunOnMain) since we are already on the main thread.
		h.closeMain()
		return
	}
	h.clickThroughSig.Set(false)
	full := h.fullscreenSig.Peek()
	wW, wH := 960, 580
	var pos *desktop.Point
	disp := desktop.Screen.DisplayNearestPoint(desktop.Screen.CursorScreenPoint())
	if disp.Bounds.Width <= 0 || disp.Bounds.Height <= 0 {
		disp = desktop.Screen.PrimaryDisplay()
	}
	if full && disp.Bounds.Width > 0 && disp.Bounds.Height > 0 {
		wW = disp.Bounds.Width
		wH = disp.Bounds.Height
		pos = &desktop.Point{X: disp.Bounds.X, Y: disp.Bounds.Y}
	}
	// On Wayland, keep SkipTaskbar=false so the live annotation window uses an XDG toplevel instead of
	// creating a second conflicting wlr-layer-shell surface alongside the floating recording HUD bar.
	skipTaskbar := !desktop.IsWaylandSession()
	win := desktop.NewWindow(desktop.WindowOptions{
		Title:         recOverlayWindowTitle,
		Position:      pos,
		Width:         wW,
		Height:        wH,
		Frameless:     true,
		FullScreen:    full,
		Transparent:   true,
		DisableShadow: true,
		AlwaysOnTop:   true,
		SkipTaskbar:   skipTaskbar,
		Hidden:        true,
		Content:       ui.View(h.buildView()),
	})
	if win == nil {
		return
	}
	if runtime.GOOS != "linux" {
		win.SetVisibleOnAllWorkspaces(true)
	}
	win.OnClosed(func() {
		h.mu.Lock()
		if h.win == win {
			h.win = nil
			h.canvasReady = false
			h.repaintPending = false
		}
		h.mu.Unlock()
		h.SetBackdrop(nil)
		h.notifyVisible(false)
		reclaimMemorySoon(350 * time.Millisecond)
	})
	h.mu.Lock()
	h.win = win
	h.mu.Unlock()
	if full {
		win.SetFullScreen(true)
	}
	win.Show()
	h.notifyVisible(true)
}

// Toggle opens or closes the native always-on-top live recording annotation overlay window.
// Must be called from a background goroutine (never synchronously inside a GTK main-thread callback).
func (h *recOverlayHost) Toggle() {
	if h == nil {
		return
	}
	h.mu.Lock()
	isOpen := h.win != nil && !h.win.IsDestroyed()
	h.mu.Unlock()
	if !isOpen {
		// Capture clean desktop pixels BEFORE creating/showing the overlay window so
		// real Mosaic, Blur, and Magnify effects immediately sample actual screen content.
		var disp desktop.Display
		desktop.RunOnMain(func() {
			defer safeRecover("recOverlayHost.Toggle.disp")
			disp = desktop.Screen.DisplayNearestPoint(desktop.Screen.CursorScreenPoint())
			if disp.Bounds.Width <= 0 || disp.Bounds.Height <= 0 {
				disp = desktop.Screen.PrimaryDisplay()
			}
		})
		if img := h.captureBackdropSnapshot(disp); img != nil {
			h.SetBackdrop(img)
		}
	}
	desktop.RunOnMain(h.toggleMain)
}

// Close closes the live recording overlay window if open.
// Must be called from a background goroutine (never synchronously inside a GTK main-thread callback).
func (h *recOverlayHost) Close() {
	if h == nil {
		return
	}
	desktop.RunOnMain(h.closeMain)
}

// recHudHost renders a compact always-on-top floating recording HUD bar while recording is active,
// allowing the user to pause, annotate, stop, or cancel without keeping the full Studio window open.
type recHudHost struct {
	rec     *pkgrec.Recorder
	overlay *recOverlayHost

	mu          sync.Mutex
	enabled     bool
	win         *desktop.Window
	snapSig     *ui.Signal[pkgrec.StatusSnapshot]
	pendingSnap pkgrec.StatusSnapshot
	hasPending  bool
	draining    bool
	dispatchFn  func(func()) // defaults to desktop.RunOnMain; overridable in unit tests
}

func newRecHudHost(rec *pkgrec.Recorder, overlay *recOverlayHost) *recHudHost {
	return &recHudHost{
		rec:        rec,
		overlay:    overlay,
		enabled:    true,
		snapSig:    ui.NewSignal(pkgrec.StatusSnapshot{State: pkgrec.StateIdle}),
		dispatchFn: desktop.RunOnMain,
	}
}

// SetEnabled controls whether the floating HUD bar opens during active recordings.
func (h *recHudHost) SetEnabled(enabled bool) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.enabled = enabled
	hasWin := h.win != nil && !h.win.IsDestroyed()
	h.mu.Unlock()
	if !enabled && hasWin {
		go h.Close()
	}
}

// Sync coalesces recording telemetry snapshots without ever blocking the recorder goroutine.
func (h *recHudHost) Sync(snap pkgrec.StatusSnapshot) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.pendingSnap = snap
	h.hasPending = true
	if h.draining {
		h.mu.Unlock()
		return
	}
	h.draining = true
	dispatch := h.dispatchFn
	h.mu.Unlock()

	if dispatch == nil {
		dispatch = desktop.RunOnMain
	}
	go func() {
		defer safeRecover("recHudHost.Sync.drain")
		for {
			h.mu.Lock()
			if !h.hasPending {
				h.draining = false
				h.mu.Unlock()
				return
			}
			next := h.pendingSnap
			h.hasPending = false
			enabled := h.enabled
			h.mu.Unlock()

			dispatch(func() {
				defer safeRecover("recHudHost.Sync.main")
				h.snapSig.Set(next)
				if next.State == pkgrec.StateIdle || !enabled {
					h.closeLockedMain()
					return
				}
				h.ensureOpenMain()
			})
		}
	}()
}

func (h *recHudHost) ensureOpenMain() {
	h.mu.Lock()
	if h.win != nil && !h.win.IsDestroyed() {
		h.mu.Unlock()
		return
	}
	h.mu.Unlock()

	win := desktop.NewWindow(desktop.WindowOptions{
		Title:         "myL4uncher Recording HUD",
		Width:         580,
		Height:        44,
		Frameless:     true,
		DisableShadow: true,
		AlwaysOnTop:   true,
		SkipTaskbar:   true,
		Hidden:        true,
		Content:       ui.View(h.buildView()),
	})
	if win == nil {
		return
	}
	if runtime.GOOS != "linux" {
		win.SetVisibleOnAllWorkspaces(true)
	}
	if disp := desktop.Screen.DisplayNearestPoint(desktop.Screen.CursorScreenPoint()); disp.Bounds.Width > 0 {
		x := disp.Bounds.X + max(0, (disp.Bounds.Width-580)/2)
		y := disp.Bounds.Y + 14
		win.SetPosition(x, y)
	}
	win.OnClosed(func() {
		h.mu.Lock()
		if h.win == win {
			h.win = nil
		}
		h.mu.Unlock()
	})
	h.mu.Lock()
	h.win = win
	h.mu.Unlock()
	win.ShowInactive()
}

func (h *recHudHost) closeLockedMain() {
	h.mu.Lock()
	w := h.win
	h.win = nil
	h.mu.Unlock()
	if w != nil && !w.IsDestroyed() {
		w.Close()
	}
}

func (h *recHudHost) Close() {
	if h == nil {
		return
	}
	h.mu.Lock()
	dispatch := h.dispatchFn
	h.mu.Unlock()
	if dispatch == nil {
		dispatch = desktop.RunOnMain
	}
	dispatch(func() {
		defer safeRecover("recHudHost.Close")
		h.closeLockedMain()
	})
}

func (h *recHudHost) cleanupOverlayAndAnnotations() {
	if h.overlay != nil {
		if h.overlay.layer != nil {
			h.overlay.layer.Clear()
		}
		go h.overlay.Close()
	}
}

func (h *recHudHost) buildView() func() {
	return func() {
		defer safeRecover("recHudHost.buildView")
		uikit.ApplyRootSurface(ui.Current(), false)
		ui.Dynamic(func() {
			defer safeRecover("recHudHost.dynamic")
			_ = i18n.LangSignal.Get()
			snap := h.snapSig.Get()
			isFinalizing := snap.State == pkgrec.StateFinalizing

			ui.Row().DragWindow().Style(
				uikit.PageFill,
				s.Direction(s.Horizontal), s.Padding(6, 10), s.Gap(6), s.Align(s.Center),
				s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Radius(0),
			).Children(func() {
				var label string
				tone := components.ToneDanger
				switch snap.State {
				case pkgrec.StateCountdown:
					label = fmt.Sprintf("%s %ds", i18n.T("倒计时", "In"), snap.CountdownLeft)
					tone = components.ToneWarning
				case pkgrec.StatePicking:
					label = i18n.T("请选择录制窗口/屏幕…", "Select source in dialog…")
					tone = components.ToneAccent
				case pkgrec.StatePaused:
					label = fmt.Sprintf("❚❚ %s", formatHudDuration(snap.Elapsed))
					tone = components.ToneWarning
				case pkgrec.StateFinalizing:
					label = i18n.T("正在停止并保存…", "Stopping & saving…")
					tone = components.ToneAccent
				default:
					if snap.ReplayActive {
						label = fmt.Sprintf("↺ %s %s", i18n.T("回放缓存", "REPLAY"), formatHudDuration(snap.Elapsed))
						tone = components.ToneAccent
					} else {
						label = fmt.Sprintf("● %s · %df", formatHudDuration(snap.Elapsed), snap.FrameCount)
						tone = components.ToneDanger
					}
				}
				uikit.StatusBadge(label, tone)
				if snap.AudioSummary != "" {
					uikit.StatusBadge("♪ "+snap.AudioSummary, components.ToneSuccess)
				}
				ui.Box().Style(s.Grow(1))
				if snap.ReplayActive && !isFinalizing {
					uikit.SecondaryButtonSM(i18n.T("存回放", "Save Replay"), func() {
						if h.rec != nil {
							go func() {
								defer safeRecover("recHudHost.SaveReplay")
								_, _ = h.rec.SaveReplay()
							}()
						}
					})
				}
				if snap.CanPauseResume && !isFinalizing {
					if snap.State == pkgrec.StatePaused {
						uikit.ChipButton(i18n.T("继续", "Resume"), "", false, func() {
							if h.rec != nil {
								go func() {
									defer safeRecover("recHudHost.Resume")
									h.rec.Resume()
								}()
							}
						})
					} else if snap.State == pkgrec.StateRecording {
						uikit.ChipButton(i18n.T("暂停", "Pause"), "", false, func() {
							if h.rec != nil {
								go func() {
									defer safeRecover("recHudHost.Pause")
									h.rec.Pause()
								}()
							}
						})
					}
				}
				if h.overlay != nil && !isFinalizing {
					uikit.ChipButton(i18n.T("标注", "Draw"), "", false, func() {
						// Always dispatch Toggle asynchronously off the GTK click handler so RunOnMain never deadlocks.
						go h.overlay.Toggle()
					})
				}
				if !isFinalizing {
					uikit.PrimaryButtonSM(i18n.T("停止", "Stop"), func() {
						h.cleanupOverlayAndAnnotations()
						if h.rec != nil {
							go func() {
								defer safeRecover("recHudHost.Stop")
								h.rec.Stop()
							}()
						}
					})
				}
				cancelLbl := i18n.T("取消", "Cancel")
				if isFinalizing {
					cancelLbl = i18n.T("强制停止", "Force Stop")
				}
				uikit.DangerButtonSM(cancelLbl, func() {
					h.cleanupOverlayAndAnnotations()
					if h.rec != nil {
						go func() {
							defer safeRecover("recHudHost.Cancel")
							h.rec.Cancel()
						}()
					}
				})
			})
		})
	}
}

func formatHudDuration(d time.Duration) string {
	sec := int(d.Seconds())
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}
