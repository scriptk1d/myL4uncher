package ui

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
)

const (
	SuperPanelWidth  = 360
	SuperPanelHeight = 410
)

// SuperPanelController drives the cursor-anchored context quick-action panel.
type SuperPanelController struct {
	registry *core.Registry
	Payload  *ui.Signal[core.Payload]
	Items    *ui.Signal[[]core.Candidate]
	ChosenID *ui.Signal[string]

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

var (
	spRowBase = s.Of(
		s.Direction(s.Horizontal),
		s.Padding(7, 10),
		s.Gap(10),
		s.Align(s.Center),
		s.Radius(8),
		s.Width(s.Fill),
	)
	spRowChosen = s.Of(
		spRowBase,
		s.Background(s.Palette.Accent.Alpha(0.88)),
		s.TextColor(s.Palette.AccentText),
	)
)

// View renders the Super Panel UI.
func (sp *SuperPanelController) View() {
	c := ui.Current()
	vibrant := c.Vibrancy()
	c.Root().Style(s.Dynamic(func() s.Attr {
		if vibrant.Get() {
			return s.Background(s.Transparent)
		}
		return s.Of(s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(14))
	}))

	ui.Shortcut(0, ui.KeyEscape, func() {
		if sp.OnHide != nil {
			sp.OnHide()
		}
	})
	ui.Shortcut(0, ui.KeyDown, func() { sp.move(1) })
	ui.Shortcut(0, ui.KeyUp, func() { sp.move(-1) })
	ui.Shortcut(0, ui.KeyEnter, sp.activateSelected)

	// Number keys 1..9 trigger quick actions immediately
	numKeys := []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}
	for idx, k := range numKeys {
		iCopy := idx
		ui.Shortcut(0, k, func() { sp.activateIndex(iCopy) })
	}

	ui.Column().Style(uikit.PageFill).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Padding(10, 12), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			ui.Icon(uikit.IconBolt).Style(s.TextColor(s.Palette.Accent), s.FontSize(16))
			pay := sp.Payload.Get()
			header := "Super Panel · Quick Actions"
			if !pay.IsEmpty() {
				header = pay.Label
			}
			ui.Text(header).Style(s.FontSize(13), s.FontWeight(s.Bold), s.SingleLine(true), s.Grow(1))
		})
		ui.Divider()

		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Height(0)).Children(func() {
			sp.listEl = ui.List(sp.Items, func(c core.Candidate) string { return c.ID }, func(cand core.Candidate, r ui.ListRow) {
				idx := slices.IndexFunc(sp.Items.Peek(), func(it core.Candidate) bool { return it.ID == cand.ID })
				ui.Row().Style(s.Dynamic(func() s.Attr {
					if r.Selected() {
						return spRowChosen
					}
					return spRowBase
				})).Children(func() {
					if cand.Icon != nil {
						ui.Icon(cand.Icon).Style(s.FontSize(16))
					}
					ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
						ui.Text(cand.Title).Style(s.FontSize(13), s.FontWeight(s.Bold), s.SingleLine(true))
						ui.Text(cand.Subtitle).Style(s.FontSize(11), s.Opacity(0.75), s.SingleLine(true))
					})
					if idx >= 0 && idx < 9 {
						ui.Text(fmt.Sprintf("%d", idx+1)).Style(s.FontSize(11), s.Opacity(0.7))
					}
				})
			}).Select(sp.ChosenID).
				RowLabel(func(c core.Candidate) string { return c.Title }).
				RowStyle(s.Of(s.Padding(0), s.Background(s.Transparent))).
				OnActivate(func(core.Candidate) { sp.activateSelected() }).
				Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Padding(6), s.Background(s.Transparent))
		})

		ui.Divider()
		ui.Row().Style(s.Direction(s.Horizontal), s.Padding(6, 12)).Children(func() {
			ui.Text("1-9 / ↵ Run Action   ·   Esc Close").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func (sp *SuperPanelController) move(delta int) {
	list := sp.Items.Peek()
	if len(list) == 0 {
		return
	}
	idx := slices.IndexFunc(list, func(c core.Candidate) bool { return c.ID == sp.ChosenID.Peek() })
	idx = max(0, min(idx+delta, len(list)-1))
	sp.ChosenID.Set(list[idx].ID)
	if sp.listEl != nil {
		sp.listEl.ScrollTo(idx, 0)
	}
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
	}
}
