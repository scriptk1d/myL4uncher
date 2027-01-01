package app

import (
	"fmt"
	"image/color"
	"log"
	"runtime"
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

const recOverlayToolbarH = 36

// safeRecover logs any unexpected Go panic in UI or worker callbacks without crashing the host process.
func safeRecover(scope string) {
	if r := recover(); r != nil {
		log.Printf("myL4uncher recovered panic in %s: %v", scope, r)
	}
}

// recOverlayHost manages an optional always-on-top frameless desktop annotation window
// that lets users draw live arrows, boxes, freehand strokes, highlights, and step badges
// directly over the desktop during GIF, MP4, or WebM screen recording.
type recOverlayHost struct {
	layer *pkgrec.LiveAnnotationLayer

	mu              sync.Mutex
	win             *desktop.Window
	canvasReady     bool
	canvasEl        ui.Element
	repaintPending  bool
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
		// Keep the top toolbar clickable while passing clicks on the drawing area through to desktop apps.
		width := max(480, int(h.lastRect.W))
		if width < 480 {
			width = 960
		}
		w.SetInputRegion([]desktop.Rectangle{{X: 0, Y: 0, Width: width, Height: recOverlayToolbarH + 4}})
		return
	}
	w.SetInputRegion(nil)
}

func (h *recOverlayHost) buildView() func() {
	return func() {
		defer safeRecover("recOverlayHost.buildView")
		uikit.ApplyRootSurface(ui.Current(), true)
		var canvasEl ui.Element
		ui.Column().
			Focusable().
			OnKey(func(ev ui.KeyEvent) bool {
				defer safeRecover("recOverlayHost.OnKey")
				if (ev.Mods&ui.Ctrl != 0 || ev.Mods&ui.Cmd != 0) && ev.Key == ui.KeyZ {
					if h.layer != nil && h.layer.Undo() {
						canvasEl.Repaint()
						h.revSig.Set(h.revSig.Peek() + 1)
					}
					return true
				}
				if ev.Key == ui.KeyEscape {
					// Defer close to next main-loop tick so we never re-enter RunOnMain inside GTK key dispatch.
					go h.Close()
					return true
				}
				return false
			}).
			Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Transparent), s.BorderWidth(2), s.BorderColor(s.Palette.Accent), s.Radius(0)).
			Children(func() {
				// Floating solid opaque industrial annotation toolbar
				ui.Dynamic(func() {
					defer safeRecover("recOverlayHost.toolbar")
					_ = i18n.LangSignal.Get()
					_ = h.revSig.Get()
					tool := h.toolSig.Get()
					ct := h.clickThroughSig.Get()
					_ = h.colorSig.Get()

					ui.Row().DragWindow().Style(
						s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(recOverlayToolbarH), s.Padding(4, 8), s.Gap(4), s.Align(s.Center),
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
							if h.layer != nil && h.layer.Undo() {
								canvasEl.Repaint()
								h.revSig.Set(h.revSig.Peek() + 1)
							}
						})
						uikit.ChipButton(i18n.T("清空", "Clear"), "", false, func() {
							if h.layer != nil {
								h.layer.Clear()
							}
							canvasEl.Repaint()
							h.revSig.Set(h.revSig.Peek() + 1)
						})
						uikit.ChipButton(i18n.T("穿透", "Ghost"), "", ct, func() {
							next := !ct
							h.clickThroughSig.Set(next)
							h.mu.Lock()
							w := h.win
							h.mu.Unlock()
							h.applyClickThrough(w, next)
						})
						uikit.ChipButton("×", "", false, func() { go h.Close() })
					})
				})

				// Stable transparent live drawing canvas rendered with zero-allocation pure vector ui.Painter
				canvasEl = ui.Box().
					Label("Live Recording Annotation Surface").
					OnPointer(func(ev ui.PointerEvent) {
						defer safeRecover("recOverlayHost.OnPointer")
						if h.layer == nil || h.lastRect.W <= 0 || h.lastRect.H <= 0 {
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
									Tool:        screencap.ToolNumber,
									X:           nx,
									Y:           ny,
									Color:       screencap.FromNRGBA(col),
									StrokeWidth: 22,
									FontScale:   2,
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
								StrokeWidth:    3.5,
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
						defer safeRecover("recOverlayHost.Draw")
						h.lastRect = r
						var items []screencap.Annotation
						vis := true
						if h.layer != nil {
							items, vis, _ = h.layer.Snapshot()
						}
						uikit.DrawNormalizedAnnotations(
							p, r, items, vis,
							h.dragging, h.toolSig.Peek(), h.colorSig.Peek(),
							h.dragStart, h.dragCurr, h.dragPoints,
						)
					}).
					Style(s.Width(s.Fill), s.Grow(1), s.Background(s.Transparent), s.Radius(0))

				h.mu.Lock()
				h.canvasEl = canvasEl
				h.canvasReady = true
				h.mu.Unlock()
			})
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
	if w != nil && !w.IsDestroyed() {
		w.Close()
	}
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
	// On Wayland, keep SkipTaskbar=false so the live annotation window uses an XDG toplevel instead of
	// creating a second conflicting wlr-layer-shell surface alongside the floating recording HUD bar.
	skipTaskbar := !desktop.IsWaylandSession()
	win := desktop.NewWindow(desktop.WindowOptions{
		Title:         "Live Recording Annotations",
		Width:         960,
		Height:        580,
		Frameless:     true,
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
	})
	h.mu.Lock()
	h.win = win
	h.mu.Unlock()
	win.Show()
}

// Toggle opens or closes the native always-on-top live recording annotation overlay window.
// Must be called from a background goroutine (never synchronously inside a GTK main-thread callback).
func (h *recOverlayHost) Toggle() {
	if h == nil {
		return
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
		Width:         470,
		Height:        42,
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
		x := disp.Bounds.X + max(0, (disp.Bounds.Width-470)/2)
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
					label = fmt.Sprintf("● %s · %df", formatHudDuration(snap.Elapsed), snap.FrameCount)
					tone = components.ToneDanger
				}
				uikit.StatusBadge(label, tone)
				ui.Box().Style(s.Grow(1))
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
						if h.rec != nil {
							go func() {
								defer safeRecover("recHudHost.Stop")
								h.rec.Stop()
							}()
						}
					})
					uikit.DangerButtonSM(i18n.T("取消", "Cancel"), func() {
						if h.rec != nil {
							go func() {
								defer safeRecover("recHudHost.Cancel")
								h.rec.Cancel()
							}()
						}
					})
				}
			})
		})
	}
}

func formatHudDuration(d time.Duration) string {
	sec := int(d.Seconds())
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}
