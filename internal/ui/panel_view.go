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
	"github.com/scriptk1d/myL4uncher/internal/uikit"
)

const (
	PanelWidth         = 720
	PanelCompactHeight = 104
	PanelMaxListHeight = 468
	PanelRowHeight     = 54
)

// PanelCallbacks connects the pure mygo/ui PanelController to OS window operations.
type PanelCallbacks struct {
	OnHide           func()
	OnResizeHeight   func(heightDIP int)
	OnDetachSession  func(sess core.ToolSession, subInput *ui.Signal[string], subPlaceholder *ui.Signal[string])
	OnOpenWindowSess func(sess core.ToolSession)
	OnOpenSettings   func()
	OnCopyText       func(text string)
	OnReadClip       func() core.Payload
}

// PanelController manages the reactive state of the Main Floating Panel (Omni-Bar + Results + Inline Tool).
type PanelController struct {
	registry *core.Registry
	cb       PanelCallbacks

	Query          *ui.Signal[string]
	Attached       *ui.Signal[core.Payload]
	SubInput       *ui.Signal[string]
	SubPlaceholder *ui.Signal[string]
	Pinned         *ui.Signal[bool]
	ActiveSession  *ui.Signal[core.ToolSession]
	ChosenID       *ui.Signal[string]
	ShortcutHint   *ui.Signal[string]

	candidates   *ui.Memo[[]core.Candidate]
	listEl       *ui.ListElement[core.Candidate, string]
	mainInputEl  ui.Element
	subInputEl   ui.Element
	paletteState     *command.State
	paletteActs      map[string]func()
	toastFn          func(string)
	mainInputMounted bool
	subInputMounted  bool
}

// NewPanelController constructs a Main Floating Panel controller.
func NewPanelController(registry *core.Registry, cb PanelCallbacks) *PanelController {
	pal := command.NewState()
	pal.Label = "Actions"
	pal.Placeholder = "Filter actions…"

	return &PanelController{
		registry:       registry,
		cb:             cb,
		Query:          ui.NewSignal(""),
		Attached:       ui.NewSignalFunc(core.Payload{}, nil),
		SubInput:       ui.NewSignal(""),
		SubPlaceholder: ui.NewSignal("Filter or type input…"),
		Pinned:         ui.NewSignal(false),
		ActiveSession:  ui.NewSignalFunc[core.ToolSession](nil, nil),
		ChosenID:       ui.NewSignal(""),
		ShortcutHint:   ui.NewSignal("Alt+Space"),
		paletteState:   pal,
		paletteActs:    map[string]func(){},
	}
}

// PrepareSummon resets or attaches recent clipboard payload when the panel is summoned.
func (p *PanelController) PrepareSummon(recentPayload core.Payload) {
	if p.ActiveSession.Peek() == nil {
		p.Query.Set("")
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
	p.SubPlaceholder = ui.NewSignal("Filter or type input…")
	sess := prov.OpenSession(p.makeSessionContext(feat.Code, "", payload))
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
	p.ActiveSession.Set(nil)
	p.SubInput.Set("")
	p.syncHeight()
	if p.mainInputMounted {
		p.mainInputEl.Focus()
	}
}

// DetachActive transfers the live inline ToolSession to a standalone resizable window.
func (p *PanelController) DetachActive() {
	sess := p.ActiveSession.Peek()
	if sess == nil {
		// If in Root Search Mode, detach the currently highlighted candidate if it supports inline sessions!
		if cand, ok := p.selectedCandidate(); ok && cand.Mode == core.ModeInlineView && cand.FeatureCode != "" {
			if _, _, prov, found := p.registry.LookupFeature(cand.FeatureCode); found && p.cb.OnDetachSession != nil {
				subSig := ui.NewSignal("")
				subPh := ui.NewSignal("Filter or type input…")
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
	p.SubInput = ui.NewSignal("")
	p.SubPlaceholder = ui.NewSignal("Filter or type input…")
	p.ActiveSession.Set(nil)
	p.Query.Set("")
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
		Toast:          p.toast,
		CopyText:       p.copyText,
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
			// Re-open with fresh dedicated SubInput signals so detaching later preserves live reactive bindings!
			if _, _, prov, ok := p.registry.LookupFeature(sess.FeatureCode()); ok {
				p.SubInput = ui.NewSignal("")
				p.SubPlaceholder = ui.NewSignal("Filter or type input…")
				bound := prov.OpenSession(p.makeSessionContext(sess.FeatureCode(), p.Query.Peek(), p.effectivePayload()))
				if bound != nil {
					sess.Close()
					p.EnterSession(bound)
					return
				}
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
		target := clampHeight(sess.PreferredHeight()+92, 360, 620)
		p.cb.OnResizeHeight(target)
		return
	}
	var list []core.Candidate
	if p.candidates != nil {
		list = p.candidates.Peek()
	} else {
		list = p.registry.Search(p.Query.Peek(), p.Attached.Peek(), 40)
	}
	if len(list) == 0 && strings.TrimSpace(p.Query.Peek()) == "" && p.Attached.Peek().IsEmpty() {
		p.cb.OnResizeHeight(PanelCompactHeight)
		return
	}
	if len(list) == 0 {
		p.cb.OnResizeHeight(168)
		return
	}
	h := clampHeight(96+len(list)*PanelRowHeight, 168, PanelMaxListHeight)
	p.cb.OnResizeHeight(h)
}

func clampHeight(v, lo, hi int) int { return max(lo, min(v, hi)) }

var (
	omniRowStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Padding(12, 16),
		s.Gap(10),
		s.Align(s.Center),
		s.Width(s.Fill),
	)
	omniInputStyle = s.Of(
		s.Grow(1),
		s.FontSize(20),
		s.Background(s.Transparent),
		s.BorderColor(s.Transparent),
		s.Focused(s.BorderColor(s.Transparent)),
	)
	candRowBase = s.Of(
		s.Direction(s.Horizontal),
		s.Padding(7, 12),
		s.Gap(12),
		s.Align(s.Center),
		s.Radius(10),
		s.Width(s.Fill),
	)
	candRowSelected = s.Of(
		candRowBase,
		s.Background(s.Palette.Accent.Alpha(0.88)),
		s.TextColor(s.Palette.AccentText),
	)
	footerRowStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Padding(7, 16),
		s.Gap(14),
		s.Align(s.Center),
		s.Width(s.Fill),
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

	vibrant := c.Vibrancy()
	c.Root().Style(s.Dynamic(func() s.Attr {
		if vibrant.Get() {
			return s.Background(s.Transparent)
		}
		return s.Background(s.Palette.Surface)
	}))

	p.candidates = ui.NewMemoFunc(func() []core.Candidate {
		if p.ActiveSession.Get() != nil {
			return nil
		}
		return p.registry.Search(p.Query.Get(), p.Attached.Get(), 45)
	}, nil)

	ui.WatchFunc(p.candidates.Get, func(list, _ []core.Candidate) {
		if len(list) > 0 {
			cur := p.ChosenID.Peek()
			if cur == "" || !slices.ContainsFunc(list, func(it core.Candidate) bool { return it.ID == cur }) {
				p.ChosenID.Set(list[0].ID)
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
	p.renderActionPalette()

	ui.Column().Style(uikit.PageFill).Children(func() {
		p.renderOmniBar()
		ui.Divider()

		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Height(0)).Children(func() {
			sess := p.ActiveSession.Get()
			if sess != nil {
				sess.Render()
				return
			}
			p.renderCandidateList()
		})

		ui.Divider()
		p.renderFooter()
	})
}

func (p *PanelController) registerShortcuts() {
	ui.Shortcut(0, ui.KeyEscape, p.handleEscape)
	ui.Shortcut(0, ui.KeyDown, func() {
		if p.ActiveSession.Peek() == nil {
			p.moveChoice(1)
		}
	})
	ui.Shortcut(0, ui.KeyUp, func() {
		if p.ActiveSession.Peek() == nil {
			p.moveChoice(-1)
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
	ui.Shortcut(ui.Cmd, ui.KeyK, func() { p.paletteState.Open.Set(true) })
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
				p.toast("Attached clipboard context")
			}
		}
	})
}

func (p *PanelController) handleEscape() {
	if p.paletteState.Open.Peek() {
		p.paletteState.Open.Set(false)
		return
	}
	if p.ActiveSession.Peek() != nil {
		if p.SubInput.Peek() != "" {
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
	p.hide()
}

func (p *PanelController) renderOmniBar() {
	ui.Row().Style(omniRowStyle).Children(func() {
		sess := p.ActiveSession.Get()
		if sess != nil {
			// Active Tool Chip + SubInput + Actions + Detach + Pin
			ui.Row().Style(uikit.ChipAccent).OnClick(p.ExitSession).Label("Exit " + sess.Title()).Children(func() {
				if ic := sess.Icon(); ic != nil {
					ui.Icon(ic).Style(s.FontSize(15))
				}
				ui.Text(sess.Title()).Style(s.FontSize(13), s.FontWeight(s.Bold))
				ui.Text("×").Style(s.FontSize(13), s.Opacity(0.75))
			})

			p.subInputEl = ui.TextInput(p.SubInput).
				Placeholder(p.SubPlaceholder).
				Label("Tool SubInput").
				Style(omniInputStyle)
			p.subInputMounted = true

			ui.Button("Actions").Label("Tool Actions").OnClick(func() {
				p.paletteState.Open.Set(true)
			})
			ui.Button("Detach").Label("Detach to Window").OnClick(p.DetachActive)
		} else {
			// Root Search Icon + Optional Attached Payload Chip + Main Search Input
			ui.Icon(uikit.IconBolt).Style(s.FontSize(20), s.TextColor(s.Palette.Accent))

			att := p.Attached.Get()
			if !att.IsEmpty() {
				ui.Row().Style(uikit.ChipPayload).OnClick(func() {
					p.Attached.Set(core.Payload{})
				}).Label("Clear attached payload").Children(func() {
					ui.Text(att.Label).Style(s.FontSize(12), s.FontWeight(s.Bold))
					ui.Text("×").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			}

			p.mainInputEl = ui.TextInput(p.Query).
				Placeholder("Hi, myL4uncher — search apps, =math, json, cb, ~/path…").
				OnSubmit(p.activateSelected).
				Label("Search apps and tools").
				Style(omniInputStyle)
			p.mainInputMounted = true

			if p.cb.OnReadClip != nil && att.IsEmpty() {
				ui.Button("Paste Chip").Label("Attach Clipboard").OnClick(func() {
					if cp := p.cb.OnReadClip(); !cp.IsEmpty() {
						p.Attached.Set(cp)
					}
				})
			}
		}

		pinLabel := "Pin"
		if p.Pinned.Get() {
			pinLabel = "Pinned"
		}
		ui.Button(pinLabel).Label("Toggle Keep Open on Blur").OnClick(func() {
			p.Pinned.Update(func(v bool) bool { return !v })
		})
	})
}

func (p *PanelController) renderCandidateList() {
	list := p.candidates.Get()
	if len(list) == 0 {
		if strings.TrimSpace(p.Query.Get()) != "" || !p.Attached.Get().IsEmpty() {
			ui.Box().Style(s.Padding(20, 22)).Children(func() {
				ui.Text("No matching applications or tools found").Style(s.TextColor(s.Palette.TextMuted), s.FontSize(14))
			})
		}
		return
	}

	p.listEl = ui.List(p.candidates, func(c core.Candidate) string { return c.ID }, func(cand core.Candidate, r ui.ListRow) {
		ui.Row().Style(s.Dynamic(func() s.Attr {
			if r.Selected() {
				return candRowSelected
			}
			return candRowBase
		})).Children(func() {
			p.renderCandidateIcon(cand)
			ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
				ui.Text(cand.Title).Style(s.SingleLine(true), s.FontSize(14), s.FontWeight(s.Bold))
				if cand.Subtitle != "" {
					ui.Text(cand.Subtitle).Style(s.SingleLine(true), s.FontSize(11), s.Opacity(0.76))
				}
			})
			if cand.Badge != "" {
				ui.Text(cand.Badge).Style(s.Dynamic(func() s.Attr {
					if r.Selected() {
						return s.Of(uikit.BadgePill, s.Background(s.Palette.AccentText.Alpha(0.18)), s.TextColor(s.Palette.AccentText), s.BorderColor(s.Transparent))
					}
					return uikit.BadgePill
				}))
			}
		})
	}).Select(p.ChosenID).
		RowLabel(func(c core.Candidate) string { return c.Title }).
		RowStyle(s.Of(s.Padding(0), s.Background(s.Transparent))).
		OnActivate(func(core.Candidate) { p.activateSelected() }).
		Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Padding(6, 8), s.Background(s.Transparent))
}

func (p *PanelController) renderCandidateIcon(cand core.Candidate) {
	iconStyle := s.Of(s.Width(28), s.Height(28), s.NoShrink(true))
	if cand.Bitmap != nil {
		if bmp := cand.Bitmap(); bmp != nil {
			ui.Image(bmp).Style(iconStyle)
			return
		}
	}
	if cand.Icon != nil {
		ui.Box().Style(iconStyle, s.Radius(7), s.Background(s.Palette.Surface.Alpha(0.5)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(cand.Icon).Style(s.FontSize(17))
		})
		return
	}
	ui.Avatar(cand.Title, nil).Style(iconStyle)
}

func (p *PanelController) renderFooter() {
	ui.Row().Style(footerRowStyle).Children(func() {
		sess := p.ActiveSession.Get()
		if sess != nil {
			ui.Text(fmt.Sprintf("%s  ·  %s Detach  ·  %s Actions", sess.Title(), uikit.FormatShortcut("CmdOrCtrl+D"), uikit.FormatShortcut("CmdOrCtrl+K"))).
				Style(footerHintStyle, s.Grow(1))
			ui.Text("⌫/Esc Exit Tool").Style(footerHintStyle)
			return
		}
		count := len(p.candidates.Get())
		leftText := uikit.FormatShortcut(p.ShortcutHint.Get()) + " Summon"
		if count > 0 {
			leftText += "  ·  " + strconv.Itoa(count) + " matches"
		}
		ui.Text(leftText).Style(footerHintStyle, s.Grow(1))
		ui.Text(fmt.Sprintf("↑↓ Choose   ↵ Open   %s Actions   %s Settings", uikit.FormatShortcut("CmdOrCtrl+K"), uikit.FormatShortcut("CmdOrCtrl+,"))).
			Style(footerHintStyle)
	})
}

func (p *PanelController) renderActionPalette() {
	itemsMemo := ui.NewMemoFunc(func() []command.Item {
		p.paletteActs = map[string]func(){}
		var out []command.Item

		if sess := p.ActiveSession.Get(); sess != nil {
			for idx, act := range sess.Actions() {
				aCopy := act
				id := fmt.Sprintf("sess:%d:%s", idx, aCopy.ID)
				p.paletteActs[id] = aCopy.Run
				out = append(out, command.Item{
					ID:     id,
					Title:  aCopy.Title,
					Detail: aCopy.Detail,
				})
			}
			p.paletteActs["sys:detach"] = p.DetachActive
			out = append(out, command.Item{
				ID:       "sys:detach",
				Title:    "Detach Tool into Standalone Window",
				Detail:   "Keep this tool open while freeing the launcher bar",
				Keywords: "detach window float",
			})
			p.paletteActs["sys:exit"] = p.ExitSession
			out = append(out, command.Item{
				ID:     "sys:exit",
				Title:  "Exit Tool Back to Search",
				Detail: "Close active inline tool view",
			})
			return out
		}

		if cand, ok := p.selectedCandidate(); ok {
			host := p.hostContext()
			if cand.SecondaryActions != nil {
				for idx, act := range cand.SecondaryActions(host) {
					aCopy := act
					id := fmt.Sprintf("cand:%d:%s", idx, aCopy.ID)
					p.paletteActs[id] = aCopy.Run
					out = append(out, command.Item{
						ID:     id,
						Title:  aCopy.Title,
						Detail: aCopy.Detail,
					})
				}
			}
			cCopy := cand
			p.paletteActs["cand:primary"] = func() {
				if cCopy.Activate != nil {
					cCopy.Activate(host)
				}
			}
			out = slices.Insert(out, 0, command.Item{
				ID:     "cand:primary",
				Title:  "Open / Run: " + cCopy.Title,
				Detail: cCopy.Subtitle,
			})
		}
		if p.cb.OnOpenSettings != nil {
			p.paletteActs["sys:settings"] = func() {
				p.hide()
				p.cb.OnOpenSettings()
			}
			out = append(out, command.Item{
				ID:       "sys:settings",
				Title:    "Open Settings & Shortcut Preferences",
				Keywords: "settings preferences hotkeys",
			})
		}
		return out
	}, nil)

	command.Palette(p.paletteState, itemsMemo, func(id string) {
		if fn, ok := p.paletteActs[id]; ok && fn != nil {
			fn()
		}
	})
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
	idx = max(0, min(idx+delta, len(list)-1))
	p.ChosenID.Set(list[idx].ID)
	if p.listEl != nil {
		p.listEl.ScrollTo(idx, 0)
	}
}

func (p *PanelController) activateSelected() {
	cand, ok := p.selectedCandidate()
	if !ok || cand.Activate == nil {
		return
	}
	p.registry.RecordUse(cand.ID)
	cand.Activate(p.hostContext())
}
