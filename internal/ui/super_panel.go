package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

const (
	SuperPanelWidth  = 360
	SuperPanelHeight = 406
)

// SuperPanelController drives the cursor-anchored context quick-action panel.
type SuperPanelController struct {
	registry     *core.Registry
	Payload      *ui.Signal[core.Payload]
	Items        *ui.Signal[[]core.Candidate]
	ChosenID     *ui.Signal[string]
	ShortcutHint *ui.Signal[string]
	Cloaked      *ui.Signal[bool]
	FixedCanvas  bool

	OnHide         func()
	MakeHostCtx    func() core.HostContext
	OpenInLauncher func(featureCode string, payload core.Payload)

	listEl *ui.ListElement[core.Candidate, string]
}

// NewSuperPanelController constructs the Super Panel UI controller.
func NewSuperPanelController(
	registry *core.Registry,
	onHide func(),
	makeHost func() core.HostContext,
	openInLauncher func(string, core.Payload),
) *SuperPanelController {
	return &SuperPanelController{
		registry:       registry,
		Payload:        ui.NewSignalFunc(core.Payload{}, nil),
		Items:          ui.NewSignalFunc[[]core.Candidate](nil, nil),
		ChosenID:       ui.NewSignal(""),
		ShortcutHint:   ui.NewSignal("Alt+Shift+C"),
		Cloaked:        ui.NewSignal(false),
		OnHide:         onHide,
		MakeHostCtx:    makeHost,
		OpenInLauncher: openInLauncher,
	}
}

// LoadContext refreshes the Super Panel's payload and matched action list before showing.
func (sp *SuperPanelController) LoadContext(payload core.Payload) {
	sp.Payload.Set(payload)
	cands := sp.registry.SuperPanelCandidates(payload, 14)
	sp.Items.Set(cands)
	if len(cands) > 0 {
		sp.ChosenID.Set(cands[0].ID)
	} else {
		sp.ChosenID.Set("")
	}
}

var spRowBase = s.Of(
	s.Direction(s.Horizontal),
	s.Height(46),
	s.Padding(0, 10),
	s.Gap(10),
	s.Align(s.Center),
	s.Radius(0),
	s.Width(s.Fill),
)

// View renders the solid opaque zero-radius Super Panel UI.
func (sp *SuperPanelController) View() {
	c := ui.Current()
	uikit.ApplyRootSurface(c, sp.FixedCanvas)

	hideNow := func() {
		if sp.OnHide != nil {
			sp.OnHide()
		}
	}

	ui.DynamicOn(sp.ShortcutHint.Get, func(acc string) {
		if ks, err := ui.ParseKeyShortcut(acc); err == nil && ks.Key != 0 {
			ui.Shortcut(ks.Mods, ks.Key, hideNow)
		}
	})
	ui.Shortcut(0, ui.KeyEscape, hideNow)
	ui.Shortcut(0, ui.KeyDown, func() { sp.move(1) })
	ui.Shortcut(0, ui.KeyUp, func() { sp.move(-1) })
	ui.Shortcut(0, ui.KeyEnter, sp.activateSelected)
	ui.Shortcut(ui.Cmd, ui.KeyD, sp.detachSelected)

	numKeys := []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}
	for idx, k := range numKeys {
		iCopy := idx
		ui.Shortcut(0, k, func() { sp.activateIndex(iCopy) })
	}

	ui.Column().
		OnKey(func(ev ui.KeyEvent) bool {
			if MatchesAccelerator(ev.Mods, ev.Key, sp.ShortcutHint.Peek()) {
				hideNow()
				return true
			}
			return false
		}).
		Style(uikit.RootFrameStyle(true), s.Dynamic(func() s.Attr {
			if sp.Cloaked != nil && sp.Cloaked.Get() {
				return s.Opacity(0)
			}
			return s.Attr{}
		})).
		Children(func() {
			ui.Row().
				DragWindow().
				OnWindowDoubleClick(func() {}).
				Style(s.Direction(s.Horizontal), s.Height(40), s.Padding(0, 8, 0, 12), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).
				Children(func() {
					ui.Icon(uikit.IconBolt).Style(s.TextColor(s.Palette.Accent), s.Width(15), s.Height(15))
					ui.Text(func() string {
						pay := sp.Payload.Get()
						if !pay.IsEmpty() && strings.TrimSpace(pay.Label) != "" {
							return pay.Label
						}
						if i18n.IsZH() {
							return "超级面板 · 快捷动作"
						}
						return "Super Panel · Quick Actions"
					}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.SingleLine(true), s.Grow(1))
					uikit.IconButton(uikit.IconClose, i18n.T("关闭 (Esc)", "Close (Esc)"), nil, hideNow)
				})
			ui.Divider()

			ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Height(0)).Children(func() {
				ui.Show(func() bool { return len(sp.Items.Get()) == 0 }, func() {
					ui.Box().Style(s.Padding(16, 16)).Children(func() {
						ui.Text(i18n.TFunc("暂无匹配的超级面板动作，可在设置中固定常用工具", "No matching Super Panel actions — pin tools in Settings")).
							Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					})
				}, func() {
					sp.listEl = ui.List(sp.Items, func(c core.Candidate) string { return c.ID }, func(cand core.Candidate, r ui.ListRow) {
						cCopy := cand
						ui.Row().
							ContextMenu(func(m *ui.Menu) {
								uikit.StyleMenu(m)
								sp.ChosenID.Set(cCopy.ID)
								m.Item(i18n.T("立即执行", "Run Action")).OnClick(func() {
									sp.activateCandidate(cCopy)
								})
								if cCopy.FeatureCode != "" && sp.MakeHostCtx != nil {
									m.Item(i18n.T("在独立窗口中打开", "Open in Standalone Window")).OnClick(func() {
										sp.ChosenID.Set(cCopy.ID)
										sp.detachSelected()
									})
								}
								if sp.MakeHostCtx != nil {
									if host := sp.MakeHostCtx(); host.CopyText != nil {
										m.Separator()
										m.Item(i18n.T("复制动作标题", "Copy Title")).OnClick(func() {
											host.CopyText(cCopy.Title)
										})
									}
								}
							}).
							Style(s.Dynamic(func() s.Attr {
								if r.Selected() {
									return uikit.SelectedRowStyle(spRowBase)
								}
								return spRowBase
							})).
							Children(func() {
								if cand.Icon != nil {
									ui.Icon(cand.Icon).Style(s.Width(15), s.Height(15), s.NoShrink(true))
								}
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
									ui.Text(cand.Title).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.SingleLine(true))
									ui.Text(cand.Subtitle).Style(s.FontSize(11), s.SingleLine(true), s.Dynamic(func() s.Attr {
										if r.Selected() {
											return s.TextColor(s.Palette.AccentText)
										}
										return s.TextColor(s.Palette.TextMuted)
									}))
								})
								ui.Text(func() string {
									idx := r.Index()
									if idx >= 0 && idx < 9 {
										return fmt.Sprintf("%d", idx+1)
									}
									return ""
								}).Style(s.Font("monospace"), s.FontSize(11), s.NoShrink(true), s.Dynamic(func() s.Attr {
									if r.Selected() {
										return s.TextColor(s.Palette.AccentText)
									}
									return s.TextColor(s.Palette.TextMuted)
								}))
							})
					}).Select(sp.ChosenID).
						RowHeight(46).
						RowLabel(func(c core.Candidate) string { return c.Title }).
						RowStyle(s.Of(s.Padding(0), s.Radius(0), s.Background(s.Transparent))).
						OnActivate(func(core.Candidate) { sp.activateSelected() }).
						Style(s.Grow(1), s.Width(s.Fill), s.Padding(6), s.Background(s.Transparent))
				})
			})

			ui.Divider()
			ui.Row().Style(s.Direction(s.Horizontal), s.Height(28), s.Padding(0, 12), s.Align(s.Center)).Children(func() {
				ui.Text(i18n.TFunc("1-9 / ↵ 执行  ·  Ctrl+D 独立窗口  ·  Esc 关闭", "1-9 / ↵ Run  ·  Cmd/Ctrl+D Detach  ·  Esc Close")).
					Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
		})
}

func (sp *SuperPanelController) move(delta int) {
	list := sp.Items.Peek()
	if len(list) == 0 {
		return
	}
	idx := slices.IndexFunc(list, func(c core.Candidate) bool { return c.ID == sp.ChosenID.Peek() })
	if idx < 0 {
		idx = 0
	} else {
		idx = (idx + delta + len(list)) % len(list)
	}
	sp.ChosenID.Set(list[idx].ID)
	if sp.listEl != nil {
		sp.listEl.ScrollTo(idx, 0)
	}
}

func (sp *SuperPanelController) detachSelected() {
	list := sp.Items.Peek()
	idx := slices.IndexFunc(list, func(c core.Candidate) bool { return c.ID == sp.ChosenID.Peek() })
	if idx < 0 {
		return
	}
	cand := list[idx]
	if cand.FeatureCode == "" || sp.MakeHostCtx == nil {
		return
	}
	host := sp.MakeHostCtx()
	if host.OpenDetached == nil {
		return
	}
	if sp.OnHide != nil {
		sp.OnHide()
	}
	sp.registry.RecordUse(cand.ID)
	host.OpenDetached(cand.FeatureCode, sp.Payload.Peek())
}

func (sp *SuperPanelController) activateIndex(idx int) {
	list := sp.Items.Peek()
	if idx < 0 || idx >= len(list) {
		return
	}
	sp.ChosenID.Set(list[idx].ID)
	sp.activateCandidate(list[idx])
}

func (sp *SuperPanelController) activateSelected() {
	list := sp.Items.Peek()
	idx := slices.IndexFunc(list, func(c core.Candidate) bool { return c.ID == sp.ChosenID.Peek() })
	if idx < 0 {
		return
	}
	sp.activateCandidate(list[idx])
}

func (sp *SuperPanelController) activateCandidate(cand core.Candidate) {
	if sp.OnHide != nil {
		sp.OnHide()
	}
	sp.registry.RecordUse(cand.ID)
	if cand.Mode == core.ModeInlineView && cand.FeatureCode != "" && sp.OpenInLauncher != nil {
		sp.OpenInLauncher(cand.FeatureCode, sp.Payload.Peek())
		return
	}
	if cand.Activate != nil && sp.MakeHostCtx != nil {
		cand.Activate(sp.MakeHostCtx())
		return
	}
	if cand.FeatureCode != "" && sp.OpenInLauncher != nil {
		sp.OpenInLauncher(cand.FeatureCode, sp.Payload.Peek())
	}
}
