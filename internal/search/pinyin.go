package search

import (
	_ "embed"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

//go:embed pinyin.bin
var pinyinData string

type pinyinTableData struct {
	syllables     []string
	primarySlices [][]string
	table         string
}

var loadPinyinTable = sync.OnceValue(func() pinyinTableData {
	syllablesRaw, table, _ := strings.Cut(pinyinData, "\n")
	syls := strings.Fields(syllablesRaw)
	prim := make([][]string, len(syls))
	for i, s := range syls {
		buf := [1]string{s}
		prim[i] = buf[:]
	}
	return pinyinTableData{
		syllables:     syls,
		primarySlices: prim,
		table:         table,
	}
})

var asciiCharStrings = [128]string{
	'0': "0", '1': "1", '2': "2", '3': "3", '4': "4", '5': "5", '6': "6", '7': "7", '8': "8", '9': "9",
	'a': "a", 'b': "b", 'c': "c", 'd': "d", 'e': "e", 'f': "f", 'g': "g", 'h': "h", 'i': "i", 'j': "j",
	'k': "k", 'l': "l", 'm': "m", 'n': "n", 'o': "o", 'p': "p", 'q': "q", 'r': "r", 's': "s", 't': "t",
	'u': "u", 'v': "v", 'w': "w", 'x': "x", 'y': "y", 'z': "z",
}

func singleByteLowerString(b byte) string {
	if b >= 'A' && b <= 'Z' {
		b += 'a' - 'A'
	}
	if int(b) < len(asciiCharStrings) && asciiCharStrings[b] != "" {
		return asciiCharStrings[b]
	}
	return string(b)
}

// polyphones lists common alternative Mandarin readings for characters that
// frequently appear in desktop application names and productivity commands.
var polyphones = map[rune][]string{
	'乐': {"le", "yue"},
	'行': {"xing", "hang"},
	'重': {"zhong", "chong"},
	'长': {"chang", "zhang"},
	'调': {"diao", "tiao"},
	'藏': {"cang", "zang"},
	'传': {"chuan", "zhuan"},
	'弹': {"dan", "tan"},
	'单': {"dan", "shan"},
	'度': {"du", "duo"},
	'奇': {"qi", "ji"},
	'率': {"lv", "shuai"},
	'便': {"bian", "pian"},
	'校': {"xiao", "jiao"},
	'省': {"sheng", "xing"},
	'朝': {"chao", "zhao"},
	'厦': {"sha", "xia"},
}

var polyphoneInitials = func() map[rune][]string {
	m := make(map[rune][]string, len(polyphones))
	for r, list := range polyphones {
		var inits []string
		for _, rd := range list {
			if rd != "" {
				ch := singleByteLowerString(rd[0])
				if !containsStr(inits, ch) {
					inits = append(inits, ch)
				}
			}
		}
		m[r] = inits
	}
	return m
}()

// MandarinReadings returns one or more toneless Mandarin Pinyin readings for r,
// or nil if r is not a CJK ideograph in the embedded table.
// Returned slices are immutable read-only table entries (zero heap allocations).
func MandarinReadings(r rune) []string {
	if r < 0x4E00 || r > 0x9FFF {
		return nil
	}
	if alt, ok := polyphones[r]; ok {
		return alt
	}
	td := loadPinyinTable()
	idx := int(r-0x4E00) * 2
	if idx+1 >= len(td.table) {
		return nil
	}
	if n := int(td.table[idx])<<8 | int(td.table[idx+1]); n > 0 && n <= len(td.primarySlices) {
		return td.primarySlices[n-1]
	}
	return nil
}

// MandarinPrimary returns the primary toneless Mandarin reading for r in O(1).
func MandarinPrimary(r rune) string {
	if r < 0x4E00 || r > 0x9FFF {
		return ""
	}
	td := loadPinyinTable()
	idx := int(r-0x4E00) * 2
	if idx+1 >= len(td.table) {
		return ""
	}
	if n := int(td.table[idx])<<8 | int(td.table[idx+1]); n > 0 && n <= len(td.syllables) {
		return td.syllables[n-1]
	}
	return ""
}

// PinyinForms holds precomputed normalized forms of a searchable string so
// matching runs without allocations on every keystroke.
// ComputeCharMask builds a 64-bit character bloom mask over a lowercase string.
// Bits 0..25 represent 'a'..'z', bits 26..35 represent '0'..'9', bit 36 represents
// other ASCII symbols, and bits 37..63 hash non-ASCII Unicode code points.
func ComputeCharMask(s string) uint64 {
	var mask uint64
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			switch {
			case c >= 'a' && c <= 'z':
				mask |= uint64(1) << (c - 'a')
			case c >= 'A' && c <= 'Z':
				mask |= uint64(1) << (c - 'A')
			case c >= '0' && c <= '9':
				mask |= uint64(1) << (26 + (c - '0'))
			default:
				mask |= uint64(1) << 36
			}
			i++
		} else {
			r, w := utf8.DecodeRuneInString(s[i:])
			mask |= uint64(1) << (37 + (uint32(r) % 27))
			i += w
		}
	}
	return mask
}

func finalizeFormsMask(f *PinyinForms) {
	m := ComputeCharMask(f.Lower)
	for _, fp := range f.FullPinyins {
		m |= ComputeCharMask(fp)
	}
	for _, ini := range f.Initials {
		m |= ComputeCharMask(ini)
	}
	f.CharMask = m
}

type PinyinForms struct {
	Original    string
	Lower       string
	CharMask    uint64
	RuneLen     int
	IsASCII     bool
	Words       []string
	Acronym     string   // Initials of ASCII words + primary Mandarin initials
	FullPinyins []string // Up to maxVariants full Pinyin concatenations (handles polyphones)
	Initials    []string // Up to maxVariants initial-letter sequences
	Syllables   []string // Primary syllable/word tokens in order
}

const maxPolyphoneVariants = 8

func isPureASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func isASCIIAlphaNum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func isASCIIUpper(b byte) bool { return b >= 'A' && b <= 'Z' }
func isASCIILower(b byte) bool { return b >= 'a' && b <= 'z' }

func toLowerASCIIIfNeeded(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			b := make([]byte, len(s))
			copy(b, s[:i])
			for j := i; j < len(s); j++ {
				c := s[j]
				if c >= 'A' && c <= 'Z' {
					c += 'a' - 'A'
				}
				b[j] = c
			}
			return string(b)
		}
	}
	return s
}

// AnalyzeText precomputes lowercase, word-boundary, camelCase acronym, full
// Pinyin, and Pinyin initial representations for text.
func AnalyzeText(text string) PinyinForms {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return PinyinForms{}
	}
	if isPureASCII(trimmed) {
		return analyzeASCII(trimmed)
	}
	return analyzeUnicode(trimmed)
}

func analyzeASCII(trimmed string) PinyinForms {
	lower := toLowerASCIIIfNeeded(trimmed)
	f := PinyinForms{
		Original: trimmed,
		Lower:    lower,
		RuneLen:  len(lower),
		IsASCII:  true,
	}

	var wordsBuf [12]string
	words := wordsBuf[:0]
	var acronymBuf [24]byte
	acronymLen := 0
	totalWordBytes := 0

	n := len(trimmed)
	i := 0
	for i < n {
		c := trimmed[i]
		if !isASCIIAlphaNum(c) {
			i++
			continue
		}
		start := i
		i++
		for i < n {
			curr := trimmed[i]
			if !isASCIIAlphaNum(curr) {
				break
			}
			prev := trimmed[i-1]
			if isASCIIUpper(curr) && isASCIILower(prev) {
				break
			}
			if isASCIIUpper(curr) && isASCIIUpper(prev) && i+1 < n && isASCIILower(trimmed[i+1]) {
				break
			}
			i++
		}
		w := lower[start:i]
		if w != "" {
			words = append(words, w)
			totalWordBytes += len(w)
			if acronymLen < len(acronymBuf) {
				acronymBuf[acronymLen] = w[0]
				acronymLen++
			}
		}
	}

	if len(words) == 0 {
		finalizeFormsMask(&f)
		return f
	}

	storedWords := make([]string, len(words))
	copy(storedWords, words)
	f.Words = storedWords
	f.Syllables = storedWords

	if acronymLen == len(words) {
		f.Acronym = string(acronymBuf[:acronymLen])
	} else {
		var ab strings.Builder
		ab.Grow(len(words))
		for _, w := range storedWords {
			ab.WriteByte(w[0])
		}
		f.Acronym = ab.String()
	}

	var fullConcat string
	if len(storedWords) == 1 {
		fullConcat = storedWords[0]
	} else {
		var fb strings.Builder
		fb.Grow(totalWordBytes)
		for _, w := range storedWords {
			fb.WriteString(w)
		}
		fullConcat = fb.String()
	}

	pair := make([]string, 2)
	pair[0] = fullConcat
	pair[1] = f.Acronym
	f.FullPinyins = pair[:1:1]
	f.Initials = pair[1:2:2]
	finalizeFormsMask(&f)
	return f
}

func analyzeUnicode(trimmed string) PinyinForms {
	lower := strings.ToLower(trimmed)
	f := PinyinForms{
		Original: trimmed,
		Lower:    lower,
		RuneLen:  utf8.RuneCountInString(lower),
		IsASCII:  isPureASCII(lower),
	}

	type tokenAlt struct {
		fulls    []string
		initials []string
	}

	var seqBuf [16]tokenAlt
	seq := seqBuf[:0]
	var wordsBuf [16]string
	words := wordsBuf[:0]
	hasPolyphone := false

	var runesBuf [48]rune
	var runes []rune
	if f.RuneLen <= len(runesBuf) {
		n := 0
		for _, r := range trimmed {
			runesBuf[n] = r
			n++
		}
		runes = runesBuf[:n]
	} else {
		runes = []rune(trimmed)
	}

	i := 0
	for i < len(runes) {
		r := runes[i]
		if readings := MandarinReadings(r); len(readings) > 0 {
			var inits []string
			if len(readings) > 1 {
				hasPolyphone = true
				inits = polyphoneInitials[r]
			} else {
				ch := singleByteLowerString(readings[0][0])
				inits = readings[:1]
				if ch != readings[0] {
					inits = singleInitialSlice(readings[0][0])
				}
			}
			seq = append(seq, tokenAlt{
				fulls:    readings,
				initials: inits,
			})
			words = append(words, readings[0])
			i++
			continue
		}

		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			start := i
			i++
			for i < len(runes) {
				curr := runes[i]
				prev := runes[i-1]
				if (curr >= 0x4E00 && curr <= 0x9FFF && MandarinPrimary(curr) != "") || !(unicode.IsLetter(curr) || unicode.IsDigit(curr)) {
					break
				}
				if unicode.IsUpper(curr) && unicode.IsLower(prev) {
					break
				}
				if unicode.IsUpper(curr) && unicode.IsUpper(prev) && i+1 < len(runes) && unicode.IsLower(runes[i+1]) && !(runes[i+1] >= 0x4E00 && runes[i+1] <= 0x9FFF && MandarinPrimary(runes[i+1]) != "") {
					break
				}
				i++
			}
			word := strings.ToLower(string(runes[start:i]))
			if word != "" {
				var initSlice []string
				if word[0] < utf8.RuneSelf {
					initSlice = singleInitialSlice(word[0])
				} else {
					firstRune, _ := utf8.DecodeRuneInString(word)
					initSlice = []string{string(firstRune)}
				}
				fullSlice := [1]string{word}
				seq = append(seq, tokenAlt{
					fulls:    fullSlice[:],
					initials: initSlice,
				})
				words = append(words, word)
			}
			continue
		}
		i++
	}

	if len(seq) == 0 {
		finalizeFormsMask(&f)
		return f
	}

	storedWords := make([]string, len(words))
	copy(storedWords, words)
	f.Words = storedWords
	f.Syllables = storedWords

	var acronymBuilder strings.Builder
	acronymBuilder.Grow(len(seq))
	for _, tok := range seq {
		if len(tok.initials) > 0 {
			acronymBuilder.WriteString(tok.initials[0])
		}
	}
	f.Acronym = acronymBuilder.String()

	if !hasPolyphone {
		totalLen := 0
		for _, tok := range seq {
			totalLen += len(tok.fulls[0])
		}
		var fb strings.Builder
		fb.Grow(totalLen)
		for _, tok := range seq {
			fb.WriteString(tok.fulls[0])
		}
		pair := make([]string, 2)
		pair[0] = fb.String()
		pair[1] = f.Acronym
		f.FullPinyins = pair[:1:1]
		f.Initials = pair[1:2:2]
		finalizeFormsMask(&f)
		return f
	}

	fullVariants := []string{""}
	initVariants := []string{""}
	for _, tok := range seq {
		fullVariants = expandVariants(fullVariants, tok.fulls, maxPolyphoneVariants)
		initVariants = expandVariants(initVariants, tok.initials, maxPolyphoneVariants)
	}
	f.FullPinyins = dedupNonEmpty(fullVariants)
	f.Initials = dedupNonEmpty(initVariants)
	finalizeFormsMask(&f)
	return f
}

var preallocatedInitialSlices = func() [128][]string {
	var arr [128][]string
	for b := 0; b < 128; b++ {
		if asciiCharStrings[b] != "" {
			cell := [1]string{asciiCharStrings[b]}
			arr[b] = cell[:]
		}
	}
	return arr
}()

func singleInitialSlice(b byte) []string {
	if b >= 'A' && b <= 'Z' {
		b += 'a' - 'A'
	}
	if int(b) < len(preallocatedInitialSlices) && preallocatedInitialSlices[b] != nil {
		return preallocatedInitialSlices[b]
	}
	return []string{string(b)}
}

func expandVariants(prefixes, suffixes []string, capLimit int) []string {
	if len(suffixes) == 0 {
		return prefixes
	}
	if len(suffixes) == 1 && len(prefixes) == 1 && prefixes[0] == "" {
		return suffixes
	}
	out := make([]string, 0, min(capLimit, len(prefixes)*len(suffixes)))
	for _, p := range prefixes {
		for _, s := range suffixes {
			out = append(out, p+s)
			if len(out) >= capLimit {
				return out
			}
		}
	}
	return out
}

func dedupNonEmpty(items []string) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		if it != "" && !containsStr(out, it) {
			out = append(out, it)
		}
	}
	return out
}

func containsStr(slice []string, target string) bool {
	for _, s := range slice {
		if s == target {
			return true
		}
	}
	return false
}
