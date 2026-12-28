package core

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// PayloadKind enumerates semantic tags detected by ContextInspector.
type PayloadKind string

const (
	PayloadEmpty     PayloadKind = ""
	PayloadText      PayloadKind = "text"
	PayloadMath      PayloadKind = "math"
	PayloadURL       PayloadKind = "url"
	PayloadPath      PayloadKind = "path"
	PayloadJSON      PayloadKind = "json"
	PayloadJWT       PayloadKind = "jwt"
	PayloadTimestamp PayloadKind = "timestamp"
	PayloadColor     PayloadKind = "color"
	PayloadBase64    PayloadKind = "base64"
	PayloadUUID      PayloadKind = "uuid"
	PayloadFiles     PayloadKind = "files"
	PayloadImage     PayloadKind = "image"
)

// Payload encapsulates typed data from either user query input or a clipboard/drop snapshot.
type Payload struct {
	Primary   PayloadKind
	Tags      []PayloadKind
	Text      string
	Files     []string
	ImagePNG  []byte
	ImageW    int
	ImageH    int
	Label     string // Short chip text, e.g. "JSON · 248 B" or "3 Files"
	CreatedAt time.Time
}

// IsEmpty reports whether the payload carries no meaningful content.
func (p Payload) IsEmpty() bool {
	return p.Primary == PayloadEmpty && strings.TrimSpace(p.Text) == "" && len(p.Files) == 0 && len(p.ImagePNG) == 0
}

// HasTag checks if k is among the detected semantic tags.
func (p Payload) HasTag(k PayloadKind) bool {
	return p.Primary == k || slices.Contains(p.Tags, k)
}

var (
	reUUID      = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	reHexColor  = regexp.MustCompile(`(?i)^#([0-9a-f]{3}|[0-9a-f]{4}|[0-9a-f]{6}|[0-9a-f]{8})$`)
	reFuncColor = regexp.MustCompile(`(?i)^(rgb|rgba|hsl|hsla|oklch)\(\s*[\d.%\s,/deg]+\)$`)
	reEpoch     = regexp.MustCompile(`^\d{10}(\d{3}|\d{6}|\d{9})?$`)
	reDomainURL = regexp.MustCompile(`(?i)^(https?://|mailto:)[^\s]+$|^[a-z0-9-]+(\.[a-z0-9-]+)+(/[^\s]*)?$`)
	reMathHint  = regexp.MustCompile(`(?i)^(=|0x[0-9a-f]+|0b[01]+|0o[0-7]+|\d+(\.\d+)?\s*(kb|mb|gb|tb|kib|mib|gib|tib|b|ms|s|min|h|km|m|cm|mm|mi|ft|in|kg|g|lb|c|f)\s+(to|in)\s+[a-z]+|[0-9+\-*/%^().,\s&|<>~]+|(sin|cos|tan|sqrt|cbrt|hypot|deg|rad|exp|log|log2|log10|ln|abs|pow|min|max|ceil|floor|round)\s*\()`)
)

// InspectText classifies raw text into a multi-tagged semantic Payload.
func InspectText(raw string) Payload {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Payload{}
	}
	p := Payload{
		Primary:   PayloadText,
		Tags:      []PayloadKind{PayloadText},
		Text:      raw,
		CreatedAt: time.Now(),
	}

	addPrimary := func(k PayloadKind) {
		if !slices.Contains(p.Tags, k) {
			p.Tags = append([]PayloadKind{k}, p.Tags...)
		}
		if p.Primary == PayloadText {
			p.Primary = k
		}
	}

	// 1. JSON check
	if (strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}")) ||
		(strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]")) {
		if json.Valid([]byte(trimmed)) {
			addPrimary(PayloadJSON)
		}
	}

	// 2. JWT check (header.payload.signature)
	if looksLikeJWT(trimmed) {
		addPrimary(PayloadJWT)
	}

	// 3. Color check
	if reHexColor.MatchString(trimmed) || reFuncColor.MatchString(trimmed) {
		addPrimary(PayloadColor)
	}

	// 4. UUID check
	if reUUID.MatchString(trimmed) {
		addPrimary(PayloadUUID)
	}

	// 5. Unix Timestamp or RFC3339 check
	if looksLikeTimestamp(trimmed) {
		addPrimary(PayloadTimestamp)
	}

	// 6. Filesystem path check
	if expanded := ExpandUserPath(trimmed); expanded != "" && looksLikePath(trimmed, expanded) {
		addPrimary(PayloadPath)
	}

	// 7. URL check
	if looksLikeURL(trimmed) {
		addPrimary(PayloadURL)
	}

	// 8. Base64 check (only single-line or clean multi-line base64 of length >= 12)
	if p.Primary == PayloadText && looksLikeBase64(trimmed) {
		addPrimary(PayloadBase64)
	}

	// 9. Math / unit expression hint
	if looksLikeMathHint(trimmed) {
		if !slices.Contains(p.Tags, PayloadMath) {
			p.Tags = append(p.Tags, PayloadMath)
		}
		if p.Primary == PayloadText {
			p.Primary = PayloadMath
		}
	}

	p.Label = formatTextLabel(p.Primary, trimmed)
	return p
}

// InspectFiles builds a Payload from local filesystem paths (e.g. clipboard or drag-and-drop).
func InspectFiles(paths []string) Payload {
	var clean []string
	for _, path := range paths {
		if path = strings.TrimSpace(path); path != "" {
			clean = append(clean, path)
		}
	}
	if len(clean) == 0 {
		return Payload{}
	}
	label := filepath.Base(clean[0])
	if len(clean) > 1 {
		label = fmt.Sprintf("%d Files (%s…)", len(clean), label)
	} else {
		label = "File · " + label
	}
	return Payload{
		Primary:   PayloadFiles,
		Tags:      []PayloadKind{PayloadFiles},
		Files:     clean,
		Text:      strings.Join(clean, "\n"),
		Label:     label,
		CreatedAt: time.Now(),
	}
}

// InspectImage builds a Payload from clipboard PNG/JPEG bytes.
func InspectImage(imgBytes []byte) Payload {
	if len(imgBytes) == 0 {
		return Payload{}
	}
	w, h := 0, 0
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(imgBytes)); err == nil {
		w, h = cfg.Width, cfg.Height
	}
	label := fmt.Sprintf("Image · %d KB", max(1, len(imgBytes)/1024))
	if w > 0 && h > 0 {
		label = fmt.Sprintf("Image · %d×%d", w, h)
	}
	return Payload{
		Primary:   PayloadImage,
		Tags:      []PayloadKind{PayloadImage},
		ImagePNG:  imgBytes,
		ImageW:    w,
		ImageH:    h,
		Label:     label,
		CreatedAt: time.Now(),
	}
}

// ExpandUserPath expands a leading "~" or "~/" to the current user's home directory.
func ExpandUserPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || (runtime.GOOS == "windows" && strings.HasPrefix(trimmed, `~\`)) {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		if trimmed == "~" {
			return home
		}
		return filepath.Join(home, trimmed[2:])
	}
	return trimmed
}

func looksLikePath(raw, expanded string) bool {
	if strings.ContainsAny(raw, "\r\n") {
		return false
	}
	isPathPrefix := strings.HasPrefix(raw, "~/") || raw == "~" ||
		strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "./") || strings.HasPrefix(raw, "../")
	if runtime.GOOS == "windows" {
		if len(raw) >= 3 && ((raw[0] >= 'A' && raw[0] <= 'Z') || (raw[0] >= 'a' && raw[0] <= 'z')) && raw[1] == ':' && (raw[2] == '\\' || raw[2] == '/') {
			isPathPrefix = true
		}
		if strings.HasPrefix(raw, `\\`) || strings.HasPrefix(raw, `~\`) {
			isPathPrefix = true
		}
	}
	if !isPathPrefix {
		return false
	}
	if _, err := os.Stat(expanded); err == nil {
		return true
	}
	parent := filepath.Dir(expanded)
	if parent != "" && parent != "." {
		if st, err := os.Stat(parent); err == nil && st.IsDir() {
			return true
		}
	}
	return false
}

func looksLikeURL(s string) bool {
	if strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "mailto:") {
		u, err := url.Parse(s)
		return err == nil && (u.Host != "" || u.Scheme == "mailto")
	}
	if !reDomainURL.MatchString(s) {
		return false
	}
	// Avoid classifying common filenames like "config.json" or "main.go" as web URLs.
	host := s
	if idx := strings.IndexByte(host, '/'); idx >= 0 {
		host = host[:idx]
	}
	tld := host[strings.LastIndexByte(host, '.')+1:]
	commonTLDs := map[string]bool{
		"com": true, "org": true, "net": true, "io": true, "dev": true, "run": true,
		"app": true, "ai": true, "cn": true, "edu": true, "gov": true, "me": true, "co": true,
		"gg": true, "sh": true, "rs": true, "to": true, "tv": true, "xyz": true, "tech": true,
		"cloud": true, "uk": true, "de": true, "jp": true, "sg": true, "hk": true, "tw": true,
		"cc": true, "info": true, "biz": true, "site": true, "so": true,
	}
	return commonTLDs[strings.ToLower(tld)]
}

func looksLikeJWT(s string) bool {
	if strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 || len(parts[0]) < 8 || len(parts[1]) < 8 {
		return false
	}
	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return false
	}
	var hdr map[string]any
	if json.Unmarshal(hdrBytes, &hdr) != nil {
		return false
	}
	_, hasAlg := hdr["alg"]
	_, hasTyp := hdr["typ"]
	return hasAlg || hasTyp
}

func looksLikeTimestamp(s string) bool {
	if reEpoch.MatchString(s) {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return false
		}
		switch len(s) {
		case 13:
			v /= 1_000
		case 16:
			v /= 1_000_000
		case 19:
			v /= 1_000_000_000
		}
		// Valid Unix seconds roughly between 1971-01-01 and 2150-01-01.
		return v >= 31536000 && v <= 5680281600
	}
	if len(s) >= 19 && len(s) <= 35 && (s[4] == '-') {
		if _, err := time.Parse(time.RFC3339, s); err == nil {
			return true
		}
		if _, err := time.Parse("2006-01-02 15:04:05", s); err == nil {
			return true
		}
	}
	return false
}

func looksLikeBase64(s string) bool {
	compact := strings.NewReplacer("\r", "", "\n", "").Replace(s)
	if len(compact) < 12 || strings.ContainsAny(compact, " \t") {
		return false
	}
	// Require either '=', '+', '/', '_', '-' or mixed case+digits so ordinary English words never match.
	hasUpper, hasLower, hasDigit, hasPadOrSym := false, false, false, false
	for i := 0; i < len(compact); i++ {
		c := compact[i]
		switch {
		case c >= 'A' && c <= 'Z':
			hasUpper = true
		case c >= 'a' && c <= 'z':
			hasLower = true
		case c >= '0' && c <= '9':
			hasDigit = true
		case c == '+' || c == '/' || c == '=' || c == '-' || c == '_':
			hasPadOrSym = true
		default:
			return false
		}
	}
	if !hasPadOrSym && !(hasUpper && hasLower && hasDigit) {
		return false
	}
	var decoded []byte
	var err error
	if len(compact)%4 == 0 {
		decoded, err = base64.StdEncoding.DecodeString(compact)
	}
	if err != nil || len(decoded) == 0 {
		decoded, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(compact, "="))
	}
	if err != nil || len(decoded) == 0 {
		decoded, err = base64.RawURLEncoding.DecodeString(strings.TrimRight(compact, "="))
	}
	if err != nil || len(decoded) < 4 || !utf8.Valid(decoded) {
		return false
	}
	printable := 0
	total := 0
	for _, r := range string(decoded) {
		total++
		if r == '\n' || r == '\r' || r == '\t' || (r >= 0x20 && r != 0x7f) {
			printable++
		}
	}
	return total > 0 && printable*10 >= total*9
}

func looksLikeMathHint(s string) bool {
	if strings.ContainsAny(s, "\r\n") || len(s) > 160 {
		return false
	}
	if strings.HasPrefix(s, "=") && len(strings.TrimSpace(s[1:])) > 0 {
		return true
	}
	// Avoid classifying plain numbers or timestamps without operators unless hex/bin/unit conversion.
	if reEpoch.MatchString(s) {
		return false
	}
	if !reMathHint.MatchString(s) {
		return false
	}
	if strings.HasPrefix(strings.ToLower(s), "0x") || strings.HasPrefix(strings.ToLower(s), "0b") || strings.HasPrefix(strings.ToLower(s), "0o") {
		return true
	}
	if strings.Contains(strings.ToLower(s), " to ") || strings.Contains(strings.ToLower(s), " in ") {
		return true
	}
	return strings.ContainsAny(s, "+-*/%^()&|<>~")
}

func formatTextLabel(kind PayloadKind, trimmed string) string {
	short := trimmed
	if idx := strings.IndexAny(short, "\r\n"); idx >= 0 {
		short = short[:idx]
	}
	runes := []rune(short)
	if len(runes) > 22 {
		short = string(runes[:22]) + "…"
	}
	switch kind {
	case PayloadJSON:
		return fmt.Sprintf("JSON · %d B", len(trimmed))
	case PayloadJWT:
		return "JWT Token"
	case PayloadTimestamp:
		return "Timestamp · " + short
	case PayloadColor:
		return "Color · " + short
	case PayloadBase64:
		return "Base64 · " + short
	case PayloadUUID:
		return "UUID"
	case PayloadURL:
		return "URL · " + short
	case PayloadPath:
		return "Path · " + short
	case PayloadMath:
		return "Expr · " + short
	default:
		return fmt.Sprintf("Text · %d chars", utf8.RuneCountInString(trimmed))
	}
}
