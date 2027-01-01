package app

import (
	"sync"

	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	"github.com/scriptk1d/nothing/desktop"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

type floatingPin struct {
	id     string
	win    *desktop.Window
	revSig *ui.Signal[uint64]
	bmpMu  sync.Mutex
	bmp    *ui.Bitmap
}

// pinWindowHost manages native frameless always-on-top OS windows for pinned screenshots and cards.
type pinWindowHost struct {
	pm   *screencap.PinManager
	mu   sync.Mutex
	wins map[string]*floatingPin
}

func newPinWindowHost(pm *screencap.PinManager) *pinWindowHost {
	return &pinWindowHost{
		pm:   pm,
		wins: map[string]*floatingPin{},
	}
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

// buildPinView constructs the reactive floating pin window view for a pin ID.
func (h *pinWindowHost) buildPinView(id string, fp *floatingPin) func() {
	return func() {
		ui.Dynamic(func() {
			_ = fp.revSig.Get()
			cur := h.pm.Get(id)
			if cur == nil {
				return
			}
			ui.Column().
				Focusable().
				OnKey(func(ev ui.KeyEvent) bool {
					modPrimary := ev.Mods&ui.Ctrl != 0 || ev.Mods&ui.Cmd != 0
					if modPrimary && ev.Key == ui.KeyC {
						h.copyPinImage(id)
						return true
					}
					switch ev.Key {
					case ui.KeyEscape:
						h.ClosePin(id)
						return true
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
					delta := 15
					if se.DY > 0 {
						delta = -15
					}
					h.mutatePin(id, func(p *screencap.PinItem) { p.ZoomPct += delta })
					return true
				}).
				Style(uikit.PageFill, s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Radius(0)).
				Children(func() {
					// Compact draggable industrial title strip
					ui.Row().DragWindow().Style(
						s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(28), s.Padding(2, 6), s.Gap(4), s.Align(s.Center),
						s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(0),
					).Children(func() {
						ui.Text(cur.Title).Style(s.FontSize(11), s.FontWeight(s.Semibold))
						ui.Box().Style(s.Grow(1))
						uikit.ChipButton("⧉", "", false, func() { h.copyPinImage(id) })
						uikit.ChipButton("▦", "", cur.AlphaBgMode != screencap.AlphaBgCheckerboard, func() { h.cycleAlphaBG(id) })
						uikit.ChipButton("↻", "", false, func() {
							h.mutatePin(id, func(p *screencap.PinItem) { p.RotationSteps = (p.RotationSteps + 1) % 4 })
						})
						uikit.ChipButton("-", "", false, func() {
							h.mutatePin(id, func(p *screencap.PinItem) { p.Opacity -= 0.15 })
						})
						uikit.ChipButton("+", "", false, func() {
							h.mutatePin(id, func(p *screencap.PinItem) { p.Opacity += 0.15 })
						})
						uikit.ChipButton("×", "", false, func() {
							h.ClosePin(id)
						})
					})

					// Pinned bitmap surface
					ui.Box().Draw(func(p *ui.Painter, r ui.Rect) {
						fp.bmpMu.Lock()
						b := fp.bmp
						fp.bmpMu.Unlock()
						if b != nil {
							p.Image(b, r, ui.Contain)
						}
					}).DragWindow().Style(s.Width(s.Fill), s.Grow(1), s.Background(s.Palette.Background), s.Radius(0))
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
	w := max(160, min(960, eff.Bounds().Dx()))
	hgt := max(100, min(720, eff.Bounds().Dy()+28))

	if exists && fp != nil && fp.win != nil {
		fp.bmpMu.Lock()
		fp.bmp = bmp
		fp.bmpMu.Unlock()
		fp.revSig.Set(fp.revSig.Peek() + 1)
		fp.win.SetAlwaysOnTop(item.AlwaysOnTop)
		fp.win.SetOpacity(item.Opacity)
		fp.win.SetIgnoreMouseEvents(item.ClickThrough)
		fp.win.SetSize(w, hgt)
		if item.Visible {
			fp.win.Show()
		} else {
			fp.win.Hide()
		}
		return
	}

	revSig := ui.NewSignal[uint64](1)
	fp = &floatingPin{
		id:     item.ID,
		revSig: revSig,
		bmp:    bmp,
	}

	id := item.ID
	view := h.buildPinView(id, fp)

	win := desktop.NewWindow(desktop.WindowOptions{
		Title:       item.Title,
		Width:       w,
		Height:      hgt,
		Frameless:   true,
		AlwaysOnTop: item.AlwaysOnTop,
		SkipTaskbar: true,
		Content:     ui.View(view),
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
	if fp != nil && fp.win != nil {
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
