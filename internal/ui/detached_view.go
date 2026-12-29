package ui

import (
	"fmt"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/nothing"
	"github.com/scriptk1d/nothing/palette"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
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
	return NewDetachedHostWithOnTop(sess, subInput, subPlaceholder, nil, setOnTop, closeWin)
}

// NewDetachedHostWithOnTop creates a controller sharing an optional AlwaysOnTop signal with the hosted session.
func NewDetachedHostWithOnTop(
	sess core.ToolSession,
	subInput *ui.Signal[string],
	subPlaceholder *ui.Signal[string],
	onTopSig *ui.Signal[bool],
	setOnTop func(bool),
	closeWin func(),
) *DetachedHost {
	if subInput == nil {
		subInput = ui.NewSignal("")
	}
	if subPlaceholder == nil {
		subPlaceholder = ui.NewSignal(i18n.T("输入子查询或内容…", "Filter or type input…"))
	}
	if onTopSig == nil {
		onTopSig = ui.NewSignal(false)
	}
	pal := nothing.NewPaletteController()
	if st := pal.State(); st != nil {
		st.Label = sess.Title() + " Actions"
	}
	return &DetachedHost{
		Session:        sess,
		SubInput:       subInput,
		SubPlaceholder: subPlaceholder,
		AlwaysOnTop:    onTopSig,
		SetAlwaysOnTop: setOnTop,
		CloseWindow:    closeWin,
		paletteCtrl:    pal,
	}
}

// ToggleAlwaysOnTop flips the window always-on-top state and applies it to the OS window.
func (d *DetachedHost) ToggleAlwaysOnTop() {
	next := !d.AlwaysOnTop.Peek()
	d.AlwaysOnTop.Set(next)
	if d.SetAlwaysOnTop != nil {
		d.SetAlwaysOnTop(next)
	}
}

// View renders the sharp-cornered detached tool window header bar and tool body.
func (d *DetachedHost) View() {
	c := ui.Current()
	uikit.ApplyRootSurface(c, false)
	if d.SetToast != nil {
		d.SetToast(c.Toast)
	}

	ui.Shortcut(ui.Cmd, ui.KeyK, func() { d.paletteCtrl.Toggle() })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyT, d.ToggleAlwaysOnTop)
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
		onTopLabel := "Toggle Always on Top (Pin Window)"
		if zh {
			onTopLabel = "切换常显示（窗口置顶）"
		}
		entries = append(entries, palette.Entry{
			ID:       "win:ontop",
			Title:    onTopLabel,
			OnSelect: d.ToggleAlwaysOnTop,
		})
		return entries
	}, nil)

	ui.Column().
		Style(uikit.RootFrameStyle(false)).
		Children(func() {
			ui.Row().Style(
				s.Direction(s.Horizontal),
				s.Height(46),
				s.Padding(0, 14),
				s.Gap(10),
				s.Align(s.Center),
				s.Width(s.Fill),
				s.Radius(0),
			).Children(func() {
				ui.Row().Style(uikit.ChipAccent).Children(func() {
					if ic := d.Session.Icon(); ic != nil {
						ui.Icon(ic).Style(s.Width(13), s.Height(13))
					}
					ui.Text(d.Session.Title()).Style(s.FontSize(12.5), s.FontWeight(s.Semibold))
				})

				if hf, ok := d.Session.(core.HeaderSearchFreeSession); ok && hf.HideDetachedSearchInput() {
					ui.Spacer()
				} else {
					uikit.SearchInput(d.SubInput, func() string { return d.SubPlaceholder.Get() }, nil)
				}

				if len(d.Session.Actions()) > 0 {
					uikit.SecondaryButtonSM(i18n.TFunc("动作", "Actions"), func() { d.paletteCtrl.Open() })
				}

				ui.Dynamic(func() {
					pinned := d.AlwaysOnTop.Get()
					zh := i18n.IsZH()
					lbl := "Pin on Top"
					tip := "Keep this window visible above other windows"
					if pinned {
						lbl = "Pinned: ON"
					}
					if zh {
						tip = "开启后窗口常显示在桌面最上层"
						if pinned {
							lbl = "常显示: 开启"
						} else {
							lbl = "常显示"
						}
					}
					uikit.ChipButton(lbl, tip, pinned, d.ToggleAlwaysOnTop)
				})
			})
			ui.Divider()
			ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Height(0)).Children(func() {
				d.Session.Render()
			})
		})
}
