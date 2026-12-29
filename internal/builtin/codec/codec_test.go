package codec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/nothing/ui"
)

func TestJSONToGoStruct(t *testing.T) {
	raw := `{"user_id": 42, "api_url": "https://example.com", "active": true, "score": 9.5, "tags": ["go", "ui"], "meta": {"role": "admin"}}`
	out, err := JSONToGoStruct(raw, "UserPayload")
	if err != nil {
		t.Fatalf("JSONToGoStruct failed: %v", err)
	}
	for _, want := range []string{
		"type UserPayload struct {",
		"UserID int64 `json:\"user_id\"`",
		"APIURL string `json:\"api_url\"`",
		"Active bool `json:\"active\"`",
		"Score float64 `json:\"score\"`",
		"Tags []string `json:\"tags\"`",
		"Role string `json:\"role\"`",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected Go struct output to contain %q, got:\n%s", want, out)
		}
	}
}

func TestQueryJSONPathBracketIndexing(t *testing.T) {
	raw := `{"items":[{"name":"alpha","tags":["x","y"]},{"name":"beta","tags":["z"]}],"matrix":[[10,20],[30,40]]}`

	cases := []struct {
		path string
		want string
	}{
		{"items[0].name", "alpha"},
		{".items[1].name", "beta"},
		{"items[0].tags[1]", "y"},
		{"matrix[1][0]", "30"},
	}
	for _, tc := range cases {
		got := QueryJSONPath(raw, tc.path)
		if got != tc.want {
			t.Errorf("QueryJSONPath(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

func TestHashAndBase64SessionsPreserveInitialPayloadOnMount(t *testing.T) {
	dir := t.TempDir()
	sample := filepath.Join(dir, "hello.txt")
	if err := os.WriteFile(sample, []byte("hello world"), 0o644); err != nil {
		t.Fatal(err)
	}

	prov := NewProvider()

	// 1. hashSession opened with file payload should not wipe its file hash when SubInput is "".
	subSig := ui.NewSignal("")
	subPh := ui.NewSignal("")
	hs := prov.OpenSession(core.SessionContext{
		FeatureCode:    "codec.hash",
		Payload:        core.InspectFiles([]string{sample}),
		SubInput:       subSig,
		SubPlaceholder: subPh,
	}).(*hashSession)

	tt := ui.NewTester(hs.Render, 820, 560)
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("hashSession has untracked signal reads: %v", u)
	}
	if !hs.fileMode.Peek() {
		t.Fatalf("expected hashSession fileMode=true after mount, got false")
	}
	hs.Close()

	// 2. base64Session opened with text payload should preserve initial text on mount.
	subSig2 := ui.NewSignal("")
	subPh2 := ui.NewSignal("")
	bs := prov.OpenSession(core.SessionContext{
		FeatureCode:    "codec.base64",
		Payload:        core.InspectText("hello base64"),
		SubInput:       subSig2,
		SubPlaceholder: subPh2,
	}).(*base64Session)

	tt2 := ui.NewTester(bs.Render, 820, 560)
	if u := tt2.Untracked(); len(u) != 0 {
		t.Fatalf("base64Session has untracked signal reads: %v", u)
	}
	if bs.rawText.Peek() != "hello base64" {
		t.Fatalf("expected base64Session rawText='hello base64' after mount, got %q", bs.rawText.Peek())
	}
	bs.Close()
}

func TestParseFlexibleTimePrecisions(t *testing.T) {
	sec, ok := parseFlexibleTime("1735312784")
	if !ok || sec.Unix() != 1735312784 {
		t.Fatalf("10-digit seconds failed: %v, %v", sec, ok)
	}
	ms, ok := parseFlexibleTime("1735312784123")
	if !ok || ms.UnixMilli() != 1735312784123 {
		t.Fatalf("13-digit millis failed: %v, %v", ms, ok)
	}
	us, ok := parseFlexibleTime("1735312784123456")
	if !ok || us.UnixMicro() != 1735312784123456 {
		t.Fatalf("16-digit micros failed: %v, %v", us, ok)
	}
	ns, ok := parseFlexibleTime("1735312784123456789")
	if !ok || ns.UnixNano() != 1735312784123456789 {
		t.Fatalf("19-digit nanos failed: %v, %v", ns, ok)
	}
}
