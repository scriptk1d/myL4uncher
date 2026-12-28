package core_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/scriptk1d/myL4uncher/internal/builtin/codec"
	"github.com/scriptk1d/myL4uncher/internal/builtin/colornotes"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/search"
	"github.com/scriptk1d/myL4uncher/internal/store"
)

type dirOnlyProvider struct {
	dirFlag bool
}

func (p *dirOnlyProvider) Manifest() core.ToolManifest {
	flag := p.dirFlag
	return core.ToolManifest{
		ID:   "test_dir_provider",
		Name: "Dir Test",
		Features: []core.FeatureSpec{{
			Code:       "test.dir_feature",
			Title:      "Dir Feature",
			Mode:       core.ModeInlineView,
			SuperPanel: true,
			Triggers: []core.TriggerRule{{
				Kind:      core.TriggerFiles,
				Directory: &flag,
				Priority:  80,
			}},
		}},
	}
}

func (p *dirOnlyProvider) DynamicCandidates(string, core.Payload) []core.Candidate { return nil }
func (p *dirOnlyProvider) OpenSession(core.SessionContext) core.ToolSession        { return nil }
func (p *dirOnlyProvider) ExecuteInstant(string, string, core.Payload, core.HostContext) bool {
	return false
}

func TestRegistryDirectoryTriggerAndSuperPanelPinAndDetached(t *testing.T) {
	dir := t.TempDir()
	cfgStore := store.NewConfigStore(filepath.Join(dir, "config.json"))
	frec := search.NewFrecencyTracker(filepath.Join(dir, "frecency.json"))
	reg := core.NewRegistry(cfgStore, frec)

	noteStore := store.NewNotesStore(filepath.Join(dir, "notes.json"))
	t.Cleanup(func() {
		_ = cfgStore.Flush()
		frec.Flush()
		noteStore.Flush()
	})
	reg.Register(&dirOnlyProvider{dirFlag: true})
	reg.Register(codec.NewProvider())
	reg.Register(colornotes.NewProvider(noteStore))

	// 1. Directory trigger matches a directory, not a regular file.
	subDir := filepath.Join(dir, "folder")
	if err := os.Mkdir(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	regFile := filepath.Join(dir, "plain.txt")
	if err := os.WriteFile(regFile, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}

	dirCands := reg.Search("", core.InspectFiles([]string{subDir}), 20)
	foundDir := false
	for _, c := range dirCands {
		if c.FeatureCode == "test.dir_feature" {
			foundDir = true
		}
	}
	if !foundDir {
		t.Fatalf("expected test.dir_feature to match directory payload")
	}

	fileCands := reg.Search("", core.InspectFiles([]string{regFile}), 20)
	for _, c := range fileCands {
		if c.FeatureCode == "test.dir_feature" {
			t.Fatalf("did not expect test.dir_feature (Directory=true) to match regular file")
		}
	}

	// 2. codec.url triggers on URL payload & SuperPanelCandidates includes it.
	urlPayload := core.InspectText("https://example.com/search?q=golang")
	spCands := reg.SuperPanelCandidates(urlPayload, 12)
	foundURL := false
	for _, c := range spCands {
		if c.FeatureCode == "codec.url" {
			foundURL = true
		}
	}
	if !foundURL {
		t.Fatalf("expected codec.url in SuperPanelCandidates for URL payload")
	}

	// 3. color.image_info triggers on image payload.
	imgPayload := core.InspectImage([]byte{0x89, 0x50, 0x4E, 0x47})
	imgCands := reg.Search("", imgPayload, 20)
	foundImg := false
	for _, c := range imgCands {
		if c.FeatureCode == "color.image_info" {
			foundImg = true
		}
	}
	if !foundImg {
		t.Fatalf("expected color.image_info to match PayloadImage")
	}

	// 4. Secondary actions: toggle-super-panel and open-detached.
	jsonCands := reg.Search("json", core.Payload{}, 20)
	var jsonCand *core.Candidate
	for i := range jsonCands {
		if jsonCands[i].FeatureCode == "codec.json" {
			jsonCand = &jsonCands[i]
			break
		}
	}
	if jsonCand == nil {
		t.Fatalf("expected codec.json candidate for query 'json'")
	}

	var detachedCode string
	host := core.HostContext{
		Toast: func(string) {},
		OpenDetached: func(code string, _ core.Payload) {
			detachedCode = code
		},
	}

	var toggled bool
	if jsonCand.SecondaryActions != nil {
		for _, act := range jsonCand.SecondaryActions(host) {
			if act.ID == "open-detached" {
				act.Run()
			}
			if act.ID == "toggle-super-panel" {
				before := cfgStore.Get().PinnedSuperPanel["codec.json"]
				act.Run()
				after := cfgStore.Get().PinnedSuperPanel["codec.json"]
				if after == before {
					t.Fatalf("expected toggle-super-panel to flip PinnedSuperPanel")
				}
				toggled = true
			}
		}
	}
	if detachedCode != "codec.json" {
		t.Fatalf("expected open-detached to call host.OpenDetached('codec.json'), got %q", detachedCode)
	}
	if !toggled {
		t.Fatalf("expected toggle-super-panel secondary action on codec.json")
	}
}

func TestContextInspectorExtendedClassifications(t *testing.T) {
	cases := []struct {
		in   string
		want core.PayloadKind
	}{
		{"1735312784123456", core.PayloadTimestamp},
		{"1735312784123456789", core.PayloadTimestamp},
		{"oklch(62.8% 0.258 29.2)", core.PayloadColor},
		{"hypot(3, 4)", core.PayloadMath},
		{"cbrt(27)", core.PayloadMath},
		{"bun.sh/docs", core.PayloadURL},
		{"discord.gg/golang", core.PayloadURL},
	}
	for _, tc := range cases {
		got := core.InspectText(tc.in)
		if !got.HasTag(tc.want) {
			t.Errorf("InspectText(%q) primary=%q tags=%v, want tag %q", tc.in, got.Primary, got.Tags, tc.want)
		}
	}
}
