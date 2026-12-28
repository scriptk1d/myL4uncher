package ui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/nothing"
	"github.com/scriptk1d/nothing/palette"
)

// DetachedHost manages an independent resizable OS window hosting a live ToolSession.
type DetachedHost struct {
	Session        core.ToolSession
	SubInput       *ui.Signal[string]
	SubPlaceholder *ui.Signal[string]
	AlwaysOnTop    *ui.Signal[bool]
	SetAlwaysOnTop func(bool)
	CloseWindow    func()
	SetToast       func(func(string))

	paletteCtrl *palette.Controller
}

// NewDetachedHost creates a controller for a detached built-in tool window powered by `nothing`.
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
		subPlaceholder = ui.NewSignal(i18n.T("输入子查询或内容…", "Filter or type input…"))
	}
	pal := nothing.NewPaletteController()
	if st := pal.State(); st != nil {
		st.Label = sess.Title() + " Actions"
	}
	return &DetachedHost{
		Session:        sess,
		SubInput:       subInput,
		SubPlaceholder: subPlaceholder,
		AlwaysOnTop:    ui.NewSignal(false),
		SetAlwaysOnTop: setOnTop,
		CloseWindow:    closeWin,
		paletteCtrl:    pal,
	}
}

// View renders the sharp-cornered detached tool window header bar and tool body.
func (d *DetachedHost) View() {
	c := ui.Current()
	uikit.ApplyRootSurface(c, false, true)
	if d.SetToast != nil {
		d.SetToast(c.Toast)
	}

	ui.Shortcut(ui.Cmd, ui.KeyK, func() { d.paletteCtrl.Toggle() })
	ui.Shortcut(ui.Cmd, ui.KeyW, func() {
		if d.CloseWindow != nil {
			d.CloseWindow()
		}
	})

	palette.Mount(d.paletteCtrl, func() []palette.Entry {
		zh := i18n.IsZH()
		var entries []palette.Entry
		for i, act := range d.Session.Actions() {
			aCopy := act
			entries = append(entries, palette.Entry{
				ID:       fmt.Sprintf("act:%d:%s", i, aCopy.ID),
				Title:    aCopy.Title,
				Detail:   aCopy.Detail,
				OnSelect: aCopy.Run,
			})
		}
		onTopLabel := "Toggle Always on Top"
		if zh {
			onTopLabel = "切换窗口置顶"
		}
		entries = append(entries, palette.Entry{
			ID:       "win:ontop",
			Title:    onTopLabel,
			OnSelect: d.toggleOnTop,
		})
		return entries
	}, nil)

	ui.Column().
		Style(uikit.RootFrameStyle(false, true)).
		Draw(func(painter *ui.Painter, box ui.Rect) {
			uikit.DrawLiquidGlassBezel(painter, box, true)
		}).
		Children(func() {
			ui.Row().Style(
				s.Direction(s.Horizontal),
				s.Height(46),
				s.Padding(0, 14),
				s.Gap(10),
				s.Align(s.Center),
				s.Width(s.Fill),
				s.Radius(0),
			).MaterialFunc(uikit.HeaderBlurMaterial).Children(func() {
				ui.Row().Style(uikit.ChipAccent).Children(func() {
					if ic := d.Session.Icon(); ic != nil {
						ui.Icon(ic).Style(s.Width(13), s.Height(13))
					}
					ui.Text(d.Session.Title()).Style(s.FontSize(12.5), s.FontWeight(s.Semibold))
				})

				uikit.SearchInput(d.SubInput, func() string { return d.SubPlaceholder.Get() }, nil)

				if len(d.Session.Actions()) > 0 {
					uikit.SecondaryButtonSM(i18n.TFunc("动作", "Actions"), func() { d.paletteCtrl.Open() })
				}

				uikit.IconButton(uikit.IconPin, i18n.T("窗口置顶", "Always on Top"), d.AlwaysOnTop.Get, d.toggleOnTop)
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
