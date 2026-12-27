package search

import (
	_ "embed"
	"strings"
	"sync"
	"unicode"
)

//go:embed pinyin.bin
var pinyinData string

var loadPinyinTable = sync.OnceValues(func() ([]string, string) {
	syllables, table, _ := strings.Cut(pinyinData, "\n")
	return strings.Fields(syllables), table
})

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

// MandarinReadings returns one or more toneless Mandarin Pinyin readings for r,
// or nil if r is not a CJK ideograph in the embedded table.
func MandarinReadings(r rune) []string {
	if alt, ok := polyphones[r]; ok {
		return alt
	}
	primary := MandarinPrimary(r)
	if primary == "" {
		return nil
	}
	return []string{primary}
}

// MandarinPrimary returns the primary toneless Mandarin reading for r in O(1).
func MandarinPrimary(r rune) string {
	if r < 0x4E00 || r > 0x9FFF {
		return ""
	}
	syllables, table := loadPinyinTable()
	idx := int(r-0x4E00) * 2
	if idx+1 >= len(table) {
		return ""
	}
	if n := int(table[idx])<<8 | int(table[idx+1]); n > 0 && n <= len(syllables) {
		return syllables[n-1]
	}
	return ""
}

// PinyinForms holds precomputed normalized forms of a searchable string so
// matching runs without allocations on every keystroke.
type PinyinForms struct {
	Original    string
	Lower       string
	Words       []string
	Acronym     string   // Initials of ASCII words + primary Mandarin initials
	FullPinyins []string // Up to maxVariants full Pinyin concatenations (handles polyphones)
	Initials    []string // Up to maxVariants initial-letter sequences
	Syllables   []string // Primary syllable/word tokens in order
}

const maxPolyphoneVariants = 8

// AnalyzeText precomputes lowercase, word-boundary, camelCase acronym, full
// Pinyin, and Pinyin initial representations for text.
func AnalyzeText(text string) PinyinForms {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return PinyinForms{}
	}
	f := PinyinForms{
		Original: trimmed,
		Lower:    strings.ToLower(trimmed),
	}

	type tokenAlt struct {
		fulls    []string
		initials []string
		primary  string
	}

	var seq []tokenAlt
	runes := []rune(trimmed)
	i := 0
	for i < len(runes) {
		r := runes[i]
		if readings := MandarinReadings(r); len(readings) > 0 {
			var inits []string
			for _, rd := range readings {
				if rd != "" {
					ch := rd[:1]
					if !containsStr(inits, ch) {
						inits = append(inits, ch)
					}
				}
			}
			seq = append(seq, tokenAlt{
				fulls:    readings,
				initials: inits,
				primary:  readings[0],
			})
			f.Words = append(f.Words, readings[0])
			f.Syllables = append(f.Syllables, readings[0])
			i++
			continue
		}

		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			start := i
			i++
			for i < len(runes) {
				curr := runes[i]
				prev := runes[i-1]
				if MandarinPrimary(curr) != "" || !(unicode.IsLetter(curr) || unicode.IsDigit(curr)) {
					break
				}
				// Split camelCase ("VisualStudio" -> "Visual", "Studio") and
				// acronym-to-word transitions ("JSONViewer" -> "JSON", "Viewer").
				if unicode.IsUpper(curr) && unicode.IsLower(prev) {
					break
				}
				if unicode.IsUpper(curr) && unicode.IsUpper(prev) && i+1 < len(runes) && unicode.IsLower(runes[i+1]) && MandarinPrimary(runes[i+1]) == "" {
					break
				}
				i++
			}
			word := strings.ToLower(string(runes[start:i]))
			if word != "" {
				initCh := string([]rune(word)[0])
				seq = append(seq, tokenAlt{
					fulls:    []string{word},
					initials: []string{initCh},
					primary:  word,
				})
				f.Words = append(f.Words, word)
				f.Syllables = append(f.Syllables, word)
			}
			continue
		}
		i++
	}

	if len(seq) == 0 {
		return f
	}

	fullVariants := []string{""}
	initVariants := []string{""}
	var acronymBuilder strings.Builder

	for _, tok := range seq {
		if len(tok.initials) > 0 {
			acronymBuilder.WriteString(tok.initials[0])
		}
		fullVariants = expandVariants(fullVariants, tok.fulls, maxPolyphoneVariants)
		initVariants = expandVariants(initVariants, tok.initials, maxPolyphoneVariants)
	}

	f.Acronym = acronymBuilder.String()
	f.FullPinyins = dedupNonEmpty(fullVariants)
	f.Initials = dedupNonEmpty(initVariants)
	return f
}

func expandVariants(prefixes, suffixes []string, capLimit int) []string {
	if len(suffixes) == 0 {
		return prefixes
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
	var out []string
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
