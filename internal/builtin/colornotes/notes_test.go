package colornotes

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/nothing/ui"
)

func TestMarkdownNoAutoCloseBackticksAndFolderTree(t *testing.T) {
	i18n.Set("zh-CN")
	tmp := t.TempDir()
	cfgStore := store.NewConfigStore(filepath.Join(tmp, "config.json"))
	noteStore := store.NewNotesStore(filepath.Join(tmp, "notes"))
	t.Cleanup(func() {
		_ = cfgStore.Flush()
		noteStore.Flush()
	})

	_, _ = noteStore.CreateFolder("DevOps")
	note, err := noteStore.CreateNote("DevOps", "CodeSample", "")
	if err != nil {
		t.Fatal(err)
	}

	onTopSig := ui.NewSignal(false)
	prov := NewProvider(noteStore, cfgStore)
	sess := prov.OpenSession(core.SessionContext{
		FeatureCode:    "notes.scratchpad",
		SubInput:       ui.NewSignal(""),
		SubPlaceholder: ui.NewSignal(""),
		AlwaysOnTop:    onTopSig,
		ToggleAlwaysOnTop: func() {
			onTopSig.Set(!onTopSig.Peek())
		},
	})
	defer sess.Close()

	ns := sess.(*notesSession)
	ns.selectNote(note.RelPath)

	tt := ui.NewTester(sess.Render, 960, 620)
	defer tt.Close()
	tt.Advance(0)

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("notesSession had untracked signal reads: %v", u)
	}

	// Verify editor.State.NoAutoClose is enabled so typing triple backticks and quotes/brackets never auto-duplicates symbols.
	if !ns.edState.NoAutoClose {
		t.Fatalf("expected notesSession Markdown editor to have NoAutoClose=true")
	}

	// editor.View(ns.edState).AutoFocus() focuses the Markdown buffer on mount.
	tt.Type("```go\nfmt.Println(\"ok\")\n```")
	tt.Advance(0)

	got := ns.buf.String()
	want := "```go\nfmt.Println(\"ok\")\n```"
	if got != want {
		t.Fatalf("expected exact Markdown fenced code block with zero auto-completed backticks/quotes:\n got: %q\nwant: %q", got, want)
	}

	noteStore.Flush()
	reloaded, ok := noteStore.GetNote(note.RelPath)
	if !ok || !strings.Contains(reloaded.Content, "```go") {
		t.Fatalf("expected native .md file to persist fenced code block cleanly, got %+v", reloaded)
	}
}
