package colornotes

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
)

// Provider exposes the built-in Color Picker/Converter and Multi-Tab Quick Scratchpad Notes.
type Provider struct {
	notesStore *store.NotesStore
}

// NewProvider creates the color and scratchpad built-in provider.
func NewProvider(notesStore *store.NotesStore) *Provider {
	return &Provider{notesStore: notesStore}
}

// Manifest declares color conversion and scratchpad features.
func (p *Provider) Manifest() core.ToolManifest {
	return core.ToolManifest{
		ID:          "color_notes",
		Name:        "Color & Scratchpad",
		Description: "Color picker/converter and persistent multi-tab Markdown scratchpad",
		Icon:        uikit.IconNote,
		Features: []core.FeatureSpec{
			{
				Code:       "color.convert",
				Title:      "Color Picker & Converter",
				Subtitle:   "Inspect HEX, RGB, HSL, CSS snippets, and WCAG contrast ratios",
				Keywords:   []string{"color", "hex", "rgb", "hsl", "picker", "颜色", "取色", "色值"},
				Mode:       core.ModeInlineView,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "color"},
					{Kind: core.TriggerRegex, Semantic: core.PayloadColor, Priority: 75},
				},
			},
			{
				Code:       "notes.scratchpad",
				Title:      "Quick Scratchpad & Snippets",
				Subtitle:   "Multi-tab persistent notes with live Markdown preview (detachable as sticky window)",
				Keywords:   []string{"note", "notes", "pad", "scratchpad", "memo", "随手记", "便签", "笔记"},
				Mode:       core.ModeInlineView,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "note"},
					{Kind: core.TriggerKeyword, Keyword: "pad"},
					{Kind: core.TriggerOver, Priority: 15},
				},
			},
		},
	}
}

// DynamicCandidates returns an instant color preview row when query is a valid hex color.
func (p *Provider) DynamicCandidates(query string, payload core.Payload) []core.Candidate {
	if !payload.HasTag(core.PayloadColor) {
		return nil
	}
	col, ok := parseCSSColor(strings.TrimSpace(query))
	if !ok {
		return nil
	}
	r8, g8, b8, _ := colorRGBA8(col)
	hexStr := fmt.Sprintf("#%02X%02X%02X", r8, g8, b8)
	rgbStr := fmt.Sprintf("rgb(%d, %d, %d)", r8, g8, b8)
	h, sat, l := rgbToHSL(r8, g8, b8)
	hslStr := fmt.Sprintf("hsl(%d, %d%%, %d%%)", h, sat, l)
	return []core.Candidate{
		{
			ID:          "color:instant",
			FeatureCode: "color.convert",
			ToolID:      "color_notes",
			Title:       fmt.Sprintf("Color %s  ·  %s  ·  %s", hexStr, rgbStr, hslStr),
			Subtitle:    "Press Enter to open interactive Color Picker & WCAG Contrast Inspector",
			Badge:       "Color",
			Score:       1175,
			Icon:        uikit.IconPalette,
			Mode:        core.ModeInlineView,
			Payload:     payload,
			Activate: func(host core.HostContext) {
				if host.OpenSession != nil {
					host.OpenSession(newColorSession(core.SessionContext{
						FeatureCode: "color.convert",
						Query:       query,
						Payload:     payload,
					}), false)
				}
			},
		},
	}
}

// ExecuteInstant is unused for color_notes.
func (p *Provider) ExecuteInstant(string, string, core.Payload, core.HostContext) bool { return false }

// OpenSession opens either the Color Converter or the Multi-Tab Scratchpad.
func (p *Provider) OpenSession(ctx core.SessionContext) core.ToolSession {
	if ctx.FeatureCode == "color.convert" {
		return newColorSession(ctx)
	}
	return newNotesSession(p.notesStore, ctx)
}

// --- 1. Color Picker & Converter ---

type colorSession struct {
	ctx   core.SessionContext
	color *ui.Signal[s.Color]
}

func newColorSession(ctx core.SessionContext) *colorSession {
	initCol := s.RGB(0x4f, 0x7c, 0xff)
	raw := strings.TrimSpace(ctx.Payload.Text)
	if raw == "" {
		raw = strings.TrimSpace(ctx.Query)
	}
	if parsed, ok := parseCSSColor(raw); ok {
		initCol = parsed
	}
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set("Type #RRGGBB or rgb(r, g, b) to jump to a color…")
	}
	return &colorSession{
		ctx:   ctx,
		color: ui.NewSignal(initCol),
	}
}

func (cs *colorSession) ManifestID() string         { return "color_notes" }
func (cs *colorSession) FeatureCode() string        { return "color.convert" }
func (cs *colorSession) Title() string              { return "Color Picker & Converter" }
func (cs *colorSession) Icon() *ui.SVG              { return uikit.IconPalette }
func (cs *colorSession) PreferredHeight() int       { return 500 }
func (cs *colorSession) Close()                     {}
func (cs *colorSession) Actions() []core.ActionItem { return nil }

func (cs *colorSession) Render() {
	if cs.ctx.SubInput != nil {
		ui.Watch(cs.ctx.SubInput.Get, func(v, _ string) {
			if parsed, ok := parseCSSColor(v); ok {
				cs.color.Set(parsed)
			}
		})
	}

	ui.Row().Style(uikit.PageFill, s.Padding(14, 16), s.Gap(18)).Children(func() {
		ui.Column().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
			ui.ColorPicker(cs.color)
		})
		ui.ScrollView().Style(s.Grow(1), s.Gap(8)).Children(func() {
			col := cs.color.Get()
			r8, g8, b8, a8 := colorRGBA8(col)
			hexStr := fmt.Sprintf("#%02X%02X%02X", r8, g8, b8)
			hex8Str := fmt.Sprintf("#%02X%02X%02X%02X", r8, g8, b8, a8)
			rgbStr := fmt.Sprintf("rgb(%d, %d, %d)", r8, g8, b8)
			rgbaStr := fmt.Sprintf("rgba(%d, %d, %d, %.2f)", r8, g8, b8, float64(a8)/255.0)
			h, sat, l := rgbToHSL(r8, g8, b8)
			hslStr := fmt.Sprintf("hsl(%d, %d%%, %d%%)", h, sat, l)

			// Live Swatch Banner
			ui.Box().Style(
				s.Width(s.Fill),
				s.Height(52),
				s.Radius(10),
				s.BorderWidth(1),
				s.BorderColor(s.Palette.Border),
				s.Background(col),
				s.Align(s.Center),
				s.Justify(s.Center),
			).Children(func() {
				lum := relativeLuminance(r8, g8, b8)
				fg := s.RGB(255, 255, 255)
				if lum > 0.35 {
					fg = s.RGB(18, 18, 22)
				}
				ui.Text(hexStr).Style(s.TextColor(fg), s.FontWeight(s.Bold), s.FontSize(15))
			})

			cp := func(v string) {
				if cs.ctx.CopyText != nil {
					cs.ctx.CopyText(v)
				}
				if cs.ctx.Toast != nil {
					cs.ctx.Toast("Copied " + v)
				}
			}
			uikit.RenderKVCard("HEX", hexStr, cp)
			uikit.RenderKVCard("HEX (Alpha)", hex8Str, cp)
			uikit.RenderKVCard("RGB", rgbStr, cp)
			uikit.RenderKVCard("RGBA", rgbaStr, cp)
			uikit.RenderKVCard("HSL", hslStr, cp)

			lum := relativeLuminance(r8, g8, b8)
			whiteContrast := (1.0 + 0.05) / (lum + 0.05)
			blackContrast := (lum + 0.05) / (0.0 + 0.05)
			uikit.RenderKVCard("WCAG Contrast", fmt.Sprintf("vs White %.2f:1  ·  vs Black %.2f:1", whiteContrast, blackContrast), cp)
		})
	})
}

func parseCSSColor(raw string) (s.Color, bool) {
	t := strings.TrimSpace(raw)
	if strings.HasPrefix(t, "#") {
		hexPart := t[1:]
		switch len(hexPart) {
		case 3:
			r, err1 := strconv.ParseUint(strings.Repeat(string(hexPart[0]), 2), 16, 8)
			g, err2 := strconv.ParseUint(strings.Repeat(string(hexPart[1]), 2), 16, 8)
			b, err3 := strconv.ParseUint(strings.Repeat(string(hexPart[2]), 2), 16, 8)
			if err1 == nil && err2 == nil && err3 == nil {
				return s.RGB(uint8(r), uint8(g), uint8(b)), true
			}
		case 6, 8:
			r, err1 := strconv.ParseUint(hexPart[0:2], 16, 8)
			g, err2 := strconv.ParseUint(hexPart[2:4], 16, 8)
			b, err3 := strconv.ParseUint(hexPart[4:6], 16, 8)
			if err1 == nil && err2 == nil && err3 == nil {
				col := s.RGB(uint8(r), uint8(g), uint8(b))
				if len(hexPart) == 8 {
					if a, err4 := strconv.ParseUint(hexPart[6:8], 16, 8); err4 == nil {
						col = s.RGBA(uint8(r), uint8(g), uint8(b), float32(a)/255.0)
					}
				}
				return col, true
			}
		}
	}
	lower := strings.ToLower(t)
	if strings.HasPrefix(lower, "rgb(") && strings.HasSuffix(lower, ")") {
		inner := strings.Split(lower[4:len(lower)-1], ",")
		if len(inner) == 3 {
			r, e1 := strconv.Atoi(strings.TrimSpace(inner[0]))
			g, e2 := strconv.Atoi(strings.TrimSpace(inner[1]))
			b, e3 := strconv.Atoi(strings.TrimSpace(inner[2]))
			if e1 == nil && e2 == nil && e3 == nil {
				return s.RGB(uint8(clampInt(r, 0, 255)), uint8(clampInt(g, 0, 255)), uint8(clampInt(b, 0, 255))), true
			}
		}
	}
	return s.Color{}, false
}

func colorRGBA8(c s.Color) (uint8, uint8, uint8, uint8) {
	srgb := c.SRGB()
	return srgb.R, srgb.G, srgb.B, srgb.A
}

func rgbToHSL(r8, g8, b8 uint8) (int, int, int) {
	rf, gf, bf := float64(r8)/255.0, float64(g8)/255.0, float64(b8)/255.0
	mx := max(rf, max(gf, bf))
	mn := min(rf, min(gf, bf))
	l := (mx + mn) / 2.0
	var h, sat float64
	if mx != mn {
		d := mx - mn
		if l > 0.5 {
			sat = d / (2.0 - mx - mn)
		} else {
			sat = d / (mx + mn)
		}
		switch mx {
		case rf:
			h = (gf - bf) / d
			if gf < bf {
				h += 6
			}
		case gf:
			h = (bf-rf)/d + 2
		case bf:
			h = (rf-gf)/d + 4
		}
		h /= 6
	}
	return int(math.Round(h * 360)), int(math.Round(sat * 100)), int(math.Round(l * 100))
}

func relativeLuminance(r8, g8, b8 uint8) float64 {
	lin := func(v uint8) float64 {
		c := float64(v) / 255.0
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r8) + 0.7152*lin(g8) + 0.0722*lin(b8)
}

func clampInt(v, lo, hi int) int { return max(lo, min(v, hi)) }

// --- 2. Multi-Tab Quick Scratchpad ---

type notesSession struct {
	store      *store.NotesStore
	ctx        core.SessionContext
	tabs       *ui.Signal[[]store.NoteTab]
	activeIdx  *ui.Signal[int]
	viewMode   *ui.Signal[int] // 0: Editor, 1: Split Markdown Preview, 2: Preview Only
	splitRatio *ui.Signal[float32]
	buf        *editor.Buffer
	edState    *editor.State
	mdText     *ui.Signal[string]
	switching  bool
}

func newNotesSession(notesStore *store.NotesStore, ctx core.SessionContext) *notesSession {
	tabs := notesStore.Tabs()
	active := 0
	// If invoked with an attached non-keyword text payload (e.g. via Super Panel "Save to Scratchpad"),
	// append it into a fresh note tab automatically!
	if !ctx.Payload.IsEmpty() && strings.TrimSpace(ctx.Payload.Text) != "" && ctx.Payload.Text != ctx.Query {
		created := notesStore.CreateTab("", ctx.Payload.Text)
		tabs = notesStore.Tabs()
		active = max(0, len(tabs)-1)
		_ = created
	}
	initialContent := ""
	initialTitle := "Scratchpad"
	if len(tabs) > 0 {
		initialContent = tabs[active].Content
		initialTitle = tabs[active].Title
	}
	buf := editor.NewBuffer(initialContent)
	buf.SetLanguage(editor.LanguageFor("note.md"))

	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set("Rename active note tab…")
	}
	if ctx.SubInput != nil {
		ctx.SubInput.Set(initialTitle)
	}

	ns := &notesSession{
		store:      notesStore,
		ctx:        ctx,
		tabs:       ui.NewSignalFunc(tabs, nil),
		activeIdx:  ui.NewSignal(active),
		viewMode:   ui.NewSignal(1),
		splitRatio: ui.NewSignal[float32](52),
		buf:        buf,
		edState:    &editor.State{Buffer: buf},
		mdText:     ui.NewSignal(initialContent),
	}
	buf.OnEdit(func(_, _ editor.Snapshot, _ []editor.Change) {
		if ns.switching {
			return
		}
		text := ns.buf.String()
		ns.mdText.Set(text)
		ns.saveCurrent(text)
	})
	return ns
}

func (ns *notesSession) saveCurrent(content string) {
	list := ns.tabs.Peek()
	idx := ns.activeIdx.Peek()
	if idx < 0 || idx >= len(list) {
		return
	}
	cur := list[idx]
	cur.Content = content
	if ns.ctx.SubInput != nil && strings.TrimSpace(ns.ctx.SubInput.Peek()) != "" {
		cur.Title = strings.TrimSpace(ns.ctx.SubInput.Peek())
	}
	list[idx] = cur
	ns.tabs.Set(slices.Clone(list))
	ns.store.SaveTab(cur)
}

func (ns *notesSession) selectTab(idx int) {
	list := ns.tabs.Peek()
	if idx < 0 || idx >= len(list) {
		return
	}
	ns.switching = true
	ns.activeIdx.Set(idx)
	ns.buf.Reset(list[idx].Content)
	ns.mdText.Set(list[idx].Content)
	if ns.ctx.SubInput != nil {
		ns.ctx.SubInput.Set(list[idx].Title)
	}
	ns.switching = false
}

func (ns *notesSession) ManifestID() string   { return "color_notes" }
func (ns *notesSession) FeatureCode() string  { return "notes.scratchpad" }
func (ns *notesSession) Title() string        { return "Quick Scratchpad" }
func (ns *notesSession) Icon() *ui.SVG        { return uikit.IconNote }
func (ns *notesSession) PreferredHeight() int { return 540 }
func (ns *notesSession) Close()               {}

func (ns *notesSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "new-tab", Title: "New Scratchpad Note", Shortcut: "CmdOrCtrl+N", Run: ns.createNewTab},
		{ID: "copy-note", Title: "Copy Current Note Markdown", Run: func() {
			if ns.ctx.CopyText != nil {
				ns.ctx.CopyText(ns.buf.String())
			}
			if ns.ctx.Toast != nil {
				ns.ctx.Toast("Copied scratchpad note")
			}
		}},
	}
}

func (ns *notesSession) createNewTab() {
	created := ns.store.CreateTab("", "")
	updated := ns.store.Tabs()
	ns.tabs.Set(updated)
	idx := slices.IndexFunc(updated, func(t store.NoteTab) bool { return t.ID == created.ID })
	if idx >= 0 {
		ns.selectTab(idx)
	}
}

func (ns *notesSession) Render() {
	if ns.ctx.SubInput != nil {
		ui.Watch(ns.ctx.SubInput.Get, func(title, _ string) {
			if ns.switching {
				return
			}
			ns.saveCurrent(ns.buf.String())
		})
	}
	ui.Shortcut(ui.Cmd, ui.KeyN, ns.createNewTab)

	ui.Column().Style(uikit.PageFill).Children(func() {
		ui.Row().Style(uikit.ToolbarRow).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(4), s.Grow(1), s.Overflow(s.ScrollX)).Children(func() {
				list := ns.tabs.Get()
				curIdx := ns.activeIdx.Get()
				for i, tab := range list {
					idxCopy := i
					tCopy := tab
					if idxCopy == curIdx {
						ui.PrimaryButton(tCopy.Title).OnClick(func() { ns.selectTab(idxCopy) })
					} else {
						ui.Button(tCopy.Title).OnClick(func() { ns.selectTab(idxCopy) })
					}
				}
				ui.Button("+ New").Label("New Scratchpad Tab").OnClick(ns.createNewTab)
			})
			ui.Segmented(ns.viewMode, "Edit", "Split", "Preview").Label("Note view mode")
			ui.Button("Delete").OnClick(func() {
				list := ns.tabs.Peek()
				idx := ns.activeIdx.Peek()
				if idx >= 0 && idx < len(list) {
					remaining := ns.store.DeleteTab(list[idx].ID)
					ns.tabs.Set(remaining)
					ns.selectTab(min(idx, len(remaining)-1))
				}
			})
		})
		ui.Divider()
		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Height(0)).Children(func() {
			switch ns.viewMode.Get() {
			case 0:
				editor.View(ns.edState).Style(s.Width(s.Fill), s.Height(s.Fill))
			case 1:
				ui.SplitPercent(ns.splitRatio,
					func() { editor.View(ns.edState).Style(s.Width(s.Fill), s.Height(s.Fill)) },
					func() {
						ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(12, 16)).Children(func() {
							markdown.View(ns.mdText, nil)
						})
					},
				).Style(s.Width(s.Fill), s.Height(s.Fill))
			default:
				ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(14, 18)).Children(func() {
					markdown.View(ns.mdText, nil)
				})
			}
		})
	})
}
