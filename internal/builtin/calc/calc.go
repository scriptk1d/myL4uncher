package calc

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
)

// EvalResult holds the formatted answer and secondary representations of a calculation.
type EvalResult struct {
	Input     string
	Primary   string
	Secondary string
	IsInteger bool
	IntVal    int64
}

var reUnitConv = regexp.MustCompile(`(?i)^\s*=?([+-]?\d+(?:\.\d+)?)\s*([a-z°]+)\s+(?:to|in|->)\s+([a-z°]+)\s*$`)

// Evaluate parses and evaluates arithmetic, scientific, programmer bitwise/base, or unit expressions.
func Evaluate(expr string) (EvalResult, bool) {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return EvalResult{}, false
	}
	if res, ok := evaluateUnitConversion(trimmed); ok {
		return res, true
	}

	forced := strings.HasPrefix(trimmed, "=")
	clean := strings.TrimSpace(strings.TrimPrefix(trimmed, "="))
	if clean == "" {
		return EvalResult{}, false
	}

	// Require an operator, base literal, or function call unless explicitly prefixed with "=".
	isBaseLiteral := hasBasePrefix(clean)
	if !forced && !isBaseLiteral && !hasMathOperatorOrCall(clean) {
		return EvalResult{}, false
	}

	p := &exprParser{src: clean}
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
		if usedHexOrBitwise || isBaseLiteral || intVal >= 16 {
			secondaryParts = append(secondaryParts,
				fmt.Sprintf("HEX 0x%X", uint64(intVal)),
				fmt.Sprintf("OCT 0o%o", uint64(intVal)),
			)
			if intVal >= 0 && intVal <= 65535 {
				secondaryParts = append(secondaryParts, fmt.Sprintf("BIN 0b%b", intVal))
			}
		}
	}
	secondary := "Press Enter to copy result"
	if len(secondaryParts) > 0 {
		secondary = strings.Join(secondaryParts, "  ·  ")
	}

	return EvalResult{
		Input:     clean,
		Primary:   primary,
		Secondary: secondary,
		IsInteger: isInt,
		IntVal:    intVal,
	}, true
}

func hasBasePrefix(s string) bool {
	lower := strings.ToLower(s)
	return strings.HasPrefix(lower, "0x") || strings.HasPrefix(lower, "0b") || strings.HasPrefix(lower, "0o")
}

func hasMathOperatorOrCall(s string) bool {
	if strings.ContainsAny(s, "+-*/%^()&|<>~") {
		// Reject pure negative number "-42" or date-like "2026-12-27"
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
	factor   float64 // multiplier to base unit in category
	display  string
}

var unitTable = map[string]unitSpec{
	// Data bytes (base: byte)
	"b": {category: "data", factor: 1, display: "B"},
	"kb": {category: "data", factor: 1e3, display: "KB"}, "mb": {category: "data", factor: 1e6, display: "MB"},
	"gb": {category: "data", factor: 1e9, display: "GB"}, "tb": {category: "data", factor: 1e12, display: "TB"},
	"kib": {category: "data", factor: 1024, display: "KiB"}, "mib": {category: "data", factor: 1024 * 1024, display: "MiB"},
	"gib": {category: "data", factor: 1024 * 1024 * 1024, display: "GiB"}, "tib": {category: "data", factor: 1099511627776, display: "TiB"},
	// Length (base: meter)
	"mm": {category: "len", factor: 0.001, display: "mm"}, "cm": {category: "len", factor: 0.01, display: "cm"},
	"m": {category: "len", factor: 1, display: "m"}, "km": {category: "len", factor: 1000, display: "km"},
	"in": {category: "len", factor: 0.0254, display: "in"}, "ft": {category: "len", factor: 0.3048, display: "ft"},
	"yd": {category: "len", factor: 0.9144, display: "yd"}, "mi": {category: "len", factor: 1609.344, display: "mi"},
	// Mass (base: gram)
	"mg": {category: "mass", factor: 0.001, display: "mg"}, "g": {category: "mass", factor: 1, display: "g"},
	"kg": {category: "mass", factor: 1000, display: "kg"}, "oz": {category: "mass", factor: 28.349523125, display: "oz"},
	"lb": {category: "mass", factor: 453.59237, display: "lb"},
	// Time (base: second)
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

	// Temperature special case
	if isTempUnit(fromKey) && isTempUnit(toKey) {
		out, unitLabel := convertTemp(val, fromKey, toKey)
		formatted := formatFloat(out) + " " + unitLabel
		return EvalResult{
			Input:     expr,
			Primary:   formatted,
			Secondary: fmt.Sprintf("Temperature conversion (%s → %s)", strings.ToUpper(fromKey), strings.ToUpper(toKey)),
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
		Input:     expr,
		Primary:   formatted,
		Secondary: fmt.Sprintf("%s %s = %s", formatFloat(val), uFrom.display, formatted),
	}, true
}

func isTempUnit(u string) bool {
	return u == "c" || u == "f" || u == "k"
}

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
	left, err := p.parseBitAnd()
	if err != nil {
		return 0, err
	}
	for {
		p.skipSpaces()
		if p.pos < len(p.src) && p.src[p.pos] == '|' {
			p.pos++
			p.bitwise = true
			right, err := p.parseBitAnd()
			if err != nil {
				return 0, err
			}
			left = float64(int64(left) | int64(right))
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
		right, err := p.parseMulDiv()
		if err != nil {
			return 0, err
		}
		if ch == '+' {
			left += right
		} else {
			left -= right
		}
	}
}

func (p *exprParser) parseMulDiv() (float64, error) {
	left, err := p.parsePower()
	if err != nil {
		return 0, err
	}
	for {
		p.skipSpaces()
		if p.pos >= len(p.src) {
			return left, nil
		}
		if p.pos+1 < len(p.src) && p.src[p.pos:p.pos+2] == "**" {
			break
		}
		ch := p.src[p.pos]
		if ch != '*' && ch != '/' && ch != '%' {
			return left, nil
		}
		p.pos++
		right, err := p.parsePower()
		if err != nil {
			return 0, err
		}
		switch ch {
		case '*':
			left *= right
		case '/':
			if right == 0 {
				return 0, errors.New("division by zero")
			}
			left /= right
		case '%':
			if right == 0 {
				return 0, errors.New("modulo by zero")
			}
			left = math.Mod(left, right)
		}
	}
	return left, nil
}

func (p *exprParser) parsePower() (float64, error) {
	base, err := p.parseUnary()
	if err != nil {
		return 0, err
	}
	p.skipSpaces()
	if p.pos+1 < len(p.src) && p.src[p.pos:p.pos+2] == "**" {
		p.pos += 2
		exp, err := p.parsePower()
		if err != nil {
			return 0, err
		}
		return math.Pow(base, exp), nil
	}
	if p.pos < len(p.src) && p.src[p.pos] == '^' {
		p.pos++
		exp, err := p.parsePower()
		if err != nil {
			return 0, err
		}
		return math.Pow(base, exp), nil
	}
	return base, nil
}

func (p *exprParser) parseUnary() (float64, error) {
	p.skipSpaces()
	if p.pos >= len(p.src) {
		return 0, errors.New("unexpected end")
	}
	switch p.src[p.pos] {
	case '+':
		p.pos++
		return p.parseUnary()
	case '-':
		p.pos++
		v, err := p.parseUnary()
		return -v, err
	case '~':
		p.pos++
		p.bitwise = true
		v, err := p.parseUnary()
		return float64(^int64(v)), err
	}
	return p.parsePrimary()
}

func (p *exprParser) parsePrimary() (float64, error) {
	p.skipSpaces()
	if p.pos >= len(p.src) {
		return 0, errors.New("unexpected end")
	}
	if p.src[p.pos] == '(' {
		p.pos++
		v, err := p.parseBitOr()
		if err != nil {
			return 0, err
		}
		p.skipSpaces()
		if p.pos >= len(p.src) || p.src[p.pos] != ')' {
			return 0, errors.New("missing closing parenthesis")
		}
		p.pos++
		return v, nil
	}

	// Base literals: 0x..., 0b..., 0o...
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
				return 0, errors.New("empty base literal")
			}
			base := 16
			if prefix == "0b" {
				base = 2
			} else if prefix == "0o" {
				base = 8
			}
			iv, err := strconv.ParseInt(raw, base, 64)
			if err != nil {
				return 0, err
			}
			p.pos = end
			return float64(iv), nil
		}
	}

	// Number literal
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
			return 0, err
		}
		// Trailing % turns 5% into 0.05 when not followed by another digit
		if p.pos < len(p.src) && p.src[p.pos] == '%' {
			nextIdx := p.pos + 1
			for nextIdx < len(p.src) && p.src[nextIdx] == ' ' {
				nextIdx++
			}
			if nextIdx >= len(p.src) || !unicode.IsDigit(rune(p.src[nextIdx])) {
				p.pos++
				v /= 100.0
			}
		}
		return v, nil
	}

	// Identifier (constant or function call)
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
						return 0, err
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
				return 0, errors.New("missing closing parenthesis in call")
			}
			p.pos++
			return evalFunc(ident, args)
		}
		switch ident {
		case "pi":
			return math.Pi, nil
		case "e":
			return math.E, nil
		default:
			return 0, errors.New("unknown symbol")
		}
	}

	return 0, errors.New("unexpected token")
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

// --- Provider & Interactive Calculator Workbench ---

// Provider exposes both instant inline calculation and an interactive calculator tape workbench.
type Provider struct {
	history []EvalResult
}

// NewProvider constructs the calculator provider.
func NewProvider() *Provider {
	return &Provider{}
}

// Manifest returns the built-in manifest for calculator & unit conversion.
func (p *Provider) Manifest() core.ToolManifest {
	return core.ToolManifest{
		ID:          "calc",
		Name:        "Smart Calculator",
		Description: "Instant math, bitwise/hex programmer evaluation, and unit converter",
		Icon:        uikit.IconCalc,
		Features: []core.FeatureSpec{
			{
				Code:       "calc.pad",
				Title:      "Calculator & Base Workbench",
				Subtitle:   "Interactive math tape, programmer hex/bin/oct inspector, and unit converter",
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
	return []core.Candidate{
		{
			ID:          "calc:instant",
			FeatureCode: "calc.pad",
			ToolID:      "calc",
			Title:       "= " + res.Primary,
			Subtitle:    res.Secondary,
			Badge:       "Instant Calc",
			Score:       1250, // Always floats to row 0 when valid
			Icon:        uikit.IconCalc,
			Mode:        core.ModeInstantAction,
			Activate: func(host core.HostContext) {
				p.recordHistory(res)
				host.CopyText(res.Primary)
				host.Toast("Copied " + res.Primary)
				host.HideLauncher()
			},
			SecondaryActions: func(host core.HostContext) []core.ActionItem {
				items := []core.ActionItem{
					{
						ID:    "copy-val",
						Title: "Copy Result (" + res.Primary + ")",
						Run: func() {
							p.recordHistory(res)
							host.CopyText(res.Primary)
							host.Toast("Copied " + res.Primary)
						},
					},
					{
						ID:    "copy-expr",
						Title: "Copy Expression = Result",
						Run: func() {
							text := res.Input + " = " + res.Primary
							host.CopyText(text)
							host.Toast("Copied " + text)
						},
					},
				}
				if res.IsInteger {
					hexStr := fmt.Sprintf("0x%X", uint64(res.IntVal))
					items = append(items, core.ActionItem{
						ID:    "copy-hex",
						Title: "Copy Hexadecimal (" + hexStr + ")",
						Run: func() {
							host.CopyText(hexStr)
							host.Toast("Copied " + hexStr)
						},
					})
				}
				return items
			},
		},
	}
}

func (p *Provider) recordHistory(r EvalResult) {
	p.history = slices.Insert(p.history, 0, r)
	if len(p.history) > 30 {
		p.history = p.history[:30]
	}
}

// ExecuteInstant is unused as instant results use DynamicCandidates.
func (p *Provider) ExecuteInstant(string, string, core.Payload, core.HostContext) bool { return false }

// OpenSession opens the interactive calculator & programmer base session.
func (p *Provider) OpenSession(ctx core.SessionContext) core.ToolSession {
	initExpr := strings.TrimSpace(ctx.Payload.Text)
	if initExpr == "" {
		initExpr = strings.TrimSpace(ctx.Query)
		if strings.EqualFold(initExpr, "calc") || strings.EqualFold(initExpr, "calculator") {
			initExpr = ""
		}
	}
	sess := &calcSession{
		provider: p,
		ctx:      ctx,
		tape:     ui.NewSignalFunc(slices.Clone(p.history), nil),
	}
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set("Type expression (e.g. (128+64)*3, 0xff << 4, 4096 mib to gib) and press Enter…")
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

func (cs *calcSession) ManifestID() string      { return "calc" }
func (cs *calcSession) FeatureCode() string     { return "calc.pad" }
func (cs *calcSession) Title() string           { return "Calculator" }
func (cs *calcSession) Icon() *ui.SVG           { return uikit.IconCalc }
func (cs *calcSession) PreferredHeight() int    { return 480 }
func (cs *calcSession) Close()                  {}

func (cs *calcSession) commitCurrent() {
	if cs.ctx.SubInput == nil {
		return
	}
	if res, ok := Evaluate(cs.ctx.SubInput.Peek()); ok {
		cs.provider.recordHistory(res)
		cs.tape.Set(slices.Clone(cs.provider.history))
		if cs.ctx.CopyText != nil {
			cs.ctx.CopyText(res.Primary)
		}
		if cs.ctx.Toast != nil {
			cs.ctx.Toast("Copied " + res.Primary)
		}
	}
}

func (cs *calcSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "eval-copy", Title: "Evaluate & Copy Result", Shortcut: "Enter", Run: cs.commitCurrent},
		{ID: "clear-tape", Title: "Clear Calculation Tape", Run: func() {
			cs.provider.history = nil
			cs.tape.Set(nil)
		}},
	}
}

func (cs *calcSession) Render() {
	ui.Shortcut(0, ui.KeyEnter, cs.commitCurrent)

	ui.ScrollView().Style(s.Grow(1), s.Padding(14, 16), s.Gap(12)).Children(func() {
		expr := ""
		if cs.ctx.SubInput != nil {
			expr = cs.ctx.SubInput.Get()
		}
		res, ok := Evaluate(expr)
		if ok {
			ui.Column().Style(uikit.CardBox, s.Gap(6)).Children(func() {
				ui.Text("Live Result").Style(uikit.SectionHeading)
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12)).Children(func() {
					ui.Text(res.Primary).Style(s.FontSize(28), s.FontWeight(s.Bold), s.Grow(1))
					ui.PrimaryButton("Copy & Save").OnClick(cs.commitCurrent)
				})
				if res.IsInteger {
					uikit.RenderKVCard("Decimal", strconv.FormatInt(res.IntVal, 10), cs.copyWithToast)
					uikit.RenderKVCard("Hexadecimal", fmt.Sprintf("0x%X", uint64(res.IntVal)), cs.copyWithToast)
					uikit.RenderKVCard("Octal", fmt.Sprintf("0o%o", uint64(res.IntVal)), cs.copyWithToast)
					uikit.RenderKVCard("Binary", fmt.Sprintf("0b%b", uint64(res.IntVal)), cs.copyWithToast)
				} else {
					ui.Text(res.Secondary).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				}
			})
		} else {
			ui.Column().Style(uikit.CardBox).Children(func() {
				ui.Text("Examples").Style(uikit.SectionHeading)
				ui.Text("• Math:  (1920 * 1080) / 1e6   ·   sqrt(144) + sin(pi/2)").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Text("• Bitwise & Bases:  0xFF00 | 0x00AA   ·   1 << 16   ·   0b110101").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Text("• Units:  4096 mib to gib   ·   100 c to f   ·   2.5 km in ft").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
		}

		history := cs.tape.Get()
		if len(history) > 0 {
			ui.Text("Recent Tape").Style(uikit.SectionHeading)
			for _, item := range history {
				it := item
				uikit.RenderKVCard(it.Input, it.Primary, cs.copyWithToast)
			}
		}
	})
}

func (cs *calcSession) copyWithToast(v string) {
	if cs.ctx.CopyText != nil {
		cs.ctx.CopyText(v)
	}
	if cs.ctx.Toast != nil {
		cs.ctx.Toast("Copied " + v)
	}
}
