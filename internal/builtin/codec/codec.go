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
	"sync"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
)

// Provider bundles the built-in developer transformation, inspection, and hashing tools.
type Provider struct{}

// NewProvider creates the developer codec suite provider.
func NewProvider() *Provider { return &Provider{} }

// Manifest declares all 9 developer workbench features and their semantic/regex/file triggers.
func (p *Provider) Manifest() core.ToolManifest {
	return core.ToolManifest{
		ID:            "codec",
		Name:          "Developer Workbench",
		NameZH:        "开发者编解码工作台",
		Description:   "JSON formatter, Diff viewer, Base64, URL, JWT, Hashing, Timestamps, UUID/Password, and Regex",
		DescriptionZH: "JSON 格式化、Diff 对比、Base64、URL、JWT、文件哈希、时间戳、UUID/密码与正则测试",
		Icon:          uikit.IconCode,
		Features: []core.FeatureSpec{
			{
				Code:       "codec.json",
				Title:      "JSON Formatter & Inspector",
				TitleZH:    "JSON 格式化与路径透视",
				Subtitle:   "Pretty-print, minify, sort keys, escape/unescape, Go struct, query paths, and validate JSON",
				SubtitleZH: "语法高亮美化、压缩、键排序、转义/反转义、生成 Go Struct 与路径查询",
				Keywords:   []string{"json", "format", "minify", "pretty", "struct", "格式化"},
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
				TitleZH:    "文本与代码 Diff 对比器",
				Subtitle:   "Side-by-side and unified syntax-highlighted diff comparison",
				SubtitleZH: "支持双栏与合并视图的实时语法高亮文本/文件差异对比",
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
				TitleZH:    "Base64 编码 / 解码",
				Subtitle:   "Encode and decode standard and URL-safe Base64 strings",
				SubtitleZH: "标准与 URL-Safe 双向实时 Base64 编解码",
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
				Code:       "codec.url",
				Title:      "URL Encoder / Query Inspector",
				TitleZH:    "URL 编解码与参数解析",
				Subtitle:   "Percent-encode/decode URLs and inspect query string parameters",
				SubtitleZH: "URL 百分号编解码与 Query 参数键值拆解表",
				Keywords:   []string{"urlencode", "urldecode", "percent", "query", "url编解码"},
				Mode:       core.ModeInlineView,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "urlencode"},
					{Kind: core.TriggerKeyword, Keyword: "urldecode"},
					{Kind: core.TriggerRegex, Semantic: core.PayloadURL, Priority: 45},
				},
			},
			{
				Code:       "codec.jwt",
				Title:      "JWT Token Inspector",
				TitleZH:    "JWT 令牌本地解析器",
				Subtitle:   "Decode JWT header, claims payload, and expiration timestamps locally",
				SubtitleZH: "离线解码 JWT Header、Payload 声明与过期倒计时状态",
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
				TitleZH:    "哈希摘要与文件校验生成器",
				Subtitle:   "Compute MD5, SHA-1, SHA-256, and SHA-512 digests for text or files",
				SubtitleZH: "实时计算文本或任意本地大文件的 MD5 / SHA-1 / SHA-256 / SHA-512",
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
				TitleZH:    "Unix 时间戳与日期转换",
				Subtitle:   "Convert between Unix seconds/milliseconds, local time, UTC, and ISO-8601",
				SubtitleZH: "秒/毫秒级时间戳与本地时区、UTC、ISO-8601 双向转换",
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
				Code:       "codec.uuid",
				Title:      "UUID, NanoID & Password Generator",
				TitleZH:    "UUID / NanoID / 随机密码生成器",
				Subtitle:   "Generate cryptographic UUIDv4, NanoID, strong passwords, and batch UUIDs",
				SubtitleZH: "生成加密级 UUIDv4、NanoID、高强度随机密码及批量 UUID",
				Keywords:   []string{"uuid", "guid", "nanoid", "password", "random", "密码"},
				Mode:       core.ModeInlineView,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "uuid"},
					{Kind: core.TriggerKeyword, Keyword: "password"},
					{Kind: core.TriggerRegex, Semantic: core.PayloadUUID, Priority: 45},
				},
			},
			{
				Code:       "codec.regex",
				Title:      "Regular Expression Live Tester",
				TitleZH:    "正则表达式测试与替换预览",
				Subtitle:   "Test regular expressions with live match groups and replacement preview",
				SubtitleZH: "实时高亮匹配数量、捕获分组提取与替换结果预览",
				Keywords:   []string{"regex", "regexp", "pattern", "match", "正则"},
				Mode:       core.ModeInlineView,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "regex"},
				},
			},
		},
	}
}

// DynamicCandidates surfaces instant timestamp conversion right in search results.
func (p *Provider) DynamicCandidates(query string, payload core.Payload) []core.Candidate {
	q := strings.TrimSpace(query)
	zh := i18n.PeekZH()
	tsBadge := "Timestamp"
	if zh {
		tsBadge = "时间戳"
	}
	if strings.EqualFold(q, "now") {
		now := time.Now()
		sec := strconv.FormatInt(now.Unix(), 10)
		iso := now.Format(time.RFC3339)
		title := "Unix Timestamp: " + sec
		sub := iso + "  (Press Enter to copy)"
		if zh {
			title = "当前时间戳: " + sec
			sub = iso + "  （按 Enter 复制秒级时间戳）"
		}
		return []core.Candidate{
			{
				ID:          "codec:now",
				FeatureCode: "codec.time",
				ToolID:      "codec",
				Title:       title,
				Subtitle:    sub,
				Badge:       tsBadge,
				Score:       1150,
				Icon:        uikit.IconClock,
				Mode:        core.ModeInstantAction,
				Activate: func(host core.HostContext) {
					if host.CopyText != nil {
						host.CopyText(sec)
					}
					if host.Toast != nil {
						host.Toast(i18n.T("已复制时间戳 ", "Copied timestamp ") + sec)
					}
					if host.HideLauncher != nil {
						host.HideLauncher()
					}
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
			prefix := "Converted: "
			if zh {
				prefix = "时间转换: "
			}
			return []core.Candidate{
				{
					ID:          "codec:ts-instant",
					FeatureCode: "codec.time",
					ToolID:      "codec",
					Title:       prefix + formatted,
					Subtitle:    fmt.Sprintf("Unix: %d  ·  UTC: %s", t.Unix(), t.UTC().Format(time.RFC3339)),
					Badge:       tsBadge,
					Score:       1180,
					Icon:        uikit.IconClock,
					Mode:        core.ModeInstantAction,
					Activate: func(host core.HostContext) {
						if host.CopyText != nil {
							host.CopyText(formatted)
						}
						if host.Toast != nil {
							host.Toast(i18n.T("已复制 ", "Copied ") + formatted)
						}
						if host.HideLauncher != nil {
							host.HideLauncher()
						}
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
	ctx        core.SessionContext
	buf        *editor.Buffer
	st         *editor.State
	status     *ui.Signal[string]
	queryMatch *ui.Signal[string]
	goStruct   *ui.Signal[string]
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
		ctx.SubPlaceholder.Set(i18n.T("输入路径查询字段（如 user.name 或 items[0].id）…", "Enter path query (e.g. user.name or items[0].id)…"))
	}
	js := &jsonSession{
		ctx:        ctx,
		buf:        buf,
		st:         &editor.State{Buffer: buf, Theme: &editor.Theme{Transparent: true}},
		status:     ui.NewSignal(""),
		queryMatch: ui.NewSignal(""),
		goStruct:   ui.NewSignal(""),
	}
	js.validateCurrent()
	buf.OnEdit(func(_, _ editor.Snapshot, _ []editor.Change) {
		js.validateCurrent()
		js.evaluatePathQuery()
	})
	return js
}

func (js *jsonSession) ManifestID() string   { return "codec" }
func (js *jsonSession) FeatureCode() string  { return "codec.json" }
func (js *jsonSession) Title() string        { return i18n.T("JSON 工作台", "JSON Workbench") }
func (js *jsonSession) Icon() *ui.SVG        { return uikit.IconCode }
func (js *jsonSession) PreferredHeight() int { return 540 }
func (js *jsonSession) Close()               {}

func (js *jsonSession) validateCurrent() {
	raw := strings.TrimSpace(js.buf.String())
	if raw == "" {
		js.status.Set(i18n.T("请在编辑器中粘贴或输入 JSON 内容", "Paste or type JSON into the editor"))
		return
	}
	if json.Valid([]byte(raw)) {
		js.status.Set(fmt.Sprintf("Valid JSON · %d B · %d lines", len(raw), js.buf.LineCount()))
	} else {
		var tmp any
		if err := json.Unmarshal([]byte(raw), &tmp); err != nil {
			js.status.Set("Invalid JSON: " + err.Error())
		}
	}
}

var reBracketIndex = regexp.MustCompile(`\[(\d+)\]`)

// QueryJSONPath evaluates a dot/bracket path expression (e.g. "items[0].name" or "user.id") against raw JSON.
func QueryJSONPath(rawJSON, path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	var root any
	dec := json.NewDecoder(strings.NewReader(rawJSON))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil {
		return ""
	}
	normalized := reBracketIndex.ReplaceAllString(path, ".$1")
	normalized = strings.TrimPrefix(normalized, "$")
	normalized = strings.TrimPrefix(normalized, ".")
	cur := root
	for _, seg := range strings.Split(normalized, ".") {
		if seg == "" {
			continue
		}
		switch node := cur.(type) {
		case map[string]any:
			next, ok := node[seg]
			if !ok {
				return "<not found>"
			}
			cur = next
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return "<index out of bounds>"
			}
			cur = node[idx]
		default:
			return "<leaf reached>"
		}
	}
	if sVal, ok := cur.(string); ok {
		return sVal
	}
	b, _ := json.Marshal(cur)
	return string(b)
}

func (js *jsonSession) evaluatePathQuery() {
	if js.ctx.SubInput == nil {
		return
	}
	js.queryMatch.Set(QueryJSONPath(js.buf.String(), js.ctx.SubInput.Peek()))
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

func (js *jsonSession) generateGoStruct() {
	out, err := JSONToGoStruct(js.buf.String(), "AutoGenerated")
	if err != nil {
		js.status.Set("Error: " + err.Error())
		return
	}
	js.goStruct.Set(out)
	copyToast(js.ctx, out, i18n.T("已生成并复制 Go Struct", "Copied Go struct"))
}

func (js *jsonSession) openJSONFile() {
	win := mygo.CurrentWindow()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:  win,
			Title:   "Open JSON File",
			Filters: []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json", "jsonl"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		data, err := os.ReadFile(paths[0])
		if err != nil {
			return
		}
		text := string(data)
		if pretty, err := formatJSONText(text, false); err == nil {
			text = pretty
		}
		if win != nil {
			win.Update(func() { js.buf.Set(text) })
		} else {
			js.buf.Set(text)
		}
	}()
}

func (js *jsonSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "fmt", Title: i18n.T("格式化美化 JSON", "Format / Pretty-Print JSON"), Run: func() {
			js.applyTransform(func(in string) (string, error) { return formatJSONText(in, false) }, "Formatted JSON")
		}},
		{ID: "sort", Title: i18n.T("格式化并递归排序键名", "Format & Sort Object Keys"), Run: func() {
			js.applyTransform(func(in string) (string, error) { return formatJSONText(in, true) }, "Sorted keys")
		}},
		{ID: "min", Title: i18n.T("压缩单行 JSON", "Minify JSON"), Run: func() {
			js.applyTransform(minifyJSONText, "Minified JSON")
		}},
		{ID: "go-struct", Title: i18n.T("生成 Go Struct 定义并复制", "Convert JSON to Go Struct"), Run: js.generateGoStruct},
		{ID: "escape", Title: i18n.T("转义为 JSON 字符串字面量", "Escape as JSON String"), Run: func() {
			js.applyTransform(func(in string) (string, error) {
				b, err := json.Marshal(in)
				return string(b), err
			}, "Escaped string")
		}},
		{ID: "unescape", Title: i18n.T("反转义 JSON 字符串", "Unescape JSON String"), Run: func() {
			js.applyTransform(unescapeJSONText, "Unescaped string")
		}},
		{ID: "open", Title: i18n.T("从文件加载 JSON…", "Load JSON File…"), Run: js.openJSONFile},
		{ID: "copy", Title: i18n.T("复制全部内容", "Copy Editor Contents"), Run: func() {
			copyToast(js.ctx, js.buf.String(), i18n.T("已复制 JSON", "Copied JSON"))
		}},
	}
}

func (js *jsonSession) Render() {
	if js.ctx.SubInput != nil {
		ui.Watch(js.ctx.SubInput.Get, func(_, _ string) {
			js.evaluatePathQuery()
		})
	}

	ui.Column().Style(uikit.PageFill).Children(func() {
		ui.Row().Style(uikit.ToolbarRow).Children(func() {
			ui.PrimaryButton(i18n.TFunc("美化", "Format")).Style(uikit.SquareControl).OnClick(func() {
				js.applyTransform(func(in string) (string, error) { return formatJSONText(in, false) }, "Formatted JSON")
			})
			ui.Button(i18n.TFunc("排序键", "Sort Keys")).Style(uikit.SquareControl).OnClick(func() {
				js.applyTransform(func(in string) (string, error) { return formatJSONText(in, true) }, "Sorted object keys")
			})
			ui.Button(i18n.TFunc("压缩", "Minify")).Style(uikit.SquareControl).OnClick(func() {
				js.applyTransform(minifyJSONText, "Minified JSON")
			})
			ui.Button("Go Struct").Style(uikit.SquareControl).OnClick(js.generateGoStruct)
			ui.Button(i18n.TFunc("转义", "Escape")).Style(uikit.SquareControl).OnClick(func() {
				js.applyTransform(func(in string) (string, error) {
					b, err := json.Marshal(in)
					return string(b), err
				}, "Escaped string")
			})
			ui.Button(i18n.TFunc("反转义", "Unescape")).Style(uikit.SquareControl).OnClick(func() {
				js.applyTransform(unescapeJSONText, "Unescaped string")
			})
			ui.Button(i18n.TFunc("打开文件…", "File…")).Style(uikit.SquareControl).OnClick(js.openJSONFile)
			ui.Spacer()
			ui.Button(i18n.TFunc("粘贴", "Paste")).Style(uikit.SquareControl).OnClick(func() {
				if clip := mygo.Clipboard.ReadText(); clip != "" {
					if pretty, err := formatJSONText(clip, false); err == nil {
						js.buf.Set(pretty)
					} else {
						js.buf.Set(clip)
					}
				}
			})
			ui.Button(i18n.TFunc("复制", "Copy")).Style(uikit.SquareControl).OnClick(func() {
				copyToast(js.ctx, js.buf.String(), i18n.T("已复制 JSON", "Copied JSON"))
			})
		})

		ui.Show(func() bool { return js.queryMatch.Get() != "" }, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Padding(6, 14), s.Gap(10), s.Align(s.Center), s.Background(s.Palette.Accent.Alpha(0.12))).Children(func() {
				ui.Text(i18n.TFunc("路径结果:", "Path Match:")).Style(s.FontSize(12), s.FontWeight(s.Bold))
				ui.Text(js.queryMatch).Style(uikit.MonoValue).Selectable()
				ui.Button(i18n.TFunc("复制结果", "Copy Match")).Style(uikit.SquareControl).OnClick(func() {
					copyToast(js.ctx, js.queryMatch.Peek(), i18n.T("已复制字段值", "Copied path value"))
				})
			})
		})

		ui.Show(func() bool { return js.goStruct.Get() != "" }, func() {
			ui.Column().Style(s.Padding(8, 14), s.Gap(6), s.Background(s.Palette.Surface)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text("Go Struct").Style(uikit.SectionHeading, s.Grow(1))
					ui.Button(i18n.TFunc("复制", "Copy")).Style(uikit.SquareControl).OnClick(func() {
						copyToast(js.ctx, js.goStruct.Peek(), i18n.T("已复制 Go Struct", "Copied Go struct"))
					})
					ui.Button(i18n.TFunc("关闭", "Close")).Style(uikit.SquareControl).OnClick(func() {
						js.goStruct.Set("")
					})
				})
				ui.ScrollView().Style(s.MaxHeight(160)).Children(func() {
					ui.Text(js.goStruct).Style(s.Font("monospace"), s.FontSize(12)).Selectable()
				})
			})
		})

		ui.Divider()
		editor.View(js.st).Style(s.Grow(1), s.Width(s.Fill), s.Height(0))
		ui.Divider()
		ui.Row().Style(s.Direction(s.Horizontal), s.Height(26), s.Padding(0, 14), s.Align(s.Center)).Children(func() {
			ui.Text(js.status).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
	})
}

// JSONToGoStruct converts a valid JSON document into an idiomatic Go struct definition.
func JSONToGoStruct(raw, typeName string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("empty JSON input")
	}
	if typeName == "" {
		typeName = "AutoGenerated"
	}
	var root any
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil {
		return "", err
	}
	var sb strings.Builder
	sb.WriteString("type ")
	sb.WriteString(typeName)
	sb.WriteString(" ")
	writeGoType(&sb, root, 0)
	return sb.String(), nil
}

func writeGoType(sb *strings.Builder, v any, indent int) {
	switch val := v.(type) {
	case map[string]any:
		if len(val) == 0 {
			sb.WriteString("map[string]any")
			return
		}
		sb.WriteString("struct {\n")
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		pad := strings.Repeat("\t", indent+1)
		for _, k := range keys {
			sb.WriteString(pad)
			sb.WriteString(goExportedFieldName(k))
			sb.WriteString(" ")
			writeGoType(sb, val[k], indent+1)
			sb.WriteString(fmt.Sprintf(" `json:%q`\n", k))
		}
		sb.WriteString(strings.Repeat("\t", indent))
		sb.WriteString("}")
	case []any:
		sb.WriteString("[]")
		if len(val) == 0 {
			sb.WriteString("any")
			return
		}
		writeGoType(sb, val[0], indent)
	case string:
		sb.WriteString("string")
	case bool:
		sb.WriteString("bool")
	case json.Number:
		if strings.ContainsAny(val.String(), ".eE") {
			sb.WriteString("float64")
		} else {
			sb.WriteString("int64")
		}
	default:
		sb.WriteString("any")
	}
}

func goExportedFieldName(key string) string {
	parts := strings.FieldsFunc(key, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(parts) == 0 {
		return "Field"
	}
	var out strings.Builder
	for _, p := range parts {
		upper := strings.ToUpper(p)
		switch upper {
		case "ID", "URL", "URI", "API", "HTTP", "HTTPS", "JSON", "XML", "HTML", "CSS", "SQL", "UUID", "IP", "CPU", "RAM":
			out.WriteString(upper)
		default:
			runes := []rune(p)
			runes[0] = unicode.ToUpper(runes[0])
			out.WriteString(string(runes))
		}
	}
	res := out.String()
	if res == "" || unicode.IsDigit(rune(res[0])) {
		return "Field" + res
	}
	return res
}

func unescapeJSONText(in string) (string, error) {
	var out string
	if err := json.Unmarshal([]byte(strings.TrimSpace(in)), &out); err != nil {
		return "", err
	}
	if pretty, err := formatJSONText(out, false); err == nil {
		return pretty, nil
	}
	return out, nil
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
	ctx       core.SessionContext
	oldBuf    *editor.Buffer
	newBuf    *editor.Buffer
	diffState *editor.DiffState
	unified   *ui.Signal[bool]
	ignoreWS  *ui.Signal[bool]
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
		ctx.SubPlaceholder.Set(i18n.T("直接编辑左右两侧内容实时对比差异…", "Edit either pane directly to compare live text differences…"))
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
		Theme:            &editor.Theme{Transparent: true},
	}
}

func (ds *diffSession) pickFileInto(target *editor.Buffer) {
	win := mygo.CurrentWindow()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: "Select File to Compare"})
		if err != nil || len(paths) == 0 {
			return
		}
		data, err := os.ReadFile(paths[0])
		if err != nil {
			return
		}
		if win != nil {
			win.Update(func() { target.Set(string(data)) })
		} else {
			target.Set(string(data))
		}
	}()
}

func (ds *diffSession) ManifestID() string   { return "codec" }
func (ds *diffSession) FeatureCode() string  { return "codec.diff" }
func (ds *diffSession) Title() string        { return i18n.T("Diff 对比", "Diff Viewer") }
func (ds *diffSession) Icon() *ui.SVG        { return uikit.IconCode }
func (ds *diffSession) PreferredHeight() int { return 560 }
func (ds *diffSession) Close()               {}

func (ds *diffSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "paste-left", Title: i18n.T("粘贴剪贴板到左侧 (原文)", "Paste Clipboard into Left"), Run: func() {
			ds.oldBuf.Set(mygo.Clipboard.ReadText())
		}},
		{ID: "paste-right", Title: i18n.T("粘贴剪贴板到右侧 (新文)", "Paste Clipboard into Right"), Run: func() {
			ds.newBuf.Set(mygo.Clipboard.ReadText())
		}},
		{ID: "swap", Title: i18n.T("交换左右两侧文本", "Swap Left and Right Sides"), Run: func() {
			a, b := ds.oldBuf.String(), ds.newBuf.String()
			ds.oldBuf.Set(b)
			ds.newBuf.Set(a)
		}},
	}
}

func (ds *diffSession) Render() {
	ui.Column().Style(uikit.PageFill).Children(func() {
		ui.Row().Style(uikit.ToolbarRow).Children(func() {
			uikit.SecondaryButtonSM(i18n.TFunc("粘贴左侧", "Paste Left"), func() { ds.oldBuf.Set(mygo.Clipboard.ReadText()) })
			uikit.SecondaryButtonSM(i18n.TFunc("粘贴右侧", "Paste Right"), func() { ds.newBuf.Set(mygo.Clipboard.ReadText()) })
			uikit.SecondaryButtonSM(i18n.TFunc("左文件…", "Left File…"), func() { ds.pickFileInto(ds.oldBuf) })
			uikit.SecondaryButtonSM(i18n.TFunc("右文件…", "Right File…"), func() { ds.pickFileInto(ds.newBuf) })
			uikit.SecondaryButtonSM(i18n.TFunc("交换", "Swap"), func() {
				a, b := ds.oldBuf.String(), ds.newBuf.String()
				ds.oldBuf.Set(b)
				ds.newBuf.Set(a)
			})
			ui.Spacer()
			uikit.ToggleSwitch(ds.ignoreWS, "Ignore Whitespace", i18n.T("忽略空白", "Ignore WS"), func(val bool) {
				if ds.diffState != nil {
					ds.diffState.IgnoreWhitespace = val
					ds.diffState.Refresh()
				}
			})
			uikit.ToggleSwitch(ds.unified, "Unified Diff", i18n.T("合并视图", "Unified"), nil)
		})
		ui.Divider()
		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Height(0)).Children(func() {
			// DynamicOn remounts DiffView cleanly whenever layout switches between Split and Unified!
			ui.DynamicOn(ds.unified.Get, func(isUnified bool) {
				ds.rebuildDiffState(isUnified)
				editor.DiffView(ds.diffState).Style(s.Width(s.Fill), s.Height(s.Fill))
			})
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
		ctx.SubPlaceholder.Set(i18n.T("输入原文或 Base64 密文自动双向转换…", "Type or paste plain text or Base64 string…"))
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
func (bs *base64Session) Title() string        { return "Base64" }
func (bs *base64Session) Icon() *ui.SVG        { return uikit.IconCode }
func (bs *base64Session) PreferredHeight() int { return 480 }
func (bs *base64Session) Close()               {}

func (bs *base64Session) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "copy-encoded", Title: i18n.T("复制 Base64 编码结果", "Copy Encoded Base64"), Run: func() {
			src := bs.rawText.Peek()
			enc := base64.StdEncoding.EncodeToString([]byte(src))
			if bs.urlSafe.Peek() {
				enc = base64.RawURLEncoding.EncodeToString([]byte(src))
			}
			copyToast(bs.ctx, enc, i18n.T("已复制 Base64", "Copied Base64"))
		}},
		{ID: "copy-decoded", Title: i18n.T("复制 Base64 解码原文", "Copy Decoded UTF-8"), Run: func() {
			if dec, ok := tryDecodeAnyBase64(bs.rawText.Peek()); ok {
				copyToast(bs.ctx, dec, i18n.T("已复制解码文本", "Copied decoded text"))
			}
		}},
		{ID: "toggle-urlsafe", Title: i18n.T("切换 URL-Safe 模式", "Toggle URL-Safe Mode"), Run: func() {
			bs.urlSafe.Set(!bs.urlSafe.Peek())
		}},
	}
}

func (bs *base64Session) Render() {
	if bs.ctx.SubInput != nil {
		subReady := false
		ui.Watch(bs.ctx.SubInput.Get, func(v, _ string) {
			if !subReady {
				subReady = true
				return
			}
			bs.rawText.Set(v)
		})
	}
	ui.ScrollView().Style(s.Grow(1), s.Padding(14, 16), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(i18n.TFunc("待转换文本 / Base64 内容", "Source Text / Base64")).Style(uikit.SectionHeading, s.Grow(1))
			uikit.ToggleSwitch(bs.urlSafe, "URL-Safe Base64", "URL-Safe", nil)
		})
		ui.TextArea(bs.rawText).Label("Base64 source").Placeholder(i18n.TFunc("在此输入或粘贴多行文本…", "Enter plain text or Base64…")).
			Style(s.Height(96), s.Width(s.Fill), uikit.SquareControl)

		ui.Dynamic(func() {
			cpLbl := i18n.T("复制", "Copy")
			src := bs.rawText.Get()
			useURL := bs.urlSafe.Get()
			enc := base64.StdEncoding.EncodeToString([]byte(src))
			if useURL {
				enc = base64.RawURLEncoding.EncodeToString([]byte(src))
			}
			uikit.RenderKVCard(i18n.T("Base64 编码结果", "Encoded Base64"), enc, cpLbl, func(v string) {
				copyToast(bs.ctx, v, i18n.T("已复制 Base64", "Copied Base64"))
			})
			if dec, ok := tryDecodeAnyBase64(src); ok {
				uikit.RenderKVCard(i18n.T("Base64 解码原文", "Decoded UTF-8"), dec, cpLbl, func(v string) {
					copyToast(bs.ctx, v, i18n.T("已复制解码文本", "Copied decoded text"))
				})
			}
		})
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
	ctx core.SessionContext
	src *ui.Signal[string]
}

func newURLSession(ctx core.SessionContext) *urlSession {
	seed := seedTextFromContext(ctx, "urlencode", "urldecode")
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set(i18n.T("输入完整 URL 或待编解码参数…", "Enter URL or query component to encode/decode…"))
	}
	if ctx.SubInput != nil && seed != "" {
		ctx.SubInput.Set(seed)
	}
	return &urlSession{ctx: ctx, src: ui.NewSignal(seed)}
}

func (us *urlSession) ManifestID() string   { return "codec" }
func (us *urlSession) FeatureCode() string  { return "codec.url" }
func (us *urlSession) Title() string        { return i18n.T("URL 编解码", "URL Codec") }
func (us *urlSession) Icon() *ui.SVG        { return uikit.IconGlobe }
func (us *urlSession) PreferredHeight() int { return 460 }
func (us *urlSession) Close()               {}

func (us *urlSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "copy-query-enc", Title: i18n.T("复制 Query 编码结果", "Copy Query Encoded"), Run: func() {
			copyToast(us.ctx, url.QueryEscape(us.src.Peek()), i18n.T("已复制 Query 编码", "Copied Query Encoded"))
		}},
		{ID: "copy-path-enc", Title: i18n.T("复制 Path 编码结果", "Copy Path Encoded"), Run: func() {
			copyToast(us.ctx, url.PathEscape(us.src.Peek()), i18n.T("已复制 Path 编码", "Copied Path Encoded"))
		}},
		{ID: "copy-dec", Title: i18n.T("复制 URL 解码结果", "Copy URL Decoded"), Run: func() {
			raw := us.src.Peek()
			out, err := url.QueryUnescape(raw)
			if err != nil {
				out = raw
			}
			copyToast(us.ctx, out, i18n.T("已复制 URL 解码", "Copied URL Decoded"))
		}},
	}
}

func (us *urlSession) Render() {
	if us.ctx.SubInput != nil {
		ui.Watch(us.ctx.SubInput.Get, func(v, _ string) { us.src.Set(v) })
	}
	ui.ScrollView().Style(s.Grow(1), s.Padding(14, 16), s.Gap(10)).Children(func() {
		ui.Dynamic(func() {
			cpLbl := i18n.T("复制", "Copy")
			raw := us.src.Get()
			escaped := url.QueryEscape(raw)
			pathEscaped := url.PathEscape(raw)
			unescaped, err := url.QueryUnescape(raw)
			if err != nil {
				unescaped = raw
			}
			cp := func(v string) { copyToast(us.ctx, v, i18n.T("已复制", "Copied value")) }
			uikit.RenderKVCard("Query Encode", escaped, cpLbl, cp)
			uikit.RenderKVCard("Path Encode", pathEscaped, cpLbl, cp)
			uikit.RenderKVCard("URL Decode", unescaped, cpLbl, cp)

			if parsed, err := url.Parse(strings.TrimSpace(raw)); err == nil && parsed.RawQuery != "" {
				ui.Text(i18n.T("Query 参数拆解", "Parsed Query Parameters")).Style(uikit.SectionHeading)
				vals := parsed.Query()
				keys := make([]string, 0, len(vals))
				for k := range vals {
					keys = append(keys, k)
				}
				slices.Sort(keys)
				for _, k := range keys {
					uikit.RenderKVCard(k, strings.Join(vals[k], ", "), cpLbl, cp)
				}
			}
		})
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
		ctx.SubPlaceholder.Set(i18n.T("粘贴三段式 JWT Token (header.payload.signature)…", "Paste JWT token (header.payload.signature)…"))
	}
	if ctx.SubInput != nil && seed != "" {
		ctx.SubInput.Set(seed)
	}
	return &jwtSession{ctx: ctx, token: ui.NewSignal(seed)}
}

func (js *jwtSession) ManifestID() string   { return "codec" }
func (js *jwtSession) FeatureCode() string  { return "codec.jwt" }
func (js *jwtSession) Title() string        { return i18n.T("JWT 解析器", "JWT Inspector") }
func (js *jwtSession) Icon() *ui.SVG        { return uikit.IconCode }
func (js *jwtSession) PreferredHeight() int { return 520 }
func (js *jwtSession) Close()               {}

func decodeJWTSegments(tok string) (hdrPretty, payPretty string, payRaw []byte, ok bool) {
	parts := strings.Split(strings.TrimSpace(tok), ".")
	if len(parts) < 2 {
		return "", "", nil, false
	}
	hdrRaw, err1 := base64.RawURLEncoding.DecodeString(parts[0])
	payRaw, err2 := base64.RawURLEncoding.DecodeString(parts[1])
	if err1 != nil || err2 != nil {
		return "", "", nil, false
	}
	hdrPretty, _ = formatJSONText(string(hdrRaw), false)
	payPretty, _ = formatJSONText(string(payRaw), false)
	if hdrPretty == "" {
		hdrPretty = string(hdrRaw)
	}
	if payPretty == "" {
		payPretty = string(payRaw)
	}
	return hdrPretty, payPretty, payRaw, true
}

func (js *jwtSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "copy-header", Title: i18n.T("复制 JWT Header JSON", "Copy Decoded JWT Header"), Run: func() {
			if hdr, _, _, ok := decodeJWTSegments(js.token.Peek()); ok {
				copyToast(js.ctx, hdr, i18n.T("已复制 JWT Header", "Copied JWT header"))
			}
		}},
		{ID: "copy-payload", Title: i18n.T("复制 JWT Payload JSON", "Copy Decoded JWT Payload"), Run: func() {
			if _, pay, _, ok := decodeJWTSegments(js.token.Peek()); ok {
				copyToast(js.ctx, pay, i18n.T("已复制 JWT Payload", "Copied JWT payload"))
			}
		}},
	}
}

func (js *jwtSession) Render() {
	if js.ctx.SubInput != nil {
		ui.Watch(js.ctx.SubInput.Get, func(v, _ string) {
			js.token.Set(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "Bearer ")))
		})
	}
	ui.ScrollView().Style(s.Grow(1), s.Padding(14, 16), s.Gap(10)).Children(func() {
		ui.Dynamic(func() {
			cpLbl := i18n.T("复制", "Copy")
			tok := strings.TrimSpace(js.token.Get())
			if len(strings.Split(tok, ".")) < 2 {
				ui.Text(i18n.T("请在上方输入框粘贴 JWT Token。", "Paste a 3-part JWT token into the SubInput bar above.")).
					Style(s.TextColor(s.Palette.TextMuted))
				return
			}
			hdrPretty, payPretty, payRaw, ok := decodeJWTSegments(tok)
			if !ok {
				ui.Text(i18n.T("JWT Base64URL 解码失败，请检查令牌格式。", "Failed to base64url-decode JWT segments.")).
					Style(s.TextColor(s.Palette.Danger))
				return
			}

			var claims map[string]any
			if json.Unmarshal(payRaw, &claims) == nil {
				for _, field := range []string{"exp", "iat", "nbf"} {
					if num, ok := claims[field].(float64); ok {
						tm := time.Unix(int64(num), 0)
						status := tm.Local().Format("2006-01-02 15:04:05 MST")
						if field == "exp" {
							if time.Now().After(tm) {
								status += i18n.T(" (已过期)", " (EXPIRED)")
							} else {
								status += fmt.Sprintf(" (valid %s)", time.Until(tm).Round(time.Second))
							}
						}
						uikit.RenderKVCard("Claim: "+field, status, cpLbl, func(v string) { copyToast(js.ctx, v, "Copied") })
					}
				}
			}

			ui.Column().Style(uikit.CardBox).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center)).Children(func() {
					ui.Text("Header").Style(uikit.SectionHeading, s.Grow(1))
					ui.Button(cpLbl).Style(uikit.SquareControl).OnClick(func() { copyToast(js.ctx, hdrPretty, i18n.T("已复制 JWT Header", "Copied JWT header")) })
				})
				ui.Text(hdrPretty).Style(s.Font("monospace"), s.FontSize(12)).Selectable()
			})
			ui.Column().Style(uikit.CardBox).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center)).Children(func() {
					ui.Text("Payload Claims").Style(uikit.SectionHeading, s.Grow(1))
					ui.Button(cpLbl).Style(uikit.SquareControl).OnClick(func() { copyToast(js.ctx, payPretty, i18n.T("已复制 JWT Payload", "Copied JWT payload")) })
				})
				ui.Text(payPretty).Style(s.Font("monospace"), s.FontSize(12)).Selectable()
			})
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
	ctx         core.SessionContext
	textSrc     *ui.Signal[string]
	digests     *ui.Signal[hashDigests]
	fileMode    *ui.Signal[bool]
	mu          sync.Mutex
	postMain    func(func())
	pendingFile string
	closed      bool
}

func newHashSession(ctx core.SessionContext) *hashSession {
	hs := &hashSession{
		ctx:      ctx,
		textSrc:  ui.NewSignal(""),
		digests:  ui.NewSignal(hashDigests{}),
		fileMode: ui.NewSignal(false),
	}
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set(i18n.T("输入文本实时计算哈希，或点击下方按钮选择大文件…", "Type text in SubInput or pick a local file to compute checksums…"))
	}
	if len(ctx.Payload.Files) > 0 {
		p := ctx.Payload.Files[0]
		hs.fileMode.Set(true)
		if st, err := os.Stat(p); err == nil && st.Size() <= 2<<20 {
			hs.digests.Set(computeFileHashes(p))
		} else {
			hs.digests.Set(hashDigests{Target: "Computing checksum for " + filepath.Base(p) + "…"})
			hs.pendingFile = p
		}
	} else {
		seed := seedTextFromContext(ctx, "hash", "md5", "sha1", "sha256", "sha512")
		if ctx.SubInput != nil && seed != "" && !strings.Contains(seed, "\n") {
			ctx.SubInput.Set(seed)
		}
		hs.textSrc.Set(seed)
		hs.digests.Set(computeBytesHashes("Text", []byte(seed)))
	}
	return hs
}

func (hs *hashSession) hashFileAsync(path string, win *mygo.Window) {
	hs.fileMode.Set(true)
	hs.digests.Set(hashDigests{Target: "Computing checksum for " + filepath.Base(path) + "…"})
	go func() {
		d := computeFileHashes(path)
		hs.mu.Lock()
		closed := hs.closed
		post := hs.postMain
		hs.mu.Unlock()
		if closed {
			return
		}
		if win != nil {
			win.Update(func() { hs.digests.Set(d) })
		} else if post != nil {
			post(func() { hs.digests.Set(d) })
		}
	}()
}

func (hs *hashSession) pickFileToHash() {
	win := mygo.CurrentWindow()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: "Select File for Checksum"})
		if err != nil || len(paths) == 0 {
			return
		}
		if win != nil {
			win.Update(func() { hs.hashFileAsync(paths[0], win) })
		} else {
			hs.hashFileAsync(paths[0], nil)
		}
	}()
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

func (hs *hashSession) ManifestID() string   { return "codec" }
func (hs *hashSession) FeatureCode() string  { return "codec.hash" }
func (hs *hashSession) Title() string        { return i18n.T("哈希校验", "Hash Generator") }
func (hs *hashSession) Icon() *ui.SVG        { return uikit.IconCode }
func (hs *hashSession) PreferredHeight() int { return 480 }
func (hs *hashSession) Close() {
	hs.mu.Lock()
	hs.closed = true
	hs.mu.Unlock()
}
func (hs *hashSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "pick-file", Title: i18n.T("选择本地文件计算哈希…", "Pick File to Hash…"), Run: hs.pickFileToHash},
		{ID: "copy-sha256", Title: i18n.T("复制 SHA-256 摘要", "Copy SHA-256 Digest"), Run: func() {
			copyToast(hs.ctx, hs.digests.Peek().SHA256, i18n.T("已复制 SHA-256", "Copied SHA-256"))
		}},
		{ID: "copy-md5", Title: i18n.T("复制 MD5 摘要", "Copy MD5 Digest"), Run: func() {
			copyToast(hs.ctx, hs.digests.Peek().MD5, i18n.T("已复制 MD5", "Copied MD5"))
		}},
	}
}

func (hs *hashSession) Render() {
	c := ui.Current()
	hs.mu.Lock()
	hs.postMain = c.Post
	pending := hs.pendingFile
	hs.pendingFile = ""
	hs.mu.Unlock()
	if pending != "" {
		win := mygo.CurrentWindow()
		c.Post(func() { hs.hashFileAsync(pending, win) })
	}

	if hs.ctx.SubInput != nil {
		subReady := false
		ui.Watch(hs.ctx.SubInput.Get, func(v, _ string) {
			if !subReady {
				subReady = true
				return
			}
			hs.fileMode.Set(false)
			hs.textSrc.Set(v)
			hs.digests.Set(computeBytesHashes("Text", []byte(v)))
		})
	}
	textReady := false
	ui.Watch(hs.textSrc.Get, func(v, _ string) {
		if !textReady {
			textReady = true
			return
		}
		if !hs.fileMode.Peek() {
			hs.digests.Set(computeBytesHashes("Text", []byte(v)))
		}
	})

	ui.ScrollView().Style(s.Grow(1), s.Padding(14, 16), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(func() string { return hs.digests.Get().Target }).Style(uikit.SectionHeading, s.Grow(1), s.SingleLine(true))
			ui.Button(i18n.TFunc("选择文件…", "Pick File…")).Style(uikit.SquareControl).OnClick(hs.pickFileToHash)
		})

		ui.Show(func() bool { return !hs.fileMode.Get() }, func() {
			ui.TextArea(hs.textSrc).Label("Hash input text").
				Placeholder(i18n.TFunc("输入或粘贴文本…", "Type or paste text to hash…")).
				Style(s.Height(72), s.Width(s.Fill), uikit.SquareControl)
		})

		ui.Dynamic(func() {
			cpLbl := i18n.T("复制", "Copy")
			d := hs.digests.Get()
			cp := func(v string) { copyToast(hs.ctx, v, i18n.T("已复制摘要", "Copied digest")) }
			uikit.RenderKVCard("MD5", d.MD5, cpLbl, cp)
			uikit.RenderKVCard("SHA-1", d.SHA1, cpLbl, cp)
			uikit.RenderKVCard("SHA-256", d.SHA256, cpLbl, cp)
			uikit.RenderKVCard("SHA-512", d.SHA512, cpLbl, cp)
		})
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
		ctx.SubPlaceholder.Set(i18n.T("输入秒/毫秒时间戳或 YYYY-MM-DD HH:MM:SS / RFC3339…", "Enter Unix epoch (s/ms) or YYYY-MM-DD HH:MM:SS / RFC3339…"))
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
		digits := len(strings.TrimPrefix(trimmed, "-"))
		switch {
		case digits >= 18:
			return time.Unix(0, iv), true
		case digits >= 15:
			return time.UnixMicro(iv), true
		case digits >= 12:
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
		"2006-01-02 15:04",
		"2006-01-02",
		"2006/01/02 15:04:05",
	} {
		if t, err := time.ParseInLocation(layout, trimmed, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func (ts *timeSession) ManifestID() string   { return "codec" }
func (ts *timeSession) FeatureCode() string  { return "codec.time" }
func (ts *timeSession) Title() string        { return i18n.T("时间戳转换", "Timestamp") }
func (ts *timeSession) Icon() *ui.SVG        { return uikit.IconClock }
func (ts *timeSession) PreferredHeight() int { return 440 }
func (ts *timeSession) Close()               {}

func (ts *timeSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "now", Title: i18n.T("重置为当前时间 (Now)", "Set to Current Time (Now)"), Run: func() {
			now := time.Now()
			ts.cur.Set(now)
			if ts.ctx.SubInput != nil {
				ts.ctx.SubInput.Set(strconv.FormatInt(now.Unix(), 10))
			}
		}},
		{ID: "copy-sec", Title: i18n.T("复制 Unix 秒级时间戳", "Copy Unix Seconds"), Run: func() {
			v := strconv.FormatInt(ts.cur.Peek().Unix(), 10)
			copyToast(ts.ctx, v, i18n.T("已复制 ", "Copied ")+v)
		}},
		{ID: "copy-ms", Title: i18n.T("复制 Unix 毫秒时间戳", "Copy Unix Milliseconds"), Run: func() {
			v := strconv.FormatInt(ts.cur.Peek().UnixMilli(), 10)
			copyToast(ts.ctx, v, i18n.T("已复制 ", "Copied ")+v)
		}},
		{ID: "copy-iso", Title: i18n.T("复制 ISO-8601 时间", "Copy ISO-8601 (RFC3339)"), Run: func() {
			v := ts.cur.Peek().Format(time.RFC3339)
			copyToast(ts.ctx, v, i18n.T("已复制 ", "Copied ")+v)
		}},
	}
}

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
			ui.Text(i18n.TFunc("双向时间格式透视", "Converted Representations")).Style(uikit.SectionHeading, s.Grow(1))
			ui.PrimaryButton(i18n.TFunc("取当前时间 (Now)", "Current Time (Now)")).Style(uikit.SquareControl).OnClick(func() {
				now := time.Now()
				ts.cur.Set(now)
				if ts.ctx.SubInput != nil {
					ts.ctx.SubInput.Set(strconv.FormatInt(now.Unix(), 10))
				}
			})
		})

		ui.Dynamic(func() {
			cpLbl := "Copy"
			if i18n.IsZH() {
				cpLbl = "复制"
			}
			t := ts.cur.Get()
			cp := func(v string) { copyToast(ts.ctx, v, i18n.T("已复制 ", "Copied ")+v) }
			uikit.RenderKVCard("Unix Seconds", strconv.FormatInt(t.Unix(), 10), cpLbl, cp)
			uikit.RenderKVCard("Unix Millis", strconv.FormatInt(t.UnixMilli(), 10), cpLbl, cp)
			uikit.RenderKVCard("Unix Micros", strconv.FormatInt(t.UnixMicro(), 10), cpLbl, cp)
			uikit.RenderKVCard("Unix Nanos", strconv.FormatInt(t.UnixNano(), 10), cpLbl, cp)
			uikit.RenderKVCard("Local Time", t.Local().Format("2006-01-02 15:04:05 MST"), cpLbl, cp)
			uikit.RenderKVCard("UTC Time", t.UTC().Format("2006-01-02 15:04:05 UTC"), cpLbl, cp)
			uikit.RenderKVCard("ISO-8601", t.Format(time.RFC3339), cpLbl, cp)
		})
	})
}

// --- 8. UUID, NanoID & Password Generator ---

type uuidBundle struct {
	UUID     string
	NanoID   string
	Password string
	Batch5   string
}

type uuidSession struct {
	ctx    core.SessionContext
	bundle *ui.Signal[uuidBundle]
}

func newUUIDSession(ctx core.SessionContext) *uuidSession {
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set(i18n.T("按 Cmd/Ctrl+R 重新生成随机标识符与高强度密码…", "Press Cmd/Ctrl+R or Regenerate for fresh cryptographic IDs…"))
	}
	return &uuidSession{ctx: ctx, bundle: ui.NewSignal(generateBundle())}
}

func generateBundle() uuidBundle {
	var batch [5]string
	for i := range 5 {
		batch[i] = generateUUIDv4()
	}
	return uuidBundle{
		UUID:     batch[0],
		NanoID:   generateAlphabet(21, "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ_abcdefghijklmnopqrstuvwxyz-"),
		Password: generateAlphabet(24, "23456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz!@#$%^&*-_+="),
		Batch5:   strings.Join(batch[:], "\n"),
	}
}

func generateUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func generateAlphabet(n int, alphabet string) string {
	raw := make([]byte, n)
	_, _ = rand.Read(raw)
	out := make([]byte, n)
	for i, v := range raw {
		out[i] = alphabet[int(v)%len(alphabet)]
	}
	return string(out)
}

func (us *uuidSession) ManifestID() string   { return "codec" }
func (us *uuidSession) FeatureCode() string  { return "codec.uuid" }
func (us *uuidSession) Title() string        { return i18n.T("UUID 与密码生成", "ID & Password") }
func (us *uuidSession) Icon() *ui.SVG        { return uikit.IconCode }
func (us *uuidSession) PreferredHeight() int { return 450 }
func (us *uuidSession) Close()               {}
func (us *uuidSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "regen", Title: i18n.T("重新生成全部标识符", "Regenerate All IDs"), Shortcut: "CmdOrCtrl+R", Run: func() {
			us.bundle.Set(generateBundle())
		}},
		{ID: "copy-batch", Title: i18n.T("批量复制 5 个 UUID", "Copy 5 UUIDs"), Run: func() {
			copyToast(us.ctx, us.bundle.Peek().Batch5, i18n.T("已复制 5 个 UUID", "Copied 5 UUIDs"))
		}},
	}
}

func (us *uuidSession) Render() {
	ui.Shortcut(ui.Cmd, ui.KeyR, func() { us.bundle.Set(generateBundle()) })
	ui.ScrollView().Style(s.Grow(1), s.Padding(14, 16), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(i18n.TFunc("加密随机数生成器 (crypto/rand)", "Cryptographic Identifiers")).Style(uikit.SectionHeading, s.Grow(1))
			ui.Button(i18n.TFunc("批量复制 5 个 UUID", "Copy 5 UUIDs")).Style(uikit.SquareControl).OnClick(func() {
				copyToast(us.ctx, us.bundle.Peek().Batch5, i18n.T("已复制 5 个 UUID", "Copied 5 UUIDs"))
			})
			ui.PrimaryButton(i18n.TFunc("重新生成", "Regenerate")).Style(uikit.SquareControl).OnClick(func() {
				us.bundle.Set(generateBundle())
			})
		})

		ui.Dynamic(func() {
			cpLbl := i18n.T("复制", "Copy")
			b := us.bundle.Get()
			cp := func(v string) { copyToast(us.ctx, v, i18n.T("已复制 ", "Copied ")+v) }
			uikit.RenderKVCard("UUIDv4", b.UUID, cpLbl, cp)
			uikit.RenderKVCard("UUID (UPPER)", strings.ToUpper(b.UUID), cpLbl, cp)
			uikit.RenderKVCard("UUID (Compact)", strings.ReplaceAll(b.UUID, "-", ""), cpLbl, cp)
			uikit.RenderKVCard("NanoID (21)", b.NanoID, cpLbl, cp)
			uikit.RenderKVCard(i18n.T("强密码 (24位)", "Password (24)"), b.Password, cpLbl, cp)
		})
	})
}

// --- 9. Regex Live Tester & Replacement Preview ---

type regexSession struct {
	ctx     core.SessionContext
	sample  *ui.Signal[string]
	replace *ui.Signal[string]
}

func newRegexSession(ctx core.SessionContext) *regexSession {
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set(i18n.T("输入正则表达式（如 ([a-zA-Z0-9._%+-]+)@([a-zA-Z0-9.-]+)）…", "Enter Go regexp pattern…"))
	}
	if ctx.SubInput != nil && ctx.SubInput.Peek() == "" {
		ctx.SubInput.Set(`([a-zA-Z0-9._%+-]+)@([a-zA-Z0-9.-]+\.[a-zA-Z]{2,})`)
	}
	seed := seedTextFromContext(ctx, "regex")
	if seed == "" {
		seed = "Contact alice@example.com or support@myl4uncher.app for updates."
	}
	return &regexSession{
		ctx:     ctx,
		sample:  ui.NewSignal(seed),
		replace: ui.NewSignal("[$1 at $2]"),
	}
}

func (rs *regexSession) ManifestID() string   { return "codec" }
func (rs *regexSession) FeatureCode() string  { return "codec.regex" }
func (rs *regexSession) Title() string        { return i18n.T("正则测试", "Regex Tester") }
func (rs *regexSession) Icon() *ui.SVG        { return uikit.IconCode }
func (rs *regexSession) PreferredHeight() int { return 530 }
func (rs *regexSession) Close()               {}

func (rs *regexSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "copy-replaced", Title: i18n.T("复制替换结果", "Copy Replaced Output"), Run: func() {
			if rs.ctx.SubInput == nil {
				return
			}
			if re, err := regexp.Compile(rs.ctx.SubInput.Peek()); err == nil {
				out := re.ReplaceAllString(rs.sample.Peek(), rs.replace.Peek())
				copyToast(rs.ctx, out, i18n.T("已复制替换文本", "Copied replaced text"))
			}
		}},
		{ID: "copy-matches", Title: i18n.T("复制全部匹配项（按行分隔）", "Copy All Matches (One per Line)"), Run: func() {
			if rs.ctx.SubInput == nil {
				return
			}
			if re, err := regexp.Compile(rs.ctx.SubInput.Peek()); err == nil {
				found := re.FindAllString(rs.sample.Peek(), 200)
				copyToast(rs.ctx, strings.Join(found, "\n"), i18n.T("已复制全部匹配项", "Copied matches"))
			}
		}},
	}
}

func (rs *regexSession) Render() {
	ui.ScrollView().Style(s.Grow(1), s.Padding(14, 16), s.Gap(10)).Children(func() {
		ui.Text(i18n.TFunc("测试样本字符串", "Test Input Corpus")).Style(uikit.SectionHeading)
		ui.TextArea(rs.sample).Label("Regex test input").Style(s.Height(88), s.Width(s.Fill), uikit.SquareControl)

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(i18n.TFunc("替换模板 ($1, $2…):", "Replacement Template:")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.TextInput(rs.replace).Label("Regex replacement").Style(s.Grow(1), uikit.SquareControl)
		})

		ui.Dynamic(func() {
			cpLbl := i18n.T("复制", "Copy")
			pattern := ""
			if rs.ctx.SubInput != nil {
				pattern = rs.ctx.SubInput.Get()
			}
			corpus := rs.sample.Get()
			replTpl := rs.replace.Get()

			if pattern == "" {
				ui.Text(i18n.T("请在顶部输入框输入正则表达式。", "Type a Go regexp pattern in the top SubInput bar.")).
					Style(s.TextColor(s.Palette.TextMuted))
				return
			}
			re, err := regexp.Compile(pattern)
			if err != nil {
				ui.Text("Pattern error: " + err.Error()).Style(s.TextColor(s.Palette.Danger))
				return
			}

			replaced := re.ReplaceAllString(corpus, replTpl)
			uikit.RenderKVCard(i18n.T("替换预览结果", "Replaced Output"), replaced, cpLbl, func(v string) {
				copyToast(rs.ctx, v, i18n.T("已复制替换文本", "Copied replaced text"))
			})

			matches := re.FindAllStringSubmatch(corpus, 50)
			ui.Text(fmt.Sprintf(i18n.T("匹配结果 (共 %d 处)", "Matches (%d found)"), len(matches))).Style(uikit.SectionHeading)
			for idx, m := range matches {
				mCopy := m
				summary := mCopy[0]
				if len(mCopy) > 1 {
					summary += "   Groups: [" + strings.Join(mCopy[1:], ", ") + "]"
				}
				uikit.RenderKVCard(fmt.Sprintf("#%d", idx+1), summary, cpLbl, func(string) {
					copyToast(rs.ctx, mCopy[0], i18n.T("已复制匹配项", "Copied match"))
				})
			}
		})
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
