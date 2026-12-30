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
	"sync"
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
	reFuncColor = regexp.MustCompile(`(?i)^(rgb|rgba|hsl|hsla|oklch)\(\s*[\d.%\s,/deg]+\)$`)

	commonTLDs = map[string]bool{
		"com": true, "org": true, "net": true, "io": true, "dev": true, "run": true,
		"app": true, "ai": true, "cn": true, "edu": true, "gov": true, "me": true, "co": true,
		"gg": true, "sh": true, "rs": true, "to": true, "tv": true, "xyz": true, "tech": true,
		"cloud": true, "uk": true, "de": true, "jp": true, "sg": true, "hk": true, "tw": true,
		"cc": true, "info": true, "biz": true, "site": true, "so": true,
	}

	cachedHomeDir = sync.OnceValues(os.UserHomeDir)
)

func isHexByte(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func isHexColorFast(s string) bool {
	n := len(s)
	if n != 4 && n != 5 && n != 7 && n != 9 {
		return false
	}
	if s[0] != '#' {
		return false
	}
	for i := 1; i < n; i++ {
		if !isHexByte(s[i]) {
			return false
		}
	}
	return true
}

func isFuncColorFast(s string) bool {
	n := len(s)
	if n < 8 || s[n-1] != ')' {
		return false
	}
	c0 := s[0] | 0x20
	if c0 != 'r' && c0 != 'h' && c0 != 'o' {
		return false
	}
	return reFuncColor.MatchString(s)
}

func isUUIDFast(s string) bool {
	if len(s) != 36 {
		return false
	}
	if s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return false
	}
	ver := s[14]
	if ver < '1' || ver > '8' {
		return false
	}
	varCh := s[19] | 0x20
	if varCh != '8' && varCh != '9' && varCh != 'a' && varCh != 'b' {
		return false
	}
	for i := 0; i < 36; i++ {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			continue
		}
		if !isHexByte(s[i]) {
			return false
		}
	}
	return true
}

func isEpochDigitsFast(s string) bool {
	n := len(s)
	if n != 10 && n != 13 && n != 16 && n != 19 {
		return false
	}
	for i := 0; i < n; i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// InspectText classifies raw text into a multi-tagged semantic Payload with zero regex
// overhead on ordinary search queries.
func InspectText(raw string) Payload {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Payload{}
	}
	tags := make([]PayloadKind, 1, 2)
	tags[0] = PayloadText
	p := Payload{
		Primary:   PayloadText,
		Tags:      tags,
		Text:      raw,
		CreatedAt: time.Now(),
	}

	addPrimary := func(k PayloadKind) {
		if !slices.Contains(p.Tags, k) {
			p.Tags = append(p.Tags, k)
		}
		if p.Primary == PayloadText {
			p.Primary = k
		}
	}

	first := trimmed[0]
	last := trimmed[len(trimmed)-1]

	// 1. JSON check
	if (first == '{' && last == '}') || (first == '[' && last == ']') {
		if json.Valid([]byte(trimmed)) {
			addPrimary(PayloadJSON)
		}
	}

	// 2. JWT check (header.payload.signature)
	if looksLikeJWT(trimmed) {
		addPrimary(PayloadJWT)
	}

	// 3. Color check
	if isHexColorFast(trimmed) || isFuncColorFast(trimmed) {
		addPrimary(PayloadColor)
	}

	// 4. UUID check
	if isUUIDFast(trimmed) {
		addPrimary(PayloadUUID)
	}

	// 5. Unix Timestamp or RFC3339 check
	if looksLikeTimestamp(trimmed) {
		addPrimary(PayloadTimestamp)
	}

	// 6. Filesystem path check (fast prefix guard before ExpandUserPath/stat)
	if hasPossiblePathPrefix(trimmed) {
		if expanded := ExpandUserPath(trimmed); expanded != "" && looksLikePath(trimmed, expanded) {
			addPrimary(PayloadPath)
		}
	}

	// 7. URL check
	if looksLikeURL(trimmed) {
		addPrimary(PayloadURL)
	}

	// 8. Base64 check (only single-line or clean multi-line base64 of length >= 12)
	if p.Primary == PayloadText && len(trimmed) >= 12 && looksLikeBase64(trimmed) {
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

	// Keep Primary as Tags[0] when a non-text tag was promoted.
	if p.Primary != PayloadText && p.Tags[0] == PayloadText && len(p.Tags) == 2 {
		p.Tags[0], p.Tags[1] = p.Tags[1], p.Tags[0]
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

func hasPossiblePathPrefix(s string) bool {
	if len(s) == 0 {
		return false
	}
	c0 := s[0]
	if c0 == '~' || c0 == '/' || c0 == '.' {
		return true
	}
	if runtime.GOOS == "windows" {
		if c0 == '\\' {
			return true
		}
		if len(s) >= 3 && ((c0 >= 'A' && c0 <= 'Z') || (c0 >= 'a' && c0 <= 'z')) && s[1] == ':' && (s[2] == '\\' || s[2] == '/') {
			return true
		}
	}
	return false
}

// ExpandUserPath expands a leading "~" or "~/" to the current user's home directory.
func ExpandUserPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || (runtime.GOOS == "windows" && strings.HasPrefix(trimmed, `~\`)) {
		home, err := cachedHomeDir()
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

func isDomainHostFast(host string) bool {
	if len(host) < 4 || host[0] == '.' || host[len(host)-1] == '.' {
		return false
	}
	dots := 0
	segLen := 0
	for i := 0; i < len(host); i++ {
		c := host[i]
		if c == '.' {
			if segLen == 0 {
				return false
			}
			dots++
			segLen = 0
			continue
		}
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' {
			segLen++
			continue
		}
		return false
	}
	return dots >= 1 && segLen > 0
}

func looksLikeURL(s string) bool {
	if len(s) < 4 {
		return false
	}
	hasColon := false
	hasDot := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			return false
		}
		if c == ':' {
			hasColon = true
		} else if c == '.' {
			hasDot = true
		}
	}
	if !hasDot && !hasColon {
		return false
	}
	if hasColon && (hasPrefixFold(s, "http://") || hasPrefixFold(s, "https://") || hasPrefixFold(s, "mailto:")) {
		u, err := url.Parse(s)
		return err == nil && (u.Host != "" || strings.EqualFold(u.Scheme, "mailto"))
	}
	if !hasDot {
		return false
	}
	host := s
	if idx := strings.IndexByte(host, '/'); idx >= 0 {
		host = host[:idx]
	}
	if !isDomainHostFast(host) {
		return false
	}
	lastDot := strings.LastIndexByte(host, '.')
	if lastDot < 0 || lastDot+1 >= len(host) {
		return false
	}
	tld := host[lastDot+1:]
	for i := 0; i < len(tld); i++ {
		if tld[i] >= 'A' && tld[i] <= 'Z' {
			return commonTLDs[strings.ToLower(tld)]
		}
	}
	return commonTLDs[tld]
}

func hasPrefixFold(s, lowerPrefix string) bool {
	if len(s) < len(lowerPrefix) {
		return false
	}
	for i := 0; i < len(lowerPrefix); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != lowerPrefix[i] {
			return false
		}
	}
	return true
}

func looksLikeJWT(s string) bool {
	if len(s) < 18 || s[0] != 'e' {
		return false
	}
	dot1 := strings.IndexByte(s, '.')
	if dot1 < 8 || dot1+1 >= len(s) {
		return false
	}
	rest := s[dot1+1:]
	dot2Rel := strings.IndexByte(rest, '.')
	if dot2Rel < 8 {
		return false
	}
	if strings.IndexByte(rest[dot2Rel+1:], '.') >= 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			return false
		}
	}
	hdrPart := s[:dot1]
	var hdrBuf [256]byte
	var hdrBytes []byte
	if base64.RawURLEncoding.DecodedLen(len(hdrPart)) <= len(hdrBuf) {
		n, err := base64.RawURLEncoding.Decode(hdrBuf[:], []byte(hdrPart))
		if err != nil {
			return false
		}
		hdrBytes = hdrBuf[:n]
	} else {
		var err error
		hdrBytes, err = base64.RawURLEncoding.DecodeString(hdrPart)
		if err != nil {
			return false
		}
	}
	if !json.Valid(hdrBytes) {
		return false
	}
	return bytes.Contains(hdrBytes, []byte(`"alg"`)) || bytes.Contains(hdrBytes, []byte(`"typ"`))
}

func looksLikeTimestamp(s string) bool {
	if isEpochDigitsFast(s) {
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
		return v >= 31536000 && v <= 5680281600
	}
	if len(s) >= 19 && len(s) <= 35 && s[4] == '-' {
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
	hasUpper, hasLower, hasDigit, hasPadOrSym, hasNewline := false, false, false, false, false
	cleanLen := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\r' || c == '\n':
			hasNewline = true
			continue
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
		cleanLen++
	}
	if cleanLen < 12 {
		return false
	}
	if !hasPadOrSym && !(hasUpper && hasLower && hasDigit) {
		return false
	}

	compact := s
	if hasNewline {
		buf := make([]byte, 0, cleanLen)
		for i := 0; i < len(s); i++ {
			if s[i] != '\r' && s[i] != '\n' {
				buf = append(buf, s[i])
			}
		}
		compact = string(buf)
	}

	var stackDecoded [192]byte
	decodeInto := func(enc *base64.Encoding, src string) ([]byte, error) {
		maxLen := enc.DecodedLen(len(src))
		if maxLen <= len(stackDecoded) {
			n, err := enc.Decode(stackDecoded[:], []byte(src))
			if err != nil {
				return nil, err
			}
			return stackDecoded[:n], nil
		}
		return enc.DecodeString(src)
	}

	var decoded []byte
	var err error
	if len(compact)%4 == 0 {
		decoded, err = decodeInto(base64.StdEncoding, compact)
	}
	if err != nil || len(decoded) == 0 {
		trimmedEq := strings.TrimRight(compact, "=")
		decoded, err = decodeInto(base64.RawStdEncoding, trimmedEq)
		if err != nil || len(decoded) == 0 {
			decoded, err = decodeInto(base64.RawURLEncoding, trimmedEq)
		}
	}
	if err != nil || len(decoded) < 4 || !utf8.Valid(decoded) {
		return false
	}
	printable := 0
	total := 0
	for i := 0; i < len(decoded); {
		r, w := utf8.DecodeRune(decoded[i:])
		i += w
		total++
		if r == '\n' || r == '\r' || r == '\t' || (r >= 0x20 && r != 0x7f) {
			printable++
		}
	}
	return total > 0 && printable*10 >= total*9
}

var mathFuncNamesLower = [...]string{
	"log10", "hypot", "floor", "round",
	"sqrt", "cbrt", "log2", "ceil",
	"sin", "cos", "tan", "deg", "rad", "exp", "log", "abs", "pow", "min", "max",
	"ln",
}

func isMathLeadSymbolOrDigit(c byte) bool {
	switch c {
	case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9',
		'+', '-', '*', '/', '%', '^', '(', ')', '.', ',',
		' ', '\t', '&', '|', '<', '>', '~':
		return true
	default:
		return false
	}
}

func startsWithMathFuncCall(s string) bool {
	c0 := s[0] | 0x20
	if c0 < 'a' || c0 > 'z' {
		return false
	}
	for _, fn := range mathFuncNamesLower {
		if len(s) > len(fn) && hasPrefixFold(s, fn) {
			i := len(fn)
			for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
				i++
			}
			if i < len(s) && s[i] == '(' {
				return true
			}
		}
	}
	return false
}

func looksLikeMathHint(s string) bool {
	if len(s) == 0 || len(s) > 160 {
		return false
	}
	if s[0] == '=' {
		return len(strings.TrimSpace(s[1:])) > 0 && !strings.ContainsAny(s, "\r\n")
	}
	if !isMathLeadSymbolOrDigit(s[0]) && !startsWithMathFuncCall(s) {
		return false
	}
	hasDigitOrOp := false
	hasMathOp := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\r' || c == '\n' {
			return false
		}
		if c >= '0' && c <= '9' {
			hasDigitOrOp = true
		} else {
			switch c {
			case '+', '-', '*', '/', '%', '^', '(', ')', '&', '|', '<', '>', '~':
				hasDigitOrOp = true
				hasMathOp = true
			}
		}
	}
	if !hasDigitOrOp || isEpochDigitsFast(s) {
		return false
	}
	if hasPrefixFold(s, "0x") || hasPrefixFold(s, "0b") || hasPrefixFold(s, "0o") {
		return true
	}
	if hasMathOp {
		return true
	}
	return containsFoldASCII(s, " to ") || containsFoldASCII(s, " in ")
}

func containsFoldASCII(s, lowerNeedle string) bool {
	nLen := len(lowerNeedle)
	if len(s) < nLen {
		return false
	}
	limit := len(s) - nLen
	for i := 0; i <= limit; i++ {
		matched := true
		for j := 0; j < nLen; j++ {
			c := s[i+j]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != lowerNeedle[j] {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func truncateUTF8Runes(s string, maxRunes int) string {
	if len(s) <= maxRunes {
		return s
	}
	count := 0
	for idx := range s {
		if count == maxRunes {
			return s[:idx] + "…"
		}
		count++
	}
	return s
}

func formatTextLabel(kind PayloadKind, trimmed string) string {
	if kind == PayloadUUID {
		return "UUID"
	}
	if kind == PayloadJWT {
		return "JWT Token"
	}
	if kind == PayloadJSON {
		return "JSON · " + strconv.Itoa(len(trimmed)) + " B"
	}
	if kind == PayloadText || kind == PayloadEmpty {
		return "Text · " + strconv.Itoa(utf8.RuneCountInString(trimmed)) + " chars"
	}

	short := trimmed
	if idx := strings.IndexAny(short, "\r\n"); idx >= 0 {
		short = short[:idx]
	}
	short = truncateUTF8Runes(short, 22)

	switch kind {
	case PayloadTimestamp:
		return "Timestamp · " + short
	case PayloadColor:
		return "Color · " + short
	case PayloadBase64:
		return "Base64 · " + short
	case PayloadURL:
		return "URL · " + short
	case PayloadPath:
		return "Path · " + short
	case PayloadMath:
		return "Expr · " + short
	default:
		return "Text · " + strconv.Itoa(utf8.RuneCountInString(trimmed)) + " chars"
	}
}
