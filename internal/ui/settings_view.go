package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
)

// SettingsHooks provides desktop integration callbacks to the visual Settings Center.
type SettingsHooks struct {
	ApplyTheme        func(mode string)
	RebindMainHotkey  func(accel string) error
	RebindSuperHotkey func(accel string) error
	RebindToolHotkey  func(featureCode, accel string) error
	PauseHotkeys      func(paused bool)
	ReloadApps        func()
	AppCount          func() int
	ResetFrecency     func() error
	SetMaxClipItems   func(maxItems int)
}

// SettingsController manages the visual Settings & Built-in Tool Management Center.
type SettingsController struct {
	cfgStore *store.ConfigStore
	registry *core.Registry
	hooks    SettingsHooks

	section *ui.Signal[string]

	// General signals
	themeSeg   *ui.Signal[int] // 0: system, 1: light, 2: dark
	vibrancy   *ui.Signal[bool]
	hideBlur   *ui.Signal[bool]
	openLogin  *ui.Signal[bool]
	autoClip   *ui.Signal[string]
	maxClip    *ui.Signal[string]
	extraDirs  *ui.Signal[string]

	// Shortcut signals
	mainKey  *ui.Signal[ui.KeyShortcut]
	superKey *ui.Signal[ui.KeyShortcut]
	toolKeys map[string]*ui.Signal[ui.KeyShortcut]

	// New Web Bang inputs
	bangPrefix *ui.Signal[string]
	bangName   *ui.Signal[string]
	bangURL    *ui.Signal[string]
	bangsList  *ui.Signal[[]store.WebBang]
}

var directHotkeyTargets = []struct {
	Code  string
	Label string
}{
	{"clipboard.history", "Clipboard History"},
	{"notes.scratchpad", "Quick Scratchpad"},
	{"codec.json", "JSON Workbench"},
	{"calc.pad", "Calculator Workbench"},
	{"codec.time", "Timestamp Converter"},
}

// NewSettingsController initializes reactive signals from ConfigStore.
func NewSettingsController(cfgStore *store.ConfigStore, registry *core.Registry, hooks SettingsHooks) *SettingsController {
	cfg := cfgStore.Get()
	themeIdx := 0
	if cfg.ThemeMode == "light" {
		themeIdx = 1
	} else if cfg.ThemeMode == "dark" {
		themeIdx = 2
	}

	mainParsed, _ := ui.ParseKeyShortcut(cfg.MainShortcut)
	superParsed, _ := ui.ParseKeyShortcut(cfg.SuperPanelShortcut)

	tKeys := map[string]*ui.Signal[ui.KeyShortcut]{}
	for _, dt := range directHotkeyTargets {
		ks, _ := ui.ParseKeyShortcut(cfg.FeatureShortcuts[dt.Code])
		tKeys[dt.Code] = ui.NewSignal(ks)
	}

	return &SettingsController{
		cfgStore:   cfgStore,
		registry:   registry,
		hooks:      hooks,
		section:    ui.NewSignal("general"),
		themeSeg:   ui.NewSignal(themeIdx),
		vibrancy:   ui.NewSignal(cfg.Vibrancy),
		hideBlur:   ui.NewSignal(cfg.HideOnBlur),
		openLogin:  ui.NewSignal(false),
		autoClip:   ui.NewSignal(strconv.Itoa(cfg.AutoAttachClipboardSec)),
		maxClip:    ui.NewSignal(strconv.Itoa(cfg.ClipboardMaxItems)),
		extraDirs:  ui.NewSignal(strings.Join(cfg.ExtraAppDirs, "\n")),
		mainKey:    ui.NewSignal(mainParsed),
		superKey:   ui.NewSignal(superParsed),
		toolKeys:   tKeys,
		bangPrefix: ui.NewSignal(""),
		bangName:   ui.NewSignal(""),
		bangURL:    ui.NewSignal(""),
		bangsList:  ui.NewSignalFunc(slices.Clone(cfg.WebBangs), nil),
	}
}

// RefreshOpenAtLogin syncs the OS login item checkbox state when opened in a live app.
func (sc *SettingsController) RefreshOpenAtLogin() {
	sc.openLogin.Set(mygo.App.OpenAtLogin())
}

// View renders the two-column Settings & Tool Management window.
func (sc *SettingsController) View() {
	c := ui.Current()

	ui.Row().Style(uikit.PageFill).Children(func() {
		ui.Sidebar(sc.section, func() {
			ui.SidebarSection("Preferences", nil, func() {
				ui.SidebarItem("general", uikit.IconSettings, "General & Appearance")
				ui.SidebarItem("shortcuts", uikit.IconBolt, "Global Shortcuts")
				ui.SidebarItem("tools", uikit.IconApps, "Built-in Tools & Aliases")
				ui.SidebarItem("bangs", uikit.IconGlobe, "Web Search Bangs")
				ui.SidebarItem("about", uikit.IconNote, "About myL4uncher")
			})
		}).Label("Settings Navigation").Style(s.Width(210), s.Height(s.Fill))

		ui.Divider()

		ui.ScrollView().Style(s.Grow(1), s.Height(s.Fill), s.Padding(20, 24), s.Gap(16)).Children(func() {
			switch sc.section.Get() {
			case "shortcuts":
				sc.renderShortcutsPage(c)
			case "tools":
				sc.renderToolsPage(c)
			case "bangs":
				sc.renderBangsPage(c)
			case "about":
				sc.renderAboutPage()
			default:
				sc.renderGeneralPage(c)
			}
		})
	})
}

func (sc *SettingsController) renderGeneralPage(c *ui.Context) {
	ui.Text("General & Appearance").Style(s.FontSize(20), s.FontWeight(s.Bold))

	ui.Column().Style(uikit.CardBox, s.Gap(12)).Children(func() {
		ui.Text("Appearance").Style(uikit.SectionHeading)
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text("Theme Mode").Style(s.Grow(1))
			seg := ui.Segmented(sc.themeSeg, "System", "Light", "Dark").Label("Theme Mode")
			_ = seg
		})
		ui.Watch(sc.themeSeg.Get, func(idx, _ int) {
			mode := "system"
			if idx == 1 {
				mode = "light"
			} else if idx == 2 {
				mode = "dark"
			}
			_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.ThemeMode = mode })
			if sc.hooks.ApplyTheme != nil {
				sc.hooks.ApplyTheme(mode)
			}
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center)).Children(func() {
			ui.Text("Glass / Acrylic Window Vibrancy").Style(s.Grow(1))
			ui.Switch(sc.vibrancy, "").Label("Window Vibrancy").OnClick(func() {
				_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.Vibrancy = sc.vibrancy.Peek() })
			})
		})
	})

	ui.Column().Style(uikit.CardBox, s.Gap(12)).Children(func() {
		ui.Text("Behavior & Clipboard").Style(uikit.SectionHeading)

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center)).Children(func() {
			ui.Text("Auto-Hide Main Panel When Focus Is Lost").Style(s.Grow(1))
			ui.Switch(sc.hideBlur, "").Label("Hide on Blur").OnClick(func() {
				_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.HideOnBlur = sc.hideBlur.Peek() })
			})
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center)).Children(func() {
			ui.Text("Launch myL4uncher Automatically at Login").Style(s.Grow(1))
			ui.Switch(sc.openLogin, "").Label("Open at Login").OnClick(func() {
				if err := mygo.App.SetOpenAtLogin(sc.openLogin.Peek()); err != nil {
					c.Toast("Login item update failed: " + err.Error())
				}
			})
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text("Auto-Attach Recent Clipboard Context (seconds)").Style(s.Grow(1))
			ui.SelectNamed(sc.autoClip, []string{"0", "3", "5", "10", "30"}, func(v string) string {
				if v == "0" {
					return "Disabled"
				}
				return v + " seconds"
			}).Label("Auto-Attach Clipboard").Style(s.Width(150))
		})
		ui.Watch(sc.autoClip.Get, func(v, _ string) {
			sec, _ := strconv.Atoi(v)
			_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.AutoAttachClipboardSec = sec })
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text("Clipboard History Capacity").Style(s.Grow(1))
			ui.Select(sc.maxClip, []string{"50", "100", "200", "500"}).Label("Clipboard Capacity").Style(s.Width(150))
		})
		ui.Watch(sc.maxClip.Get, func(v, _ string) {
			n, _ := strconv.Atoi(v)
			if n > 0 {
				_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.ClipboardMaxItems = n })
				if sc.hooks.SetMaxClipItems != nil {
					sc.hooks.SetMaxClipItems(n)
				}
			}
		})
	})

	ui.Column().Style(uikit.CardBox, s.Gap(10)).Children(func() {
		count := 0
		if sc.hooks.AppCount != nil {
			count = sc.hooks.AppCount()
		}
		ui.Text(fmt.Sprintf("Application Index (%d applications indexed)", count)).Style(uikit.SectionHeading)
		ui.Text("Extra Application Scan Directories (one path per line):").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.TextArea(sc.extraDirs).Label("Extra application directories").Placeholder("~/Applications\n~/.local/share/applications").Style(s.Height(72), s.Width(s.Fill))

		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(10)).Children(func() {
			ui.PrimaryButton("Save & Rebuild Index").OnClick(func() {
				var dirs []string
				for _, line := range strings.Split(sc.extraDirs.Peek(), "\n") {
					if d := strings.TrimSpace(line); d != "" {
						dirs = append(dirs, d)
					}
				}
				_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.ExtraAppDirs = dirs })
				if sc.hooks.ReloadApps != nil {
					sc.hooks.ReloadApps()
				}
				c.Toast("Rebuilding application index…")
			})
			ui.Button("Reset Frecency Usage Ranking").OnClick(func() {
				if sc.hooks.ResetFrecency != nil {
					_ = sc.hooks.ResetFrecency()
					c.Toast("Reset frecency usage scores")
				}
			})
		})
	})
}

func (sc *SettingsController) renderShortcutsPage(c *ui.Context) {
	ui.Text("Global Shortcuts").Style(s.FontSize(20), s.FontWeight(s.Bold))
	ui.Text("Click any shortcut recorder below and press your desired key combination. Backspace clears a binding.").
		Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))

	ui.Column().Style(uikit.CardBox, s.Gap(12)).Children(func() {
		ui.Text("Core Panels").Style(uikit.SectionHeading)

		sc.renderRecorderRow("Summon Main Launcher Panel", sc.mainKey, func(accel string) {
			if sc.hooks.RebindMainHotkey != nil {
				if err := sc.hooks.RebindMainHotkey(accel); err != nil {
					c.Toast("Shortcut error: " + err.Error())
					return
				}
			}
			_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.MainShortcut = accel })
			c.Toast("Updated Main Launcher shortcut")
		})

		sc.renderRecorderRow("Summon Cursor Super Panel", sc.superKey, func(accel string) {
			if sc.hooks.RebindSuperHotkey != nil {
				if err := sc.hooks.RebindSuperHotkey(accel); err != nil {
					c.Toast("Shortcut error: " + err.Error())
					return
				}
			}
			_ = sc.cfgStore.Update(func(cfg *store.Config) { cfg.SuperPanelShortcut = accel })
			c.Toast("Updated Super Panel shortcut")
		})
	})

	ui.Column().Style(uikit.CardBox, s.Gap(12)).Children(func() {
		ui.Text("Direct Built-in Tool Global Hotkeys").Style(uikit.SectionHeading)
		for _, dt := range directHotkeyTargets {
			targetCopy := dt
			sig := sc.toolKeys[targetCopy.Code]
			sc.renderRecorderRow(targetCopy.Label, sig, func(accel string) {
				if sc.hooks.RebindToolHotkey != nil {
					if err := sc.hooks.RebindToolHotkey(targetCopy.Code, accel); err != nil {
						c.Toast("Shortcut error: " + err.Error())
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
				c.Toast("Updated hotkey for " + targetCopy.Label)
			})
		}
	})
}

func (sc *SettingsController) renderRecorderRow(label string, sig *ui.Signal[ui.KeyShortcut], onCommit func(accel string)) {
	ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Text(label).Style(s.Grow(1), s.FontSize(13))
		rec := ui.ShortcutRecorder(sig).Label(label).Placeholder("Record Shortcut")
		rec.OnRecording(func(recording bool) {
			if sc.hooks.PauseHotkeys != nil {
				sc.hooks.PauseHotkeys(recording)
			}
		})
		rec.OnChange(func() {
			onCommit(sig.Peek().Accelerator())
		})
	})
}

func (sc *SettingsController) renderToolsPage(c *ui.Context) {
	ui.Text("Built-in Tools & Custom Keyword Aliases").Style(s.FontSize(20), s.FontWeight(s.Bold))
	ui.Text("Toggle built-in features, pin actions to the Super Panel, or add comma-separated custom trigger keywords.").
		Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))

	cfg := sc.cfgStore.Get()
	for _, man := range sc.registry.Manifests() {
		mCopy := man
		ui.Column().Style(uikit.CardBox, s.Gap(10)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
				if mCopy.Icon != nil {
					ui.Icon(mCopy.Icon).Style(s.FontSize(16))
				}
				ui.Text(mCopy.Name).Style(s.FontWeight(s.Bold), s.FontSize(14))
				ui.Text("— " + mCopy.Description).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})

			for _, feat := range mCopy.Features {
				fCopy := feat
				enabledSig := ui.NewSignal(!cfg.DisabledFeatures[fCopy.Code])
				pinnedSig := ui.NewSignal(cfg.PinnedSuperPanel[fCopy.Code])
				aliasSig := ui.NewSignal(strings.Join(cfg.CustomAliases[fCopy.Code], ", "))

				ui.Column().Style(
					s.Padding(8, 10),
					s.Radius(8),
					s.Background(s.Palette.Surface.Alpha(0.45)),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
					s.Gap(6),
				).Children(func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
						ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
							ui.Text(fCopy.Title).Style(s.FontWeight(s.Bold), s.FontSize(13))
							ui.Text(fCopy.Subtitle).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						})
						ui.Switch(pinnedSig, "Super Panel").OnClick(func() {
							_ = sc.cfgStore.Update(func(c *store.Config) {
								c.PinnedSuperPanel[fCopy.Code] = pinnedSig.Peek()
							})
						})
						ui.Switch(enabledSig, "Enabled").OnClick(func() {
							_ = sc.cfgStore.Update(func(c *store.Config) {
								if enabledSig.Peek() {
									delete(c.DisabledFeatures, fCopy.Code)
								} else {
									c.DisabledFeatures[fCopy.Code] = true
								}
							})
						})
					})

					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Text("Custom Aliases:").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						ui.TextInput(aliasSig).
							Placeholder("Comma-separated aliases (e.g. j, fmt)…").
							OnSubmit(func() {
								saveAliases(sc.cfgStore, fCopy.Code, aliasSig.Peek())
								c.Toast("Saved aliases for " + fCopy.Title)
							}).
							Label("Aliases for " + fCopy.Title).
							Style(s.Grow(1))
						ui.Button("Save").OnClick(func() {
							saveAliases(sc.cfgStore, fCopy.Code, aliasSig.Peek())
							c.Toast("Saved aliases for " + fCopy.Title)
						})
					})
				})
			}
		})
	}
}

func saveAliases(cs *store.ConfigStore, code, raw string) {
	var list []string
	for _, part := range strings.Split(raw, ",") {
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
	ui.Text("Web Search Bangs").Style(s.FontSize(20), s.FontWeight(s.Bold))
	ui.Text("Type `<prefix> <query>` in the Main Launcher (e.g. `gh mygo` or `g golang`) to search the web instantly.").
		Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))

	ui.Column().Style(uikit.CardBox, s.Gap(8)).Children(func() {
		ui.Text("Add Custom Web Bang").Style(uikit.SectionHeading)
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.TextInput(sc.bangPrefix).Placeholder("Prefix (e.g. npm)").Label("Bang prefix").Style(s.Width(130))
			ui.TextInput(sc.bangName).Placeholder("Display Name").Label("Bang name").Style(s.Width(170))
			ui.TextInput(sc.bangURL).Placeholder("https://www.npmjs.com/search?q=%s").Label("Bang URL template").Style(s.Grow(1))
			ui.PrimaryButton("Add").OnClick(func() {
				p := strings.TrimSpace(sc.bangPrefix.Peek())
				n := strings.TrimSpace(sc.bangName.Peek())
				u := strings.TrimSpace(sc.bangURL.Peek())
				if p == "" || n == "" || !strings.Contains(u, "%s") {
					c.Toast("Provide prefix, name, and URL containing %s")
					return
				}
				_ = sc.cfgStore.Update(func(cfg *store.Config) {
					cfg.WebBangs = append(cfg.WebBangs, store.WebBang{Prefix: p, Name: n, URLTemplate: u})
					sc.bangsList.Set(slices.Clone(cfg.WebBangs))
				})
				sc.bangPrefix.Set("")
				sc.bangName.Set("")
				sc.bangURL.Set("")
				c.Toast("Added web bang: " + p)
			})
		})
	})

	for idx, bang := range sc.bangsList.Get() {
		iCopy := idx
		bCopy := bang
		ui.Row().Style(uikit.CardRow).Children(func() {
			ui.Text(bCopy.Prefix).Style(uikit.BadgePill, s.FontWeight(s.Bold))
			ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
				ui.Text(bCopy.Name).Style(s.FontSize(13), s.FontWeight(s.Bold))
				ui.Text(bCopy.URLTemplate).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
			ui.Button("Remove").OnClick(func() {
				_ = sc.cfgStore.Update(func(cfg *store.Config) {
					if iCopy >= 0 && iCopy < len(cfg.WebBangs) {
						cfg.WebBangs = slices.Delete(cfg.WebBangs, iCopy, iCopy+1)
					}
					sc.bangsList.Set(slices.Clone(cfg.WebBangs))
				})
			})
		})
	}
}

func (sc *SettingsController) renderAboutPage() {
	ui.Text("About myL4uncher").Style(s.FontSize(20), s.FontWeight(s.Bold))
	ui.Column().Style(uikit.CardBox, s.Gap(8)).Children(func() {
		ui.Text("myL4uncher — Cross-Platform Native Productivity Suite").Style(s.FontSize(15), s.FontWeight(s.Bold))
		ui.Text("Powered by 100% pure Go and MyGo GPU Native UI (mygo/ui, CGO_ENABLED=0). Zero WebView runtime.").
			Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.Divider()
		ui.Text("Keyboard Reference:").Style(uikit.SectionHeading)
		ui.Text("• Enter: Open selected app / copy instant answer / enter built-in tool").Style(s.FontSize(12))
		ui.Text("• Cmd/Ctrl + K: Open contextual secondary action palette").Style(s.FontSize(12))
		ui.Text("• Cmd/Ctrl + D: Detach active inline tool into an independent resizable window").Style(s.FontSize(12))
		ui.Text("• Cmd/Ctrl + Shift + V: Attach current clipboard content as context chip").Style(s.FontSize(12))
		ui.Text("• Backspace (on empty SubInput) / Escape: Exit active tool or dismiss panel").Style(s.FontSize(12))
	})
}
