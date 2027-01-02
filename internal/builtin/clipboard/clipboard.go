package clipboard

import (
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/search"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/nothing/button"
	"github.com/scriptk1d/nothing/code"
	"github.com/scriptk1d/nothing/desktop"
	"github.com/scriptk1d/nothing/dialog"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

// Provider exposes the Clipboard History Manager built-in tool.
type Provider struct {
	clipStore *store.ClipboardStore
}

// NewProvider creates a clipboard history built-in provider.
func NewProvider(clipStore *store.ClipboardStore) *Provider {
	return &Provider{clipStore: clipStore}
}

// Manifest returns the built-in manifest for Clipboard History.
func (p *Provider) Manifest() core.ToolManifest {
	return core.ToolManifest{
		ID:            "clipboard",
		Name:          "Clipboard History",
		NameZH:        "剪贴板历史",
		Description:   "Search, preview, pin, pipe to tools, and restore copied text, images, and files",
		DescriptionZH: "检索、分栏预览、置顶收藏、跨工具流转与一键恢复剪贴板记录",
		Icon:          uikit.IconClipboard,
		Features: []core.FeatureSpec{
			{
				Code:       "clipboard.history",
				Title:      "Clipboard History",
				TitleZH:    "剪贴板历史管理器",
				Subtitle:   "Browse and search recent copied text, images, and file lists",
				SubtitleZH: "浏览与搜索最近复制的文本、截图图片与文件列表",
				Keywords:   []string{"cb", "clip", "clipboard", "paste", "history", "剪贴板", "历史", "复制"},
				Mode:       core.ModeInlineView,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "cb"},
					{Kind: core.TriggerKeyword, Keyword: "clipboard"},
				},
			},
		},
	}
}

// DynamicCandidates returns nil; clipboard history is entered as an inline split view.
func (p *Provider) DynamicCandidates(string, core.Payload) []core.Candidate { return nil }

// ExecuteInstant is unused for clipboard history.
func (p *Provider) ExecuteInstant(string, string, core.Payload, core.HostContext) bool { return false }

// OpenSession mounts the split-pane Clipboard History view.
func (p *Provider) OpenSession(ctx core.SessionContext) core.ToolSession {
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set(i18n.T("搜索剪贴板历史（支持文本、文件名、拼音）…", "Filter clipboard history (text, file names, Pinyin)…"))
	}
	sess := &clipSession{
		clipStore:   p.clipStore,
		ctx:         ctx,
		confirmCtrl: uikit.NewConfirmController(),
		entries:     ui.NewSignalFunc(p.clipStore.List(), nil),
		filterMode:  ui.NewSignal(0),
		chosenID:    ui.NewSignal(""),
		splitWidth:  ui.NewSignal[float32](300),
		previewBuf:  code.NewBuffer(""),
		bitmaps:     map[string]*ui.Bitmap{},
	}
	sess.previewState = &code.State{
		Buffer:   sess.previewBuf,
		ReadOnly: true,
		SoftWrap: true,
	}
	sess.unsub = p.clipStore.OnChange(func() {
		sess.refreshSignal()
	})
	return sess
}

type clipSession struct {
	clipStore    *store.ClipboardStore
	ctx          core.SessionContext
	confirmCtrl  *uikit.ConfirmController
	entries      *ui.Signal[[]store.ClipEntry]
	filtered     *ui.Memo[[]store.ClipEntry]
	filterMode   *ui.Signal[int]
	chosenID     *ui.Signal[string]
	splitWidth   *ui.Signal[float32]
	listEl       *ui.ListElement[store.ClipEntry, string]
	previewBuf   *code.Buffer
	previewState *code.State
	bitmaps      map[string]*ui.Bitmap
	postMain     atomic.Pointer[func(func())]
	unsub        func()
}

func (cs *clipSession) ManifestID() string   { return "clipboard" }
func (cs *clipSession) FeatureCode() string  { return "clipboard.history" }
func (cs *clipSession) Title() string        { return i18n.T("剪贴板历史", "Clipboard History") }
func (cs *clipSession) Icon() *ui.SVG        { return uikit.IconClipboard }
func (cs *clipSession) PreferredHeight() int { return 520 }
func (cs *clipSession) Close() {
	if cs.unsub != nil {
		cs.unsub()
		cs.unsub = nil
	}
	cs.bitmaps = make(map[string]*ui.Bitmap)
}

func (cs *clipSession) refreshSignal() {
	list := cs.clipStore.List()
	post := cs.postMain.Load()
	if post == nil || *post == nil {
		return
	}
	(*post)(func() {
		cs.entries.Set(list)
		if len(cs.bitmaps) > 0 {
			keep := make(map[string]bool, len(list))
			for _, e := range list {
				keep[e.ID] = true
			}
			for id := range cs.bitmaps {
				if !keep[id] {
					delete(cs.bitmaps, id)
				}
			}
		}
	})
}

func (cs *clipSession) selectedEntry() (store.ClipEntry, bool) {
	id := cs.chosenID.Peek()
	var items []store.ClipEntry
	if cs.filtered != nil {
		items = cs.filtered.Peek()
	} else {
		items = cs.entries.Peek()
	}
	idx := slices.IndexFunc(items, func(e store.ClipEntry) bool { return e.ID == id })
	if idx < 0 {
		return store.ClipEntry{}, false
	}
	return items[idx], true
}

func (cs *clipSession) deleteWithUndo(entry store.ClipEntry) {
	if entry.ID == "" {
		return
	}
	entrySnap := entry
	entrySnap.Files = slices.Clone(entry.Files)
	var blobSnap []byte
	if entrySnap.Kind == store.ClipImage {
		if raw, err := cs.clipStore.ReadBlob(entrySnap); err == nil {
			blobSnap = slices.Clone(raw)
		}
	}
	cs.clipStore.Delete(entrySnap.ID)
	cs.ctx.NotifyUndo(
		i18n.T("已删除记录: ", "Deleted entry: ")+entrySnap.Summary,
		i18n.T("撤销", "Undo"),
		func() {
			restored := cs.clipStore.RestoreEntry(entrySnap, blobSnap)
			if restored.ID != "" {
				cs.chosenID.Set(restored.ID)
			}
		},
	)
}

func (cs *clipSession) requestClearUnpinned() {
	unpinned := 0
	pinned := 0
	for _, it := range cs.entries.Peek() {
		if it.Pinned {
			pinned++
		} else {
			unpinned++
		}
	}
	if unpinned == 0 {
		return
	}
	cs.confirmCtrl.Ask(uikit.ConfirmRequest{
		Title:        i18n.T("清空所有未固定的剪贴板记录？", "Clear Unpinned Clipboard Entries?"),
		Message:      i18n.T("将永久移除当前历史中全部未固定的复制内容。", "All unpinned clipboard history items will be removed."),
		Impact:       fmt.Sprintf(i18n.T("即将清空 %d 条未固定记录；%d 条已固定收藏记录会完整保留。", "Will remove %d unpinned entries; %d pinned favorites will be kept."), unpinned, pinned),
		Severity:     dialog.SeverityDanger,
		ConfirmLabel: i18n.T("清空未固定", "Clear Unpinned"),
		OnConfirm: func() {
			cs.clipStore.ClearUnpinned()
			if cs.ctx.Toast != nil {
				cs.ctx.Toast(i18n.T("已清空未固定剪贴板记录", "Cleared unpinned clipboard entries"))
			}
		},
	})
}

func (cs *clipSession) restoreSelected() {
	entry, ok := cs.selectedEntry()
	if !ok {
		return
	}
	switch entry.Kind {
	case store.ClipText:
		desktop.Clipboard.WriteText(entry.Text)
	case store.ClipFiles:
		_ = desktop.Clipboard.WriteFiles(entry.Files...)
	case store.ClipImage:
		if data, err := cs.clipStore.ReadBlob(entry); err == nil {
			_ = desktop.Clipboard.WriteImage(data)
		}
	}
	if cs.ctx.Toast != nil {
		cs.ctx.Toast(i18n.T("已写回系统剪贴板", "Restored item to clipboard"))
	}
	if cs.ctx.RequestHide != nil {
		cs.ctx.RequestHide()
	}
}

func (cs *clipSession) pipeSelectedTo(featureCode string) {
	entry, ok := cs.selectedEntry()
	if !ok || cs.ctx.SwitchFeature == nil {
		return
	}
	switch entry.Kind {
	case store.ClipText:
		cs.ctx.SwitchFeature(featureCode, core.InspectText(entry.Text))
	case store.ClipFiles:
		cs.ctx.SwitchFeature(featureCode, core.InspectFiles(entry.Files))
	case store.ClipImage:
		if data, err := cs.clipStore.ReadBlob(entry); err == nil && len(data) > 0 {
			cs.ctx.SwitchFeature(featureCode, core.InspectImage(data))
		}
	}
}

func (cs *clipSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "restore", Title: i18n.T("复制到系统剪贴板", "Copy Selected to Clipboard"), Shortcut: "Enter", Run: cs.restoreSelected},
		{ID: "pin", Title: i18n.T("收藏置顶 / 取消置顶", "Pin / Unpin Selected Entry"), Shortcut: "CmdOrCtrl+P", Run: func() {
			if e, ok := cs.selectedEntry(); ok {
				cs.clipStore.TogglePin(e.ID)
			}
		}},
		{ID: "to-json", Title: i18n.T("发送到 JSON 格式化工作台", "Send to JSON Workbench"), Run: func() { cs.pipeSelectedTo("crypto.json") }},
		{ID: "to-note", Title: i18n.T("转存到随手记便签", "Save to Quick Scratchpad"), Run: func() { cs.pipeSelectedTo("notes.scratchpad") }},
		{ID: "to-image", Title: i18n.T("发送到图片信息与主色提取", "Inspect Image & Palette"), Run: func() { cs.pipeSelectedTo("color.image_info") }},
		{ID: "delete", Title: i18n.T("删除当前记录", "Delete Selected Entry"), Destructive: true, Run: func() {
			if e, ok := cs.selectedEntry(); ok {
				cs.deleteWithUndo(e)
			}
		}},
		{ID: "clear", Title: i18n.T("清空所有未收藏记录", "Clear All Unpinned Entries"), Destructive: true, Run: cs.requestClearUnpinned},
	}
}

func (cs *clipSession) Render() {
	c := ui.Current()
	post := c.Post
	cs.postMain.Store(&post)
	if cs.confirmCtrl != nil {
		cs.confirmCtrl.Mount()
	}

	cs.filtered = ui.NewMemoFunc(func() []store.ClipEntry {
		all := cs.entries.Get()
		mode := cs.filterMode.Get()
		q := ""
		if cs.ctx.SubInput != nil {
			q = strings.TrimSpace(cs.ctx.SubInput.Get())
		}
		var out []store.ClipEntry
		for _, item := range all {
			switch mode {
			case 1:
				if item.Kind != store.ClipText {
					continue
				}
			case 2:
				if item.Kind != store.ClipImage {
					continue
				}
			case 3:
				if item.Kind != store.ClipFiles {
					continue
				}
			case 4:
				if !item.Pinned {
					continue
				}
			}
			if q != "" {
				t := search.NewTarget(item.ID, item.Summary, item.Text, item.Files, 0)
				if _, ok := search.Score(t, q); !ok {
					continue
				}
			}
			out = append(out, item)
		}
		return out
	}, nil)

	ui.WatchFunc(cs.filtered.Get, func(items, _ []store.ClipEntry) {
		cur := cs.chosenID.Peek()
		if cur != "" && slices.ContainsFunc(items, func(e store.ClipEntry) bool { return e.ID == cur }) {
			syncPreviewBuffer(cs.previewBuf, items, cur)
			return
		}
		if len(items) > 0 {
			cs.chosenID.Set(items[0].ID)
			syncPreviewBuffer(cs.previewBuf, items, items[0].ID)
		} else {
			cs.chosenID.Set("")
			cs.previewBuf.Reset("")
		}
	}, nil)

	ui.Watch(cs.chosenID.Get, func(id, _ string) {
		syncPreviewBuffer(cs.previewBuf, cs.filtered.Peek(), id)
	})

	ui.Shortcut(0, ui.KeyDown, func() { cs.moveSelection(1) })
	ui.Shortcut(0, ui.KeyUp, func() { cs.moveSelection(-1) })
	ui.Shortcut(0, ui.KeyEnter, cs.restoreSelected)
	ui.Shortcut(ui.Cmd, ui.KeyP, func() {
		if e, ok := cs.selectedEntry(); ok {
			cs.clipStore.TogglePin(e.ID)
		}
	})

	ui.Column().Style(uikit.PageFill).Children(func() {
		ui.Row().Style(uikit.ToolbarRow).Children(func() {
			ui.DynamicOn(i18n.LangSignal.Get, func(lang string) {
				if lang == "en-US" {
					ui.Segmented(cs.filterMode, "All", "Text", "Images", "Files", "Pinned").Label("Clipboard filter").Style(uikit.SquareControl)
				} else {
					ui.Segmented(cs.filterMode, "全部", "文本", "图片", "文件", "已固定").Label("Clipboard filter").Style(uikit.SquareControl)
				}
			})

			ui.Spacer()

			ui.Dynamic(func() {
				_ = i18n.LangSignal.Get()
				unpinned := 0
				for _, it := range cs.entries.Get() {
					if !it.Pinned {
						unpinned++
					}
				}
				uikit.Button(button.Options{
					Label:          i18n.T("清空未固定", "Clear Unpinned"),
					Variant:        button.VariantSecondary,
					Size:           button.SizeSM,
					Disabled:       unpinned == 0,
					DisabledReason: i18n.T("当前没有未固定的剪贴板记录可清空", "No unpinned clipboard entries to clear"),
					OnClick:        cs.requestClearUnpinned,
				})
			})
		})
		ui.Divider()
		ui.Dynamic(func() {
			_ = i18n.LangSignal.Get()
			all := cs.entries.Get()
			vis := cs.filtered.Get()
			mode := cs.filterMode.Get()
			q := ""
			if cs.ctx.SubInput != nil {
				q = strings.TrimSpace(cs.ctx.SubInput.Get())
			}
			if mode != 0 || q != "" {
				visSet := make(map[string]struct{}, len(vis))
				for _, it := range vis {
					visSet[it.ID] = struct{}{}
				}
				hiddenPinned := 0
				for _, it := range all {
					if it.Pinned {
						if _, ok := visSet[it.ID]; !ok {
							hiddenPinned++
						}
					}
				}
				uikit.FilterSummaryBar(
					len(vis),
					len(all),
					hiddenPinned,
					fmt.Sprintf(i18n.T("含 %d 条已固定记录被隐藏", "%d pinned hidden"), hiddenPinned),
					func() {
						cs.filterMode.Set(0)
						if cs.ctx.SubInput != nil {
							cs.ctx.SubInput.Set("")
						}
					},
				).Style(s.BorderWidth(0, 0, 1, 0))
			}
		})
		ui.Split(cs.splitWidth, cs.renderListPane, cs.renderPreviewPane).
			Limits(ui.SplitLimits{FirstMin: 220, SecondMin: 260}).
			Style(s.Grow(1), s.Width(s.Fill), s.Height(0))
	})
}

func syncPreviewBuffer(buf *code.Buffer, items []store.ClipEntry, id string) {
	idx := slices.IndexFunc(items, func(e store.ClipEntry) bool { return e.ID == id })
	if idx >= 0 && items[idx].Kind == store.ClipText {
		buf.Reset(items[idx].Text)
	} else {
		buf.Reset("")
	}
}

func (cs *clipSession) moveSelection(delta int) {
	items := cs.filtered.Peek()
	if len(items) == 0 {
		return
	}
	idx := slices.IndexFunc(items, func(e store.ClipEntry) bool { return e.ID == cs.chosenID.Peek() })
	idx = max(0, min(idx+delta, len(items)-1))
	cs.chosenID.Set(items[idx].ID)
	if cs.listEl != nil {
		cs.listEl.ScrollTo(idx, 0)
	}
}

var (
	clipRowBase   = s.Of(s.Direction(s.Horizontal), s.Height(50), s.Padding(0, 10), s.Gap(8), s.Align(s.Center), s.Radius(0), s.Width(s.Fill))
	clipRowChosen = uikit.SelectedRowStyle(clipRowBase)
)

func (cs *clipSession) renderListPane() {
	ui.Box().Style(uikit.PageFill).Children(func() {
		ui.Show(func() bool { return len(cs.filtered.Get()) == 0 }, func() {
			ui.Box().Style(s.Padding(16)).Children(func() {
				ui.Text(i18n.TFunc("暂无匹配的剪贴板记录", "No matching clipboard entries")).
					Style(s.TextColor(s.Palette.TextMuted), s.FontSize(13))
			})
		}, func() {
			cs.listEl = ui.List(cs.filtered, func(e store.ClipEntry) string { return e.ID }, func(e store.ClipEntry, r ui.ListRow) {
				eCopy := e
				ui.Row().
					ContextMenu(func(m *ui.Menu) {
						uikit.StyleMenu(m)
						cs.chosenID.Set(eCopy.ID)
						m.Item(i18n.T("复制到系统剪贴板", "Copy to Clipboard")).OnClick(func() {
							cs.chosenID.Set(eCopy.ID)
							cs.restoreSelected()
						})
						if eCopy.Pinned {
							m.Item(i18n.T("取消固定", "Unpin Entry")).OnClick(func() {
								cs.clipStore.TogglePin(eCopy.ID)
							})
						} else {
							m.Item(i18n.T("固定此记录", "Pin Entry")).OnClick(func() {
								cs.clipStore.TogglePin(eCopy.ID)
							})
						}
						if eCopy.Kind == store.ClipText && cs.ctx.SwitchFeature != nil {
							m.Separator()
							m.Item(i18n.T("发送至 JSON 工作台", "Send to JSON Studio")).OnClick(func() {
								cs.chosenID.Set(eCopy.ID)
								cs.pipeSelectedTo("crypto.json")
							})
							m.Item(i18n.T("发送至随手记便签", "Send to Markdown Notes")).OnClick(func() {
								cs.chosenID.Set(eCopy.ID)
								cs.pipeSelectedTo("notes.scratchpad")
							})
						}
						m.Separator()
						m.Item(i18n.T("删除此记录", "Delete Entry")).Danger().OnClick(func() {
							cs.deleteWithUndo(eCopy)
						})
						unpinned := 0
						for _, it := range cs.entries.Peek() {
							if !it.Pinned {
								unpinned++
							}
						}
						m.Item(i18n.T("清空全部未固定记录…", "Clear Unpinned Entries…")).Danger().Disabled(unpinned == 0).OnClick(cs.requestClearUnpinned)
					}).
					Style(s.Dynamic(func() s.Attr {
						if r.Selected() {
							return clipRowChosen
						}
						return clipRowBase
					})).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						prefix := ""
						if e.Pinned {
							prefix = "★ "
						}
						ui.Text(prefix+e.Summary).Style(s.SingleLine(true), s.FontSize(13))
						meta := fmt.Sprintf("%s · %s", strings.ToUpper(string(e.Kind)), relativeTime(e.UpdatedAt))
						ui.Text(meta).Style(s.FontSize(11), s.SingleLine(true), s.Dynamic(func() s.Attr {
							if r.Selected() {
								return s.TextColor(s.Palette.AccentText)
							}
							return s.TextColor(s.Palette.TextMuted)
						}))
					})
				})
			}).Select(cs.chosenID).
				RowHeight(50).
				RowLabel(func(e store.ClipEntry) string { return e.Summary }).
				RowStyle(s.Of(s.Padding(0), s.Radius(0), s.Background(s.Transparent))).
				OnActivate(func(store.ClipEntry) { cs.restoreSelected() }).
				Style(s.Grow(1), s.Width(s.Fill), s.Padding(6), s.Background(s.Transparent))
		})
	})
}

func (cs *clipSession) renderPreviewPane() {
	ui.Column().Style(uikit.PageFill, s.Padding(10, 12), s.Gap(8)).Children(func() {
		ui.Dynamic(func() {
			zh := i18n.IsZH()
			id := cs.chosenID.Get()
			items := cs.filtered.Get()
			idx := slices.IndexFunc(items, func(e store.ClipEntry) bool { return e.ID == id })
			if idx < 0 {
				ui.Text(i18n.T("在左侧选择一条剪贴板记录以预览详情", "Select an item on the left to inspect its contents.")).
					Style(s.TextColor(s.Palette.TextMuted))
				return
			}
			entry := items[idx]

			ui.Column().Style(uikit.PageFill, s.Gap(8)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Text(fmt.Sprintf("%s · %d B", strings.ToUpper(string(entry.Kind)), entry.ByteSize)).Style(uikit.SectionHeading, s.Grow(1))
					if entry.Kind == store.ClipText && cs.ctx.SwitchFeature != nil {
						uikit.SecondaryButtonSM("→ JSON", func() { cs.pipeSelectedTo("crypto.json") })
						uikit.SecondaryButtonSM(i18n.T("→ 随手记", "→ Note"), func() { cs.pipeSelectedTo("notes.scratchpad") })
					}
					if entry.Kind == store.ClipImage && cs.ctx.SwitchFeature != nil {
						uikit.SecondaryButtonSM(i18n.T("→ 取色", "→ Palette"), func() { cs.pipeSelectedTo("color.image_info") })
					}
					pinLabel := "Pin"
					if zh {
						pinLabel = "固定"
					}
					if entry.Pinned {
						if zh {
							pinLabel = "取消固定"
						} else {
							pinLabel = "Unpin"
						}
					}
					uikit.SecondaryButtonSM(pinLabel, func() { cs.clipStore.TogglePin(entry.ID) })
					uikit.DangerButtonSM(i18n.T("删除", "Delete"), func() { cs.deleteWithUndo(entry) })
					uikit.PrimaryButtonSM(i18n.T("复制", "Copy"), cs.restoreSelected)
				})

				switch entry.Kind {
				case store.ClipText:
					code.View(cs.previewState).Style(s.Grow(1), s.Width(s.Fill), s.Height(0))
				case store.ClipImage:
					ui.ScrollView().Style(s.Grow(1)).Children(func() {
						if bmp := cs.loadBitmap(entry); bmp != nil {
							ui.Image(bmp).Style(s.MaxWidth(s.Fill), s.Radius(0))
						} else {
							ui.Text(i18n.T("图片无法预览", "Image preview unavailable")).Style(s.TextColor(s.Palette.TextMuted))
						}
					})
				case store.ClipFiles:
					ui.ScrollView().Style(s.Grow(1), s.Gap(6)).Children(func() {
						for _, path := range entry.Files {
							pCopy := path
							ui.Row().Style(uikit.CardRow).Children(func() {
								ui.Icon(uikit.IconFolder)
								ui.Text(pCopy).Style(s.Grow(1), s.SingleLine(true), s.FontSize(12))
								uikit.SecondaryButtonSM(i18n.T("定位", "Reveal"), func() { _ = desktop.Shell.RevealItem(pCopy) })
							})
						}
					})
				}
			})
		})
	})
}

func (cs *clipSession) loadBitmap(entry store.ClipEntry) *ui.Bitmap {
	if bmp, ok := cs.bitmaps[entry.ID]; ok {
		return bmp
	}
	data, err := cs.clipStore.ReadBlob(entry)
	if err != nil {
		return nil
	}
	bmp, err := ui.DecodeBitmapScaled(data, 640)
	if err != nil || bmp == nil {
		return nil
	}
	bmp.ReleasePixels()
	if len(cs.bitmaps) >= 12 {
		curID := cs.chosenID.Peek()
		for id := range cs.bitmaps {
			if id != curID {
				delete(cs.bitmaps, id)
				if len(cs.bitmaps) < 12 {
					break
				}
			}
		}
	}
	cs.bitmaps[entry.ID] = bmp
	return bmp
}

func relativeTime(unixSec int64) string {
	diff := max(0, time.Now().Unix()-unixSec)
	zh := i18n.PeekZH()
	switch {
	case diff < 10:
		if zh {
			return "刚刚"
		}
		return "just now"
	case diff < 60:
		if zh {
			return fmt.Sprintf("%d秒前", diff)
		}
		return fmt.Sprintf("%ds ago", diff)
	case diff < 3600:
		if zh {
			return fmt.Sprintf("%d分钟前", diff/60)
		}
		return fmt.Sprintf("%dm ago", diff/60)
	case diff < 86400:
		if zh {
			return fmt.Sprintf("%d小时前", diff/3600)
		}
		return fmt.Sprintf("%dh ago", diff/3600)
	default:
		if zh {
			return fmt.Sprintf("%d天前", diff/86400)
		}
		return fmt.Sprintf("%dd ago", diff/86400)
	}
}
