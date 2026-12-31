package calc

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/nothing/button"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

// EvalResult holds the formatted answer and secondary representations of a calculation.
type EvalResult struct {
	ID        string
	Input     string
	Primary   string
	Secondary string
	IsInteger bool
	IntVal    int64
}

var (
	reUnitConv  = regexp.MustCompile(`(?i)^\s*=?([+-]?\d+(?:\.\d+)?)\s*([a-z°]+)\s+(?:to|in|->)\s+([a-z°]+)\s*$`)
	rePercentOf = regexp.MustCompile(`(?i)^\s*=?([+-]?\d+(?:\.\d+)?)\s*%\s+of\s+([+-]?\d+(?:\.\d+)?)\s*$`)
	reXorWord   = regexp.MustCompile(`(?i)\bxor\b`)
)

// Evaluate parses and evaluates arithmetic, scientific, programmer bitwise/base, percentage, or unit expressions.
func Evaluate(expr string) (EvalResult, bool) {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return EvalResult{}, false
	}
	c0 := trimmed[0]
	startsNumericOrEq := (c0 >= '0' && c0 <= '9') || c0 == '=' || c0 == '+' || c0 == '-'
	if startsNumericOrEq {
		if res, ok := evaluateUnitConversion(trimmed); ok {
			return res, true
		}
		if strings.IndexByte(trimmed, '%') >= 0 {
			if m := rePercentOf.FindStringSubmatch(trimmed); len(m) == 3 {
				pct, e1 := strconv.ParseFloat(m[1], 64)
				base, e2 := strconv.ParseFloat(m[2], 64)
				if e1 == nil && e2 == nil {
					val := (pct / 100.0) * base
					pStr := formatFloat(val)
					return EvalResult{
						ID:        trimmed + "=" + pStr,
						Input:     trimmed,
						Primary:   pStr,
						Secondary: fmt.Sprintf("%s%% × %s = %s", m[1], m[2], pStr),
					}, true
				}
			}
		}
	}

	forced := strings.HasPrefix(trimmed, "=")
	clean := strings.TrimSpace(strings.TrimPrefix(trimmed, "="))
	if clean == "" {
		return EvalResult{}, false
	}

	isBaseLiteral := hasBasePrefix(clean)
	if !forced && !isBaseLiteral && !hasMathOperatorOrCall(clean) {
		return EvalResult{}, false
	}

	// Normalize inline "xor" keyword to bitwise xor operator
	normalized := normalizeBitwiseKeywords(clean)

	p := &exprParser{src: normalized}
	val, usedHexOrBitwise, err := p.parse()
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
		return EvalResult{}, false
	}

	primary := formatFloat(val)
	var secondaryParts []string
	var intVal int64
	isInt := false
	if math.Abs(val) <= 9e15 && math.Trunc(val) == val {
		isInt = true
		intVal = int64(val)
		if usedHexOrBitwise || isBaseLiteral || forced || intVal >= 16 {
			secondaryParts = append(secondaryParts,
				fmt.Sprintf("HEX 0x%X", uint64(intVal)),
				fmt.Sprintf("OCT 0o%o", uint64(intVal)),
			)
			if intVal >= 0 && intVal <= 65535 {
				secondaryParts = append(secondaryParts, fmt.Sprintf("BIN 0b%b", intVal))
			}
		}
	}
	secondary := i18n.T("按 Enter 复制计算结果", "Press Enter to copy result")
	if len(secondaryParts) > 0 {
		secondary = strings.Join(secondaryParts, "  ·  ")
	}

	return EvalResult{
		ID:        clean + "=" + primary,
		Input:     clean,
		Primary:   primary,
		Secondary: secondary,
		IsInteger: isInt,
		IntVal:    intVal,
	}, true
}

func normalizeBitwiseKeywords(s string) string {
	if strings.IndexByte(s, 'x') < 0 && strings.IndexByte(s, 'X') < 0 {
		return s
	}
	return reXorWord.ReplaceAllString(s, "⊕")
}

func hasBasePrefix(s string) bool {
	lower := strings.ToLower(s)
	return strings.HasPrefix(lower, "0x") || strings.HasPrefix(lower, "0b") || strings.HasPrefix(lower, "0o")
}

func hasMathOperatorOrCall(s string) bool {
	if (strings.IndexByte(s, 'x') >= 0 || strings.IndexByte(s, 'X') >= 0) && reXorWord.MatchString(s) {
		return true
	}
	if strings.ContainsAny(s, "+-*/%^()&|<>~") {
		if _, err := strconv.ParseFloat(s, 64); err == nil {
			return false
		}
		if len(s) == 10 && s[4] == '-' && s[7] == '-' {
			return false
		}
		return true
	}
	return false
}

// --- Unit Conversion ---

type unitSpec struct {
	category string
	factor   float64
	display  string
}

var unitTable = map[string]unitSpec{
	"b":  {category: "data", factor: 1, display: "B"},
	"kb": {category: "data", factor: 1e3, display: "KB"}, "mb": {category: "data", factor: 1e6, display: "MB"},
	"gb": {category: "data", factor: 1e9, display: "GB"}, "tb": {category: "data", factor: 1e12, display: "TB"},
	"kib": {category: "data", factor: 1024, display: "KiB"}, "mib": {category: "data", factor: 1024 * 1024, display: "MiB"},
	"gib": {category: "data", factor: 1024 * 1024 * 1024, display: "GiB"}, "tib": {category: "data", factor: 1099511627776, display: "TiB"},
	"mm": {category: "len", factor: 0.001, display: "mm"}, "cm": {category: "len", factor: 0.01, display: "cm"},
	"m": {category: "len", factor: 1, display: "m"}, "km": {category: "len", factor: 1000, display: "km"},
	"in": {category: "len", factor: 0.0254, display: "in"}, "ft": {category: "len", factor: 0.3048, display: "ft"},
	"yd": {category: "len", factor: 0.9144, display: "yd"}, "mi": {category: "len", factor: 1609.344, display: "mi"},
	"mg": {category: "mass", factor: 0.001, display: "mg"}, "g": {category: "mass", factor: 1, display: "g"},
	"kg": {category: "mass", factor: 1000, display: "kg"}, "oz": {category: "mass", factor: 28.349523125, display: "oz"},
	"lb": {category: "mass", factor: 453.59237, display: "lb"},
	"ms": {category: "time", factor: 0.001, display: "ms"}, "s": {category: "time", factor: 1, display: "s"},
	"sec": {category: "time", factor: 1, display: "s"}, "min": {category: "time", factor: 60, display: "min"},
	"h": {category: "time", factor: 3600, display: "h"}, "hr": {category: "time", factor: 3600, display: "h"},
	"d": {category: "time", factor: 86400, display: "d"}, "day": {category: "time", factor: 86400, display: "d"},
}

func evaluateUnitConversion(expr string) (EvalResult, bool) {
	m := reUnitConv.FindStringSubmatch(expr)
	if len(m) != 4 {
		return EvalResult{}, false
	}
	val, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return EvalResult{}, false
	}
	fromKey := strings.TrimPrefix(strings.ToLower(m[2]), "°")
	toKey := strings.TrimPrefix(strings.ToLower(m[3]), "°")

	if isTempUnit(fromKey) && isTempUnit(toKey) {
		out, unitLabel := convertTemp(val, fromKey, toKey)
		formatted := formatFloat(out) + " " + unitLabel
		return EvalResult{
			ID:        expr + "=" + formatted,
			Input:     expr,
			Primary:   formatted,
			Secondary: fmt.Sprintf("%s °%s = %s", formatFloat(val), strings.ToUpper(fromKey), formatted),
		}, true
	}

	uFrom, ok1 := unitTable[fromKey]
	uTo, ok2 := unitTable[toKey]
	if !ok1 || !ok2 || uFrom.category != uTo.category {
		return EvalResult{}, false
	}
	converted := val * uFrom.factor / uTo.factor
	formatted := formatFloat(converted) + " " + uTo.display
	return EvalResult{
		ID:        expr + "=" + formatted,
		Input:     expr,
		Primary:   formatted,
		Secondary: fmt.Sprintf("%s %s = %s", formatFloat(val), uFrom.display, formatted),
	}, true
}

func isTempUnit(u string) bool { return u == "c" || u == "f" || u == "k" }

func convertTemp(v float64, from, to string) (float64, string) {
	var celsius float64
	switch from {
	case "c":
		celsius = v
	case "f":
		celsius = (v - 32) * 5 / 9
	case "k":
		celsius = v - 273.15
	}
	switch to {
	case "c":
		return celsius, "°C"
	case "f":
		return celsius*9/5 + 32, "°F"
	default:
		return celsius + 273.15, "K"
	}
}

// --- Recursive Descent Expression Parser ---

type exprParser struct {
	src     string
	pos     int
	bitwise bool
}

func (p *exprParser) parse() (float64, bool, error) {
	v, err := p.parseBitOr()
	if err != nil {
		return 0, false, err
	}
	p.skipSpaces()
	if p.pos != len(p.src) {
		return 0, false, errors.New("unexpected trailing tokens")
	}
	return v, p.bitwise, nil
}

func (p *exprParser) skipSpaces() {
	for p.pos < len(p.src) && (p.src[p.pos] == ' ' || p.src[p.pos] == '\t' || p.src[p.pos] == '_') {
		p.pos++
	}
}

func (p *exprParser) parseBitOr() (float64, error) {
	left, err := p.parseBitXor()
	if err != nil {
		return 0, err
	}
	for {
		p.skipSpaces()
		if p.pos < len(p.src) && p.src[p.pos] == '|' {
			p.pos++
			p.bitwise = true
			right, err := p.parseBitXor()
			if err != nil {
				return 0, err
			}
			left = float64(int64(left) | int64(right))
			continue
		}
		return left, nil
	}
}

func (p *exprParser) parseBitXor() (float64, error) {
	left, err := p.parseBitAnd()
	if err != nil {
		return 0, err
	}
	const xorSym = "⊕"
	for {
		p.skipSpaces()
		if strings.HasPrefix(p.src[p.pos:], xorSym) {
			p.pos += len(xorSym)
			p.bitwise = true
			right, err := p.parseBitAnd()
			if err != nil {
				return 0, err
			}
			left = float64(int64(left) ^ int64(right))
			continue
		}
		return left, nil
	}
}

func (p *exprParser) parseBitAnd() (float64, error) {
	left, err := p.parseShift()
	if err != nil {
		return 0, err
	}
	for {
		p.skipSpaces()
		if p.pos < len(p.src) && p.src[p.pos] == '&' {
			p.pos++
			p.bitwise = true
			right, err := p.parseShift()
			if err != nil {
				return 0, err
			}
			left = float64(int64(left) & int64(right))
			continue
		}
		return left, nil
	}
}

func (p *exprParser) parseShift() (float64, error) {
	left, err := p.parseAddSub()
	if err != nil {
		return 0, err
	}
	for {
		p.skipSpaces()
		if p.pos+1 < len(p.src) && p.src[p.pos:p.pos+2] == "<<" {
			p.pos += 2
			p.bitwise = true
			right, err := p.parseAddSub()
			if err != nil {
				return 0, err
			}
			if right < 0 || right > 62 {
				return 0, errors.New("shift out of range")
			}
			left = float64(int64(left) << uint(right))
			continue
		}
		if p.pos+1 < len(p.src) && p.src[p.pos:p.pos+2] == ">>" {
			p.pos += 2
			p.bitwise = true
			right, err := p.parseAddSub()
			if err != nil {
				return 0, err
			}
			if right < 0 || right > 62 {
				return 0, errors.New("shift out of range")
			}
			left = float64(int64(left) >> uint(right))
			continue
		}
		return left, nil
	}
}

func (p *exprParser) parseAddSub() (float64, error) {
	left, err := p.parseMulDiv()
	if err != nil {
		return 0, err
	}
	for {
		p.skipSpaces()
		if p.pos >= len(p.src) {
			return left, nil
		}
		ch := p.src[p.pos]
		if ch != '+' && ch != '-' {
			return left, nil
		}
		p.pos++
		right, isPct, err := p.parseMulDivWithPercentFlag()
		if err != nil {
			return 0, err
		}
		// Support "200 + 15%" -> 200 * 1.15
		if isPct {
			right = left * right
		}
		if ch == '+' {
			left += right
		} else {
			left -= right
		}
	}
}

func (p *exprParser) parseMulDiv() (float64, error) {
	v, _, err := p.parseMulDivWithPercentFlag()
	return v, err
}

func (p *exprParser) parseMulDivWithPercentFlag() (float64, bool, error) {
	left, isPct, err := p.parsePower()
	if err != nil {
		return 0, false, err
	}
	for {
		p.skipSpaces()
		if p.pos >= len(p.src) {
			return left, isPct, nil
		}
		if p.pos+1 < len(p.src) && p.src[p.pos:p.pos+2] == "**" {
			break
		}
		ch := p.src[p.pos]
		if ch != '*' && ch != '/' && ch != '%' {
			return left, isPct, nil
		}
		p.pos++
		isPct = false
		right, _, err := p.parsePower()
		if err != nil {
			return 0, false, err
		}
		switch ch {
		case '*':
			left *= right
		case '/':
			if right == 0 {
				return 0, false, errors.New("division by zero")
			}
			left /= right
		case '%':
			if right == 0 {
				return 0, false, errors.New("modulo by zero")
			}
			left = math.Mod(left, right)
		}
	}
	return left, isPct, nil
}

func (p *exprParser) parsePower() (float64, bool, error) {
	base, isPct, err := p.parseUnary()
	if err != nil {
		return 0, false, err
	}
	p.skipSpaces()
	if p.pos+1 < len(p.src) && p.src[p.pos:p.pos+2] == "**" {
		p.pos += 2
		exp, _, err := p.parsePower()
		if err != nil {
			return 0, false, err
		}
		return math.Pow(base, exp), false, nil
	}
	if p.pos < len(p.src) && p.src[p.pos] == '^' {
		p.pos++
		exp, _, err := p.parsePower()
		if err != nil {
			return 0, false, err
		}
		return math.Pow(base, exp), false, nil
	}
	return base, isPct, nil
}

func (p *exprParser) parseUnary() (float64, bool, error) {
	p.skipSpaces()
	if p.pos >= len(p.src) {
		return 0, false, errors.New("unexpected end")
	}
	switch p.src[p.pos] {
	case '+':
		p.pos++
		return p.parseUnary()
	case '-':
		p.pos++
		v, pct, err := p.parseUnary()
		return -v, pct, err
	case '~':
		p.pos++
		p.bitwise = true
		v, _, err := p.parseUnary()
		return float64(^int64(v)), false, err
	}
	return p.parsePrimary()
}

func (p *exprParser) parsePrimary() (float64, bool, error) {
	p.skipSpaces()
	if p.pos >= len(p.src) {
		return 0, false, errors.New("unexpected end")
	}
	if p.src[p.pos] == '(' {
		p.pos++
		v, err := p.parseBitOr()
		if err != nil {
			return 0, false, err
		}
		p.skipSpaces()
		if p.pos >= len(p.src) || p.src[p.pos] != ')' {
			return 0, false, errors.New("missing closing parenthesis")
		}
		p.pos++
		return v, false, nil
	}

	if p.pos+2 <= len(p.src) && p.src[p.pos] == '0' {
		prefix := strings.ToLower(p.src[p.pos : p.pos+2])
		if prefix == "0x" || prefix == "0b" || prefix == "0o" {
			p.bitwise = true
			start := p.pos + 2
			end := start
			for end < len(p.src) && (unicode.IsDigit(rune(p.src[end])) || (p.src[end] >= 'a' && p.src[end] <= 'f') || (p.src[end] >= 'A' && p.src[end] <= 'F') || p.src[end] == '_') {
				end++
			}
			raw := strings.ReplaceAll(p.src[start:end], "_", "")
			if raw == "" {
				return 0, false, errors.New("empty base literal")
			}
			base := 16
			if prefix == "0b" {
				base = 2
			} else if prefix == "0o" {
				base = 8
			}
			iv, err := strconv.ParseInt(raw, base, 64)
			if err != nil {
				return 0, false, err
			}
			p.pos = end
			return float64(iv), false, nil
		}
	}

	if unicode.IsDigit(rune(p.src[p.pos])) || p.src[p.pos] == '.' {
		start := p.pos
		for p.pos < len(p.src) && (unicode.IsDigit(rune(p.src[p.pos])) || p.src[p.pos] == '.' || p.src[p.pos] == '_') {
			p.pos++
		}
		if p.pos < len(p.src) && (p.src[p.pos] == 'e' || p.src[p.pos] == 'E') {
			p.pos++
			if p.pos < len(p.src) && (p.src[p.pos] == '+' || p.src[p.pos] == '-') {
				p.pos++
			}
			for p.pos < len(p.src) && unicode.IsDigit(rune(p.src[p.pos])) {
				p.pos++
			}
		}
		numStr := strings.ReplaceAll(p.src[start:p.pos], "_", "")
		v, err := strconv.ParseFloat(numStr, 64)
		if err != nil {
			return 0, false, err
		}
		isPct := false
		if p.pos < len(p.src) && p.src[p.pos] == '%' {
			nextIdx := p.pos + 1
			for nextIdx < len(p.src) && p.src[nextIdx] == ' ' {
				nextIdx++
			}
			if nextIdx >= len(p.src) || (!unicode.IsDigit(rune(p.src[nextIdx])) && p.src[nextIdx] != '(') {
				p.pos++
				v /= 100.0
				isPct = true
			}
		}
		return v, isPct, nil
	}

	if unicode.IsLetter(rune(p.src[p.pos])) {
		start := p.pos
		for p.pos < len(p.src) && (unicode.IsLetter(rune(p.src[p.pos])) || unicode.IsDigit(rune(p.src[p.pos]))) {
			p.pos++
		}
		ident := strings.ToLower(p.src[start:p.pos])
		p.skipSpaces()
		if p.pos < len(p.src) && p.src[p.pos] == '(' {
			p.pos++
			var args []float64
			p.skipSpaces()
			if p.pos < len(p.src) && p.src[p.pos] != ')' {
				for {
					arg, err := p.parseBitOr()
					if err != nil {
						return 0, false, err
					}
					args = append(args, arg)
					p.skipSpaces()
					if p.pos < len(p.src) && p.src[p.pos] == ',' {
						p.pos++
						continue
					}
					break
				}
			}
			if p.pos >= len(p.src) || p.src[p.pos] != ')' {
				return 0, false, errors.New("missing closing parenthesis in call")
			}
			p.pos++
			val, err := evalFunc(ident, args)
			return val, false, err
		}
		switch ident {
		case "pi":
			return math.Pi, false, nil
		case "e":
			return math.E, false, nil
		default:
			return 0, false, errors.New("unknown symbol")
		}
	}

	return 0, false, errors.New("unexpected token")
}

func evalFunc(name string, args []float64) (float64, error) {
	if len(args) == 1 {
		x := args[0]
		switch name {
		case "sin":
			return math.Sin(x), nil
		case "cos":
			return math.Cos(x), nil
		case "tan":
			return math.Tan(x), nil
		case "asin":
			return math.Asin(x), nil
		case "acos":
			return math.Acos(x), nil
		case "atan":
			return math.Atan(x), nil
		case "sqrt":
			return math.Sqrt(x), nil
		case "cbrt":
			return math.Cbrt(x), nil
		case "abs":
			return math.Abs(x), nil
		case "ln":
			return math.Log(x), nil
		case "log", "log10":
			return math.Log10(x), nil
		case "log2":
			return math.Log2(x), nil
		case "exp":
			return math.Exp(x), nil
		case "floor":
			return math.Floor(x), nil
		case "ceil":
			return math.Ceil(x), nil
		case "round":
			return math.Round(x), nil
		case "deg":
			return x * 180.0 / math.Pi, nil
		case "rad":
			return x * math.Pi / 180.0, nil
		}
	}
	if len(args) == 2 {
		switch name {
		case "pow":
			return math.Pow(args[0], args[1]), nil
		case "min":
			return min(args[0], args[1]), nil
		case "max":
			return max(args[0], args[1]), nil
		case "hypot":
			return math.Hypot(args[0], args[1]), nil
		case "xor":
			return float64(int64(args[0]) ^ int64(args[1])), nil
		}
	}
	return 0, errors.New("unsupported function call")
}

func formatFloat(v float64) string {
	if math.Abs(v) <= 9e15 && math.Trunc(v) == v {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'g', 12, 64)
}

// --- Provider & Reactive Calculator Workbench ---

// Provider exposes both instant inline calculation and an interactive calculator tape workbench.
type Provider struct {
	histMu  sync.Mutex
	history []EvalResult
}

// NewProvider constructs the calculator provider.
func NewProvider() *Provider { return &Provider{} }

// Manifest returns the built-in manifest for calculator & unit conversion.
func (p *Provider) Manifest() core.ToolManifest {
	return core.ToolManifest{
		ID:            "calc",
		Name:          "Smart Calculator",
		NameZH:        "智能计算与单位换算",
		Description:   "Instant math, bitwise/hex programmer evaluation, and unit converter",
		DescriptionZH: "即时数学表达式、程序员十六进制/位运算与数据/温度/物理单位换算",
		Icon:          uikit.IconCalc,
		Features: []core.FeatureSpec{
			{
				Code:       "calc.pad",
				Title:      "Calculator & Base Workbench",
				TitleZH:    "科学计算与进制换算工作台",
				Subtitle:   "Interactive math tape, programmer hex/bin/oct inspector, and unit converter",
				SubtitleZH: "交互式计算历史纸带、十/十六/八/二进制同步透视与单位换算",
				Keywords:   []string{"calc", "calculator", "math", "hex", "binary", "unit", "计算器", "换算", "进制"},
				Mode:       core.ModeInlineView,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "calc"},
					{Kind: core.TriggerRegex, Semantic: core.PayloadMath, Priority: 40},
				},
			},
		},
	}
}

// DynamicCandidates returns a top-priority instant answer row whenever query evaluates cleanly.
func (p *Provider) DynamicCandidates(query string, _ core.Payload) []core.Candidate {
	res, ok := Evaluate(query)
	if !ok {
		return nil
	}
	badge := "Instant Calc"
	if i18n.PeekZH() {
		badge = "即时计算"
	}
	return []core.Candidate{
		{
			ID:          "calc:instant",
			FeatureCode: "calc.pad",
			ToolID:      "calc",
			Title:       "= " + res.Primary,
			Subtitle:    res.Secondary,
			Badge:       badge,
			Score:       1250,
			Icon:        uikit.IconCalc,
			Mode:        core.ModeInstantAction,
			Activate: func(host core.HostContext) {
				p.recordHistory(res)
				if host.CopyText != nil {
					host.CopyText(res.Primary)
				}
				if host.Toast != nil {
					host.Toast(i18n.T("已复制结果 ", "Copied ") + res.Primary)
				}
				if host.HideLauncher != nil {
					host.HideLauncher()
				}
			},
			SecondaryActions: func(host core.HostContext) []core.ActionItem {
				items := []core.ActionItem{
					{
						ID:    "copy-val",
						Title: i18n.T("复制结果 (", "Copy Result (") + res.Primary + ")",
						Run: func() {
							p.recordHistory(res)
							if host.CopyText != nil {
								host.CopyText(res.Primary)
							}
							if host.Toast != nil {
								host.Toast(i18n.T("已复制 ", "Copied ") + res.Primary)
							}
						},
					},
					{
						ID:    "copy-expr",
						Title: i18n.T("复制完整算式与结果", "Copy Expression = Result"),
						Run: func() {
							text := res.Input + " = " + res.Primary
							if host.CopyText != nil {
								host.CopyText(text)
							}
							if host.Toast != nil {
								host.Toast(i18n.T("已复制 ", "Copied ") + text)
							}
						},
					},
					{
						ID:    "open-pad",
						Title: i18n.T("在计算工作台中打开", "Open in Calculator Workbench"),
						Run: func() {
							if host.OpenFeature != nil {
								host.OpenFeature("calc.pad", core.InspectText(res.Input))
							}
						},
					},
				}
				if res.IsInteger {
					hexStr := fmt.Sprintf("0x%X", uint64(res.IntVal))
					items = append(items, core.ActionItem{
						ID:    "copy-hex",
						Title: i18n.T("复制十六进制 (", "Copy Hexadecimal (") + hexStr + ")",
						Run: func() {
							if host.CopyText != nil {
								host.CopyText(hexStr)
							}
							if host.Toast != nil {
								host.Toast(i18n.T("已复制 ", "Copied ") + hexStr)
							}
						},
					})
				}
				return items
			},
		},
	}
}

func (p *Provider) recordHistory(r EvalResult) {
	p.histMu.Lock()
	defer p.histMu.Unlock()
	p.history = slices.DeleteFunc(p.history, func(x EvalResult) bool { return x.Input == r.Input })
	p.history = slices.Insert(p.history, 0, r)
	if len(p.history) > 30 {
		p.history = p.history[:30]
	}
}

func (p *Provider) snapshotHistory() []EvalResult {
	p.histMu.Lock()
	defer p.histMu.Unlock()
	return slices.Clone(p.history)
}

func (p *Provider) restoreHistory(items []EvalResult) {
	p.histMu.Lock()
	defer p.histMu.Unlock()
	p.history = slices.Clone(items)
	if len(p.history) > 30 {
		p.history = p.history[:30]
	}
}

func (p *Provider) clearHistory() {
	p.histMu.Lock()
	defer p.histMu.Unlock()
	p.history = nil
}

// ExecuteInstant is unused as instant results use DynamicCandidates.
func (p *Provider) ExecuteInstant(string, string, core.Payload, core.HostContext) bool { return false }

// OpenSession opens the reactive calculator & programmer base session.
func (p *Provider) OpenSession(ctx core.SessionContext) core.ToolSession {
	initExpr := strings.TrimSpace(ctx.Payload.Text)
	if initExpr == "" {
		initExpr = strings.TrimSpace(ctx.Query)
		if strings.EqualFold(initExpr, "calc") || strings.EqualFold(initExpr, "calculator") || initExpr == "计算器" {
			initExpr = ""
		}
	}
	sess := &calcSession{
		provider: p,
		ctx:      ctx,
		tape:     ui.NewSignalFunc(p.snapshotHistory(), nil),
	}
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set(i18n.T(
			"输入表达式（如 (128+64)*3、0xff << 4、20% of 450、4096 mib to gib）回车保存…",
			"Type expression (e.g. (128+64)*3, 0xff << 4, 4096 mib to gib) and press Enter…",
		))
	}
	if ctx.SubInput != nil && initExpr != "" {
		if _, ok := Evaluate(initExpr); ok {
			ctx.SubInput.Set(initExpr)
		}
	}
	return sess
}

type calcSession struct {
	provider *Provider
	ctx      core.SessionContext
	tape     *ui.Signal[[]EvalResult]
}

func (cs *calcSession) ManifestID() string   { return "calc" }
func (cs *calcSession) FeatureCode() string  { return "calc.pad" }
func (cs *calcSession) Title() string        { return i18n.T("计算器", "Calculator") }
func (cs *calcSession) Icon() *ui.SVG        { return uikit.IconCalc }
func (cs *calcSession) PreferredHeight() int { return 480 }
func (cs *calcSession) Close()               {}

func (cs *calcSession) commitCurrent() {
	if cs.ctx.SubInput == nil {
		return
	}
	if res, ok := Evaluate(cs.ctx.SubInput.Peek()); ok {
		cs.provider.recordHistory(res)
		cs.tape.Set(cs.provider.snapshotHistory())
		cs.copyWithToast(res.Primary)
	}
}

func (cs *calcSession) clearTapeWithUndo() {
	prev := cs.provider.snapshotHistory()
	if len(prev) == 0 {
		return
	}
	cs.provider.clearHistory()
	cs.tape.Set(nil)
	cs.ctx.NotifyUndo(
		fmt.Sprintf(i18n.T("已清空 %d 条计算记录", "Cleared %d calculation records"), len(prev)),
		i18n.T("撤销", "Undo"),
		func() {
			cs.provider.restoreHistory(prev)
			cs.tape.Set(cs.provider.snapshotHistory())
		},
	)
}

func (cs *calcSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "eval-copy", Title: i18n.T("计算并复制结果", "Evaluate & Copy Result"), Shortcut: "Enter", Run: cs.commitCurrent},
		{ID: "clear-tape", Title: i18n.T("清空历史计算纸带", "Clear Calculation Tape"), Destructive: true, Run: cs.clearTapeWithUndo},
	}
}

func (cs *calcSession) Render() {
	ui.Shortcut(0, ui.KeyEnter, cs.commitCurrent)

	ui.ScrollView().Style(s.Grow(1), s.Padding(14, 16), s.Gap(12)).Children(func() {
		ui.Dynamic(func() {
			zh := i18n.IsZH()
			copyLbl := "Copy"
			if zh {
				copyLbl = "复制"
			}
			expr := ""
			if cs.ctx.SubInput != nil {
				expr = cs.ctx.SubInput.Get()
			}
			if res, ok := Evaluate(expr); ok {
				ui.Column().Style(uikit.CardBox, s.Gap(8)).Children(func() {
					ui.Text(i18n.T("实时计算结果", "Live Result")).Style(uikit.SectionHeading)
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12)).Children(func() {
						ui.Text(res.Primary).Style(s.FontSize(28), s.FontWeight(s.Bold), s.Grow(1)).Selectable()
						uikit.PrimaryButton(i18n.T("复制并记录", "Copy & Save"), cs.commitCurrent)
					})
					if res.IsInteger {
						uikit.RenderKVCard("DEC (10)", strconv.FormatInt(res.IntVal, 10), copyLbl, cs.copyWithToast)
						uikit.RenderKVCard("HEX (16)", fmt.Sprintf("0x%X", uint64(res.IntVal)), copyLbl, cs.copyWithToast)
						uikit.RenderKVCard("OCT (8)", fmt.Sprintf("0o%o", uint64(res.IntVal)), copyLbl, cs.copyWithToast)
						uikit.RenderKVCard("BIN (2)", fmt.Sprintf("0b%b", uint64(res.IntVal)), copyLbl, cs.copyWithToast)
					} else {
						ui.Text(res.Secondary).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					}
				})
				if len(cs.tape.Get()) > 0 {
					return
				}
			}

			ui.Column().Style(uikit.CardBox, s.Gap(4)).Children(func() {
				ui.Text(i18n.T("支持的表达式示例", "Supported Expression Examples")).Style(uikit.SectionHeading)
				ui.Text("• (1920 * 1080) / 1e6   ·   sqrt(144) + sin(pi/2)   ·   20% of 450   ·   200 + 15%").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Text("• 0xFF00 | 0x00AA   ·   0xFF xor 0x0F   ·   1 << 16   ·   0b110101").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Text("• 4096 mib to gib   ·   100 c to f   ·   2.5 km in ft   ·   deg(pi)   ·   hypot(3, 4)").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
		})

		ui.Dynamic(func() {
			items := cs.tape.Get()
			empty := len(items) == 0
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center)).Children(func() {
				hdr := i18n.T("历史计算纸带", "Recent Tape")
				if !empty {
					hdr = fmt.Sprintf("%s (%d)", hdr, len(items))
				}
				ui.Text(hdr).Style(uikit.SectionHeading, s.Grow(1))
				uikit.Button(button.Options{
					Label:          i18n.T("清空", "Clear"),
					Variant:        button.VariantSecondary,
					Size:           button.SizeSM,
					Disabled:       empty,
					DisabledReason: i18n.T("当前暂无历史计算记录", "Calculation tape is already empty"),
					OnClick:        cs.clearTapeWithUndo,
				})
			})
			if empty {
				ui.Text(i18n.T("按回车键记录计算结果后，历史算式将显示在此处。", "Press Enter on an expression to save it to the recent tape.")).
					Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
				return
			}
			for _, it := range items {
				itCopy := it
				ui.Row().Style(uikit.CardRow).Children(func() {
					ui.Text(itCopy.Input).Style(s.Width(200), s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					ui.Text("= "+itCopy.Primary).Style(uikit.MonoValue, s.FontWeight(s.Bold))
					uikit.SecondaryButtonSM(i18n.T("填入", "Reuse"), func() {
						if cs.ctx.SubInput != nil {
							cs.ctx.SubInput.Set(itCopy.Input)
						}
					})
					uikit.SecondaryButtonSM(i18n.T("复制", "Copy"), func() {
						cs.copyWithToast(itCopy.Primary)
					})
				})
			}
		})
	})
}

func (cs *calcSession) copyWithToast(v string) {
	if cs.ctx.CopyText != nil {
		cs.ctx.CopyText(v)
	}
	if cs.ctx.Toast != nil {
		cs.ctx.Toast(i18n.T("已复制 ", "Copied ") + v)
	}
}
