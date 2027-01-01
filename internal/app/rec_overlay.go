package app

import (
	"fmt"
	"image/color"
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
		uikit.ApplyRootSurface(ui.Current(), true)
		var canvasEl ui.Element
		ui.Column().
			Focusable().
			AutoFocus().
			OnKey(func(ev ui.KeyEvent) bool {
				if (ev.Mods&ui.Ctrl != 0 || ev.Mods&ui.Cmd != 0) && ev.Key == ui.KeyZ {
					if h.layer.Undo() {
						canvasEl.Repaint()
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
				// Floating solid opaque industrial annotation toolbar
				ui.Dynamic(func() {
					_ = i18n.LangSignal.Get()
					_ = h.revSig.Get()
					tool := h.toolSig.Get()
					ct := h.clickThroughSig.Get()
					_ = h.colorSig.Get()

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
							).OnClick(func() { h.colorSig.Set(sc) })
						}
						ui.Box().Style(s.Grow(1))
						uikit.ChipButton(i18n.T("撤销", "Undo"), "", false, func() {
							if h.layer.Undo() {
								canvasEl.Repaint()
								h.revSig.Set(h.revSig.Peek() + 1)
							}
						})
						uikit.ChipButton(i18n.T("清空", "Clear"), "", false, func() {
							h.layer.Clear()
							canvasEl.Repaint()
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
				})

				// Stable transparent live drawing canvas (never blocks desktop below or drops pointer capture)
				canvasEl = ui.Box().
					Label("Live Recording Annotation Surface").
					OnPointer(func(ev ui.PointerEvent) {
						if h.lastRect.W <= 0 || h.lastRect.H <= 0 {
							return
						}
						tool := h.toolSig.Peek()
						col := h.colorSig.Peek()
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
								canvasEl.Repaint()
								return
							}
							h.dragging = true
							h.dragStart = pt
							h.dragCurr = pt
							h.dragPoints = []screencap.PointF{pt}
							canvasEl.Repaint()
						case ui.PointerMove:
							if !h.dragging {
								return
							}
							h.dragCurr = pt
							if tool == screencap.ToolPencil {
								h.dragPoints = append(h.dragPoints, pt)
							}
							canvasEl.Repaint()
						case ui.PointerCancel:
							h.dragging = false
							h.dragPoints = nil
							canvasEl.Repaint()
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
							canvasEl.Repaint()
						}
					}).
					Draw(func(p *ui.Painter, r ui.Rect) {
						h.lastRect = r
						w := max(1, int(r.W))
						hgt := max(1, int(r.H))
						base := screencap.NewTransparentWhiteboard(w, hgt)
						comp := h.layer.CompositeOnto(base)
						if bmp := ui.NewBitmap(comp); bmp != nil {
							p.Image(bmp, r, ui.FillBox)
						}
						if h.dragging {
							x0 := r.X + float32(min(h.dragStart.X, h.dragCurr.X))*r.W
							x1 := r.X + float32(max(h.dragStart.X, h.dragCurr.X))*r.W
							y0 := r.Y + float32(min(h.dragStart.Y, h.dragCurr.Y))*r.H
							y1 := r.Y + float32(max(h.dragStart.Y, h.dragCurr.Y))*r.H
							if x1-x0 >= 2 && y1-y0 >= 2 {
								p.Border(ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, s.Palette.Accent, 2, 0)
							}
						}
					}).
					Style(s.Width(s.Fill), s.Grow(1), s.Radius(0))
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
		Transparent: true,
		AlwaysOnTop: true,
		SkipTaskbar: true,
		Content:     ui.View(h.buildView()),
	})
	if win == nil {
		return
	}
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

// recHudHost renders a compact always-on-top floating recording HUD bar while recording is active,
// allowing the user to pause, annotate, stop, or cancel without keeping the full Studio window open.
type recHudHost struct {
	rec     *pkgrec.Recorder
	overlay *recOverlayHost

	mu      sync.Mutex
	win     *desktop.Window
	snapSig *ui.Signal[pkgrec.StatusSnapshot]
}

func newRecHudHost(rec *pkgrec.Recorder, overlay *recOverlayHost) *recHudHost {
	return &recHudHost{
		rec:     rec,
		overlay: overlay,
		snapSig: ui.NewSignal(pkgrec.StatusSnapshot{State: pkgrec.StateIdle}),
	}
}

func (h *recHudHost) Sync(snap pkgrec.StatusSnapshot) {
	h.snapSig.Set(snap)
	if snap.State == pkgrec.StateIdle {
		h.Close()
		return
	}
	h.ensureOpen()
}

func (h *recHudHost) ensureOpen() {
	h.mu.Lock()
	if h.win != nil {
		h.mu.Unlock()
		return
	}
	h.mu.Unlock()

	win := desktop.NewWindow(desktop.WindowOptions{
		Title:       "myL4uncher Recording HUD",
		Width:       470,
		Height:      42,
		Frameless:   true,
		AlwaysOnTop: true,
		SkipTaskbar: true,
		Content:     ui.View(h.buildView()),
	})
	if win == nil {
		return
	}
	win.SetVisibleOnAllWorkspaces(true)
	if disp := desktop.Screen.DisplayNearestPoint(desktop.Screen.CursorScreenPoint()); disp.Bounds.Width > 0 {
		x := disp.Bounds.X + max(0, (disp.Bounds.Width-470)/2)
		y := disp.Bounds.Y + 14
		win.SetPosition(x, y)
	}
	win.OnClosed(func() {
		h.mu.Lock()
		h.win = nil
		h.mu.Unlock()
	})
	h.mu.Lock()
	h.win = win
	h.mu.Unlock()
	win.ShowInactive()
}

func (h *recHudHost) Close() {
	h.mu.Lock()
	w := h.win
	h.win = nil
	h.mu.Unlock()
	if w != nil {
		w.Close()
	}
}

func (h *recHudHost) buildView() func() {
	return func() {
		uikit.ApplyRootSurface(ui.Current(), false)
		ui.Dynamic(func() {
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
				case pkgrec.StatePaused:
					label = fmt.Sprintf("❚❚ %s", formatHudDuration(snap.Elapsed))
					tone = components.ToneWarning
				case pkgrec.StateFinalizing:
					label = i18n.T("保存中…", "Saving…")
					tone = components.ToneAccent
				default:
					label = fmt.Sprintf("● %s · %df", formatHudDuration(snap.Elapsed), snap.FrameCount)
					tone = components.ToneDanger
				}
				uikit.StatusBadge(label, tone)
				ui.Box().Style(s.Grow(1))
				if snap.CanPauseResume && !isFinalizing {
					if snap.State == pkgrec.StatePaused {
						uikit.ChipButton(i18n.T("继续", "Resume"), "", false, func() { h.rec.Resume() })
					} else if snap.State == pkgrec.StateRecording {
						uikit.ChipButton(i18n.T("暂停", "Pause"), "", false, func() { h.rec.Pause() })
					}
				}
				if h.overlay != nil {
					uikit.ChipButton(i18n.T("标注", "Draw"), "", false, func() { h.overlay.Toggle() })
				}
				if !isFinalizing {
					uikit.PrimaryButtonSM(i18n.T("停止", "Stop"), func() { go h.rec.Stop() })
					uikit.DangerButtonSM(i18n.T("取消", "Cancel"), func() { go h.rec.Cancel() })
				}
			})
		})
	}
}

func formatHudDuration(d time.Duration) string {
	sec := int(d.Seconds())
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}
