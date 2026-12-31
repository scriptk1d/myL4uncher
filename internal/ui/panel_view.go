package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/nothing"
	"github.com/scriptk1d/nothing/dialog"
	"github.com/scriptk1d/nothing/palette"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

const (
	PanelWidth         = 720
	PanelCompactHeight = 56  // Single-line collapsed Omni-Bar height
	PanelEmptyHeight   = 144 // Shown only when a non-empty query yields 0 matches
	PanelMaxListHeight = 472
	PanelCanvasHeight  = 620 // Fixed OS surface canvas height on Linux so top Omni-Bar never shifts on Wayland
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

// PanelCallbacks connects PanelController to OS window operations.
type PanelCallbacks struct {
	OnHide           func()
	OnGripDragStart  func()
	OnResizeHeight   func(heightDIP int)
	OnDetachSession  func(sess core.ToolSession, subInput *ui.Signal[string], subPlaceholder *ui.Signal[string])
	OnOpenWindowSess func(sess core.ToolSession)
	OnOpenDetached   func(featureCode string, payload core.Payload)
	OnOpenSettings   func()
	OnCopyText       func(text string)
	OnReadClip       func() core.Payload
	OnSyncClip       func()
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
	VisibleHeight  *ui.Signal[int]
	Cloaked        *ui.Signal[bool]
	FixedCanvas    bool

	candidates       *ui.Memo[[]core.Candidate]
	listEl           *ui.ListElement[core.Candidate, string]
	mainInputEl      ui.Element
	subInputEl       ui.Element
	paletteCtrl      *palette.Controller
	confirmCtrl      *uikit.ConfirmController
	uiCtx            *ui.Context
	menuOpen         bool
	toastFn          func(string)
	toastErrorFn     func(string)
	toastUndoFn      func(string, string, func())
	mainInputMounted bool
	subInputMounted  bool
}

// NewPanelController constructs a Main Floating Panel controller.
func NewPanelController(registry *core.Registry, cb PanelCallbacks) *PanelController {
	pal := nothing.NewPaletteController()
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
		VisibleHeight:  ui.NewSignal(PanelCompactHeight),
		Cloaked:        ui.NewSignal(false),
		paletteCtrl:    pal,
		confirmCtrl:    uikit.NewConfirmController(),
	}
}

// PrepareSummon resets to a collapsed single-line bar (unless an active tool is open or recentPayload is non-empty).
func (p *PanelController) PrepareSummon(recentPayload core.Payload) {
	if p.ActiveSession.Peek() == nil {
		p.Query.Set("")
		p.UnfoldEmpty.Set(false)
		p.Attached.Set(recentPayload)
	}
	p.syncHeight()
}

// BlurInput clears UI text focus when the floating panel hides so the next summon
// transitions TextInput Active false->true after OS focus arrives and re-engages IME.
func (p *PanelController) BlurInput() {
	if p != nil && p.uiCtx != nil {
		p.uiCtx.Blur()
	}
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
	if featureCode == "clipboard.history" && p.cb.OnSyncClip != nil {
		p.cb.OnSyncClip()
	}
	feat, _, prov, ok := p.registry.LookupFeature(featureCode)
	if !ok {
		return false
	}
	if feat.Mode == core.ModeWindow {
		if feat.Code == "settings.open" && p.cb.OnOpenSettings != nil {
			p.cb.OnOpenSettings()
			return true
		}
		if p.cb.OnOpenDetached != nil {
			p.hide()
			p.cb.OnOpenDetached(featureCode, payload)
			return true
		}
	}
	p.SubInput = ui.NewSignal("")
	p.SubPlaceholder = ui.NewSignal(i18n.T("输入子查询或内容…", "Filter or type input…"))
	sess := prov.OpenSession(p.makeSessionContext(featureCode, p.Query.Peek(), payload))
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

// ExitSession closes the active inline tool session immediately and returns to root search mode.
func (p *PanelController) ExitSession() {
	sess := p.ActiveSession.Peek()
	if sess == nil {
		return
	}
	sess.Close()
	p.subInputMounted = false
	p.SubInput = ui.NewSignal("")
	p.SubPlaceholder = ui.NewSignal("")
	p.ActiveSession.Set(nil)
	p.UnfoldEmpty.Set(false)
	p.syncHeight()
	if p.mainInputMounted {
		p.mainInputEl.Focus()
	}
}

// RequestExitSession guards unsaved tool edits via dialog.Confirm (UI5) before closing the inline session.
func (p *PanelController) RequestExitSession() {
	sess := p.ActiveSession.Peek()
	if sess == nil {
		return
	}
	if ds, ok := sess.(core.DirtySession); ok && ds.HasUnsavedChanges() && p.confirmCtrl != nil {
		p.confirmCtrl.Ask(uikit.ConfirmRequest{
			Title:        i18n.T("放弃未保存的更改？", "Discard Unsaved Changes?"),
			Message:      i18n.T("当前工具存在尚未保存的修改。", "This tool has unsaved edits that have not been written yet."),
			Impact:       ds.UnsavedChangesSummary(),
			Severity:     dialog.SeverityWarning,
			ConfirmLabel: i18n.T("放弃并退出", "Discard & Exit"),
			CancelLabel:  i18n.T("继续编辑", "Keep Editing"),
			OnConfirm:    p.ExitSession,
		})
		return
	}
	p.ExitSession()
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
				sctx := p.makeSessionContext(cand.FeatureCode, p.Query.Peek(), cand.Payload)
				sctx.SubInput = subSig
				sctx.SubPlaceholder = subPh
				newSess := prov.OpenSession(sctx)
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
		OpenSettings: func() {
			if p.cb.OnOpenSettings != nil {
				p.cb.OnOpenSettings()
			}
		},
		RequestHide:  p.hide,
		RequestExit:  p.RequestExitSession,
		DetachWindow: p.DetachActive,
		SwitchFeature: func(nextCode string, nextPayload core.Payload) {
			p.MountFeature(nextCode, nextPayload)
		},
		Toast:      p.toast,
		ToastError: p.toastError,
		ToastUndo:  p.toastUndo,
		CopyText:   p.copyText,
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
			p.EnterSession(sess)
		},
	}
}

func (p *PanelController) effectivePayload() core.Payload {
	att := p.Attached.Peek()
	if !att.IsEmpty() {
		return att
	}
	q := strings.TrimSpace(p.Query.Peek())
	if q == "" {
		return core.Payload{}
	}
	ins := core.InspectText(q)
	if ins.Primary != core.PayloadEmpty && ins.Primary != core.PayloadText {
		return ins
	}
	if strings.Contains(q, "\n") {
		return ins
	}
	return core.Payload{}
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

func (p *PanelController) toastError(msg string) {
	if p.toastErrorFn != nil && msg != "" {
		p.toastErrorFn(msg)
		return
	}
	p.toast(msg)
}

func (p *PanelController) toastUndo(msg, actionLabel string, onUndo func()) {
	if p.toastUndoFn != nil && msg != "" {
		p.toastUndoFn(msg, actionLabel, onUndo)
		return
	}
	p.toast(msg)
}

func (p *PanelController) hide() {
	if p.cb.OnHide != nil {
		p.cb.OnHide()
	}
}

func (p *PanelController) computeTargetHeight() int {
	if p.paletteCtrl != nil && p.paletteCtrl.IsOpen() {
		return PanelCanvasHeight
	}
	if p.confirmCtrl != nil && p.confirmCtrl.IsOpen() {
		return max(360, PanelMaxListHeight)
	}
	if sess := p.ActiveSession.Peek(); sess != nil {
		return clampHeight(sess.PreferredHeight()+88, 340, PanelCanvasHeight)
	}
	var list []core.Candidate
	if p.candidates != nil {
		list = p.candidates.Peek()
	} else {
		list = p.registry.Search(p.Query.Peek(), p.Attached.Peek(), 45, p.UnfoldEmpty.Peek())
	}
	hasQueryOrAttach := strings.TrimSpace(p.Query.Peek()) != "" || !p.Attached.Peek().IsEmpty() || p.UnfoldEmpty.Peek()
	if len(list) == 0 && !hasQueryOrAttach {
		return PanelCompactHeight
	}
	if len(list) == 0 {
		return PanelEmptyHeight
	}
	return clampHeight(100+len(list)*PanelRowHeight, 152, PanelMaxListHeight)
}

func (p *PanelController) syncHeight() {
	target := p.computeTargetHeight()
	visTarget := target
	winTarget := target
	if p.menuOpen {
		// Ensure in-window drawn context menus opened on the 56px collapsed Omni-Bar have room
		// to render and receive pointer events without clipping.
		winTarget = max(winTarget, 280)
		if !p.FixedCanvas {
			visTarget = max(visTarget, 260)
		}
	}
	if p.VisibleHeight != nil && p.VisibleHeight.Peek() != visTarget {
		p.VisibleHeight.Set(visTarget)
	}
	if p.cb.OnResizeHeight != nil {
		p.cb.OnResizeHeight(winTarget)
	}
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

// View renders the solid opaque sharp-cornered Main Floating Panel.
func (p *PanelController) View() {
	c := ui.Current()
	p.uiCtx = c
	p.toastFn = func(msg string) { uikit.Notify(c, msg) }
	p.toastErrorFn = func(msg string) { uikit.NotifyError(c, msg) }
	p.toastUndoFn = func(msg, actionLabel string, onUndo func()) { uikit.NotifyUndo(c, msg, actionLabel, onUndo) }

	uikit.ApplyRootSurface(c, p.FixedCanvas)
	if p.confirmCtrl != nil {
		p.confirmCtrl.Mount()
	}

	ui.Watch(c.PopoverMenuOpen, func(open, _ bool) {
		p.menuOpen = open
		p.syncHeight()
	})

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
	if st := p.paletteCtrl.State(); st != nil && st.Open != nil {
		ui.Watch(st.Open.Get, func(_, _ bool) {
			p.syncHeight()
		})
	}
	p.syncHeight()

	p.registerShortcuts()
	p.mountActionPalette()

	// Top-anchored layout container: on Linux (Wayland/X11), the OS window keeps a constant
	// fixed canvas height (PanelCanvasHeight) while this outer box clips the visible opaque card
	// to VisibleHeight at Y=0, preventing Wayland compositors from recentering the window on type.
	ui.Column().
		Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.Start), s.Background(s.Transparent)).
		Children(func() {
			ui.Box().
				Style(
					s.Width(s.Fill),
					s.MaxHeight(s.Fill),
					s.NoShrink(true),
					s.Overflow(s.Clip),
					s.Dynamic(func() s.Attr {
						h := p.VisibleHeight.Get()
						cloaked := p.Cloaked != nil && p.Cloaked.Get()
						if p.FixedCanvas && h > 0 {
							if cloaked {
								return s.Of(s.Height(float32(h)), s.Opacity(0))
							}
							return s.Height(float32(h))
						}
						if cloaked {
							return s.Of(s.Height(s.Fill), s.Opacity(0))
						}
						return s.Height(s.Fill)
					}),
				).
				Children(func() {
					ui.Column().
						OnKey(func(ev ui.KeyEvent) bool {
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
						Style(uikit.RootFrameStyle(true)).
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
				})
		})
}

func (p *PanelController) registerShortcuts() {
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
		if sess := p.ActiveSession.Peek(); sess != nil && sess.FeatureCode() != "notes.scratchpad" && p.subInputMounted && p.SubInput.Peek() == "" {
			p.RequestExitSession()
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
	if p.confirmCtrl != nil && p.confirmCtrl.IsOpen() {
		return
	}
	if sess := p.ActiveSession.Peek(); sess != nil {
		if sess.FeatureCode() != "notes.scratchpad" && p.SubInput.Peek() != "" {
			p.SubInput.Set("")
			return
		}
		p.RequestExitSession()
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

// renderOmniBar renders a clean minimalist summoned bar: leading bolt drag handle +
// text-free search input with zero placeholder text and zero right-side icons.
func (p *PanelController) renderOmniBar() {
	ui.Row().
		Style(omniRowStyle).
		Children(func() {
			ui.DynamicOn(p.ActiveSession.Get, func(sess core.ToolSession) {
				if sess != nil {
					p.mainInputMounted = false
					ui.ButtonBase().
						Focusable().
						Label("Exit "+sess.Title()).
						Tooltip(i18n.TFunc("退出当前工具并返回搜索 (Esc)", "Exit active tool back to search (Esc)")).
						OnClick(p.RequestExitSession).
						Style(uikit.ChipAccent, s.Cursor(s.CursorPointer), s.Hover(s.BorderColor(s.Palette.AccentHover))).
						Children(func() {
							if ic := sess.Icon(); ic != nil {
								ui.Icon(ic).Style(s.Width(13), s.Height(13))
							}
							ui.Text(sess.Title()).Style(s.FontSize(12.5), s.FontWeight(s.Semibold))
							ui.Text("×").Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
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
					return
				}

				// Dedicated leading drag grip: ONLY left-button press on this grip initiates
				// window dragging or arms drag-coordinate persistence, never clicks in TextInput
				// or right-click context menu invocations.
				ui.Box().
					ObserveInput(func(ev ui.InputEvent) {
						if ev.Kind == ui.InputPointerDown && ev.Button == 0 && p.cb.OnGripDragStart != nil {
							p.cb.OnGripDragStart()
						}
					}).
					DragWindow().
					OnWindowDoubleClick(func() {}).
					Tooltip(i18n.TFunc("按住拖动可调整唤起位置（自动记忆）", "Drag to reposition launcher bar")).
					Style(
						s.Width(28),
						s.Height(28),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Cursor(s.CursorMove),
						s.NoShrink(true),
					).
					ContextMenu(func(m *ui.Menu) {
						uikit.StyleMenu(m)
						m.Item(i18n.T("展开全部工具与命令", "Show All Tools & Actions")).OnClick(func() {
							p.UnfoldEmpty.Set(true)
						})
						if p.Pinned.Peek() {
							m.Item(i18n.T("取消固定面板（失焦自动收起）", "Unpin Panel")).OnClick(func() {
								p.Pinned.Set(false)
							})
						} else {
							m.Item(i18n.T("固定面板（失焦保持显示）", "Pin Panel Open")).OnClick(func() {
								p.Pinned.Set(true)
							})
						}
						if p.cb.OnOpenSettings != nil {
							m.Separator()
							m.Item(i18n.T("打开设置中心…", "Settings…")).OnClick(func() {
								p.hide()
								p.cb.OnOpenSettings()
							})
						}
					}).
					Children(func() {
						ui.Icon(uikit.IconBolt).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.Accent))
					})

				ui.Show(func() bool { return !p.Attached.Get().IsEmpty() }, func() {
					ui.ButtonBase().
						Focusable().
						Label("Clear attached payload").
						Tooltip(i18n.TFunc("清除已附加的内容上下文 (Esc)", "Clear attached payload (Esc)")).
						OnClick(func() { p.Attached.Set(core.Payload{}) }).
						Style(uikit.ChipPayload, s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover))).
						Children(func() {
							ui.Text(func() string { return p.Attached.Get().Label }).Style(s.FontSize(12), s.FontWeight(s.Semibold))
							ui.Text("×").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						})
				})

				p.subInputMounted = false
				p.mainInputEl = ui.TextInput(p.Query).
					Placeholder("").
					OnTextKey(p.interceptSummonTextKey).
					OnSubmit(p.activateSelected).
					Label("Search apps and tools").
					AutoFocus().
					FocusRing(false).
					Style(omniInputStyle)
				p.mainInputMounted = true
			})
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
			cCopy := cand
			ui.Row().
				ContextMenu(func(m *ui.Menu) {
					uikit.StyleMenu(m)
					p.ChosenID.Set(cCopy.ID)
					host := p.hostContext()
					if cCopy.Activate != nil {
						m.Item(i18n.T("打开 / 执行", "Open / Run")).OnClick(func() {
							p.registry.RecordUse(cCopy.ID)
							cCopy.Activate(host)
						})
					}
					if cCopy.Mode == core.ModeInlineView && cCopy.FeatureCode != "" && host.OpenDetached != nil {
						m.Item(i18n.T("在独立窗口中打开", "Open in Standalone Window")).OnClick(func() {
							p.registry.RecordUse(cCopy.ID)
							host.OpenDetached(cCopy.FeatureCode, cCopy.Payload)
						})
					}
					if cCopy.SecondaryActions != nil {
						acts := cCopy.SecondaryActions(host)
						if len(acts) > 0 {
							m.Separator()
							for _, act := range acts {
								aCopy := act
								it := m.Item(aCopy.Title)
								if aCopy.Destructive {
									it.Danger()
								}
								it.OnClick(func() {
									if aCopy.Run != nil {
										aCopy.Run()
									}
								})
							}
						}
					}
					m.Separator()
					m.Item(i18n.T("复制名称", "Copy Title")).OnClick(func() {
						p.copyText(cCopy.Title)
					})
					if strings.TrimSpace(cCopy.Subtitle) != "" {
						m.Item(i18n.T("复制详情文本", "Copy Subtitle")).OnClick(func() {
							p.copyText(cCopy.Subtitle)
						})
					}
				}).
				Style(s.Dynamic(func() s.Attr {
					if r.Selected() {
						return uikit.SelectedRowStyle(candRowBase)
					}
					return candRowBase
				})).
				Children(func() {
					p.renderCandidateIcon(cand)
					ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
						ui.Text(cand.Title).Style(s.SingleLine(true), s.FontSize(13.5), s.FontWeight(s.Semibold))
						if cand.Subtitle != "" {
							ui.Text(cand.Subtitle).Style(s.SingleLine(true), s.FontSize(11), s.Dynamic(func() s.Attr {
								if r.Selected() {
									return s.TextColor(s.Palette.AccentText)
								}
								return s.TextColor(s.Palette.TextMuted)
							}))
						}
					})
					if cand.Badge != "" {
						ui.Text(cand.Badge).Style(s.Dynamic(func() s.Attr {
							if r.Selected() {
								return s.Of(
									uikit.BadgePill,
									s.Background(s.Palette.Surface),
									s.TextColor(s.Palette.Text),
									s.BorderColor(s.Palette.AccentText),
								)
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
					}).Style(s.Font("monospace"), s.FontSize(10.5), s.Width(14), s.NoShrink(true), s.Dynamic(func() s.Attr {
						if r.Selected() {
							return s.TextColor(s.Palette.AccentText)
						}
						return s.TextColor(s.Palette.TextMuted)
					}))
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
					return fmt.Sprintf("%s 呼出/关闭  ·  %d 项结果", hk, count)
				}
				return hk + " Toggle  ·  " + strconv.Itoa(count) + " matches"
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
	ui.DynamicOn(i18n.LangSignal.Get, func(_ string) {
		palette.MountWithOptions(p.paletteCtrl, palette.Options{
			Label:       i18n.TFunc("快捷动作", "Actions"),
			Placeholder: i18n.TFunc("筛选快捷动作与配色方案…", "Filter actions & color schemes…"),
			EmptyText:   i18n.TFunc("未找到匹配的动作或配色方案", "No matching actions or color schemes"),
			Height:      336,
		}, func() []palette.Entry {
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
						Keywords: "detach window float", Shortcut: palette.Shortcut{Mods: ui.Cmd, Key: ui.KeyD},
						OnSelect: p.DetachActive,
					},
					palette.Entry{
						ID: "sys:exit", Title: exitTitle, Detail: exitDetail,
						OnSelect: p.RequestExitSession,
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
					Shortcut: palette.Shortcut{Mods: ui.Cmd, Key: ui.KeyComma},
					OnSelect: func() {
						p.hide()
						p.cb.OnOpenSettings()
					},
				})
			}

			for _, te := range palette.ThemeEntries(uikit.ThemeMgr, true) {
				entry := te
				schemeName := strings.TrimPrefix(entry.ID, "theme:")
				if zh {
					entry.Title = "切换配色: " + schemeName
					entry.Detail = "立即切换界面外观配色方案"
				} else {
					entry.Title = "Theme: " + schemeName
					entry.Detail = "Switch active interface color scheme"
				}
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
