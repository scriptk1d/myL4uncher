package ui

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"

	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

type screenshotSettingsState struct {
	autoSave        *ui.Signal[bool]
	autoSaveDir     *ui.Signal[string]
	autoSaveTpl     *ui.Signal[string]
	autoSaveFmt     *ui.Signal[string]
	quickSaveDir    *ui.Signal[string]
	quickSaveTpl    *ui.Signal[string]
	quickSaveFmt    *ui.Signal[string]
	defaultUnit     *ui.Signal[string]
	defaultDelay    *ui.Signal[string]
	includeCursor   *ui.Signal[bool]
	hideManualSave  *ui.Signal[bool]
	shadowEnabled   *ui.Signal[bool]
	cornerRadius    *ui.Signal[string]
	thumbW          *ui.Signal[string]
	thumbH          *ui.Signal[string]
	pinAllWS        *ui.Signal[bool]
	extCmd          *ui.Signal[string]
	magEnabled      *ui.Signal[bool]
	magStyle        *ui.Signal[string]
	magZoom         *ui.Signal[string]
	magGrid         *ui.Signal[bool]
	magCrosshair    *ui.Signal[bool]
	magColorFmt     *ui.Signal[string]
	hcEnabled       *ui.Signal[bool]
	hcDwellMs       *ui.Signal[string]
	hcTopLeft       *ui.Signal[string]
	hcTopRight      *ui.Signal[string]
	hcBottomLeft    *ui.Signal[string]
	hcBottomRight   *ui.Signal[string]
	palPenCount     *ui.Signal[int]
	palAddHex       *ui.Signal[string]
	palShareJSON    *ui.Signal[string]
	palRev          *ui.Signal[uint64]
	ignoreScope     *ui.Signal[string]
	ignoreAppsInput *ui.Signal[string]
	ignoreRev       *ui.Signal[uint64]
}

func newScreenshotSettingsState(cfg store.Config) screenshotSettingsState {
	sc := cfg.Screenshot
	hc := cfg.HotCorners
	penCount := 5
	if sc.Palette != nil {
		penCount = sc.Palette.EffectivePenCount()
	}
	return screenshotSettingsState{
		autoSave:        ui.NewSignal(sc.AutoSave),
		autoSaveDir:     ui.NewSignal(sc.AutoSaveDir),
		autoSaveTpl:     ui.NewSignal(sc.AutoSaveTemplate),
		autoSaveFmt:     ui.NewSignal(sc.AutoSaveFormat),
		quickSaveDir:    ui.NewSignal(cfg.ScreenshotSaveDir),
		quickSaveTpl:    ui.NewSignal(sc.QuickSaveTemplate),
		quickSaveFmt:    ui.NewSignal(sc.QuickSaveFormat),
		defaultUnit:     ui.NewSignal(sc.DefaultUnit),
		defaultDelay:    ui.NewSignal(strconv.Itoa(sc.DefaultDelaySec)),
		includeCursor:   ui.NewSignal(sc.IncludeCursor),
		hideManualSave:  ui.NewSignal(sc.HideOnManualSave),
		shadowEnabled:   ui.NewSignal(sc.ShadowEnabled),
		cornerRadius:    ui.NewSignal(strconv.Itoa(sc.CornerRadius)),
		thumbW:          ui.NewSignal(strconv.Itoa(sc.DefaultThumbW)),
		thumbH:          ui.NewSignal(strconv.Itoa(sc.DefaultThumbH)),
		pinAllWS:        ui.NewSignal(sc.PinAllWorkspaces),
		extCmd:          ui.NewSignal(cfg.ScreenshotExtCmd),
		magEnabled:      ui.NewSignal(sc.Magnifier.Enabled),
		magStyle:        ui.NewSignal(sc.Magnifier.Style),
		magZoom:         ui.NewSignal(strconv.Itoa(sc.Magnifier.Zoom)),
		magGrid:         ui.NewSignal(sc.Magnifier.ShowGrid),
		magCrosshair:    ui.NewSignal(sc.Magnifier.ShowCrosshair),
		magColorFmt:     ui.NewSignal(sc.Magnifier.ColorFormat),
		hcEnabled:       ui.NewSignal(hc.Enabled),
		hcDwellMs:       ui.NewSignal(strconv.Itoa(hc.DwellMs)),
		hcTopLeft:       ui.NewSignal(hc.TopLeft),
		hcTopRight:      ui.NewSignal(hc.TopRight),
		hcBottomLeft:    ui.NewSignal(hc.BottomLeft),
		hcBottomRight:   ui.NewSignal(hc.BottomRight),
		palPenCount:     ui.NewSignal(penCount),
		palAddHex:       ui.NewSignal("#38BDF8"),
		palShareJSON:    ui.NewSignal(""),
		palRev:          ui.NewSignal[uint64](1),
		ignoreScope:     ui.NewSignal("*"),
		ignoreAppsInput: ui.NewSignal(strings.Join(cfg.ShortcutIgnoreApps["*"], ", ")),
		ignoreRev:       ui.NewSignal[uint64](1),
	}
}

func (sc *SettingsController) installScreenshotWatchers() {
	st := &sc.shot
	watchChange(st.autoSave.Get, func(v, _ bool) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.AutoSave = v })
	})
	watchChange(st.autoSaveFmt.Get, func(v, _ string) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.AutoSaveFormat = v })
	})
	watchChange(st.quickSaveFmt.Get, func(v, _ string) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.QuickSaveFormat = v })
	})
	watchChange(st.defaultUnit.Get, func(v, _ string) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.DefaultUnit = v })
	})
	watchChange(st.defaultDelay.Get, func(v, _ string) {
		d, _ := strconv.Atoi(v)
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.DefaultDelaySec = d })
	})
	watchChange(st.includeCursor.Get, func(v, _ bool) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.IncludeCursor = v })
	})
	watchChange(st.hideManualSave.Get, func(v, _ bool) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.HideOnManualSave = v })
	})
	watchChange(st.shadowEnabled.Get, func(v, _ bool) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.ShadowEnabled = v })
	})
	watchChange(st.pinAllWS.Get, func(v, _ bool) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.PinAllWorkspaces = v })
	})
	watchChange(st.magEnabled.Get, func(v, _ bool) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.Magnifier.Enabled = v })
	})
	watchChange(st.magStyle.Get, func(v, _ string) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.Magnifier.Style = v })
	})
	watchChange(st.magZoom.Get, func(v, _ string) {
		z, _ := strconv.Atoi(v)
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.Magnifier.Zoom = z })
	})
	watchChange(st.magGrid.Get, func(v, _ bool) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.Magnifier.ShowGrid = v })
	})
	watchChange(st.magCrosshair.Get, func(v, _ bool) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.Magnifier.ShowCrosshair = v })
	})
	watchChange(st.magColorFmt.Get, func(v, _ string) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.Magnifier.ColorFormat = v })
	})
	watchChange(st.hcEnabled.Get, func(v, _ bool) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.HotCorners.Enabled = v })
	})
	watchChange(st.hcDwellMs.Get, func(v, _ string) {
		ms, _ := strconv.Atoi(v)
		_ = sc.cfgStore.Update(func(c *store.Config) { c.HotCorners.DwellMs = ms })
	})
	watchChange(st.hcTopLeft.Get, func(v, _ string) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.HotCorners.TopLeft = v })
	})
	watchChange(st.hcTopRight.Get, func(v, _ string) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.HotCorners.TopRight = v })
	})
	watchChange(st.hcBottomLeft.Get, func(v, _ string) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.HotCorners.BottomLeft = v })
	})
	watchChange(st.hcBottomRight.Get, func(v, _ string) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.HotCorners.BottomRight = v })
	})
}

func formatQuickActionLabel(act string) string {
	zh := i18n.IsZH()
	switch act {
	case "", store.TrayActionNone:
		if zh {
			return "无动作"
		}
		return "None"
	case store.TrayActionToggleMain:
		if zh {
			return "呼出/隐藏主搜索框"
		}
		return "Toggle Main Panel"
	case store.TrayActionSuperPanel:
		if zh {
			return "打开超级面板"
		}
		return "Toggle Super Panel"
	case store.TrayActionSnip:
		if zh {
			return "屏幕框选截屏 (F1)"
		}
		return "Screen Snip (F1)"
	case store.TrayActionSnipLast:
		if zh {
			return "重复上次截屏区域"
		}
		return "Repeat Last Capture"
	case store.TrayActionPinClipboard:
		if zh {
			return "剪贴板置顶贴图 (F2)"
		}
		return "Pin Clipboard (F2)"
	case store.TrayActionTogglePins:
		if zh {
			return "显示/隐藏全部贴图"
		}
		return "Toggle All Pins"
	case store.TrayActionSettings:
		if zh {
			return "打开设置中心"
		}
		return "Open Settings"
	case store.TrayActionMenu:
		if zh {
			return "弹出托盘菜单"
		}
		return "Show Tray Menu"
	default:
		return act
	}
}

var quickActionOptions = []string{
	store.TrayActionNone,
	store.TrayActionToggleMain,
	store.TrayActionSnip,
	store.TrayActionSnipLast,
	store.TrayActionPinClipboard,
	store.TrayActionTogglePins,
	store.TrayActionSuperPanel,
	store.TrayActionSettings,
	store.TrayActionMenu,
}

func (sc *SettingsController) renderScreenshotPage(c *ui.Context) {
	st := &sc.shot

	// 1. Capture, Auto-Save, Quick-Save & External App Card
	uikit.Card(func() {
		ui.Dynamic(func() {
			uikit.SectionHeader(
				uikit.IconCamera,
				i18n.T("截屏、自动保存与导出行为", "Capture, Auto-Save & Export"),
				i18n.T("配置自动保存、快速保存模板、默认尺寸单位、光标捕捉、阴影圆角与外部程序发送", "Configure auto-save, quick-save templates, units, cursor capture, shadow/rounded exports, and external app dispatch"),
				nil,
			)
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(i18n.TFunc("截屏完成时自动保存副本", "Auto-Save Copy When Capture Finishes")).Style(s.Grow(1), s.FontSize(12.5))
			uikit.ToggleSwitch(st.autoSave, "Auto-Save", "", nil)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Text(i18n.TFunc("自动保存目录", "Auto-Save Dir")).Style(s.Width(110), s.FontSize(12))
			ui.TextInput(st.autoSaveDir).Placeholder(i18n.T("留空则使用默认截图目录", "Default pictures dir")).Style(s.Grow(1), s.Height(28), uikit.SquareInput)
			ui.Select(st.autoSaveFmt, []string{"png", "jpg"}).Label("Auto Format").Style(s.Width(80), uikit.SquareControl)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Text(i18n.TFunc("快速保存目录", "Quick-Save Dir")).Style(s.Width(110), s.FontSize(12))
			ui.TextInput(st.quickSaveDir).Placeholder(i18n.T("~/Pictures/myL4uncher", "~/Pictures/myL4uncher")).Style(s.Grow(1), s.Height(28), uikit.SquareInput)
			ui.Select(st.quickSaveFmt, []string{"png", "jpg"}).Label("Quick Format").Style(s.Width(80), uikit.SquareControl)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Text(i18n.TFunc("文件名模板", "Name Template")).Style(s.Width(110), s.FontSize(12))
			ui.TextInput(st.quickSaveTpl).Placeholder("Capture_{date}_{time}_{w}x{h}").Style(s.Grow(1), s.Height(28), uikit.SquareInput)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Text(i18n.TFunc("外部程序命令", "External App Cmd")).Style(s.Width(110), s.FontSize(12))
			ui.TextInput(st.extCmd).Placeholder("gimp {file}").Style(s.Grow(1), s.Height(28), uikit.SquareInput)
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(i18n.TFunc("手动另存文件时自动隐藏截图窗口（便于文件对话框增强工具定位）", "Hide Snip Overlay During Manual Save As Dialog")).Style(s.Grow(1), s.FontSize(12.5))
			uikit.ToggleSwitch(st.hideManualSave, "Hide On Manual Save", "", nil)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(i18n.TFunc("截屏时默认捕捉鼠标光标图案", "Include Cursor Pointer by Default")).Style(s.Grow(1), s.FontSize(12.5))
			uikit.ToggleSwitch(st.includeCursor, "Include Cursor", "", nil)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(i18n.TFunc("默认带阴影与边框导出", "Export With Drop Shadow & Border by Default")).Style(s.Grow(1), s.FontSize(12.5))
			uikit.ToggleSwitch(st.shadowEnabled, "Shadow Export", "", nil)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Wrap(true)).Children(func() {
			ui.Text(i18n.TFunc("默认尺寸单位", "Default Unit")).Style(s.FontSize(12))
			ui.Select(st.defaultUnit, []string{"px", "dip"}).Label("Default Unit").Style(s.Width(84), uikit.SquareControl)
			ui.Text(i18n.TFunc("默认延时(秒)", "Default Delay(s)")).Style(s.FontSize(12))
			ui.Select(st.defaultDelay, []string{"0", "3", "5", "10"}).Label("Default Delay").Style(s.Width(80), uikit.SquareControl)
			ui.Text(i18n.TFunc("默认圆角(px)", "Corner Radius")).Style(s.FontSize(12))
			ui.TextInput(st.cornerRadius).Style(s.Width(58), s.Height(28), uikit.SquareInput)
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Text(i18n.TFunc("贴图在所有虚拟桌面显示", "Show Pins Across All Virtual Desktops")).Style(s.Grow(1), s.FontSize(12.5))
			uikit.ToggleSwitch(st.pinAllWS, "Pin All Workspaces", "", nil)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Text(i18n.TFunc("固定缩略图默认尺寸 (W×H)", "Fixed Thumbnail Size (W×H)")).Style(s.Grow(1), s.FontSize(12))
			ui.TextInput(st.thumbW).Style(s.Width(64), s.Height(28), uikit.SquareInput)
			ui.Text("×").Style(s.FontSize(12))
			ui.TextInput(st.thumbH).Style(s.Width(64), s.Height(28), uikit.SquareInput)
			uikit.PrimaryButtonSM(i18n.TFunc("保存路径与参数", "Save Capture Settings"), func() {
				rad, _ := strconv.Atoi(strings.TrimSpace(st.cornerRadius.Peek()))
				tw, _ := strconv.Atoi(strings.TrimSpace(st.thumbW.Peek()))
				th, _ := strconv.Atoi(strings.TrimSpace(st.thumbH.Peek()))
				_ = sc.cfgStore.Update(func(cfg *store.Config) {
					cfg.ScreenshotSaveDir = strings.TrimSpace(st.quickSaveDir.Peek())
					cfg.ScreenshotExtCmd = strings.TrimSpace(st.extCmd.Peek())
					cfg.Screenshot.AutoSaveDir = strings.TrimSpace(st.autoSaveDir.Peek())
					cfg.Screenshot.QuickSaveTemplate = strings.TrimSpace(st.quickSaveTpl.Peek())
					cfg.Screenshot.AutoSaveTemplate = strings.TrimSpace(st.quickSaveTpl.Peek())
					cfg.Screenshot.CornerRadius = rad
					if tw >= 48 {
						cfg.Screenshot.DefaultThumbW = tw
					}
					if th >= 48 {
						cfg.Screenshot.DefaultThumbH = th
					}
				})
				uikit.Notify(c, i18n.T("已保存截屏与贴图参数", "Saved screenshot & pin settings"))
			})
		})
	}, s.Gap(10))

	// 2. Magnifier Customization & Hide Card
	uikit.Card(func() {
		ui.Dynamic(func() {
			uikit.SectionHeader(
				uikit.IconSearch,
				i18n.T("取色放大镜样式", "Pixel Magnifier Style"),
				i18n.T("自定义截屏放大镜的外观、缩放倍数、网格与色彩格式，或完全隐藏放大镜", "Customize magnifier appearance, zoom, grid, and color format, or completely hide it"),
				nil,
			)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(i18n.TFunc("显示截屏放大镜（关闭即完全隐藏）", "Show Magnifier Loupe (Off = Completely Hidden)")).Style(s.Grow(1), s.FontSize(12.5))
			uikit.ToggleSwitch(st.magEnabled, "Show Magnifier", "", nil)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Text(i18n.TFunc("外观样式", "Style")).Style(s.FontSize(12))
			ui.Select(st.magStyle, []string{"square", "circle", "compact", "minimal"}).Label("Magnifier Style").Style(s.Width(116), uikit.SquareControl)
			ui.Text(i18n.TFunc("放大倍数", "Zoom")).Style(s.FontSize(12))
			ui.Select(st.magZoom, []string{"4", "8", "12", "16"}).Label("Magnifier Zoom").Style(s.Width(76), uikit.SquareControl)
			ui.Text(i18n.TFunc("色值格式", "Color")).Style(s.FontSize(12))
			ui.Select(st.magColorFmt, []string{"hex", "rgb", "hsl"}).Label("Color Format").Style(s.Width(84), uikit.SquareControl)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(16)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(i18n.TFunc("像素网格", "Pixel Grid")).Style(s.FontSize(12))
				uikit.ToggleSwitch(st.magGrid, "Pixel Grid", "", nil)
			})
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(i18n.TFunc("中心十字线", "Crosshair")).Style(s.FontSize(12))
				uikit.ToggleSwitch(st.magCrosshair, "Crosshair", "", nil)
			})
		})
	}, s.Gap(10))

	// 3. Custom Palette & Pen Tips (1-5) Card
	uikit.Card(func() {
		ui.Dynamic(func() {
			_ = st.palRev.Get()
			uikit.SectionHeader(
				uikit.IconPalette,
				i18n.T("标注调色板与笔尖数量 (1-5)", "Annotation Palette & Pen Tips (1-5)"),
				i18n.T("自定义色块顺序、增删颜色、设置笔尖数量 (1-5) 并通过 JSON 分享色板", "Customize swatches, configure 1-5 pen tips, and export/import palette JSON"),
				nil,
			)
		})
		ui.Dynamic(func() {
			_ = st.palRev.Get()
			cfg := sc.cfgStore.Get()
			pal := screencap.DefaultPaletteConfig()
			if cfg.Screenshot.Palette != nil {
				pal = cfg.Screenshot.Palette.Clone()
			}
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
				ui.Text(i18n.T("笔尖数量:", "Pen Tips:")).Style(s.FontSize(12))
				for n := 1; n <= 5; n++ {
					cnt := n
					uikit.ChipButton(fmt.Sprintf("%d", cnt), "", pal.EffectivePenCount() == cnt, func() {
						pal.PenCount = cnt
						pal.Normalize()
						cp := pal.Clone()
						_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.Palette = &cp })
						st.palRev.Set(st.palRev.Peek() + 1)
					})
				}
			})
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
				for idx, sw := range pal.Swatches {
					iCopy := idx
					col := sw.ToNRGBA()
					ui.Box().
						Tooltip(i18n.T("点击移除此色块", "Click to remove swatch")).
						OnClick(func() {
							if pal.RemoveSwatch(iCopy) {
								cp := pal.Clone()
								_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.Palette = &cp })
								st.palRev.Set(st.palRev.Peek() + 1)
							}
						}).
						Style(s.Width(22), s.Height(22), s.Radius(0), s.Background(s.RGB(col.R, col.G, col.B)), s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong), s.Cursor(s.CursorPointer))
				}
			})
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
			ui.TextInput(st.palAddHex).Placeholder("#38BDF8").Style(s.Width(100), s.Height(28), uikit.SquareInput)
			uikit.SecondaryButtonSM(i18n.TFunc("添加色块", "Add Swatch"), func() {
				cfg := sc.cfgStore.Get()
				pal := screencap.DefaultPaletteConfig()
				if cfg.Screenshot.Palette != nil {
					pal = cfg.Screenshot.Palette.Clone()
				}
				if pal.AddSwatch(parseHexForSettings(st.palAddHex.Peek())) {
					cp := pal.Clone()
					_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.Palette = &cp })
					st.palRev.Set(st.palRev.Peek() + 1)
				}
			})
			uikit.SecondaryButtonSM(i18n.TFunc("导出 JSON", "Export JSON"), func() {
				cfg := sc.cfgStore.Get()
				pal := screencap.DefaultPaletteConfig()
				if cfg.Screenshot.Palette != nil {
					pal = cfg.Screenshot.Palette.Clone()
				}
				if js, err := pal.ExportPaletteJSON(); err == nil {
					st.palShareJSON.Set(js)
					uikit.Notify(c, i18n.T("已生成色板 JSON", "Exported palette JSON"))
				}
			})
			uikit.SecondaryButtonSM(i18n.TFunc("导入 JSON", "Import JSON"), func() {
				imported, err := screencap.ImportPaletteJSON(st.palShareJSON.Peek())
				if err != nil {
					uikit.NotifyError(c, err.Error())
					return
				}
				cp := imported.Clone()
				_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.Palette = &cp })
				st.palRev.Set(st.palRev.Peek() + 1)
				uikit.Notify(c, i18n.T("已导入自定义调色板", "Imported custom palette"))
			})
		})
		ui.TextInput(st.palShareJSON).Placeholder(`{"pen_count":5,"swatches":[...]}`).Style(s.Width(s.Fill), s.Height(28), uikit.SquareInput)
	}, s.Gap(10))

	// 4. Screen Hot Corners Card
	uikit.Card(func() {
		ui.Dynamic(func() {
			uikit.SectionHeader(
				uikit.IconDisplay,
				i18n.T("屏幕触发角 (Hot Corners)", "Screen Hot Corners"),
				i18n.T("鼠标停留在屏幕四角达到延时后自动触发截屏、贴图或主面板", "Trigger capture, pin, or launcher actions when hovering in any screen corner"),
				nil,
			)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(i18n.TFunc("启用屏幕触发角", "Enable Screen Hot Corners")).Style(s.Grow(1), s.FontSize(12.5))
			uikit.ToggleSwitch(st.hcEnabled, "Enable Hot Corners", "", nil)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(i18n.TFunc("触发停留延时 (ms)", "Corner Dwell Delay (ms)")).Style(s.Grow(1), s.FontSize(12))
			ui.Select(st.hcDwellMs, []string{"150", "250", "400", "600"}).Label("Dwell Delay").Style(s.Width(110), uikit.SquareControl)
		})
		cornerRow := func(labelZH, labelEN string, sig *ui.Signal[string]) {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(i18n.TFunc(labelZH, labelEN)).Style(s.Grow(1), s.FontSize(12))
				ui.SelectNamed(sig, quickActionOptions, formatQuickActionLabel).Label(labelEN).Style(s.Width(210), uikit.SquareControl)
			})
		}
		cornerRow("左上角触发动作", "Top-Left Corner", st.hcTopLeft)
		cornerRow("右上角触发动作", "Top-Right Corner", st.hcTopRight)
		cornerRow("左下角触发动作", "Bottom-Left Corner", st.hcBottomLeft)
		cornerRow("右下角触发动作", "Bottom-Right Corner", st.hcBottomRight)
	}, s.Gap(10))
}

func (sc *SettingsController) renderShortcutIgnoreCard(c *ui.Context) {
	st := &sc.shot
	uikit.Card(func() {
		ui.Dynamic(func() {
			uikit.SectionHeader(
				uikit.IconShield,
				i18n.T("在指定程序忽略全局快捷键", "Ignore Global Shortcuts in Specified Apps"),
				i18n.T("当指定进程或窗口处于前台时自动跳过对应全局热键（用逗号分隔多个程序名，如 mstsc, vmware, code）", "Skip global shortcuts when matching foreground processes/titles are active (comma-separated, e.g. mstsc, code)"),
				nil,
			)
		})

		scopes := []string{"*", "main", "super"}
		for _, man := range sc.registry.Manifests() {
			for _, f := range man.Features {
				scopes = append(scopes, f.Code)
			}
		}

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.SelectNamed(st.ignoreScope, scopes, func(v string) string {
				if v == "*" {
					return i18n.T("全部快捷键 (*)", "All Shortcuts (*)")
				}
				if v == "main" {
					return i18n.T("主搜索栏热键", "Main Summon Hotkey")
				}
				if v == "super" {
					return i18n.T("超级面板热键", "Super Panel Hotkey")
				}
				return v
			}).Label("Ignore Scope").Style(s.Width(210), uikit.SquareControl)

			ui.TextInput(st.ignoreAppsInput).
				Placeholder("mstsc, vmware, code").
				Style(s.Grow(1), s.Height(28), uikit.SquareInput)

			uikit.PrimaryButtonSM(i18n.TFunc("保存规则", "Save Rule"), func() {
				scope := st.ignoreScope.Peek()
				raw := strings.Split(st.ignoreAppsInput.Peek(), ",")
				var cleaned []string
				for _, r := range raw {
					if t := strings.TrimSpace(r); t != "" {
						cleaned = append(cleaned, t)
					}
				}
				_ = sc.cfgStore.Update(func(cfg *store.Config) {
					if len(cleaned) == 0 {
						delete(cfg.ShortcutIgnoreApps, scope)
					} else {
						cfg.ShortcutIgnoreApps[scope] = cleaned
					}
				})
				st.ignoreRev.Set(st.ignoreRev.Peek() + 1)
				uikit.Notify(c, i18n.T("已更新快捷键忽略程序列表", "Updated ignored apps rule"))
			})
		})

		ui.Dynamic(func() {
			_ = st.ignoreRev.Get()
			rules := sc.cfgStore.Get().ShortcutIgnoreApps
			if len(rules) == 0 {
				ui.Text(i18n.T("当前未配置忽略规则。", "No per-app ignore rules configured yet.")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
				return
			}
			for scope, apps := range rules {
				sCopy := scope
				aList := strings.Join(apps, ", ")
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(fmt.Sprintf("%s → %s", sCopy, aList)).Style(s.Grow(1), s.FontSize(12), s.Font("monospace"))
					uikit.DangerButtonSM(i18n.T("移除", "Remove"), func() {
						_ = sc.cfgStore.Update(func(cfg *store.Config) { delete(cfg.ShortcutIgnoreApps, sCopy) })
						st.ignoreRev.Set(st.ignoreRev.Peek() + 1)
					})
				})
			}
		})
	}, s.Gap(10))
}

func parseHexForSettings(raw string) color.NRGBA {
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
