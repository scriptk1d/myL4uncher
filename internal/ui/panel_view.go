package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/nothing"
	"github.com/scriptk1d/nothing/palette"
)

const (
	PanelWidth         = 720
	PanelCompactHeight = 56  // Single-line collapsed uTools-style Omni-Bar height
	PanelEmptyHeight   = 144 // Shown only when a non-empty query yields 0 matches
	PanelMaxListHeight = 472
	PanelRowHeight     = 52
)

// MatchesAccelerator reports whether (mods, key) matches a human-readable accelerator string (e.g. "Alt+Space").
func MatchesAccelerator(mods ui.Modifiers, key ui.Key, accel string) bool {
	if strings.TrimSpace(accel) == "" {
		return false
	}
	ks, err := ui.ParseKeyShortcut(accel)
	if err != nil || ks.Key == 0 {
		return false
	}
	relevant := mods & (ui.Super | ui.Ctrl | ui.Alt | ui.Shift)
	return relevant == ks.Mods && key == ks.Key
}

// PanelCallbacks connects the pure mygo/ui PanelController to OS window operations.
type PanelCallbacks struct {
	OnHide           func()
	OnDragArm        func()
	OnResizeHeight   func(heightDIP int)
	OnDetachSession  func(sess core.ToolSession, subInput *ui.Signal[string], subPlaceholder *ui.Signal[string])
	OnOpenWindowSess func(sess core.ToolSession)
	OnOpenDetached   func(featureCode string, payload core.Payload)
	OnOpenSettings   func()
	OnCopyText       func(text string)
	OnReadClip       func() core.Payload
	OnSelectTheme    func(scheme string)
}

// PanelController manages the reactive state of the Main Floating Panel (Omni-Bar + Results + Inline Tool).
type PanelController struct {
	registry *core.Registry
	cb       PanelCallbacks

	Query          *ui.Signal[string]
	Attached       *ui.Signal[core.Payload]
	UnfoldEmpty    *ui.Signal[bool]
	SubInput       *ui.Signal[string]
	SubPlaceholder *ui.Signal[string]
	Pinned         *ui.Signal[bool]
	ActiveSession  *ui.Signal[core.ToolSession]
	ChosenID       *ui.Signal[string]
	ShortcutHint   *ui.Signal[string]

	candidates       *ui.Memo[[]core.Candidate]
	listEl           *ui.ListElement[core.Candidate, string]
	mainInputEl      ui.Element
	subInputEl       ui.Element
	paletteCtrl      *palette.Controller
	toastFn          func(string)
	mainInputMounted bool
	subInputMounted  bool
}

// NewPanelController constructs a Main Floating Panel controller powered by `github.com/scriptk1d/nothing`.
func NewPanelController(registry *core.Registry, cb PanelCallbacks) *PanelController {
	pal := nothing.NewPaletteController()
	if st := pal.State(); st != nil {
		st.Label = "Actions"
		st.Placeholder = "Filter actions & themes…"
	}

	return &PanelController{
		registry:       registry,
		cb:             cb,
		Query:          ui.NewSignal(""),
		Attached:       ui.NewSignalFunc(core.Payload{}, nil),
		UnfoldEmpty:    ui.NewSignal(false),
		SubInput:       ui.NewSignal(""),
		SubPlaceholder: ui.NewSignal(""),
		Pinned:         ui.NewSignal(false),
		ActiveSession:  ui.NewSignalFunc[core.ToolSession](nil, nil),
		ChosenID:       ui.NewSignal(""),
		ShortcutHint:   ui.NewSignal("Alt+Space"),
		paletteCtrl:    pal,
	}
}

// PrepareSummon resets to a collapsed single-line bar (unless an active tool is pinned/open or recentPayload is non-empty).
func (p *PanelController) PrepareSummon(recentPayload core.Payload) {
	if p.ActiveSession.Peek() == nil {
		p.Query.Set("")
		p.UnfoldEmpty.Set(false)
		p.Attached.Set(recentPayload)
	}
	p.FocusInput()
	p.syncHeight()
}

// FocusInput focuses either the active tool's SubInput or the root search TextInput.
func (p *PanelController) FocusInput() {
	if p.ActiveSession.Peek() != nil {
		if p.subInputMounted {
			p.subInputEl.Focus()
		}
		return
	}
	if p.mainInputMounted {
		p.mainInputEl.Focus()
	}
}

// AttachFiles attaches dropped or selected files to the Omni-Bar and clears any active tool.
func (p *PanelController) AttachFiles(paths []string) {
	payload := core.InspectFiles(paths)
	if payload.IsEmpty() {
		return
	}
	p.ExitSession()
	p.Query.Set("")
	p.Attached.Set(payload)
	p.FocusInput()
}

// MountFeature opens featureCode directly in the inline panel (or as a window if ModeWindow).
func (p *PanelController) MountFeature(featureCode string, payload core.Payload) bool {
	feat, _, prov, ok := p.registry.LookupFeature(featureCode)
	if !ok {
		return false
	}
	if feat.Mode == core.ModeWindow {
		if feat.Code == "settings.open" && p.cb.OnOpenSettings != nil {
			p.cb.OnOpenSettings()
			return true
		}
	}
	p.SubInput = ui.NewSignal("")
	p.SubPlaceholder = ui.NewSignal(i18n.T("输入子查询或内容…", "Filter or type input…"))
	sess := prov.OpenSession(p.makeSessionContext(feat.Code, p.Query.Peek(), payload))
	if sess == nil {
		return false
	}
	if feat.Mode == core.ModeWindow && p.cb.OnOpenWindowSess != nil {
		p.cb.OnOpenWindowSess(sess)
		return true
	}
	p.EnterSession(sess)
	return true
}

// EnterSession mounts sess inline below the Omni-Bar.
func (p *PanelController) EnterSession(sess core.ToolSession) {
	if prev := p.ActiveSession.Peek(); prev != nil && prev != sess {
		prev.Close()
	}
	p.mainInputMounted = false
	p.ActiveSession.Set(sess)
	p.syncHeight()
	if p.subInputMounted {
		p.subInputEl.Focus()
	}
}

// ExitSession closes the active inline tool session and returns to root search mode.
func (p *PanelController) ExitSession() {
	sess := p.ActiveSession.Peek()
	if sess == nil {
		return
	}
	sess.Close()
	p.subInputMounted = false
	p.ActiveSession.Set(nil)
	p.SubInput = ui.NewSignal("")
	p.UnfoldEmpty.Set(false)
	p.syncHeight()
	if p.mainInputMounted {
		p.mainInputEl.Focus()
	}
}

// DetachActive transfers the live inline ToolSession to a standalone resizable window.
func (p *PanelController) DetachActive() {
	sess := p.ActiveSession.Peek()
	if sess == nil {
		if cand, ok := p.selectedCandidate(); ok && cand.Mode == core.ModeInlineView && cand.FeatureCode != "" {
			if p.cb.OnOpenDetached != nil {
				p.hide()
				p.cb.OnOpenDetached(cand.FeatureCode, cand.Payload)
				return
			}
			if _, _, prov, found := p.registry.LookupFeature(cand.FeatureCode); found && p.cb.OnDetachSession != nil {
				subSig := ui.NewSignal("")
				subPh := ui.NewSignal(i18n.T("输入子查询或内容…", "Filter or type input…"))
				newSess := prov.OpenSession(core.SessionContext{
					FeatureCode:    cand.FeatureCode,
					Query:          p.Query.Peek(),
					Payload:        cand.Payload,
					SubInput:       subSig,
					SubPlaceholder: subPh,
					CopyText:       p.copyText,
				})
				if newSess != nil {
					p.hide()
					p.cb.OnDetachSession(newSess, subSig, subPh)
				}
			}
		}
		return
	}
	if p.cb.OnDetachSession == nil {
		return
	}
	detachedSub := p.SubInput
	detachedPh := p.SubPlaceholder
	p.subInputMounted = false
	p.SubInput = ui.NewSignal("")
	p.SubPlaceholder = ui.NewSignal("")
	p.ActiveSession.Set(nil)
	p.Query.Set("")
	p.UnfoldEmpty.Set(false)
	p.syncHeight()
	p.hide()
	p.cb.OnDetachSession(sess, detachedSub, detachedPh)
}

func (p *PanelController) makeSessionContext(featureCode, query string, payload core.Payload) core.SessionContext {
	return core.SessionContext{
		FeatureCode:    featureCode,
		Query:          query,
		Payload:        payload,
		SubInput:       p.SubInput,
		SubPlaceholder: p.SubPlaceholder,
		RequestHide:    p.hide,
		RequestExit:    p.ExitSession,
		DetachWindow:   p.DetachActive,
		SwitchFeature: func(nextCode string, nextPayload core.Payload) {
			p.MountFeature(nextCode, nextPayload)
		},
		Toast:    p.toast,
		CopyText: p.copyText,
	}
}

func (p *PanelController) hostContext() core.HostContext {
	return core.HostContext{
		CopyText:     p.copyText,
		Toast:        p.toast,
		HideLauncher: p.hide,
		OpenSettings: func() {
			if p.cb.OnOpenSettings != nil {
				p.cb.OnOpenSettings()
			}
		},
		OpenFeature: func(featureCode string, payload core.Payload) {
			eff := payload
			if eff.IsEmpty() {
				eff = p.effectivePayload()
			}
			p.MountFeature(featureCode, eff)
		},
		OpenDetached: func(featureCode string, payload core.Payload) {
			eff := payload
			if eff.IsEmpty() {
				eff = p.effectivePayload()
			}
			if p.cb.OnOpenDetached != nil {
				p.hide()
				p.cb.OnOpenDetached(featureCode, eff)
				return
			}
			p.MountFeature(featureCode, eff)
		},
		OpenSession: func(sess core.ToolSession, asWindow bool) {
			if sess == nil {
				return
			}
			if asWindow {
				if p.cb.OnOpenWindowSess != nil {
					p.hide()
					p.cb.OnOpenWindowSess(sess)
				}
				return
			}
			if p.MountFeature(sess.FeatureCode(), p.effectivePayload()) {
				sess.Close()
				return
			}
			p.EnterSession(sess)
		},
	}
}

func (p *PanelController) effectivePayload() core.Payload {
	att := p.Attached.Peek()
	if !att.IsEmpty() {
		return att
	}
	return core.InspectText(p.Query.Peek())
}

func (p *PanelController) copyText(t string) {
	if p.cb.OnCopyText != nil {
		p.cb.OnCopyText(t)
	}
}

func (p *PanelController) toast(msg string) {
	if p.toastFn != nil && msg != "" {
		p.toastFn(msg)
	}
}

func (p *PanelController) hide() {
	if p.cb.OnHide != nil {
		p.cb.OnHide()
	}
}

func (p *PanelController) syncHeight() {
	if p.cb.OnResizeHeight == nil {
		return
	}
	if sess := p.ActiveSession.Peek(); sess != nil {
		target := clampHeight(sess.PreferredHeight()+88, 340, 620)
		p.cb.OnResizeHeight(target)
		return
	}
	var list []core.Candidate
	if p.candidates != nil {
		list = p.candidates.Peek()
	} else {
		list = p.registry.Search(p.Query.Peek(), p.Attached.Peek(), 45, p.UnfoldEmpty.Peek())
	}
	hasQueryOrAttach := strings.TrimSpace(p.Query.Peek()) != "" || !p.Attached.Peek().IsEmpty() || p.UnfoldEmpty.Peek()
	if len(list) == 0 && !hasQueryOrAttach {
		p.cb.OnResizeHeight(PanelCompactHeight)
		return
	}
	if len(list) == 0 {
		p.cb.OnResizeHeight(PanelEmptyHeight)
		return
	}
	h := clampHeight(100+len(list)*PanelRowHeight, 152, PanelMaxListHeight)
	p.cb.OnResizeHeight(h)
}

func clampHeight(v, lo, hi int) int { return max(lo, min(v, hi)) }

var (
	omniRowStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Height(PanelCompactHeight),
		s.Padding(0, 14),
		s.Gap(10),
		s.Align(s.Center),
		s.Width(s.Fill),
		s.NoShrink(true),
		s.Radius(0),
	)
	omniInputStyle = s.Of(
		s.Grow(1),
		s.FontSize(18),
		s.Radius(0),
		s.BorderWidth(0),
		s.Background(s.Transparent),
		s.BorderColor(s.Transparent),
		s.Focused(s.BorderColor(s.Transparent)),
	)
	candRowBase = s.Of(
		s.Direction(s.Horizontal),
		s.Height(PanelRowHeight),
		s.Padding(0, 12),
		s.Gap(12),
		s.Align(s.Center),
		s.Radius(0),
		s.Width(s.Fill),
	)
	footerRowStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Height(30),
		s.Padding(0, 14),
		s.Gap(14),
		s.Align(s.Center),
		s.Width(s.Fill),
		s.NoShrink(true),
		s.Radius(0),
	)
	footerHintStyle = s.Of(
		s.FontSize(11),
		s.TextColor(s.Palette.TextMuted),
	)
)

// View renders the complete pure-Go GPU UI for the Main Floating Panel.
func (p *PanelController) View() {
	c := ui.Current()
	p.toastFn = c.Toast

	uikit.ApplyRootSurface(c, true, false)

	p.candidates = ui.NewMemoFunc(func() []core.Candidate {
		_ = i18n.LangSignal.Get()
		if p.ActiveSession.Get() != nil {
			return nil
		}
		return p.registry.Search(p.Query.Get(), p.Attached.Get(), 45, p.UnfoldEmpty.Get())
	}, nil)

	isExpanded := ui.NewMemo(func() bool {
		if p.ActiveSession.Get() != nil {
			return true
		}
		if len(p.candidates.Get()) > 0 {
			return true
		}
		return strings.TrimSpace(p.Query.Get()) != "" || !p.Attached.Get().IsEmpty() || p.UnfoldEmpty.Get()
	})

	lastQueryForSelect := p.Query.Peek()
	ui.Watch(p.Query.Get, func(q, _ string) {
		if q != "" && p.UnfoldEmpty.Peek() {
			p.UnfoldEmpty.Set(false)
		}
	})

	ui.WatchFunc(p.candidates.Get, func(list, _ []core.Candidate) {
		curQ := p.Query.Peek()
		queryChanged := curQ != lastQueryForSelect
		lastQueryForSelect = curQ
		if len(list) > 0 {
			cur := p.ChosenID.Peek()
			if queryChanged || cur == "" || !slices.ContainsFunc(list, func(it core.Candidate) bool { return it.ID == cur }) {
				p.ChosenID.Set(list[0].ID)
				if p.listEl != nil {
					p.listEl.ScrollTo(0, 0)
				}
			}
		} else {
			p.ChosenID.Set("")
		}
		p.syncHeight()
	}, nil)

	ui.WatchFunc(p.ActiveSession.Get, func(_, _ core.ToolSession) {
		p.syncHeight()
	}, nil)

	p.registerShortcuts()
	p.mountActionPalette()

	ui.Column().
		OnKey(func(ev ui.KeyEvent) bool {
			// Pressing the active summon shortcut while the panel is open closes it immediately.
			hint := p.ShortcutHint.Peek()
			if hint == "" {
				hint = "Alt+Space"
			}
			if MatchesAccelerator(ev.Mods, ev.Key, hint) {
				p.hide()
				return true
			}
			return false
		}).
		Style(uikit.RootFrameStyle(true, false)).
		Draw(func(painter *ui.Painter, box ui.Rect) {
			uikit.DrawLiquidGlassBezel(painter, box, false)
		}).
		Children(func() {
			p.renderOmniBar()

			ui.Show(isExpanded.Get, func() {
				ui.Divider()
				ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Height(0)).Children(func() {
					ui.DynamicOn(p.ActiveSession.Get, func(sess core.ToolSession) {
						if sess != nil {
							sess.Render()
							return
						}
						p.renderCandidateSection()
					})
				})
				ui.Divider()
				p.renderFooter()
			})
		})
}

func (p *PanelController) registerShortcuts() {
	// Bind the active summon shortcut inside the window too so pressing Alt+Space again always hides the panel!
	ui.DynamicOn(p.ShortcutHint.Get, func(acc string) {
		if acc == "" {
			acc = "Alt+Space"
		}
		if ks, err := ui.ParseKeyShortcut(acc); err == nil && ks.Key != 0 {
			ui.Shortcut(ks.Mods, ks.Key, p.hide)
		}
	})

	ui.Shortcut(0, ui.KeyEscape, p.handleEscape)
	ui.Shortcut(0, ui.KeyDown, func() {
		if p.ActiveSession.Peek() != nil {
			return
		}
		if len(p.candidates.Peek()) == 0 && strings.TrimSpace(p.Query.Peek()) == "" && p.Attached.Peek().IsEmpty() {
			p.UnfoldEmpty.Set(true)
			return
		}
		p.moveChoice(1)
	})
	ui.Shortcut(0, ui.KeyUp, func() {
		if p.ActiveSession.Peek() == nil {
			p.moveChoice(-1)
		}
	})
	ui.Shortcut(0, ui.KeyPageDown, func() {
		if p.ActiveSession.Peek() == nil {
			p.moveChoice(5)
		}
	})
	ui.Shortcut(0, ui.KeyPageUp, func() {
		if p.ActiveSession.Peek() == nil {
			p.moveChoice(-5)
		}
	})
	for idx, k := range []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9} {
		iCopy := idx
		ui.Shortcut(ui.Cmd, k, func() {
			if p.ActiveSession.Peek() == nil {
				p.activateIndex(iCopy)
			}
		})
	}
	ui.Shortcut(0, ui.KeyTab, func() {
		if p.ActiveSession.Peek() != nil {
			return
		}
		if cand, ok := p.selectedCandidate(); ok {
			if cand.Completion != "" {
				p.Query.Set(cand.Completion)
				return
			}
			if cand.Mode == core.ModeInlineView {
				p.activateSelected()
			}
		}
	})
	ui.Shortcut(0, ui.KeyEnter, func() {
		if p.ActiveSession.Peek() == nil {
			p.activateSelected()
		}
	})
	ui.Shortcut(0, ui.KeyBackspace, func() {
		if p.ActiveSession.Peek() != nil && p.SubInput.Peek() == "" {
			p.ExitSession()
		} else if p.ActiveSession.Peek() == nil && p.Query.Peek() == "" && !p.Attached.Peek().IsEmpty() {
			p.Attached.Set(core.Payload{})
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyD, p.DetachActive)
	ui.Shortcut(ui.Cmd, ui.KeyK, func() { p.paletteCtrl.Toggle() })
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() {
		if p.cb.OnOpenSettings != nil {
			p.hide()
			p.cb.OnOpenSettings()
		}
	})
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyV, func() {
		if p.cb.OnReadClip != nil {
			clipPayload := p.cb.OnReadClip()
			if !clipPayload.IsEmpty() {
				p.ExitSession()
				p.Attached.Set(clipPayload)
				p.toast(i18n.T("已附加剪贴板内容", "Attached clipboard context"))
			}
		}
	})
}

func (p *PanelController) handleEscape() {
	if p.paletteCtrl.IsOpen() {
		p.paletteCtrl.Close()
		return
	}
	if sess := p.ActiveSession.Peek(); sess != nil {
		if sess.FeatureCode() != "notes.scratchpad" && p.SubInput.Peek() != "" {
			p.SubInput.Set("")
			return
		}
		p.ExitSession()
		return
	}
	if !p.Attached.Peek().IsEmpty() {
		p.Attached.Set(core.Payload{})
		return
	}
	if p.Query.Peek() != "" {
		p.Query.Set("")
		return
	}
	if p.UnfoldEmpty.Peek() {
		p.UnfoldEmpty.Set(false)
		return
	}
	p.hide()
}

func (p *PanelController) interceptSummonTextKey(tk ui.TextKey) bool {
	hint := p.ShortcutHint.Peek()
	if hint == "" {
		hint = "Alt+Space"
	}
	if MatchesAccelerator(tk.Mods, tk.Key, hint) {
		p.hide()
		return true
	}
	return false
}

func (p *PanelController) renderOmniBar() {
	// Making the entire Omni-Bar row a DragWindow handle allows dragging any non-input empty area
	// or the leading Bolt grip icon to reposition the summon bar while preserving input focus!
	ui.Row().
		OnPressInside(func() {
			if p.cb.OnDragArm != nil {
				p.cb.OnDragArm()
			}
		}).
		DragWindow().
		OnWindowDoubleClick(func() {}).
		Style(omniRowStyle).
		MaterialFunc(uikit.HeaderBlurMaterial).
		Children(func() {
			ui.DynamicOn(p.ActiveSession.Get, func(sess core.ToolSession) {
				if sess != nil {
					p.mainInputMounted = false
					ui.Row().Style(uikit.ChipAccent, s.Cursor(s.CursorPointer)).OnClick(p.ExitSession).Label("Exit " + sess.Title()).Children(func() {
						if ic := sess.Icon(); ic != nil {
							ui.Icon(ic).Style(s.Width(13), s.Height(13))
						}
						ui.Text(sess.Title()).Style(s.FontSize(12.5), s.FontWeight(s.Semibold))
						ui.Text("×").Style(s.FontSize(13), s.Opacity(0.75))
					})

					subInp := ui.TextInput(p.SubInput).
						Placeholder(p.SubPlaceholder).
						OnTextKey(p.interceptSummonTextKey).
						Label("Tool SubInput").
						FocusRing(false).
						Style(omniInputStyle)
					if sess.FeatureCode() != "notes.scratchpad" {
						subInp = subInp.AutoFocus()
					}
					p.subInputEl = subInp
					p.subInputMounted = true

					uikit.IconButton(uikit.IconApps, i18n.T("动作与主题面板 (Ctrl+K)", "Tool Actions (Cmd/Ctrl+K)"), nil, func() {
						p.paletteCtrl.Open()
					})
					uikit.IconButton(uikit.IconDetach, i18n.T("分离为独立窗口 (Ctrl+D)", "Detach Window (Cmd/Ctrl+D)"), nil, p.DetachActive)
					return
				}

				// Root Search Bar — Leading drag handle with move cursor & tooltip
				ui.Box().
					OnPressInside(func() {
						if p.cb.OnDragArm != nil {
							p.cb.OnDragArm()
						}
					}).
					DragWindow().
					OnWindowDoubleClick(func() {}).
					Tooltip(i18n.TFunc("按住此处拖动可调整唤起位置（自动记忆）", "Drag here to reposition launcher bar (remembered automatically)")).
					Style(
						s.Width(28),
						s.Height(28),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Cursor(s.CursorMove),
						s.NoShrink(true),
					).
					Children(func() {
						ui.Icon(uikit.IconBolt).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.Accent))
					})

				ui.Show(func() bool { return !p.Attached.Get().IsEmpty() }, func() {
					ui.Row().Style(uikit.ChipPayload, s.Cursor(s.CursorPointer)).OnClick(func() {
						p.Attached.Set(core.Payload{})
					}).Label("Clear attached payload").Children(func() {
						ui.Text(func() string { return p.Attached.Get().Label }).Style(s.FontSize(12), s.FontWeight(s.Semibold))
						ui.Text("×").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					})
				})

				p.subInputMounted = false
				p.mainInputEl = ui.TextInput(p.Query).
					Placeholder(i18n.TFunc(
						"搜索应用、=数学运算、json、cb、~/路径…",
						"Search apps, =math, json, cb, ~/path…",
					)).
					OnTextKey(p.interceptSummonTextKey).
					OnSubmit(p.activateSelected).
					Label("Search apps and tools").
					AutoFocus().
					FocusRing(false).
					Style(omniInputStyle)
				p.mainInputMounted = true

				if p.cb.OnReadClip != nil {
					ui.Show(func() bool { return p.Attached.Get().IsEmpty() }, func() {
						uikit.IconButton(uikit.IconClipboard, i18n.T("附加当前剪贴板 (Ctrl+Shift+V)", "Attach Clipboard"), nil, func() {
							if cp := p.cb.OnReadClip(); !cp.IsEmpty() {
								p.Attached.Set(cp)
							}
						})
					})
				}
			})

			uikit.IconButton(
				uikit.IconPin,
				i18n.T("固定面板（失焦不隐藏）", "Pin Panel (Keep Open on Blur)"),
				p.Pinned.Get,
				func() { p.Pinned.Update(func(v bool) bool { return !v }) },
			)
			if p.cb.OnOpenSettings != nil {
				uikit.IconButton(uikit.IconSettings, i18n.T("打开设置 (Ctrl+,)", "Settings (Cmd/Ctrl+,)"), nil, func() {
					p.hide()
					p.cb.OnOpenSettings()
				})
			}
		})
}

func (p *PanelController) renderCandidateSection() {
	ui.Show(func() bool { return len(p.candidates.Get()) == 0 }, func() {
		ui.Box().Style(s.Padding(18, 18)).Children(func() {
			ui.Text(i18n.TFunc("未找到匹配的应用或内建工具", "No matching applications or built-in tools")).
				Style(s.TextColor(s.Palette.TextMuted), s.FontSize(13))
		})
	}, func() {
		p.listEl = ui.List(p.candidates, func(c core.Candidate) string { return c.ID }, func(cand core.Candidate, r ui.ListRow) {
			ui.Row().Style(s.Dynamic(func() s.Attr {
				if r.Selected() {
					return uikit.SelectedRowStyle(candRowBase)
				}
				return candRowBase
			})).Children(func() {
				p.renderCandidateIcon(cand)
				ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
					ui.Text(cand.Title).Style(s.SingleLine(true), s.FontSize(13.5), s.FontWeight(s.Semibold))
					if cand.Subtitle != "" {
						ui.Text(cand.Subtitle).Style(s.SingleLine(true), s.FontSize(11), s.Opacity(0.84))
					}
				})
				if cand.Badge != "" {
					ui.Text(cand.Badge).Style(s.Dynamic(func() s.Attr {
						if r.Selected() {
							if uikit.IsLiquidGlassActive(false) {
								if uikit.IsThemeDark() {
									return s.Of(uikit.BadgePill, s.Background(s.RGBA(255, 255, 255, 0.18)), s.TextColor(s.RGB(255, 255, 255)), s.BorderColor(s.RGBA(255, 255, 255, 0.35)))
								}
								return s.Of(uikit.BadgePill, s.Background(s.RGBA(15, 23, 42, 0.08)), s.TextColor(s.RGB(15, 23, 42)), s.BorderColor(s.RGBA(15, 23, 42, 0.22)))
							}
							return s.Of(uikit.BadgePill, s.Background(s.Palette.AccentText.Alpha(0.16)), s.TextColor(s.Palette.AccentText), s.BorderColor(s.Palette.AccentText.Alpha(0.32)))
						}
						return uikit.BadgePill
					}))
				}
				ui.Text(func() string {
					idx := r.Index()
					if idx >= 0 && idx < 9 {
						return strconv.Itoa(idx + 1)
					}
					return ""
				}).Style(s.Font("monospace"), s.FontSize(10.5), s.Opacity(0.70), s.Width(14), s.NoShrink(true))
			})
		}).Select(p.ChosenID).
			RowHeight(PanelRowHeight).
			RowLabel(func(c core.Candidate) string { return c.Title }).
			RowStyle(s.Of(s.Padding(0), s.Radius(0), s.Background(s.Transparent))).
			OnActivate(func(core.Candidate) { p.activateSelected() }).
			Style(s.Grow(1), s.Width(s.Fill), s.Padding(6), s.Background(s.Transparent))
	})
}

func (p *PanelController) renderCandidateIcon(cand core.Candidate) {
	iconStyle := s.Of(s.Width(28), s.Height(28), s.Radius(0), s.NoShrink(true))
	if cand.Bitmap != nil {
		if bmp := cand.Bitmap(); bmp != nil {
			ui.Image(bmp).Style(iconStyle)
			return
		}
	}
	if cand.Icon != nil {
		ui.Box().Style(iconStyle, s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(cand.Icon).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.Accent))
		})
		return
	}
	ui.Avatar(cand.Title, nil).Style(iconStyle)
}

func (p *PanelController) renderFooter() {
	ui.Row().
		DragWindow().
		OnWindowDoubleClick(func() {}).
		Style(footerRowStyle).
		Children(func() {
			ui.Text(func() string {
				zh := i18n.IsZH()
				if sess := p.ActiveSession.Get(); sess != nil {
					if zh {
						return fmt.Sprintf("%s  ·  %s 分离窗口  ·  %s 动作面板", sess.Title(), uikit.FormatShortcut("CmdOrCtrl+D"), uikit.FormatShortcut("CmdOrCtrl+K"))
					}
					return fmt.Sprintf("%s  ·  %s Detach  ·  %s Actions", sess.Title(), uikit.FormatShortcut("CmdOrCtrl+D"), uikit.FormatShortcut("CmdOrCtrl+K"))
				}
				count := len(p.candidates.Get())
				hk := uikit.FormatShortcut(p.ShortcutHint.Get())
				if zh {
					return fmt.Sprintf("%s 呼出/关闭  ·  %d 项结果  ·  拖动闪电图标可移动位置", hk, count)
				}
				return hk + " Toggle  ·  " + strconv.Itoa(count) + " matches  ·  Drag bolt to move"
			}).Style(footerHintStyle, s.Grow(1))

			ui.Text(func() string {
				zh := i18n.IsZH()
				if p.ActiveSession.Get() != nil {
					if zh {
						return "⌫ / Esc 退出工具"
					}
					return "⌫ / Esc Exit Tool"
				}
				if zh {
					return fmt.Sprintf("↑↓ 选择   ↵ 打开   Tab 补全   %s 动作   %s 设置", uikit.FormatShortcut("CmdOrCtrl+K"), uikit.FormatShortcut("CmdOrCtrl+,"))
				}
				return fmt.Sprintf("↑↓ Choose   ↵ Open   Tab Complete   %s Actions   %s Settings", uikit.FormatShortcut("CmdOrCtrl+K"), uikit.FormatShortcut("CmdOrCtrl+,"))
			}).Style(footerHintStyle)
		})
}

func (p *PanelController) mountActionPalette() {
	palette.Mount(p.paletteCtrl, func() []palette.Entry {
		zh := i18n.IsZH()
		var out []palette.Entry

		if sess := p.ActiveSession.Get(); sess != nil {
			for idx, act := range sess.Actions() {
				aCopy := act
				out = append(out, palette.Entry{
					ID:       fmt.Sprintf("sess:%d:%s", idx, aCopy.ID),
					Title:    aCopy.Title,
					Detail:   aCopy.Detail,
					OnSelect: aCopy.Run,
				})
			}
			detachTitle, detachDetail := "Detach Tool into Standalone Window", "Keep this tool open while freeing the launcher bar"
			exitTitle, exitDetail := "Exit Tool Back to Search", "Close active inline tool view"
			if zh {
				detachTitle, detachDetail = "分离为独立窗口", "保留当前工具状态并在独立可缩放窗口中继续使用"
				exitTitle, exitDetail = "退出当前工具", "返回主搜索栏"
			}
			out = append(out,
				palette.Entry{
					ID: "sys:detach", Title: detachTitle, Detail: detachDetail,
					Keywords: "detach window float", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyD},
					OnSelect: p.DetachActive,
				},
				palette.Entry{
					ID: "sys:exit", Title: exitTitle, Detail: exitDetail,
					OnSelect: p.ExitSession,
				},
			)
		} else {
			_ = p.ChosenID.Get()
			if cand, ok := p.selectedCandidate(); ok {
				host := p.hostContext()
				cCopy := cand
				openPrefix := "Open / Run: "
				if zh {
					openPrefix = "打开 / 执行: "
				}
				out = append(out, palette.Entry{
					ID:     "cand:primary",
					Title:  openPrefix + cCopy.Title,
					Detail: cCopy.Subtitle,
					OnSelect: func() {
						if cCopy.Activate != nil {
							cCopy.Activate(host)
						}
					},
				})
				if cand.SecondaryActions != nil {
					for idx, act := range cand.SecondaryActions(host) {
						aCopy := act
						out = append(out, palette.Entry{
							ID:       fmt.Sprintf("cand:%d:%s", idx, aCopy.ID),
							Title:    aCopy.Title,
							Detail:   aCopy.Detail,
							OnSelect: aCopy.Run,
						})
					}
				}
			}
		}

		if p.cb.OnOpenSettings != nil {
			setTitle := "Open Settings & Preferences"
			if zh {
				setTitle = "打开设置与偏好中心"
			}
			out = append(out, palette.Entry{
				ID:       "sys:settings",
				Title:    setTitle,
				Keywords: "settings preferences hotkeys 设置",
				Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyComma},
				OnSelect: func() {
					p.hide()
					p.cb.OnOpenSettings()
				},
			})
		}

		for _, te := range palette.ThemeEntries(uikit.ThemeMgr, true) {
			entry := te
			schemeName := strings.TrimPrefix(entry.ID, "theme:")
			entry.OnSelect = func() {
				uikit.ThemeModeSignal.Set("scheme")
				uikit.ThemeSchemeSignal.Set(schemeName)
				uikit.SyncThemeManager()
				if p.cb.OnSelectTheme != nil {
					p.cb.OnSelectTheme(schemeName)
				}
			}
			out = append(out, entry)
		}
		return out
	}, nil)
}

func (p *PanelController) selectedCandidate() (core.Candidate, bool) {
	if p.candidates == nil {
		return core.Candidate{}, false
	}
	list := p.candidates.Peek()
	id := p.ChosenID.Peek()
	idx := slices.IndexFunc(list, func(c core.Candidate) bool { return c.ID == id })
	if idx < 0 {
		return core.Candidate{}, false
	}
	return list[idx], true
}

func (p *PanelController) moveChoice(delta int) {
	if p.candidates == nil {
		return
	}
	list := p.candidates.Peek()
	if len(list) == 0 {
		return
	}
	idx := slices.IndexFunc(list, func(c core.Candidate) bool { return c.ID == p.ChosenID.Peek() })
	if idx < 0 {
		idx = 0
	} else if delta == 1 || delta == -1 {
		idx = (idx + delta + len(list)) % len(list)
	} else {
		idx = max(0, min(idx+delta, len(list)-1))
	}
	p.ChosenID.Set(list[idx].ID)
	if p.listEl != nil {
		p.listEl.ScrollTo(idx, 0)
	}
}

func (p *PanelController) activateIndex(idx int) {
	if p.candidates == nil {
		return
	}
	list := p.candidates.Peek()
	if idx < 0 || idx >= len(list) {
		return
	}
	p.ChosenID.Set(list[idx].ID)
	p.activateSelected()
}

func (p *PanelController) activateSelected() {
	cand, ok := p.selectedCandidate()
	if !ok || cand.Activate == nil {
		return
	}
	p.registry.RecordUse(cand.ID)
	cand.Activate(p.hostContext())
}
