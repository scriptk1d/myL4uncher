package app

import (
	"image/color"
	"sync"

	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	pkgrec "github.com/scriptk1d/myL4uncher/pkg/screenrec"
	"github.com/scriptk1d/nothing/desktop"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

// recOverlayHost manages an optional always-on-top frameless desktop annotation window
// that lets users draw live arrows, boxes, freehand strokes, highlights, and step badges
// directly over the desktop during GIF, MP4, or WebM screen recording.
type recOverlayHost struct {
	layer *pkgrec.LiveAnnotationLayer

	mu              sync.Mutex
	win             *desktop.Window
	revSig          *ui.Signal[uint64]
	toolSig         *ui.Signal[screencap.ToolKind]
	colorSig        *ui.Signal[color.NRGBA]
	clickThroughSig *ui.Signal[bool]

	dragging   bool
	dragStart  screencap.PointF
	dragCurr   screencap.PointF
	dragPoints []screencap.PointF
	lastRect   ui.Rect
}

func newRecOverlayHost(layer *pkgrec.LiveAnnotationLayer) *recOverlayHost {
	return &recOverlayHost{
		layer:           layer,
		revSig:          ui.NewSignal[uint64](1),
		toolSig:         ui.NewSignal(screencap.ToolPencil),
		colorSig:        ui.NewSignal(color.NRGBA{R: 239, G: 68, B: 68, A: 255}),
		clickThroughSig: ui.NewSignal(false),
	}
}

func (h *recOverlayHost) buildView() func() {
	return func() {
		ui.Dynamic(func() {
			_ = i18n.LangSignal.Get()
			_ = h.revSig.Get()
			tool := h.toolSig.Get()
			col := h.colorSig.Get()
			ct := h.clickThroughSig.Get()

			ui.Column().
				Focusable().
				OnKey(func(ev ui.KeyEvent) bool {
					if (ev.Mods&ui.Ctrl != 0 || ev.Mods&ui.Cmd != 0) && ev.Key == ui.KeyZ {
						if h.layer.Undo() {
							h.revSig.Set(h.revSig.Peek() + 1)
						}
						return true
					}
					if ev.Key == ui.KeyEscape {
						h.Close()
						return true
					}
					return false
				}).
				Style(uikit.PageFill, s.BorderWidth(2), s.BorderColor(s.Palette.Accent), s.Radius(0)).
				Children(func() {
					// Floating industrial annotation toolbar
					ui.Row().DragWindow().Style(
						s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(34), s.Padding(4, 8), s.Gap(4), s.Align(s.Center),
						s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(0),
					).Children(func() {
						ui.Text(i18n.T("录屏标注层", "Live Annotate")).Style(s.FontSize(11), s.FontWeight(s.Semibold))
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
							uikit.ChipButton(i18n.T(t.zh, t.en), "", tool == tk, func() { h.toolSig.Set(tk) })
						}
						swatches := []color.NRGBA{
							{R: 239, G: 68, B: 68, A: 255},
							{R: 245, G: 158, B: 11, A: 255},
							{R: 34, G: 197, B: 94, A: 255},
							{R: 56, G: 189, B: 248, A: 255},
						}
						for _, sw := range swatches {
							sc := sw
							ui.Box().Style(
								s.Width(16), s.Height(16), s.Radius(0),
								s.Background(s.RGB(sc.R, sc.G, sc.B)),
								s.BorderWidth(1), s.BorderColor(s.Palette.Border),
							).OnClick(func() { h.colorSig.Set(sc) })
						}
						ui.Box().Style(s.Grow(1))
						uikit.ChipButton(i18n.T("撤销", "Undo"), "", false, func() {
							if h.layer.Undo() {
								h.revSig.Set(h.revSig.Peek() + 1)
							}
						})
						uikit.ChipButton(i18n.T("清空", "Clear"), "", false, func() {
							h.layer.Clear()
							h.revSig.Set(h.revSig.Peek() + 1)
						})
						uikit.ChipButton(i18n.T("穿透", "Ghost"), "", ct, func() {
							next := !ct
							h.clickThroughSig.Set(next)
							h.mu.Lock()
							w := h.win
							h.mu.Unlock()
							if w != nil {
								w.SetIgnoreMouseEvents(next)
							}
						})
						uikit.ChipButton("×", "", false, func() { h.Close() })
					})

					// Live drawing canvas
					ui.Box().
						Label("Live Recording Annotation Surface").
						OnPointer(func(ev ui.PointerEvent) {
							if h.lastRect.W <= 0 || h.lastRect.H <= 0 {
								return
							}
							nx := float64(ev.X) / float64(h.lastRect.W)
							ny := float64(ev.Y) / float64(h.lastRect.H)
							pt := screencap.PointF{X: nx, Y: ny}
							switch ev.Kind {
							case ui.PointerPress:
								if ev.Button != 0 {
									return
								}
								if tool == screencap.ToolNumber {
									h.layer.AddNormalized(screencap.Annotation{
										Tool:      screencap.ToolNumber,
										X:         nx,
										Y:         ny,
										Color:     screencap.FromNRGBA(col),
										FontScale: 2,
									})
									h.revSig.Set(h.revSig.Peek() + 1)
									return
								}
								h.dragging = true
								h.dragStart = pt
								h.dragCurr = pt
								h.dragPoints = []screencap.PointF{pt}
							case ui.PointerMove:
								if !h.dragging {
									return
								}
								h.dragCurr = pt
								if tool == screencap.ToolPencil {
									h.dragPoints = append(h.dragPoints, pt)
								}
								h.revSig.Set(h.revSig.Peek() + 1)
							case ui.PointerCancel:
								h.dragging = false
								h.dragPoints = nil
								h.revSig.Set(h.revSig.Peek() + 1)
							case ui.PointerRelease:
								if !h.dragging {
									return
								}
								h.dragging = false
								ann := screencap.Annotation{
									Tool:           tool,
									X:              h.dragStart.X,
									Y:              h.dragStart.Y,
									W:              h.dragCurr.X - h.dragStart.X,
									H:              h.dragCurr.Y - h.dragStart.Y,
									Color:          screencap.FromNRGBA(col),
									StrokeWidth:    4,
									ArrowStyle:     screencap.ArrowClassic,
									ArrowDirection: screencap.ArrowForward,
									BrushShape:     screencap.BrushRect,
								}
								if tool == screencap.ToolArrow {
									ann.Points = []screencap.PointF{h.dragStart, h.dragCurr}
								} else if tool == screencap.ToolPencil {
									ann.Points = append([]screencap.PointF(nil), h.dragPoints...)
								}
								h.dragPoints = nil
								h.layer.AddNormalized(ann)
								h.revSig.Set(h.revSig.Peek() + 1)
							}
						}).
						Draw(func(p *ui.Painter, r ui.Rect) {
							h.lastRect = r
							w := max(1, int(r.W))
							hgt := max(1, int(r.H))
							base := screencap.NewTransparentWhiteboard(w, hgt)
							comp := h.layer.CompositeOnto(base)
							if bmp := ui.NewBitmap(comp); bmp != nil {
								p.Image(bmp, r, ui.Contain)
							}
							if h.dragging {
								x0 := r.X + float32(min(h.dragStart.X, h.dragCurr.X))*r.W
								x1 := r.X + float32(max(h.dragStart.X, h.dragCurr.X))*r.W
								y0 := r.Y + float32(min(h.dragStart.Y, h.dragCurr.Y))*r.H
								y1 := r.Y + float32(max(h.dragStart.Y, h.dragCurr.Y))*r.H
								if x1-x0 >= 2 && y1-y0 >= 2 {
									p.Fill(ui.Rect{X: x0, Y: y0, W: x1 - x0, H: 2}, s.Palette.Accent, 0)
									p.Fill(ui.Rect{X: x0, Y: y1 - 2, W: x1 - x0, H: 2}, s.Palette.Accent, 0)
									p.Fill(ui.Rect{X: x0, Y: y0, W: 2, H: y1 - y0}, s.Palette.Accent, 0)
									p.Fill(ui.Rect{X: x1 - 2, Y: y0, W: 2, H: y1 - y0}, s.Palette.Accent, 0)
								}
							}
						}).
						Style(s.Width(s.Fill), s.Grow(1), s.Background(s.Palette.Background), s.Radius(0))
				})
		})
	}
}

// Toggle opens or closes the native always-on-top live recording annotation overlay window.
func (h *recOverlayHost) Toggle() {
	h.mu.Lock()
	existing := h.win
	h.mu.Unlock()
	if existing != nil {
		h.Close()
		return
	}
	win := desktop.NewWindow(desktop.WindowOptions{
		Title:       "Live Recording Annotations",
		Width:       960,
		Height:      580,
		Frameless:   true,
		AlwaysOnTop: true,
		SkipTaskbar: true,
		Content:     ui.View(h.buildView()),
	})
	if win == nil {
		return
	}
	win.SetOpacity(0.88)
	win.SetVisibleOnAllWorkspaces(true)
	win.OnClosed(func() {
		h.mu.Lock()
		h.win = nil
		h.mu.Unlock()
	})
	h.mu.Lock()
	h.win = win
	h.mu.Unlock()
	win.Show()
}

// Close closes the live recording overlay window if open.
func (h *recOverlayHost) Close() {
	h.mu.Lock()
	w := h.win
	h.win = nil
	h.mu.Unlock()
	if w != nil {
		w.Close()
	}
}
