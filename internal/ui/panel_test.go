package ui

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/scriptk1d/myL4uncher/internal/builtin/calc"
	"github.com/scriptk1d/myL4uncher/internal/builtin/clipboard"
	"github.com/scriptk1d/myL4uncher/internal/builtin/codec"
	"github.com/scriptk1d/myL4uncher/internal/builtin/colornotes"
	"github.com/scriptk1d/myL4uncher/internal/builtin/navigator"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/search"
	"github.com/scriptk1d/myL4uncher/internal/store"
)

func buildTestRegistry(t *testing.T) (*store.ConfigStore, *store.ClipboardStore, *core.Registry) {
	t.Helper()
	tmp := t.TempDir()
	cfgStore := store.NewConfigStore(filepath.Join(tmp, "config.json"))
	frecency := search.NewFrecencyTracker(filepath.Join(tmp, "frecency.json"))
	clipStore := store.NewClipboardStore(filepath.Join(tmp, "clipboard"), 50)
	noteStore := store.NewNotesStore(filepath.Join(tmp, "notes.json"))

	reg := core.NewRegistry(cfgStore, frecency)
	reg.Register(calc.NewProvider())
	reg.Register(clipboard.NewProvider(clipStore))
	reg.Register(codec.NewProvider())
	reg.Register(navigator.NewProvider(cfgStore))
	reg.Register(colornotes.NewProvider(noteStore))
	return cfgStore, clipStore, reg
}

func TestMainPanelInstantCalcAndInlineToolDetach(t *testing.T) {
	_, clipStore, reg := buildTestRegistry(t)
	clipStore.AddText("hello from clipboard history")

	var copied string
	var lastHeight int
	var detachedSess core.ToolSession
	var detachedSub *ui.Signal[string]

	panel := NewPanelController(reg, PanelCallbacks{
		OnResizeHeight: func(h int) { lastHeight = h },
		OnCopyText:     func(txt string) { copied = txt },
		OnDetachSession: func(sess core.ToolSession, sub *ui.Signal[string], _ *ui.Signal[string]) {
			detachedSess = sess
			detachedSub = sub
		},
	})

	tt := ui.NewTester(panel.View, 720, 560)

	// 1. Type a math expression in Omni-Bar -> verify instant result row & Enter copy
	panel.Query.Set("128 * 8")
	tt.Advance(0)
	if !tt.HasText("= 1024") {
		t.Fatalf("expected instant calc result '= 1024' in panel texts: %v", tt.Texts())
	}
	if lastHeight <= PanelCompactHeight {
		t.Fatalf("expected panel height to expand from compact (%d), got %d", PanelCompactHeight, lastHeight)
	}
	tt.Key(0, ui.KeyEnter)
	if copied != "1024" {
		t.Fatalf("expected pressing Enter to copy '1024', got %q", copied)
	}

	// 2. Search Clipboard History using Mandarin Pinyin initials "jtb" ("剪贴板")
	panel.Query.Set("jtb")
	tt.Advance(0)
	if !tt.HasText("Clipboard History") {
		t.Fatalf("expected Pinyin initials 'jtb' to match Clipboard History, texts: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if panel.ActiveSession.Peek() == nil || panel.ActiveSession.Peek().FeatureCode() != "clipboard.history" {
		t.Fatalf("expected inline session 'clipboard.history' to mount")
	}
	if lastHeight < 500 {
		t.Fatalf("expected inline tool height >= 500 DIPs, got %d", lastHeight)
	}

	// 3. Type into SubInput, then Detach into standalone window host and verify state preservation
	panel.SubInput.Set("clipboard")
	panel.DetachActive()
	if panel.ActiveSession.Peek() != nil {
		t.Fatalf("expected inline session to clear after DetachActive")
	}
	if detachedSess == nil || detachedSub == nil || detachedSub.Peek() != "clipboard" {
		t.Fatalf("expected detached session & preserved SubInput 'clipboard', got sess=%v sub=%v", detachedSess, detachedSub)
	}

	// Mount DetachedHost in headless tester to verify clean rendering
	dHost := NewDetachedHost(detachedSess, detachedSub, nil, nil, nil)
	dTester := ui.NewTester(dHost.View, 860, 600)
	if !dTester.HasText("Clipboard History") {
		t.Fatalf("expected DetachedHost to render Clipboard History header, got %v", dTester.Texts())
	}
}

func TestAllBuiltinInlineSessionsRenderCleanly(t *testing.T) {
	_, _, reg := buildTestRegistry(t)
	panel := NewPanelController(reg, PanelCallbacks{})
	tt := ui.NewTester(panel.View, 720, 580)

	features := []struct {
		code    string
		payload core.Payload
	}{
		{"calc.pad", core.InspectText("(16 + 32) * 2")},
		{"codec.json", core.InspectText(`{"framework":"mygo","native":true}`)},
		{"codec.diff", core.InspectText("line 1\nline 2")},
		{"codec.base64", core.InspectText("SGVsbG8gd29ybGQ=")},
		{"codec.url", core.InspectText("https://mygo.run/search?q=launcher&lang=go")},
		{"codec.jwt", core.InspectText("eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJ1c2VyLTEifQ.sig")},
		{"codec.hash", core.InspectText("checksum target")},
		{"codec.time", core.InspectText("1735312784")},
		{"codec.uuid", core.Payload{}},
		{"codec.regex", core.InspectText("contact dev@myl4uncher.app")},
		{"navigator.files", core.Payload{}},
		{"color.convert", core.InspectText("#4F7CFF")},
		{"notes.scratchpad", core.InspectText("## Idea\nPure Go launcher")},
	}

	for _, f := range features {
		t.Run(f.code, func(t *testing.T) {
			if !panel.MountFeature(f.code, f.payload) {
				t.Fatalf("MountFeature(%q) returned false", f.code)
			}
			tt.Advance(0)
			if panel.ActiveSession.Peek() == nil {
				t.Fatalf("ActiveSession nil after mounting %q", f.code)
			}
			// Verify Escape exits cleanly back to Root Search Mode
			panel.SubInput.Set("")
			tt.Key(0, ui.KeyEscape)
			if panel.ActiveSession.Peek() != nil {
				t.Fatalf("expected Escape on empty SubInput to exit %q", f.code)
			}
		})
	}
}

func TestSuperPanelAndSettingsViews(t *testing.T) {
	cfgStore, _, reg := buildTestRegistry(t)

	// 1. Super Panel with JSON payload
	var openedFeature string
	sp := NewSuperPanelController(reg, nil, nil, func(code string, _ core.Payload) {
		openedFeature = code
	})
	sp.LoadContext(core.InspectText(`{"hello":"world"}`))

	spTester := ui.NewTester(sp.View, SuperPanelWidth, SuperPanelHeight)
	if !spTester.HasText("JSON Formatter & Inspector") {
		t.Fatalf("expected Super Panel to surface JSON Formatter for JSON payload, got %v", spTester.Texts())
	}
	spTester.Key(0, ui.Key1)
	if openedFeature != "codec.json" {
		t.Fatalf("expected pressing '1' in Super Panel to open 'codec.json', got %q", openedFeature)
	}

	// 2. Settings Center navigation across all tabs
	sc := NewSettingsController(cfgStore, reg, SettingsHooks{})
	setTester := ui.NewTester(sc.View, 880, 600)
	for _, sec := range []string{"shortcuts", "tools", "bangs", "about", "general"} {
		sc.section.Set(sec)
		setTester.Advance(0)
	}
	if !setTester.HasText("General & Appearance") {
		t.Fatalf("expected Settings general section to render, got %v", setTester.Texts())
	}
}
