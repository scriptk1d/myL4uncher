package ui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/appicon"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/updater"
	"github.com/scriptk1d/nothing/components"
	"github.com/scriptk1d/nothing/desktop"
	"github.com/scriptk1d/nothing/input"
	"github.com/scriptk1d/nothing/keymap"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/theme"
	"github.com/scriptk1d/nothing/ui"
)

// SettingsHooks provides desktop integration callbacks to the visual Settings Center.
type SettingsHooks struct {
	ApplyTheme          func(mode string)
	RepositionPanel     func()
	PreviewMainPanel    func()
	DismissPanelPreview func()
	DefaultCustomPos    func() (int, int)
	PreviewActiveSig    *ui.Signal[bool]
	RebindMainHotkey    func(accel string) error
	RebindSuperHotkey   func(accel string) error
	RebindToolHotkey    func(featureCode, accel string) error
	ActiveMainHotkey    func() string
	ActiveSuperHotkey   func() string
	PortalHotkeyNote    func() string
	PortalHotkeyNoteSig *ui.Signal[string]
	PauseHotkeys        func(paused bool)
	ReloadApps          func()
	AppCount            func() int
	AppCountSig         *ui.Signal[int]
	ResetFrecency       func() error
	ClearClipHistory    func()
	SetMaxClipItems     func(maxItems int)
	SetOpenAtLogin      func(enabled bool) error
	OpenDataDir         func()
	SetNotesDir         func(dir string) error
	CurrentVersion      string
	QuitApp             func()
}

// SettingsController manages the visual Settings & Built-in Tool Management Center
// built on upstream `github.com/scriptk1d/nothing` components.
type SettingsController struct {
	cfgStore *store.ConfigStore
	registry *core.Registry
	hooks    SettingsHooks

	section *ui.Signal[string]

	// General & Appearance signals
	langMode      *ui.Signal[string]  // "zh-CN" | "en-US"
	themeMode     *ui.Signal[string]  // "system" | "light" | "dark" | "scheme"
	themeScheme   *ui.Signal[string]  // nothing/theme built-in scheme name
	zoomPct       *ui.Signal[string]  // "80" .. "150"
	posMode       *ui.Signal[string]  // "top-center" | "center" | "cursor" | "custom"
	posOffsetYPct *ui.Signal[float64] // 5 .. 75
	customX       *ui.Signal[int]
	customY       *ui.Signal[int]
	customXInput  *ui.Signal[string]
	customYInput  *ui.Signal[string]
	silentStartup *ui.Signal[bool]
	hideBlur      *ui.Signal[bool]
	openLogin     *ui.Signal[bool]
	autoClip      *ui.Signal[string]
	maxClip       *ui.Signal[string]
	extraDirs     *ui.Signal[string]
	excludedApps  *ui.Signal[string]

	// Shortcut signals
	mainKey  *ui.Signal[ui.KeyShortcut]
	superKey *ui.Signal[ui.KeyShortcut]
	toolKeys map[string]*ui.Signal[ui.KeyShortcut]

	// Built-in Tools filter & per-feature reactive toggles (persisted across re-renders)
	toolFilter     *ui.Signal[string]
	featEnabledSig map[string]*ui.Signal[bool]
	featPinnedSig  map[string]*ui.Signal[bool]
	featAliasSig   map[string]*ui.Signal[string]

	// Web Bangs signals
	bangPrefix *ui.Signal[string]
	bangName   *ui.Signal[string]
	bangURL    *ui.Signal[string]
	bangsList  *ui.Signal[[]store.WebBang]
	oss        ossSettingsState

	// Online Update signals
	updChannel    *ui.Signal[string]
	updStatus     *ui.Signal[string]
	updDetail     *ui.Signal[string]
	updErr        *ui.Signal[bool]
	updBusy       *ui.Signal[bool]
	updResult     *ui.Signal[*updater.Result]
	updCand       *ui.Signal[updater.CandidateAsset]
	updDownloaded *ui.Signal[*updater.DownloadedUpdate]
	updNeedSudo   *ui.Signal[bool]
	updSudoPass   *ui.Signal[string]
	updEnv        *ui.Signal[updater.RuntimeEnv]
	updDlMu       sync.Mutex
	updDlCancel   context.CancelFunc

	suppressLoginWatch bool
}

var directHotkeyTargets = []struct {
	Code    string
	LabelZH string
	LabelEN string
}{
	{"clipboard.history", "剪贴板历史管理器", "Clipboard History"},
	{"notes.scratchpad", "树形便签与加密 Markdown 笔记", "Markdown Notes & Scratchpad"},
	{"crypto.workbench", "密码学与编码工作台 (Crypto Workbench)", "Crypto & Encoding Workbench"},
	{"keepass.vault", "KeePass 密码库管理器 (.kdbx)", "KeePass Vault Manager"},
	{"fileshare.http", "HTTP 局域网文件共享服务", "HTTP Local File Share"},
	{"nettopo.local", "本地网络信息与拓扑图", "Local Network Topology"},
	{"crypto.json", "JSON 格式化与路径查询", "JSON Formatter & Query"},
	{"crypto.diff", "文本与代码 Diff 对比", "Text & Code Diff"},
	{"calc.pad", "智能计算与进制转换", "Calculator Workbench"},
	{"color.convert", "取色与颜色转换器", "Color Picker & Converter"},
	{"color.image_info", "图片分析与主色板提取", "Image Inspector & Palette"},
	{"navigator.files", "本地文件快速浏览", "Quick File Navigator"},
}

// NewSettingsController initializes reactive signals from ConfigStore.
func NewSettingsController(cfgStore *store.ConfigStore, registry *core.Registry, hooks SettingsHooks) *SettingsController {
	cfg := cfgStore.Get()

	mainAccel := cfg.MainShortcut
	if hooks.ActiveMainHotkey != nil {
		if active := hooks.ActiveMainHotkey(); active != "" {
			mainAccel = active
		}
	}
	superAccel := cfg.SuperPanelShortcut
	if hooks.ActiveSuperHotkey != nil {
		if active := hooks.ActiveSuperHotkey(); active != "" {
			superAccel = active
		}
	}

	mainParsed, _ := ui.ParseKeyShortcut(mainAccel)
	superParsed, _ := ui.ParseKeyShortcut(superAccel)

	tKeys := map[string]*ui.Signal[ui.KeyShortcut]{}
	for _, dt := range directHotkeyTargets {
		ks, _ := ui.ParseKeyShortcut(cfg.FeatureShortcuts[dt.Code])
		tKeys[dt.Code] = ui.NewSignal(ks)
	}

	enabledMap := map[string]*ui.Signal[bool]{}
	pinnedMap := map[string]*ui.Signal[bool]{}
	aliasMap := map[string]*ui.Signal[string]{}
	for _, man := range registry.Manifests() {
		for _, feat := range man.Features {
			enabledMap[feat.Code] = ui.NewSignal(!cfg.DisabledFeatures[feat.Code])
			pinnedMap[feat.Code] = ui.NewSignal(cfg.PinnedSuperPanel[feat.Code])
			aliasMap[feat.Code] = ui.NewSignal(strings.Join(cfg.CustomAliases[feat.Code], ", "))
		}
	}

	sc := &SettingsController{
		cfgStore:       cfgStore,
		registry:       registry,
		hooks:          hooks,
		section:        ui.NewSignal("general"),
		langMode:       ui.NewSignal(cfg.Language),
		themeMode:      ui.NewSignal(cfg.ThemeMode),
		themeScheme:    ui.NewSignal(cfg.ThemeScheme),
		zoomPct:        ui.NewSignal(strconv.Itoa(cfg.UIZoomPct)),
		posMode:        ui.NewSignal(cfg.PanelPositionMode),
		posOffsetYPct:  ui.NewSignal(float64(cfg.PanelOffsetYPct)),
		customX:        ui.NewSignal(cfg.PanelCustomX),
		customY:        ui.NewSignal(cfg.PanelCustomY),
		customXInput:   ui.NewSignal(strconv.Itoa(cfg.PanelCustomX)),
		customYInput:   ui.NewSignal(strconv.Itoa(cfg.PanelCustomY)),
		silentStartup:  ui.NewSignal(cfg.SilentStartup),
		hideBlur:       ui.NewSignal(cfg.HideOnBlur),
		openLogin:      ui.NewSignal(false),
		autoClip:       ui.NewSignal(strconv.Itoa(cfg.AutoAttachClipboardSec)),
		maxClip:        ui.NewSignal(strconv.Itoa(cfg.ClipboardMaxItems)),
		extraDirs:      ui.NewSignal(strings.Join(cfg.ExtraAppDirs, "\n")),
		excludedApps:   ui.NewSignal(strings.Join(cfg.ExcludedAppPatterns, "\n")),
		mainKey:        ui.NewSignal(mainParsed),
		superKey:       ui.NewSignal(superParsed),
		toolKeys:       tKeys,
		toolFilter:     ui.NewSignal(""),
		featEnabledSig: enabledMap,
		featPinnedSig:  pinnedMap,
		featAliasSig:   aliasMap,
		updChannel:     ui.NewSignal(string(updater.NormalizeChannel(cfg.UpdateChannel))),
		updStatus:      ui.NewSignal(""),
		updDetail:      ui.NewSignal(""),
		updErr:         ui.NewSignal(false),
		updBusy:        ui.NewSignal(false),
		updResult:      ui.NewSignal[*updater.Result](nil),
		updCand:        ui.NewSignalFunc(updater.CandidateAsset{}, nil),
		updDownloaded:  ui.NewSignalFunc[*updater.DownloadedUpdate](nil, nil),
		updNeedSudo:    ui.NewSignal(false),
		updSudoPass:    ui.NewSignal(""),
		updEnv:         ui.NewSignalFunc(updater.DetectRuntimeEnvironment(), nil),
		bangPrefix:     ui.NewSignal(""),
		bangName:       ui.NewSignal(""),
		bangURL:        ui.NewSignal(""),
		bangsList:      ui.NewSignalFunc(slices.Clone(cfg.WebBangs), nil),
		oss:            newOSSSettingsState(cfg),
	}
	return sc
}

// SyncPanelCoords updates the displayed custom X/Y coordinates when the user drags the main panel live.
func (sc *SettingsController) SyncPanelCoords(mode string, x, y int) {
	if sc == nil {
		return
	}
	sc.posMode.Set(mode)
	sc.customX.Set(x)
	sc.customY.Set(y)
	sc.customXInput.Set(strconv.Itoa(x))
	sc.customYInput.Set(strconv.Itoa(y))
}

// selectPositionMode commits an explicit user click on one of the four position strategy chips
// and immediately previews/repositions the floating search bar without reactive Watch feedback loops.
func (sc *SettingsController) selectPositionMode(mode string) {
	var syncX, syncY int
	needSync := false
	_ = sc.cfgStore.Update(func(cfg *store.Config) {
		cfg.PanelPositionMode = mode
		if mode == store.PositionCustom {
			cfg.HasCustomPanelPos = true
			if cfg.PanelCustomX == 0 && cfg.PanelCustomY == 0 {
				if sc.hooks.DefaultCustomPos != nil {
					cfg.PanelCustomX, cfg.PanelCustomY = sc.hooks.DefaultCustomPos()
				} else {
					cfg.PanelCustomX = 360
					cfg.PanelCustomY = 180
				}
			}
			syncX, syncY = cfg.PanelCustomX, cfg.PanelCustomY
			needSync = true
		} else {
			cfg.HasCustomPanelPos = false
		}
	})
	sc.posMode.Set(mode)
	if needSync {
		sc.customX.Set(syncX)
		sc.customY.Set(syncY)
		sc.customXInput.Set(strconv.Itoa(syncX))
		sc.customYInput.Set(strconv.Itoa(syncY))
	}
	if sc.hooks.RepositionPanel != nil {
		sc.hooks.RepositionPanel()
	}
}

// RefreshOpenAtLogin syncs the OS login item state without triggering a redundant SetOpenAtLogin call.
func (sc *SettingsController) RefreshOpenAtLogin() {
	sc.suppressLoginWatch = true
	sc.openLogin.Set(desktop.App.OpenAtLogin())
	sc.suppressLoginWatch = false
}

// View renders the solid opaque sharp-cornered two-column Settings & Tool Management window.
func (sc *SettingsController) View() {
	c := ui.Current()
	uikit.ApplyRootSurface(c, false)

	sc.installWatchers(c)

	ui.Row().
		Style(uikit.RootFrameStyle(false)).
		Children(func() {
			// Left Navigation Rail
			ui.Column().
				Style(uikit.SidebarRailStyle()).
				Children(func() {
					ui.Row().Style(s.Padding(4, 8, 10, 8), s.Gap(8), s.Align(s.Center)).Children(func() {
						if bmp := appicon.Bitmap64(); bmp != nil {
							ui.Image(bmp).Style(s.Width(20), s.Height(20), s.Radius(0))
						} else {
							ui.Icon(uikit.IconBolt).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.Accent))
						}
						ui.Text("myL4uncher").Style(s.FontSize(13.5), s.FontWeight(s.Bold))
					})

					sc.renderNavButton("general", uikit.IconSettings, "常规与外观", "General & Appearance")
					sc.renderNavButton("shortcuts", uikit.IconKey, "全局快捷键", "Global Shortcuts")
					sc.renderNavButton("tools", uikit.IconApps, "内建工具与触发词", "Built-in Tools")
					sc.renderNavButton("bangs", uikit.IconGlobe, "网页快搜 (Bangs)", "Web Search Bangs")
					sc.renderNavButton("oss", uikit.IconCloud, "便签与 OSS 同步", "Notes & OSS Sync")
					sc.renderNavButton("data", uikit.IconFolder, "索引与关于", "Index & About")
				})

			// Right Content Column modeled directly on `examples/liquid-glass/main.go:166-174`
			// (clean non-overlapping header row above Divider + ScrollView so scrolled cards never smear text).
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
				ui.Row().
					Style(
						s.Height(50),
						s.NoShrink(true),
						s.Padding(0, 24),
						s.Direction(s.Horizontal),
						s.Align(s.Center),
						s.Gap(10),
						s.Width(s.Fill),
						s.Radius(0),
					).
					Children(func() {
						ui.Text(func() string {
							zh := i18n.IsZH()
							switch sc.section.Get() {
							case "shortcuts":
								if zh {
									return "全局快捷键"
								}
								return "Global Shortcuts"
							case "tools":
								if zh {
									return "内建工具与自定义触发词"
								}
								return "Built-in Tools & Custom Keyword Aliases"
							case "bangs":
								if zh {
									return "网页快搜 (Web Search Bangs)"
								}
								return "Web Search Bangs"
							case "oss":
								if zh {
									return "便签存储与 OSS 对象存储同步"
								}
								return "Markdown Notes Storage & OSS Cloud Sync"
							case "data":
								if zh {
									return "索引、存储管理与关于"
								}
								return "Application Index, Storage & About"
							default:
								if zh {
									return "常规与外观"
								}
								return "General & Appearance"
							}
						}).Style(s.FontSize(16), s.FontWeight(s.Bold), s.Grow(1), s.SingleLine(true))

						ui.Show(func() bool { return sc.section.Get() == "bangs" }, func() {
							uikit.SecondaryButtonSM(i18n.TFunc("恢复默认规则", "Reset Defaults"), func() {
								defaults := store.DefaultWebBangs()
								_ = sc.cfgStore.Update(func(cfg *store.Config) {
									cfg.WebBangs = slices.Clone(defaults)
								})
								sc.bangsList.Set(defaults)
								c.Toast(i18n.T("已恢复默认网页快搜", "Restored default web bangs"))
							})
						})
					})
				ui.Divider()
				ui.ScrollView().
					Style(s.Grow(1), s.Width(s.Fill), s.Padding(18, 24, 22, 24)).
					Children(func() {
						ui.DynamicOn(sc.section.Get, func(sec string) {
							ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
								switch sec {
								case "shortcuts":
									sc.renderShortcutsPage(c)
								case "tools":
									sc.renderToolsPage(c)
								case "bangs":
									sc.renderBangsPage(c)
								case "oss":
									sc.renderOSSSyncPage(c)
								case "data":
									sc.renderDataAndAboutPage(c)
								default:
									sc.renderGeneralPage(c)
								}
							})
						})
					})
			})
		})
}

func (sc *SettingsController) renderNavButton(key string, icon *ui.SVG, zh, en string) {
	ui.ButtonBase().
		Label(en).
		OnClick(func() { sc.section.Set(key) }).
		Style(s.Dynamic(func() s.Attr {
			active := sc.section.Get() == key
			bg := s.Transparent
			fg := s.Palette.TextMuted
			border := s.Transparent
			weight := s.Regular
			if active {
				bg = s.Palette.SurfaceHover
				fg = s.Palette.Accent
				border = s.Palette.Accent
				weight = s.Semibold
			}
			return s.Of(
				s.Direction(s.Horizontal),
				s.Width(s.Fill),
				s.Height(34),
				s.Padding(0, 10),
				s.Gap(8),
				s.Align(s.Center),
				s.Justify(s.Start),
				s.Radius(0),
				s.Background(bg),
				s.BorderWidth(0, 0, 0, 2),
				s.BorderColor(border),
				s.TextColor(fg),
				s.FontWeight(weight),
				s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
				s.Cursor(s.CursorPointer),
			)
		})).
		Children(func() {
			if icon != nil {
				ui.Icon(icon).Style(s.Width(14), s.Height(14), s.Shrink(0))
			}
			ui.Text(i18n.TFunc(zh, en)).Style(s.FontSize(12.5), s.SingleLine(true))
		})
}

func watchChange[T comparable](get func() T, fn func(cur, prev T)) {
	ready := false
	ui.Watch(get, func(cur, prev T) {
		if !ready {
			ready = true
			return
		}
		if cur != prev {
			fn(cur, prev)
		}
	})
}

func (sc *SettingsController) installWatchers(c *ui.Context) {
	watchChange(sc.section.Get, func(sec, prev string) {
		if prev == "shortcuts" && sec != "shortcuts" && sc.hooks.PauseHotkeys != nil {
			sc.hooks.PauseHotkeys(false)
		}
		if prev == "general" && sec != "general" && sc.hooks.DismissPanelPreview != nil {
			sc.hooks.DismissPanelPreview()
		}
	})

	watchChange(sc.langMode.Get, func(lang, _ string) {
		if sc.hooks.PauseHotkeys != nil {
			sc.hooks.PauseHotkeys(false)
		}
		i18n.Set(lang)
		_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.Language = lang })
	})

	watchChange(sc.themeMode.Get, func(mode, _ string) {
		uikit.ThemeModeSignal.Set(mode)
		uikit.SyncThemeManager()
		_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.ThemeMode = mode })
		if sc.hooks.ApplyTheme != nil {
			sc.hooks.ApplyTheme(mode)
		}
	})

	watchChange(sc.themeScheme.Get, func(scheme, _ string) {
		if scheme == "" {
			return
		}
		uikit.ThemeSchemeSignal.Set(scheme)
		uikit.SyncThemeManager()
		_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.ThemeScheme = scheme })
	})

	watchChange(sc.zoomPct.Get, func(raw, _ string) {
		pct := uikit.ZoomCtrl.Set(components.ParseZoomPct(raw))
		_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.UIZoomPct = pct })
	})

	watchChange(sc.posOffsetYPct.Get, func(pct, _ float64) {
		v := max(1, min(75, int(math.Round(pct))))
		curCfg := sc.cfgStore.Get()
		if curCfg.PanelOffsetYPct == v && curCfg.PanelPositionMode == store.PositionTopCenter {
			return
		}
		_ = sc.cfgStore.Update(func(cfg *store.Config) {
			cfg.PanelOffsetYPct = v
			cfg.PanelPositionMode = store.PositionTopCenter
			cfg.HasCustomPanelPos = false
		})
		if sc.posMode.Peek() != store.PositionTopCenter {
			sc.posMode.Set(store.PositionTopCenter)
		}
		if sc.hooks.RepositionPanel != nil {
			sc.hooks.RepositionPanel()
		}
	})

	watchChange(sc.silentStartup.Get, func(val, _ bool) {
		_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.SilentStartup = val })
	})

	watchChange(sc.hideBlur.Get, func(val, _ bool) {
		_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.HideOnBlur = val })
	})

	watchChange(sc.openLogin.Get, func(val, _ bool) {
		if sc.suppressLoginWatch || sc.hooks.SetOpenAtLogin == nil {
			return
		}
		if err := sc.hooks.SetOpenAtLogin(val); err != nil {
			c.Toast(i18n.T("自启动设置失败: ", "Login item failed: ") + err.Error())
		}
	})

	watchChange(sc.autoClip.Get, func(v, _ string) {
		sec, _ := strconv.Atoi(v)
		_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.AutoAttachClipboardSec = sec })
	})

	watchChange(sc.maxClip.Get, func(v, _ string) {
		n, _ := strconv.Atoi(v)
		if n > 0 {
			_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.ClipboardMaxItems = n })
			if sc.hooks.SetMaxClipItems != nil {
				sc.hooks.SetMaxClipItems(n)
			}
		}
	})

	for code, sig := range sc.featEnabledSig {
		cCopy := code
		watchChange(sig.Get, func(enabled, _ bool) {
			_ = sc.cfgStore.Update(func(cfg *store.Config) {
				if enabled {
					delete(cfg.DisabledFeatures, cCopy)
				} else {
					cfg.DisabledFeatures[cCopy] = true
				}
			})
		})
	}
	for code, sig := range sc.featPinnedSig {
		cCopy := code
		watchChange(sig.Get, func(pinned, _ bool) {
			_ = sc.cfgStore.Update(func(cfg *store.Config) {
				cfg.PinnedSuperPanel[cCopy] = pinned
			})
		})
	}
}

func (sc *SettingsController) renderGeneralPage(c *ui.Context) {
	// 1. Language, `nothing` OKLab Theme & UI Zoom Card
	uikit.Card(func() {
		ui.Dynamic(func() {
			zh := i18n.IsZH()
			title, sub := "Language, Theme & Interface Zoom", "Customize language, color scheme, and display scale"
			if zh {
				title, sub = "语言、主题与界面缩放", "自定义界面语言、外观配色方案与显示缩放比例"
			}
			uikit.SectionHeader(uikit.IconPalette, title, sub, nil)
		})

		// Interface Language
		ui.Row().Style(s.Direction(s.Horizontal), s.Wrap(true), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(i18n.TFunc("界面语言", "Interface Language")).Style(s.Grow(1), s.MinWidth(120), s.FontSize(12.5))
			ui.Dynamic(func() {
				cur := sc.langMode.Get()
				uikit.ChipButton("简体中文", "切换为简体中文", cur == "zh-CN", func() { sc.langMode.Set("zh-CN") })
				uikit.ChipButton("English", "Switch to English", cur == "en-US", func() { sc.langMode.Set("en-US") })
			})
		})

		// Theme Mode
		ui.Row().Style(s.Direction(s.Horizontal), s.Wrap(true), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(i18n.TFunc("主题色彩模式", "Color Theme Mode")).Style(s.Grow(1), s.MinWidth(120), s.FontSize(12.5))
			ui.Dynamic(func() {
				zh := i18n.IsZH()
				cur := sc.themeMode.Get()
				lblSys, lblLight, lblDark, lblScheme := "System", "Light", "Dark", "Preset Scheme"
				if zh {
					lblSys, lblLight, lblDark, lblScheme = "跟随系统", "浅色", "深色", "指定配色"
				}
				uikit.ChipButton(lblSys, lblSys, cur == "system", func() { sc.themeMode.Set("system") })
				uikit.ChipButton(lblLight, lblLight, cur == "light", func() { sc.themeMode.Set("light") })
				uikit.ChipButton(lblDark, lblDark, cur == "dark", func() { sc.themeMode.Set("dark") })
				uikit.ChipButton(lblScheme, lblScheme, cur == "scheme", func() { sc.themeMode.Set("scheme") })
			})
		})

		// `nothing/theme` Featured OKLab Scheme Chips + Full Select
		ui.Row().Style(s.Direction(s.Horizontal), s.Wrap(true), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(i18n.TFunc("配色方案", "Color Scheme")).Style(s.Grow(1), s.MinWidth(160), s.FontSize(12.5))
			featured := theme.Featured()
			ui.Select(sc.themeScheme, featured).Label("Color Scheme").Style(s.Width(210), uikit.SquareControl)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Wrap(true), s.Gap(6)).Children(func() {
			ui.Dynamic(func() {
				cur := sc.themeScheme.Get()
				for _, name := range []string{"Catppuccin Mocha", "Tokyo Night", "Dracula", "Nord", "Gruvbox Dark", "Catppuccin Latte"} {
					n := name
					uikit.ChipButton(n, n, cur == n, func() {
						sc.themeMode.Set("scheme")
						sc.themeScheme.Set(n)
					})
				}
			})
		})

		// UI Zoom (from `nothing/components.ZoomController`)
		ui.Row().Style(s.Direction(s.Horizontal), s.Wrap(true), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(i18n.TFunc("界面缩放比例", "Interface Zoom Scale")).Style(s.Grow(1), s.MinWidth(150), s.FontSize(12.5))
			ui.SelectNamed(sc.zoomPct, []string{"80", "90", "100", "110", "125", "150"}, func(v string) string {
				p, _ := strconv.Atoi(v)
				return components.FormatZoomMultiplier(p)
			}).Label("UI Zoom").Style(s.Width(160), uikit.SquareControl)
		})
	}, s.Gap(10))

	// 2. Summon Position & Drag Memory Card
	uikit.Card(func() {
		ui.Dynamic(func() {
			zh := i18n.IsZH()
			previewOn := false
			if sc.hooks.PreviewActiveSig != nil {
				previewOn = sc.hooks.PreviewActiveSig.Get()
			}
			title, sub := "Summon Position & Drag Memory", "Drag the lightning icon on the search bar, pick a preset, or enter exact X/Y coordinates"
			if zh {
				title, sub = "主搜索框唤起位置调节", "切换下方策略、拖动高度滑块或输入坐标将实时预览主搜索框位置；也可直接按住主搜索框左侧闪电图标拖动"
			}
			uikit.SectionHeader(uikit.IconDisplay, title, sub, func() {
				if sc.hooks.PreviewMainPanel != nil {
					lbl := "Show & Preview"
					if previewOn {
						lbl = "Hide Preview"
					}
					if zh {
						lbl = "显示主框预览"
						if previewOn {
							lbl = "隐藏主框预览"
						}
					}
					uikit.SecondaryButtonSM(lbl, sc.hooks.PreviewMainPanel)
				}
			})
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Text(i18n.TFunc("唤起定位策略", "Position Mode")).Style(s.Grow(1), s.FontSize(12.5))
			ui.Dynamic(func() {
				zh := i18n.IsZH()
				cur := sc.posMode.Get()
				lblTop, lblCenter, lblCursor, lblCustom := "Top Center", "Screen Center", "Near Cursor", "Custom Coordinates"
				if zh {
					lblTop, lblCenter, lblCursor, lblCustom = "居中偏上", "屏幕正中", "跟随鼠标位置", "自定义坐标 / 拖拽记忆"
				}
				uikit.ChipButton(lblTop, lblTop, cur == store.PositionTopCenter, func() { sc.selectPositionMode(store.PositionTopCenter) })
				uikit.ChipButton(lblCenter, lblCenter, cur == store.PositionCenter, func() { sc.selectPositionMode(store.PositionCenter) })
				uikit.ChipButton(lblCursor, lblCursor, cur == store.PositionCursor, func() { sc.selectPositionMode(store.PositionCursor) })
				uikit.ChipButton(lblCustom, lblCustom, cur == store.PositionCustom, func() { sc.selectPositionMode(store.PositionCustom) })
			})
		})

		ui.Show(func() bool { return sc.posMode.Get() == store.PositionTopCenter }, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12)).Children(func() {
				ui.Text(i18n.TFunc("屏幕顶部垂直偏移比例 (1% - 75%)", "Vertical Offset from Top (1% - 75%)")).Style(s.Grow(1), s.FontSize(12.5))
				uikit.SquareSlider(sc.posOffsetYPct, 1, 75, "Vertical Position", s.Width(180))
				ui.Text(func() string {
					return fmt.Sprintf("%.0f%%", sc.posOffsetYPct.Get())
				}).Style(s.Width(44), s.Font("monospace"), s.FontWeight(s.Bold))
			})
		})

		ui.Show(func() bool { return sc.posMode.Get() == store.PositionCustom }, func() {
			applyCustomXY := func() {
				nx, errX := strconv.Atoi(strings.TrimSpace(sc.customXInput.Peek()))
				ny, errY := strconv.Atoi(strings.TrimSpace(sc.customYInput.Peek()))
				if errX != nil || errY != nil {
					c.Toast(i18n.T("请输入有效的整数 X / Y 屏幕像素坐标", "Enter valid integer X / Y screen pixel coordinates"))
					return
				}
				sc.customX.Set(nx)
				sc.customY.Set(ny)
				_ = sc.cfgStore.Update(func(cfg *store.Config) {
					cfg.PanelPositionMode = store.PositionCustom
					cfg.PanelCustomX = nx
					cfg.PanelCustomY = ny
					cfg.HasCustomPanelPos = true
				})
				if sc.hooks.RepositionPanel != nil {
					sc.hooks.RepositionPanel()
				}
			}

			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
					ui.Text(func() string {
						if i18n.IsZH() {
							return fmt.Sprintf("当前记忆坐标: X = %d, Y = %d", sc.customX.Get(), sc.customY.Get())
						}
						return fmt.Sprintf("Saved coordinates: X = %d, Y = %d", sc.customX.Get(), sc.customY.Get())
					}).Style(s.Grow(1), s.MinWidth(180), s.Font("monospace"), s.FontSize(12), s.TextColor(s.Palette.TextMuted))

					ui.Text("X:").Style(s.Font("monospace"), s.FontSize(12), s.FontWeight(s.Bold))
					ui.TextInput(sc.customXInput).
						Placeholder("X").
						OnSubmit(applyCustomXY).
						Label("Custom X").
						Style(s.Width(84), uikit.SquareControl)

					ui.Text("Y:").Style(s.Font("monospace"), s.FontSize(12), s.FontWeight(s.Bold))
					ui.TextInput(sc.customYInput).
						Placeholder("Y").
						OnSubmit(applyCustomXY).
						Label("Custom Y").
						Style(s.Width(84), uikit.SquareControl)

					uikit.PrimaryButtonSM(i18n.TFunc("应用坐标", "Apply X/Y"), applyCustomXY)
					uikit.SecondaryButtonSM(i18n.TFunc("重置为居中偏上", "Reset to Top Center"), func() {
						_ = sc.cfgStore.Update(func(cfg *store.Config) {
							cfg.PanelOffsetYPct = 22
							cfg.PanelPositionMode = store.PositionTopCenter
							cfg.HasCustomPanelPos = false
						})
						sc.posOffsetYPct.Set(22)
						sc.posMode.Set(store.PositionTopCenter)
						if sc.hooks.RepositionPanel != nil {
							sc.hooks.RepositionPanel()
						}
						c.Toast(i18n.T("已重置主搜索框唤起位置", "Reset summon position to Top Center"))
					})
				})
			})
		})
	}, s.Gap(10))

	// 3. Startup, Focus & Clipboard Policy Card
	uikit.Card(func() {
		ui.Dynamic(func() {
			zh := i18n.IsZH()
			title := "Startup, Focus & Clipboard Policy"
			if zh {
				title = "启动、失焦隐藏与剪贴板策略"
			}
			uikit.SectionHeader(uikit.IconBolt, title, "", nil)
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Row().Style(s.Grow(1), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(i18n.TFunc("程序启动时静默驻留托盘（不弹出单行搜索框）", "Silent Tray Startup (Do Not Show Search Bar on Launch)")).Style(s.FontSize(12.5))
				uikit.InfoHelpPopover("Startup", i18n.TFunc(
					"默认关闭：启动时仅展示折叠的单行搜索条而不展开候选面板；开启后启动完全隐藏到托盘。",
					"When off, startup shows only the collapsed single-line bar; turn on to start hidden in tray.",
				))
			})
			uikit.ToggleSwitch(sc.silentStartup, "Silent Startup", "", nil)
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text(i18n.TFunc("失去焦点时自动隐藏主悬浮框", "Auto-Hide Main Panel When Focus Is Lost")).Style(s.Grow(1), s.FontSize(12.5))
			uikit.ToggleSwitch(sc.hideBlur, "Hide on Blur", "", nil)
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text(i18n.TFunc("登录系统时开机自启", "Launch Automatically at System Login")).Style(s.Grow(1), s.FontSize(12.5))
			uikit.ToggleSwitch(sc.openLogin, "Open at Login", "", nil)
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text(i18n.TFunc("自动感知并挂载新近剪贴板内容", "Auto-Attach Recent Clipboard Context")).Style(s.Grow(1), s.FontSize(12.5))
			ui.SelectNamed(sc.autoClip, []string{"0", "3", "5", "10", "30"}, func(v string) string {
				zh := i18n.IsZH()
				if v == "0" {
					if zh {
						return "关闭"
					}
					return "Disabled"
				}
				if zh {
					return v + " 秒内"
				}
				return v + " seconds"
			}).Label("Auto-Attach Clipboard").Style(s.Width(150), uikit.SquareControl)
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text(i18n.TFunc("剪贴板历史最大保留条数", "Clipboard History Retention Limit")).Style(s.Grow(1), s.FontSize(12.5))
			ui.Select(sc.maxClip, []string{"50", "100", "200", "500"}).Label("Clipboard Capacity").Style(s.Width(150), uikit.SquareControl)
		})
	}, s.Gap(10))
}

func (sc *SettingsController) renderShortcutsPage(c *ui.Context) {
	ui.Text(i18n.TFunc(
		"按下呼出快捷键可唤起主搜索框，已唤起状态下再次按下同一组合键即可立即关闭。点击右侧录制框可直接录制新热键（Backspace 清除）。",
		"Press the summon shortcut once to open the search bar, and press it again to close. Click any recorder box to bind.",
	)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))

	if sc.hooks.PortalHotkeyNoteSig != nil {
		ui.Show(func() bool { return sc.hooks.PortalHotkeyNoteSig.Get() != "" }, func() {
			uikit.Card(func() {
				ui.Text(sc.hooks.PortalHotkeyNoteSig.Get).Style(s.FontSize(11.5), s.TextColor(s.Palette.Warning))
			}, s.BorderColor(s.Palette.Warning))
		})
	} else if sc.hooks.PortalHotkeyNote != nil {
		if note := sc.hooks.PortalHotkeyNote(); note != "" {
			uikit.Card(func() {
				ui.Text(note).Style(s.FontSize(11.5), s.TextColor(s.Palette.Warning))
			}, s.BorderColor(s.Palette.Warning))
		}
	}

	ui.Dynamic(func() {
		bindings := map[string]string{}
		if a := sc.mainKey.Get().Accelerator(); a != "" {
			bindings["main"] = a
		}
		if a := sc.superKey.Get().Accelerator(); a != "" {
			bindings["super"] = a
		}
		for _, dt := range directHotkeyTargets {
			if sig := sc.toolKeys[dt.Code]; sig != nil {
				if a := sig.Get().Accelerator(); a != "" {
					bindings[dt.Code] = a
				}
			}
		}
		if conflicts := keymap.DetectConflicts(bindings); len(conflicts) > 0 {
			uikit.InlineAlert(i18n.T("检测到快捷键冲突: ", "Shortcut conflict detected: ")+strings.Join(conflicts, "; "), true)
		}
	})

	uikit.Card(func() {
		ui.Dynamic(func() {
			uikit.SectionHeader(uikit.IconBolt, i18n.T("核心呼出 / 关闭热键", "Core Summon / Close Hotkeys"), "", nil)
		})

		sc.renderRecorderRow(
			"呼出 / 再次按下关闭主搜索框", "Summon / Close Main Search Bar",
			sc.mainKey,
			"Alt+Space",
			func(accel string) {
				if sc.hooks.RebindMainHotkey != nil {
					if err := sc.hooks.RebindMainHotkey(accel); err != nil {
						c.Toast(formatShortcutError(err))
						return
					}
				}
				_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.MainShortcut = accel })
				c.Toast(i18n.T("已更新主搜索栏快捷键: ", "Updated Main Launcher shortcut: ") + accel)
			},
		)

		sc.renderRecorderRow(
			"呼出 / 关闭光标跟随超级面板 (Super Panel)", "Summon / Close Cursor Super Panel",
			sc.superKey,
			"Alt+Shift+C",
			func(accel string) {
				if sc.hooks.RebindSuperHotkey != nil {
					if err := sc.hooks.RebindSuperHotkey(accel); err != nil {
						c.Toast(formatShortcutError(err))
						return
					}
				}
				_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.SuperPanelShortcut = accel })
				c.Toast(i18n.T("已更新超级面板快捷键", "Updated Super Panel shortcut"))
			},
		)
	}, s.Gap(10))

	uikit.Card(func() {
		ui.Dynamic(func() {
			uikit.SectionHeader(uikit.IconKey, i18n.T("内建效率工具全局直达热键", "Direct Built-in Tool Global Hotkeys"), "", nil)
		})
		for _, dt := range directHotkeyTargets {
			targetCopy := dt
			sig := sc.toolKeys[targetCopy.Code]
			sc.renderRecorderRow(
				targetCopy.LabelZH, targetCopy.LabelEN,
				sig,
				"",
				func(accel string) {
					if sc.hooks.RebindToolHotkey != nil {
						if err := sc.hooks.RebindToolHotkey(targetCopy.Code, accel); err != nil {
							c.Toast(formatShortcutError(err))
							return
						}
					}
					_ = sc.cfgStore.Update(func(cfg *store.Config) {
						if accel == "" {
							delete(cfg.FeatureShortcuts, targetCopy.Code)
						} else {
							cfg.FeatureShortcuts[targetCopy.Code] = accel
						}
					})
					c.Toast(i18n.T("已保存工具快捷键", "Updated tool hotkey"))
				},
			)
		}
	}, s.Gap(10))
}

func formatShortcutError(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "notallowed") || strings.Contains(msg, "app id is required") || strings.Contains(msg, "desktop entry"):
		return i18n.T(
			"当前桌面环境拒绝注册全局快捷键，请重启应用或在系统「快捷键」设置中为 myL4uncher 授权。",
			"The desktop environment refused global shortcut registration. Restart the app or authorize myL4uncher in System Shortcuts.",
		)
	case strings.Contains(msg, "unsupported") || strings.Contains(msg, "globalshortcuts"):
		return i18n.T(
			"当前桌面会话不支持全局快捷键注册，请在系统设置中绑定命令行唤醒。",
			"This desktop session does not support global shortcut registration. Bind a command shortcut in System Settings instead.",
		)
	default:
		clean := strings.TrimSpace(err.Error())
		for _, prefix := range []string{"mygo: global shortcuts:", "mygo:"} {
			if strings.HasPrefix(strings.ToLower(clean), prefix) {
				clean = strings.TrimSpace(clean[len(prefix):])
			}
		}
		if idx := strings.Index(clean, "GDBus.Error:"); idx >= 0 {
			clean = strings.TrimSpace(clean[:idx])
			clean = strings.TrimRight(clean, ":")
		}
		if clean == "" {
			return i18n.T("快捷键已被占用或无效，请换一个组合键。", "Shortcut is unavailable or invalid. Please try another key combination.")
		}
		return i18n.T("快捷键占用或无效：", "Shortcut unavailable or invalid: ") + clean
	}
}

func (sc *SettingsController) renderRecorderRow(labelZH, labelEN string, sig *ui.Signal[ui.KeyShortcut], defaultAccel string, onCommit func(accel string)) {
	ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(i18n.TFunc(labelZH, labelEN)).Style(s.Grow(1), s.FontSize(12.5))
		ui.DynamicOn(i18n.LangSignal.Get, func(lang string) {
			ph := "点击录制快捷键"
			lbl := labelZH
			if lang == "en-US" {
				ph = "Record Shortcut"
				lbl = labelEN
			}
			rec := ui.ShortcutRecorder(sig).
				Label(lbl).
				Placeholder(ph)
			rec.OnRecording(func(recording bool) {
				if sc.hooks.PauseHotkeys != nil {
					sc.hooks.PauseHotkeys(recording)
				}
			})
			rec.OnChange(func() {
				onCommit(sig.Peek().Accelerator())
			})
			rec.Style(uikit.SquareControl)
		})
		if defaultAccel != "" {
			uikit.SecondaryButtonSM(i18n.TFunc("默认", "Default"), func() {
				if ks, err := ui.ParseKeyShortcut(defaultAccel); err == nil {
					sig.Set(ks)
					onCommit(defaultAccel)
				}
			})
		}
	})
}

func featureMatchesQuery(feat core.FeatureSpec, q string) bool {
	if q == "" {
		return true
	}
	hay := strings.ToLower(feat.Title + " " + feat.TitleZH + " " + feat.Subtitle + " " + feat.SubtitleZH + " " + strings.Join(feat.Keywords, " "))
	return strings.Contains(hay, q)
}

func (sc *SettingsController) renderToolsPage(c *ui.Context) {
	uikit.SearchInput(sc.toolFilter, i18n.TFunc(
		"搜索筛选内建功能名称或关键字…",
		"Filter built-in features or keywords…",
	), nil)

	for _, man := range sc.registry.Manifests() {
		mCopy := man
		for _, feat := range mCopy.Features {
			if sc.featEnabledSig[feat.Code] == nil {
				sig := ui.NewSignal(true)
				sc.featEnabledSig[feat.Code] = sig
				cCopy := feat.Code
				watchChange(sig.Get, func(enabled, _ bool) {
					_ = sc.cfgStore.Update(func(cfg *store.Config) {
						if enabled {
							delete(cfg.DisabledFeatures, cCopy)
						} else {
							cfg.DisabledFeatures[cCopy] = true
						}
					})
				})
			}
			if sc.featPinnedSig[feat.Code] == nil {
				sig := ui.NewSignal(false)
				sc.featPinnedSig[feat.Code] = sig
				cCopy := feat.Code
				watchChange(sig.Get, func(pinned, _ bool) {
					_ = sc.cfgStore.Update(func(cfg *store.Config) {
						cfg.PinnedSuperPanel[cCopy] = pinned
					})
				})
			}
			if sc.featAliasSig[feat.Code] == nil {
				sc.featAliasSig[feat.Code] = ui.NewSignal("")
			}
		}

		ui.Show(func() bool {
			q := strings.ToLower(strings.TrimSpace(sc.toolFilter.Get()))
			for _, feat := range mCopy.Features {
				if featureMatchesQuery(feat, q) {
					return true
				}
			}
			return false
		}, func() {
			uikit.Card(func() {
				ui.Dynamic(func() {
					zh := i18n.IsZH()
					uikit.SectionHeader(mCopy.Icon, mCopy.LocalizedName(zh), mCopy.LocalizedDescription(zh), nil)
				})

				for _, feat := range mCopy.Features {
					fCopy := feat
					enabledSig := sc.featEnabledSig[fCopy.Code]
					pinnedSig := sc.featPinnedSig[fCopy.Code]
					aliasSig := sc.featAliasSig[fCopy.Code]

					ui.Show(func() bool {
						q := strings.ToLower(strings.TrimSpace(sc.toolFilter.Get()))
						return featureMatchesQuery(fCopy, q)
					}, func() {
						ui.Column().Style(
							s.Padding(10, 12),
							s.Radius(0),
							s.Background(s.Palette.Surface),
							s.BorderWidth(1),
							s.BorderColor(s.Palette.Border),
							s.Gap(8),
						).Children(func() {
							ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12)).Children(func() {
								ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
									ui.Text(func() string { return fCopy.LocalizedTitle(i18n.IsZH()) }).Style(s.FontWeight(s.Semibold), s.FontSize(12.5))
									ui.Text(func() string { return fCopy.LocalizedSubtitle(i18n.IsZH()) }).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
								})
								ui.Dynamic(func() {
									zh := i18n.IsZH()
									spLabel, enLabel := "Super Panel", "Enabled"
									if zh {
										spLabel, enLabel = "超级面板", "启用"
									}
									uikit.ToggleSwitch(pinnedSig, "Super Panel "+fCopy.Code, spLabel, nil)
									uikit.ToggleSwitch(enabledSig, "Enable "+fCopy.Code, enLabel, nil)
								})
							})

							ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
								ui.Text(i18n.TFunc("自定义触发词:", "Custom Aliases:")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
								ui.TextInput(aliasSig).
									Placeholder(i18n.TFunc("多个关键字用逗号分隔（如 j, 格式化）…", "Comma-separated keywords (e.g. fmt, j)…")).
									OnSubmit(func() {
										saveAliases(sc.cfgStore, fCopy.Code, aliasSig.Peek())
										c.Toast(i18n.T("已保存触发词", "Saved aliases"))
									}).
									Label("Aliases for "+fCopy.Code).
									Style(s.Grow(1), uikit.SquareControl)
								uikit.SecondaryButtonSM(i18n.TFunc("保存", "Save"), func() {
									saveAliases(sc.cfgStore, fCopy.Code, aliasSig.Peek())
									c.Toast(i18n.T("已保存触发词", "Saved aliases"))
								})
							})
						})
					})
				}
			}, s.Gap(10))
		})
	}
}

func saveAliases(cs *store.ConfigStore, code, raw string) {
	normalized := strings.ReplaceAll(raw, "，", ",")
	var list []string
	for _, part := range strings.Split(normalized, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			list = append(list, trimmed)
		}
	}
	_ = cs.Update(func(cfg *store.Config) {
		if len(list) == 0 {
			delete(cfg.CustomAliases, code)
		} else {
			cfg.CustomAliases[code] = list
		}
	})
}

func (sc *SettingsController) renderBangsPage(c *ui.Context) {
	ui.Text(i18n.TFunc(
		"在主搜索栏输入 `<前缀> <关键词>`（例如 `gh linux` 或 `bd 天气`）即可直接打开默认浏览器搜索。",
		"Type `<prefix> <query>` in the Main Search Bar (e.g. `gh linux` or `g weather`) to search immediately.",
	)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))

	uikit.Card(func() {
		ui.Dynamic(func() {
			uikit.SectionHeader(uikit.IconPlus, i18n.T("新增自定义搜索指令", "Add Custom Web Bang"), "", nil)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.TextInput(sc.bangPrefix).Placeholder(i18n.TFunc("前缀 (如 npm)", "Prefix (e.g. npm)")).Label("Bang prefix").Style(s.Width(120), uikit.SquareControl)
			ui.TextInput(sc.bangName).Placeholder(i18n.TFunc("显示名称", "Display Name")).Label("Bang name").Style(s.Width(150), uikit.SquareControl)
			ui.TextInput(sc.bangURL).Placeholder("https://www.npmjs.com/search?q=%s").Label("Bang URL template").Style(s.Grow(1), uikit.SquareControl)
			uikit.PrimaryButton(i18n.TFunc("添加", "Add"), func() {
				p := strings.TrimSpace(sc.bangPrefix.Peek())
				n := strings.TrimSpace(sc.bangName.Peek())
				u := strings.TrimSpace(sc.bangURL.Peek())
				lowU := strings.ToLower(u)
				if p == "" || n == "" || !strings.Contains(u, "%s") || (!strings.HasPrefix(lowU, "https://") && !strings.HasPrefix(lowU, "http://")) {
					c.Toast(i18n.T("请填写前缀、名称以及包含 %s 的 http(s) URL", "Provide prefix, name, and http(s) URL containing %s"))
					return
				}
				var updatedBangs []store.WebBang
				_ = sc.cfgStore.Update(func(cfg *store.Config) {
					idx := slices.IndexFunc(cfg.WebBangs, func(b store.WebBang) bool { return strings.EqualFold(b.Prefix, p) })
					if idx >= 0 {
						cfg.WebBangs[idx] = store.WebBang{Prefix: p, Name: n, URLTemplate: u}
					} else {
						cfg.WebBangs = append(cfg.WebBangs, store.WebBang{Prefix: p, Name: n, URLTemplate: u})
					}
					updatedBangs = slices.Clone(cfg.WebBangs)
				})
				sc.bangsList.Set(updatedBangs)
				sc.bangPrefix.Set("")
				sc.bangName.Set("")
				sc.bangURL.Set("")
				c.Toast(i18n.T("已保存网页快搜: ", "Saved web bang: ") + p)
			})
		})
	}, s.Gap(8))

	ui.For(sc.bangsList, func(b store.WebBang) string { return b.Prefix + "|" + b.URLTemplate }, func(bCopy store.WebBang) {
		ui.Row().Style(uikit.CardRow).Children(func() {
			uikit.StatusBadge(bCopy.Prefix, components.ToneAccent)
			ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
				ui.Text(bCopy.Name).Style(s.FontSize(12.5), s.FontWeight(s.Semibold))
				ui.Text(bCopy.URLTemplate).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
			uikit.DangerButtonSM(i18n.TFunc("删除", "Remove"), func() {
				var updatedBangs []store.WebBang
				_ = sc.cfgStore.Update(func(cfg *store.Config) {
					cfg.WebBangs = slices.DeleteFunc(cfg.WebBangs, func(x store.WebBang) bool {
						return x.Prefix == bCopy.Prefix && x.URLTemplate == bCopy.URLTemplate
					})
					updatedBangs = slices.Clone(cfg.WebBangs)
				})
				sc.bangsList.Set(updatedBangs)
			})
		})
	})
}

func friendlyInstallFormatLabel(env updater.RuntimeEnv) string {
	zh := i18n.IsZH()
	switch env.Method {
	case updater.InstallDEB:
		if zh {
			return "DEB 软件包"
		}
		return "DEB Package"
	case updater.InstallRPM:
		if zh {
			return "RPM 软件包"
		}
		return "RPM Package"
	case updater.InstallFlatpak:
		if zh {
			return "Flatpak 应用"
		}
		return "Flatpak App"
	case updater.InstallMacApp:
		if zh {
			return "macOS 应用"
		}
		return "macOS App"
	case updater.InstallAppImage:
		return "AppImage"
	case updater.InstallWinSetup:
		if zh {
			return "Windows 安装版"
		}
		return "Windows Installer"
	default:
		if zh {
			return "独立便携版"
		}
		return "Portable Build"
	}
}

func (sc *SettingsController) renderDataAndAboutPage(c *ui.Context) {
	curVer := strings.TrimSpace(sc.hooks.CurrentVersion)
	normVer := "dev"
	if curVer != "" && !strings.EqualFold(curVer, "dev") {
		normVer = "v" + updater.NormalizeVersion(curVer)
	}

	// 1. Software Updates Card (clean two-column Settings layout with header action buttons)
	uikit.Card(func() {
		runApply := func(upd updater.DownloadedUpdate, sudoPass string) {
			sc.updBusy.Set(true)
			sc.updErr.Set(false)
			if sudoPass != "" {
				sc.updStatus.Set(i18n.T("正在授权并安装更新…", "Authorizing and installing update…"))
			} else if updater.RequiresElevation(upd.Env, upd.Format) {
				sc.updStatus.Set(i18n.T("正在请求管理员权限以完成安装（如系统弹窗请点击授权）…", "Requesting administrator permission to install update…"))
			} else {
				sc.updStatus.Set(i18n.T("安装包校验通过，正在应用更新…", "Checksum verified; installing update…"))
			}
			go func() {
				res, aErr := updater.ApplyUpdate(context.Background(), upd, updater.ApplyOptions{
					BinaryName:   updater.DefaultBinaryName,
					SudoPassword: sudoPass,
				})
				c.Post(func() {
					sc.updBusy.Set(false)
					sc.updSudoPass.Set("")
					if aErr != nil {
						if errors.Is(aErr, updater.ErrElevationRequired) {
							sc.updNeedSudo.Set(true)
							sc.updErr.Set(true)
							if sudoPass != "" {
								sc.updStatus.Set(i18n.T("密码验证未通过或权限不足，请重新输入当前系统登录密码。", "Authentication failed or permission was denied. Please re-enter your password."))
							} else {
								sc.updStatus.Set(i18n.T("升级系统目录中的软件包需要管理员授权，请在下方输入系统密码继续。", "Administrator authorization is required to update this installation. Enter your password below."))
							}
							return
						}
						sc.updNeedSudo.Set(false)
						sc.updErr.Set(true)
						sc.updStatus.Set(i18n.T("安装失败：", "Install failed: ") + aErr.Error())
						return
					}
					sc.updNeedSudo.Set(false)
					sc.updDownloaded.Set(nil)
					sc.updErr.Set(false)
					if res.ExternalAsync {
						sc.updStatus.Set(i18n.T("安装向导已启动，正在退出应用以完成升级…", "Installer started; closing application to finish update…"))
						if sc.hooks.QuitApp != nil {
							sc.hooks.QuitApp()
						}
						return
					}
					if res.RelaunchBin != "" && sc.hooks.QuitApp != nil {
						if err := updater.SpawnDetachedRelaunchAfterPIDExit(os.Getpid(), res.RelaunchBin, res.RelaunchArgs); err == nil {
							sc.updStatus.Set(i18n.T("更新已完成，正在自动重启…", "Update complete; restarting automatically…"))
							sc.hooks.QuitApp()
							return
						}
					}
					sc.updStatus.Set(i18n.T("更新安装完成，重新启动应用即可生效。", "Update installed; restart the application to apply."))
				})
			}()
		}

		checkUpdates := func() {
			if sc.updBusy.Peek() {
				return
			}
			ch := updater.NormalizeChannel(sc.updChannel.Peek())
			sc.updBusy.Set(true)
			sc.updErr.Set(false)
			sc.updNeedSudo.Set(false)
			sc.updDownloaded.Set(nil)
			sc.updStatus.Set(i18n.T("正在检查最新版本…", "Checking for latest release…"))
			sc.updDetail.Set("")
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), updater.DefaultTimeout)
				defer cancel()
				res := updater.CheckLatest(ctx, curVer, ch)
				c.Post(func() {
					sc.updBusy.Set(false)
					rCopy := res
					sc.updEnv.Set(res.Env)
					sc.updResult.Set(&rCopy)
					if len(res.Candidates) > 0 {
						sc.updCand.Set(res.Candidates[0])
					} else {
						sc.updCand.Set(updater.CandidateAsset{})
					}
					switch res.Status {
					case updater.StatusUpdateAvailable:
						sc.updErr.Set(false)
						sc.updStatus.Set(fmt.Sprintf(i18n.T("发现新版本 v%s（检查于 %s）", "New version v%s available (checked %s)"), res.LatestVersion, res.CheckedAt))
						if len(res.Candidates) > 0 {
							c0 := res.Candidates[0]
							sc.updDetail.Set(fmt.Sprintf("%s · %s", c0.Asset.Name, updater.FormatByteSize(c0.Asset.Size)))
						}
					case updater.StatusUpToDate:
						sc.updErr.Set(false)
						sc.updStatus.Set(fmt.Sprintf(i18n.T("当前已是最新版本 v%s（检查于 %s）", "You are up to date on v%s (checked %s)"), res.LatestVersion, res.CheckedAt))
					case updater.StatusNoReleaseYet:
						sc.updErr.Set(false)
						sc.updStatus.Set(i18n.T("所选通道暂无可用发布版本", "No published release found on this channel"))
					default:
						sc.updErr.Set(true)
						sc.updStatus.Set(i18n.T("检查更新失败：", "Update check failed: ") + res.ErrorMessage)
					}
				})
			}()
		}

		// Top header row: App badge + Title/Version on left, Release Notes + Check for Updates on right
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Width(s.Fill), s.Wrap(true)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Grow(1), s.MinWidth(240)).Children(func() {
				if bmp := appicon.Bitmap64(); bmp != nil {
					ui.Image(bmp).Style(s.Width(38), s.Height(38), s.Radius(0), s.NoShrink(true))
				}
				ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
						ui.Text("myL4uncher").Style(s.FontSize(14.5), s.FontWeight(s.Bold))
						ui.Box().Style(
							s.Padding(1, 7),
							s.Background(s.Palette.SurfaceHover),
							s.BorderWidth(1),
							s.BorderColor(s.Palette.Border),
						).Children(func() {
							ui.Text(normVer).Style(s.Font("monospace"), s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
						})
						ui.Dynamic(func() {
							env := sc.updEnv.Get()
							_ = i18n.LangSignal.Get()
							ui.Box().Style(
								s.Padding(1, 7),
								s.Background(s.Palette.Surface),
								s.BorderWidth(1),
								s.BorderColor(s.Palette.Border),
							).Children(func() {
								ui.Text(friendlyInstallFormatLabel(env)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
							})
						})
					})
					ui.Text(i18n.TFunc(
						"自动检测、校验并安装官方发布版本更新",
						"Automatically check, verify, and install official software updates",
					)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			})

			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
				uikit.SecondaryButtonSM(i18n.TFunc("发行说明", "Release Notes"), func() {
					url := updater.DefaultReleasesURL
					if r := sc.updResult.Peek(); r != nil && r.HTMLURL != "" {
						url = r.HTMLURL
					}
					_ = desktop.Shell.OpenExternal(url)
				})
				ui.Dynamic(func() {
					if sc.updBusy.Get() {
						uikit.LoadingButtonSM(i18n.T("检查中…", "Working…"))
						return
					}
					uikit.PrimaryButtonSM(i18n.TFunc("检查更新", "Check for Updates"), checkUpdates)
				})
			})
		})

		ui.Divider()

		// Balanced two-column Update Channel setting row
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Width(s.Fill), s.Wrap(true)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(220), s.Gap(2)).Children(func() {
				ui.Text(i18n.TFunc("更新通道", "Update Channel")).Style(s.FontSize(12.5))
				ui.Text(i18n.TFunc(
					"稳定版接收正式发布版本，预览版可提前获取新功能构建",
					"Stable receives verified releases; Pre-release receives early preview builds",
				)).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
			})
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
				ui.Dynamic(func() {
					ch := sc.updChannel.Get()
					zh := i18n.IsZH()
					lblStable, lblPre := "Stable", "Pre-release"
					if zh {
						lblStable, lblPre = "稳定版", "预览版"
					}
					uikit.ChipButton(lblStable, lblStable, ch == string(updater.ChannelStable), func() {
						sc.updChannel.Set(string(updater.ChannelStable))
						_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.UpdateChannel = string(updater.ChannelStable) })
					})
					uikit.ChipButton(lblPre, lblPre, ch == string(updater.ChannelPrerelease), func() {
						sc.updChannel.Set(string(updater.ChannelPrerelease))
						_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.UpdateChannel = string(updater.ChannelPrerelease) })
					})
				})
			})
		})

		// Dynamic inset status / download / package selector / elevation box
		ui.Dynamic(func() {
			msg := sc.updStatus.Get()
			det := sc.updDetail.Get()
			isErr := sc.updErr.Get()
			res := sc.updResult.Get()
			busy := sc.updBusy.Get()
			cand := sc.updCand.Get()
			needSudo := sc.updNeedSudo.Get()
			dl := sc.updDownloaded.Get()

			hasUpdateAction := res != nil && res.Status == updater.StatusUpdateAvailable && cand.Asset.DownloadURL != "" && !busy
			if msg == "" && det == "" && !hasUpdateAction && !needSudo {
				return
			}

			borderCol := s.Palette.Border
			textCol := s.Palette.Text
			if isErr {
				borderCol = s.Palette.Danger
				textCol = s.Palette.Danger
			} else if res != nil && res.Status == updater.StatusUpdateAvailable {
				borderCol = s.Palette.Accent
			}

			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(10, 12),
				s.Gap(8),
				s.Background(s.Palette.Surface),
				s.BorderWidth(1),
				s.BorderColor(borderCol),
			).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Width(s.Fill), s.Wrap(true)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(200), s.Gap(2)).Children(func() {
						if msg != "" {
							ui.Text(msg).Style(s.FontSize(12), s.TextColor(textCol))
						}
						if det != "" {
							ui.Text(det).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						}
					})

					if hasUpdateAction {
						if dl != nil && dl.Asset.Name == cand.Asset.Name {
							uikit.PrimaryButtonSM(i18n.T("重试安装 v"+res.LatestVersion, "Retry Install v"+res.LatestVersion), func() {
								runApply(*dl, "")
							})
						} else {
							uikit.PrimaryButtonSM(i18n.T("立即更新 v"+res.LatestVersion, "Install v"+res.LatestVersion), func() {
								if res.Env.Method == updater.InstallFlatpak {
									sc.updErr.Set(true)
									sc.updStatus.Set(updater.ErrFlatpakManagedUpdate.Error())
									return
								}
								rSnap := *res
								cSnap := cand
								sc.updBusy.Set(true)
								sc.updErr.Set(false)
								sc.updNeedSudo.Set(false)
								sc.updStatus.Set(i18n.T("正在下载 ", "Downloading ") + cSnap.Asset.Name + "…")
								sc.updDlMu.Lock()
								if sc.updDlCancel != nil {
									sc.updDlCancel()
								}
								dlCtx, dlCancel := context.WithTimeout(context.Background(), 15*time.Minute)
								sc.updDlCancel = dlCancel
								sc.updDlMu.Unlock()
								go func() {
									defer dlCancel()
									upd, err := updater.DownloadAndVerify(dlCtx, rSnap, cSnap, func(p updater.DownloadProgress) {
										c.Post(func() {
											if p.Verifying {
												sc.updStatus.Set(i18n.T("正在校验安装包完整性…", "Verifying package integrity…"))
											} else {
												sc.updStatus.Set(fmt.Sprintf(i18n.T("下载进度 %.0f%%（%s / %s）", "Downloading %.0f%% (%s / %s)"), p.Percent, updater.FormatByteSize(p.Downloaded), updater.FormatByteSize(p.Total)))
											}
										})
									})
									if err != nil {
										c.Post(func() {
											sc.updBusy.Set(false)
											sc.updErr.Set(true)
											sc.updStatus.Set(i18n.T("下载或校验失败：", "Download or verification failed: ") + err.Error())
										})
										return
									}
									c.Post(func() {
										updCopy := upd
										sc.updDownloaded.Set(&updCopy)
										runApply(updCopy, "")
									})
								}()
							})
						}
					}
				})

				if res != nil && res.Status == updater.StatusUpdateAvailable && len(res.Candidates) > 1 {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
						ui.Text(i18n.TFunc("安装包格式：", "Package Format:")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
						for _, item := range res.Candidates {
							candCopy := item
							lbl := strings.ToUpper(string(candCopy.Format))
							if candCopy.Recommended {
								lbl += i18n.T(" (推荐)", " (Recommended)")
							}
							active := cand.Asset.Name == candCopy.Asset.Name
							uikit.ChipButton(lbl, candCopy.Asset.Name, active, func() {
								sc.updCand.Set(candCopy)
								sc.updDownloaded.Set(nil)
								sc.updNeedSudo.Set(false)
								sc.updDetail.Set(fmt.Sprintf("%s · %s", candCopy.Asset.Name, updater.FormatByteSize(candCopy.Asset.Size)))
							})
						}
					})
				}

				if needSudo && !busy {
					submitSudo := func() {
						curDL := sc.updDownloaded.Peek()
						pw := sc.updSudoPass.Peek()
						if curDL == nil || pw == "" {
							return
						}
						runApply(*curDL, pw)
					}
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
						ui.Text(i18n.TFunc("系统管理员密码：", "Administrator Password:")).Style(s.FontSize(12), s.TextColor(s.Palette.Warning))
						uikit.PasswordInput(sc.updSudoPass, input.PasswordOptions{
							Placeholder: i18n.T("输入当前用户密码以授权升级", "Enter your password to authorize"),
							Label:       "Administrator password",
							OnSubmit:    submitSudo,
							OuterStyle:  []s.Attr{s.Width(220), s.Background(s.Palette.Background)},
						})
						uikit.PrimaryButtonSM(i18n.TFunc("授权并安装", "Authorize & Install"), submitSudo)
						uikit.SecondaryButtonSM(i18n.TFunc("取消", "Cancel"), func() {
							sc.updNeedSudo.Set(false)
							sc.updSudoPass.Set("")
						})
					})
				}
			})
		})
	}, s.Gap(10))

	// 2. Application Index & Local Storage Card
	uikit.Card(func() {
		ui.Text(func() string {
			cnt := 0
			if sc.hooks.AppCountSig != nil {
				cnt = sc.hooks.AppCountSig.Get()
			} else if sc.hooks.AppCount != nil {
				cnt = sc.hooks.AppCount()
			}
			if i18n.IsZH() {
				return fmt.Sprintf("桌面应用索引库（当前已索引 %d 个本地应用）", cnt)
			}
			return fmt.Sprintf("Application Index (%d applications indexed)", cnt)
		}).Style(uikit.SectionHeading)

		ui.Text(i18n.TFunc("附加应用扫描目录（每行一个路径，支持 ~/）：", "Extra Application Scan Directories (one path per line):")).
			Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		ui.TextArea(sc.extraDirs).
			Label("Extra application directories").
			Placeholder("~/Applications\n~/.local/share/applications").
			Style(s.Height(72), s.Width(s.Fill), uikit.SquareControl)

		ui.Text(i18n.TFunc("排除扫描的应用名称或路径规则（每行一条，支持子串或通配符 *）：", "Excluded Application Patterns (one per line, substring or * glob):")).
			Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		ui.TextArea(sc.excludedApps).
			Label("Excluded application patterns").
			Placeholder("uninstall\n*helper*\n/opt/internal/*").
			Style(s.Height(64), s.Width(s.Fill), uikit.SquareControl)

		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Wrap(true)).Children(func() {
			uikit.PrimaryButtonSM(i18n.TFunc("保存并重建应用索引", "Save & Rebuild Index"), func() {
				var dirs []string
				for _, line := range strings.Split(sc.extraDirs.Peek(), "\n") {
					if d := strings.TrimSpace(line); d != "" {
						dirs = append(dirs, d)
					}
				}
				var excluded []string
				for _, line := range strings.Split(sc.excludedApps.Peek(), "\n") {
					if pat := strings.TrimSpace(line); pat != "" {
						excluded = append(excluded, pat)
					}
				}
				_ = sc.cfgStore.Update(func(cfg *store.Config) {
					cfg.ExtraAppDirs = dirs
					cfg.ExcludedAppPatterns = excluded
				})
				if sc.hooks.ReloadApps != nil {
					sc.hooks.ReloadApps()
				}
				c.Toast(i18n.T("正在后台重建应用索引…", "Rebuilding application index…"))
			})
			uikit.SecondaryButtonSM(i18n.TFunc("清空剪贴板历史", "Clear Clipboard History"), func() {
				if sc.hooks.ClearClipHistory != nil {
					sc.hooks.ClearClipHistory()
					c.Toast(i18n.T("已清空未固定的剪贴板记录", "Cleared unpinned clipboard entries"))
				}
			})
			uikit.SecondaryButtonSM(i18n.TFunc("重置常用排序记录", "Reset Usage History"), func() {
				if sc.hooks.ResetFrecency != nil {
					if err := sc.hooks.ResetFrecency(); err != nil {
						c.Toast(i18n.T("重置失败: ", "Reset failed: ") + err.Error())
					} else {
						c.Toast(i18n.T("已重置常用排序记录", "Cleared usage ranking history"))
					}
				}
			})
			if sc.hooks.OpenDataDir != nil {
				uikit.SecondaryButtonSM(i18n.TFunc("打开数据目录", "Open Data Folder"), sc.hooks.OpenDataDir)
			}
		})
	}, s.Gap(10))

	// 3. Keyboard Shortcuts Quick Reference Card
	uikit.Card(func() {
		ui.Text(i18n.TFunc("快捷操作速查：", "Keyboard Shortcuts Cheat Sheet:")).Style(uikit.SectionHeading)
		shortcuts := []struct {
			keyZH, keyEN string
			descZH       string
			descEN       string
		}{
			{"Alt + Space", "Alt + Space", "唤起主搜索框；已打开时再次按下立即收起", "Summon main search bar; press again while open to dismiss"},
			{"Alt + Shift + C", "Alt + Shift + C", "在鼠标指针旁弹出超级面板，智能匹配当前剪贴板内容", "Open Super Panel at cursor with smart clipboard actions"},
			{"↓ 方向键", "Down Arrow", "搜索框为空时展开已固定与常用工具列表", "Unfold pinned and frequently used built-in tools when empty"},
			{"Cmd/Ctrl + K", "Cmd/Ctrl + K", "打开快捷动作菜单与即时主题切换", "Open quick actions palette and live theme switcher"},
			{"Cmd/Ctrl + D", "Cmd/Ctrl + D", "将当前内联工具分离为独立可调整大小或置顶的窗口", "Detach active inline tool into an independent resizable window"},
			{"拖拽闪电图标", "Drag Bolt Icon", "按住搜索框左侧闪电图标自由拖动位置并自动记忆", "Hold and drag the leading bolt icon to reposition and save"},
		}
		for _, item := range shortcuts {
			it := item
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Box().Style(
					s.Width(128),
					s.NoShrink(true),
					s.Padding(3, 8),
					s.Background(s.Palette.Surface),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
				).Children(func() {
					ui.Text(i18n.TFunc(it.keyZH, it.keyEN)).Style(s.Font("monospace"), s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
				})
				ui.Text(i18n.TFunc(it.descZH, it.descEN)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			})
		}
	}, s.Gap(8))
}
