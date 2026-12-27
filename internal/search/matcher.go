package search

import (
	"strings"
	"unicode/utf8"
)

// Target holds pre-indexed searchable fields for an application, built-in
// feature, clipboard item, or file entry.
type Target struct {
	ID       string
	Title    PinyinForms
	Aliases  []PinyinForms
	Subtitle string
	BasePrio int
}

// NewTarget builds a pre-analyzed Target from title, aliases/keywords, and subtitle.
func NewTarget(id, title, subtitle string, aliases []string, basePrio int) Target {
	t := Target{
		ID:       id,
		Title:    AnalyzeText(title),
		Subtitle: strings.ToLower(strings.TrimSpace(subtitle)),
		BasePrio: basePrio,
	}
	for _, a := range aliases {
		if trimmed := strings.TrimSpace(a); trimmed != "" {
			t.Aliases = append(t.Aliases, AnalyzeText(trimmed))
		}
	}
	return t
}

// Score computes a match score for query against target.
// It returns (score, true) when matched, or (0, false) otherwise.
// Space-separated terms in query are treated with AND semantics.
func Score(target Target, query string) (int, bool) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return 100 + target.BasePrio, true
	}

	terms := strings.Fields(q)
	if len(terms) == 1 {
		s, ok := scoreSingleTerm(target, terms[0])
		if !ok {
			return 0, false
		}
		return s + target.BasePrio, true
	}

	// Also check if the full query (with spaces intact) matches directly as a prefix/exact.
	var wholeBonus int
	if strings.EqualFold(target.Title.Lower, q) {
		wholeBonus = 300
	} else if strings.HasPrefix(target.Title.Lower, q) {
		wholeBonus = 180
	}

	total := 0
	for _, term := range terms {
		s, ok := scoreSingleTerm(target, term)
		if !ok {
			return 0, false
		}
		total += s
	}
	return total/len(terms) + wholeBonus + target.BasePrio, true
}

func scoreSingleTerm(target Target, term string) (int, bool) {
	best := -1
	if s, ok := scoreForms(target.Title, term, 0); ok && s > best {
		best = s
	}
	for _, alias := range target.Aliases {
		// Alias matches receive a slight offset (-25) below primary title exact matches,
		// except exact alias matches which remain very high priority.
		if s, ok := scoreForms(alias, term, 25); ok && s > best {
			best = s
		}
	}
	if best < 0 && target.Subtitle != "" && strings.Contains(target.Subtitle, term) {
		best = 320
	}
	if best < 0 {
		return 0, false
	}
	return best, true
}

func scoreForms(f PinyinForms, q string, penalty int) (int, bool) {
	if f.Lower == "" {
		return 0, false
	}
	qLen := utf8.RuneCountInString(q)
	tLen := max(1, utf8.RuneCountInString(f.Lower))
	lenPenalty := min(60, max(0, tLen-qLen)*2)

	// 1. Exact literal match
	if f.Lower == q {
		return 1000 - penalty/2, true
	}

	// 2. Prefix literal match
	if strings.HasPrefix(f.Lower, q) {
		return 900 - lenPenalty - penalty, true
	}

	// 3. Exact acronym / Pinyin initials match (e.g. "wx" -> WeChat CJK, "vsc" -> Visual Studio Code)
	for _, initSeq := range f.Initials {
		if initSeq == q {
			return 875 - penalty, true
		}
	}

	// 4. Exact full Pinyin match (e.g. "weixin" -> WeChat CJK)
	for _, full := range f.FullPinyins {
		if full == q {
			return 865 - penalty, true
		}
	}

	// 5. Prefix of acronym / Pinyin initials
	for _, initSeq := range f.Initials {
		if strings.HasPrefix(initSeq, q) {
			diff := min(40, (len(initSeq)-len(q))*4)
			return 820 - diff - penalty, true
		}
	}

	// 6. Prefix of full Pinyin or syllable boundary match
	for _, full := range f.FullPinyins {
		if strings.HasPrefix(full, q) {
			diff := min(50, (len(full)-len(q))*2)
			return 790 - diff - penalty, true
		}
	}
	if scoreSyllableBoundary(f.Syllables, q) {
		return 760 - lenPenalty - penalty, true
	}

	// 7. Word-boundary prefix on tokenized words
	for idx, w := range f.Words {
		if w == q {
			return 750 - min(30, idx*5) - penalty, true
		}
		if strings.HasPrefix(w, q) {
			return 720 - min(30, idx*5) - penalty, true
		}
	}

	// 8. Contiguous substring in literal or Pinyin initials
	if pos := strings.Index(f.Lower, q); pos >= 0 {
		return 640 - min(50, pos*3) - penalty, true
	}
	for _, initSeq := range f.Initials {
		if pos := strings.Index(initSeq, q); pos >= 0 {
			return 620 - min(40, pos*4) - penalty, true
		}
	}
	for _, full := range f.FullPinyins {
		if len(q) >= 3 {
			if pos := strings.Index(full, q); pos >= 0 {
				return 580 - min(50, pos*2) - penalty, true
			}
		}
	}

	// 9. Ordered fuzzy subsequence on literal text or acronym
	if gap, ok := subsequenceGap(f.Lower, q); ok {
		return max(350, 520-gap*6-penalty), true
	}
	for _, initSeq := range f.Initials {
		if gap, ok := subsequenceGap(initSeq, q); ok {
			return max(340, 500-gap*8-penalty), true
		}
	}

	return 0, false
}

// scoreSyllableBoundary checks whether q matches a contiguous run of syllables
// starting at any syllable boundary (e.g. "yunyin" in ["wang", "yi", "yun", "yin", "le"]).
func scoreSyllableBoundary(syllables []string, q string) bool {
	if len(syllables) <= 1 || len(q) < 2 {
		return false
	}
	for start := 1; start < len(syllables); start++ {
		var b strings.Builder
		for j := start; j < len(syllables) && b.Len() < len(q); j++ {
			b.WriteString(syllables[j])
		}
		if strings.HasPrefix(b.String(), q) {
			return true
		}
	}
	return false
}

// subsequenceGap verifies all runes of pattern appear in order within text,
// returning the total number of skipped runes between the first and last match.
func subsequenceGap(text, pattern string) (int, bool) {
	pRunes := []rune(pattern)
	if len(pRunes) == 0 {
		return 0, true
	}
	tRunes := []rune(text)
	if len(pRunes) > len(tRunes) {
		return 0, false
	}
	pi := 0
	first, last := -1, -1
	for ti, tr := range tRunes {
		if tr == pRunes[pi] {
			if first < 0 {
				first = ti
			}
			last = ti
			pi++
			if pi == len(pRunes) {
				gap := (last - first + 1) - len(pRunes)
				return gap + first/2, true
			}
		}
	}
	return 0, false
}
