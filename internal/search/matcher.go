package search

import (
	"strings"
	"unicode/utf8"
)

// Target holds pre-indexed searchable fields for an application, built-in
// feature, clipboard item, or file entry.
type Target struct {
	ID           string
	Title        PinyinForms
	Aliases      []PinyinForms
	Subtitle     string
	SubtitleMask uint64
	CharMask     uint64
	BasePrio     int
}

// NewTarget builds a pre-analyzed Target from title, aliases/keywords, and subtitle.
func NewTarget(id, title, subtitle string, aliases []string, basePrio int) Target {
	subTrim := strings.TrimSpace(subtitle)
	t := Target{
		ID:       id,
		Title:    AnalyzeText(title),
		Subtitle: toLowerFast(subTrim),
		BasePrio: basePrio,
	}
	m := t.Title.CharMask
	if t.Subtitle != "" {
		t.SubtitleMask = ComputeCharMask(t.Subtitle)
		m |= t.SubtitleMask
	}
	if len(aliases) > 0 {
		t.Aliases = make([]PinyinForms, 0, len(aliases))
		for _, a := range aliases {
			if trimmed := strings.TrimSpace(a); trimmed != "" {
				af := AnalyzeText(trimmed)
				m |= af.CharMask
				t.Aliases = append(t.Aliases, af)
			}
		}
	}
	t.CharMask = m
	return t
}

// QueryTerm holds precomputed normalized metadata for a single query token.
type QueryTerm struct {
	Text     string
	CharMask uint64
	RuneLen  int
	IsASCII  bool
}

// PreparedQuery holds pre-tokenized lowercase search terms without self-referential
// pointers so both single-call Score and multi-target ScorePrepared stay 100% stack-allocated.
type PreparedQuery struct {
	RawLower  string
	TermCount int
	Inline    [4]QueryTerm
	Extra     []QueryTerm
}

func (pq *PreparedQuery) termAt(i int) QueryTerm {
	if i < len(pq.Inline) {
		return pq.Inline[i]
	}
	return pq.Extra[i-len(pq.Inline)]
}

func toLowerFast(s string) string {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= utf8.RuneSelf {
			return strings.ToLower(s)
		}
		if c >= 'A' && c <= 'Z' {
			return toLowerOrUnicode(s, i)
		}
	}
	return s
}

func toLowerOrUnicode(s string, firstUpper int) string {
	for j := firstUpper; j < len(s); j++ {
		if s[j] >= utf8.RuneSelf {
			return strings.ToLower(s)
		}
	}
	b := make([]byte, len(s))
	copy(b, s[:firstUpper])
	for j := firstUpper; j < len(s); j++ {
		c := s[j]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		b[j] = c
	}
	return string(b)
}

// PrepareQuery normalizes and tokenizes query once for reuse across hundreds of Targets.
func PrepareQuery(query string) PreparedQuery {
	var pq PreparedQuery
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return pq
	}
	q := toLowerFast(trimmed)
	pq.RawLower = q

	// Fast single-pass whitespace tokenizer using inline stack storage for <= 4 terms.
	n := len(q)
	i := 0
	for i < n {
		for i < n {
			c := q[i]
			if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
				i++
				continue
			}
			if c >= utf8.RuneSelf {
				r, w := utf8.DecodeRuneInString(q[i:])
				if isUnicodeSpace(r) {
					i += w
					continue
				}
			}
			break
		}
		if i >= n {
			break
		}
		start := i
		ascii := true
		runeLen := 0
		for i < n {
			c := q[i]
			if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
				break
			}
			if c < utf8.RuneSelf {
				i++
				runeLen++
			} else {
				r, w := utf8.DecodeRuneInString(q[i:])
				if isUnicodeSpace(r) {
					break
				}
				ascii = false
				i += w
				runeLen++
			}
		}
		if i > start {
			txt := q[start:i]
			qt := QueryTerm{
				Text:     txt,
				CharMask: ComputeCharMask(txt),
				RuneLen:  runeLen,
				IsASCII:  ascii,
			}
			if pq.TermCount < len(pq.Inline) {
				pq.Inline[pq.TermCount] = qt
			} else {
				pq.Extra = append(pq.Extra, qt)
			}
			pq.TermCount++
		}
	}
	return pq
}

func isUnicodeSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x85, 0xA0, 0x3000:
		return true
	}
	return false
}

// Score computes a match score for query against target.
// It returns (score, true) when matched, or (0, false) otherwise.
// Space-separated terms in query are treated with AND semantics.
func Score(target Target, query string) (int, bool) {
	pq := PrepareQuery(query)
	return ScorePrepared(&target, &pq)
}

// ScorePrepared evaluates a pre-parsed PreparedQuery against target with zero allocations.
func ScorePrepared(target *Target, pq *PreparedQuery) (int, bool) {
	if pq.RawLower == "" || pq.TermCount == 0 {
		return 100 + target.BasePrio, true
	}

	if pq.TermCount == 1 {
		s, ok := scoreSingleTerm(target, pq.Inline[0])
		if !ok {
			return 0, false
		}
		return s + target.BasePrio, true
	}

	var wholeBonus int
	if target.Title.Lower == pq.RawLower {
		wholeBonus = 300
	} else if strings.HasPrefix(target.Title.Lower, pq.RawLower) {
		wholeBonus = 180
	}

	total := 0
	for i := 0; i < pq.TermCount; i++ {
		s, ok := scoreSingleTerm(target, pq.termAt(i))
		if !ok {
			return 0, false
		}
		total += s
	}
	return total/pq.TermCount + wholeBonus + target.BasePrio, true
}

func scoreSingleTerm(target *Target, term QueryTerm) (int, bool) {
	tm := term.CharMask
	if target.CharMask != 0 && (target.CharMask&tm) != tm {
		return 0, false
	}
	best := -1
	if target.Title.CharMask == 0 || (target.Title.CharMask&tm) == tm {
		if s, ok := scoreForms(&target.Title, term, 0); ok && s > best {
			best = s
			if best >= 988 {
				return best, true
			}
		}
	}
	for i := range target.Aliases {
		af := &target.Aliases[i]
		if af.CharMask != 0 && (af.CharMask&tm) != tm {
			continue
		}
		if s, ok := scoreForms(af, term, 25); ok && s > best {
			best = s
		}
	}
	if best < 0 && target.Subtitle != "" && (target.SubtitleMask == 0 || (target.SubtitleMask&tm) == tm) && strings.Contains(target.Subtitle, term.Text) {
		best = 320
	}
	if best < 0 {
		return 0, false
	}
	return best, true
}

func scoreForms(f *PinyinForms, term QueryTerm, penalty int) (int, bool) {
	if f.Lower == "" {
		return 0, false
	}
	q := term.Text
	qLen := term.RuneLen
	if qLen <= 0 {
		qLen = utf8.RuneCountInString(q)
	}
	tLen := f.RuneLen
	if tLen <= 0 {
		tLen = max(1, utf8.RuneCountInString(f.Lower))
	}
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
	if len(q) >= 3 {
		for _, full := range f.FullPinyins {
			if pos := strings.Index(full, q); pos >= 0 {
				return 580 - min(50, pos*2) - penalty, true
			}
		}
	}

	// 9. Ordered fuzzy subsequence on literal text or acronym
	fASCII := f.IsASCII || isPureASCII(f.Lower)
	if gap, ok := subsequenceGapFast(f.Lower, q, fASCII, term.IsASCII); ok {
		return max(350, 520-gap*6-penalty), true
	}
	if term.IsASCII {
		for _, initSeq := range f.Initials {
			if gap, ok := subsequenceGapASCII(initSeq, q); ok {
				return max(340, 500-gap*8-penalty), true
			}
		}
	} else {
		for _, initSeq := range f.Initials {
			if gap, ok := subsequenceGapFast(initSeq, q, isPureASCII(initSeq), false); ok {
				return max(340, 500-gap*8-penalty), true
			}
		}
	}

	return 0, false
}

// scoreSyllableBoundary checks whether q matches a contiguous run of syllables
// starting at any syllable boundary >= 1 with zero heap allocations.
func scoreSyllableBoundary(syllables []string, q string) bool {
	if len(syllables) <= 1 || len(q) < 2 {
		return false
	}
	q0 := q[0]
	for start := 1; start < len(syllables); start++ {
		first := syllables[start]
		if len(first) == 0 || first[0] != q0 {
			continue
		}
		rem := q
		matched := false
		for j := start; j < len(syllables); j++ {
			syl := syllables[j]
			if len(rem) <= len(syl) {
				if strings.HasPrefix(syl, rem) {
					matched = true
				}
				break
			}
			if !strings.HasPrefix(rem, syl) {
				break
			}
			rem = rem[len(syl):]
		}
		if matched {
			return true
		}
	}
	return false
}

func subsequenceGapASCII(text, pattern string) (int, bool) {
	pLen := len(pattern)
	if pLen == 0 {
		return 0, true
	}
	tLen := len(text)
	if pLen > tLen {
		return 0, false
	}
	// Single-character ASCII pattern check via IndexByte.
	if pLen == 1 {
		idx := strings.IndexByte(text, pattern[0])
		if idx < 0 {
			return 0, false
		}
		return idx / 2, true
	}
	first := strings.IndexByte(text, pattern[0])
	if first < 0 || tLen-first < pLen {
		return 0, false
	}
	pi := 1
	target := pattern[1]
	for ti := first + 1; ti < tLen; ti++ {
		if text[ti] == target {
			pi++
			if pi == pLen {
				gap := (ti - first + 1) - pLen
				return gap + first/2, true
			}
			target = pattern[pi]
			if tLen-ti-1 < pLen-pi {
				return 0, false
			}
		}
	}
	return 0, false
}

func subsequenceGapFast(text, pattern string, textASCII, patASCII bool) (int, bool) {
	if patASCII && textASCII {
		return subsequenceGapASCII(text, pattern)
	}
	if patASCII && !textASCII {
		// ASCII pattern characters cannot match multi-byte UTF-8 continuation bytes (>= 0x80),
		// though rune index `first` / `last` counts UTF-8 runes rather than byte offsets.
		pLen := len(pattern)
		if pLen == 0 {
			return 0, true
		}
		if pLen > len(text) {
			return 0, false
		}
		pi := 0
		first, last := -1, -1
		ti := 0
		for i := 0; i < len(text); {
			b := text[i]
			if b < utf8.RuneSelf {
				if b == pattern[pi] {
					if first < 0 {
						first = ti
					}
					last = ti
					pi++
					if pi == pLen {
						gap := (last - first + 1) - pLen
						return gap + first/2, true
					}
				}
				i++
				ti++
			} else {
				_, w := utf8.DecodeRuneInString(text[i:])
				i += w
				ti++
			}
		}
		return 0, false
	}
	if !patASCII && textASCII {
		return 0, false
	}
	return subsequenceGapUnicode(text, pattern)
}

func subsequenceGap(text, pattern string) (int, bool) {
	return subsequenceGapFast(text, pattern, isPureASCII(text), isPureASCII(pattern))
}

func subsequenceGapUnicode(text, pattern string) (int, bool) {
	if pattern == "" {
		return 0, true
	}
	var pBuf [32]rune
	var pRunes []rune
	pn := 0
	for _, r := range pattern {
		if pn < len(pBuf) {
			pBuf[pn] = r
		} else {
			if pRunes == nil {
				pRunes = make([]rune, 0, 64)
				pRunes = append(pRunes, pBuf[:]...)
			}
			pRunes = append(pRunes, r)
		}
		pn++
	}
	if pRunes == nil {
		pRunes = pBuf[:pn]
	}

	pi := 0
	first, last := -1, -1
	ti := 0
	for _, tr := range text {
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
		ti++
	}
	return 0, false
}
