package ui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
)

// DetachedHost manages an independent resizable OS window hosting a live ToolSession.
type DetachedHost struct {
	Session        core.ToolSession
	SubInput       *ui.Signal[string]
	SubPlaceholder *ui.Signal[string]
	AlwaysOnTop    *ui.Signal[bool]
	SetAlwaysOnTop func(bool)
	CloseWindow    func()

	paletteState *command.State
	paletteActs  map[string]func()
}

// NewDetachedHost creates a controller for a detached built-in tool window.
func NewDetachedHost(
	sess core.ToolSession,
	subInput *ui.Signal[string],
	subPlaceholder *ui.Signal[string],
	setOnTop func(bool),
	closeWin func(),
) *DetachedHost {
	if subInput == nil {
		subInput = ui.NewSignal("")
	}
	if subPlaceholder == nil {
		subPlaceholder = ui.NewSignal("Filter or type input…")
	}
	pal := command.NewState()
	pal.Label = sess.Title() + " Actions"
	return &DetachedHost{
		Session:        sess,
		SubInput:       subInput,
		SubPlaceholder: subPlaceholder,
		AlwaysOnTop:    ui.NewSignal(false),
		SetAlwaysOnTop: setOnTop,
		CloseWindow:    closeWin,
		paletteState:   pal,
		paletteActs:    map[string]func(){},
	}
}

// View renders the detached tool window header bar (with SubInput & Always-on-Top pin) and tool body.
func (d *DetachedHost) View() {
	ui.Shortcut(ui.Cmd, ui.KeyK, func() { d.paletteState.Open.Set(true) })
	ui.Shortcut(ui.Cmd, ui.KeyW, func() {
		if d.CloseWindow != nil {
			d.CloseWindow()
		}
	})

	itemsMemo := ui.NewMemoFunc(func() []command.Item {
		d.paletteActs = map[string]func(){}
		var items []command.Item
		for i, act := range d.Session.Actions() {
			aCopy := act
			id := fmt.Sprintf("act:%d:%s", i, aCopy.ID)
			d.paletteActs[id] = aCopy.Run
			items = append(items, command.Item{
				ID:     id,
				Title:  aCopy.Title,
				Detail: aCopy.Detail,
			})
		}
		d.paletteActs["win:ontop"] = d.toggleOnTop
		items = append(items, command.Item{
			ID:    "win:ontop",
			Title: "Toggle Always on Top",
		})
		return items
	}, nil)

	command.Palette(d.paletteState, itemsMemo, func(id string) {
		if fn := d.paletteActs[id]; fn != nil {
			fn()
		}
	})

	ui.Column().Style(uikit.PageFill).Children(func() {
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Padding(10, 14),
			s.Gap(10),
			s.Align(s.Center),
			s.Width(s.Fill),
		).Children(func() {
			ui.Row().Style(uikit.ChipAccent).Children(func() {
				if ic := d.Session.Icon(); ic != nil {
					ui.Icon(ic).Style(s.FontSize(15))
				}
				ui.Text(d.Session.Title()).Style(s.FontSize(13), s.FontWeight(s.Bold))
			})

			ui.TextInput(d.SubInput).
				Placeholder(d.SubPlaceholder).
				Label("Detached Tool SubInput").
				Style(s.Grow(1))

			if len(d.Session.Actions()) > 0 {
				ui.Button("Actions").OnClick(func() { d.paletteState.Open.Set(true) })
			}

			pinText := "Pin Top"
			if d.AlwaysOnTop.Get() {
				pinText = "Pinned Top"
			}
			ui.Button(pinText).Label("Always on Top").OnClick(d.toggleOnTop)
		})
		ui.Divider()
		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Height(0)).Children(func() {
			d.Session.Render()
		})
	})
}

func (d *DetachedHost) toggleOnTop() {
	next := !d.AlwaysOnTop.Peek()
	d.AlwaysOnTop.Set(next)
	if d.SetAlwaysOnTop != nil {
		d.SetAlwaysOnTop(next)
	}
}
