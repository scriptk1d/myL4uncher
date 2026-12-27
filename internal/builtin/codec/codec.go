package codec

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
)

// Provider bundles the built-in developer transformation, inspection, and hashing tools.
type Provider struct{}

// NewProvider creates the developer codec suite provider.
func NewProvider() *Provider { return &Provider{} }

// Manifest declares all 9 developer workbench features and their semantic/regex/file triggers.
func (p *Provider) Manifest() core.ToolManifest {
	return core.ToolManifest{
		ID:          "codec",
		Name:        "Developer Workbench",
		Description: "JSON formatter, Diff viewer, Base64, URL, JWT, Hashing, Timestamps, UUID, and Regex",
		Icon:        uikit.IconCode,
		Features: []core.FeatureSpec{
			{
				Code:       "codec.json",
				Title:      "JSON Formatter & Inspector",
				Subtitle:   "Pretty-print, minify, sort keys, escape/unescape, and validate JSON",
				Keywords:   []string{"json", "format", "minify", "pretty", "格式化"},
				Mode:       core.ModeInlineView,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "json"},
					{Kind: core.TriggerRegex, Semantic: core.PayloadJSON, Priority: 60},
					{Kind: core.TriggerFiles, Extensions: []string{".json"}, MaxLen: 1, Priority: 55},
				},
			},
			{
				Code:       "codec.diff",
				Title:      "Text & Code Diff Viewer",
				Subtitle:   "Side-by-side and unified syntax-highlighted diff comparison",
				Keywords:   []string{"diff", "compare", "merge", "patch", "对比", "差异"},
				Mode:       core.ModeInlineView,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "diff"},
					{Kind: core.TriggerFiles, MinLen: 2, MaxLen: 2, Priority: 65},
				},
			},
			{
				Code:       "codec.base64",
				Title:      "Base64 Encoder / Decoder",
				Subtitle:   "Encode and decode standard and URL-safe Base64 strings",
				Keywords:   []string{"base64", "b64", "encode", "decode", "编解码"},
				Mode:       core.ModeInlineView,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "base64"},
					{Kind: core.TriggerKeyword, Keyword: "b64"},
					{Kind: core.TriggerRegex, Semantic: core.PayloadBase64, Priority: 50},
				},
			},
			{
				Code:     "codec.url",
				Title:    "URL Encoder / Query Inspector",
				Subtitle: "Percent-encode/decode URLs and inspect query string parameters",
				Keywords: []string{"urlencode", "urldecode", "percent", "query", "url编解码"},
				Mode:     core.ModeInlineView,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "urlencode"},
					{Kind: core.TriggerKeyword, Keyword: "urldecode"},
				},
			},
			{
				Code:       "codec.jwt",
				Title:      "JWT Token Inspector",
				Subtitle:   "Decode JWT header, claims payload, and expiration timestamps locally",
				Keywords:   []string{"jwt", "token", "bearer", "claims"},
				Mode:       core.ModeInlineView,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "jwt"},
					{Kind: core.TriggerRegex, Semantic: core.PayloadJWT, Priority: 70},
				},
			},
			{
				Code:       "codec.hash",
				Title:      "Hash & Checksum Generator",
				Subtitle:   "Compute MD5, SHA-1, SHA-256, and SHA-512 digests for text or files",
				Keywords:   []string{"hash", "md5", "sha1", "sha256", "sha512", "checksum", "哈希", "校验"},
				Mode:       core.ModeInlineView,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "hash"},
					{Kind: core.TriggerKeyword, Keyword: "sha256"},
					{Kind: core.TriggerKeyword, Keyword: "md5"},
					{Kind: core.TriggerFiles, MinLen: 1, Priority: 40},
					{Kind: core.TriggerOver, Priority: 10},
				},
			},
			{
				Code:       "codec.time",
				Title:      "Unix Timestamp & Date Converter",
				Subtitle:   "Convert between Unix seconds/milliseconds, local time, UTC, and ISO-8601",
				Keywords:   []string{"timestamp", "ts", "time", "epoch", "unix", "date", "时间戳", "时间"},
				Mode:       core.ModeInlineView,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "ts"},
					{Kind: core.TriggerKeyword, Keyword: "timestamp"},
					{Kind: core.TriggerRegex, Semantic: core.PayloadTimestamp, Priority: 65},
				},
			},
			{
				Code:     "codec.uuid",
				Title:    "UUID & Random ID Generator",
				Subtitle: "Generate cryptographic UUIDv4, uppercase, compact hex, and timestamp IDs",
				Keywords: []string{"uuid", "guid", "id", "random"},
				Mode:     core.ModeInlineView,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "uuid"},
					{Kind: core.TriggerRegex, Semantic: core.PayloadUUID, Priority: 45},
				},
			},
			{
				Code:     "codec.regex",
				Title:    "Regular Expression Live Tester",
				Subtitle: "Test regular expressions with live match count and capture groups",
				Keywords: []string{"regex", "regexp", "pattern", "match", "正则"},
				Mode:     core.ModeInlineView,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "regex"},
				},
			},
		},
	}
}

// DynamicCandidates surfaces instant timestamp conversion or instant UUID generation right in search results.
func (p *Provider) DynamicCandidates(query string, payload core.Payload) []core.Candidate {
	q := strings.TrimSpace(query)
	if strings.EqualFold(q, "now") {
		now := time.Now()
		sec := strconv.FormatInt(now.Unix(), 10)
		iso := now.Format(time.RFC3339)
		return []core.Candidate{
			{
				ID:          "codec:now",
				FeatureCode: "codec.time",
				ToolID:      "codec",
				Title:       "Unix Timestamp: " + sec,
				Subtitle:    iso + "  (Press Enter to copy epoch seconds)",
				Badge:       "Timestamp",
				Score:       1150,
				Icon:        uikit.IconClock,
				Mode:        core.ModeInstantAction,
				Activate: func(host core.HostContext) {
					host.CopyText(sec)
					host.Toast("Copied timestamp " + sec)
					host.HideLauncher()
				},
			},
		}
	}
	if payload.HasTag(core.PayloadTimestamp) && q != "" {
		if t, ok := parseFlexibleTime(q); ok {
			formatted := t.Local().Format("2006-01-02 15:04:05 MST")
			if !reDigitsOnly(q) {
				formatted = strconv.FormatInt(t.Unix(), 10)
			}
			return []core.Candidate{
				{
					ID:          "codec:ts-instant",
					FeatureCode: "codec.time",
					ToolID:      "codec",
					Title:       "Converted Time: " + formatted,
					Subtitle:    fmt.Sprintf("Unix: %d  ·  UTC: %s", t.Unix(), t.UTC().Format(time.RFC3339)),
					Badge:       "Timestamp",
					Score:       1180,
					Icon:        uikit.IconClock,
					Mode:        core.ModeInstantAction,
					Activate: func(host core.HostContext) {
						host.CopyText(formatted)
						host.Toast("Copied " + formatted)
						host.HideLauncher()
					},
				},
			}
		}
	}
	return nil
}

func reDigitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// ExecuteInstant is unused as all codec features open rich interactive sessions.
func (p *Provider) ExecuteInstant(string, string, core.Payload, core.HostContext) bool { return false }

// OpenSession dispatches to the requested developer workbench tool.
func (p *Provider) OpenSession(ctx core.SessionContext) core.ToolSession {
	switch ctx.FeatureCode {
	case "codec.json":
		return newJSONSession(ctx)
	case "codec.diff":
		return newDiffSession(ctx)
	case "codec.base64":
		return newBase64Session(ctx)
	case "codec.url":
		return newURLSession(ctx)
	case "codec.jwt":
		return newJWTSession(ctx)
	case "codec.hash":
		return newHashSession(ctx)
	case "codec.time":
		return newTimeSession(ctx)
	case "codec.uuid":
		return newUUIDSession(ctx)
	case "codec.regex":
		return newRegexSession(ctx)
	default:
		return newJSONSession(ctx)
	}
}

// --- 1. JSON Workbench ---

type jsonSession struct {
	ctx    core.SessionContext
	buf    *editor.Buffer
	st     *editor.State
	status *ui.Signal[string]
}

func newJSONSession(ctx core.SessionContext) *jsonSession {
	initial := seedTextFromContext(ctx, "json")
	if len(ctx.Payload.Files) == 1 {
		if b, err := os.ReadFile(ctx.Payload.Files[0]); err == nil {
			initial = string(b)
		}
	}
	if strings.TrimSpace(initial) != "" {
		if pretty, err := formatJSONText(initial, false); err == nil {
			initial = pretty
		}
	}
	buf := editor.NewBuffer(initial)
	buf.SetLanguage(editor.LanguageFor("payload.json"))
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set("Optional top-level key filter or paste JSON below…")
	}
	js := &jsonSession{
		ctx:    ctx,
		buf:    buf,
		st:     &editor.State{Buffer: buf},
		status: ui.NewSignal("Ready"),
	}
	js.validateCurrent()
	buf.OnEdit(func(_, _ editor.Snapshot, _ []editor.Change) {
		js.validateCurrent()
	})
	return js
}

func (js *jsonSession) ManifestID() string      { return "codec" }
func (js *jsonSession) FeatureCode() string     { return "codec.json" }
func (js *jsonSession) Title() string           { return "JSON Workbench" }
func (js *jsonSession) Icon() *ui.SVG           { return uikit.IconCode }
func (js *jsonSession) PreferredHeight() int    { return 540 }
func (js *jsonSession) Close()                  {}

func (js *jsonSession) validateCurrent() {
	raw := strings.TrimSpace(js.buf.String())
	if raw == "" {
		js.status.Set("Paste or type JSON into the editor")
		return
	}
	if json.Valid([]byte(raw)) {
		js.status.Set(fmt.Sprintf("Valid JSON · %d bytes · %d lines", len(raw), js.buf.LineCount()))
	} else {
		var tmp any
		err := json.Unmarshal([]byte(raw), &tmp)
		if err != nil {
			js.status.Set("Invalid JSON: " + err.Error())
		}
	}
}

func (js *jsonSession) applyTransform(fn func(string) (string, error), okMsg string) {
	out, err := fn(js.buf.String())
	if err != nil {
		js.status.Set("Error: " + err.Error())
		return
	}
	js.buf.Set(out)
	js.status.Set(okMsg)
}

func (js *jsonSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "fmt", Title: "Format / Pretty-Print JSON", Run: func() {
			js.applyTransform(func(in string) (string, error) { return formatJSONText(in, false) }, "Formatted JSON (2-space indent)")
		}},
		{ID: "sort", Title: "Format & Sort Object Keys", Run: func() {
			js.applyTransform(func(in string) (string, error) { return formatJSONText(in, true) }, "Formatted & sorted keys")
		}},
		{ID: "min", Title: "Minify JSON", Run: func() {
			js.applyTransform(minifyJSONText, "Minified JSON")
		}},
		{ID: "escape", Title: "Escape as JSON String Literal", Run: func() {
			js.applyTransform(func(in string) (string, error) {
				b, err := json.Marshal(in)
				return string(b), err
			}, "Escaped as JSON string")
		}},
		{ID: "unescape", Title: "Unescape JSON String Literal", Run: func() {
			js.applyTransform(func(in string) (string, error) {
				var out string
				if err := json.Unmarshal([]byte(strings.TrimSpace(in)), &out); err != nil {
					return "", err
				}
				if pretty, err := formatJSONText(out, false); err == nil {
					return pretty, nil
				}
				return out, nil
			}, "Unescaped string")
		}},
		{ID: "copy", Title: "Copy Editor Contents", Run: func() {
			copyToast(js.ctx, js.buf.String(), "Copied JSON")
		}},
	}
}

func (js *jsonSession) Render() {
	ui.Column().Style(uikit.PageFill).Children(func() {
		ui.Row().Style(uikit.ToolbarRow).Children(func() {
			ui.PrimaryButton("Format").OnClick(func() {
				js.applyTransform(func(in string) (string, error) { return formatJSONText(in, false) }, "Formatted JSON")
			})
			ui.Button("Sort Keys").OnClick(func() {
				js.applyTransform(func(in string) (string, error) { return formatJSONText(in, true) }, "Sorted object keys")
			})
			ui.Button("Minify").OnClick(func() { js.applyTransform(minifyJSONText, "Minified JSON") })
			ui.Button("Escape").OnClick(func() {
				js.applyTransform(func(in string) (string, error) {
					b, err := json.Marshal(in)
					return string(b), err
				}, "Escaped string")
			})
			ui.Button("Unescape").OnClick(func() {
				js.applyTransform(func(in string) (string, error) {
					var out string
					if err := json.Unmarshal([]byte(strings.TrimSpace(in)), &out); err != nil {
						return "", err
					}
					if pretty, err := formatJSONText(out, false); err == nil {
						return pretty, nil
					}
					return out, nil
				}, "Unescaped string")
			})
			ui.Spacer()
			ui.Button("Paste").OnClick(func() {
				if clip := mygo.Clipboard.ReadText(); clip != "" {
					if pretty, err := formatJSONText(clip, false); err == nil {
						js.buf.Set(pretty)
					} else {
						js.buf.Set(clip)
					}
				}
			})
			ui.Button("Copy").OnClick(func() { copyToast(js.ctx, js.buf.String(), "Copied JSON") })
		})
		ui.Divider()
		editor.View(js.st).Style(s.Grow(1), s.Width(s.Fill), s.Height(0))
		ui.Divider()
		ui.Row().Style(s.Direction(s.Horizontal), s.Padding(6, 14)).Children(func() {
			ui.Text(js.status).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func formatJSONText(raw string, sortKeys bool) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if sortKeys {
		var decoded any
		dec := json.NewDecoder(strings.NewReader(trimmed))
		dec.UseNumber()
		if err := dec.Decode(&decoded); err != nil {
			return "", err
		}
		out, err := json.MarshalIndent(decoded, "", "  ")
		return string(out), err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, []byte(trimmed), "", "  "); err != nil {
		return "", err
	}
	return out.String(), nil
}

func minifyJSONText(raw string) (string, error) {
	var out bytes.Buffer
	if err := json.Compact(&out, []byte(strings.TrimSpace(raw))); err != nil {
		return "", err
	}
	return out.String(), nil
}

// --- 2. Diff Viewer ---

type diffSession struct {
	ctx        core.SessionContext
	oldBuf     *editor.Buffer
	newBuf     *editor.Buffer
	diffState  *editor.DiffState
	unified    *ui.Signal[bool]
	ignoreWS   *ui.Signal[bool]
}

func newDiffSession(ctx core.SessionContext) *diffSession {
	leftText, rightText := "", ""
	if len(ctx.Payload.Files) >= 2 {
		if b1, err := os.ReadFile(ctx.Payload.Files[0]); err == nil {
			leftText = string(b1)
		}
		if b2, err := os.ReadFile(ctx.Payload.Files[1]); err == nil {
			rightText = string(b2)
		}
	} else {
		leftText = seedTextFromContext(ctx, "diff")
	}
	oldBuf := editor.NewBuffer(leftText)
	newBuf := editor.NewBuffer(rightText)
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set("Edit either pane directly to compare live text differences…")
	}
	ds := &diffSession{
		ctx:      ctx,
		oldBuf:   oldBuf,
		newBuf:   newBuf,
		unified:  ui.NewSignal(false),
		ignoreWS: ui.NewSignal(false),
	}
	ds.rebuildDiffState(false)
	return ds
}

func (ds *diffSession) rebuildDiffState(unified bool) {
	layout := editor.DiffSplit
	if unified {
		layout = editor.DiffUnified
	}
	ds.diffState = &editor.DiffState{
		Old:              ds.oldBuf,
		New:              ds.newBuf,
		Layout:           layout,
		Editable:         true,
		EditableOriginal: !unified,
		Connectors:       !unified,
		IgnoreWhitespace: ds.ignoreWS.Peek(),
	}
}

func (ds *diffSession) ManifestID() string      { return "codec" }
func (ds *diffSession) FeatureCode() string     { return "codec.diff" }
func (ds *diffSession) Title() string           { return "Diff Viewer" }
func (ds *diffSession) Icon() *ui.SVG           { return uikit.IconCode }
func (ds *diffSession) PreferredHeight() int    { return 560 }
func (ds *diffSession) Close()                  {}

func (ds *diffSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "paste-left", Title: "Paste Clipboard into Left (Original)", Run: func() {
			ds.oldBuf.Set(mygo.Clipboard.ReadText())
		}},
		{ID: "paste-right", Title: "Paste Clipboard into Right (Modified)", Run: func() {
			ds.newBuf.Set(mygo.Clipboard.ReadText())
		}},
		{ID: "swap", Title: "Swap Left and Right Sides", Run: func() {
			a, b := ds.oldBuf.String(), ds.newBuf.String()
			ds.oldBuf.Set(b)
			ds.newBuf.Set(a)
		}},
	}
}

func (ds *diffSession) Render() {
	ui.Column().Style(uikit.PageFill).Children(func() {
		ui.Row().Style(uikit.ToolbarRow).Children(func() {
			ui.Button("Paste Left").OnClick(func() { ds.oldBuf.Set(mygo.Clipboard.ReadText()) })
			ui.Button("Paste Right").OnClick(func() { ds.newBuf.Set(mygo.Clipboard.ReadText()) })
			ui.Button("Swap").OnClick(func() {
				a, b := ds.oldBuf.String(), ds.newBuf.String()
				ds.oldBuf.Set(b)
				ds.newBuf.Set(a)
			})
			ui.Spacer()
			ui.Switch(ds.ignoreWS, "Ignore Whitespace").OnClick(func() {
				ds.diffState.IgnoreWhitespace = ds.ignoreWS.Peek()
				ds.diffState.Refresh()
			})
			ui.Switch(ds.unified, "Unified")
		})
		ui.Divider()
		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Height(0)).Children(func() {
			isUnified := ds.unified.Get()
			ds.rebuildDiffState(isUnified)
			editor.DiffView(ds.diffState).Style(s.Width(s.Fill), s.Height(s.Fill))
		})
	})
}

// --- 3. Base64 Codec ---

type base64Session struct {
	ctx     core.SessionContext
	rawText *ui.Signal[string]
	urlSafe *ui.Signal[bool]
}

func newBase64Session(ctx core.SessionContext) *base64Session {
	seed := seedTextFromContext(ctx, "base64", "b64")
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set("Type or paste plain text or Base64 string…")
	}
	if ctx.SubInput != nil && seed != "" && !strings.Contains(seed, "\n") {
		ctx.SubInput.Set(seed)
	}
	return &base64Session{
		ctx:     ctx,
		rawText: ui.NewSignal(seed),
		urlSafe: ui.NewSignal(false),
	}
}

func (bs *base64Session) ManifestID() string   { return "codec" }
func (bs *base64Session) FeatureCode() string  { return "codec.base64" }
func (bs *base64Session) Title() string        { return "Base64 Codec" }
func (bs *base64Session) Icon() *ui.SVG        { return uikit.IconCode }
func (bs *base64Session) PreferredHeight() int { return 480 }
func (bs *base64Session) Close()               {}
func (bs *base64Session) Actions() []core.ActionItem {
	return nil
}

func (bs *base64Session) Render() {
	if bs.ctx.SubInput != nil {
		ui.Watch(bs.ctx.SubInput.Get, func(v, _ string) {
			if v != "" {
				bs.rawText.Set(v)
			}
		})
	}
	ui.ScrollView().Style(s.Grow(1), s.Padding(14, 16), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text("Input Text / Base64").Style(uikit.SectionHeading, s.Grow(1))
			ui.Switch(bs.urlSafe, "URL-Safe Alphabet")
		})
		ui.TextArea(bs.rawText).Label("Base64 source").Placeholder("Enter plain text or Base64…").Style(s.Height(96), s.Width(s.Fill))

		src := bs.rawText.Get()
		useURL := bs.urlSafe.Get()
		enc := base64.StdEncoding.EncodeToString([]byte(src))
		if useURL {
			enc = base64.RawURLEncoding.EncodeToString([]byte(src))
		}
		uikit.RenderKVCard("Encoded Base64", enc, func(v string) { copyToast(bs.ctx, v, "Copied Base64") })

		if dec, ok := tryDecodeAnyBase64(src); ok {
			uikit.RenderKVCard("Decoded UTF-8", dec, func(v string) { copyToast(bs.ctx, v, "Copied decoded text") })
		}
	})
}

func tryDecodeAnyBase64(s string) (string, bool) {
	compact := strings.NewReplacer("\r", "", "\n", "", " ", "").Replace(s)
	if compact == "" {
		return "", false
	}
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	} {
		target := compact
		if enc == base64.RawStdEncoding || enc == base64.RawURLEncoding {
			target = strings.TrimRight(compact, "=")
		}
		if b, err := enc.DecodeString(target); err == nil && len(b) > 0 {
			return string(b), true
		}
	}
	return "", false
}

// --- 4. URL Codec & Query Inspector ---

type urlSession struct {
	ctx *core.SessionContext
	src *ui.Signal[string]
}

func newURLSession(ctx core.SessionContext) *urlSession {
	seed := seedTextFromContext(ctx, "urlencode", "urldecode")
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set("Enter URL or query component to encode/decode…")
	}
	if ctx.SubInput != nil && seed != "" {
		ctx.SubInput.Set(seed)
	}
	return &urlSession{ctx: &ctx, src: ui.NewSignal(seed)}
}

func (us *urlSession) ManifestID() string         { return "codec" }
func (us *urlSession) FeatureCode() string        { return "codec.url" }
func (us *urlSession) Title() string              { return "URL Codec" }
func (us *urlSession) Icon() *ui.SVG              { return uikit.IconGlobe }
func (us *urlSession) PreferredHeight() int       { return 460 }
func (us *urlSession) Close()                     {}
func (us *urlSession) Actions() []core.ActionItem { return nil }

func (us *urlSession) Render() {
	if us.ctx.SubInput != nil {
		ui.Watch(us.ctx.SubInput.Get, func(v, _ string) { us.src.Set(v) })
	}
	ui.ScrollView().Style(s.Grow(1), s.Padding(14, 16), s.Gap(10)).Children(func() {
		raw := us.src.Get()
		escaped := url.QueryEscape(raw)
		pathEscaped := url.PathEscape(raw)
		unescaped, err := url.QueryUnescape(raw)
		if err != nil {
			unescaped = raw
		}
		cp := func(v string) { copyToast(*us.ctx, v, "Copied value") }
		uikit.RenderKVCard("Query Encoded", escaped, cp)
		uikit.RenderKVCard("Path Encoded", pathEscaped, cp)
		uikit.RenderKVCard("Decoded", unescaped, cp)

		if parsed, err := url.Parse(strings.TrimSpace(raw)); err == nil && parsed.RawQuery != "" {
			ui.Text("Parsed Query Parameters").Style(uikit.SectionHeading)
			vals := parsed.Query()
			keys := make([]string, 0, len(vals))
			for k := range vals {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				uikit.RenderKVCard(k, strings.Join(vals[k], ", "), cp)
			}
		}
	})
}

// --- 5. JWT Inspector ---

type jwtSession struct {
	ctx   core.SessionContext
	token *ui.Signal[string]
}

func newJWTSession(ctx core.SessionContext) *jwtSession {
	seed := strings.TrimPrefix(strings.TrimSpace(seedTextFromContext(ctx, "jwt")), "Bearer ")
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set("Paste JWT token (header.payload.signature)…")
	}
	if ctx.SubInput != nil && seed != "" {
		ctx.SubInput.Set(seed)
	}
	return &jwtSession{ctx: ctx, token: ui.NewSignal(seed)}
}

func (js *jwtSession) ManifestID() string         { return "codec" }
func (js *jwtSession) FeatureCode() string        { return "codec.jwt" }
func (js *jwtSession) Title() string              { return "JWT Inspector" }
func (js *jwtSession) Icon() *ui.SVG              { return uikit.IconCode }
func (js *jwtSession) PreferredHeight() int       { return 520 }
func (js *jwtSession) Close()                     {}
func (js *jwtSession) Actions() []core.ActionItem { return nil }

func (js *jwtSession) Render() {
	if js.ctx.SubInput != nil {
		ui.Watch(js.ctx.SubInput.Get, func(v, _ string) {
			js.token.Set(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "Bearer ")))
		})
	}
	ui.ScrollView().Style(s.Grow(1), s.Padding(14, 16), s.Gap(10)).Children(func() {
		tok := strings.TrimSpace(js.token.Get())
		parts := strings.Split(tok, ".")
		if len(parts) < 2 {
			ui.Text("Paste a 3-part JWT token into the SubInput bar above.").Style(s.TextColor(s.Palette.TextMuted))
			return
		}
		hdrRaw, err1 := base64.RawURLEncoding.DecodeString(parts[0])
		payRaw, err2 := base64.RawURLEncoding.DecodeString(parts[1])
		if err1 != nil || err2 != nil {
			ui.Text("Failed to base64url-decode JWT segments.").Style(s.TextColor(s.Palette.Danger))
			return
		}
		hdrPretty, _ := formatJSONText(string(hdrRaw), false)
		payPretty, _ := formatJSONText(string(payRaw), false)
		if hdrPretty == "" {
			hdrPretty = string(hdrRaw)
		}
		if payPretty == "" {
			payPretty = string(payRaw)
		}

		var claims map[string]any
		if json.Unmarshal(payRaw, &claims) == nil {
			for _, field := range []string{"exp", "iat", "nbf"} {
				if num, ok := claims[field].(float64); ok {
					tm := time.Unix(int64(num), 0)
					status := tm.Local().Format("2006-01-02 15:04:05 MST")
					if field == "exp" {
						if time.Now().After(tm) {
							status += " (EXPIRED)"
						} else {
							status += fmt.Sprintf(" (valid for %s)", time.Until(tm).Round(time.Second))
						}
					}
					uikit.RenderKVCard("Claim: "+field, status, func(v string) { copyToast(js.ctx, v, "Copied claim") })
				}
			}
		}

		ui.Column().Style(uikit.CardBox).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center)).Children(func() {
				ui.Text("Header").Style(uikit.SectionHeading, s.Grow(1))
				ui.Button("Copy Header").OnClick(func() { copyToast(js.ctx, hdrPretty, "Copied JWT header") })
			})
			ui.Text(hdrPretty).Style(s.FontSize(12))
		})
		ui.Column().Style(uikit.CardBox).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center)).Children(func() {
				ui.Text("Payload Claims").Style(uikit.SectionHeading, s.Grow(1))
				ui.Button("Copy Payload").OnClick(func() { copyToast(js.ctx, payPretty, "Copied JWT payload") })
			})
			ui.Text(payPretty).Style(s.FontSize(12))
		})
	})
}

// --- 6. Hash & Checksum Generator ---

type hashDigests struct {
	Target string
	MD5    string
	SHA1   string
	SHA256 string
	SHA512 string
}

type hashSession struct {
	ctx     core.SessionContext
	digests *ui.Signal[hashDigests]
	files   []string
}

func newHashSession(ctx core.SessionContext) *hashSession {
	hs := &hashSession{
		ctx:     ctx,
		digests: ui.NewSignal(hashDigests{}),
		files:   ctx.Payload.Files,
	}
	if len(hs.files) > 0 {
		if ctx.SubPlaceholder != nil {
			ctx.SubPlaceholder.Set("Computing checksum for file: " + filepath.Base(hs.files[0]))
		}
		go func() {
			d := computeFileHashes(hs.files[0])
			hs.digests.Set(d)
		}()
	} else {
		seed := seedTextFromContext(ctx, "hash", "md5", "sha1", "sha256", "sha512")
		if ctx.SubPlaceholder != nil {
			ctx.SubPlaceholder.Set("Type text in SubInput to compute live MD5 / SHA-1 / SHA-256 / SHA-512…")
		}
		if ctx.SubInput != nil && seed != "" && !strings.Contains(seed, "\n") {
			ctx.SubInput.Set(seed)
		}
		hs.digests.Set(computeBytesHashes("Text input", []byte(seed)))
	}
	return hs
}

func computeBytesHashes(label string, b []byte) hashDigests {
	m5 := md5.Sum(b)
	s1 := sha1.Sum(b)
	s256 := sha256.Sum256(b)
	s512 := sha512.Sum512(b)
	return hashDigests{
		Target: fmt.Sprintf("%s (%d bytes)", label, len(b)),
		MD5:    hex.EncodeToString(m5[:]),
		SHA1:   hex.EncodeToString(s1[:]),
		SHA256: hex.EncodeToString(s256[:]),
		SHA512: hex.EncodeToString(s512[:]),
	}
}

func computeFileHashes(path string) hashDigests {
	f, err := os.Open(path)
	if err != nil {
		return hashDigests{Target: "Error: " + err.Error()}
	}
	defer f.Close()
	m5, s1, s256, s512 := md5.New(), sha1.New(), sha256.New(), sha512.New()
	n, _ := io.Copy(io.MultiWriter(m5, s1, s256, s512), f)
	return hashDigests{
		Target: fmt.Sprintf("File: %s (%d bytes)", filepath.Base(path), n),
		MD5:    hex.EncodeToString(m5.Sum(nil)),
		SHA1:   hex.EncodeToString(s1.Sum(nil)),
		SHA256: hex.EncodeToString(s256.Sum(nil)),
		SHA512: hex.EncodeToString(s512.Sum(nil)),
	}
}

func (hs *hashSession) ManifestID() string         { return "codec" }
func (hs *hashSession) FeatureCode() string        { return "codec.hash" }
func (hs *hashSession) Title() string              { return "Hash Generator" }
func (hs *hashSession) Icon() *ui.SVG              { return uikit.IconCode }
func (hs *hashSession) PreferredHeight() int       { return 420 }
func (hs *hashSession) Close()                     {}
func (hs *hashSession) Actions() []core.ActionItem { return nil }

func (hs *hashSession) Render() {
	if len(hs.files) == 0 && hs.ctx.SubInput != nil {
		ui.Watch(hs.ctx.SubInput.Get, func(v, _ string) {
			hs.digests.Set(computeBytesHashes("Text input", []byte(v)))
		})
	}
	ui.ScrollView().Style(s.Grow(1), s.Padding(14, 16), s.Gap(10)).Children(func() {
		d := hs.digests.Get()
		ui.Text(d.Target).Style(uikit.SectionHeading)
		cp := func(v string) { copyToast(hs.ctx, v, "Copied digest") }
		uikit.RenderKVCard("MD5", d.MD5, cp)
		uikit.RenderKVCard("SHA-1", d.SHA1, cp)
		uikit.RenderKVCard("SHA-256", d.SHA256, cp)
		uikit.RenderKVCard("SHA-512", d.SHA512, cp)
	})
}

// --- 7. Unix Timestamp & Date Converter ---

type timeSession struct {
	ctx core.SessionContext
	cur *ui.Signal[time.Time]
}

func newTimeSession(ctx core.SessionContext) *timeSession {
	seed := seedTextFromContext(ctx, "ts", "timestamp", "time")
	initTime := time.Now()
	if parsed, ok := parseFlexibleTime(seed); ok {
		initTime = parsed
	}
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set("Enter Unix epoch (seconds/ms) or YYYY-MM-DD HH:MM:SS / RFC3339…")
	}
	if ctx.SubInput != nil && seed != "" {
		ctx.SubInput.Set(seed)
	}
	return &timeSession{ctx: ctx, cur: ui.NewSignal(initTime)}
}

func parseFlexibleTime(raw string) (time.Time, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "now") {
		return time.Time{}, false
	}
	if iv, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		switch {
		case len(trimmed) >= 16:
			return time.Unix(0, iv), true
		case len(trimmed) >= 13:
			return time.UnixMilli(iv), true
		default:
			return time.Unix(iv, 0), true
		}
	}
	for _, layout := range []string{
		time.RFC3339,
		time.RFC3339Nano,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02",
	} {
		if t, err := time.ParseInLocation(layout, trimmed, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func (ts *timeSession) ManifestID() string         { return "codec" }
func (ts *timeSession) FeatureCode() string        { return "codec.time" }
func (ts *timeSession) Title() string              { return "Timestamp Converter" }
func (ts *timeSession) Icon() *ui.SVG              { return uikit.IconClock }
func (ts *timeSession) PreferredHeight() int       { return 440 }
func (ts *timeSession) Close()                     {}
func (ts *timeSession) Actions() []core.ActionItem { return nil }

func (ts *timeSession) Render() {
	if ts.ctx.SubInput != nil {
		ui.Watch(ts.ctx.SubInput.Get, func(v, _ string) {
			if parsed, ok := parseFlexibleTime(v); ok {
				ts.cur.Set(parsed)
			}
		})
	}
	ui.ScrollView().Style(s.Grow(1), s.Padding(14, 16), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center)).Children(func() {
			ui.Text("Converted Representations").Style(uikit.SectionHeading, s.Grow(1))
			ui.Button("Use Current Time (Now)").OnClick(func() {
				now := time.Now()
				ts.cur.Set(now)
				if ts.ctx.SubInput != nil {
					ts.ctx.SubInput.Set(strconv.FormatInt(now.Unix(), 10))
				}
			})
		})
		t := ts.cur.Get()
		cp := func(v string) { copyToast(ts.ctx, v, "Copied " + v) }
		uikit.RenderKVCard("Unix Seconds", strconv.FormatInt(t.Unix(), 10), cp)
		uikit.RenderKVCard("Unix Millis", strconv.FormatInt(t.UnixMilli(), 10), cp)
		uikit.RenderKVCard("Local Time", t.Local().Format("2006-01-02 15:04:05 MST"), cp)
		uikit.RenderKVCard("UTC Time", t.UTC().Format("2006-01-02 15:04:05 UTC"), cp)
		uikit.RenderKVCard("ISO-8601", t.Format(time.RFC3339), cp)
	})
}

// --- 8. UUID Generator ---

type uuidSession struct {
	ctx  core.SessionContext
	uuid *ui.Signal[string]
}

func newUUIDSession(ctx core.SessionContext) *uuidSession {
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set("Press Regenerate or Enter to copy UUIDv4…")
	}
	return &uuidSession{ctx: ctx, uuid: ui.NewSignal(generateUUIDv4())}
}

func generateUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func (us *uuidSession) ManifestID() string   { return "codec" }
func (us *uuidSession) FeatureCode() string  { return "codec.uuid" }
func (us *uuidSession) Title() string        { return "UUID Generator" }
func (us *uuidSession) Icon() *ui.SVG        { return uikit.IconCode }
func (us *uuidSession) PreferredHeight() int { return 380 }
func (us *uuidSession) Close()               {}
func (us *uuidSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "regen", Title: "Generate Fresh UUIDv4", Shortcut: "CmdOrCtrl+R", Run: func() {
			us.uuid.Set(generateUUIDv4())
		}},
	}
}

func (us *uuidSession) Render() {
	ui.Shortcut(ui.Cmd, ui.KeyR, func() { us.uuid.Set(generateUUIDv4()) })
	ui.ScrollView().Style(s.Grow(1), s.Padding(14, 16), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center)).Children(func() {
			ui.Text("Cryptographic Random Identifiers").Style(uikit.SectionHeading, s.Grow(1))
			ui.PrimaryButton("Regenerate").OnClick(func() { us.uuid.Set(generateUUIDv4()) })
		})
		u := us.uuid.Get()
		cp := func(v string) { copyToast(us.ctx, v, "Copied " + v) }
		uikit.RenderKVCard("UUIDv4", u, cp)
		uikit.RenderKVCard("Uppercase", strings.ToUpper(u), cp)
		uikit.RenderKVCard("Compact Hex", strings.ReplaceAll(u, "-", ""), cp)
	})
}

// --- 9. Regex Live Tester ---

type regexSession struct {
	ctx    core.SessionContext
	sample *ui.Signal[string]
}

func newRegexSession(ctx core.SessionContext) *regexSession {
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set("Enter regular expression pattern (e.g. (?P<user>[a-z0-9._%+-]+)@([a-z0-9.-]+))…")
	}
	if ctx.SubInput != nil && ctx.SubInput.Peek() == "" {
		ctx.SubInput.Set(`([a-zA-Z0-9._%+-]+)@([a-zA-Z0-9.-]+\.[a-zA-Z]{2,})`)
	}
	seed := seedTextFromContext(ctx, "regex")
	if seed == "" {
		seed = "Contact alice@example.com or support@myl4uncher.app for updates."
	}
	return &regexSession{ctx: ctx, sample: ui.NewSignal(seed)}
}

func (rs *regexSession) ManifestID() string         { return "codec" }
func (rs *regexSession) FeatureCode() string        { return "codec.regex" }
func (rs *regexSession) Title() string              { return "Regex Live Tester" }
func (rs *regexSession) Icon() *ui.SVG              { return uikit.IconCode }
func (rs *regexSession) PreferredHeight() int       { return 500 }
func (rs *regexSession) Close()                     {}
func (rs *regexSession) Actions() []core.ActionItem { return nil }

func (rs *regexSession) Render() {
	ui.ScrollView().Style(s.Grow(1), s.Padding(14, 16), s.Gap(10)).Children(func() {
		ui.Text("Test Input Corpus").Style(uikit.SectionHeading)
		ui.TextArea(rs.sample).Label("Regex test input").Style(s.Height(110), s.Width(s.Fill))

		pattern := ""
		if rs.ctx.SubInput != nil {
			pattern = rs.ctx.SubInput.Get()
		}
		if pattern == "" {
			ui.Text("Type a Go regexp pattern in the top SubInput bar.").Style(s.TextColor(s.Palette.TextMuted))
			return
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			ui.Text("Pattern error: " + err.Error()).Style(s.TextColor(s.Palette.Danger))
			return
		}
		matches := re.FindAllStringSubmatch(rs.sample.Get(), 50)
		ui.Text(fmt.Sprintf("Matches (%d found)", len(matches))).Style(uikit.SectionHeading)
		for idx, m := range matches {
			summary := m[0]
			if len(m) > 1 {
				summary += "   Groups: [" + strings.Join(m[1:], ", ") + "]"
			}
			uikit.RenderKVCard(fmt.Sprintf("Match #%d", idx+1), summary, func(v string) {
				copyToast(rs.ctx, m[0], "Copied match")
			})
		}
	})
}

func seedTextFromContext(ctx core.SessionContext, stripKeywords ...string) string {
	if strings.TrimSpace(ctx.Payload.Text) != "" {
		q := strings.TrimSpace(ctx.Query)
		for _, kw := range stripKeywords {
			if strings.EqualFold(q, kw) && ctx.Payload.Text == ctx.Query {
				return ""
			}
		}
		return ctx.Payload.Text
	}
	q := strings.TrimSpace(ctx.Query)
	for _, kw := range stripKeywords {
		if strings.EqualFold(q, kw) {
			return ""
		}
	}
	return q
}

func copyToast(ctx core.SessionContext, text, msg string) {
	if ctx.CopyText != nil {
		ctx.CopyText(text)
	} else {
		mygo.Clipboard.WriteText(text)
	}
	if ctx.Toast != nil {
		ctx.Toast(msg)
	}
}
