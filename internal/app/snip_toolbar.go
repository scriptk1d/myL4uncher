package app

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	"github.com/scriptk1d/nothing/desktop"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

// Proportional solid circle SVGs for the 1-5 pen tip selectors in the contextual bar.
var snipDotIcons = [5]*ui.SVG{
	ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><circle cx="8" cy="8" r="1.8"/></svg>`)),
	ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><circle cx="8" cy="8" r="3.0"/></svg>`)),
	ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><circle cx="8" cy="8" r="4.2"/></svg>`)),
	ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><circle cx="8" cy="8" r="5.3"/></svg>`)),
	ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><circle cx="8" cy="8" r="6.4"/></svg>`)),
}

// --- Compact Pure-Icon Floating Screen Toolbar & Contextual Drop-Down Property Bar ---

func (ss *snipOverlaySession) computeToolbarPlacement(hasStyleRow, hasMoreRow bool) (rightInset, topY float32) {
	estW := min(float32(560), max(340, ss.canvasW-16))
	tbH := float32(34)
	if hasStyleRow {
		tbH += 38
	}
	if hasMoreRow {
		tbH += 36
	}
	sel := ss.selRect
	rightInset = ss.canvasW - (sel.X + sel.W)
	maxRight := max(8, ss.canvasW-estW-8)
	rightInset = max(8, min(rightInset, maxRight))

	y := sel.Y + sel.H + 6
	if y+tbH > ss.canvasH-8 {
		y = sel.Y - tbH - 6
	}
	if y < 8 {
		y = max(8, min(sel.Y+sel.H-tbH-8, ss.canvasH-tbH-8))
	}
	return rightInset, y
}

func snipDivider() {
	ui.Box().Style(
		s.Width(1), s.Height(18), s.Margin(0, 2),
		s.Background(s.Palette.BorderStrong), s.Radius(0),
	)
}

func snipIconBtn(svg *ui.SVG, a11yLabel, tooltip string, active, disabled bool, onClick func()) {
	bg := s.Palette.Surface
	fg := s.Palette.Text
	if active {
		bg = s.Palette.Accent
		fg = s.RGB(255, 255, 255)
	} else if disabled {
		fg = s.Palette.TextMuted
	}
	box := ui.Box().
		Label(a11yLabel).
		Tooltip(tooltip).
		Style(
			s.Width(28), s.Height(28),
			s.Justify(s.Center), s.Align(s.Center),
			s.Background(bg), s.Radius(0),
			s.When(!active && !disabled, s.Hover(s.Background(s.Palette.SurfaceHover))),
			s.When(!disabled, s.Cursor(s.CursorPointer)),
		).
		Children(func() {
			ui.Icon(svg).Style(s.Width(16), s.Height(16), s.TextColor(fg))
		})
	if !disabled && onClick != nil {
		box.OnClick(onClick)
	}
}

func snipSubIconBtn(svg *ui.SVG, a11yLabel, tooltip string, active bool, onClick func()) {
	bg := s.Palette.Surface
	fg := s.Palette.Text
	if active {
		bg = s.Palette.Accent
		fg = s.RGB(255, 255, 255)
	}
	ui.Box().
		Label(a11yLabel).
		Tooltip(tooltip).
		OnClick(onClick).
		Style(
			s.Width(26), s.Height(26),
			s.Justify(s.Center), s.Align(s.Center),
			s.Background(bg), s.Radius(0),
			s.When(!active, s.Hover(s.Background(s.Palette.SurfaceHover))),
			s.Cursor(s.CursorPointer),
		).
		Children(func() {
			ui.Icon(svg).Style(s.Width(15), s.Height(15), s.TextColor(fg))
		})
}

func blendOverSolid(fg color.NRGBA, bgR, bgG, bgB uint8, alphaPct int) s.Color {
	a := float64(clampInt(alphaPct, 10, 100)) / 100.0
	r := uint8(float64(fg.R)*a + float64(bgR)*(1-a))
	g := uint8(float64(fg.G)*a + float64(bgG)*(1-a))
	b := uint8(float64(fg.B)*a + float64(bgB)*(1-a))
	return s.RGB(r, g, b)
}

func (ss *snipOverlaySession) renderActiveColorTile(activeCol color.NRGBA) {
	op := ss.pal.OpacityPct
	ui.Box().
		Label(i18n.T("调色板", "Palette")).
		Tooltip(fmt.Sprintf("%s (%d%%)", i18n.T("当前颜色：点击自定义/分享调色板，滚轮调透明度", "Active color: click to edit/share palette, scroll for opacity"), op)).
		OnClick(func() {
			ss.palEditing = !ss.palEditing
			ss.bumpToolbar()
		}).
		OnScroll(func(se ui.ScrollEvent) bool {
			if se.DY == 0 {
				return false
			}
			delta := 5
			if se.DY > 0 {
				delta = -5
			}
			ss.pal.AdjustOpacity(delta)
			ss.persistPalette()
			ss.applyStyleToSelectedAnnotation()
			ss.bumpToolbar()
			return true
		}).
		Draw(func(p *ui.Painter, r ui.Rect) {
			// Crisp 4px checkerboard composited with active color at live opacity
			cell := float32(4)
			for cy := float32(0); cy < r.H; cy += cell {
				for cx := float32(0); cx < r.W; cx += cell {
					var bg uint8 = 232
					if (int(cx/cell)+int(cy/cell))%2 == 1 {
						bg = 186
					}
					cw := min(cell, r.W-cx)
					ch := min(cell, r.H-cy)
					p.Fill(ui.Rect{X: r.X + cx, Y: r.Y + cy, W: cw, H: ch}, blendOverSolid(activeCol, bg, bg, bg, op), 0)
				}
			}
			// Compact bottom-right rainbow corner accent matching the reference picker tile
			stripes := []s.Color{
				s.RGB(239, 68, 68),
				s.RGB(245, 158, 11),
				s.RGB(34, 197, 94),
				s.RGB(56, 189, 248),
				s.RGB(168, 85, 247),
			}
			for i, col := range stripes {
				sz := float32(10 - i*2)
				if sz <= 0 {
					break
				}
				p.Fill(ui.Rect{X: r.X + r.W - sz, Y: r.Y + r.H - sz, W: sz, H: sz}, col, 0)
			}
			p.Border(r, s.Palette.BorderStrong, 1, 0)
		}).
		Style(s.Width(26), s.Height(26), s.Radius(0), s.Cursor(s.CursorPointer))
}

func (ss *snipOverlaySession) renderSwatchCell(idx int, activeCol color.NRGBA) {
	c := ss.pal.Swatches[idx].ToNRGBA()
	isCur := c.R == activeCol.R && c.G == activeCol.G && c.B == activeCol.B
	bw := float32(1)
	bc := s.Palette.BorderStrong
	if isCur {
		bw = 2
		bc = s.Palette.Accent
	}
	iCopy := idx
	ui.Box().
		Tooltip(i18n.T("点击选色；拖拽可重排调色板；滚轮调透明度", "Click to pick; drag to reorder; scroll for opacity")).
		OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button == 0 {
					ss.swatchDragFrom = iCopy
				}
			case ui.PointerRelease:
				if ss.swatchDragFrom >= 0 && ss.swatchDragFrom != iCopy {
					if ss.pal.MoveSwatch(ss.swatchDragFrom, iCopy) {
						ss.persistPalette()
						ss.bumpToolbar()
					}
				} else {
					ss.pal.SetToolColor(ss.activeTool, c)
					ss.persistPalette()
					ss.applyStyleToSelectedAnnotation()
					ss.bumpToolbar()
				}
				ss.swatchDragFrom = -1
			}
		}).
		OnHover(func(inside bool) {
			if inside && ss.swatchDragFrom >= 0 && ss.swatchDragFrom != iCopy {
				if ss.pal.MoveSwatch(ss.swatchDragFrom, iCopy) {
					ss.swatchDragFrom = iCopy
					ss.persistPalette()
					ss.bumpToolbar()
				}
			}
		}).
		Style(
			s.Width(12), s.Height(12), s.Radius(0),
			s.Background(s.RGB(c.R, c.G, c.B)),
			s.BorderWidth(bw), s.BorderColor(bc),
			s.Cursor(s.CursorPointer),
		)
}

// renderFloatingTextEditor renders the on-spot text annotation input inside its own reactive island
// (watching only textEditSig) so toolbar/status updates never destroy GtkIMContext or interrupt IME.
func (ss *snipOverlaySession) renderFloatingTextEditor() {
	if !ss.selLocked || !ss.textEditing {
		ss.textInputEl = ui.Element{}
		return
	}
	tx := max(8, min(ss.textPosDIP.X, ss.canvasW-280))
	ty := max(8, min(ss.textPosDIP.Y, ss.canvasH-44))
	ui.Row().Style(
		s.Position(s.Absolute), s.Left(tx), s.Top(ty),
		s.Direction(s.Horizontal), s.Padding(4, 6), s.Gap(4), s.Align(s.Center),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Radius(0),
	).Children(func() {
		inp := ui.TextInput(ss.textDraftSig).
			Placeholder(i18n.T("输入标注文字（Enter确认）…", "Type label (Enter)…")).
			OnSubmit(func() {
				ss.commitPendingText()
				ss.requestRepaint()
				ss.bumpToolbar()
			}).
			AutoFocus().
			Style(s.Width(210), s.Height(26), uikit.SquareInput)
		ss.textInputEl = inp
		inp.Focus()
		if desktop.IsWaylandSession() && ss.win != nil && !ss.win.IsDestroyed() {
			win := ss.win
			time.AfterFunc(35*time.Millisecond, func() {
				desktop.RunOnMain(func() {
					defer safeRecover("snipTextEditor.waylandFocus")
					if ss.textEditing && ss.textInputEl == inp && !win.IsDestroyed() {
						win.Focus()
						inp.Focus()
					}
				})
			})
		}
		snipSubIconBtn(snipIconCheck, "OK", i18n.T("确认文字", "Confirm Text"), true, func() {
			ss.commitPendingText()
			ss.requestRepaint()
			ss.bumpToolbar()
		})
	})
}

// computeDimmedAreaPlacement finds a position (leftX, topY) strictly inside the dark dimmed region
// outside ss.selRect (preferring above -> right -> left -> below) so info bars and QR/OCR cards
// never cover the captured content unless the capture fills the entire display.
func (ss *snipOverlaySession) computeDimmedAreaPlacement(w, h float32, preferTopBar bool) (float32, float32) {
	const pad = float32(6)
	sel := ss.selRect
	maxX := max(pad, ss.canvasW-w-pad)
	maxY := max(pad, ss.canvasH-h-pad)

	// 1. Above selection (top dimmed strip)
	if sel.Y >= h+pad*2 {
		return max(pad, min(sel.X, maxX)), sel.Y - h - pad
	}
	if !preferTopBar {
		// 2. Right of selection (right dimmed strip)
		if ss.canvasW-(sel.X+sel.W) >= w+pad*2 {
			return sel.X + sel.W + pad, max(pad, min(sel.Y, maxY))
		}
		// 3. Left of selection (left dimmed strip)
		if sel.X >= w+pad*2 {
			return sel.X - w - pad, max(pad, min(sel.Y, maxY))
		}
	}
	// 4. Below selection (bottom dimmed strip)
	if ss.canvasH-(sel.Y+sel.H) >= h+pad*2 {
		return max(pad, min(sel.X, maxX)), sel.Y + sel.H + pad
	}
	// 5. Right/Left dimmed strips as fallback for top bar when top & bottom are tight
	if ss.canvasW-(sel.X+sel.W) >= w+pad*2 {
		return sel.X + sel.W + pad, max(pad, min(sel.Y, maxY))
	}
	if sel.X >= w+pad*2 {
		return sel.X - w - pad, max(pad, min(sel.Y, maxY))
	}
	// 6. Full-screen capture fallback: top-left inset
	return max(pad, min(sel.X+pad, maxX)), max(pad, min(sel.Y+pad, maxY))
}

func truncateInlinePreview(raw string, maxRunes int) string {
	single := strings.Join(strings.Fields(raw), " ")
	runes := []rune(single)
	if len(runes) <= maxRunes {
		return single
	}
	return string(runes[:maxRunes]) + "…"
}

func (ss *snipOverlaySession) renderSelectionInfoBar() {
	imgR := ss.dipRectToImageRect(ss.selRect)
	dimText := screencap.FormatDimension(imgR.Dx(), imgR.Dy(), ss.sizeUnit, ss.dispScale)
	if ss.cornerRadius > 0 {
		dimText += fmt.Sprintf(" · R%d", ss.cornerRadius)
	}
	if ss.aspectRatio != screencap.RatioFree {
		dimText += " · " + string(ss.aspectRatio)
	}
	qrText := ss.currentAutoQR()
	estW := float32(190)
	if qrText != "" {
		estW += 190
	}
	if ss.statusBanner != "" {
		estW += 120
	}
	bx, by := ss.computeDimmedAreaPlacement(estW, 28, true)

	ui.Row().Style(
		s.Position(s.Absolute), s.Left(bx), s.Top(by),
		s.Direction(s.Horizontal), s.Padding(1, 6), s.Gap(4), s.Align(s.Center),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong), s.Radius(0),
	).Children(func() {
		ui.Box().
			Label("选区尺寸").
			Tooltip(i18n.T("点击切换 px / dip 单位；方向键移框，Ctrl+方向键微调四边", "Click to toggle px / dip; Arrows move box, Ctrl+Arrows adjust 4 edges")).
			OnClick(func() {
				if ss.sizeUnit == screencap.UnitPX {
					ss.sizeUnit = screencap.UnitDIP
				} else {
					ss.sizeUnit = screencap.UnitPX
				}
				ss.requestRepaint()
				ss.bumpToolbar()
			}).
			Style(s.Padding(0, 3), s.Height(24), s.Justify(s.Center), s.Align(s.Center), s.Cursor(s.CursorPointer), s.Radius(0)).
			Children(func() {
				ui.Text(dimText).Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			})

		snipDivider()
		snipSubIconBtn(snipIconSize, "微调尺寸", i18n.T("输入选区尺寸 / 圆角 / 长宽比 (Ctrl+G)", "Edit Size / Corner / Ratio (Ctrl+G)"), ss.dimEditing, func() {
			if ss.dimEditing {
				ss.dimEditing = false
			} else {
				ss.openDimEditor()
			}
			ss.bumpToolbar()
		})
		snipSubIconBtn(snipIconRefresh, "刷新底图", i18n.T("刷新截图底图 (F5)", "Refresh Base Image (F5)"), false, ss.refreshBaseCapture)

		// Automatically recognized QR/barcode inline pill in the dimmed area (click to copy full payload)
		if qrText != "" {
			copyQR := func() {
				if ss.host != nil && ss.host.deps.CopyText != nil {
					ss.host.deps.CopyText(qrText)
				}
				ss.statusBanner = i18n.T("已复制二维码", "QR copied")
				ss.requestRepaint()
				ss.bumpToolbar()
			}
			snipDivider()
			ui.Row().
				Label("自动识别二维码").
				Tooltip(fmt.Sprintf("%s\n%s", i18n.T("点击复制完整二维码内容：", "Click to copy full QR payload:"), qrText)).
				OnClick(copyQR).
				Style(
					s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Padding(0, 4), s.Height(24),
					s.Hover(s.Background(s.Palette.SurfaceHover)), s.Cursor(s.CursorPointer), s.Radius(0),
				).
				Children(func() {
					ui.Icon(snipIconQR).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Accent))
					ui.Text(truncateInlinePreview(qrText, 22)).Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
					ui.Icon(snipIconCopy).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
				})
		}

		if ss.statusBanner != "" {
			snipDivider()
			ui.Text(truncateInlinePreview(ss.statusBanner, 24)).Style(s.FontSize(11), s.TextColor(s.Palette.Accent))
		}
	})
}

func (ss *snipOverlaySession) renderFloatingOverlays() {
	if !ss.selLocked || (ss.gesture != gestureNone && ss.gesture != gesturePolyline) {
		return
	}

	// 1. Top Dimmed-Area Info & Auto-QR Bar (never occludes capture content)
	ss.renderSelectionInfoBar()

	// 2. Inline Custom Dimension / Corner Radius / Unit / Aspect Ratio Editor
	if ss.dimEditing {
		dx, dy := ss.computeDimmedAreaPlacement(460, 40, true)
		ui.Row().Style(
			s.Position(s.Absolute), s.Left(dx), s.Top(dy),
			s.Direction(s.Horizontal), s.Padding(6, 8), s.Gap(6), s.Align(s.Center), s.Wrap(true),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Radius(0),
		).Children(func() {
			ui.Text("W:").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			ui.TextInput(ss.dimWSig).OnSubmit(ss.applyDimEditor).Style(s.Width(64), s.Height(24), uikit.SquareInput)
			ui.Text("H:").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			ui.TextInput(ss.dimHSig).OnSubmit(ss.applyDimEditor).Style(s.Width(64), s.Height(24), uikit.SquareInput)
			uikit.ChipButton(string(ss.sizeUnit), i18n.T("切换 px/dip (U)", "Toggle px/dip (U)"), false, func() {
				if ss.sizeUnit == screencap.UnitPX {
					ss.sizeUnit = screencap.UnitDIP
				} else {
					ss.sizeUnit = screencap.UnitPX
				}
				ss.openDimEditor()
				ss.requestRepaint()
				ss.bumpToolbar()
			})
			ui.Text(i18n.T("圆角:", "R:")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			ui.TextInput(ss.dimRadiusSig).OnSubmit(ss.applyDimEditor).Style(s.Width(44), s.Height(24), uikit.SquareInput)
			for _, ar := range []screencap.AspectRatio{screencap.RatioFree, screencap.Ratio1x1, screencap.Ratio4x3, screencap.Ratio3x2, screencap.Ratio16x9, screencap.Ratio21x9} {
				r := ar
				uikit.ChipButton(string(r), "", ss.aspectRatio == r, func() {
					ss.aspectRatio = r
					if r != screencap.RatioFree {
						imgR := ss.dipRectToImageRect(ss.selRect)
						constrained := screencap.ConstrainRect(imgR, r)
						sx, sy := ss.imageScale()
						ss.selRect = clampDIPRect(ui.Rect{
							X: ss.selRect.X,
							Y: ss.selRect.Y,
							W: float32(float64(constrained.Dx()) / max(0.01, sx)),
							H: float32(float64(constrained.Dy()) / max(0.01, sy)),
						}, ss.canvasW, ss.canvasH)
					}
					ss.requestRepaint()
					ss.bumpToolbar()
				})
			}
			snipSubIconBtn(snipIconCheck, "Apply", i18n.T("应用尺寸", "Apply"), true, ss.applyDimEditor)
			snipSubIconBtn(snipIconClose, "CloseDim", i18n.T("关闭", "Close"), false, func() {
				ss.dimEditing = false
				ss.bumpToolbar()
			})
		})
	}

	// 3. Inline Custom Palette & Share Editor Popover (placed in dimmed area outside selection)
	if ss.palEditing {
		px, py := ss.computeDimmedAreaPlacement(390, 156, false)
		ui.Column().Style(
			s.Position(s.Absolute), s.Left(px), s.Top(py), s.Width(390),
			s.Padding(8), s.Gap(6),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Radius(0),
		).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(i18n.T("自定义调色板与笔尖数 (1-5)", "Custom Palette & Pen Tips (1-5)")).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.Grow(1))
				snipSubIconBtn(snipIconClose, "ClosePal", i18n.T("关闭", "Close"), false, func() {
					ss.palEditing = false
					ss.bumpToolbar()
				})
			})
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Text(i18n.T("笔尖数:", "Tips:")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				for n := 1; n <= 5; n++ {
					cnt := n
					uikit.ChipButton(fmt.Sprintf("%d", cnt), "", ss.pal.EffectivePenCount() == cnt, func() {
						ss.pal.PenCount = cnt
						ss.pal.Normalize()
						ss.penSlot = ss.pal.ActiveSlot
						ss.persistPalette()
						ss.bumpToolbar()
					})
				}
			})
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.TextInput(ss.palHexSig).Placeholder("#38BDF8").Style(s.Width(96), s.Height(24), uikit.SquareInput)
				uikit.SecondaryButtonSM(i18n.T("添加色块", "+ Swatch"), func() {
					c := parseHexColorSimple(ss.palHexSig.Peek())
					if ss.pal.AddSwatch(c) {
						ss.persistPalette()
						ss.bumpToolbar()
					}
				})
				uikit.ChipButton(i18n.T("重置默认", "Reset"), "", false, func() {
					ss.pal = screencap.DefaultPaletteConfig()
					ss.penSlot = ss.pal.ActiveSlot
					ss.persistPalette()
					ss.bumpToolbar()
				})
			})
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.TextInput(ss.palJSONSig).Placeholder(`{"swatches":[...]}`).Style(s.Grow(1), s.Height(24), uikit.SquareInput)
				uikit.ChipButton(i18n.T("导出", "Export"), "", false, func() {
					if js, err := ss.pal.ExportPaletteJSON(); err == nil {
						ss.palJSONSig.Set(js)
						if ss.host != nil && ss.host.deps.CopyText != nil {
							ss.host.deps.CopyText(js)
						}
						ss.statusBanner = i18n.T("已导出色板 JSON", "Exported palette")
						ss.requestRepaint()
					}
				})
				uikit.ChipButton(i18n.T("导入", "Import"), "", false, func() {
					if imported, err := screencap.ImportPaletteJSON(ss.palJSONSig.Peek()); err == nil {
						ss.pal = imported
						ss.penSlot = ss.pal.ActiveSlot
						ss.persistPalette()
						ss.statusBanner = i18n.T("已导入色板", "Imported palette")
						ss.requestRepaint()
						ss.bumpToolbar()
					}
				})
			})
		})
	}

	// 4. Floating OCR / QR Extraction Result Card (placed strictly in dimmed area outside selection)
	if res := ss.extractResSig.Get(); res != "" {
		rx, ry := ss.computeDimmedAreaPlacement(340, 180, false)
		ui.Column().Style(
			s.Position(s.Absolute), s.Left(rx), s.Top(ry), s.Width(340), s.MaxHeight(220),
			s.Padding(8), s.Gap(6),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Radius(0),
		).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Text(i18n.T("识别结果（点击复制）", "Extracted Output (Click to Copy)")).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.Grow(1))
				snipSubIconBtn(snipIconCopy, "CopyOCR", i18n.T("复制结果", "Copy"), false, func() {
					if ss.host != nil && ss.host.deps.CopyText != nil {
						ss.host.deps.CopyText(res)
					}
					ss.statusBanner = i18n.T("已复制识别内容", "Copied output")
					ss.bumpToolbar()
				})
				snipSubIconBtn(snipIconClose, "CloseOCR", i18n.T("关闭", "Close"), false, func() {
					ss.extractResSig.Set("")
					ss.bumpToolbar()
				})
			})
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(140)).Children(func() {
				ui.Box().
					OnClick(func() {
						if ss.host != nil && ss.host.deps.CopyText != nil {
							ss.host.deps.CopyText(res)
						}
						ss.statusBanner = i18n.T("已复制识别内容", "Copied output")
						ss.bumpToolbar()
					}).
					Style(s.Cursor(s.CursorPointer), s.Radius(0)).
					Children(func() {
						ui.Text(res).Style(s.FontSize(11.5))
					})
			})
		})
	}

	// 4b. Searchable Scrollable System Font Dropdown Popover (lists ALL installed system fonts, zero wheel-switching)
	if ss.fontPickerOpen {
		allFonts := ss.ensureFontOptions()
		fx, fy := ss.computeDimmedAreaPlacement(280, 300, false)
		ui.Column().Style(
			s.Position(s.Absolute), s.Left(fx), s.Top(fy), s.Width(280),
			s.Padding(6), s.Gap(5),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Radius(0),
		).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Text(fmt.Sprintf(i18n.T("选择系统字体 (%d)", "System Fonts (%d)"), len(allFonts))).
					Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.Grow(1))
				snipSubIconBtn(snipIconClose, "CloseFonts", i18n.T("关闭字体列表", "Close Font Picker"), false, func() {
					ss.fontPickerOpen = false
					if ss.fontFilterSig != nil {
						ss.fontFilterSig.Set("")
					}
					ss.bumpToolbar()
				})
			})
			ui.TextInput(ss.fontFilterSig).
				Placeholder(i18n.T("搜索字体名称…", "Search installed fonts…")).
				Style(s.Width(s.Fill), s.Height(24), uikit.SquareInput)
			ui.Dynamic(func() {
				q := strings.ToLower(strings.TrimSpace(ss.fontFilterSig.Get()))
				cur := strings.TrimSpace(ss.fontFamily)
				var filtered []screencap.FontOption
				for _, opt := range allFonts {
					if q == "" || strings.Contains(strings.ToLower(opt.Name), q) {
						filtered = append(filtered, opt)
					}
				}
				ui.ScrollView().Style(
					s.Width(s.Fill), s.Height(220),
					s.Background(s.Palette.Background),
					s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong), s.Radius(0),
				).Children(func() {
					if len(filtered) == 0 {
						ui.Text(i18n.T("未找到匹配字体", "No matching fonts")).
							Style(s.Padding(8), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						return
					}
					for _, opt := range filtered {
						fam := opt.Name
						active := strings.EqualFold(cur, fam) || (fam == "Auto" && (cur == "" || strings.EqualFold(cur, "auto")))
						display := fam
						if fam == "Auto" {
							display = i18n.T("自动（多语言 CJK+Latin）", "Auto (Multilingual)")
						}
						bg := s.Palette.Background
						fg := s.Palette.Text
						if active {
							bg = s.Palette.Accent
							fg = s.RGB(255, 255, 255)
						}
						ui.Row().
							Label("字体:"+fam).
							OnClick(func() {
								ss.selectFontFamily(fam)
							}).
							Style(
								s.Direction(s.Horizontal), s.Align(s.Center), s.Padding(4, 8), s.Gap(6),
								s.Background(bg), s.Cursor(s.CursorPointer), s.Radius(0),
								s.When(!active, s.Hover(s.Background(s.Palette.SurfaceHover))),
							).
							Children(func() {
								ui.Text(display).Style(s.FontSize(11.5), s.TextColor(fg), s.Grow(1))
								if active {
									ui.Text("✓").Style(s.FontSize(11.5), s.FontWeight(s.Bold), s.TextColor(fg))
								}
							})
					}
				})
			})
		})
	}

	// 5. Compact Pure-Icon Floating Toolbar + Contextual Drop-Down Property Bar
	hasStyleRow := ss.activeTool != screencap.ToolSelect || ss.doc.SelectedID != 0
	hasMoreRow := ss.moreToolsOpen
	tbRight, tbY := ss.computeToolbarPlacement(hasStyleRow, hasMoreRow)

	selectTool := func(tk screencap.ToolKind) {
		_ = ss.commitPendingText()
		_ = ss.commitActivePolyline()
		ss.fontPickerOpen = false
		if ss.activeTool == tk {
			ss.activeTool = screencap.ToolSelect
		} else {
			ss.activeTool = tk
		}
		ss.requestRepaint()
		ss.bumpToolbar()
		ss.refocusCanvas()
	}

	isShapeGroup := ss.activeTool == screencap.ToolRect || ss.activeTool == screencap.ToolRoundRect || ss.activeTool == screencap.ToolEllipse
	isLineGroup := ss.activeTool == screencap.ToolLine || ss.activeTool == screencap.ToolPolyline
	isMosaicGroup := ss.activeTool == screencap.ToolMosaic || ss.activeTool == screencap.ToolBlur

	ui.Column().Style(
		s.Position(s.Absolute), s.Right(tbRight), s.Top(tbY), s.MaxWidth(max(340, ss.canvasW-16)),
		s.Gap(4), s.Align(s.Start), s.Radius(0),
	).Children(func() {
		// Row 1: Pure Icon-Only Main Strip (1px accent frame, solid surface, vertical dividers)
		ui.Row().Style(
			s.Direction(s.Horizontal), s.Padding(1, 2), s.Gap(1), s.Align(s.Center),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Radius(0),
		).Children(func() {
			// Group 1: Primary Drawing Tools (pure icons, zero text!)
			snipIconBtn(snipIconShapes, "矩形", i18n.T("形状（矩形 / 圆角矩形 / 椭圆）", "Shapes (Rect / RoundRect / Ellipse)"), isShapeGroup, false, func() {
				if isShapeGroup {
					selectTool(ss.activeTool)
				} else {
					selectTool(screencap.ToolRect)
				}
			})
			snipIconBtn(snipIconPolyline, "折线", i18n.T("直线 / 折线", "Line / Polyline"), isLineGroup, false, func() {
				if isLineGroup {
					selectTool(ss.activeTool)
				} else {
					selectTool(screencap.ToolLine)
				}
			})
			snipIconBtn(snipIconArrow, "箭头", i18n.T("箭头（7种样式 / 双向 / 反向）", "Arrow (7 styles / Bi / Rev)"), ss.activeTool == screencap.ToolArrow, false, func() {
				selectTool(screencap.ToolArrow)
			})
			snipIconBtn(snipIconPencil, "画笔", i18n.T("画笔", "Pencil"), ss.activeTool == screencap.ToolPencil, false, func() {
				selectTool(screencap.ToolPencil)
			})
			snipIconBtn(snipIconMarker, "记号", i18n.T("记号笔 / 荧光笔", "Marker / Highlighter"), ss.activeTool == screencap.ToolMarker, false, func() {
				selectTool(screencap.ToolMarker)
			})
			snipIconBtn(snipIconMosaic, "马赛克", i18n.T("马赛克 / 模糊", "Mosaic / Blur"), isMosaicGroup, false, func() {
				if isMosaicGroup {
					selectTool(ss.activeTool)
				} else {
					selectTool(screencap.ToolMosaic)
				}
			})
			snipIconBtn(snipIconText, "文字", i18n.T("文本标注（支持背景填充与描边）", "Text Annotation"), ss.activeTool == screencap.ToolText, false, func() {
				selectTool(screencap.ToolText)
			})
			snipIconBtn(snipIconNumber, "序号", i18n.T("序号标注", "Step Number"), ss.activeTool == screencap.ToolNumber, false, func() {
				selectTool(screencap.ToolNumber)
			})
			snipIconBtn(snipIconMagnify, "放大", i18n.T("放大镜标注", "Magnifier Annotation"), ss.activeTool == screencap.ToolMagnify, false, func() {
				selectTool(screencap.ToolMagnify)
			})
			snipIconBtn(snipIconEraser, "橡皮", i18n.T("橡皮擦（默认自由涂抹）", "Eraser (Freehand Brush)"), ss.activeTool == screencap.ToolEraser, false, func() {
				selectTool(screencap.ToolEraser)
			})

			snipDivider()

			// Group 2: Undo / Redo
			snipIconBtn(snipIconUndo, "撤销", i18n.T("撤销 (Ctrl+Z)", "Undo (Ctrl+Z)"), false, !ss.doc.CanUndo(), func() {
				if ss.doc.Undo() {
					ss.rebuildRenderedBitmap()
					ss.requestRepaint()
					ss.bumpToolbar()
				}
			})
			snipIconBtn(snipIconRedo, "重做", i18n.T("重做 (Ctrl+Y)", "Redo (Ctrl+Y)"), false, !ss.doc.CanRedo(), func() {
				if ss.doc.Redo() {
					ss.rebuildRenderedBitmap()
					ss.requestRepaint()
					ss.bumpToolbar()
				}
			})

			snipDivider()

			// Group 3: Pin / Save / Copy File / More / Close / Copy Confirm
			snipIconBtn(snipIconPin, "贴图", i18n.T("贴图到屏幕 (F2)", "Pin to Screen (F2)"), false, false, ss.commitPin)
			snipIconBtn(snipIconSave, "保存", i18n.T("快速保存 (Ctrl+S)", "Quick Save (Ctrl+S)"), false, false, ss.commitSave)
			snipIconBtn(snipIconCopy, "复制文件", i18n.T("复制截图为文件 (Ctrl+Shift+C)", "Copy Screenshot as File (Ctrl+Shift+C)"), false, false, ss.commitCopyAsFile)
			snipIconBtn(snipIconMore, "更多", i18n.T("更多工具（尺寸/圆角/阴影/刷新/长图/历史/OCR/二维码/另存/分享）", "More Utilities (Size/Shadow/Refresh/Stitch/History/OCR/QR/Save As/Share)"), ss.moreToolsOpen, false, func() {
				ss.moreToolsOpen = !ss.moreToolsOpen
				ss.bumpToolbar()
			})
			snipIconBtn(snipIconClose, "取消", i18n.T("退出截屏 (Esc)", "Cancel (Esc)"), false, false, ss.closeOverlay)
			snipIconBtn(snipIconCheck, "复制", i18n.T("复制到剪贴板并完成 (Enter / 双击)", "Copy to Clipboard (Enter)"), false, false, ss.commitCopy)
		})

		// Row 2: Drop-Down Contextual Property Bar (pure icons + stepless size/zoom + font + palette)
		if hasStyleRow {
			paramTool := ss.activeParamTool()
			activeCol := ss.pal.ColorForTool(paramTool)
			ui.Row().Style(
				s.Direction(s.Horizontal), s.Padding(2, 4), s.Gap(2), s.Align(s.Center),
				s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Radius(0),
			).Children(func() {
				// 1. Proportional Solid Dot Quick-Preset Selectors (1-5 tips)
				penCount := ss.pal.EffectivePenCount()
				for idx := 0; idx < penCount && idx < len(snipDotIcons); idx++ {
					slot := idx
					snipSubIconBtn(
						snipDotIcons[slot],
						fmt.Sprintf("笔尖%d", slot+1),
						fmt.Sprintf("%s %d (%dpx)", i18n.T("快捷档位", "Preset"), slot+1, ss.pal.PenSizes[slot]),
						ss.penSlot == slot,
						func() {
							ss.selectPenSlot(slot)
							ss.requestRepaint()
							ss.bumpToolbar()
						},
					)
				}

				// 1b. Stepless In-Place Size / Zoom / Intensity Stepper (- [val] +, also supports scroll wheel)
				if paramTool != screencap.ToolSelect {
					ui.Row().
						OnScroll(func(se ui.ScrollEvent) bool {
							if se.DY == 0 {
								return false
							}
							step := 1
							if se.DY > 0 {
								step = -1
							}
							return ss.adjustActiveParam(step)
						}).
						Style(
							s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(1), s.Margin(0, 2),
							s.Background(s.Palette.Background),
							s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong), s.Radius(0),
						).
						Children(func() {
							ui.Box().
								Label("减小尺寸").
								Tooltip(i18n.T("减小参数（也支持滚轮或 - 键）", "Decrease size/zoom (or scroll / -)")).
								OnClick(func() { ss.adjustActiveParam(-1) }).
								Style(
									s.Width(18), s.Height(22), s.Justify(s.Center), s.Align(s.Center),
									s.Hover(s.Background(s.Palette.SurfaceHover)), s.Cursor(s.CursorPointer), s.Radius(0),
								).
								Children(func() {
									ui.Text("−").Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
								})
							ui.Box().
								Tooltip(i18n.T("滚轮无极调节当前标注大小 / 倍率", "Scroll wheel to steplessly adjust active annotation size / zoom")).
								Style(s.Padding(0, 4), s.Height(22), s.Justify(s.Center), s.Align(s.Center), s.Radius(0)).
								Children(func() {
									ui.Text(ss.activeParamLabel()).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
								})
							ui.Box().
								Label("增大尺寸").
								Tooltip(i18n.T("增大参数（也支持滚轮或 = 键）", "Increase size/zoom (or scroll / =)")).
								OnClick(func() { ss.adjustActiveParam(1) }).
								Style(
									s.Width(18), s.Height(22), s.Justify(s.Center), s.Align(s.Center),
									s.Hover(s.Background(s.Palette.SurfaceHover)), s.Cursor(s.CursorPointer), s.Radius(0),
								).
								Children(func() {
									ui.Text("+").Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
								})
						})
				}

				// 2. Diagonal Hatch Fill Toggle (for Shapes & Text)
				if isShapeGroup || paramTool == screencap.ToolText {
					snipSubIconBtn(snipIconHatch, "填充", i18n.T("填充 / 文字背景填充", "Toggle Fill / Text Background"), ss.filled, func() {
						ss.filled = !ss.filled
						ss.applyStyleToSelectedAnnotation()
						ss.bumpToolbar()
					})
				}

				snipDivider()

				// 3. Tool-Specific Sub-Shape & Variant Icons
				switch {
				case isShapeGroup:
					snipSubIconBtn(snipIconRect, "矩形框", i18n.T("矩形", "Rectangle"), ss.activeTool == screencap.ToolRect, func() {
						ss.activeTool = screencap.ToolRect
						ss.bumpToolbar()
					})
					snipSubIconBtn(snipIconRoundRect, "圆矩", i18n.T("圆角矩形", "Rounded Rectangle"), ss.activeTool == screencap.ToolRoundRect, func() {
						ss.activeTool = screencap.ToolRoundRect
						ss.bumpToolbar()
					})
					snipSubIconBtn(snipIconEllipse, "椭圆", i18n.T("椭圆 / 正圆 (Shift)", "Ellipse / Circle (Shift)"), ss.activeTool == screencap.ToolEllipse, func() {
						ss.activeTool = screencap.ToolEllipse
						ss.bumpToolbar()
					})
				case isLineGroup:
					snipSubIconBtn(snipIconLine, "直线", i18n.T("直线（按住拖动，Shift 锁定 45°）", "Line (drag, Shift snaps 45 deg)"), ss.activeTool == screencap.ToolLine, func() {
						_ = ss.commitActivePolyline()
						ss.activeTool = screencap.ToolLine
						ss.bumpToolbar()
					})
					snipSubIconBtn(snipIconPolyline, "多段折线", i18n.T("折线（单击加点，双击/右键/Enter 结束）", "Polyline (click vertices, double-click/Enter to finish)"), ss.activeTool == screencap.ToolPolyline, func() {
						ss.activeTool = screencap.ToolPolyline
						ss.bumpToolbar()
					})
				case isMosaicGroup:
					snipSubIconBtn(snipIconMosaic, "马赛克格", i18n.T("马赛克", "Mosaic"), ss.activeTool == screencap.ToolMosaic, func() {
						ss.activeTool = screencap.ToolMosaic
						ss.requestRepaint()
						ss.bumpToolbar()
					})
					snipSubIconBtn(snipIconBlur, "模糊", i18n.T("高斯模糊", "Blur"), ss.activeTool == screencap.ToolBlur, func() {
						ss.activeTool = screencap.ToolBlur
						ss.requestRepaint()
						ss.bumpToolbar()
					})
				case ss.activeTool == screencap.ToolArrow:
					snipSubIconBtn(snipIconArrow, "箭头样式", fmt.Sprintf("%s: %s", i18n.T("切换箭头样式", "Arrow Style"), ss.arrowStyle), false, func() {
						order := []screencap.ArrowStyle{
							screencap.ArrowClassic, screencap.ArrowOpen, screencap.ArrowDiamond,
							screencap.ArrowBlock, screencap.ArrowStealth, screencap.ArrowCircle, screencap.ArrowHollow,
						}
						for i, st := range order {
							if st == ss.arrowStyle {
								ss.arrowStyle = order[(i+1)%len(order)]
								break
							}
						}
						ss.applyStyleToSelectedAnnotation()
						ss.bumpToolbar()
					})
					dirSVG := snipIconArrowFwd
					if ss.arrowDir == screencap.ArrowBidirectional {
						dirSVG = snipIconArrowBi
					} else if ss.arrowDir == screencap.ArrowReverse {
						dirSVG = snipIconArrowRev
					}
					snipSubIconBtn(dirSVG, "箭头方向", i18n.T("切换正向 / 双向 / 反向箭头", "Toggle Forward / Bidirectional / Reverse"), ss.arrowDir != screencap.ArrowForward, func() {
						switch ss.arrowDir {
						case screencap.ArrowForward:
							ss.arrowDir = screencap.ArrowBidirectional
						case screencap.ArrowBidirectional:
							ss.arrowDir = screencap.ArrowReverse
						default:
							ss.arrowDir = screencap.ArrowForward
						}
						ss.applyStyleToSelectedAnnotation()
						ss.bumpToolbar()
					})
				case paramTool == screencap.ToolNumber:
					numStyles := []struct {
						st   screencap.NumberStyle
						icon *ui.SVG
						a11y string
						zh   string
						en   string
					}{
						{screencap.NumberFilledCircle, snipIconNumFilledCircle, "实心圆序号", "实心圆数字", "Filled Circle"},
						{screencap.NumberHollowCircle, snipIconNumHollowCircle, "空心圆序号", "空心圆数字", "Hollow Circle"},
						{screencap.NumberFilledSquare, snipIconNumFilledSquare, "实心方序号", "实心方框数字", "Filled Square"},
						{screencap.NumberHollowSquare, snipIconNumHollowSquare, "空心方序号", "空心方框数字", "Hollow Square"},
						{screencap.NumberPin, snipIconNumPin, "图钉序号", "水滴/图钉标号", "Pin Marker"},
						{screencap.NumberPlain, snipIconNumPlain, "纯数字序号", "纯数字（带描边）", "Plain Outlined"},
					}
					curNumStyle := ss.numberStyle
					if curNumStyle == "" {
						curNumStyle = screencap.NumberFilledCircle
					}
					for _, ns := range numStyles {
						styleVal := ns.st
						snipSubIconBtn(ns.icon, ns.a11y, i18n.T(ns.zh, ns.en), curNumStyle == styleVal, func() {
							ss.numberStyle = styleVal
							ss.applyStyleToSelectedAnnotation()
							ss.requestRepaint()
							ss.bumpToolbar()
							ss.refocusCanvas()
						})
					}
				}

				// Stroke Pattern icon (Solid / Dashed / Dotted)
				switch ss.activeTool {
				case screencap.ToolRect, screencap.ToolRoundRect, screencap.ToolEllipse,
					screencap.ToolLine, screencap.ToolPolyline, screencap.ToolArrow, screencap.ToolPencil:
					patSVG := snipIconSolid
					if ss.pattern == screencap.PatternDashed {
						patSVG = snipIconDashed
					} else if ss.pattern == screencap.PatternDotted {
						patSVG = snipIconDotted
					}
					snipSubIconBtn(patSVG, "线型", i18n.T("切换实线 / 虚线 / 点线", "Cycle Solid / Dashed / Dotted"), ss.pattern != screencap.PatternSolid, func() {
						switch ss.pattern {
						case screencap.PatternSolid:
							ss.pattern = screencap.PatternDashed
						case screencap.PatternDashed:
							ss.pattern = screencap.PatternDotted
						default:
							ss.pattern = screencap.PatternSolid
						}
						ss.applyStyleToSelectedAnnotation()
						ss.bumpToolbar()
					})
				}

				// Brush Shape icons (Freehand first for brush tools, plus Rect / Ellipse-Circle)
				switch ss.activeTool {
				case screencap.ToolMarker, screencap.ToolMosaic, screencap.ToolBlur, screencap.ToolMagnify, screencap.ToolEraser:
					curBrush := ss.brushShapeFor(ss.activeTool)
					if ss.activeTool != screencap.ToolMagnify {
						snipSubIconBtn(snipIconFreehand, "自由笔刷", i18n.T("自由涂抹（Shift 画直线）", "Freehand Brush (Shift for straight line)"), curBrush == screencap.BrushFreehand, func() {
							ss.setBrushShapeFor(ss.activeTool, screencap.BrushFreehand)
							ss.applyStyleToSelectedAnnotation()
							ss.requestRepaint()
							ss.bumpToolbar()
						})
					}
					snipSubIconBtn(snipIconRect, "矩形笔刷", i18n.T("矩形区域", "Rectangle Region"), curBrush == screencap.BrushRect, func() {
						ss.setBrushShapeFor(ss.activeTool, screencap.BrushRect)
						ss.applyStyleToSelectedAnnotation()
						ss.requestRepaint()
						ss.bumpToolbar()
					})
					snipSubIconBtn(snipIconEllipse, "椭圆笔刷", i18n.T("椭圆 / 正圆 (Shift)", "Ellipse / Circle Region"), curBrush == screencap.BrushEllipse, func() {
						ss.setBrushShapeFor(ss.activeTool, screencap.BrushEllipse)
						ss.applyStyleToSelectedAnnotation()
						ss.requestRepaint()
						ss.bumpToolbar()
					})
				}

				// Text Bold / Italic + Font Family Picker + Outline Width & Color
				if paramTool == screencap.ToolText {
					textStyleToggle := func(glyph, a11y, tip string, active bool, italic bool, onToggle func()) {
						bg := s.Palette.Surface
						fg := s.Palette.Text
						if active {
							bg = s.Palette.Accent
							fg = s.RGB(255, 255, 255)
						}
						txtStyle := s.Of(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(fg))
						if italic {
							txtStyle = s.Of(s.FontSize(12), s.FontWeight(s.Semibold), s.Italic(true), s.TextColor(fg))
						}
						ui.Box().
							Label(a11y).
							Tooltip(tip).
							OnClick(onToggle).
							Style(
								s.Width(24), s.Height(24), s.Justify(s.Center), s.Align(s.Center),
								s.Background(bg), s.Radius(0),
								s.When(!active, s.Hover(s.Background(s.Palette.SurfaceHover))),
								s.Cursor(s.CursorPointer),
							).
							Children(func() {
								ui.Text(glyph).Style(txtStyle)
							})
					}
					textStyleToggle("B", "加粗", i18n.T("文字加粗", "Bold Text"), ss.textBold, false, func() {
						ss.textBold = !ss.textBold
						ss.applyStyleToSelectedAnnotation()
						ss.bumpToolbar()
					})
					textStyleToggle("I", "斜体", i18n.T("文字斜体", "Italic Text"), ss.textItalic, true, func() {
						ss.textItalic = !ss.textItalic
						ss.applyStyleToSelectedAnnotation()
						ss.bumpToolbar()
					})
					fontCaret := "▾"
					fontBtnBg := s.Palette.Background
					fontBtnFg := s.Palette.Text
					if ss.fontPickerOpen {
						fontCaret = "▴"
						fontBtnBg = s.Palette.Accent
						fontBtnFg = s.RGB(255, 255, 255)
					}
					ui.Box().
						Label("字体").
						Tooltip(fmt.Sprintf("%s: %s", i18n.T("点击展开全部系统字体列表", "Click to open full system font list"), ss.fontFamily)).
						OnClick(func() { ss.toggleFontPicker() }).
						Style(
							s.Padding(0, 6), s.Height(24), s.Justify(s.Center), s.Align(s.Center),
							s.Background(fontBtnBg),
							s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong), s.Radius(0),
							s.When(!ss.fontPickerOpen, s.Hover(s.Background(s.Palette.SurfaceHover))),
							s.Cursor(s.CursorPointer),
						).
						Children(func() {
							ui.Text(fmt.Sprintf("%s %s", ss.displayFontLabel(), fontCaret)).Style(s.FontSize(11), s.TextColor(fontBtnFg))
						})
					snipSubIconBtn(snipIconText, "文字描边", fmt.Sprintf("%s: %dpx", i18n.T("文字描边宽度（点击循环 0-5px）", "Text Outline Width"), ss.outlineWidth), ss.outlineWidth > 0, func() {
						ss.outlineWidth = (ss.outlineWidth + 1) % 6
						ss.applyStyleToSelectedAnnotation()
						ss.bumpToolbar()
					})
					oc := ss.outlineColor
					ui.Box().
						Label("描边色").
						Tooltip(i18n.T("点击切换文字描边颜色", "Cycle Text Outline Color")).
						OnClick(func() {
							presets := []color.NRGBA{
								{R: 0, G: 0, B: 0, A: 235},
								{R: 255, G: 255, B: 255, A: 240},
								{R: 239, G: 68, B: 68, A: 240},
								{R: 56, G: 189, B: 248, A: 240},
								{R: 245, G: 158, B: 11, A: 240},
							}
							next := presets[0]
							for i, pCol := range presets {
								if pCol.R == ss.outlineColor.R && pCol.G == ss.outlineColor.G && pCol.B == ss.outlineColor.B {
									next = presets[(i+1)%len(presets)]
									break
								}
							}
							ss.outlineColor = next
							ss.applyStyleToSelectedAnnotation()
							ss.bumpToolbar()
						}).
						Style(
							s.Width(16), s.Height(16), s.Margin(0, 2), s.Radius(0),
							s.Background(s.RGB(oc.R, oc.G, oc.B)),
							s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong),
							s.Cursor(s.CursorPointer),
						)
				}

				snipDivider()

				// 4. Active Color Checkerboard+Rainbow Tile + Compact 2-Row Draggable Swatch Grid
				ss.renderActiveColorTile(activeCol)

				total := len(ss.pal.Swatches)
				if total > 0 {
					half := (total + 1) / 2
					ui.Column().
						OnScroll(func(se ui.ScrollEvent) bool {
							if se.DY == 0 {
								return false
							}
							delta := 5
							if se.DY > 0 {
								delta = -5
							}
							ss.pal.AdjustOpacity(delta)
							ss.persistPalette()
							ss.applyStyleToSelectedAnnotation()
							ss.bumpToolbar()
							return true
						}).
						Style(s.Gap(2), s.Margin(0, 2)).
						Children(func() {
							ui.Row().Style(s.Direction(s.Horizontal), s.Gap(2)).Children(func() {
								for i := 0; i < half; i++ {
									ss.renderSwatchCell(i, activeCol)
								}
							})
							if half < total {
								ui.Row().Style(s.Direction(s.Horizontal), s.Gap(2)).Children(func() {
									for i := half; i < total; i++ {
										ss.renderSwatchCell(i, activeCol)
									}
								})
							}
						})
				}

				// 5. Secondary Editing Icons when an annotation is selected
				if sel := ss.doc.Selected(); sel != nil {
					snipDivider()
					if screencap.CanRotate(sel.Tool) {
						snipSubIconBtn(snipIconRotCCW, "逆时针旋转", i18n.T("逆时针旋转 15° ([)", "Rotate CCW 15° ([)"), false, func() {
							if ss.doc.RotateBy(sel.ID, -15) {
								ss.rebuildRenderedBitmap()
								ss.requestRepaint()
							}
						})
						snipSubIconBtn(snipIconRotCW, "顺时针旋转", i18n.T("顺时针旋转 15° (])", "Rotate CW 15° (])"), false, func() {
							if ss.doc.RotateBy(sel.ID, 15) {
								ss.rebuildRenderedBitmap()
								ss.requestRepaint()
							}
						})
					}
					snipSubIconBtn(snipIconTrash, "删除标注", i18n.T("删除选中标注 (Delete)", "Delete Annotation (Delete)"), false, func() {
						if ss.doc.Delete(sel.ID) {
							ss.rebuildRenderedBitmap()
							ss.requestRepaint()
							ss.bumpToolbar()
						}
					})
				}
			})
		}

		// Row 3 (Collapsible): Utility Strip (toggled via 'More ...' icon)
		if hasMoreRow {
			ui.Row().Style(
				s.Direction(s.Horizontal), s.Padding(1, 2), s.Gap(1), s.Align(s.Center),
				s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong), s.Radius(0),
			).Children(func() {
				snipIconBtn(snipIconSelect, "选", i18n.T("自由选中 / 二次编辑", "Select / Transform"), ss.activeTool == screencap.ToolSelect, false, func() {
					ss.activeTool = screencap.ToolSelect
					ss.bumpToolbar()
				})
				snipIconBtn(snipIconSize, "尺寸", i18n.T("输入尺寸 / px-dip 单位 / 长宽比 / 圆角 (Ctrl+G)", "Size / Unit / Ratio / Round (Ctrl+G)"), ss.dimEditing || ss.cornerRadius > 0 || ss.aspectRatio != screencap.RatioFree, false, func() {
					if ss.dimEditing {
						ss.dimEditing = false
					} else {
						ss.openDimEditor()
					}
					ss.bumpToolbar()
				})
				snipIconBtn(snipIconShadow, "阴影", i18n.T("带阴影/边框导出", "Export with Shadow & Border"), ss.shadowExport, false, func() {
					ss.shadowExport = !ss.shadowExport
					ss.bumpToolbar()
				})
				snipIconBtn(snipIconRefresh, "刷新", i18n.T("刷新截图底图并保留标注 (F5)", "Refresh Base Image (F5)"), false, false, ss.refreshBaseCapture)
				snipIconBtn(snipIconStitch, "长图", i18n.T("超级截屏：追加滚动拼接长图", "Super Snip: Append Scroll Stitch"), ss.stitchSess != nil, false, ss.appendScrollStitchFrame)
				snipIconBtn(snipIconPrev, "上一历史", i18n.T("重放上一条截图历史 (,)", "Previous History (,)"), false, false, func() { ss.stepHistoryReplay(1) })
				snipIconBtn(snipIconNext, "下一历史", i18n.T("重放下一条截图历史 (.)", "Next History (.)"), false, false, func() { ss.stepHistoryReplay(-1) })
				snipDivider()
				snipIconBtn(snipIconOCR, "OCR", i18n.T("文字识别 (OCR)", "OCR Text Recognition"), false, false, ss.runQuickOCR)
				snipIconBtn(snipIconQR, "QR", i18n.T("识别二维码 / 条形码", "Decode QR / Barcode"), false, false, ss.runQuickQR)
				snipDivider()
				uikit.ChipButton(
					ss.exportQualityLabel(),
					i18n.T("点击切换导出格式与画质（PNG 无损 / JPG 95% / 85% / 70%）", "Cycle export format & quality (PNG Lossless / JPG 95% / 85% / 70%)"),
					strings.EqualFold(ss.exportFormat, "jpg") || strings.EqualFold(ss.exportFormat, "jpeg"),
					ss.cycleExportQuality,
				)
				snipDivider()
				snipIconBtn(snipIconSaveAs, "另存", i18n.T("另存为…（手动保存时可自动隐藏截图窗）", "Save As…"), false, false, ss.commitManualSaveAs)
				snipIconBtn(snipIconShare, "分享", i18n.T("原生分享 (Windows 10+)", "Native Share"), false, false, ss.commitNativeShare)
				snipIconBtn(snipIconExtApp, "发送", i18n.T("发送截图到外部应用程序", "Send to External App"), false, false, ss.commitSendExternal)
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
						if ss.onHoverMove(x, y) {
							canvasEl.Repaint()
						}
					}).
					OnPointer(func(ev ui.PointerEvent) {
						rebuildToolbar := ss.onCanvasPointer(ev)
						if ev.Kind != ui.PointerMove || ss.gesture != gestureNone || !ss.selLocked || rebuildToolbar {
							canvasEl.Repaint()
						}
						if rebuildToolbar {
							ss.bumpToolbar()
						}
					}).
					OnScroll(func(se ui.ScrollEvent) bool {
						if ss.onCanvasScroll(se) {
							canvasEl.Repaint()
							return true
						}
						return false
					}).
					Draw(func(p *ui.Painter, r ui.Rect) {
						ss.drawCanvas(p, r)
					}).
					Style(s.Width(s.Fill), s.Height(s.Fill), s.Cursor(s.CursorCrosshair), s.Radius(0))
				ss.bindRepaint(func() { canvasEl.Repaint() })
				ss.focusCanvasFn = func() {
					canvasEl.Focus()
				}

				ui.Dynamic(func() {
					_ = i18n.LangSignal.Get()
					_ = ss.toolbarSig.Get()
					ss.renderFloatingOverlays()
				})

				ui.Dynamic(func() {
					_ = ss.textEditSig.Get()
					ss.renderFloatingTextEditor()
				})
			})
	}
}

func parseHexColorSimple(raw string) color.NRGBA {
	hex := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	if len(hex) == 3 {
		hex = fmt.Sprintf("%c%c%c%c%c%c", hex[0], hex[0], hex[1], hex[1], hex[2], hex[2])
	}
	if len(hex) != 6 {
		return color.NRGBA{R: 56, G: 189, B: 248, A: 255}
	}
	var r, g, b uint8
	_, _ = fmt.Sscanf(hex, "%02x%02x%02x", &r, &g, &b)
	return color.NRGBA{R: r, G: g, B: b, A: 255}
}
