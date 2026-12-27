package clipboard

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/search"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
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
		ID:          "clipboard",
		Name:        "Clipboard History",
		Description: "Search, preview, pin, and restore copied text, images, and files",
		Icon:        uikit.IconClipboard,
		Features: []core.FeatureSpec{
			{
				Code:       "clipboard.history",
				Title:      "Clipboard History",
				Subtitle:   "Browse and search recent copied text, images, and file lists",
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
		ctx.SubPlaceholder.Set("Filter clipboard history (text, file names, Pinyin)…")
	}
	sess := &clipSession{
		clipStore:  p.clipStore,
		ctx:        ctx,
		entries:    ui.NewSignalFunc(p.clipStore.List(), nil),
		filterMode: ui.NewSignal(0), // 0:All, 1:Text, 2:Images, 3:Files, 4:Pinned
		chosenID:   ui.NewSignal(""),
		splitWidth: ui.NewSignal[float32](310),
		previewBuf: editor.NewBuffer(""),
		bitmaps:    map[string]*ui.Bitmap{},
	}
	sess.previewState = &editor.State{
		Buffer:   sess.previewBuf,
		ReadOnly: true,
	}
	p.clipStore.OnChange(func() {
		sess.refreshSignal()
	})
	return sess
}

type clipSession struct {
	clipStore    *store.ClipboardStore
	ctx          core.SessionContext
	entries      *ui.Signal[[]store.ClipEntry]
	filtered     *ui.Memo[[]store.ClipEntry]
	filterMode   *ui.Signal[int]
	chosenID     *ui.Signal[string]
	splitWidth   *ui.Signal[float32]
	listEl       *ui.ListElement[store.ClipEntry, string]
	previewBuf   *editor.Buffer
	previewState *editor.State
	bitmaps      map[string]*ui.Bitmap
	postMain     func(func())
}

func (cs *clipSession) ManifestID() string      { return "clipboard" }
func (cs *clipSession) FeatureCode() string     { return "clipboard.history" }
func (cs *clipSession) Title() string           { return "Clipboard History" }
func (cs *clipSession) Icon() *ui.SVG           { return uikit.IconClipboard }
func (cs *clipSession) PreferredHeight() int    { return 520 }
func (cs *clipSession) Close()                  {}

func (cs *clipSession) refreshSignal() {
	list := cs.clipStore.List()
	if cs.postMain != nil {
		cs.postMain(func() { cs.entries.Set(list) })
	} else {
		cs.entries.Set(list)
	}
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

func (cs *clipSession) restoreSelected() {
	entry, ok := cs.selectedEntry()
	if !ok {
		return
	}
	switch entry.Kind {
	case store.ClipText:
		mygo.Clipboard.WriteText(entry.Text)
	case store.ClipFiles:
		_ = mygo.Clipboard.WriteFiles(entry.Files...)
	case store.ClipImage:
		if data, err := cs.clipStore.ReadBlob(entry); err == nil {
			_ = mygo.Clipboard.WriteImage(data)
		}
	}
	if cs.ctx.Toast != nil {
		cs.ctx.Toast("Restored item to clipboard")
	}
	if cs.ctx.RequestHide != nil {
		cs.ctx.RequestHide()
	}
}

func (cs *clipSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "restore", Title: "Copy Selected to Clipboard", Shortcut: "Enter", Run: cs.restoreSelected},
		{ID: "pin", Title: "Pin / Unpin Selected Entry", Shortcut: "CmdOrCtrl+P", Run: func() {
			if e, ok := cs.selectedEntry(); ok {
				pinned := cs.clipStore.TogglePin(e.ID)
				if cs.ctx.Toast != nil {
					if pinned {
						cs.ctx.Toast("Pinned entry")
					} else {
						cs.ctx.Toast("Unpinned entry")
					}
				}
			}
		}},
		{ID: "delete", Title: "Delete Selected Entry", Destructive: true, Run: func() {
			if e, ok := cs.selectedEntry(); ok {
				cs.clipStore.Delete(e.ID)
			}
		}},
		{ID: "clear", Title: "Clear All Unpinned Entries", Destructive: true, Run: func() {
			cs.clipStore.ClearUnpinned()
			if cs.ctx.Toast != nil {
				cs.ctx.Toast("Cleared unpinned clipboard entries")
			}
		}},
	}
}

func (cs *clipSession) Render() {
	c := ui.Current()
	cs.postMain = c.Post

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
			return
		}
		if len(items) > 0 {
			cs.chosenID.Set(items[0].ID)
		} else {
			cs.chosenID.Set("")
		}
	}, nil)

	ui.Watch(cs.chosenID.Get, func(id, _ string) {
		items := cs.filtered.Peek()
		idx := slices.IndexFunc(items, func(e store.ClipEntry) bool { return e.ID == id })
		if idx >= 0 && items[idx].Kind == store.ClipText {
			cs.previewBuf.Reset(items[idx].Text)
		} else {
			cs.previewBuf.Reset("")
		}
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
			ui.Segmented(cs.filterMode, "All", "Text", "Images", "Files", "Pinned").Label("Clipboard filter")
			ui.Spacer()
			ui.Button("Clear Unpinned").OnClick(func() { cs.clipStore.ClearUnpinned() })
		})
		ui.Divider()
		ui.Split(cs.splitWidth, cs.renderListPane, cs.renderPreviewPane).
			Limits(ui.SplitLimits{FirstMin: 220, SecondMin: 240}).
			Style(s.Grow(1), s.Width(s.Fill), s.Height(0))
	})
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
	clipRowBase   = s.Of(s.Direction(s.Horizontal), s.Padding(7, 10), s.Gap(8), s.Align(s.Center), s.Radius(8), s.Width(s.Fill))
	clipRowChosen = s.Of(clipRowBase, s.Background(s.Palette.Accent.Alpha(0.85)), s.TextColor(s.Palette.AccentText))
)

func (cs *clipSession) renderListPane() {
	ui.Box().Style(uikit.PageFill).Children(func() {
		cs.listEl = ui.List(cs.filtered, func(e store.ClipEntry) string { return e.ID }, func(e store.ClipEntry, r ui.ListRow) {
			ui.Row().Style(s.Dynamic(func() s.Attr {
				if r.Selected() {
					return clipRowChosen
				}
				return clipRowBase
			})).Children(func() {
				ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
					prefix := ""
					if e.Pinned {
						prefix = "★ "
					}
					ui.Text(prefix + e.Summary).Style(s.SingleLine(true), s.FontSize(13))
					meta := fmt.Sprintf("%s · %s", strings.ToUpper(string(e.Kind)), relativeTime(e.UpdatedAt))
					ui.Text(meta).Style(s.FontSize(11), s.Opacity(0.72), s.SingleLine(true))
				})
			})
		}).Select(cs.chosenID).
			RowLabel(func(e store.ClipEntry) string { return e.Summary }).
			RowStyle(s.Of(s.Padding(0), s.Background(s.Transparent))).
			OnActivate(func(store.ClipEntry) { cs.restoreSelected() }).
			Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Padding(6), s.Background(s.Transparent))

		ui.Show(func() bool { return len(cs.filtered.Get()) == 0 }, func() {
			ui.Text("No clipboard entries match").Style(s.Position(s.Absolute), s.Top(16), s.Left(16), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func (cs *clipSession) renderPreviewPane() {
	ui.Column().Style(uikit.PageFill, s.Padding(10, 12), s.Gap(10)).Children(func() {
		id := cs.chosenID.Get()
		items := cs.filtered.Get()
		idx := slices.IndexFunc(items, func(e store.ClipEntry) bool { return e.ID == id })
		if idx < 0 {
			ui.Text("Select an item on the left to inspect its contents.").Style(s.TextColor(s.Palette.TextMuted))
			return
		}
		entry := items[idx]

		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(fmt.Sprintf("%s · %d B", strings.ToUpper(string(entry.Kind)), entry.ByteSize)).Style(uikit.SectionHeading, s.Grow(1))
			pinLabel := "Pin"
			if entry.Pinned {
				pinLabel = "Unpin"
			}
			ui.Button(pinLabel).OnClick(func() { cs.clipStore.TogglePin(entry.ID) })
			ui.Button("Delete").OnClick(func() { cs.clipStore.Delete(entry.ID) })
			ui.PrimaryButton("Copy").OnClick(cs.restoreSelected)
		})

		switch entry.Kind {
		case store.ClipText:
			editor.View(cs.previewState).Style(s.Grow(1), s.Width(s.Fill), s.Height(0))
		case store.ClipImage:
			ui.ScrollView().Style(s.Grow(1)).Children(func() {
				if bmp := cs.loadBitmap(entry); bmp != nil {
					ui.Image(bmp).Style(s.MaxWidth(s.Fill), s.Radius(8))
				} else {
					ui.Text("Image preview unavailable").Style(s.TextColor(s.Palette.TextMuted))
				}
			})
		case store.ClipFiles:
			ui.ScrollView().Style(s.Grow(1), s.Gap(6)).Children(func() {
				for _, path := range entry.Files {
					pCopy := path
					ui.Row().Style(uikit.CardRow).Children(func() {
						ui.Icon(uikit.IconFolder)
						ui.Text(pCopy).Style(s.Grow(1), s.SingleLine(true), s.FontSize(12))
						ui.Button("Reveal").OnClick(func() { _ = mygo.Shell.RevealItem(pCopy) })
					})
				}
			})
		}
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
	bmp, _ := ui.DecodeBitmap(data)
	cs.bitmaps[entry.ID] = bmp
	return bmp
}

func relativeTime(unixSec int64) string {
	diff := max(0, time.Now().Unix()-unixSec)
	switch {
	case diff < 10:
		return "just now"
	case diff < 60:
		return fmt.Sprintf("%ds ago", diff)
	case diff < 3600:
		return fmt.Sprintf("%dm ago", diff/60)
	case diff < 86400:
		return fmt.Sprintf("%dh ago", diff/3600)
	default:
		return fmt.Sprintf("%dd ago", diff/86400)
	}
}
