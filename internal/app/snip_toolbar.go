package app

import (
	"fmt"
	"image/color"
	"strings"

	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	"github.com/scriptk1d/nothing/button"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

// --- Floating In-Place Screen Toolbar, Contextual Properties, Swatch Drag-Reorder & Inline Popovers ---

func (ss *snipOverlaySession) computeToolbarPlacement(hasStyleRow bool) (rightInset, topY float32) {
	estW := min(float32(940), max(360, ss.canvasW-16))
	tbH := float32(78)
	if hasStyleRow {
		tbH = 118
	}
	sel := ss.selRect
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
	if !ss.selLocked || (ss.gesture != gestureNone && ss.gesture != gesturePolyline) {
		return
	}

	// 1. On-Spot Floating Text Box placed directly at the clicked screen point (new or double-click re-edit)
	if ss.textEditing {
		tx := max(8, min(ss.textPosDIP.X, ss.canvasW-280))
		ty := max(8, min(ss.textPosDIP.Y, ss.canvasH-44))
		ui.Row().Style(
			s.Position(s.Absolute), s.Left(tx), s.Top(ty),
			s.Direction(s.Horizontal), s.Padding(4, 6), s.Gap(4), s.Align(s.Center),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Radius(0),
		).Children(func() {
			ui.TextInput(ss.textDraftSig).
				Placeholder(i18n.T("输入标注文字（Enter确认）…", "Type label (Enter)…")).
				OnSubmit(func() {
					ss.commitPendingText()
					ss.requestRepaint()
					ss.bumpToolbar()
				}).
				AutoFocus().
				Style(s.Width(190), s.Height(26), uikit.SquareInput)
			uikit.PrimaryButtonSM(i18n.T("确定", "OK"), func() {
				ss.commitPendingText()
				ss.requestRepaint()
				ss.bumpToolbar()
			})
		})
	}

	// 2. Inline Custom Dimension / Corner Radius / Unit / Aspect Ratio Editor
	if ss.dimEditing {
		dx := max(8, min(ss.selRect.X, ss.canvasW-460))
		dy := max(8, ss.selRect.Y-48)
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
			uikit.PrimaryButtonSM(i18n.T("应用", "Apply"), ss.applyDimEditor)
			uikit.ChipButton("×", "", false, func() {
				ss.dimEditing = false
				ss.bumpToolbar()
			})
		})
	}

	// 3. Inline Custom Palette & Share Editor Popover
	if ss.palEditing {
		px := max(8, min(ss.selRect.X, ss.canvasW-420))
		py := max(8, ss.selRect.Y+8)
		ui.Column().Style(
			s.Position(s.Absolute), s.Left(px), s.Top(py), s.Width(390),
			s.Padding(8), s.Gap(6),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Radius(0),
		).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(i18n.T("自定义调色板与笔尖数 (1-5)", "Custom Palette & Pen Tips (1-5)")).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.Grow(1))
				uikit.ChipButton("×", "", false, func() {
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

	// 4. Floating OCR / QR Extraction Result Card
	if res := ss.extractResSig.Get(); res != "" {
		rx := max(8, min(ss.selRect.X+8, ss.canvasW-360))
		ry := max(8, min(ss.selRect.Y+8, ss.canvasH-160))
		ui.Column().Style(
			s.Position(s.Absolute), s.Left(rx), s.Top(ry), s.Width(340), s.MaxHeight(220),
			s.Padding(8), s.Gap(6),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Radius(0),
		).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Text(i18n.T("识别结果", "Extracted Output")).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.Grow(1))
				uikit.ChipButton(i18n.T("复制", "Copy"), "", false, func() {
					if ss.host != nil && ss.host.deps.CopyText != nil {
						ss.host.deps.CopyText(res)
					}
				})
				uikit.ChipButton("×", "", false, func() {
					ss.extractResSig.Set("")
					ss.bumpToolbar()
				})
			})
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(140)).Children(func() {
				ui.Text(res).Style(s.FontSize(11.5))
			})
		})
	}

	// 5. Floating Screen-Mask 15-Tool Pro Annotation & Commit Toolbar
	hasStyleRow := ss.activeTool != screencap.ToolSelect || ss.doc.SelectedID != 0
	tbRight, tbY := ss.computeToolbarPlacement(hasStyleRow)

	ui.Column().Style(
		s.Position(s.Absolute), s.Right(tbRight), s.Top(tbY), s.MaxWidth(max(360, ss.canvasW-16)),
		s.Gap(4), s.Padding(5, 7),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong), s.Radius(0),
	).Children(func() {
		// Row 1: All 15 Annotation Tools + Undo/Redo
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(3), s.Align(s.Center), s.Wrap(true)).Children(func() {
			tools := []struct {
				k  screencap.ToolKind
				zh string
				en string
			}{
				{screencap.ToolSelect, "选", "Sel"},
				{screencap.ToolRect, "矩形", "Rect"},
				{screencap.ToolRoundRect, "圆矩", "Rnd"},
				{screencap.ToolEllipse, "椭圆", "Oval"},
				{screencap.ToolLine, "直线", "Line"},
				{screencap.ToolPolyline, "折线", "Poly"},
				{screencap.ToolArrow, "箭头", "Arrow"},
				{screencap.ToolPencil, "画笔", "Pen"},
				{screencap.ToolMarker, "记号", "Mark"},
				{screencap.ToolMosaic, "马赛克", "Mosaic"},
				{screencap.ToolBlur, "模糊", "Blur"},
				{screencap.ToolNumber, "序号", "123"},
				{screencap.ToolMagnify, "放大", "Zoom"},
				{screencap.ToolText, "文字", "Text"},
				{screencap.ToolEraser, "橡皮", "Erase"},
			}
			for _, item := range tools {
				tk := item.k
				uikit.ChipButton(i18n.T(item.zh, item.en), "", ss.activeTool == tk, func() {
					_ = ss.commitPendingText()
					_ = ss.commitActivePolyline()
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
		})

		// Row 2: Capture Utilities (Size/Unit/Ratio/Round, Shadow, Refresh, Stitch, History) + OCR/QR/Share/Ext + Commit Actions
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(3), s.Align(s.Center), s.Wrap(true)).Children(func() {
			uikit.ChipButton(i18n.T("尺寸", "Size"), i18n.T("输入尺寸/单位/比例/圆角 (Ctrl+G)", "Size/Unit/Ratio/Round (Ctrl+G)"), ss.dimEditing || ss.cornerRadius > 0 || ss.aspectRatio != screencap.RatioFree, func() {
				if ss.dimEditing {
					ss.dimEditing = false
				} else {
					ss.openDimEditor()
				}
				ss.bumpToolbar()
			})
			uikit.ChipButton(i18n.T("阴影", "Shadow"), i18n.T("带阴影/边框导出", "Export with shadow & border"), ss.shadowExport, func() {
				ss.shadowExport = !ss.shadowExport
				ss.bumpToolbar()
			})
			uikit.ChipButton("↻", i18n.T("刷新底图保留标注 (F5)", "Refresh base image (F5)"), false, ss.refreshBaseCapture)
			uikit.ChipButton(i18n.T("长图", "Stitch"), i18n.T("超级截屏：滚动追加拼接长图", "Super Snip: append scrolled frame"), ss.stitchSess != nil, ss.appendScrollStitchFrame)
			uikit.ChipButton("‹", i18n.T("重放上一条截图历史 (,)", "Previous history (,)"), false, func() { ss.stepHistoryReplay(1) })
			uikit.ChipButton("›", i18n.T("重放下一条截图历史 (.)", "Next history (.)"), false, func() { ss.stepHistoryReplay(-1) })

			uikit.ChipButton("OCR", i18n.T("文字识别", "OCR text"), false, ss.runQuickOCR)
			uikit.ChipButton("QR", i18n.T("识别二维码/条形码", "Decode QR/Barcode"), false, ss.runQuickQR)
			uikit.ChipButton(i18n.T("分享", "Share"), i18n.T("原生分享 (Windows 10+)", "Native Share"), false, ss.commitNativeShare)
			uikit.ChipButton(i18n.T("发送", "Ext"), i18n.T("发送到外部程序", "Send to external app"), false, ss.commitSendExternal)
			uikit.SecondaryButtonSM(i18n.T("贴图 F2", "Pin F2"), ss.commitPin)
			uikit.SecondaryButtonSM(i18n.T("复制文件", "File"), ss.commitCopyAsFile)
			uikit.SecondaryButtonSM(i18n.T("另存", "Save As"), ss.commitManualSaveAs)
			uikit.SecondaryButtonSM(i18n.T("保存", "Save"), ss.commitSave)
			uikit.DangerButtonSM("×", ss.closeOverlay)
			uikit.PrimaryButtonSM(i18n.T("✓ 复制", "✓ Copy"), ss.commitCopy)
		})

		// Row 2: Contextual Style Properties (1-5 Pen Tips, Pattern, Arrow Style/Dir, Brush Shape, Fill/Outline, Draggable Swatches, Scroll Opacity, Rotate)
		if hasStyleRow {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(4), s.Align(s.Center), s.Wrap(true)).Children(func() {
				// 1-5 Pen Tips
				penCount := ss.pal.EffectivePenCount()
				for idx := 0; idx < penCount; idx++ {
					slot := idx
					uikit.ChipButton(fmt.Sprintf("%d", slot+1), fmt.Sprintf("%dpx", ss.pal.PenSizes[slot]), ss.penSlot == slot, func() {
						ss.penSlot = slot
						ss.pal.ActiveSlot = slot
						ss.persistPalette()
						ss.applyStyleToSelectedAnnotation()
						ss.bumpToolbar()
					})
				}

				// Dashed / Dotted / Solid for Rect, RoundRect, Ellipse, Line, Polyline, Arrow, Pencil
				switch ss.activeTool {
				case screencap.ToolRect, screencap.ToolRoundRect, screencap.ToolEllipse,
					screencap.ToolLine, screencap.ToolPolyline, screencap.ToolArrow, screencap.ToolPencil:
					patLbl := map[screencap.StrokePattern]string{
						screencap.PatternSolid:  i18n.T("实线", "Solid"),
						screencap.PatternDashed: i18n.T("虚线", "Dash"),
						screencap.PatternDotted: i18n.T("点线", "Dot"),
					}[ss.pattern]
					uikit.ChipButton(patLbl, i18n.T("切换实线/虚线/点线", "Cycle stroke pattern"), ss.pattern != screencap.PatternSolid, func() {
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

				// Arrow styles & Bidirectional / Reverse direction
				if ss.activeTool == screencap.ToolArrow {
					uikit.ChipButton(string(ss.arrowStyle), i18n.T("切换箭头样式", "Cycle arrow style"), false, func() {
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
					dirLbl := map[screencap.ArrowDirection]string{
						screencap.ArrowForward:       "→",
						screencap.ArrowBidirectional: "↔",
						screencap.ArrowReverse:       "←",
					}[ss.arrowDir]
					uikit.ChipButton(dirLbl, i18n.T("正向/双向/反向箭头", "Forward/Bidirectional/Reverse"), ss.arrowDir != screencap.ArrowForward, func() {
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
				}

				// Brush Shape (Rect / Ellipse-Circle / Freehand) for Marker, Mosaic, Blur, Magnify, Eraser
				switch ss.activeTool {
				case screencap.ToolMarker, screencap.ToolMosaic, screencap.ToolBlur, screencap.ToolMagnify, screencap.ToolEraser:
					shLbl := map[screencap.BrushShape]string{
						screencap.BrushRect:     i18n.T("矩形", "Rect"),
						screencap.BrushEllipse:  i18n.T("椭圆/圆", "Oval"),
						screencap.BrushFreehand: i18n.T("自由涂抹", "Free"),
					}[ss.brushShape]
					uikit.ChipButton(shLbl, i18n.T("切换形状（按住Shift画正圆）", "Cycle brush shape (Shift=circle)"), ss.brushShape != screencap.BrushRect, func() {
						if ss.activeTool == screencap.ToolMagnify {
							if ss.brushShape == screencap.BrushRect {
								ss.brushShape = screencap.BrushEllipse
							} else {
								ss.brushShape = screencap.BrushRect
							}
						} else {
							switch ss.brushShape {
							case screencap.BrushRect:
								ss.brushShape = screencap.BrushEllipse
							case screencap.BrushEllipse:
								ss.brushShape = screencap.BrushFreehand
							default:
								ss.brushShape = screencap.BrushRect
							}
						}
						ss.applyStyleToSelectedAnnotation()
						ss.bumpToolbar()
					})
				}

				// Fill toggle + Text background fill + Text outline width/color
				if ss.activeTool == screencap.ToolRect || ss.activeTool == screencap.ToolRoundRect || ss.activeTool == screencap.ToolEllipse || ss.activeTool == screencap.ToolText {
					uikit.ChipButton(i18n.T("填充", "Fill"), i18n.T("背景/图形填充", "Toggle fill"), ss.filled, func() {
						ss.filled = !ss.filled
						ss.applyStyleToSelectedAnnotation()
						ss.bumpToolbar()
					})
				}
				if ss.activeTool == screencap.ToolText {
					uikit.ChipButton(fmt.Sprintf("%s:%dpx", i18n.T("描边", "Stroke"), ss.outlineWidth), i18n.T("点击循环文字描边宽度 0-5px", "Cycle text outline width"), ss.outlineWidth > 0, func() {
						ss.outlineWidth = (ss.outlineWidth + 1) % 6
						ss.applyStyleToSelectedAnnotation()
						ss.bumpToolbar()
					})
					uikit.ChipButton(i18n.T("描边色", "OutCol"), i18n.T("切换文字描边颜色", "Cycle text outline color"), false, func() {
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
					})
				}

				// Draggable Palette Swatches (drag horizontally to reorder colors + scroll wheel adjusts opacity!)
				activeCol := ss.pal.ColorForTool(ss.activeTool)
				ui.Row().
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
					Style(s.Direction(s.Horizontal), s.Gap(3), s.Align(s.Center)).
					Children(func() {
						for idx, sw := range ss.pal.Swatches {
							iCopy := idx
							c := sw.ToNRGBA()
							isCur := c.R == activeCol.R && c.G == activeCol.G && c.B == activeCol.B
							bw := float32(1)
							bc := s.Palette.Border
							if isCur {
								bw = 2
								bc = s.Palette.Accent
							}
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
									s.Width(20), s.Height(20), s.Radius(0),
									s.Background(s.RGB(c.R, c.G, c.B)),
									s.BorderWidth(bw), s.BorderColor(bc),
									s.Cursor(s.CursorPointer),
								)
						}
					})

				// Opacity Pill (Click or Scroll Wheel adjusts 10%..100%)
				ui.Box().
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
					Children(func() {
						uikit.ChipButton(fmt.Sprintf("%d%%", ss.pal.OpacityPct), i18n.T("滚轮或点击调整颜色透明度", "Scroll or click to adjust opacity"), ss.pal.OpacityPct < 100, func() {
							next := ss.pal.OpacityPct - 15
							if next < 15 {
								next = 100
							}
							ss.pal.OpacityPct = next
							ss.persistPalette()
							ss.applyStyleToSelectedAnnotation()
							ss.bumpToolbar()
						})
					})

				uikit.ChipButton(i18n.T("色板", "Pal"), i18n.T("自定义与分享调色板 / 笔尖数量", "Customize & share palette"), ss.palEditing, func() {
					ss.palEditing = !ss.palEditing
					ss.bumpToolbar()
				})

				// Secondary Editing Controls when an annotation is selected
				if sel := ss.doc.Selected(); sel != nil {
					if screencap.CanRotate(sel.Tool) {
						uikit.ChipButton("↺15°", i18n.T("逆时针旋转 ([)", "Rotate CCW ([)"), false, func() {
							if ss.doc.RotateBy(sel.ID, -15) {
								ss.rebuildRenderedBitmap()
								ss.requestRepaint()
							}
						})
						uikit.ChipButton("↻15°", i18n.T("顺时针旋转 (])", "Rotate CW (])"), false, func() {
							if ss.doc.RotateBy(sel.ID, 15) {
								ss.rebuildRenderedBitmap()
								ss.requestRepaint()
							}
						})
					}
					uikit.DangerButtonSM(i18n.T("删", "Del"), func() {
						if ss.doc.Delete(sel.ID) {
							ss.rebuildRenderedBitmap()
							ss.requestRepaint()
							ss.bumpToolbar()
						}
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

				ui.Dynamic(func() {
					_ = i18n.LangSignal.Get()
					_ = ss.toolbarSig.Get()
					ss.renderFloatingOverlays()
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
