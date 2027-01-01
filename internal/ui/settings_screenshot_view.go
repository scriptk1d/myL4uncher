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
	autoSave          *ui.Signal[bool]
	autoSaveDir       *ui.Signal[string]
	autoSaveTpl       *ui.Signal[string]
	autoSaveFmt       *ui.Signal[string]
	quickSaveDir      *ui.Signal[string]
	quickSaveTpl      *ui.Signal[string]
	quickSaveFmt      *ui.Signal[string]
	defaultUnit       *ui.Signal[string]
	defaultDelay      *ui.Signal[string]
	includeCursor     *ui.Signal[bool]
	hideManualSave    *ui.Signal[bool]
	shadowEnabled     *ui.Signal[bool]
	shadowRadius      *ui.Signal[string]
	shadowBorderW     *ui.Signal[string]
	cornerRadius      *ui.Signal[string]
	exportQuality     *ui.Signal[string]
	textFontFamily    *ui.Signal[string]
	fontFilter        *ui.Signal[string]
	fontPickerOpen    *ui.Signal[bool]
	defaultTextSize   *ui.Signal[string]
	defaultStrokeW    *ui.Signal[string]
	defaultOutlineW   *ui.Signal[string]
	historyMaxItems   *ui.Signal[string]
	autoDetectQR      *ui.Signal[bool]
	autoDetectWin     *ui.Signal[bool]
	thumbW            *ui.Signal[string]
	thumbH            *ui.Signal[string]
	pinAllWS          *ui.Signal[bool]
	extCmd            *ui.Signal[string]
	magEnabled        *ui.Signal[bool]
	magStyle          *ui.Signal[string]
	magZoom           *ui.Signal[string]
	magSize           *ui.Signal[string]
	magGrid           *ui.Signal[bool]
	magCrosshair      *ui.Signal[bool]
	magColorFmt       *ui.Signal[string]
	hcEnabled         *ui.Signal[bool]
	hcDwellMs         *ui.Signal[string]
	hcTopLeft         *ui.Signal[string]
	hcTopRight        *ui.Signal[string]
	hcBottomLeft      *ui.Signal[string]
	hcBottomRight     *ui.Signal[string]
	recSaveDir        *ui.Signal[string]
	recFormat         *ui.Signal[string]
	recFPS            *ui.Signal[string]
	recQuality        *ui.Signal[string]
	recDelay          *ui.Signal[string]
	recCursor         *ui.Signal[bool]
	recAudio          *ui.Signal[bool]
	recBackend        *ui.Signal[string]
	recShowHUD        *ui.Signal[bool]
	palPenCount       *ui.Signal[int]
	palAddHex         *ui.Signal[string]
	palShareJSON      *ui.Signal[string]
	palRev            *ui.Signal[uint64]
	ignoreScope       *ui.Signal[string]
	ignoreAppsInput   *ui.Signal[string]
	ignoreRev         *ui.Signal[uint64]
}

func newScreenshotSettingsState(cfg store.Config) screenshotSettingsState {
	sc := cfg.Screenshot
	hc := cfg.HotCorners
	rc := cfg.ScreenRec
	penCount := 5
	if sc.Palette != nil {
		penCount = sc.Palette.EffectivePenCount()
	}
	fontFam := strings.TrimSpace(sc.TextFontFamily)
	if fontFam == "" {
		fontFam = "Auto"
	}
	qualStr := "100"
	switch {
	case sc.ExportQuality <= 75:
		qualStr = "70"
	case sc.ExportQuality <= 88:
		qualStr = "85"
	case sc.ExportQuality < 100:
		qualStr = "95"
	}
	return screenshotSettingsState{
		autoSave:          ui.NewSignal(sc.AutoSave),
		autoSaveDir:       ui.NewSignal(sc.AutoSaveDir),
		autoSaveTpl:       ui.NewSignal(sc.AutoSaveTemplate),
		autoSaveFmt:       ui.NewSignal(sc.AutoSaveFormat),
		quickSaveDir:      ui.NewSignal(cfg.ScreenshotSaveDir),
		quickSaveTpl:      ui.NewSignal(sc.QuickSaveTemplate),
		quickSaveFmt:      ui.NewSignal(sc.QuickSaveFormat),
		defaultUnit:       ui.NewSignal(sc.DefaultUnit),
		defaultDelay:      ui.NewSignal(strconv.Itoa(sc.DefaultDelaySec)),
		includeCursor:     ui.NewSignal(sc.IncludeCursor),
		hideManualSave:    ui.NewSignal(sc.HideOnManualSave),
		shadowEnabled:     ui.NewSignal(sc.ShadowEnabled),
		shadowRadius:      ui.NewSignal(strconv.Itoa(sc.ShadowRadius)),
		shadowBorderW:     ui.NewSignal(strconv.Itoa(sc.ShadowBorderWidth)),
		cornerRadius:      ui.NewSignal(strconv.Itoa(sc.CornerRadius)),
		exportQuality:     ui.NewSignal(qualStr),
		textFontFamily:    ui.NewSignal(fontFam),
		fontFilter:        ui.NewSignal(""),
		fontPickerOpen:    ui.NewSignal(false),
		defaultTextSize:   ui.NewSignal(strconv.Itoa(sc.DefaultTextSize)),
		defaultStrokeW:    ui.NewSignal(strconv.Itoa(sc.DefaultStrokeWidth)),
		defaultOutlineW:   ui.NewSignal(strconv.Itoa(sc.DefaultOutlineWidth)),
		historyMaxItems:   ui.NewSignal(strconv.Itoa(sc.HistoryMaxItems)),
		autoDetectQR:      ui.NewSignal(sc.AutoDetectQR),
		autoDetectWin:     ui.NewSignal(sc.AutoDetectWindows),
		thumbW:            ui.NewSignal(strconv.Itoa(sc.DefaultThumbW)),
		thumbH:            ui.NewSignal(strconv.Itoa(sc.DefaultThumbH)),
		pinAllWS:          ui.NewSignal(sc.PinAllWorkspaces),
		extCmd:            ui.NewSignal(cfg.ScreenshotExtCmd),
		magEnabled:        ui.NewSignal(sc.Magnifier.Enabled),
		magStyle:          ui.NewSignal(sc.Magnifier.Style),
		magZoom:           ui.NewSignal(strconv.Itoa(sc.Magnifier.Zoom)),
		magSize:           ui.NewSignal(strconv.Itoa(sc.Magnifier.Size)),
		magGrid:           ui.NewSignal(sc.Magnifier.ShowGrid),
		magCrosshair:      ui.NewSignal(sc.Magnifier.ShowCrosshair),
		magColorFmt:       ui.NewSignal(sc.Magnifier.ColorFormat),
		hcEnabled:         ui.NewSignal(hc.Enabled),
		hcDwellMs:         ui.NewSignal(strconv.Itoa(hc.DwellMs)),
		hcTopLeft:         ui.NewSignal(hc.TopLeft),
		hcTopRight:        ui.NewSignal(hc.TopRight),
		hcBottomLeft:      ui.NewSignal(hc.BottomLeft),
		hcBottomRight:     ui.NewSignal(hc.BottomRight),
		recSaveDir:        ui.NewSignal(cfg.ScreenRecSaveDir),
		recFormat:         ui.NewSignal(rc.DefaultFormat),
		recFPS:            ui.NewSignal(strconv.Itoa(rc.DefaultFPS)),
		recQuality:        ui.NewSignal(rc.DefaultQuality),
		recDelay:          ui.NewSignal(strconv.Itoa(rc.DefaultDelaySec)),
		recCursor:         ui.NewSignal(rc.IncludeCursor),
		recAudio:          ui.NewSignal(rc.RecordAudio),
		recBackend:        ui.NewSignal(rc.BackendPreference),
		recShowHUD:        ui.NewSignal(rc.ShowFloatingHUD),
		palPenCount:       ui.NewSignal(penCount),
		palAddHex:         ui.NewSignal("#38BDF8"),
		palShareJSON:      ui.NewSignal(""),
		palRev:            ui.NewSignal[uint64](1),
		ignoreScope:       ui.NewSignal("*"),
		ignoreAppsInput:   ui.NewSignal(strings.Join(cfg.ShortcutIgnoreApps["*"], ", ")),
		ignoreRev:         ui.NewSignal[uint64](1),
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
	watchChange(st.exportQuality.Get, func(v, _ string) {
		q, _ := strconv.Atoi(v)
		_ = sc.cfgStore.Update(func(c *store.Config) {
			c.Screenshot.ExportQuality = q
			if q < 100 {
				c.Screenshot.QuickSaveFormat = "jpg"
			} else {
				c.Screenshot.QuickSaveFormat = "png"
			}
		})
	})
	watchChange(st.textFontFamily.Get, func(v, _ string) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.TextFontFamily = v })
	})
	watchChange(st.defaultTextSize.Get, func(v, _ string) {
		sz, _ := strconv.Atoi(v)
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.DefaultTextSize = sz })
	})
	watchChange(st.defaultStrokeW.Get, func(v, _ string) {
		w, _ := strconv.Atoi(v)
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.DefaultStrokeWidth = w })
	})
	watchChange(st.defaultOutlineW.Get, func(v, _ string) {
		w, _ := strconv.Atoi(v)
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.DefaultOutlineWidth = w })
	})
	watchChange(st.historyMaxItems.Get, func(v, _ string) {
		n, _ := strconv.Atoi(v)
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.HistoryMaxItems = n })
	})
	watchChange(st.autoDetectQR.Get, func(v, _ bool) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.AutoDetectQR = v })
	})
	watchChange(st.autoDetectWin.Get, func(v, _ bool) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.AutoDetectWindows = v })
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
	watchChange(st.magSize.Get, func(v, _ string) {
		sz, _ := strconv.Atoi(v)
		_ = sc.cfgStore.Update(func(c *store.Config) { c.Screenshot.Magnifier.Size = sz })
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
	watchChange(st.recFormat.Get, func(v, _ string) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.ScreenRec.DefaultFormat = v })
	})
	watchChange(st.recFPS.Get, func(v, _ string) {
		fps, _ := strconv.Atoi(v)
		_ = sc.cfgStore.Update(func(c *store.Config) { c.ScreenRec.DefaultFPS = fps })
	})
	watchChange(st.recQuality.Get, func(v, _ string) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.ScreenRec.DefaultQuality = v })
	})
	watchChange(st.recDelay.Get, func(v, _ string) {
		d, _ := strconv.Atoi(v)
		_ = sc.cfgStore.Update(func(c *store.Config) { c.ScreenRec.DefaultDelaySec = d })
	})
	watchChange(st.recCursor.Get, func(v, _ bool) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.ScreenRec.IncludeCursor = v })
	})
	watchChange(st.recAudio.Get, func(v, _ bool) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.ScreenRec.RecordAudio = v })
	})
	watchChange(st.recBackend.Get, func(v, _ string) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.ScreenRec.BackendPreference = v })
	})
	watchChange(st.recShowHUD.Get, func(v, _ bool) {
		_ = sc.cfgStore.Update(func(c *store.Config) { c.ScreenRec.ShowFloatingHUD = v })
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
			ui.Select(st.defaultUnit, []string{"px", "dip"}).Label("Default Unit").Style(s.Width(78), uikit.SquareControl)
			ui.Text(i18n.TFunc("默认延时(秒)", "Default Delay(s)")).Style(s.FontSize(12))
			ui.Select(st.defaultDelay, []string{"0", "3", "5", "10"}).Label("Default Delay").Style(s.Width(74), uikit.SquareControl)
			ui.Text(i18n.TFunc("导出画质", "Export Quality")).Style(s.FontSize(12))
			ui.SelectNamed(st.exportQuality, []string{"100", "95", "85", "70"}, func(v string) string {
				switch v {
				case "100":
					return i18n.T("PNG 无损 (100%)", "PNG Lossless")
				case "95":
					return i18n.T("JPG 高画质 (95%)", "JPG High (95%)")
				case "85":
					return i18n.T("JPG 标准 (85%)", "JPG Standard (85%)")
				default:
					return i18n.T("JPG 轻量 (70%)", "JPG Light (70%)")
				}
			}).Label("Export Quality").Style(s.Width(148), uikit.SquareControl)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Wrap(true)).Children(func() {
			ui.Text(i18n.TFunc("默认圆角(px)", "Corner Radius")).Style(s.FontSize(12))
			ui.TextInput(st.cornerRadius).Style(s.Width(54), s.Height(28), uikit.SquareInput)
			ui.Text(i18n.TFunc("阴影半径(px)", "Shadow Radius")).Style(s.FontSize(12))
			ui.TextInput(st.shadowRadius).Style(s.Width(54), s.Height(28), uikit.SquareInput)
			ui.Text(i18n.TFunc("边框宽度(px)", "Border Width")).Style(s.FontSize(12))
			ui.TextInput(st.shadowBorderW).Style(s.Width(54), s.Height(28), uikit.SquareInput)
			ui.Text(i18n.TFunc("历史上限", "History Limit")).Style(s.FontSize(12))
			ui.Select(st.historyMaxItems, []string{"20", "40", "80", "120"}).Label("History Limit").Style(s.Width(76), uikit.SquareControl)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(i18n.TFunc("截屏时自动识别窗口与界面元素边界", "Auto-Detect Windows & UI Elements While Capturing")).Style(s.Grow(1), s.FontSize(12.5))
			uikit.ToggleSwitch(st.autoDetectWin, "Auto Detect Windows", "", nil)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(i18n.TFunc("框选后自动识别并提示二维码内容", "Auto-Scan QR Codes After Selection")).Style(s.Grow(1), s.FontSize(12.5))
			uikit.ToggleSwitch(st.autoDetectQR, "Auto Detect QR", "", nil)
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
				sRad, _ := strconv.Atoi(strings.TrimSpace(st.shadowRadius.Peek()))
				sBW, _ := strconv.Atoi(strings.TrimSpace(st.shadowBorderW.Peek()))
				tw, _ := strconv.Atoi(strings.TrimSpace(st.thumbW.Peek()))
				th, _ := strconv.Atoi(strings.TrimSpace(st.thumbH.Peek()))
				_ = sc.cfgStore.Update(func(cfg *store.Config) {
					cfg.ScreenshotSaveDir = strings.TrimSpace(st.quickSaveDir.Peek())
					cfg.ScreenshotExtCmd = strings.TrimSpace(st.extCmd.Peek())
					cfg.Screenshot.AutoSaveDir = strings.TrimSpace(st.autoSaveDir.Peek())
					cfg.Screenshot.QuickSaveTemplate = strings.TrimSpace(st.quickSaveTpl.Peek())
					cfg.Screenshot.AutoSaveTemplate = strings.TrimSpace(st.quickSaveTpl.Peek())
					cfg.Screenshot.CornerRadius = rad
					cfg.Screenshot.ShadowRadius = sRad
					cfg.Screenshot.ShadowBorderWidth = sBW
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

	// 1b. Annotation Defaults & All System Fonts Picker Card
	uikit.Card(func() {
		allFonts := screencap.ListSystemFonts()
		ui.Dynamic(func() {
			uikit.SectionHeader(
				uikit.IconPalette,
				i18n.T("标注默认样式与系统字体", "Annotation Defaults & System Font"),
				i18n.T(
					fmt.Sprintf("从系统已安装的 %d 款字体中选择默认标注字体（支持实时搜索），并配置默认字号、线宽与文字描边", len(allFonts)),
					fmt.Sprintf("Choose default annotation font from all %d installed system fonts (with instant filter), plus default size, stroke, and outline", len(allFonts)),
				),
				nil,
			)
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Text(i18n.TFunc("默认标注字体", "Default Font")).Style(s.Width(100), s.FontSize(12))
			ui.Dynamic(func() {
				cur := st.textFontFamily.Get()
				open := st.fontPickerOpen.Get()
				label := cur
				if cur == "" || strings.EqualFold(cur, "Auto") {
					label = i18n.T("自动（多语言 CJK+Latin）", "Auto (CJK+Latin)")
				}
				caret := "▾"
				if open {
					caret = "▴"
				}
				uikit.SecondaryButtonSM(fmt.Sprintf("%s  %s", label, caret), func() {
					st.fontPickerOpen.Set(!st.fontPickerOpen.Peek())
				})
			})
			ui.TextInput(st.fontFilter).
				Placeholder(i18n.T("输入关键词筛选系统字体（如 Noto / YaHei / Mono）…", "Filter installed fonts (e.g. Noto / Mono)…")).
				Style(s.Grow(1), s.Height(28), uikit.SquareInput)
		})

		ui.Dynamic(func() {
			open := st.fontPickerOpen.Get()
			q := strings.ToLower(strings.TrimSpace(st.fontFilter.Get()))
			cur := st.textFontFamily.Get()
			if !open && q == "" {
				return
			}
			var filtered []screencap.FontOption
			for _, f := range allFonts {
				if q == "" || strings.Contains(strings.ToLower(f.Name), q) {
					filtered = append(filtered, f)
				}
			}
			ui.Column().Style(
				s.Width(s.Fill), s.Background(s.Palette.Background),
				s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong), s.Radius(0),
			).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Padding(4, 8), s.Background(s.Palette.Surface)).Children(func() {
					ui.Text(fmt.Sprintf(i18n.T("已匹配 %d / %d 款系统字体（点击即可应用）", "Showing %d / %d system fonts (click to select)"), len(filtered), len(allFonts))).
						Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
					if open {
						uikit.ChipButton(i18n.T("收起", "Collapse"), "", false, func() {
							st.fontPickerOpen.Set(false)
						})
					}
				})
				ui.ScrollView().Style(s.Width(s.Fill), s.Height(180)).Children(func() {
					if len(filtered) == 0 {
						ui.Text(i18n.T("未找到匹配字体", "No matching fonts found")).Style(s.Padding(10), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						return
					}
					for _, f := range filtered {
						fam := f.Name
						active := strings.EqualFold(cur, fam) || (fam == "Auto" && (cur == "" || strings.EqualFold(cur, "Auto")))
						display := fam
						if fam == "Auto" {
							display = i18n.T("Auto — 自动匹配多语言（中英日韩）", "Auto — Automatic Multilingual (CJK + Latin)")
						}
						bg := s.Palette.Background
						fg := s.Palette.Text
						if active {
							bg = s.Palette.Accent
							fg = s.RGB(255, 255, 255)
						}
						ui.Row().
							OnClick(func() {
								st.textFontFamily.Set(fam)
								st.fontPickerOpen.Set(false)
								st.fontFilter.Set("")
								uikit.Notify(c, i18n.T("已切换默认标注字体: ", "Default annotation font set: ")+fam)
							}).
							Style(
								s.Direction(s.Horizontal), s.Align(s.Center), s.Padding(5, 10), s.Gap(8),
								s.Background(bg), s.Cursor(s.CursorPointer), s.Radius(0),
								s.When(!active, s.Hover(s.Background(s.Palette.SurfaceHover))),
							).
							Children(func() {
								ui.Text(display).Style(s.FontSize(12), s.TextColor(fg), s.Grow(1))
								if active {
									ui.Text("✓").Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(fg))
								}
							})
					}
				})
			})
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Wrap(true)).Children(func() {
			ui.Text(i18n.TFunc("默认文字字号(px)", "Default Text Size")).Style(s.FontSize(12))
			ui.Select(st.defaultTextSize, []string{"12", "16", "20", "24", "28", "36", "48"}).Label("Default Text Size").Style(s.Width(78), uikit.SquareControl)
			ui.Text(i18n.TFunc("默认画笔线宽(px)", "Default Stroke Width")).Style(s.FontSize(12))
			ui.Select(st.defaultStrokeW, []string{"2", "3", "4", "6", "8", "12"}).Label("Default Stroke Width").Style(s.Width(74), uikit.SquareControl)
			ui.Text(i18n.TFunc("默认文字描边(px)", "Default Outline")).Style(s.FontSize(12))
			ui.Select(st.defaultOutlineW, []string{"0", "1", "2", "3", "4", "5"}).Label("Default Outline").Style(s.Width(74), uikit.SquareControl)
		})
	}, s.Gap(10))

	// 2. Magnifier Customization & Hide Card
	uikit.Card(func() {
		ui.Dynamic(func() {
			uikit.SectionHeader(
				uikit.IconSearch,
				i18n.T("取色放大镜样式", "Pixel Magnifier Style"),
				i18n.T("自定义截屏放大镜的外观、尺寸、缩放倍数、网格与色彩格式，或完全隐藏放大镜", "Customize magnifier appearance, size, zoom, grid, and color format, or completely hide it"),
				nil,
			)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(i18n.TFunc("显示截屏放大镜（关闭即完全隐藏；开启后悬停 8 个调节点也可看像素点阵）", "Show Magnifier Loupe (Off = Hidden; shows pixel grid on 8-handle hover)")).Style(s.Grow(1), s.FontSize(12.5))
			uikit.ToggleSwitch(st.magEnabled, "Show Magnifier", "", nil)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Text(i18n.TFunc("外观样式", "Style")).Style(s.FontSize(12))
			ui.Select(st.magStyle, []string{"square", "circle", "compact", "minimal"}).Label("Magnifier Style").Style(s.Width(108), uikit.SquareControl)
			ui.Text(i18n.TFunc("放大倍数", "Zoom")).Style(s.FontSize(12))
			ui.Select(st.magZoom, []string{"4", "8", "12", "16"}).Label("Magnifier Zoom").Style(s.Width(72), uikit.SquareControl)
			ui.Text(i18n.TFunc("视窗尺寸", "Size")).Style(s.FontSize(12))
			ui.Select(st.magSize, []string{"120", "160", "200", "240"}).Label("Magnifier Size").Style(s.Width(78), uikit.SquareControl)
			ui.Text(i18n.TFunc("色值格式", "Color")).Style(s.FontSize(12))
			ui.Select(st.magColorFmt, []string{"hex", "rgb", "hsl"}).Label("Color Format").Style(s.Width(78), uikit.SquareControl)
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

	// 2b. Screen Recording Defaults Card
	uikit.Card(func() {
		ui.Dynamic(func() {
			uikit.SectionHeader(
				uikit.IconRecord,
				i18n.T("屏幕录制默认参数", "Screen Recording Defaults"),
				i18n.T("配置录屏保存目录、默认格式、帧率、画质、倒计时、引擎与浮动控制条", "Configure recording directory, default format, FPS, quality, countdown, capture engine, and floating HUD"),
				nil,
			)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Text(i18n.TFunc("录屏保存目录", "Record Save Dir")).Style(s.Width(110), s.FontSize(12))
			ui.TextInput(st.recSaveDir).Placeholder(i18n.T("留空则使用默认视频目录", "Default Videos/myL4uncher")).Style(s.Grow(1), s.Height(28), uikit.SquareInput)
			uikit.SecondaryButtonSM(i18n.TFunc("保存目录", "Save Dir"), func() {
				_ = sc.cfgStore.Update(func(cfg *store.Config) {
					cfg.ScreenRecSaveDir = strings.TrimSpace(st.recSaveDir.Peek())
				})
				uikit.Notify(c, i18n.T("已保存录屏目录", "Saved recording directory"))
			})
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Text(i18n.TFunc("默认格式", "Format")).Style(s.FontSize(12))
			ui.Select(st.recFormat, []string{"mp4", "gif", "webm"}).Label("Rec Format").Style(s.Width(82), uikit.SquareControl)
			ui.Text(i18n.TFunc("帧率(FPS)", "FPS")).Style(s.FontSize(12))
			ui.Select(st.recFPS, []string{"10", "15", "24", "30", "60"}).Label("Rec FPS").Style(s.Width(72), uikit.SquareControl)
			ui.Text(i18n.TFunc("画质", "Quality")).Style(s.FontSize(12))
			ui.SelectNamed(st.recQuality, []string{"low", "medium", "high"}, func(v string) string {
				switch v {
				case "low":
					return i18n.T("轻量 (低)", "Low")
				case "high":
					return i18n.T("高清 (高)", "High")
				default:
					return i18n.T("标准 (中)", "Medium")
				}
			}).Label("Rec Quality").Style(s.Width(104), uikit.SquareControl)
			ui.Text(i18n.TFunc("倒计时(秒)", "Delay(s)")).Style(s.FontSize(12))
			ui.Select(st.recDelay, []string{"0", "3", "5"}).Label("Rec Delay").Style(s.Width(68), uikit.SquareControl)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Text(i18n.TFunc("录屏引擎偏好", "Capture Engine")).Style(s.FontSize(12))
			ui.SelectNamed(st.recBackend, []string{"", "portal-pipewire", "ffmpeg-pipe", "builtin-gif"}, func(v string) string {
				switch v {
				case "portal-pipewire":
					return i18n.T("Wayland 原生 Portal + PipeWire", "Wayland Portal + PipeWire")
				case "ffmpeg-pipe":
					return i18n.T("FFmpeg 帧管道", "FFmpeg Frame Pipe")
				case "builtin-gif":
					return i18n.T("内置 GIF", "Built-in GIF")
				default:
					return i18n.T("自动选择最优引擎", "Auto (Recommended)")
				}
			}).Label("Rec Backend").Style(s.Width(220), uikit.SquareControl)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(16), s.Wrap(true)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(i18n.TFunc("录制鼠标光标", "Capture Cursor")).Style(s.FontSize(12))
				uikit.ToggleSwitch(st.recCursor, "Rec Cursor", "", nil)
			})
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(i18n.TFunc("录制系统音频", "Record Audio")).Style(s.FontSize(12))
				uikit.ToggleSwitch(st.recAudio, "Rec Audio", "", nil)
			})
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(i18n.TFunc("显示顶部悬浮控制条", "Show Floating HUD")).Style(s.FontSize(12))
				uikit.ToggleSwitch(st.recShowHUD, "Show HUD", "", nil)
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
