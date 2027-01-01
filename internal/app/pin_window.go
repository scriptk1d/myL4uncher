package app

import (
	"fmt"
	"sync"

	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	"github.com/scriptk1d/nothing/desktop"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

type floatingPin struct {
	id         string
	winTitle   string
	win        *desktop.Window
	revSig     *ui.Signal[uint64]
	hoverSig   *ui.Signal[bool]
	bmpMu      sync.Mutex
	bmp        *ui.Bitmap
	lastPosX   int
	lastPosY   int
	lastW      int
	lastH      int
	hasLastPos bool
}

// pinWindowHost manages native 1:1 frameless always-on-top desktop stickers for F2 pinned captures.
type pinWindowHost struct {
	pm      *screencap.PinManager
	saveDir func() string
	mu      sync.Mutex
	wins    map[string]*floatingPin
}

func newPinWindowHost(pm *screencap.PinManager, saveDir ...func() string) *pinWindowHost {
	var sd func() string
	if len(saveDir) > 0 {
		sd = saveDir[0]
	}
	return &pinWindowHost{
		pm:      pm,
		saveDir: sd,
		wins:    map[string]*floatingPin{},
	}
}

func computePinLogicalSize(item *screencap.PinItem, effBoundsW, effBoundsH int) (int, int) {
	w, h := effBoundsW, effBoundsH
	if item.LogicalW > 0 && item.LogicalH > 0 && !item.ThumbnailMode {
		zoom := item.ZoomPct
		if zoom <= 0 {
			zoom = 100
		}
		lw, lh := item.LogicalW, item.LogicalH
		if item.RotationSteps%2 != 0 {
			lw, lh = lh, lw
		}
		w = (lw * zoom) / 100
		h = (lh * zoom) / 100
	}
	return max(48, min(2560, w)), max(36, min(1600, h))
}

func (h *pinWindowHost) mutatePin(id string, fn func(*screencap.PinItem)) {
	if !h.pm.Update(id, fn) {
		return
	}
	updated := h.pm.Get(id)
	if updated == nil {
		return
	}
	h.mu.Lock()
	fp := h.wins[id]
	h.mu.Unlock()
	if fp == nil {
		return
	}
	if fp.win != nil {
		h.OpenOrSyncPin(updated)
		return
	}
	fp.bmpMu.Lock()
	fp.bmp = ui.NewBitmap(updated.EffectiveImage())
	fp.bmpMu.Unlock()
	fp.revSig.Set(fp.revSig.Peek() + 1)
}

func (h *pinWindowHost) dismissPin(id string) {
	h.ClosePin(id)
	if h.pm != nil {
		h.pm.Update(id, func(p *screencap.PinItem) {
			p.Visible = false
		})
	}
}

func (h *pinWindowHost) copyPinImage(id string) {
	it := h.pm.Get(id)
	if it == nil {
		return
	}
	img := it.EffectiveImage()
	if pngBytes, err := screencap.EncodePNG(img); err == nil {
		_ = screencap.WriteImageToClipboard(img, pngBytes, desktop.Clipboard.WriteImage)
	}
}

func (h *pinWindowHost) savePinImage(id string) {
	it := h.pm.Get(id)
	if it == nil {
		return
	}
	dir := ""
	if h.saveDir != nil {
		dir = h.saveDir()
	}
	_, _ = screencap.SaveImage(it.EffectiveImage(), dir, "Pin_{date}_{time}_{w}x{h}", "png")
}

func (h *pinWindowHost) cycleAlphaBG(id string) {
	h.mutatePin(id, func(p *screencap.PinItem) {
		switch p.AlphaBgMode {
		case screencap.AlphaBgCheckerboard:
			p.AlphaBgMode = screencap.AlphaBgWhite
		case screencap.AlphaBgWhite:
			p.AlphaBgMode = screencap.AlphaBgBlack
		case screencap.AlphaBgBlack:
			p.AlphaBgMode = screencap.AlphaBgTransparent
		default:
			p.AlphaBgMode = screencap.AlphaBgCheckerboard
		}
	})
}

// buildPinView constructs the 1:1 borderless sticker view with hover-revealed corner controls and context menu.
func (h *pinWindowHost) buildPinView(id string, fp *floatingPin) func() {
	if fp.hoverSig == nil {
		fp.hoverSig = ui.NewSignal(false)
	}
	return func() {
		uikit.ApplyRootSurface(ui.Current(), false)
		ui.Box().
			Focusable().
			AutoFocus().
			OnHover(func(inside bool) {
				fp.hoverSig.Set(inside)
			}).
			OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks >= 2 {
					h.dismissPin(id)
				}
			}).
			OnKey(func(ev ui.KeyEvent) bool {
				modPrimary := ev.Mods&ui.Ctrl != 0 || ev.Mods&ui.Cmd != 0
				if modPrimary && ev.Key == ui.KeyC {
					h.copyPinImage(id)
					return true
				}
				if modPrimary && ev.Key == ui.KeyS {
					h.savePinImage(id)
					return true
				}
				switch ev.Key {
				case ui.KeyEscape, ui.KeyW:
					if ev.Key == ui.KeyEscape || modPrimary {
						h.dismissPin(id)
						return true
					}
				case ui.Key1:
					h.mutatePin(id, func(p *screencap.PinItem) { p.RotationSteps = (p.RotationSteps + 3) % 4 })
					return true
				case ui.Key2:
					h.mutatePin(id, func(p *screencap.PinItem) { p.RotationSteps = (p.RotationSteps + 1) % 4 })
					return true
				case ui.Key3:
					h.mutatePin(id, func(p *screencap.PinItem) { p.FlipH = !p.FlipH })
					return true
				case ui.Key4:
					h.mutatePin(id, func(p *screencap.PinItem) { p.FlipV = !p.FlipV })
					return true
				case ui.KeyG:
					h.mutatePin(id, func(p *screencap.PinItem) { p.Grayscale = !p.Grayscale })
					return true
				case ui.KeyI:
					h.mutatePin(id, func(p *screencap.PinItem) { p.Inverted = !p.Inverted })
					return true
				case ui.KeyT:
					h.mutatePin(id, func(p *screencap.PinItem) { p.ThumbnailMode = !p.ThumbnailMode })
					return true
				case ui.KeyA:
					h.cycleAlphaBG(id)
					return true
				}
				return false
			}).
			OnScroll(func(se ui.ScrollEvent) bool {
				if se.DY == 0 {
					return false
				}
				modPrimary := se.Mods&ui.Ctrl != 0 || se.Mods&ui.Cmd != 0
				if modPrimary {
					delta := 0.10
					if se.DY > 0 {
						delta = -0.10
					}
					h.mutatePin(id, func(p *screencap.PinItem) { p.Opacity += delta })
					return true
				}
				delta := 10
				if se.DY > 0 {
					delta = -10
				}
				h.mutatePin(id, func(p *screencap.PinItem) { p.ZoomPct += delta })
				return true
			}).
			ContextMenu(func(m *ui.Menu) {
				uikit.StyleMenu(m)
				cur := h.pm.Get(id)
				m.Item(i18n.T("复制贴图 (Ctrl+C)", "Copy Image (Ctrl+C)")).OnClick(func() { h.copyPinImage(id) })
				m.Item(i18n.T("另存为 PNG (Ctrl+S)", "Save PNG (Ctrl+S)")).OnClick(func() { h.savePinImage(id) })
				m.Separator()
				m.Item(i18n.T("顺时针旋转 90° (2)", "Rotate 90° CW (2)")).OnClick(func() {
					h.mutatePin(id, func(p *screencap.PinItem) { p.RotationSteps = (p.RotationSteps + 1) % 4 })
				})
				m.Item(i18n.T("水平镜像 (3)", "Flip Horizontal (3)")).OnClick(func() {
					h.mutatePin(id, func(p *screencap.PinItem) { p.FlipH = !p.FlipH })
				})
				m.Item(i18n.T("灰度开关 (G)", "Toggle Grayscale (G)")).OnClick(func() {
					h.mutatePin(id, func(p *screencap.PinItem) { p.Grayscale = !p.Grayscale })
				})
				m.Item(i18n.T("反色开关 (I)", "Invert Colors (I)")).OnClick(func() {
					h.mutatePin(id, func(p *screencap.PinItem) { p.Inverted = !p.Inverted })
				})
				m.Item(i18n.T("缩略图折叠 (T)", "Thumbnail Mode (T)")).OnClick(func() {
					h.mutatePin(id, func(p *screencap.PinItem) { p.ThumbnailMode = !p.ThumbnailMode })
				})
				m.Item(i18n.T("切换透明底色 (A)", "Cycle Alpha Background (A)")).OnClick(func() { h.cycleAlphaBG(id) })
				if cur != nil {
					m.Item(i18n.T("鼠标穿透（可在贴图管理恢复）", "Ghost Click-Through")).OnClick(func() {
						h.mutatePin(id, func(p *screencap.PinItem) { p.ClickThrough = !p.ClickThrough })
					})
				}
				m.Separator()
				m.Item(i18n.T("关闭贴图 (Esc / 双击)", "Close Pin (Esc / Double-Click)")).OnClick(func() { h.dismissPin(id) })
			}).
			Style(uikit.PageFill, s.Position(s.Relative), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Radius(0)).
			Children(func() {
				// 1:1 full-bleed draggable pinned image surface (no permanent title bar shifting coordinates)
				ui.Box().
					Draw(func(p *ui.Painter, r ui.Rect) {
						fp.bmpMu.Lock()
						b := fp.bmp
						fp.bmpMu.Unlock()
						if b != nil {
							p.Image(b, r, ui.FillBox)
						}
					}).
					DragWindow().
					Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background), s.Radius(0))

				// Hover-only compact corner control pill
				ui.Dynamic(func() {
					_ = fp.revSig.Get()
					if !fp.hoverSig.Get() {
						return
					}
					cur := h.pm.Get(id)
					if cur == nil {
						return
					}
					ui.Row().Style(
						s.Position(s.Absolute), s.Right(4), s.Top(4),
						s.Direction(s.Horizontal), s.Padding(2, 4), s.Gap(2), s.Align(s.Center),
						s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong), s.Radius(0),
					).Children(func() {
						uikit.ChipButton("⧉", i18n.T("复制", "Copy"), false, func() { h.copyPinImage(id) })
						uikit.ChipButton("↻", i18n.T("旋转", "Rotate"), false, func() {
							h.mutatePin(id, func(p *screencap.PinItem) { p.RotationSteps = (p.RotationSteps + 1) % 4 })
						})
						uikit.ChipButton("×", i18n.T("关闭 (Esc)", "Close"), false, func() { h.dismissPin(id) })
					})
				})
			})
	}
}

func (h *pinWindowHost) OpenOrSyncPin(item *screencap.PinItem) {
	if item == nil {
		return
	}
	h.mu.Lock()
	fp, exists := h.wins[item.ID]
	h.mu.Unlock()

	eff := item.EffectiveImage()
	bmp := ui.NewBitmap(eff)
	w, hgt := computePinLogicalSize(item, eff.Bounds().Dx(), eff.Bounds().Dy())

	if exists && fp != nil && fp.win != nil {
		if fp.win.IsDestroyed() {
			h.mu.Lock()
			delete(h.wins, item.ID)
			h.mu.Unlock()
			return
		}
		fp.bmpMu.Lock()
		fp.bmp = bmp
		posChanged := !fp.hasLastPos || fp.lastPosX != item.ScreenX || fp.lastPosY != item.ScreenY || fp.lastW != w || fp.lastH != hgt
		if item.HasScreenPos {
			fp.lastPosX, fp.lastPosY = item.ScreenX, item.ScreenY
			fp.lastW, fp.lastH = w, hgt
			fp.hasLastPos = true
		}
		fp.bmpMu.Unlock()

		applySync := func() {
			if fp.win == nil || fp.win.IsDestroyed() {
				return
			}
			fp.revSig.Set(fp.revSig.Peek() + 1)
			fp.win.SetAlwaysOnTop(item.AlwaysOnTop)
			fp.win.SetOpacity(item.Opacity)
			fp.win.SetIgnoreMouseEvents(item.ClickThrough)
			fp.win.SetSize(w, hgt)
			if desktop.NeedsWaylandCompositorMove() && fp.winTitle != "" {
				if item.HasScreenPos && posChanged {
					desktop.UpdateWaylandPanelPosition(fp.winTitle, item.ScreenX, item.ScreenY, w, hgt, item.AlwaysOnTop)
				} else {
					desktop.SetWaylandWindowKeepAbove(fp.winTitle, item.AlwaysOnTop)
				}
			}
			if item.Visible {
				fp.win.Show()
			} else {
				fp.win.Hide()
			}
		}
		fp.win.Update(applySync)
		return
	}

	if !item.Visible {
		return
	}

	winTitle := fmt.Sprintf("myL4uncher Pin [%s]", item.ID)
	revSig := ui.NewSignal[uint64](1)
	fp = &floatingPin{
		id:       item.ID,
		winTitle: winTitle,
		revSig:   revSig,
		hoverSig: ui.NewSignal(false),
		bmp:      bmp,
	}

	id := item.ID
	sx, sy := item.ScreenX, item.ScreenY
	if !item.HasScreenPos {
		pt := desktop.Screen.CursorScreenPoint()
		if desktop.IsWaylandSession() && pt.X == 0 && pt.Y == 0 {
			if wx, wy, ok := desktop.QueryWaylandCursorPosFresh(); ok {
				pt = desktop.Point{X: wx, Y: wy}
			}
		}
		disp := desktop.Screen.DisplayNearestPoint(pt)
		sx = pt.X - w/2
		sy = pt.Y - hgt/2
		if disp.WorkArea.Width > 0 && disp.WorkArea.Height > 0 {
			sx = max(disp.WorkArea.X+8, min(sx, disp.WorkArea.X+max(8, disp.WorkArea.Width-w-8)))
			sy = max(disp.WorkArea.Y+8, min(sy, disp.WorkArea.Y+max(8, disp.WorkArea.Height-hgt-8)))
		}
		h.pm.Update(id, func(p *screencap.PinItem) {
			p.ScreenX = sx
			p.ScreenY = sy
			p.HasScreenPos = true
		})
	}
	fp.lastPosX, fp.lastPosY = sx, sy
	fp.lastW, fp.lastH = w, hgt
	fp.hasLastPos = true

	if desktop.NeedsWaylandCompositorMove() {
		desktop.EnsureWaylandPanelRule(winTitle, sx, sy, w, hgt, item.AlwaysOnTop)
		desktop.OnWaylandPanelDragged(winTitle, func(nx, ny int) {
			fp.bmpMu.Lock()
			fp.lastPosX = nx
			fp.lastPosY = ny
			fp.hasLastPos = true
			fp.bmpMu.Unlock()
			if fp.win != nil && !fp.win.IsDestroyed() {
				fp.win.Update(func() {
					h.pm.Update(id, func(p *screencap.PinItem) {
						p.ScreenX = nx
						p.ScreenY = ny
						p.HasScreenPos = true
					})
				})
			}
		})
	}

	win := desktop.NewWindow(desktop.WindowOptions{
		Title:          winTitle,
		Width:          w,
		Height:         hgt,
		UseContentSize: true,
		Position:       &desktop.Point{X: sx, Y: sy},
		Frameless:      true,
		AlwaysOnTop:    item.AlwaysOnTop,
		SkipTaskbar:    true,
		Content:        ui.View(h.buildPinView(id, fp)),
	})
	if win == nil {
		return
	}
	win.SetOpacity(item.Opacity)
	win.SetIgnoreMouseEvents(item.ClickThrough)
	win.SetVisibleOnAllWorkspaces(true)
	win.OnClosed(func() {
		h.mu.Lock()
		delete(h.wins, id)
		h.mu.Unlock()
	})

	fp.win = win
	h.mu.Lock()
	h.wins[id] = fp
	h.mu.Unlock()
	if item.Visible {
		win.Show()
	}
}

func (h *pinWindowHost) ClosePin(id string) {
	h.mu.Lock()
	fp := h.wins[id]
	delete(h.wins, id)
	h.mu.Unlock()
	if fp != nil && fp.win != nil && !fp.win.IsDestroyed() {
		fp.win.Close()
	}
}

func (h *pinWindowHost) SyncAllPins(items []*screencap.PinItem) {
	active := make(map[string]*screencap.PinItem, len(items))
	for _, it := range items {
		active[it.ID] = it
	}
	h.mu.Lock()
	existingIDs := make([]string, 0, len(h.wins))
	for id := range h.wins {
		existingIDs = append(existingIDs, id)
	}
	h.mu.Unlock()

	for _, id := range existingIDs {
		it, ok := active[id]
		if !ok {
			h.ClosePin(id)
			continue
		}
		h.OpenOrSyncPin(it)
	}
}
