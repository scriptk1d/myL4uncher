package ui

import (
	"fmt"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/nothing"
	"github.com/scriptk1d/nothing/components"
	"github.com/scriptk1d/nothing/dialog"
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
	SetToastError  func(func(string))
	SetToastUndo   func(func(string, string, func()))

	paletteCtrl *palette.Controller
	confirmCtrl *uikit.ConfirmController
}

// NewDetachedHost creates a controller for a detached built-in tool window.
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
	return &DetachedHost{
		Session:        sess,
		SubInput:       subInput,
		SubPlaceholder: subPlaceholder,
		AlwaysOnTop:    onTopSig,
		SetAlwaysOnTop: setOnTop,
		CloseWindow:    closeWin,
		paletteCtrl:    pal,
		confirmCtrl:    uikit.NewConfirmController(),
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

// RequestClose checks whether the hosted ToolSession has unsaved edits (UI5) before closing the window.
func (d *DetachedHost) RequestClose() {
	if d.CloseWindow == nil {
		return
	}
	if ds, ok := d.Session.(core.DirtySession); ok && ds.HasUnsavedChanges() && d.confirmCtrl != nil {
		d.confirmCtrl.Ask(uikit.ConfirmRequest{
			Title:        i18n.T("关闭窗口并放弃未保存更改？", "Close Window with Unsaved Changes?"),
			Message:      i18n.T("当前工作台仍有尚未写入磁盘的修改。", "This workbench has unsaved edits that have not been saved to disk."),
			Impact:       ds.UnsavedChangesSummary(),
			Severity:     dialog.SeverityWarning,
			ConfirmLabel: i18n.T("放弃更改并关闭", "Discard & Close"),
			CancelLabel:  i18n.T("返回保存", "Keep Open"),
			OnConfirm:    d.CloseWindow,
		})
		return
	}
	d.CloseWindow()
}

// View renders the sharp-cornered detached tool window header bar and tool body.
func (d *DetachedHost) View() {
	c := ui.Current()
	uikit.ApplyRootSurface(c, false)
	if d.confirmCtrl != nil {
		d.confirmCtrl.Mount()
	}
	if d.SetToast != nil {
		d.SetToast(func(msg string) { uikit.Notify(c, msg) })
	}
	if d.SetToastError != nil {
		d.SetToastError(func(msg string) { uikit.NotifyError(c, msg) })
	}
	if d.SetToastUndo != nil {
		d.SetToastUndo(func(msg, actionLabel string, onUndo func()) { uikit.NotifyUndo(c, msg, actionLabel, onUndo) })
	}

	ui.Shortcut(ui.Cmd, ui.KeyK, func() { d.paletteCtrl.Toggle() })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyT, d.ToggleAlwaysOnTop)
	ui.Shortcut(ui.Cmd, ui.KeyW, d.RequestClose)

	ui.DynamicOn(i18n.LangSignal.Get, func(_ string) {
		palette.MountWithOptions(d.paletteCtrl, palette.Options{
			Label: func() string {
				_ = i18n.LangSignal.Get()
				return d.Session.Title() + " · " + i18n.T("快捷动作", "Actions")
			},
			Placeholder: i18n.TFunc("筛选当前工作台动作…", "Filter workbench actions…"),
			EmptyText:   i18n.TFunc("无匹配的工作台动作", "No matching workbench actions"),
			Height:      336,
		}, func() []palette.Entry {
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
	})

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
					ui.Text(func() string {
						_ = i18n.LangSignal.Get()
						return d.Session.Title()
					}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold))
				})

				if ds, ok := d.Session.(core.DirtySession); ok {
					ui.Dynamic(func() {
						_ = i18n.LangSignal.Get()
						if ds.ObserveUnsavedChanges() {
							uikit.StatusBadge(i18n.T("未保存 *", "Unsaved *"), components.ToneWarning)
						}
					})
				}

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
