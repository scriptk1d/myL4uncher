package ui

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/nothing/components"
	"github.com/scriptk1d/nothing/theme"
)

// SettingsHooks provides desktop integration callbacks to the visual Settings Center.
type SettingsHooks struct {
	ApplyTheme          func(mode string)
	RepositionPanel     func()
	PreviewMainPanel    func()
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
}

// SettingsController manages the visual Settings & Built-in Tool Management Center
// built on upstream `github.com/scriptk1d/nothing` components and official MyGo `plugins/glass`.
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
	opacityPct    *ui.Signal[float64] // 10 .. 100
	gaussianBlur  *ui.Signal[bool]
	blurStyle     *ui.Signal[string] // "frosted" | "liquid-glass"
	blurChildren  *ui.Signal[bool]
	posMode       *ui.Signal[string]  // "top-center" | "center" | "cursor" | "custom"
	posOffsetYPct *ui.Signal[float64] // 5 .. 75
	customX       *ui.Signal[int]
	customY       *ui.Signal[int]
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

	suppressLoginWatch bool
	suppressPosWatch   bool
	suppressBlurWatch  bool
}

var directHotkeyTargets = []struct {
	Code    string
	LabelZH string
	LabelEN string
}{
	{"clipboard.history", "剪贴板历史管理器", "Clipboard History"},
	{"notes.scratchpad", "多标签随手记便签", "Quick Scratchpad"},
	{"codec.json", "JSON 格式化工作台", "JSON Workbench"},
	{"codec.diff", "文本与代码 Diff 对比", "Text & Code Diff"},
	{"calc.pad", "智能计算与进制转换", "Calculator Workbench"},
	{"codec.time", "Unix 时间戳转换器", "Timestamp Converter"},
	{"codec.hash", "文件与文本哈希校验", "Hash & Checksum"},
	{"color.convert", "取色与颜色转换器", "Color Picker & Converter"},
	{"color.image_info", "图片分析与主色板提取", "Image Inspector & Palette"},
	{"navigator.files", "本地文件快速浏览", "Quick File Navigator"},
	{"codec.base64", "Base64 编解码", "Base64 Encode / Decode"},
	{"codec.url", "URL 编解码与参数解析", "URL Encode & Query Parser"},
	{"codec.jwt", "JWT 令牌解码器", "JWT Token Decoder"},
	{"codec.uuid", "UUID / NanoID / 随机密码", "UUID & Token Generator"},
	{"codec.regex", "正则表达式实时测试", "Regex Live Tester"},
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
		opacityPct:     ui.NewSignal(math.Round(cfg.WindowOpacity * 100)),
		gaussianBlur:   ui.NewSignal(cfg.GaussianBlur),
		blurStyle:      ui.NewSignal(cfg.BlurStyle),
		blurChildren:   ui.NewSignal(cfg.BlurChildWindows),
		posMode:        ui.NewSignal(cfg.PanelPositionMode),
		posOffsetYPct:  ui.NewSignal(float64(cfg.PanelOffsetYPct)),
		customX:        ui.NewSignal(cfg.PanelCustomX),
		customY:        ui.NewSignal(cfg.PanelCustomY),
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
		bangPrefix:     ui.NewSignal(""),
		bangName:       ui.NewSignal(""),
		bangURL:        ui.NewSignal(""),
		bangsList:      ui.NewSignalFunc(slices.Clone(cfg.WebBangs), nil),
	}
	return sc
}

// SyncPanelCoords updates the displayed custom X/Y coordinates when the user drags the main panel live,
// suppressing posMode watcher re-entry so OnMove cannot trigger a RepositionPanel feedback loop.
func (sc *SettingsController) SyncPanelCoords(mode string, x, y int) {
	if sc == nil {
		return
	}
	sc.suppressPosWatch = true
	sc.posMode.Set(mode)
	sc.customX.Set(x)
	sc.customY.Set(y)
	sc.suppressPosWatch = false
}

// RefreshOpenAtLogin syncs the OS login item state without triggering a redundant SetOpenAtLogin call.
func (sc *SettingsController) RefreshOpenAtLogin() {
	sc.suppressLoginWatch = true
	sc.openLogin.Set(mygo.App.OpenAtLogin())
	sc.suppressLoginWatch = false
}

// View renders the sharp-cornered, reactive two-column Settings & Tool Management window
// modeled on MyGo's official `examples/vibrancy` and `examples/gallery/glass.go`.
func (sc *SettingsController) View() {
	c := ui.Current()
	uikit.ApplyRootSurface(c, false, true)

	sc.installWatchers(c)

	ui.Row().Style(uikit.RootFrameStyle(false, true)).Children(func() {
		// Left Navigation Rail
		ui.Column().
			Style(uikit.SidebarRailStyle()).
			Children(func() {
				ui.Row().Style(s.Padding(4, 8, 10, 8), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Icon(uikit.IconBolt).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.Accent))
					ui.Text("myL4uncher").Style(s.FontSize(13.5), s.FontWeight(s.Bold))
					uikit.StatusBadge("nothing", components.ToneAccent)
				})

				sc.renderNavButton("general", uikit.IconSettings, "常规与外观", "General & Appearance")
				sc.renderNavButton("shortcuts", uikit.IconKey, "全局快捷键", "Global Shortcuts")
				sc.renderNavButton("tools", uikit.IconApps, "内建工具与触发词", "Built-in Tools")
				sc.renderNavButton("bangs", uikit.IconGlobe, "网页快搜 (Bangs)", "Web Search Bangs")
				sc.renderNavButton("data", uikit.IconFolder, "索引与关于", "Index & About")
			})

		// Right Content Pane with official MyGo floating `glass.Glass` / `glass.ScrollEdge` header over `ScrollView`.
		ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
			ui.ScrollView().
				Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(68, 24, 20, 24)).
				ScrollbarInsets(s.Pad(60, 0, 0, 0)).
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
							case "data":
								sc.renderDataAndAboutPage(c)
							default:
								sc.renderGeneralPage(c)
							}
						})
					})
				})

			// Official MyGo scroll-edge mask (`examples/gallery/glass.go:72-86`) so scrolled cards
			// fade cleanly before reaching the top window edge above the floating glass bar.
			ui.Box().
				Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(62)).
				IgnoreInput(true).
				Material(glass.ScrollEdge{})

			// Floating header bar over scrolling content (`examples/gallery/glass.go:14, 86`).
			ui.Row().
				Style(
					s.Position(s.Absolute),
					s.Top(12),
					s.Left(24),
					s.Right(24),
					s.Height(42),
					s.Padding(0, 14),
					s.Direction(s.Horizontal),
					s.Align(s.Center),
					s.Gap(10),
					s.Radius(0),
				).
				MaterialFunc(func() ui.Material {
					return uikit.FloatingBarMaterial(true)
				}).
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
		})
	})
}

func (sc *SettingsController) renderNavButton(key string, icon *ui.SVG, zh, en string) {
	ui.ButtonBase().
		Label(en).
		OnClick(func() { sc.section.Set(key) }).
		Style(s.Dynamic(func() s.Attr {
			active := sc.section.Get() == key
			liquid := active && uikit.IsLiquidGlassActive(true)
			bg := s.Transparent
			fg := s.Palette.TextMuted
			border := s.Transparent
			weight := s.Regular
			if liquid {
				fg = s.Palette.AccentText
				weight = s.Semibold
			} else if active {
				bg = s.Palette.SurfaceHover
				fg = s.Palette.Accent
				border = s.Palette.Accent
				weight = s.Semibold
			}
			attrs := []s.Attr{
				s.Direction(s.Horizontal),
				s.Width(s.Fill),
				s.Height(34),
				s.Padding(0, 10),
				s.Gap(8),
				s.Align(s.Center),
				s.Radius(0),
				s.Background(bg),
				s.BorderWidth(0, 0, 0, 2),
				s.BorderColor(border),
				s.TextColor(fg),
				s.FontWeight(weight),
				s.Cursor(s.CursorPointer),
			}
			if !liquid {
				attrs = append(attrs, s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)))
			}
			return s.Of(attrs...)
		})).
		MaterialFunc(func() ui.Material {
			if sc.section.Get() == key {
				return uikit.SelectedRowMaterial(true)
			}
			return nil
		}).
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
		fn(cur, prev)
	})
}

func (sc *SettingsController) installWatchers(c *ui.Context) {
	watchChange(sc.langMode.Get, func(lang, _ string) {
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

	watchChange(sc.opacityPct.Get, func(pct, _ float64) {
		if sc.suppressBlurWatch {
			return
		}
		op := max(0.10, min(1.0, pct/100.0))
		uikit.OpacitySignal.Set(op)
		_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.WindowOpacity = op })
	})

	watchChange(sc.gaussianBlur.Get, func(val, _ bool) {
		if sc.suppressBlurWatch {
			return
		}
		uikit.GaussianBlurSignal.Set(val)
		_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.GaussianBlur = val })
	})

	watchChange(sc.blurStyle.Get, func(style, _ string) {
		if style == "" {
			return
		}
		uikit.BlurStyleSignal.Set(style)
		sc.suppressBlurWatch = true
		if style == store.BlurStyleLiquidGlass {
			if !sc.gaussianBlur.Peek() {
				sc.gaussianBlur.Set(true)
				uikit.GaussianBlurSignal.Set(true)
			}
			if sc.opacityPct.Peek() >= 99 {
				sc.opacityPct.Set(72)
				uikit.OpacitySignal.Set(0.72)
			}
		}
		sc.suppressBlurWatch = false
		_ = sc.cfgStore.Update(func(cfg *store.Config) {
			cfg.BlurStyle = style
			if style == store.BlurStyleLiquidGlass {
				cfg.GaussianBlur = true
				if cfg.WindowOpacity >= 0.99 {
					cfg.WindowOpacity = 0.72
				}
			}
		})
	})

	watchChange(sc.blurChildren.Get, func(val, _ bool) {
		uikit.BlurChildWindowsSignal.Set(val)
		_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.BlurChildWindows = val })
	})

	watchChange(sc.posMode.Get, func(mode, _ string) {
		if sc.suppressPosWatch {
			return
		}
		_ = sc.cfgStore.Update(func(cfg *store.Config) {
			cfg.PanelPositionMode = mode
			if mode != store.PositionCustom {
				cfg.HasCustomPanelPos = false
			}
		})
		if sc.hooks.RepositionPanel != nil {
			sc.hooks.RepositionPanel()
		}
	})

	watchChange(sc.posOffsetYPct.Get, func(pct, _ float64) {
		v := max(5, min(75, int(math.Round(pct))))
		_ = sc.cfgStore.Update(func(cfg *store.Config) {
			cfg.PanelOffsetYPct = v
			if cfg.PanelPositionMode == store.PositionCustom {
				cfg.PanelPositionMode = store.PositionTopCenter
				cfg.HasCustomPanelPos = false
				sc.suppressPosWatch = true
				sc.posMode.Set(store.PositionTopCenter)
				sc.suppressPosWatch = false
			}
		})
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
	// 1. Language, `nothing` OKLab Theme, Opacity & Official MyGo `plugins/glass` Card
	uikit.Card(func() {
		ui.Dynamic(func() {
			zh := i18n.IsZH()
			title, sub := "Language, nothing OKLab Theme & Official MyGo Glass", "Powered by github.com/scriptk1d/nothing & github.com/egoist/mygo/plugins/glass"
			if zh {
				title, sub = "语言、nothing OKLab 主题与 MyGo 官方液态玻璃", "基于 github.com/scriptk1d/nothing 配色引擎与 MyGo 官方 plugins/glass"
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
			ui.Text(i18n.TFunc("OKLab 配色方案 (nothing 主题库)", "OKLab Color Scheme (nothing)")).Style(s.Grow(1), s.MinWidth(160), s.FontSize(12.5))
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
			ui.Text(i18n.TFunc("界面缩放比例 (UI Zoom)", "Interface Zoom Scale")).Style(s.Grow(1), s.MinWidth(150), s.FontSize(12.5))
			ui.SelectNamed(sc.zoomPct, []string{"80", "90", "100", "110", "125", "150"}, func(v string) string {
				p, _ := strconv.Atoi(v)
				return components.FormatZoomMultiplier(p)
			}).Label("UI Zoom").Style(s.Width(160), uikit.SquareControl)
		})

		ui.Divider()

		// Live Window Opacity Slider
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Row().Style(s.Grow(1), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(i18n.TFunc("窗口背景不透明度（透明效果）", "Window Background Opacity")).Style(s.FontSize(12.5))
				uikit.InfoHelpPopover("Opacity", i18n.TFunc(
					"拖动滑块实时调节窗口背景透光度 (10% - 100%)，弹出下拉菜单始终保持高对比不透明以确保清晰可读。",
					"Adjust window backdrop translucency (10% - 100%) while dropdown menus remain crisp and opaque.",
				))
			})
			ui.Slider(sc.opacityPct, 10, 100).Label("Window Opacity").Style(s.Width(180))
			ui.Text(func() string {
				return fmt.Sprintf("%.0f%%", sc.opacityPct.Get())
			}).Style(s.Width(44), s.Font("monospace"), s.FontWeight(s.Bold))
		})

		// Gaussian Blur / Vibrancy Switch
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Row().Style(s.Grow(1), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(i18n.TFunc("启用背景毛玻璃与材质 (Vibrancy & Blur)", "Enable Vibrancy & Glass Blur")).Style(s.FontSize(12.5))
				uikit.InfoHelpPopover("Gaussian Blur", i18n.TFunc(
					"直接使用 MyGo 官方窗口 Vibrancy (VibrancyGlass / VibrancyHUD) 与 plugins/glass 原生着色器渲染。",
					"Uses MyGo's official window Vibrancy (VibrancyGlass / VibrancyHUD) and plugins/glass native shaders.",
				))
			})
			uikit.ToggleSwitch(sc.gaussianBlur, "Gaussian Blur", "", nil)
		})

		// Glass Material Selector (Frosted Blur vs Official MyGo Liquid Glass)
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Row().Style(s.Grow(1), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(i18n.TFunc("玻璃材质风格 (MyGo plugins/glass)", "Glass Material Style (MyGo plugins/glass)")).Style(s.FontSize(12.5))
				uikit.InfoHelpPopover("Glass Style", i18n.TFunc(
					"直接使用 MyGo 官方 plugins/glass.Glass (macOS 26/27 NSGlassEffectView 同款着色器) 或 plugins/glass.ScrollEdge / Blur。",
					"Directly uses MyGo's official plugins/glass.Glass shader or plugins/glass.ScrollEdge / Blur.",
				))
			})
			ui.Dynamic(func() {
				zh := i18n.IsZH()
				cur := sc.blurStyle.Get()
				lblFrosted, lblLiquid := "Frosted Blur", "Liquid Glass"
				if zh {
					lblFrosted, lblLiquid = "标准毛玻璃", "官方液态玻璃"
				}
				uikit.ChipButton(lblFrosted, lblFrosted, cur != store.BlurStyleLiquidGlass, func() { sc.blurStyle.Set(store.BlurStyleFrosted) })
				uikit.ChipButton(lblLiquid, lblLiquid, cur == store.BlurStyleLiquidGlass, func() { sc.blurStyle.Set(store.BlurStyleLiquidGlass) })
			})
		})

		// Official MyGo `plugins/glass` Interactive Preview Stage
		uikit.RenderLiquidGlassPreview(i18n.IsZH)

		// Sync Child Windows Switch
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text(i18n.TFunc("对设置中心与独立分离窗口同步启用透明模糊", "Apply Transparency & Glass to Settings / Detached Windows")).
				Style(s.Grow(1), s.FontSize(12.5))
			uikit.ToggleSwitch(sc.blurChildren, "Blur Child Windows", "", nil)
		})
	}, s.Gap(10))

	// 2. Summon Position & Drag Memory Card
	uikit.Card(func() {
		ui.Dynamic(func() {
			zh := i18n.IsZH()
			title, sub := "Summon Position & Drag Memory", "Drag the lightning icon on the search bar or pick a preset below"
			if zh {
				title, sub = "主搜索框唤起位置调节", "可直接按住主搜索框左侧闪电图标拖动（自动记忆），或使用下方位置预设与高度滑块"
			}
			uikit.SectionHeader(uikit.IconDisplay, title, sub, func() {
				if sc.hooks.PreviewMainPanel != nil {
					lbl := "Show & Preview"
					if zh {
						lbl = "显示主框预览"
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
				lblTop, lblCenter, lblCursor, lblCustom := "Top Center", "Screen Center", "Near Cursor", "Custom Dragged"
				if zh {
					lblTop, lblCenter, lblCursor, lblCustom = "居中偏上", "屏幕正中", "跟随鼠标位置", "自定义拖拽记忆"
				}
				uikit.ChipButton(lblTop, lblTop, cur == store.PositionTopCenter, func() { sc.posMode.Set(store.PositionTopCenter) })
				uikit.ChipButton(lblCenter, lblCenter, cur == store.PositionCenter, func() { sc.posMode.Set(store.PositionCenter) })
				uikit.ChipButton(lblCursor, lblCursor, cur == store.PositionCursor, func() { sc.posMode.Set(store.PositionCursor) })
				uikit.ChipButton(lblCustom, lblCustom, cur == store.PositionCustom, func() { sc.posMode.Set(store.PositionCustom) })
			})
		})

		ui.Show(func() bool { return sc.posMode.Get() == store.PositionTopCenter }, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12)).Children(func() {
				ui.Text(i18n.TFunc("屏幕顶部垂直偏移比例 (5% - 75%)", "Vertical Offset from Top (5% - 75%)")).Style(s.Grow(1), s.FontSize(12.5))
				ui.Slider(sc.posOffsetYPct, 5, 75).Label("Vertical Position").Style(s.Width(180))
				ui.Text(func() string {
					return fmt.Sprintf("%.0f%%", sc.posOffsetYPct.Get())
				}).Style(s.Width(44), s.Font("monospace"), s.FontWeight(s.Bold))
			})
		})

		ui.Show(func() bool { return sc.posMode.Get() == store.PositionCustom }, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text(func() string {
					if i18n.IsZH() {
						return fmt.Sprintf("当前记忆坐标: X = %d, Y = %d（按住搜索框闪电图标拖动可随时微调）", sc.customX.Get(), sc.customY.Get())
					}
					return fmt.Sprintf("Saved coordinates: X = %d, Y = %d (drag bolt icon on search bar to adjust)", sc.customX.Get(), sc.customY.Get())
				}).Style(s.Grow(1), s.Font("monospace"), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
				uikit.SecondaryButtonSM(i18n.TFunc("重置为居中偏上", "Reset to Top Center"), func() {
					sc.posOffsetYPct.Set(22)
					sc.posMode.Set(store.PositionTopCenter)
					c.Toast(i18n.T("已重置主搜索框唤起位置", "Reset summon position to Top Center"))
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
						c.Toast(i18n.T("快捷键占用或无效: ", "Shortcut error: ") + err.Error())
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
						c.Toast(i18n.T("快捷键占用或无效: ", "Shortcut error: ") + err.Error())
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
							c.Toast(i18n.T("快捷键冲突: ", "Shortcut error: ") + err.Error())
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

func (sc *SettingsController) renderToolsPage(c *ui.Context) {
	uikit.SearchInput(sc.toolFilter, i18n.TFunc(
		"搜索筛选内建功能名称或关键字…",
		"Filter built-in features or keywords…",
	), nil)

	ui.Dynamic(func() {
		zh := i18n.IsZH()
		q := strings.ToLower(strings.TrimSpace(sc.toolFilter.Get()))

		for _, man := range sc.registry.Manifests() {
			mCopy := man
			var matchedFeatures []core.FeatureSpec
			for _, feat := range mCopy.Features {
				if q == "" {
					matchedFeatures = append(matchedFeatures, feat)
					continue
				}
				hay := strings.ToLower(feat.Title + " " + feat.TitleZH + " " + feat.Subtitle + " " + feat.SubtitleZH + " " + strings.Join(feat.Keywords, " "))
				if strings.Contains(hay, q) {
					matchedFeatures = append(matchedFeatures, feat)
				}
			}
			if len(matchedFeatures) == 0 {
				continue
			}

			uikit.Card(func() {
				uikit.SectionHeader(mCopy.Icon, mCopy.LocalizedName(zh), mCopy.LocalizedDescription(zh), nil)

				for _, feat := range matchedFeatures {
					fCopy := feat
					enabledSig := sc.featEnabledSig[fCopy.Code]
					pinnedSig := sc.featPinnedSig[fCopy.Code]
					aliasSig := sc.featAliasSig[fCopy.Code]
					if enabledSig == nil {
						enabledSig = ui.NewSignal(true)
						sc.featEnabledSig[fCopy.Code] = enabledSig
					}
					if pinnedSig == nil {
						pinnedSig = ui.NewSignal(false)
						sc.featPinnedSig[fCopy.Code] = pinnedSig
					}
					if aliasSig == nil {
						aliasSig = ui.NewSignal("")
						sc.featAliasSig[fCopy.Code] = aliasSig
					}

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
								ui.Text(fCopy.LocalizedTitle(zh)).Style(s.FontWeight(s.Semibold), s.FontSize(12.5))
								ui.Text(fCopy.LocalizedSubtitle(zh)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
							})
							spLabel := "Super Panel"
							enLabel := "Enabled"
							if zh {
								spLabel = "超级面板"
								enLabel = "启用"
							}
							uikit.ToggleSwitch(pinnedSig, "Super Panel "+fCopy.Code, spLabel, nil)
							uikit.ToggleSwitch(enabledSig, "Enable "+fCopy.Code, enLabel, nil)
						})

						ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
							aliasLbl := "Custom Aliases:"
							saveLbl := "Save"
							ph := "Comma-separated keywords (e.g. fmt, j)…"
							if zh {
								aliasLbl = "自定义触发词:"
								saveLbl = "保存"
								ph = "多个关键字用逗号分隔（如 j, 格式化）…"
							}
							ui.Text(aliasLbl).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
							ui.TextInput(aliasSig).
								Placeholder(ph).
								OnSubmit(func() {
									saveAliases(sc.cfgStore, fCopy.Code, aliasSig.Peek())
									c.Toast(i18n.T("已保存触发词", "Saved aliases"))
								}).
								Label("Aliases for "+fCopy.Code).
								Style(s.Grow(1), uikit.SquareControl)
							uikit.SecondaryButtonSM(saveLbl, func() {
								saveAliases(sc.cfgStore, fCopy.Code, aliasSig.Peek())
								c.Toast(i18n.T("已保存触发词", "Saved aliases"))
							})
						})
					})
				}
			}, s.Gap(10))
		}
	})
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
		"在主搜索栏输入 `<前缀> <关键词>`（例如 `gh mygo` 或 `bd 天气`）即可直接调用默认浏览器检索。",
		"Type `<prefix> <query>` in the Main Search Bar (e.g. `gh mygo` or `g golang`) to search immediately.",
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
				if p == "" || n == "" || !strings.Contains(u, "%s") {
					c.Toast(i18n.T("请填写前缀、名称以及包含 %s 的 URL", "Provide prefix, name, and URL containing %s"))
					return
				}
				_ = sc.cfgStore.Update(func(cfg *store.Config) {
					idx := slices.IndexFunc(cfg.WebBangs, func(b store.WebBang) bool { return strings.EqualFold(b.Prefix, p) })
					if idx >= 0 {
						cfg.WebBangs[idx] = store.WebBang{Prefix: p, Name: n, URLTemplate: u}
					} else {
						cfg.WebBangs = append(cfg.WebBangs, store.WebBang{Prefix: p, Name: n, URLTemplate: u})
					}
					sc.bangsList.Set(slices.Clone(cfg.WebBangs))
				})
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
				_ = sc.cfgStore.Update(func(cfg *store.Config) {
					cfg.WebBangs = slices.DeleteFunc(cfg.WebBangs, func(x store.WebBang) bool {
						return x.Prefix == bCopy.Prefix && x.URLTemplate == bCopy.URLTemplate
					})
					sc.bangsList.Set(slices.Clone(cfg.WebBangs))
				})
			})
		})
	})
}

func (sc *SettingsController) renderDataAndAboutPage(c *ui.Context) {
	uikit.Card(func() {
		ui.Text(func() string {
			count := 0
			if sc.hooks.AppCountSig != nil {
				count = sc.hooks.AppCountSig.Get()
			} else if sc.hooks.AppCount != nil {
				count = sc.hooks.AppCount()
			}
			if i18n.IsZH() {
				return fmt.Sprintf("本地应用程序索引（当前已索引 %d 款应用）", count)
			}
			return fmt.Sprintf("Application Index (%d applications indexed)", count)
		}).Style(uikit.SectionHeading)

		ui.Text(i18n.TFunc("附加应用扫描目录（每行一个路径，支持 ~/）：", "Extra Application Scan Directories (one path per line):")).
			Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		ui.TextArea(sc.extraDirs).
			Label("Extra application directories").
			Placeholder("~/Applications\n~/.local/share/applications").
			Style(s.Height(76), s.Width(s.Fill), uikit.SquareControl)

		ui.Text(i18n.TFunc("排除扫描的应用名称或路径规则（每行一条，支持子串或通配符 *）：", "Excluded Application Patterns (one per line, substring or * glob):")).
			Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		ui.TextArea(sc.excludedApps).
			Label("Excluded application patterns").
			Placeholder("uninstall\n*helper*\n/opt/internal/*").
			Style(s.Height(68), s.Width(s.Fill), uikit.SquareControl)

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
			uikit.SecondaryButtonSM(i18n.TFunc("重置使用频率权重", "Reset Frecency"), func() {
				if sc.hooks.ResetFrecency != nil {
					_ = sc.hooks.ResetFrecency()
					c.Toast(i18n.T("已重置历史排序权重", "Reset frecency usage scores"))
				}
			})
			if sc.hooks.OpenDataDir != nil {
				uikit.SecondaryButtonSM(i18n.TFunc("打开数据目录", "Open Data Folder"), sc.hooks.OpenDataDir)
			}
		})
	}, s.Gap(10))

	uikit.Card(func() {
		uikit.SectionHeader(uikit.IconBolt, "myL4uncher", "Powered by MyGo + github.com/scriptk1d/nothing", nil)
		ui.Text(i18n.TFunc(
			"100% 纯 Go + MyGo 原生 GPU 渲染 (mygo/ui, CGO_ENABLED=0) + scriptk1d/nothing 组件体系的跨平台生产力启动器，零 WebView 依赖。",
			"Cross-platform native GPU productivity launcher built in 100% pure Go on MyGo (mygo/ui, CGO_ENABLED=0) and scriptk1d/nothing.",
		)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.Divider()
		ui.Text(i18n.TFunc("快捷操作速查：", "Keyboard Shortcuts Cheat Sheet:")).Style(uikit.SectionHeading)
		ui.Text(i18n.TFunc("• Alt + Space：唤起主搜索框；已打开时再次按下立即关闭", "• Alt + Space: Summon search bar; press again while open to dismiss")).Style(s.FontSize(12))
		ui.Text(i18n.TFunc("• 按住搜索框左侧闪电图标拖动：自由调整唤起显示位置并自动记忆", "• Drag lightning bolt icon: Freely move and remember summon position")).Style(s.FontSize(12))
		ui.Text(i18n.TFunc("• ↓ (空输入时)：展开常用与最近使用的内建工具列表", "• Down Arrow (when empty): Unfold pinned and recent tools")).Style(s.FontSize(12))
		ui.Text(i18n.TFunc("• Cmd/Ctrl + K：打开动作面板与 nothing 实时主题切换器", "• Cmd/Ctrl + K: Open action palette & live nothing theme switcher")).Style(s.FontSize(12))
		ui.Text(i18n.TFunc("• Cmd/Ctrl + D：将当前内联工具分离为独立可缩放/置顶窗口", "• Cmd/Ctrl + D: Detach active inline tool into an independent resizable window")).Style(s.FontSize(12))
	}, s.Gap(8))
}
