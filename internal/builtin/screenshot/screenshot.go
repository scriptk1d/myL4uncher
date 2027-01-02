package screenshot

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	"github.com/scriptk1d/nothing/button"
	"github.com/scriptk1d/nothing/components"
	"github.com/scriptk1d/nothing/desktop"
	"github.com/scriptk1d/nothing/dialog"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

// PinWindowHost abstracts floating OS pin window lifecycle managed by the desktop Application.
type PinWindowHost interface {
	OpenOrSyncPin(item *screencap.PinItem)
	ClosePin(id string)
	SyncAllPins(items []*screencap.PinItem)
}

// SnipOverlayHost abstracts the F1 full-screen frozen screen-mask snip & direct annotation overlay.
type SnipOverlayHost interface {
	StartSnip()
	StartDelayedSnip(delaySec int)
	StartRepeatLast()
	StartActiveWindowSnip()
	StartWhiteboardSnip(transparent bool)
	StartSuperSnip()
	PinActiveSelection() bool
}

// Provider exposes Screenshot, Screen-Mask Snip (F1), and Pin-to-Screen (F2) built-in features.
type Provider struct {
	cfgStore *store.ConfigStore
	history  *screencap.HistoryStore
	pins     *screencap.PinManager

	mu       sync.Mutex
	pinHost  PinWindowHost
	snipHost SnipOverlayHost
	lastOpt  screencap.CaptureOptions
}

// NewProvider initializes the Screenshot & Pin Studio provider with persistent history and pin manager.
func NewProvider(cfgStore *store.ConfigStore, dataDir string) *Provider {
	histDir := ""
	if strings.TrimSpace(dataDir) != "" {
		histDir = filepath.Join(dataDir, "screencap", "history")
	}
	p := &Provider{
		cfgStore: cfgStore,
		history:  screencap.NewHistoryStore(histDir, 40),
		pins:     screencap.NewPinManager(),
		lastOpt: screencap.CaptureOptions{
			Mode:        screencap.ModeFullScreen,
			Unit:        screencap.UnitPX,
			AspectRatio: screencap.RatioFree,
			BoardWidth:  1280,
			BoardHeight: 720,
		},
	}
	p.pins.OnChange(func() {
		p.mu.Lock()
		host := p.pinHost
		p.mu.Unlock()
		if host != nil {
			host.SyncAllPins(p.pins.Items(""))
		}
	})
	return p
}

// SetPinWindowHost binds the host OS floating pin window coordinator.
func (p *Provider) SetPinWindowHost(h PinWindowHost) {
	p.mu.Lock()
	p.pinHost = h
	p.mu.Unlock()
}

// SetSnipOverlayHost binds the full-screen F1 snip & direct on-screen annotation overlay host.
func (p *Provider) SetSnipOverlayHost(h SnipOverlayHost) {
	p.mu.Lock()
	p.snipHost = h
	p.mu.Unlock()
}

// PinManager returns the shared pin manager so host windows can observe or mutate pin state.
func (p *Provider) PinManager() *screencap.PinManager {
	return p.pins
}

// HistoryStore returns the shared capture history store.
func (p *Provider) HistoryStore() *screencap.HistoryStore {
	return p.history
}

// Manifest declares the complete Screenshot, Super Snip, Whiteboard, and Pin Studio feature suite.
func (p *Provider) Manifest() core.ToolManifest {
	return core.ToolManifest{
		ID:            "screenshot",
		Name:          "Screenshot & Pin Studio",
		NameZH:        "截图与贴图工作台",
		Description:   "Screen capture, UI element detection, full 15-tool annotation, OCR/QR extraction, history replay, scroll stitch, and floating pins",
		DescriptionZH: "专业级屏幕截图、界面父/子元素检测、全套标注编辑、文字/二维码识别、历史重放、滚动长图与置顶贴图管理",
		Icon:          uikit.IconCamera,
		Features: []core.FeatureSpec{
			{
				Code:       "screenshot.snip",
				Title:      "Screen Snip & Annotate (F1)",
				TitleZH:    "屏幕框选截屏与标注 (F1)",
				Subtitle:   "Freeze screen mask to detect windows & UI elements, annotate directly on screen, press F2 to pin or Enter to copy",
				SubtitleZH: "全屏遮罩智能识别窗口与界面父/子元素，直接标注，按 F2 原位贴图、Enter 复制到剪贴板",
				Keywords:   []string{"screenshot", "snip", "capture", "f1", "jietu", "截图", "截屏", "框选截图", "区域截屏"},
				Mode:       core.ModeInstantAction,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "snip"},
					{Kind: core.TriggerKeyword, Keyword: "screenshot"},
					{Kind: core.TriggerKeyword, Keyword: "capture"},
					{Kind: core.TriggerKeyword, Keyword: "jietu"},
				},
			},
			{
				Code:       "screenshot.pin_clipboard",
				Title:      "Pin to Screen (F2)",
				TitleZH:    "置顶贴图到屏幕 (F2)",
				Subtitle:   "Pin active snip selection or clipboard image, web image URL, file, hex color, or text directly onto the desktop",
				SubtitleZH: "将当前框选区域或剪贴板中的图片、网页图片、文件、色值或文本贴为无边框置顶贴图",
				Keywords:   []string{"pin", "paste", "sticker", "f2", "tietu", "贴图", "置顶贴图", "剪贴板贴图"},
				Mode:       core.ModeInstantAction,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "pin"},
					{Kind: core.TriggerKeyword, Keyword: "tietu"},
				},
			},
			{
				Code:       "screenshot.repeat_last",
				Title:      "Repeat Last Capture Region",
				TitleZH:    "重复上一次截屏区域",
				Subtitle:   "Re-open the snip overlay pre-locked to the exact previous capture rectangle",
				SubtitleZH: "按上一次截屏区域一键复用框选位置并立即截屏或标注",
				Keywords:   []string{"repeat", "last", "snip", "重复截屏", "上次区域"},
				Mode:       core.ModeInstantAction,
				SuperPanel: false,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "sniplast"},
				},
			},
			{
				Code:       "screenshot.snip_delay",
				Title:      "Delayed Screen Capture",
				TitleZH:    "延时截屏",
				Subtitle:   "Start a countdown delayed screen snip to capture hover menus and popups",
				SubtitleZH: "倒计时延时后自动冻结屏幕，适合截取悬停菜单与弹出层",
				Keywords:   []string{"delay", "timer", "countdown", "延时截屏", "倒计时截图"},
				Mode:       core.ModeInstantAction,
				SuperPanel: false,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "snipdelay"},
				},
			},
			{
				Code:       "screenshot.active_window",
				Title:      "Active Window Capture",
				TitleZH:    "活动窗口截屏",
				Subtitle:   "Capture the currently focused foreground window directly for annotation or pinning",
				SubtitleZH: "一键截取当前活动前景窗口进入标注与导出",
				Keywords:   []string{"active window", "window capture", "活动窗口", "窗口截屏"},
				Mode:       core.ModeInstantAction,
				SuperPanel: false,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "activewin"},
				},
			},
			{
				Code:       "screenshot.super_snip",
				Title:      "Super Snip & Scroll Stitch",
				TitleZH:    "超级截屏与长图拼接",
				Subtitle:   "Launch assisted Super Snip with UI element stepping and multi-frame scroll stitching",
				SubtitleZH: "启动超级截屏，支持父/子界面元素定位与多帧滚动长图拼接",
				Keywords:   []string{"super snip", "scroll", "stitch", "long screenshot", "超级截屏", "长截图", "滚动截屏"},
				Mode:       core.ModeInstantAction,
				SuperPanel: false,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "supersnip"},
				},
			},
			{
				Code:       "screenshot.whiteboard",
				Title:      "Whiteboard Annotation Mode",
				TitleZH:    "白板模式",
				Subtitle:   "Open a clean full-screen solid whiteboard canvas with all 15 annotation tools",
				SubtitleZH: "打开纯色白板画布并直接使用全套 15 种标注工具绘图",
				Keywords:   []string{"whiteboard", "draw", "sketch", "白板", "白板模式"},
				Mode:       core.ModeInstantAction,
				SuperPanel: false,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "whiteboard"},
				},
			},
			{
				Code:       "screenshot.transparent_whiteboard",
				Title:      "Transparent Whiteboard Mode",
				TitleZH:    "透明白板模式",
				Subtitle:   "Open a transparent RGBA whiteboard canvas to export transparent annotated overlays",
				SubtitleZH: "打开透明背景白板画布，导出带透明通道的标注图层或贴图",
				Keywords:   []string{"transparent whiteboard", "alpha board", "透明白板"},
				Mode:       core.ModeInstantAction,
				SuperPanel: false,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "alphaboard"},
				},
			},
			{
				Code:       "screenshot.toggle_pins",
				Title:      "Show / Hide All Floating Pins",
				TitleZH:    "一键显示 / 隐藏全部贴图",
				Subtitle:   "Toggle visibility of all floating desktop pin windows at once",
				SubtitleZH: "批量切换桌面上所有置顶贴图窗口的显示与隐藏状态",
				Keywords:   []string{"toggle pins", "hide pins", "show pins", "隐藏贴图", "显示贴图"},
				Mode:       core.ModeInstantAction,
				SuperPanel: false,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "togglepins"},
				},
			},
			{
				Code:       "screenshot.studio",
				Title:      "Pin Groups & Capture History",
				TitleZH:    "贴图分组与截图历史管理",
				Subtitle:   "Manage pin groups, multi-select batch edits, un-ghost click-through pins, replay capture history, and OCR/QR",
				SubtitleZH: "管理悬浮贴图分组、多选批处理、恢复穿透贴图、重放历史截图与文字/二维码识别",
				Keywords:   []string{"pins", "screenshot history", "whiteboard", "ocr", "贴图管理", "截图历史", "白板"},
				Mode:       core.ModeWindow,
				SuperPanel: false,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "pins"},
					{Kind: core.TriggerImage, Priority: 58},
				},
			},
			{
				Code:       "screenshot.colorcard",
				Title:      "Editable Color Card Pin",
				TitleZH:    "可编辑颜色卡片贴图",
				Subtitle:   "Create and pin a live-editable HEX/RGB/HSL color swatch card on screen",
				SubtitleZH: "创建并置顶可实时编辑的 HEX/RGB/HSL 颜色参考卡片",
				Keywords:   []string{"colorcard", "swatch", "eyedropper", "颜色卡片", "色卡贴图"},
				Mode:       core.ModeWindow,
				SuperPanel: false,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "colorcard"},
				},
			},
		},
	}
}

// DynamicCandidates is unused for Screenshot & Pin Studio.
func (p *Provider) DynamicCandidates(string, core.Payload) []core.Candidate { return nil }

// ExecuteInstant handles immediate snip, repeat-last, delayed, active-window, whiteboard, super-snip, and pin actions.
func (p *Provider) ExecuteInstant(featureCode, _ string, payload core.Payload, hostCtx core.HostContext) bool {
	p.mu.Lock()
	snipH := p.snipHost
	pinH := p.pinHost
	p.mu.Unlock()

	hide := func() {
		if hostCtx.HideLauncher != nil {
			hostCtx.HideLauncher()
		}
	}

	switch featureCode {
	case "screenshot.snip":
		hide()
		if snipH != nil {
			snipH.StartSnip()
			return true
		}
	case "screenshot.repeat_last":
		hide()
		if snipH != nil {
			snipH.StartRepeatLast()
			return true
		}
	case "screenshot.snip_delay":
		hide()
		if snipH != nil {
			delay := 3
			if p.cfgStore != nil {
				if d := p.cfgStore.Get().Screenshot.DefaultDelaySec; d > 0 {
					delay = d
				}
			}
			snipH.StartDelayedSnip(delay)
			return true
		}
	case "screenshot.active_window":
		hide()
		if snipH != nil {
			snipH.StartActiveWindowSnip()
			return true
		}
	case "screenshot.super_snip":
		hide()
		if snipH != nil {
			snipH.StartSuperSnip()
			return true
		}
	case "screenshot.whiteboard":
		hide()
		if snipH != nil {
			snipH.StartWhiteboardSnip(false)
			return true
		}
	case "screenshot.transparent_whiteboard":
		hide()
		if snipH != nil {
			snipH.StartWhiteboardSnip(true)
			return true
		}
	case "screenshot.toggle_pins":
		hide()
		items := p.pins.Items("")
		anyVisible := false
		for _, it := range items {
			if it.Visible {
				anyVisible = true
				break
			}
		}
		p.pins.SetGroupVisible("", !anyVisible)
		return true
	case "screenshot.pin_clipboard":
		// 1. If F1 Snip Mask is currently open, F2 pins the active selection 1:1 in place!
		if snipH != nil && snipH.PinActiveSelection() {
			return true
		}
		hide()
		return p.pinPayloadOrLiveClipboard(payload, pinH)
	}
	return false
}

// PinFromCLI pins a file path, web image URL, hex color, or plain text directly from CLI flags.
func (p *Provider) PinFromCLI(arg string) bool {
	p.mu.Lock()
	pinH := p.pinHost
	p.mu.Unlock()
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return p.pinPayloadOrLiveClipboard(core.Payload{}, pinH)
	}
	if _, err := os.Stat(arg); err == nil {
		return p.pinPayloadOrLiveClipboard(core.InspectFiles([]string{arg}), pinH)
	}
	return p.pinPayloadOrLiveClipboard(core.InspectText(arg), pinH)
}

func (p *Provider) pinPayloadOrLiveClipboard(payload core.Payload, pinH PinWindowHost) bool {
	allWS := true
	thumbW, thumbH := 160, 100
	if p.cfgStore != nil {
		sc := p.cfgStore.Get().Screenshot
		allWS = sc.PinAllWorkspaces
		if sc.DefaultThumbW >= 48 {
			thumbW = sc.DefaultThumbW
		}
		if sc.DefaultThumbH >= 48 {
			thumbH = sc.DefaultThumbH
		}
	}
	spawn := func(it *screencap.PinItem) bool {
		if it == nil {
			return false
		}
		p.pins.Update(it.ID, func(item *screencap.PinItem) {
			item.AllWorkspaces = allWS
			item.ThumbnailW = thumbW
			item.ThumbnailH = thumbH
		})
		it = p.pins.Get(it.ID)
		if pinH != nil {
			pinH.OpenOrSyncPin(it)
		}
		return true
	}

	// 1. Local files in payload (image files open as image pins; other files render as File Cards)
	if len(payload.Files) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		var nonImage []string
		pinnedAny := false
		for _, f := range payload.Files {
			if img, err := screencap.LoadImageFromFile(ctx, f); err == nil && img != nil {
				if spawn(p.pins.AddImagePin(filepath.Base(f), img)) {
					pinnedAny = true
				}
			} else {
				nonImage = append(nonImage, f)
			}
		}
		if len(nonImage) > 0 {
			if spawn(p.pins.AddFilePin(nonImage, uikit.IsThemeDark())) {
				pinnedAny = true
			}
		}
		if pinnedAny {
			return true
		}
	}

	// 2. Image bytes already in payload
	if len(payload.ImagePNG) > 0 {
		if img, err := screencap.DecodeImageBytes(payload.ImagePNG); err == nil {
			return spawn(p.pins.AddImagePin(fmt.Sprintf("%dx%d", img.Bounds().Dx(), img.Bounds().Dy()), img))
		}
	}

	// 3. Wayland / X11 background clipboard read fallback (wl-paste / xclip when app has no focused surface)
	if rawPNG, err := screencap.ReadImageFromClipboard(nil); err == nil && len(rawPNG) > 0 {
		if img, err := screencap.DecodeImageBytes(rawPNG); err == nil {
			return spawn(p.pins.AddImagePin(fmt.Sprintf("%dx%d", img.Bounds().Dx(), img.Bounds().Dy()), img))
		}
	}

	// 4. Text, Web Image URL/data-URI/HTML <img>, or Hex Color in payload or live clipboard
	txt := strings.TrimSpace(payload.Text)
	if txt == "" {
		if liveTxt, err := screencap.ReadTextFromClipboard(nil); err == nil {
			txt = strings.TrimSpace(liveTxt)
		}
	}
	if txt != "" {
		if imgSrc := screencap.ExtractImageURLOrDataURI(txt); imgSrc != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			if img, err := screencap.FetchWebImage(ctx, imgSrc); err == nil && img != nil {
				return spawn(p.pins.AddImagePin(fmt.Sprintf("Web %dx%d", img.Bounds().Dx(), img.Bounds().Dy()), img))
			}
		}
		if strings.HasPrefix(txt, "#") && (len(txt) == 4 || len(txt) == 7) {
			return spawn(p.pins.AddColorCardPin(parseHexColor(txt)))
		}
		return spawn(p.pins.AddTextPin(txt, uikit.IsThemeDark()))
	}

	// 5. Fallback to most recent capture in history so F2 always pins something useful right after a capture
	if entries := p.history.List(); len(entries) > 0 {
		if img, err := p.history.LoadImage(entries[0]); err == nil && img != nil {
			return spawn(p.pins.AddImagePin(fmt.Sprintf("%dx%d", img.Bounds().Dx(), img.Bounds().Dy()), img))
		}
	}
	return false
}

// OpenSession opens the Screenshot & Pin Studio workbench session.
func (p *Provider) OpenSession(ctx core.SessionContext) core.ToolSession {
	return newScreenshotSession(p, ctx)
}

type screenshotSession struct {
	prov *Provider
	ctx  core.SessionContext

	doc     *screencap.Document
	pal     screencap.PaletteConfig
	confirm *uikit.ConfirmController

	revSig         *ui.Signal[uint64]
	toolSig        *ui.Signal[screencap.ToolKind]
	patternSig     *ui.Signal[screencap.StrokePattern]
	arrowStyleSig  *ui.Signal[screencap.ArrowStyle]
	arrowDirSig    *ui.Signal[screencap.ArrowDirection]
	brushShapeSig  *ui.Signal[screencap.BrushShape]
	filledSig      *ui.Signal[bool]
	penSlotSig     *ui.Signal[int]
	opacitySig     *ui.Signal[int]
	textInputSig   *ui.Signal[string]
	outlineWSig    *ui.Signal[int]
	delaySecSig    *ui.Signal[int]
	ratioSig       *ui.Signal[screencap.AspectRatio]
	unitSig        *ui.Signal[screencap.SizeUnit]
	roundCropSig   *ui.Signal[bool]
	cursorSig      *ui.Signal[bool]
	shadowSaveSig  *ui.Signal[bool]
	regionWSig     *ui.Signal[string]
	regionHSig     *ui.Signal[string]
	magnifierOnSig *ui.Signal[bool]
	hoverInfoSig   *ui.Signal[string]
	hoverHexSig    *ui.Signal[string]
	rightTabSig    *ui.Signal[string]
	groupNameSig   *ui.Signal[string]
	colorCardHex   *ui.Signal[string]
	extractOutSig  *ui.Signal[string]
	extCmdSig      *ui.Signal[string]
	palJSONSig     *ui.Signal[string]
	statusSig      *ui.Signal[string]
	capturingSig   *ui.Signal[bool]
	cropModeSig    *ui.Signal[bool]

	cropRect image.Rectangle
	hasCrop  bool

	bmpMu     sync.Mutex
	cachedImg *image.NRGBA
	cachedBmp *ui.Bitmap

	dragging   bool
	dragTool   screencap.ToolKind
	dragStart  screencap.PointF
	dragCurr   screencap.PointF
	dragPoints []screencap.PointF
	dragMoveID int
	dragLastPt screencap.PointF
	lastCanvas ui.Rect
	repaintFn  func()

	uiMu  sync.Mutex
	uiCtx *ui.Context
}

func newScreenshotSession(prov *Provider, ctx core.SessionContext) *screenshotSession {
	var initBase *image.NRGBA
	if len(ctx.Payload.ImagePNG) > 0 {
		if src, _, err := image.Decode(bytes.NewReader(ctx.Payload.ImagePNG)); err == nil {
			initBase = screencap.ToNRGBA(src)
		}
	}
	if initBase == nil {
		initBase = screencap.NewWhiteboard(960, 540, color.NRGBA{R: 30, G: 34, B: 46, A: 255})
	}

	extCmd := ""
	if prov.cfgStore != nil {
		extCmd = prov.cfgStore.Get().ScreenshotExtCmd
	}

	ss := &screenshotSession{
		prov:           prov,
		ctx:            ctx,
		doc:            screencap.NewDocument(initBase),
		pal:            screencap.DefaultPaletteConfig(),
		confirm:        uikit.NewConfirmController(),
		revSig:         ui.NewSignal[uint64](1),
		toolSig:        ui.NewSignal(screencap.ToolRect),
		patternSig:     ui.NewSignal(screencap.PatternSolid),
		arrowStyleSig:  ui.NewSignal(screencap.ArrowClassic),
		arrowDirSig:    ui.NewSignal(screencap.ArrowForward),
		brushShapeSig:  ui.NewSignal(screencap.BrushRect),
		filledSig:      ui.NewSignal(false),
		penSlotSig:     ui.NewSignal(1),
		opacitySig:     ui.NewSignal(100),
		textInputSig:   ui.NewSignal("Annotation"),
		outlineWSig:    ui.NewSignal(1),
		delaySecSig:    ui.NewSignal(0),
		ratioSig:       ui.NewSignal(screencap.RatioFree),
		unitSig:        ui.NewSignal(screencap.UnitPX),
		roundCropSig:   ui.NewSignal(false),
		cursorSig:      ui.NewSignal(true),
		shadowSaveSig:  ui.NewSignal(false),
		regionWSig:     ui.NewSignal("960"),
		regionHSig:     ui.NewSignal("540"),
		magnifierOnSig: ui.NewSignal(true),
		hoverInfoSig:   ui.NewSignal("0, 0"),
		hoverHexSig:    ui.NewSignal("#1E222E"),
		rightTabSig:    ui.NewSignal("pins"),
		groupNameSig:   ui.NewSignal(""),
		colorCardHex:   ui.NewSignal("#38BDF8"),
		extractOutSig:  ui.NewSignal(""),
		extCmdSig:      ui.NewSignal(extCmd),
		palJSONSig:     ui.NewSignal(""),
		statusSig:      ui.NewSignal(""),
		capturingSig:   ui.NewSignal(false),
		cropModeSig:    ui.NewSignal(false),
	}
	ss.rebuildBitmap()

	if ctx.FeatureCode == "screenshot.pin_clipboard" {
		if len(ctx.Payload.ImagePNG) > 0 {
			ss.pinCurrentCanvas()
		} else if strings.TrimSpace(ctx.Payload.Text) != "" {
			it := prov.pins.AddTextPin(ctx.Payload.Text, uikit.IsThemeDark())
			ss.openPinWindow(it)
		}
	} else if ctx.FeatureCode == "screenshot.colorcard" {
		c := parseHexColor(ss.colorCardHex.Peek())
		it := prov.pins.AddColorCardPin(c)
		ss.openPinWindow(it)
	}
	return ss
}

func (ss *screenshotSession) ManifestID() string  { return "screenshot" }
func (ss *screenshotSession) FeatureCode() string { return ss.ctx.FeatureCode }
func (ss *screenshotSession) Title() string {
	return i18n.T("截图与贴图工作台", "Screenshot & Pin Studio")
}
func (ss *screenshotSession) Icon() *ui.SVG                 { return uikit.IconCamera }
func (ss *screenshotSession) PreferredWidth() int           { return 1200 }
func (ss *screenshotSession) PreferredHeight() int          { return 750 }
func (ss *screenshotSession) HideDetachedSearchInput() bool { return true }
func (ss *screenshotSession) Close() {
	ss.bmpMu.Lock()
	ss.cachedImg = nil
	ss.cachedBmp = nil
	ss.bmpMu.Unlock()
	ss.doc = nil
}

func (ss *screenshotSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{
			ID:       "cap_full",
			Title:    i18n.T("全屏截屏", "Capture Full Screen"),
			Shortcut: "Ctrl+Shift+1",
			Run:      func() { ss.runCapture(screencap.ModeFullScreen) },
		},
		{
			ID:       "pin_canvas",
			Title:    i18n.T("贴图到屏幕", "Pin to Screen"),
			Shortcut: "Ctrl+P",
			Run:      ss.pinCurrentCanvas,
		},
		{
			ID:       "save_quick",
			Title:    i18n.T("快速保存", "Quick Save"),
			Shortcut: "Ctrl+S",
			Run:      ss.saveQuick,
		},
	}
}

func (ss *screenshotSession) rebuildBitmap() {
	rendered := ss.doc.Render()
	bmp := ui.NewBitmap(rendered)
	imgRef := rendered
	bmp.ReleasePixelsWith(func() (image.Image, error) { return imgRef, nil })
	ss.bmpMu.Lock()
	ss.cachedImg = rendered
	ss.cachedBmp = bmp
	ss.bmpMu.Unlock()
	ss.revSig.Set(ss.revSig.Peek() + 1)
}

func (ss *screenshotSession) notify(msg string) {
	ss.statusSig.Set(msg)
	if ss.ctx.Toast != nil {
		ss.ctx.Toast(msg)
	}
}

func (ss *screenshotSession) notifyErr(msg string) {
	ss.statusSig.Set(msg)
	ss.ctx.NotifyError(msg)
}

func (ss *screenshotSession) openPinWindow(it *screencap.PinItem) {
	if it == nil {
		return
	}
	ss.prov.mu.Lock()
	host := ss.prov.pinHost
	ss.prov.mu.Unlock()
	if host != nil {
		host.OpenOrSyncPin(it)
	}
}

func (ss *screenshotSession) runCapture(mode screencap.CaptureMode) {
	if ss.capturingSig.Peek() {
		return
	}
	bw, _ := strconv.Atoi(strings.TrimSpace(ss.regionWSig.Peek()))
	bh, _ := strconv.Atoi(strings.TrimSpace(ss.regionHSig.Peek()))
	if bw <= 0 {
		bw = 960
	}
	if bh <= 0 {
		bh = 540
	}
	opts := screencap.CaptureOptions{
		Mode:          mode,
		DelaySec:      ss.delaySecSig.Peek(),
		IncludeCursor: ss.cursorSig.Peek(),
		AspectRatio:   ss.ratioSig.Peek(),
		Unit:          ss.unitSig.Peek(),
		BoardWidth:    bw,
		BoardHeight:   bh,
		BoardColor:    color.NRGBA{R: 255, G: 255, B: 255, A: 255},
	}
	if ss.roundCropSig.Peek() {
		opts.CornerRadius = 18
	}
	if mode == screencap.ModeRegion {
		opts.Region = screencap.ConstrainRect(image.Rect(0, 0, bw, bh), opts.AspectRatio)
	}
	ss.prov.mu.Lock()
	ss.prov.lastOpt = opts
	ss.prov.mu.Unlock()

	ss.capturingSig.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(opts.DelaySec+12)*time.Second)
		defer cancel()
		res, err := screencap.Capture(ctx, opts)
		ss.dispatchUI(func() {
			ss.capturingSig.Set(false)
			if err != nil {
				ss.notifyErr(err.Error())
				return
			}
			ss.doc = screencap.NewDocument(res.Image)
			ss.regionWSig.Set(strconv.Itoa(res.Image.Bounds().Dx()))
			ss.regionHSig.Set(strconv.Itoa(res.Image.Bounds().Dy()))
			_, _ = ss.prov.history.Record(res.Image, res.Mode, res.Backend, nil)
			ss.rebuildBitmap()
			ss.notify(i18n.T(
				fmt.Sprintf("截屏完成 (%s)", screencap.FormatDimension(res.Image.Bounds().Dx(), res.Image.Bounds().Dy(), ss.unitSig.Peek(), 1.0)),
				fmt.Sprintf("Captured (%s)", screencap.FormatDimension(res.Image.Bounds().Dx(), res.Image.Bounds().Dy(), ss.unitSig.Peek(), 1.0)),
			))
		})
	}()
}

func (ss *screenshotSession) refreshKeepingAnnotations() {
	if ss.capturingSig.Peek() {
		return
	}
	ss.prov.mu.Lock()
	opts := ss.prov.lastOpt
	ss.prov.mu.Unlock()
	if opts.Mode == "" {
		opts.Mode = screencap.ModeFullScreen
	}
	ss.capturingSig.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		res, err := screencap.Capture(ctx, opts)
		ss.dispatchUI(func() {
			ss.capturingSig.Set(false)
			if err != nil {
				ss.notifyErr(err.Error())
				return
			}
			ss.doc.RefreshBaseImage(res.Image)
			ss.rebuildBitmap()
			ss.notify(i18n.T("已刷新底图并保留全部标注", "Refreshed screenshot while preserving annotations"))
		})
	}()
}

func (ss *screenshotSession) exportImage() *image.NRGBA {
	img := ss.doc.Render()
	if ss.shadowSaveSig.Peek() {
		img = screencap.ApplyBorderAndShadow(img, screencap.DefaultShadowExportStyle())
	} else if ss.roundCropSig.Peek() {
		img = screencap.ApplyRoundedCorners(img, 18)
	}
	return img
}

func (ss *screenshotSession) copyImageToClipboard() {
	img := ss.exportImage()
	data, err := screencap.EncodePNG(img)
	if err != nil {
		ss.notifyErr(err.Error())
		return
	}
	if err := screencap.WriteImageToClipboard(img, data, desktop.Clipboard.WriteImage); err != nil {
		ss.notifyErr(err.Error())
		return
	}
	ss.notify(i18n.T("已复制截图到剪贴板", "Copied screenshot to clipboard"))
}

func (ss *screenshotSession) saveQuick() {
	dir := ""
	if ss.prov.cfgStore != nil {
		dir = ss.prov.cfgStore.Get().ScreenshotSaveDir
	}
	outPath, err := screencap.SaveImage(ss.exportImage(), dir, "Capture_{date}_{time}_{w}x{h}", "png")
	if err != nil {
		ss.notifyErr(err.Error())
		return
	}
	ss.notify(i18n.T("已保存至 ", "Saved to ") + outPath)
}

func (ss *screenshotSession) copyAsFile() {
	tmpDir := filepath.Join(os.TempDir(), "myl4uncher-captures")
	outPath, err := screencap.SaveImage(ss.exportImage(), tmpDir, "Capture_{date}_{time}", "png")
	if err != nil {
		ss.notifyErr(err.Error())
		return
	}
	if err := screencap.WriteFileToClipboard(outPath, desktop.Clipboard.WriteFiles); err != nil {
		if ss.ctx.CopyText != nil {
			ss.ctx.CopyText(outPath)
		}
		ss.notify(i18n.T("已复制文件路径: ", "Copied file path: ") + outPath)
		return
	}
	ss.notify(i18n.T("已复制截图为文件", "Copied screenshot as file"))
}

func (ss *screenshotSession) pinCurrentCanvas() {
	img := ss.exportImage()
	it := ss.prov.pins.AddImagePin(
		fmt.Sprintf("%dx%d", img.Bounds().Dx(), img.Bounds().Dy()),
		img,
	)
	ss.openPinWindow(it)
	ss.rightTabSig.Set("pins")
	ss.revSig.Set(ss.revSig.Peek() + 1)
	ss.notify(i18n.T("已创建置顶贴图浮窗", "Pinned image to floating window"))
}

func (ss *screenshotSession) runOCR() {
	img := ss.doc.Render()
	ss.rightTabSig.Set("extract")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		res, err := screencap.ExtractText(ctx, img, "chi_sim+eng")
		ss.dispatchUI(func() {
			if err != nil {
				msg := err.Error()
				if res.Warning != "" {
					msg = res.Warning
				}
				ss.extractOutSig.Set(msg)
				ss.notifyErr(msg)
				return
			}
			ss.extractOutSig.Set(res.Text)
			ss.notify(i18n.T("文字识别完成", "Text extraction complete"))
		})
	}()
}

func (ss *screenshotSession) runQRDecode() {
	img := ss.doc.Render()
	ss.rightTabSig.Set("extract")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		res, err := screencap.DecodeBarcode(ctx, img)
		ss.dispatchUI(func() {
			if err != nil {
				msg := err.Error()
				if res.Warning != "" {
					msg = res.Warning
				}
				ss.extractOutSig.Set(msg)
				ss.notifyErr(msg)
				return
			}
			ss.extractOutSig.Set(res.Text)
			ss.notify(i18n.T("二维码/条形码识别成功", "QR / Barcode decoded"))
		})
	}()
}

func (ss *screenshotSession) sendExternal() {
	tpl := strings.TrimSpace(ss.extCmdSig.Peek())
	if tpl == "" {
		ss.notifyErr(i18n.T("请先填写外部程序命令模板（如 gimp {file}）", "Enter an external app command template first (e.g. gimp {file})"))
		return
	}
	if ss.prov.cfgStore != nil {
		_ = ss.prov.cfgStore.Update(func(c *store.Config) { c.ScreenshotExtCmd = tpl })
	}
	tmpDir := filepath.Join(os.TempDir(), "myl4uncher-captures")
	outPath, err := screencap.SaveImage(ss.exportImage(), tmpDir, "Send_{date}_{time}", "png")
	if err != nil {
		ss.notifyErr(err.Error())
		return
	}
	if err := screencap.SendToExternalApp(context.Background(), outPath, tpl); err != nil {
		ss.notifyErr(err.Error())
		return
	}
	ss.notify(i18n.T("已发送到外部程序", "Dispatched screenshot to external app"))
}

func (ss *screenshotSession) dispatchUI(fn func()) {
	ss.uiMu.Lock()
	uc := ss.uiCtx
	ss.uiMu.Unlock()
	if uc != nil {
		uc.Post(fn)
		return
	}
	fn()
}

func (ss *screenshotSession) screenToImage(pt ui.Point) screencap.PointF {
	ss.bmpMu.Lock()
	img := ss.cachedImg
	ss.bmpMu.Unlock()
	if img == nil || ss.lastCanvas.W <= 0 || ss.lastCanvas.H <= 0 {
		return screencap.PointF{}
	}
	iw := float64(img.Bounds().Dx())
	ih := float64(img.Bounds().Dy())
	scale := min(float64(ss.lastCanvas.W)/iw, float64(ss.lastCanvas.H)/ih)
	if scale <= 0 {
		scale = 1
	}
	drawW := iw * scale
	drawH := ih * scale
	ox := (float64(ss.lastCanvas.W) - drawW) * 0.5
	oy := (float64(ss.lastCanvas.H) - drawH) * 0.5
	return screencap.PointF{
		X: (float64(pt.X) - ox) / scale,
		Y: (float64(pt.Y) - oy) / scale,
	}
}

func (ss *screenshotSession) imageToScreen(pt screencap.PointF, r ui.Rect) ui.Point {
	ss.bmpMu.Lock()
	img := ss.cachedImg
	ss.bmpMu.Unlock()
	if img == nil || r.W <= 0 || r.H <= 0 {
		return ui.Point{X: r.X, Y: r.Y}
	}
	iw := float64(img.Bounds().Dx())
	ih := float64(img.Bounds().Dy())
	scale := min(float64(r.W)/iw, float64(r.H)/ih)
	if scale <= 0 {
		scale = 1
	}
	drawW := iw * scale
	drawH := ih * scale
	ox := float64(r.X) + (float64(r.W)-drawW)*0.5
	oy := float64(r.Y) + (float64(r.H)-drawH)*0.5
	return ui.Point{
		X: float32(ox + pt.X*scale),
		Y: float32(oy + pt.Y*scale),
	}
}

func (ss *screenshotSession) applyCrop() {
	if !ss.hasCrop || ss.cropRect.Empty() {
		ss.notifyErr(i18n.T("请先在画布上拖拽框选裁切区域", "Drag a crop box on the canvas first"))
		return
	}
	prevBase := ss.doc.Base
	cropped := screencap.Crop(ss.doc.Render(), ss.cropRect)
	if ss.roundCropSig.Peek() {
		cropped = screencap.ApplyRoundedCorners(cropped, 16)
	}
	ss.doc = screencap.NewDocument(cropped)
	ss.hasCrop = false
	ss.cropRect = image.Rectangle{}
	ss.cropModeSig.Set(false)
	ss.regionWSig.Set(strconv.Itoa(cropped.Bounds().Dx()))
	ss.regionHSig.Set(strconv.Itoa(cropped.Bounds().Dy()))
	ss.rebuildBitmap()
	ss.ctx.NotifyUndo(i18n.T("已应用裁切", "Applied crop"), i18n.T("撤销", "Undo"), func() {
		if prevBase != nil {
			ss.doc = screencap.NewDocument(prevBase)
			ss.rebuildBitmap()
		}
	})
}

func (ss *screenshotSession) handleCanvasPointer(ev ui.PointerEvent) {
	imgPt := ss.screenToImage(ui.Point{X: ev.X, Y: ev.Y})
	if ss.magnifierOnSig.Peek() && !ss.dragging {
		ss.bmpMu.Lock()
		img := ss.cachedImg
		ss.bmpMu.Unlock()
		sample := screencap.SamplePixel(img, int(imgPt.X), int(imgPt.Y))
		if sample.Valid {
			ss.hoverInfoSig.Set(fmt.Sprintf("%d, %d · %s", sample.X, sample.Y, sample.RGB))
			ss.hoverHexSig.Set(sample.Hex)
		}
	}

	tool := ss.toolSig.Peek()
	cropMode := ss.cropModeSig.Peek()
	switch ev.Kind {
	case ui.PointerPress:
		if ev.Button != 0 {
			return
		}
		if cropMode {
			ss.dragging = true
			ss.dragStart = imgPt
			ss.dragCurr = imgPt
			ss.hasCrop = false
			ss.revSig.Set(ss.revSig.Peek() + 1)
			return
		}
		if tool == screencap.ToolSelect {
			hit := ss.doc.HitTest(imgPt.X, imgPt.Y)
			ss.doc.SelectedID = hit
			if hit != 0 {
				ss.dragging = true
				ss.dragMoveID = hit
				ss.dragLastPt = imgPt
			}
			ss.revSig.Set(ss.revSig.Peek() + 1)
			return
		}
		if tool == screencap.ToolNumber {
			ss.doc.Add(screencap.Annotation{
				Tool:      screencap.ToolNumber,
				X:         imgPt.X,
				Y:         imgPt.Y,
				Color:     screencap.FromNRGBA(ss.pal.ColorForTool(tool)),
				FontScale: max(1, ss.penSlotSig.Peek()+1),
			})
			ss.rebuildBitmap()
			return
		}
		if tool == screencap.ToolText {
			ss.doc.Add(screencap.Annotation{
				Tool:         screencap.ToolText,
				X:            imgPt.X,
				Y:            imgPt.Y,
				Text:         ss.textInputSig.Peek(),
				Color:        screencap.FromNRGBA(ss.pal.ColorForTool(tool)),
				Filled:       ss.filledSig.Peek(),
				FillColor:    screencap.RGBAJSON{R: 18, G: 20, B: 28, A: 215},
				OutlineColor: screencap.RGBAJSON{R: 0, G: 0, B: 0, A: 255},
				OutlineWidth: float64(ss.outlineWSig.Peek()),
				FontScale:    max(1, ss.penSlotSig.Peek()+1),
			})
			ss.rebuildBitmap()
			return
		}
		ss.dragging = true
		ss.dragTool = tool
		ss.dragStart = imgPt
		ss.dragCurr = imgPt
		ss.dragPoints = []screencap.PointF{imgPt}
	case ui.PointerMove:
		if !ss.dragging {
			return
		}
		if ss.dragMoveID != 0 {
			dx := imgPt.X - ss.dragLastPt.X
			dy := imgPt.Y - ss.dragLastPt.Y
			if dx != 0 || dy != 0 {
				ss.doc.MoveBy(ss.dragMoveID, dx, dy)
				ss.dragLastPt = imgPt
				ss.rebuildBitmap()
			}
			return
		}
		ss.dragCurr = imgPt
		if cropMode {
			r := image.Rect(int(ss.dragStart.X), int(ss.dragStart.Y), int(ss.dragCurr.X), int(ss.dragCurr.Y)).Canon()
			r = screencap.ConstrainRect(r, ss.ratioSig.Peek())
			ss.cropRect = r
			ss.hasCrop = r.Dx() >= 8 && r.Dy() >= 8
			if ss.hasCrop {
				ss.regionWSig.Set(strconv.Itoa(r.Dx()))
				ss.regionHSig.Set(strconv.Itoa(r.Dy()))
			}
			ss.revSig.Set(ss.revSig.Peek() + 1)
			return
		}
		if ss.dragTool == screencap.ToolPencil || ss.dragTool == screencap.ToolPolyline {
			ss.dragPoints = append(ss.dragPoints, imgPt)
		}
		if ss.repaintFn != nil {
			ss.repaintFn()
		}
	case ui.PointerCancel:
		ss.dragging = false
		ss.dragMoveID = 0
		ss.dragPoints = nil
		ss.revSig.Set(ss.revSig.Peek() + 1)
	case ui.PointerRelease:
		if !ss.dragging {
			return
		}
		if cropMode {
			ss.dragging = false
			ss.revSig.Set(ss.revSig.Peek() + 1)
			return
		}
		if ss.dragMoveID != 0 {
			ss.dragging = false
			ss.dragMoveID = 0
			return
		}
		ss.dragging = false
		ss.commitDraggedAnnotation()
	}
}

func (ss *screenshotSession) commitDraggedAnnotation() {
	t := ss.dragTool
	ann := screencap.Annotation{
		Tool:           t,
		X:              ss.dragStart.X,
		Y:              ss.dragStart.Y,
		W:              ss.dragCurr.X - ss.dragStart.X,
		H:              ss.dragCurr.Y - ss.dragStart.Y,
		Color:          screencap.FromNRGBA(ss.pal.ColorForTool(t)),
		StrokeWidth:    ss.pal.ActivePenSize(),
		CornerRadius:   14,
		Pattern:        ss.patternSig.Peek(),
		ArrowStyle:     ss.arrowStyleSig.Peek(),
		ArrowDirection: ss.arrowDirSig.Peek(),
		BrushShape:     ss.brushShapeSig.Peek(),
		Filled:         ss.filledSig.Peek(),
		MosaicSize:     10,
		BlurRadius:     6,
		MagnifyZoom:    2.5,
	}
	if t == screencap.ToolLine || t == screencap.ToolArrow {
		ann.Points = []screencap.PointF{ss.dragStart, ss.dragCurr}
	} else if t == screencap.ToolPencil || t == screencap.ToolPolyline {
		ann.Points = append([]screencap.PointF(nil), ss.dragPoints...)
	}
	ss.dragPoints = nil
	ss.doc.Add(ann)
	ss.rebuildBitmap()
}

// Render builds the full Screenshot & Pin Studio workbench UI.
func (ss *screenshotSession) Render() {
	ss.uiMu.Lock()
	ss.uiCtx = ui.Current()
	ss.uiMu.Unlock()

	ui.Dynamic(func() {
		_ = i18n.LangSignal.Get()
		_ = ss.revSig.Get()
		activeTool := ss.toolSig.Get()
		activePat := ss.patternSig.Get()
		activeArrowStyle := ss.arrowStyleSig.Get()
		activeArrowDir := ss.arrowDirSig.Get()
		activeBrush := ss.brushShapeSig.Get()
		filled := ss.filledSig.Get()
		penSlot := ss.penSlotSig.Get()
		opacity := ss.opacitySig.Get()
		delay := ss.delaySecSig.Get()
		ratio := ss.ratioSig.Get()
		unit := ss.unitSig.Get()
		roundCrop := ss.roundCropSig.Get()
		incCursor := ss.cursorSig.Get()
		shadowSave := ss.shadowSaveSig.Get()
		magOn := ss.magnifierOnSig.Get()
		rightTab := ss.rightTabSig.Get()
		capturing := ss.capturingSig.Get()
		cropMode := ss.cropModeSig.Get()

		ui.Column().
			Focusable().
			OnKey(func(ev ui.KeyEvent) bool {
				modPrimary := ev.Mods&ui.Ctrl != 0 || ev.Mods&ui.Cmd != 0
				if modPrimary {
					switch ev.Key {
					case ui.KeyZ:
						if ev.Mods&ui.Shift != 0 {
							if ss.doc.Redo() {
								ss.rebuildBitmap()
							}
						} else if ss.doc.Undo() {
							ss.rebuildBitmap()
						}
						return true
					case ui.KeyY:
						if ss.doc.Redo() {
							ss.rebuildBitmap()
						}
						return true
					case ui.KeyC:
						ss.copyImageToClipboard()
						return true
					case ui.KeyS:
						ss.saveQuick()
						return true
					case ui.KeyT:
						ss.pinCurrentCanvas()
						return true
					}
				}
				switch ev.Key {
				case ui.KeyDelete, ui.KeyBackspace:
					if ss.doc.SelectedID != 0 && ss.doc.Delete(ss.doc.SelectedID) {
						ss.rebuildBitmap()
						return true
					}
				case ui.KeyEnter:
					if ss.cropModeSig.Peek() && ss.hasCrop {
						ss.applyCrop()
						return true
					}
				case ui.KeyEscape:
					if ss.dragging || ss.cropModeSig.Peek() || ss.doc.SelectedID != 0 {
						ss.dragging = false
						ss.hasCrop = false
						ss.cropModeSig.Set(false)
						ss.doc.SelectedID = 0
						ss.revSig.Set(ss.revSig.Peek() + 1)
						return true
					}
				}
				return false
			}).
			Style(uikit.PageFill, s.Padding(8), s.Gap(6), s.Background(s.Palette.Background)).Children(func() {
			// 1. Top Capture & Export Action Bar
			ui.Row().Style(
				s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(8, 10), s.Gap(6), s.Align(s.Center), s.Wrap(true),
				s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(0),
			).Children(func() {
				capBtn := func(label string, mode screencap.CaptureMode, primary bool) {
					if capturing && primary {
						uikit.LoadingButtonSM(i18n.T("截屏中…", "Capturing…"))
						return
					}
					v := button.VariantSecondary
					if primary {
						v = button.VariantPrimary
					}
					uikit.Button(button.Options{
						Label:          label,
						Variant:        v,
						Size:           button.SizeSM,
						Disabled:       capturing,
						DisabledReason: i18n.T("正在执行截屏", "Capture in progress"),
						OnClick:        func() { ss.runCapture(mode) },
					})
				}
				uikit.PrimaryButtonSM(i18n.T("屏幕框选截屏 (F1)", "Screen Snip (F1)"), func() {
					ss.prov.mu.Lock()
					h := ss.prov.snipHost
					ss.prov.mu.Unlock()
					if h != nil {
						h.StartSnip()
					} else {
						ss.runCapture(screencap.ModeFullScreen)
					}
				})
				capBtn(i18n.T("全屏底图", "Full Screen"), screencap.ModeFullScreen, false)
				capBtn(i18n.T("活动窗口", "Active Window"), screencap.ModeActiveWindow, false)
				capBtn(i18n.T("区域截屏", "Region"), screencap.ModeRegion, false)
				capBtn(i18n.T("白板", "Whiteboard"), screencap.ModeWhiteboard, false)
				capBtn(i18n.T("透明白板", "Alpha Board"), screencap.ModeTransparentWhiteboard, false)
				uikit.SecondaryButtonSM(i18n.T("刷新底图", "Refresh"), ss.refreshKeepingAnnotations)

				ui.Box().Style(s.Grow(1))

				uikit.PrimaryButtonSM(i18n.T("置顶贴图", "Pin"), ss.pinCurrentCanvas)
				uikit.SecondaryButtonSM(i18n.T("复制图片", "Copy"), ss.copyImageToClipboard)
				uikit.SecondaryButtonSM(i18n.T("复制文件", "Copy File"), ss.copyAsFile)
				uikit.SecondaryButtonSM(i18n.T("快速保存", "Save"), ss.saveQuick)
				uikit.ChipButton("OCR", i18n.T("识别截图中的文字", "Extract text"), false, ss.runOCR)
				uikit.ChipButton("QR", i18n.T("识别二维码或条形码", "Decode QR/Barcode"), false, ss.runQRDecode)
			})

			// 2. Capture Options Strip (Delay, Ratio, Size WxH, Unit px/dip, Rounded, Cursor, Shadow)
			ui.Row().Style(
				s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(6, 10), s.Gap(6), s.Align(s.Center), s.Wrap(true),
				s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(0),
			).Children(func() {
				ui.Text(i18n.T("延时:", "Delay:")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				for _, d := range []int{0, 3, 5} {
					sec := d
					uikit.ChipButton(fmt.Sprintf("%ds", sec), "", delay == sec, func() { ss.delaySecSig.Set(sec) })
				}

				ui.Text(i18n.T("比例:", "Ratio:")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				for _, ar := range []screencap.AspectRatio{screencap.RatioFree, screencap.Ratio1x1, screencap.Ratio4x3, screencap.Ratio16x9} {
					r := ar
					uikit.ChipButton(string(r), "", ratio == r, func() { ss.ratioSig.Set(r) })
				}

				ui.TextInput(ss.regionWSig).Placeholder("W").Style(s.Width(58), s.Height(26), uikit.SquareInput)
				ui.Text("×").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.TextInput(ss.regionHSig).Placeholder("H").Style(s.Width(58), s.Height(26), uikit.SquareInput)

				uikit.ChipButton(string(unit), i18n.T("切换尺寸单位 px/dip", "Toggle px/dip unit"), false, func() {
					if unit == screencap.UnitPX {
						ss.unitSig.Set(screencap.UnitDIP)
					} else {
						ss.unitSig.Set(screencap.UnitPX)
					}
				})

				uikit.ChipButton(i18n.T("圆角", "Round"), "", roundCrop, func() { ss.roundCropSig.Set(!roundCrop) })
				uikit.ChipButton(i18n.T("光标", "Cursor"), "", incCursor, func() { ss.cursorSig.Set(!incCursor) })
				uikit.ChipButton(i18n.T("阴影边框", "Shadow"), "", shadowSave, func() { ss.shadowSaveSig.Set(!shadowSave) })
				uikit.ChipButton(i18n.T("取色放大镜", "Loupe"), "", magOn, func() { ss.magnifierOnSig.Set(!magOn) })
				uikit.ChipButton(i18n.T("框选裁切", "Crop"), "", cropMode, func() {
					next := !cropMode
					ss.cropModeSig.Set(next)
					if !next {
						ss.hasCrop = false
					}
				})
				if cropMode && ss.hasCrop {
					uikit.PrimaryButtonSM(i18n.T("应用裁切", "Apply Crop"), ss.applyCrop)
				}
			})

			// 3. Main 2-Column Workspace: Left Canvas + Annotation Toolbar, Right Inspector
			ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(8)).Children(func() {
				// Left Column: Annotation Tools + Interactive Canvas
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Gap(6)).Children(func() {
					// 15-Tool Pro Annotation Ribbon
					ui.Row().Style(
						s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(6, 8), s.Gap(4), s.Align(s.Center), s.Wrap(true),
						s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(0),
					).Children(func() {
						tools := []struct {
							k  screencap.ToolKind
							zh string
							en string
						}{
							{screencap.ToolSelect, "选", "Sel"},
							{screencap.ToolRect, "矩", "Rect"},
							{screencap.ToolRoundRect, "圆矩", "Rnd"},
							{screencap.ToolEllipse, "圆", "Oval"},
							{screencap.ToolLine, "线", "Line"},
							{screencap.ToolPolyline, "折线", "Poly"},
							{screencap.ToolArrow, "箭头", "Arr"},
							{screencap.ToolPencil, "画笔", "Pen"},
							{screencap.ToolMarker, "记号", "Mrk"},
							{screencap.ToolMosaic, "马赛克", "Mos"},
							{screencap.ToolBlur, "模糊", "Blur"},
							{screencap.ToolNumber, "序号", "123"},
							{screencap.ToolMagnify, "放大", "Zoom"},
							{screencap.ToolText, "文字", "Txt"},
							{screencap.ToolEraser, "擦除", "Ers"},
						}
						for _, t := range tools {
							tk := t.k
							uikit.ChipButton(i18n.T(t.zh, t.en), "", activeTool == tk, func() { ss.toolSig.Set(tk) })
						}
					})

					// Secondary Property Bar (Pen 1-5, Pattern, Arrow, Shape, Swatches, Opacity, Rotate, Undo/Redo/Clear)
					ui.Row().Style(
						s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(6, 8), s.Gap(4), s.Align(s.Center), s.Wrap(true),
						s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(0),
					).Children(func() {
						for i := 0; i < 5; i++ {
							idx := i
							uikit.ChipButton(fmt.Sprintf("P%d", idx+1), "", penSlot == idx, func() {
								ss.pal.ActiveSlot = idx
								ss.penSlotSig.Set(idx)
							})
						}

						patLabel := map[screencap.StrokePattern]string{
							screencap.PatternSolid:  i18n.T("实线", "Solid"),
							screencap.PatternDashed: i18n.T("虚线", "Dash"),
							screencap.PatternDotted: i18n.T("点线", "Dot"),
						}[activePat]
						uikit.ChipButton(patLabel, "", activePat != screencap.PatternSolid, func() {
							switch activePat {
							case screencap.PatternSolid:
								ss.patternSig.Set(screencap.PatternDashed)
							case screencap.PatternDashed:
								ss.patternSig.Set(screencap.PatternDotted)
							default:
								ss.patternSig.Set(screencap.PatternSolid)
							}
						})

						if activeTool == screencap.ToolArrow {
							uikit.ChipButton(string(activeArrowStyle), "", false, func() {
								switch activeArrowStyle {
								case screencap.ArrowClassic:
									ss.arrowStyleSig.Set(screencap.ArrowOpen)
								case screencap.ArrowOpen:
									ss.arrowStyleSig.Set(screencap.ArrowDiamond)
								case screencap.ArrowDiamond:
									ss.arrowStyleSig.Set(screencap.ArrowBlock)
								default:
									ss.arrowStyleSig.Set(screencap.ArrowClassic)
								}
							})
							uikit.ChipButton(string(activeArrowDir), "", activeArrowDir != screencap.ArrowForward, func() {
								switch activeArrowDir {
								case screencap.ArrowForward:
									ss.arrowDirSig.Set(screencap.ArrowBidirectional)
								case screencap.ArrowBidirectional:
									ss.arrowDirSig.Set(screencap.ArrowReverse)
								default:
									ss.arrowDirSig.Set(screencap.ArrowForward)
								}
							})
						}

						if activeTool == screencap.ToolMarker || activeTool == screencap.ToolMosaic || activeTool == screencap.ToolBlur || activeTool == screencap.ToolMagnify || activeTool == screencap.ToolEraser {
							uikit.ChipButton(string(activeBrush), "", activeBrush == screencap.BrushEllipse, func() {
								if activeBrush == screencap.BrushRect {
									ss.brushShapeSig.Set(screencap.BrushEllipse)
								} else {
									ss.brushShapeSig.Set(screencap.BrushRect)
								}
							})
						}

						if activeTool == screencap.ToolText {
							ui.TextInput(ss.textInputSig).Placeholder(i18n.T("标注文本", "Label")).Style(s.Width(110), s.Height(26), uikit.SquareInput)
						}

						uikit.ChipButton(i18n.T("填充", "Fill"), "", filled, func() { ss.filledSig.Set(!filled) })

						for _, sw := range ss.pal.Swatches {
							c := sw.ToNRGBA()
							ui.Box().Style(
								s.Width(18), s.Height(18), s.Radius(0),
								s.Background(s.RGB(c.R, c.G, c.B)),
								s.BorderWidth(1), s.BorderColor(s.Palette.Border),
							).OnClick(func() {
								ss.pal.SetToolColor(activeTool, c)
								if ss.doc.Selected() != nil {
									sel := *ss.doc.Selected()
									sel.Color = screencap.FromNRGBA(ss.pal.ColorForTool(sel.Tool))
									ss.doc.Update(sel)
									ss.rebuildBitmap()
								} else {
									ss.revSig.Set(ss.revSig.Peek() + 1)
								}
							})
						}

						uikit.ChipButton(fmt.Sprintf("%d%%", opacity), "", opacity < 100, func() {
							next := opacity - 20
							if next < 20 {
								next = 100
							}
							ss.pal.OpacityPct = next
							ss.opacitySig.Set(next)
						})

						ui.Box().Style(s.Grow(1))

						if ss.doc.SelectedID != 0 {
							uikit.ChipButton("↻15°", "", false, func() {
								if ss.doc.RotateBy(ss.doc.SelectedID, 15) {
									ss.rebuildBitmap()
								}
							})
							uikit.ChipButton(i18n.T("删选中", "Del"), "", false, func() {
								if ss.doc.Delete(ss.doc.SelectedID) {
									ss.rebuildBitmap()
								}
							})
						}

						uikit.Button(button.Options{
							Label:          i18n.T("撤销", "Undo"),
							Variant:        button.VariantGhost,
							Size:           button.SizeSM,
							Disabled:       !ss.doc.CanUndo(),
							DisabledReason: i18n.T("暂无可撤销操作", "Nothing to undo"),
							OnClick: func() {
								if ss.doc.Undo() {
									ss.rebuildBitmap()
								}
							},
						})
						uikit.Button(button.Options{
							Label:          i18n.T("重做", "Redo"),
							Variant:        button.VariantGhost,
							Size:           button.SizeSM,
							Disabled:       !ss.doc.CanRedo(),
							DisabledReason: i18n.T("暂无可重做操作", "Nothing to redo"),
							OnClick: func() {
								if ss.doc.Redo() {
									ss.rebuildBitmap()
								}
							},
						})
						uikit.Button(button.Options{
							Label:          i18n.T("清空", "Clear"),
							Variant:        button.VariantDanger,
							Size:           button.SizeSM,
							Disabled:       len(ss.doc.Annotations) == 0,
							DisabledReason: i18n.T("当前画布无标注", "No annotations to clear"),
							OnClick: func() {
								ss.confirm.Ask(uikit.ConfirmRequest{
									Title:        i18n.T("清空全部标注？", "Clear all annotations?"),
									Message:      i18n.T("将移除当前画布上的全部标注图层（可通过撤销恢复）。", "This removes all annotation layers from the current canvas (recoverable via Undo)."),
									ConfirmLabel: i18n.T("清空", "Clear"),
									CancelLabel:  i18n.T("取消", "Cancel"),
									Severity:     dialog.SeverityDanger,
									OnConfirm: func() {
										ss.doc.Clear()
										ss.rebuildBitmap()
										ss.ctx.NotifyUndo(i18n.T("已清空画布标注", "Cleared all annotations"), i18n.T("撤销", "Undo"), func() {
											if ss.doc.Undo() {
												ss.rebuildBitmap()
											}
										})
									},
								})
							},
						})
					})

					// Interactive Annotation Canvas
					var studioCanvasEl ui.Element
					studioCanvasEl = ui.Box().
						Label("Screenshot Annotation Canvas").
						OnPointer(ss.handleCanvasPointer).
						Draw(func(p *ui.Painter, r ui.Rect) {
							ss.lastCanvas = r
							p.Fill(r, s.Palette.Background, 0)
							ss.bmpMu.Lock()
							bmp := ss.cachedBmp
							ss.bmpMu.Unlock()
							if bmp != nil {
								p.Image(bmp, r, ui.Contain)
							}
							drawBox := func(a, b screencap.PointF, col s.Color, handles bool) {
								p1 := ss.imageToScreen(a, r)
								p2 := ss.imageToScreen(b, r)
								x0, x1 := min(p1.X, p2.X), max(p1.X, p2.X)
								y0, y1 := min(p1.Y, p2.Y), max(p1.Y, p2.Y)
								w, h := x1-x0, y1-y0
								if w < 2 || h < 2 {
									return
								}
								p.Fill(ui.Rect{X: x0, Y: y0, W: w, H: 2}, col, 0)
								p.Fill(ui.Rect{X: x0, Y: y1 - 2, W: w, H: 2}, col, 0)
								p.Fill(ui.Rect{X: x0, Y: y0, W: 2, H: h}, col, 0)
								p.Fill(ui.Rect{X: x1 - 2, Y: y0, W: 2, H: h}, col, 0)
								if handles {
									for _, pt := range [][2]float32{{x0, y0}, {x1, y0}, {x0, y1}, {x1, y1}} {
										p.Fill(ui.Rect{X: pt[0] - 3, Y: pt[1] - 3, W: 6, H: 6}, col, 0)
									}
								}
							}
							if ss.hasCrop && ss.cropModeSig.Peek() {
								drawBox(
									screencap.PointF{X: float64(ss.cropRect.Min.X), Y: float64(ss.cropRect.Min.Y)},
									screencap.PointF{X: float64(ss.cropRect.Max.X), Y: float64(ss.cropRect.Max.Y)},
									s.Palette.Accent, true,
								)
							} else if ss.dragging && ss.dragMoveID == 0 {
								drawBox(ss.dragStart, ss.dragCurr, s.Palette.Accent, false)
							}
							if sel := ss.doc.Selected(); sel != nil {
								drawBox(
									screencap.PointF{X: sel.X, Y: sel.Y},
									screencap.PointF{X: sel.X + sel.W, Y: sel.Y + sel.H},
									s.Palette.Accent, true,
								)
							}
						}).
						Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(320), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(0))
					ss.repaintFn = func() { studioCanvasEl.Repaint() }

					// Bottom Color Picker & Status HUD
					ui.Row().Style(
						s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(6, 10), s.Gap(8), s.Align(s.Center),
						s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(0),
					).Children(func() {
						hex := ss.hoverHexSig.Get()
						info := ss.hoverInfoSig.Get()
						hc := parseHexColor(hex)
						ui.Box().Style(s.Width(14), s.Height(14), s.Radius(0), s.Background(s.RGB(hc.R, hc.G, hc.B)), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
						ui.Text(hex+" · "+info).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						uikit.ChipButton(i18n.T("复制色值", "Copy Color"), "", false, func() {
							if ss.ctx.CopyText != nil {
								ss.ctx.CopyText(hex)
							}
							ss.notify(i18n.T("已复制颜色 ", "Copied color ") + hex)
						})
						ui.Box().Style(s.Grow(1))
						ui.Text(fmt.Sprintf("%s: %d", i18n.T("标注数", "Items"), len(ss.doc.Annotations))).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						if st := ss.statusSig.Get(); st != "" {
							uikit.StatusBadge(st, components.ToneAccent)
						}
					})
				})

				// Right Column: Pin Manager / History Replay / OCR & External
				ui.Column().Style(
					s.Width(320), s.NoShrink(true), s.Height(s.Fill), s.Padding(8), s.Gap(8),
					s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(0),
				).Children(func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4)).Children(func() {
						uikit.ChipButton(i18n.T("贴图管理", "Pins"), "", rightTab == "pins", func() { ss.rightTabSig.Set("pins") })
						uikit.ChipButton(i18n.T("历史重放", "History"), "", rightTab == "history", func() { ss.rightTabSig.Set("history") })
						uikit.ChipButton(i18n.T("识别与发送", "OCR / Ext"), "", rightTab == "extract", func() { ss.rightTabSig.Set("extract") })
					})

					switch rightTab {
					case "history":
						ss.renderHistoryPane()
					case "extract":
						ss.renderExtractPane()
					default:
						ss.renderPinsPane()
					}
				})
			})
		})
	})

	ss.confirm.Mount()
}

func (ss *screenshotSession) renderPinsPane() {
	groups, activeGroup := ss.prov.pins.Groups()
	soloID := ss.prov.pins.SoloID()
	selectedPins := ss.prov.pins.SelectedItems()

	ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
		for _, g := range groups {
			grp := g
			uikit.ChipButton(grp, "", grp == activeGroup, func() {
				ss.prov.pins.SetActiveGroup(grp)
				ss.revSig.Set(ss.revSig.Peek() + 1)
			})
		}
	})

	ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Align(s.Center)).Children(func() {
		ui.TextInput(ss.groupNameSig).Placeholder(i18n.T("新建或重命名分组", "New / rename group")).Style(s.Grow(1), s.Height(26), uikit.SquareInput)
		uikit.SecondaryButtonSM(i18n.T("建组", "Add"), func() {
			if ss.prov.pins.CreateGroup(ss.groupNameSig.Peek()) {
				ss.groupNameSig.Set("")
				ss.revSig.Set(ss.revSig.Peek() + 1)
			}
		})
		if activeGroup != "Default" {
			uikit.ChipButton(i18n.T("改名", "Ren"), "", false, func() {
				if ss.prov.pins.RenameGroup(activeGroup, ss.groupNameSig.Peek()) {
					ss.groupNameSig.Set("")
					ss.revSig.Set(ss.revSig.Peek() + 1)
				}
			})
			uikit.DangerButtonSM(i18n.T("删组", "Del"), func() {
				if ss.prov.pins.DeleteGroup(activeGroup, false) {
					ss.revSig.Set(ss.revSig.Peek() + 1)
				}
			})
		}
	})

	ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Align(s.Center)).Children(func() {
		ui.TextInput(ss.colorCardHex).Placeholder("#38BDF8").Style(s.Grow(1), s.Height(26), uikit.SquareInput)
		uikit.SecondaryButtonSM(i18n.T("贴色卡", "Color Card"), func() {
			c := parseHexColor(ss.colorCardHex.Peek())
			it := ss.prov.pins.AddColorCardPin(c)
			ss.openPinWindow(it)
			ss.revSig.Set(ss.revSig.Peek() + 1)
		})
	})

	ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
		uikit.ChipButton(i18n.T("显示本组", "Show Grp"), "", false, func() {
			ss.prov.pins.SetGroupVisible(activeGroup, true)
			ss.revSig.Set(ss.revSig.Peek() + 1)
		})
		uikit.ChipButton(i18n.T("隐藏本组", "Hide Grp"), "", false, func() {
			ss.prov.pins.SetGroupVisible(activeGroup, false)
			ss.revSig.Set(ss.revSig.Peek() + 1)
		})
		uikit.ChipButton(i18n.T("全选", "Sel All"), "", false, func() {
			ss.prov.pins.SelectAll(activeGroup, true)
			ss.revSig.Set(ss.revSig.Peek() + 1)
		})
		if len(selectedPins) > 0 {
			uikit.ChipButton(i18n.T("取消选", "Clear"), "", false, func() {
				ss.prov.pins.SelectAll("", false)
				ss.revSig.Set(ss.revSig.Peek() + 1)
			})
		}
	})

	if len(selectedPins) > 0 {
		ui.Column().Style(uikit.CardBox, s.Padding(6), s.Gap(4), s.BorderColor(s.Palette.Accent)).Children(func() {
			ui.Text(fmt.Sprintf(i18n.T("多选批处理 (%d 项)", "Batch Actions (%d selected)"), len(selectedPins))).
				Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(3), s.Wrap(true)).Children(func() {
				uikit.ChipButton(i18n.T("旋转", "Rot"), "", false, func() {
					ss.prov.pins.UpdateSelected(func(p *screencap.PinItem) { p.RotationSteps = (p.RotationSteps + 1) % 4 })
					ss.revSig.Set(ss.revSig.Peek() + 1)
				})
				uikit.ChipButton(i18n.T("灰度", "Gray"), "", false, func() {
					ss.prov.pins.UpdateSelected(func(p *screencap.PinItem) { p.Grayscale = !p.Grayscale })
					ss.revSig.Set(ss.revSig.Peek() + 1)
				})
				uikit.ChipButton(i18n.T("置顶", "Top"), "", false, func() {
					ss.prov.pins.UpdateSelected(func(p *screencap.PinItem) { p.AlwaysOnTop = !p.AlwaysOnTop })
					ss.revSig.Set(ss.revSig.Peek() + 1)
				})
				uikit.ChipButton(i18n.T("透明-20%", "Op-20%"), "", false, func() {
					ss.prov.pins.UpdateSelected(func(p *screencap.PinItem) { p.Opacity -= 0.20 })
					ss.revSig.Set(ss.revSig.Peek() + 1)
				})
				uikit.DangerButtonSM(i18n.T("删所选", "Del Sel"), func() {
					removed := ss.prov.pins.RemoveSelected()
					ss.prov.mu.Lock()
					host := ss.prov.pinHost
					ss.prov.mu.Unlock()
					if host != nil {
						for _, id := range removed {
							host.ClosePin(id)
						}
					}
					ss.revSig.Set(ss.revSig.Peek() + 1)
				})
			})
		})
	}

	items := ss.prov.pins.Items(activeGroup)
	if len(items) == 0 {
		ui.Text(i18n.T("当前分组暂无贴图，点击上方「置顶贴图」或「贴色卡」创建。", "No pins in this group yet. Click Pin or Color Card above.")).
			Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		return
	}

	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			for _, it := range items {
				item := it
				borderAttr := s.BorderColor(s.Palette.Border)
				if item.Selected {
					borderAttr = s.BorderColor(s.Palette.Accent)
				}
				ui.Column().Style(uikit.CardBox, s.Padding(8), s.Gap(4), borderAttr).Children(func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
						selMark := "☐"
						if item.Selected {
							selMark = "☑"
						}
						uikit.ChipButton(selMark, i18n.T("多选切换", "Toggle multi-select"), item.Selected, func() {
							ss.prov.pins.ToggleSelected(item.ID)
							ss.revSig.Set(ss.revSig.Peek() + 1)
						})
						ui.Text(item.Title).Style(s.FontSize(12), s.FontWeight(s.Semibold))
						ui.Box().Style(s.Grow(1))
						if soloID == item.ID {
							uikit.StatusBadge("SOLO", components.ToneAccent)
						}
						if item.ClickThrough {
							uikit.StatusBadge(i18n.T("穿透", "Ghost"), components.ToneWarning)
						}
					})

					ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(3), s.Wrap(true)).Children(func() {
						uikit.ChipButton(i18n.T("浮窗", "Float"), "", false, func() { ss.openPinWindow(item) })
						uikit.ChipButton(i18n.T("旋转", "Rot"), "", false, func() {
							ss.prov.pins.Update(item.ID, func(p *screencap.PinItem) { p.RotationSteps = (p.RotationSteps + 1) % 4 })
							ss.revSig.Set(ss.revSig.Peek() + 1)
						})
						uikit.ChipButton(i18n.T("镜像", "Flip"), "", item.FlipH, func() {
							ss.prov.pins.Update(item.ID, func(p *screencap.PinItem) { p.FlipH = !p.FlipH })
							ss.revSig.Set(ss.revSig.Peek() + 1)
						})
						uikit.ChipButton(i18n.T("灰度", "Gray"), "", item.Grayscale, func() {
							ss.prov.pins.Update(item.ID, func(p *screencap.PinItem) { p.Grayscale = !p.Grayscale })
							ss.revSig.Set(ss.revSig.Peek() + 1)
						})
						uikit.ChipButton(i18n.T("反色", "Inv"), "", item.Inverted, func() {
							ss.prov.pins.Update(item.ID, func(p *screencap.PinItem) { p.Inverted = !p.Inverted })
							ss.revSig.Set(ss.revSig.Peek() + 1)
						})
						uikit.ChipButton(i18n.T("置顶", "Top"), "", item.AlwaysOnTop, func() {
							ss.prov.pins.Update(item.ID, func(p *screencap.PinItem) { p.AlwaysOnTop = !p.AlwaysOnTop })
							ss.revSig.Set(ss.revSig.Peek() + 1)
						})
						uikit.ChipButton(i18n.T("全桌面", "AllWS"), "", item.AllWorkspaces, func() {
							ss.prov.pins.Update(item.ID, func(p *screencap.PinItem) { p.AllWorkspaces = !p.AllWorkspaces })
							ss.revSig.Set(ss.revSig.Peek() + 1)
						})
						uikit.ChipButton(i18n.T("穿透", "Ghost"), "", item.ClickThrough, func() {
							ss.prov.pins.Update(item.ID, func(p *screencap.PinItem) { p.ClickThrough = !p.ClickThrough })
							ss.revSig.Set(ss.revSig.Peek() + 1)
						})
						uikit.ChipButton(i18n.T("缩略", "Thumb"), "", item.ThumbnailMode, func() {
							ss.prov.pins.Update(item.ID, func(p *screencap.PinItem) { p.ThumbnailMode = !p.ThumbnailMode })
							ss.revSig.Set(ss.revSig.Peek() + 1)
						})
						uikit.ChipButton("Solo", "", soloID == item.ID, func() {
							ss.prov.pins.ToggleSolo(item.ID)
							ss.revSig.Set(ss.revSig.Peek() + 1)
						})
						uikit.DangerButtonSM(i18n.T("删", "Del"), func() {
							ss.prov.pins.Remove(item.ID)
							ss.prov.mu.Lock()
							host := ss.prov.pinHost
							ss.prov.mu.Unlock()
							if host != nil {
								host.ClosePin(item.ID)
							}
							ss.revSig.Set(ss.revSig.Peek() + 1)
						})
					})
				})
			}
		})
	})
}

func (ss *screenshotSession) renderHistoryPane() {
	entries := ss.prov.history.List()
	if len(entries) == 0 {
		ui.Text(i18n.T("暂无截屏历史记录。", "No capture history yet.")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		return
	}
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			for _, e := range entries {
				ent := e
				ui.Column().Style(uikit.CardBox, s.Padding(8), s.Gap(4)).Children(func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
						ui.Text(fmt.Sprintf("%dx%d · %s", ent.Width, ent.Height, ent.Mode)).Style(s.FontSize(12), s.FontWeight(s.Semibold))
						ui.Box().Style(s.Grow(1))
						ui.Text(ent.CapturedAt.Format("15:04:05")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					})
					ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4)).Children(func() {
						uikit.SecondaryButtonSM(i18n.T("重放编辑", "Replay"), func() {
							img, err := ss.prov.history.LoadImage(ent)
							if err != nil {
								ss.notifyErr(err.Error())
								return
							}
							ss.doc = screencap.NewDocument(img)
							ss.doc.Annotations = append([]screencap.Annotation(nil), ent.Annotations...)
							ss.rebuildBitmap()
							ss.notify(i18n.T("已加载历史截图", "Loaded capture from history"))
						})
						uikit.DangerButtonSM(i18n.T("删除", "Delete"), func() {
							ss.prov.history.Delete(ent.ID)
							ss.revSig.Set(ss.revSig.Peek() + 1)
						})
					})
				})
			}
		})
	})
}

func (ss *screenshotSession) renderExtractPane() {
	out := ss.extractOutSig.Get()
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Text(i18n.T("文字 / 二维码识别结果", "OCR / QR Extraction Output")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
		if out == "" {
			ui.Text(i18n.T("点击顶部 OCR 或 QR 按钮从当前画布提取内容。", "Click OCR or QR in the top bar to extract text from the canvas.")).
				Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		} else {
			ui.Text(out).Style(s.FontSize(12))
			uikit.SecondaryButtonSM(i18n.T("复制识别文本", "Copy Text"), func() {
				if ss.ctx.CopyText != nil {
					ss.ctx.CopyText(out)
				}
				ss.notify(i18n.T("已复制识别结果", "Copied extracted text"))
			})
		}

		ui.Text(i18n.T("发送到外部程序（支持 {file}）", "Send to External App ({file})")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
		ui.TextInput(ss.extCmdSig).Placeholder("gimp {file}").Style(s.Width(s.Fill), s.Height(28), uikit.SquareInput)
		uikit.SecondaryButtonSM(i18n.T("发送当前截图", "Send Screenshot"), ss.sendExternal)

		ui.Text(i18n.T("色板导入与导出 (JSON)", "Palette Share (JSON)")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
		ui.TextInput(ss.palJSONSig).Placeholder(`{"swatches":[...]}`).Style(s.Width(s.Fill), s.Height(28), uikit.SquareInput)
		ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(4)).Children(func() {
			uikit.ChipButton(i18n.T("导出色板", "Export"), "", false, func() {
				if js, err := ss.pal.ExportPaletteJSON(); err == nil {
					ss.palJSONSig.Set(js)
					if ss.ctx.CopyText != nil {
						ss.ctx.CopyText(js)
					}
					ss.notify(i18n.T("已导出并复制色板 JSON", "Exported and copied palette JSON"))
				}
			})
			uikit.ChipButton(i18n.T("导入色板", "Import"), "", false, func() {
				pal, err := screencap.ImportPaletteJSON(ss.palJSONSig.Peek())
				if err != nil {
					ss.notifyErr(err.Error())
					return
				}
				ss.pal = pal
				ss.revSig.Set(ss.revSig.Peek() + 1)
				ss.notify(i18n.T("已导入自定义色板", "Imported custom palette"))
			})
		})

		ui.Text(i18n.T("系统截屏后端状态", "Capture Backends")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
		for _, b := range screencap.ProbeCaptureBackends() {
			tone := components.ToneNeutral
			st := i18n.T("未安装", "Missing")
			if b.Available {
				tone = components.ToneSuccess
				st = i18n.T("就绪", "Ready")
			}
			ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ui.Text(b.Name).Style(s.FontSize(12))
				ui.Box().Style(s.Grow(1))
				uikit.StatusBadge(st, tone)
			})
		}
	})
}

func parseHexColor(hex string) color.NRGBA {
	clean := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(clean) == 3 {
		clean = string([]byte{clean[0], clean[0], clean[1], clean[1], clean[2], clean[2]})
	}
	if len(clean) != 6 {
		return color.NRGBA{R: 56, G: 189, B: 248, A: 255}
	}
	r, err1 := strconv.ParseUint(clean[0:2], 16, 8)
	g, err2 := strconv.ParseUint(clean[2:4], 16, 8)
	b, err3 := strconv.ParseUint(clean[4:6], 16, 8)
	if err1 != nil || err2 != nil || err3 != nil {
		return color.NRGBA{R: 56, G: 189, B: 248, A: 255}
	}
	return color.NRGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 255}
}
