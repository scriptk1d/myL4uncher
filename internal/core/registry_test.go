package core_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/scriptk1d/myL4uncher/internal/builtin/codec"
	"github.com/scriptk1d/myL4uncher/internal/builtin/colornotes"
	"github.com/scriptk1d/myL4uncher/internal/builtin/fileshare"
	"github.com/scriptk1d/myL4uncher/internal/builtin/keepass"
	"github.com/scriptk1d/myL4uncher/internal/builtin/nettopo"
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
	reg.Register(colornotes.NewProvider(noteStore, cfgStore))
	reg.Register(keepass.NewProvider(cfgStore))
	reg.Register(fileshare.NewProvider())
	reg.Register(nettopo.NewProvider())

	// 1. Directory trigger matches both test.dir_feature and fileshare.http, not a regular file.
	subDir := filepath.Join(dir, "folder")
	if err := os.Mkdir(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	regFile := filepath.Join(dir, "plain.txt")
	if err := os.WriteFile(regFile, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	kdbxFile := filepath.Join(dir, "vault.kdbx")
	if err := os.WriteFile(kdbxFile, []byte("kdbx"), 0o644); err != nil {
		t.Fatal(err)
	}

	dirCands := reg.Search("", core.InspectFiles([]string{subDir}), 20)
	var foundDir, foundShare bool
	for _, c := range dirCands {
		if c.FeatureCode == "test.dir_feature" {
			foundDir = true
		}
		if c.FeatureCode == "fileshare.http" {
			foundShare = true
		}
	}
	if !foundDir || !foundShare {
		t.Fatalf("expected test.dir_feature and fileshare.http to match directory payload (dir=%v share=%v)", foundDir, foundShare)
	}

	fileCands := reg.Search("", core.InspectFiles([]string{regFile}), 20)
	for _, c := range fileCands {
		if c.FeatureCode == "test.dir_feature" || c.FeatureCode == "fileshare.http" {
			t.Fatalf("did not expect directory-only trigger to match regular file: %s", c.FeatureCode)
		}
	}

	kdbxCands := reg.Search("", core.InspectFiles([]string{kdbxFile}), 20)
	foundKP := false
	for _, c := range kdbxCands {
		if c.FeatureCode == "keepass.vault" {
			foundKP = true
		}
	}
	if !foundKP {
		t.Fatalf("expected keepass.vault to match .kdbx file payload")
	}

	// 2. Unified crypto.workbench triggers on URL payload in SuperPanelCandidates.
	urlPayload := core.InspectText("https://example.com/search?q=golang")
	spCands := reg.SuperPanelCandidates(urlPayload, 12)
	foundURL := false
	for _, c := range spCands {
		if c.FeatureCode == "crypto.workbench" {
			foundURL = true
		}
	}
	if !foundURL {
		t.Fatalf("expected crypto.workbench in SuperPanelCandidates for URL payload")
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

	// 4. ModeWindow activation on crypto.json + toggle-super-panel, and open-detached on inline color.convert.
	jsonCands := reg.Search("json", core.Payload{}, 20)
	var jsonCand *core.Candidate
	for i := range jsonCands {
		if jsonCands[i].FeatureCode == "crypto.json" {
			jsonCand = &jsonCands[i]
			break
		}
	}
	if jsonCand == nil {
		t.Fatalf("expected crypto.json candidate for query 'json'")
	}

	var detachedCode string
	host := core.HostContext{
		Toast: func(string) {},
		OpenDetached: func(code string, _ core.Payload) {
			detachedCode = code
		},
	}

	jsonCand.Activate(host)
	if detachedCode != "crypto.json" {
		t.Fatalf("expected activating ModeWindow crypto.json to call host.OpenDetached('crypto.json'), got %q", detachedCode)
	}

	var toggled bool
	if jsonCand.SecondaryActions != nil {
		for _, act := range jsonCand.SecondaryActions(host) {
			if act.ID == "toggle-super-panel" {
				before := cfgStore.Get().PinnedSuperPanel["crypto.json"]
				act.Run()
				after := cfgStore.Get().PinnedSuperPanel["crypto.json"]
				if after == before {
					t.Fatalf("expected toggle-super-panel to flip PinnedSuperPanel")
				}
				toggled = true
			}
		}
	}
	if !toggled {
		t.Fatalf("expected toggle-super-panel secondary action on crypto.json")
	}

	colorCands := reg.Search("color", core.Payload{}, 20)
	for _, c := range colorCands {
		if c.FeatureCode == "color.convert" && c.SecondaryActions != nil {
			for _, act := range c.SecondaryActions(host) {
				if act.ID == "open-detached" {
					act.Run()
				}
			}
		}
	}
	if detachedCode != "color.convert" {
		t.Fatalf("expected open-detached on inline color.convert to call host.OpenDetached('color.convert'), got %q", detachedCode)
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
