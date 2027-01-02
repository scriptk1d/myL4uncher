package app

import (
	"context"
	"fmt"
	"image"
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

type floatingPin struct {
	id          string
	winTitle    string
	win         *desktop.Window
	revSig      *ui.Signal[uint64]
	hoverSig    *ui.Signal[bool]
	bmpMu       sync.Mutex
	bmp         *ui.Bitmap
	lastPosX    int
	lastPosY    int
	lastW       int
	lastH       int
	hasLastPos  bool
	bmpKey      string
	baseW       int
	baseH       int
	transparent bool
	wlMoveMu    sync.Mutex
	wlMoveTimer *time.Timer

	// Interactive inline modes on floating pin
	cropMode      bool
	cropDragging  bool
	cropStart     ui.Point
	cropCurr      ui.Point
	sizeEditing   bool
	sizeWSig      *ui.Signal[string]
	sizeHSig      *ui.Signal[string]
	sizeZoomSig   *ui.Signal[string]
	colorEditing  bool
	colorHexSig   *ui.Signal[string]
	lastCanvasBox ui.Rect
	repaintFn     func()
}

// pinWindowHost manages native 1:1 frameless always-on-top desktop stickers for F2 pinned captures.
type pinWindowHost struct {
	pm       *screencap.PinManager
	cfgStore *store.ConfigStore
	saveDir  func() string
	copyText func(string)
	mu       sync.Mutex
	wins     map[string]*floatingPin
	opening  map[string]bool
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
		opening: map[string]bool{},
	}
}

func (h *pinWindowHost) SetConfigStore(cs *store.ConfigStore) {
	h.mu.Lock()
	h.cfgStore = cs
	h.mu.Unlock()
}

func (h *pinWindowHost) SetCopyText(fn func(string)) {
	h.mu.Lock()
	h.copyText = fn
	h.mu.Unlock()
}

func computePinLogicalSize(item *screencap.PinItem, baseW, baseH int) (int, int) {
	if item.ThumbnailMode {
		tw, th := item.ThumbnailW, item.ThumbnailH
		if tw <= 0 || th <= 0 {
			tw, th = 160, 100
		}
		return max(48, min(2560, tw)), max(36, min(1600, th))
	}
	zoom := item.ZoomPct
	if zoom <= 0 {
		zoom = 100
	}
	var w, h int
	if item.LogicalW > 0 && item.LogicalH > 0 {
		lw, lh := item.LogicalW, item.LogicalH
		if item.RotationSteps%2 != 0 {
			lw, lh = lh, lw
		}
		w = (lw * zoom) / 100
		h = (lh * zoom) / 100
	} else {
		w = (baseW * zoom) / 100
		h = (baseH * zoom) / 100
	}
	return max(48, min(2560, w)), max(36, min(1600, h))
}

// mutatePinOrSelected mutates id, or every selected pin when id is part of a multi-selection.
func (h *pinWindowHost) mutatePinOrSelected(id string, fn func(*screencap.PinItem)) {
	cur := h.pm.Get(id)
	if cur != nil && cur.Selected && len(h.pm.SelectedItems()) > 1 {
		h.pm.UpdateSelected(fn)
		h.SyncAllPins(h.pm.Items(""))
		return
	}
	h.mutatePin(id, fn)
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
	if fp.repaintFn != nil {
		fp.repaintFn()
	}
	fp.revSig.Set(fp.revSig.Peek() + 1)
}

func (h *pinWindowHost) dismissPin(id string) {
	cur := h.pm.Get(id)
	if cur != nil && cur.Selected && len(h.pm.SelectedItems()) > 1 {
		for _, sel := range h.pm.SelectedItems() {
			h.ClosePin(sel.ID)
			h.pm.Update(sel.ID, func(p *screencap.PinItem) {
				p.Visible = false
				p.Selected = false
			})
		}
		return
	}
	h.ClosePin(id)
	if h.pm != nil {
		h.pm.Update(id, func(p *screencap.PinItem) {
			p.Visible = false
		})
	}
}

func (h *pinWindowHost) closePinToHistory(id string) {
	cur := h.pm.Get(id)
	if cur != nil && cur.Selected && len(h.pm.SelectedItems()) > 1 {
		for _, sel := range h.pm.SelectedItems() {
			h.ClosePin(sel.ID)
			h.pm.ClosePin(sel.ID)
		}
		return
	}
	h.ClosePin(id)
	if h.pm != nil {
		h.pm.ClosePin(id)
	}
}

func (h *pinWindowHost) destroyPin(id string) {
	h.ClosePin(id)
	if h.pm != nil {
		h.pm.DestroyPin(id)
	}
}

func (h *pinWindowHost) copyPinImage(id string) {
	it := h.pm.Get(id)
	if it == nil {
		return
	}
	// Preserve alpha transparency by default; AlphaBgMode is display-only unless opted in (P14).
	img := it.ExportImage(false)
	if pngBytes, err := screencap.EncodePNG(img); err == nil {
		_ = screencap.WriteImageToClipboard(img, pngBytes, desktop.Clipboard.WriteImage)
	}
}

func (h *pinWindowHost) copyPinAsFile(id string) {
	it := h.pm.Get(id)
	if it == nil {
		return
	}
	tmpDir := filepath.Join(os.TempDir(), "myl4uncher-captures")
	if outPath, err := screencap.SaveImage(it.ExportImage(false), tmpDir, "Pin_{date}_{time}_{w}x{h}", "png"); err == nil {
		if err := screencap.WriteFileToClipboard(outPath, desktop.Clipboard.WriteFiles); err != nil && h.copyText != nil {
			h.copyText(outPath)
		}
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
	_, _ = screencap.SaveImage(it.ExportImage(false), dir, "Pin_{date}_{time}_{w}x{h}", "png")
}

func (h *pinWindowHost) savePinImageAs(id string) {
	it := h.pm.Get(id)
	if it == nil {
		return
	}
	img := it.ExportImage(false)
	defaultDir := ""
	if h.saveDir != nil {
		defaultDir = h.saveDir()
	}
	go func() {
		name := fmt.Sprintf("Pin_%s.png", time.Now().Format("20060102_150405"))
		if defaultDir != "" {
			name = filepath.Join(defaultDir, name)
		}
		if chosen, err := desktop.Dialog.Save(desktop.SaveDialogOptions{
			Title:       i18n.T("贴图另存为", "Save Pin As"),
			DefaultPath: name,
		}); err == nil && strings.TrimSpace(chosen) != "" {
			ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(chosen)), ".")
			base := strings.TrimSuffix(filepath.Base(chosen), filepath.Ext(chosen))
			if ext == "" {
				ext = "png"
			}
			_, _ = screencap.SaveImage(img, filepath.Dir(chosen), base, ext)
		}
	}()
}

func (h *pinWindowHost) sharePinImage(id string) {
	it := h.pm.Get(id)
	if it == nil {
		return
	}
	tmpDir := filepath.Join(os.TempDir(), "myl4uncher-captures")
	if outPath, err := screencap.SaveImage(it.ExportImage(false), tmpDir, "PinShare_{date}_{time}", "png"); err == nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_ = screencap.ShareImageNative(ctx, outPath, it.Title)
		}()
	}
}

func (h *pinWindowHost) sendPinExternal(id string) {
	it := h.pm.Get(id)
	if it == nil || h.cfgStore == nil {
		return
	}
	cfg := h.cfgStore.Get()
	tpl := cfg.ScreenshotExtCmd
	if tpl == "" && len(cfg.Screenshot.ExternalApps) > 0 {
		tpl = cfg.Screenshot.ExternalApps[0].Command
	}
	if strings.TrimSpace(tpl) == "" {
		return
	}
	tmpDir := filepath.Join(os.TempDir(), "myl4uncher-captures")
	if outPath, err := screencap.SaveImage(it.ExportImage(false), tmpDir, "PinExt_{date}_{time}", "png"); err == nil {
		go func() {
			_ = screencap.SendToExternalApp(context.Background(), outPath, tpl)
		}()
	}
}

func (h *pinWindowHost) cycleAlphaBG(id string) {
	h.mutatePinOrSelected(id, func(p *screencap.PinItem) {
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

func (h *pinWindowHost) toggleThumbnail(id string, freeSize bool) {
	defW, defH := 160, 100
	if h.cfgStore != nil {
		sc := h.cfgStore.Get().Screenshot
		if sc.DefaultThumbW >= 48 {
			defW = sc.DefaultThumbW
		}
		if sc.DefaultThumbH >= 48 {
			defH = sc.DefaultThumbH
		}
	}
	if freeSize {
		h.pm.ToggleFreeThumbnail(id, defW, defH)
	} else {
		h.pm.ToggleFixedThumbnail(id, max(defW, defH))
	}
	if updated := h.pm.Get(id); updated != nil {
		h.OpenOrSyncPin(updated)
	}
}

func (h *pinWindowHost) handleFileOrURLDrop(paths []string) {
	if h.pm == nil || len(paths) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var nonImageFiles []string
	for _, p := range paths {
		if strings.EqualFold(filepath.Ext(p), ".gif") {
			if raw, rErr := os.ReadFile(p); rErr == nil {
				if it, gErr := h.pm.AddGIFPin(filepath.Base(p), raw); gErr == nil && it != nil {
					h.OpenOrSyncPin(it)
					continue
				}
			}
		}
		if img, err := screencap.LoadImageFromFile(ctx, p); err == nil && img != nil {
			it := h.pm.AddImagePin(filepath.Base(p), img)
			h.OpenOrSyncPin(it)
		} else {
			nonImageFiles = append(nonImageFiles, p)
		}
	}
	if len(nonImageFiles) > 0 {
		it := h.pm.AddFilePin(nonImageFiles, uikit.IsThemeDark())
		h.OpenOrSyncPin(it)
	}
}

func (h *pinWindowHost) openSizeEditor(id string, fp *floatingPin) {
	cur := h.pm.Get(id)
	if cur == nil {
		return
	}
	eff := cur.EffectiveImage()
	w, hgt := computePinLogicalSize(cur, eff.Bounds().Dx(), eff.Bounds().Dy())
	fp.sizeWSig.Set(strconv.Itoa(w))
	fp.sizeHSig.Set(strconv.Itoa(hgt))
	fp.sizeZoomSig.Set(strconv.Itoa(cur.ZoomPct))
	fp.sizeEditing = true
	fp.colorEditing = false
	fp.revSig.Set(fp.revSig.Peek() + 1)
}

func (h *pinWindowHost) applySizeEditor(id string, fp *floatingPin) {
	cur := h.pm.Get(id)
	if cur == nil {
		fp.sizeEditing = false
		return
	}
	w, errW := strconv.Atoi(strings.TrimSpace(fp.sizeWSig.Peek()))
	hgt, errH := strconv.Atoi(strings.TrimSpace(fp.sizeHSig.Peek()))
	zoom, errZ := strconv.Atoi(strings.TrimSpace(fp.sizeZoomSig.Peek()))
	fp.sizeEditing = false
	if errZ == nil && zoom >= 10 && zoom <= 500 && zoom != cur.ZoomPct {
		h.mutatePinOrSelected(id, func(p *screencap.PinItem) {
			p.ThumbnailMode = false
			p.ZoomPct = zoom
		})
	} else if errW == nil && errH == nil && w >= 32 && hgt >= 32 {
		h.pm.SetPinDimensions(id, w, hgt, !cur.ThumbnailMode)
		h.OpenOrSyncPin(h.pm.Get(id))
	}
	fp.revSig.Set(fp.revSig.Peek() + 1)
}

func (h *pinWindowHost) openColorEditor(id string, fp *floatingPin) {
	cur := h.pm.Get(id)
	if cur == nil || cur.Kind != screencap.PinColorCard {
		return
	}
	fp.colorHexSig.Set(cur.FormattedColor())
	fp.colorEditing = true
	fp.sizeEditing = false
	fp.revSig.Set(fp.revSig.Peek() + 1)
}

func (h *pinWindowHost) applyColorEditor(id string, fp *floatingPin) {
	raw := strings.TrimSpace(fp.colorHexSig.Peek())
	fp.colorEditing = false
	h.mutatePin(id, func(p *screencap.PinItem) {
		if !p.SetColorText(raw) {
			p.ColorCard = parseHexColorSimple(raw)
		}
	})
}

func (h *pinWindowHost) commitPinCrop(id string, fp *floatingPin) {
	cur := h.pm.Get(id)
	if cur == nil || cur.SourceImage == nil || fp.lastCanvasBox.W <= 0 || fp.lastCanvasBox.H <= 0 {
		fp.cropMode = false
		fp.cropDragging = false
		return
	}
	x0 := min(fp.cropStart.X, fp.cropCurr.X)
	y0 := min(fp.cropStart.Y, fp.cropCurr.Y)
	x1 := max(fp.cropStart.X, fp.cropCurr.X)
	y1 := max(fp.cropStart.Y, fp.cropCurr.Y)
	if x1-x0 < 12 || y1-y0 < 12 {
		fp.cropMode = false
		fp.cropDragging = false
		fp.revSig.Set(fp.revSig.Peek() + 1)
		return
	}
	winW := max(1, int(math.Round(float64(fp.lastCanvasBox.W))))
	winH := max(1, int(math.Round(float64(fp.lastCanvasBox.H))))
	p0, ok0 := cur.WindowToSourcePoint(clampInt(int(math.Round(float64(x0))), 0, winW-1), clampInt(int(math.Round(float64(y0))), 0, winH-1), winW, winH)
	p1, ok1 := cur.WindowToSourcePoint(clampInt(int(math.Round(float64(x1))), 0, winW-1), clampInt(int(math.Round(float64(y1))), 0, winH-1), winW, winH)
	fp.cropMode = false
	fp.cropDragging = false
	if ok0 && ok1 {
		nextCrop := image.Rect(p0.X, p0.Y, p1.X+1, p1.Y+1).Canon().Intersect(cur.SourceImage.Bounds())
		if nextCrop.Dx() >= 16 && nextCrop.Dy() >= 16 {
			h.mutatePin(id, func(p *screencap.PinItem) {
				p.CropRect = nextCrop
				if p.LogicalW > 0 && p.LogicalH > 0 {
					p.LogicalW = max(48, int(math.Round(float64(x1-x0))))
					p.LogicalH = max(36, int(math.Round(float64(y1-y0))))
				}
			})
		}
	}
	fp.revSig.Set(fp.revSig.Peek() + 1)
}

// buildPinView constructs the 1:1 borderless sticker view with multi-select, inline crop,
// size/zoom editor, live editable color card, virtual desktop toggle, and full context menu.
func (h *pinWindowHost) buildPinView(id string, fp *floatingPin) func() {
	if fp.hoverSig == nil {
		fp.hoverSig = ui.NewSignal(false)
	}
	if fp.sizeWSig == nil {
		fp.sizeWSig = ui.NewSignal("")
	}
	if fp.sizeHSig == nil {
		fp.sizeHSig = ui.NewSignal("")
	}
	if fp.sizeZoomSig == nil {
		fp.sizeZoomSig = ui.NewSignal("100")
	}
	if fp.colorHexSig == nil {
		fp.colorHexSig = ui.NewSignal("#38BDF8")
	}

	return func() {
		uikit.ApplyRootSurface(ui.Current(), fp.transparent)
		ui.Box().
			Focusable().
			AutoFocus().
			OnHover(func(inside bool) {
				fp.hoverSig.Set(inside)
			}).
			OnPointer(func(ev ui.PointerEvent) {
				if fp.cropMode {
					switch ev.Kind {
					case ui.PointerPress:
						if ev.Button == 0 {
							fp.cropDragging = true
							fp.cropStart = ui.Point{X: ev.X, Y: ev.Y}
							fp.cropCurr = ui.Point{X: ev.X, Y: ev.Y}
							if fp.repaintFn != nil {
								fp.repaintFn()
							}
						} else if ev.Button == 1 {
							fp.cropMode = false
							fp.cropDragging = false
							fp.revSig.Set(fp.revSig.Peek() + 1)
						}
					case ui.PointerMove:
						if fp.cropDragging {
							fp.cropCurr = ui.Point{X: ev.X, Y: ev.Y}
							if fp.repaintFn != nil {
								fp.repaintFn()
							}
						}
					case ui.PointerRelease:
						if fp.cropDragging {
							h.commitPinCrop(id, fp)
						}
					}
					return
				}
				if ev.Kind == ui.PointerPress && ev.Button == 0 {
					// Ctrl+Click toggles multi-select across floating pin windows!
					if ev.Mods&ui.Ctrl != 0 || ev.Mods&ui.Cmd != 0 {
						h.pm.ToggleSelected(id)
						fp.revSig.Set(fp.revSig.Peek() + 1)
						return
					}
					if ev.Clicks >= 2 {
						if ev.Mods&ui.Shift != 0 {
							h.toggleThumbnail(id, false)
						} else {
							h.dismissPin(id)
						}
					}
				}
			}).
			OnKey(func(ev ui.KeyEvent) bool {
				modPrimary := ev.Mods&ui.Ctrl != 0 || ev.Mods&ui.Cmd != 0
				if fp.sizeEditing || fp.colorEditing {
					if ev.Key == ui.KeyEscape {
						fp.sizeEditing = false
						fp.colorEditing = false
						fp.revSig.Set(fp.revSig.Peek() + 1)
						return true
					}
					return false
				}
				if fp.cropMode {
					if ev.Key == ui.KeyEscape {
						fp.cropMode = false
						fp.cropDragging = false
						fp.revSig.Set(fp.revSig.Peek() + 1)
						return true
					}
					if ev.Key == ui.KeyEnter {
						h.commitPinCrop(id, fp)
						return true
					}
				}
				if modPrimary {
					switch ev.Key {
					case ui.KeyC:
						if ev.Mods&ui.Shift != 0 {
							h.copyPinAsFile(id)
						} else {
							h.copyPinImage(id)
						}
						return true
					case ui.KeyS:
						if ev.Mods&ui.Shift != 0 {
							h.savePinImageAs(id)
						} else {
							h.savePinImage(id)
						}
						return true
					case ui.KeyW:
						h.dismissPin(id)
						return true
					}
				}
				switch ev.Key {
				case ui.KeyEscape:
					h.dismissPin(id)
					return true
				case ui.Key1:
					h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.RotationSteps = (p.RotationSteps + 3) % 4 })
					return true
				case ui.Key2:
					h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.RotationSteps = (p.RotationSteps + 1) % 4 })
					return true
				case ui.Key3:
					h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.FlipH = !p.FlipH })
					return true
				case ui.Key4:
					h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.FlipV = !p.FlipV })
					return true
				case ui.KeyG:
					h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.Grayscale = !p.Grayscale })
					return true
				case ui.KeyI:
					h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.Inverted = !p.Inverted })
					return true
				case ui.KeyT:
					h.toggleThumbnail(id, ev.Mods&ui.Shift != 0)
					return true
				case ui.KeyA:
					h.cycleAlphaBG(id)
					return true
				case ui.KeyP:
					h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.AlwaysOnTop = !p.AlwaysOnTop })
					return true
				case ui.KeyV:
					h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.AllWorkspaces = !p.AllWorkspaces })
					return true
				case ui.KeyS:
					h.pm.ToggleSolo(id)
					h.SyncAllPins(h.pm.Items(""))
					return true
				case ui.KeyX:
					fp.cropMode = !fp.cropMode
					fp.cropDragging = false
					fp.revSig.Set(fp.revSig.Peek() + 1)
					return true
				case ui.KeyZ:
					h.openSizeEditor(id, fp)
					return true
				case ui.KeyE:
					h.openColorEditor(id, fp)
					return true
				case ui.Key0:
					h.mutatePinOrSelected(id, func(p *screencap.PinItem) {
						p.ZoomPct = 100
						p.Opacity = 1.0
					})
					return true
				case ui.KeySpace:
					if cur := h.pm.Get(id); cur != nil && cur.Kind == screencap.PinGIF {
						h.pm.ToggleAnimPause(id)
						h.OpenOrSyncPin(h.pm.Get(id))
						return true
					}
				case ui.KeyComma:
					if cur := h.pm.Get(id); cur != nil && cur.Kind == screencap.PinGIF {
						h.pm.StepFrame(id, -1)
						h.OpenOrSyncPin(h.pm.Get(id))
						return true
					}
				case ui.KeyPeriod:
					if cur := h.pm.Get(id); cur != nil && cur.Kind == screencap.PinGIF {
						h.pm.StepFrame(id, 1)
						h.OpenOrSyncPin(h.pm.Get(id))
						return true
					}
				case ui.KeyBracketLeft:
					if cur := h.pm.Get(id); cur != nil && cur.Kind == screencap.PinGIF {
						sp := cur.AnimSpeed
						if sp <= 0 {
							sp = 1.0
						}
						h.pm.SetAnimSpeed(id, sp*0.5)
						return true
					}
				case ui.KeyBracketRight:
					if cur := h.pm.Get(id); cur != nil && cur.Kind == screencap.PinGIF {
						sp := cur.AnimSpeed
						if sp <= 0 {
							sp = 1.0
						}
						h.pm.SetAnimSpeed(id, sp*2.0)
						return true
					}
				case ui.KeyMinus:
					if modPrimary {
						h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.Opacity -= 0.10 })
					} else {
						h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.ZoomPct -= 10 })
					}
					return true
				case ui.KeyEqual:
					if modPrimary {
						h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.Opacity += 0.10 })
					} else {
						h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.ZoomPct += 10 })
					}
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
					h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.Opacity += delta })
					return true
				}
				cur := h.pm.Get(id)
				if cur != nil && cur.ThumbnailMode && cur.ThumbnailFree {
					step := 16
					if se.DY > 0 {
						step = -16
					}
					h.mutatePinOrSelected(id, func(p *screencap.PinItem) {
						p.ThumbnailW = clampInt(p.ThumbnailW+step, 48, 800)
						p.ThumbnailH = clampInt(p.ThumbnailH+(step*10)/16, 36, 600)
						p.FreeThumbW = p.ThumbnailW
						p.FreeThumbH = p.ThumbnailH
					})
					return true
				}
				h.mutatePinOrSelected(id, func(p *screencap.PinItem) {
					step := max(2, int(math.Round(float64(max(20, p.ZoomPct))*0.08)))
					if se.DY > 0 {
						p.ZoomPct -= step
					} else {
						p.ZoomPct += step
					}
				})
				return true
			}).
			ContextMenu(func(m *ui.Menu) {
				uikit.StyleMenu(m)
				cur := h.pm.Get(id)
				m.Item(i18n.T("复制贴图 (Ctrl+C)", "Copy Image (Ctrl+C)")).OnClick(func() { h.copyPinImage(id) })
				m.Item(i18n.T("复制为文件 (Ctrl+Shift+C)", "Copy as File (Ctrl+Shift+C)")).OnClick(func() { h.copyPinAsFile(id) })
				m.Item(i18n.T("快速保存 (Ctrl+S)", "Quick Save (Ctrl+S)")).OnClick(func() { h.savePinImage(id) })
				m.Item(i18n.T("另存为… (Ctrl+Shift+S)", "Save As… (Ctrl+Shift+S)")).OnClick(func() { h.savePinImageAs(id) })
				m.Item(i18n.T("原生分享", "Native Share")).OnClick(func() { h.sharePinImage(id) })
				m.Item(i18n.T("发送到外部程序", "Send to External App")).OnClick(func() { h.sendPinExternal(id) })
				m.Separator()
				if cur != nil && cur.Kind == screencap.PinColorCard {
					m.Item(i18n.T("编辑颜色卡片 (E)", "Edit Color Card (E)")).OnClick(func() { h.openColorEditor(id, fp) })
					m.Item(i18n.T("复制色值", "Copy Color Value")).OnClick(func() {
						if h.copyText != nil {
							h.copyText(cur.FormattedColor())
						}
					})
					m.Separator()
				}
				m.Item(i18n.T("输入尺寸 / 缩放比例 (Z)", "Set Size / Zoom (Z)")).OnClick(func() { h.openSizeEditor(id, fp) })
				m.Item(i18n.T("裁剪贴图 (X)", "Crop Pin (X)")).OnClick(func() {
					fp.cropMode = !fp.cropMode
					fp.cropDragging = false
					fp.revSig.Set(fp.revSig.Peek() + 1)
				})
				if cur != nil && !cur.CropRect.Empty() {
					m.Item(i18n.T("重置裁剪", "Reset Crop")).OnClick(func() {
						h.mutatePin(id, func(p *screencap.PinItem) { p.CropRect = image.Rectangle{} })
					})
				}
				m.Item(i18n.T("逆时针旋转 90° (1)", "Rotate 90° CCW (1)")).OnClick(func() {
					h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.RotationSteps = (p.RotationSteps + 3) % 4 })
				})
				m.Item(i18n.T("顺时针旋转 90° (2)", "Rotate 90° CW (2)")).OnClick(func() {
					h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.RotationSteps = (p.RotationSteps + 1) % 4 })
				})
				m.Item(i18n.T("水平镜像 (3)", "Flip Horizontal (3)")).OnClick(func() {
					h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.FlipH = !p.FlipH })
				})
				m.Item(i18n.T("垂直镜像 (4)", "Flip Vertical (4)")).OnClick(func() {
					h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.FlipV = !p.FlipV })
				})
				m.Item(i18n.T("灰度转换 (G)", "Grayscale (G)")).OnClick(func() {
					h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.Grayscale = !p.Grayscale })
				})
				m.Item(i18n.T("反色 (I)", "Invert Colors (I)")).OnClick(func() {
					h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.Inverted = !p.Inverted })
				})
				m.Separator()
				m.Item(i18n.T("固定尺寸缩略图 (T)", "Fixed-Size Thumbnail (T)")).OnClick(func() { h.toggleThumbnail(id, false) })
				m.Item(i18n.T("自由尺寸缩略图 (Shift+T)", "Free-Size Thumbnail (Shift+T)")).OnClick(func() { h.toggleThumbnail(id, true) })
				m.Item(i18n.T("切换透明底色 (A)", "Cycle Alpha Background (A)")).OnClick(func() { h.cycleAlphaBG(id) })
				if cur != nil {
					topLbl := i18n.T("取消窗口置顶 (P)", "Disable Always-on-Top (P)")
					if !cur.AlwaysOnTop {
						topLbl = i18n.T("启用窗口置顶 (P)", "Enable Always-on-Top (P)")
					}
					m.Item(topLbl).OnClick(func() {
						h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.AlwaysOnTop = !p.AlwaysOnTop })
					})
					wsLbl := i18n.T("仅在当前虚拟桌面显示 (V)", "Current Virtual Desktop Only (V)")
					if !cur.AllWorkspaces {
						wsLbl = i18n.T("在所有虚拟桌面显示 (V)", "Show on All Virtual Desktops (V)")
					}
					m.Item(wsLbl).OnClick(func() {
						h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.AllWorkspaces = !p.AllWorkspaces })
					})
					m.Item(i18n.T("Solo 独显模式 (S)", "Solo Mode (S)")).OnClick(func() {
						h.pm.ToggleSolo(id)
						h.SyncAllPins(h.pm.Items(""))
					})
					selLbl := i18n.T("加入多选 (Ctrl+点击)", "Add to Multi-Select (Ctrl+Click)")
					if cur.Selected {
						selLbl = i18n.T("取消多选 (Ctrl+点击)", "Remove from Multi-Select")
					}
					m.Item(selLbl).OnClick(func() {
						h.pm.ToggleSelected(id)
						fp.revSig.Set(fp.revSig.Peek() + 1)
					})
					m.Item(i18n.T("鼠标穿透（可在贴图管理恢复）", "Ghost Click-Through")).OnClick(func() {
						h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.ClickThrough = !p.ClickThrough })
					})
					groups, _ := h.pm.Groups()
					if len(groups) > 1 {
						m.Separator()
						for _, g := range groups {
							grp := g
							if grp == cur.Group {
								continue
							}
							m.Item(i18n.T("移至分组: ", "Move to Group: ") + grp).OnClick(func() {
								h.pm.MovePinToGroup(id, grp)
							})
						}
					}
				}
				m.Separator()
				m.Item(i18n.T("隐藏贴图 (Esc / 双击)", "Hide Pin (Esc / Double-Click)")).OnClick(func() { h.dismissPin(id) })
				m.Item(i18n.T("关闭贴图（可恢复）", "Close Pin (Recoverable)")).OnClick(func() { h.closePinToHistory(id) })
				m.Item(i18n.T("永久销毁贴图", "Destroy Pin Permanently")).OnClick(func() { h.destroyPin(id) })
			}).
			Style(s.Dynamic(func() s.Attr {
				_ = fp.revSig.Get()
				cur := h.pm.Get(id)
				bw := float32(1)
				bc := s.Palette.Accent
				if cur != nil && cur.Selected {
					bw = 3
					bc = s.RGB(245, 158, 11)
				} else if fp.transparent && cur != nil && (cur.AlphaBgMode == "" || cur.AlphaBgMode == screencap.AlphaBgTransparent) && !fp.hoverSig.Get() && !fp.cropMode {
					bw = 0
				}
				bg := s.Background(s.Palette.Background)
				if fp.transparent {
					bg = s.Background(s.Transparent)
				}
				return s.Of(uikit.PageFill, bg, s.Position(s.Relative), s.BorderWidth(bw), s.BorderColor(bc), s.Radius(0))
			})).
			Children(func() {
				// 1:1 full-bleed draggable pinned image surface
				var pinCanvas ui.Element
				canvasBg := s.Background(s.Palette.Background)
				if fp.transparent {
					canvasBg = s.Background(s.Transparent)
				}
				pinCanvas = ui.Box().
					Draw(func(p *ui.Painter, r ui.Rect) {
						fp.lastCanvasBox = r
						fp.bmpMu.Lock()
						b := fp.bmp
						fp.bmpMu.Unlock()
						if b != nil {
							p.Image(b, r, ui.FillBox)
						}
					}).
					DragWindow().
					Style(s.Width(s.Fill), s.Height(s.Fill), canvasBg, s.Radius(0))
				fp.repaintFn = func() { pinCanvas.Repaint() }

				// Inline Crop Capture Surface / Size Editor / Color Card Editor / Hover Corner Pill
				ui.Dynamic(func() {
					_ = fp.revSig.Get()
					cur := h.pm.Get(id)
					if cur == nil {
						return
					}

					if fp.cropMode {
						var cropEl ui.Element
						cropEl = ui.Box().
							OnPointer(func(ev ui.PointerEvent) {
								switch ev.Kind {
								case ui.PointerPress:
									if ev.Button == 0 {
										fp.cropDragging = true
										fp.cropStart = ui.Point{X: ev.X, Y: ev.Y}
										fp.cropCurr = ui.Point{X: ev.X, Y: ev.Y}
										cropEl.Repaint()
									} else if ev.Button == 1 {
										fp.cropMode = false
										fp.cropDragging = false
										fp.revSig.Set(fp.revSig.Peek() + 1)
									}
								case ui.PointerMove:
									if fp.cropDragging {
										fp.cropCurr = ui.Point{X: ev.X, Y: ev.Y}
										cropEl.Repaint()
									}
								case ui.PointerRelease:
									if fp.cropDragging {
										h.commitPinCrop(id, fp)
									}
								}
							}).
							Draw(func(p *ui.Painter, r ui.Rect) {
								p.Border(r, s.Palette.Accent, 2, 0)
								if fp.cropDragging {
									x0 := min(fp.cropStart.X, fp.cropCurr.X)
									y0 := min(fp.cropStart.Y, fp.cropCurr.Y)
									w := float32(math.Abs(float64(fp.cropCurr.X - fp.cropStart.X)))
									hgt := float32(math.Abs(float64(fp.cropCurr.Y - fp.cropStart.Y)))
									p.Border(ui.Rect{X: r.X + x0, Y: r.Y + y0, W: w, H: hgt}, s.RGB(245, 158, 11), 2, 0)
								}
							}).
							Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill), s.Cursor(s.CursorCrosshair), s.Radius(0))
					}

					if fp.sizeEditing {
						ui.Row().Style(
							s.Position(s.Absolute), s.Left(4), s.Top(4),
							s.Direction(s.Horizontal), s.Padding(4, 6), s.Gap(4), s.Align(s.Center), s.Wrap(true),
							s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Radius(0),
						).Children(func() {
							ui.Text("W:").Style(s.FontSize(10.5))
							ui.TextInput(fp.sizeWSig).OnSubmit(func() { h.applySizeEditor(id, fp) }).Style(s.Width(50), s.Height(22), uikit.SquareInput)
							ui.Text("H:").Style(s.FontSize(10.5))
							ui.TextInput(fp.sizeHSig).OnSubmit(func() { h.applySizeEditor(id, fp) }).Style(s.Width(50), s.Height(22), uikit.SquareInput)
							ui.Text("%:").Style(s.FontSize(10.5))
							ui.TextInput(fp.sizeZoomSig).OnSubmit(func() { h.applySizeEditor(id, fp) }).Style(s.Width(44), s.Height(22), uikit.SquareInput)
							uikit.PrimaryButtonSM("OK", func() { h.applySizeEditor(id, fp) })
						})
						return
					}

					if fp.colorEditing && cur.Kind == screencap.PinColorCard {
						ui.Row().Style(
							s.Position(s.Absolute), s.Left(4), s.Top(4),
							s.Direction(s.Horizontal), s.Padding(4, 6), s.Gap(4), s.Align(s.Center),
							s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Radius(0),
						).Children(func() {
							ui.TextInput(fp.colorHexSig).
								Placeholder("#38BDF8").
								OnSubmit(func() { h.applyColorEditor(id, fp) }).
								AutoFocus().
								Style(s.Width(86), s.Height(22), uikit.SquareInput)
							uikit.PrimaryButtonSM("OK", func() { h.applyColorEditor(id, fp) })
						})
						return
					}

					if !fp.hoverSig.Get() && !cur.Selected && !fp.cropMode {
						return
					}

					ui.Row().Style(
						s.Position(s.Absolute), s.Right(4), s.Top(4),
						s.Direction(s.Horizontal), s.Padding(2, 4), s.Gap(2), s.Align(s.Center),
						s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong), s.Radius(0),
					).Children(func() {
						if cur.Selected {
							ui.Text("✓").Style(s.FontSize(10.5), s.FontWeight(s.Bold), s.TextColor(s.RGB(245, 158, 11)))
						}
						if cur.Kind == screencap.PinColorCard {
							uikit.ChipButton("✎", i18n.T("编辑颜色 (E)", "Edit Color (E)"), false, func() { h.openColorEditor(id, fp) })
						}
						uikit.ChipButton("⧉", i18n.T("复制 (Ctrl+C)", "Copy"), false, func() { h.copyPinImage(id) })
						uikit.ChipButton("↻", i18n.T("旋转 (2)", "Rotate"), false, func() {
							h.mutatePinOrSelected(id, func(p *screencap.PinItem) { p.RotationSteps = (p.RotationSteps + 1) % 4 })
						})
						uikit.ChipButton("✂", i18n.T("裁剪 (X)", "Crop (X)"), fp.cropMode, func() {
							fp.cropMode = !fp.cropMode
							fp.cropDragging = false
							fp.revSig.Set(fp.revSig.Peek() + 1)
						})
						uikit.ChipButton("×", i18n.T("隐藏 (Esc)", "Hide"), false, func() { h.dismissPin(id) })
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
	if h.opening == nil {
		h.opening = map[string]bool{}
	}
	fp, exists := h.wins[item.ID]
	if !exists && h.opening[item.ID] {
		h.mu.Unlock()
		return
	}
	if !exists {
		if !item.Visible {
			h.mu.Unlock()
			return
		}
		h.opening[item.ID] = true
		defer func(id string) {
			h.mu.Lock()
			delete(h.opening, id)
			h.mu.Unlock()
		}(item.ID)
	}
	h.mu.Unlock()

	cacheKey := item.RenderCacheKey()
	var bmp *ui.Bitmap
	var baseW, baseH int
	var hasAlpha bool

	if exists && fp != nil && fp.win != nil {
		if fp.win.IsDestroyed() {
			h.mu.Lock()
			delete(h.wins, item.ID)
			h.mu.Unlock()
			return
		}
		fp.bmpMu.Lock()
		needRebuild := fp.bmp == nil || fp.bmpKey != cacheKey
		baseW, baseH = fp.baseW, fp.baseH
		fp.bmpMu.Unlock()
		if needRebuild {
			unscaled := item.DisplayUnscaledImage()
			bmp = ui.NewBitmap(unscaled)
			itemID := item.ID
			bmp.ReleasePixelsWith(func() (image.Image, error) {
				if cur := h.pm.Get(itemID); cur != nil {
					return cur.DisplayUnscaledImage(), nil
				}
				return nil, nil
			})
			baseW, baseH = unscaled.Bounds().Dx(), unscaled.Bounds().Dy()
			fp.bmpMu.Lock()
			fp.bmp = bmp
			fp.bmpKey = cacheKey
			fp.baseW = baseW
			fp.baseH = baseH
			fp.bmpMu.Unlock()
		}
		w, hgt := computePinLogicalSize(item, baseW, baseH)
		fp.bmpMu.Lock()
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
			if needRebuild {
				fp.revSig.Set(fp.revSig.Peek() + 1)
			}
			if fp.repaintFn != nil {
				fp.repaintFn()
			}
			fp.win.SetAlwaysOnTop(item.AlwaysOnTop)
			fp.win.SetVisibleOnAllWorkspaces(item.AllWorkspaces)
			fp.win.SetOpacity(item.Opacity)
			fp.win.SetIgnoreMouseEvents(item.ClickThrough)
			fp.win.SetSize(w, hgt)
			if desktop.NeedsWaylandCompositorMove() && fp.winTitle != "" {
				if item.HasScreenPos && posChanged {
					// Coalesce rapid zoom/scroll updates so KWin IPC never throttles GPU frame rate.
					tx, ty, tw, th, ka, title := item.ScreenX, item.ScreenY, w, hgt, item.AlwaysOnTop, fp.winTitle
					fp.wlMoveMu.Lock()
					if fp.wlMoveTimer != nil {
						fp.wlMoveTimer.Stop()
					}
					fp.wlMoveTimer = time.AfterFunc(45*time.Millisecond, func() {
						desktop.UpdateWaylandPanelPosition(title, tx, ty, tw, th, ka)
					})
					fp.wlMoveMu.Unlock()
				} else if needRebuild {
					go desktop.SetWaylandWindowKeepAbove(fp.winTitle, item.AlwaysOnTop)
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

	unscaled := item.DisplayUnscaledImage()
	bmp = ui.NewBitmap(unscaled)
	itemID := item.ID
	bmp.ReleasePixelsWith(func() (image.Image, error) {
		if cur := h.pm.Get(itemID); cur != nil {
			return cur.DisplayUnscaledImage(), nil
		}
		return nil, nil
	})
	baseW, baseH = unscaled.Bounds().Dx(), unscaled.Bounds().Dy()
	hasAlpha = screencap.HasTransparency(unscaled)
	w, hgt := computePinLogicalSize(item, baseW, baseH)

	winTitle := fmt.Sprintf("myL4uncher Pin [%s]", item.ID)
	revSig := ui.NewSignal[uint64](1)
	fp = &floatingPin{
		id:          item.ID,
		winTitle:    winTitle,
		revSig:      revSig,
		hoverSig:    ui.NewSignal(false),
		bmp:         bmp,
		bmpKey:      cacheKey,
		baseW:       baseW,
		baseH:       baseH,
		transparent: hasAlpha,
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
		h.pm.SetInitialPositionQuiet(id, sx, sy)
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
					h.pm.SetInitialPositionQuiet(id, nx, ny)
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
		Transparent:    hasAlpha,
		DisableShadow:  true,
		AlwaysOnTop:    item.AlwaysOnTop,
		SkipTaskbar:    true,
		Hidden:         true,
		Content:        ui.View(h.buildPinView(id, fp)),
	})
	if win == nil {
		return
	}
	win.SetOpacity(item.Opacity)
	win.SetIgnoreMouseEvents(item.ClickThrough)
	win.SetVisibleOnAllWorkspaces(item.AllWorkspaces)
	win.OnFileDrop(func(e *desktop.FileDropEvent) {
		if len(e.Paths) > 0 {
			h.handleFileOrURLDrop(e.Paths)
		}
	})
	win.OnClosed(func() {
		h.mu.Lock()
		delete(h.wins, id)
		delete(h.opening, id)
		h.mu.Unlock()
		fp.bmpMu.Lock()
		fp.bmp = nil
		fp.bmpMu.Unlock()
		reclaimMemorySoon(400 * time.Millisecond)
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
	delete(h.opening, id)
	h.mu.Unlock()
	if fp != nil {
		fp.bmpMu.Lock()
		fp.bmp = nil
		fp.bmpMu.Unlock()
		if fp.win != nil && !fp.win.IsDestroyed() {
			fp.win.Close()
		}
		reclaimMemorySoon(400 * time.Millisecond)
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
	for _, it := range items {
		if it.Visible {
			h.mu.Lock()
			_, open := h.wins[it.ID]
			inFlight := h.opening[it.ID]
			h.mu.Unlock()
			if !open && !inFlight {
				h.OpenOrSyncPin(it)
			}
		}
	}
}
