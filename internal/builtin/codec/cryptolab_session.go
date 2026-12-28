package codec

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/cryptolab"
)

const (
	cryptoTabBaker = 0
	cryptoTabJSON  = 1
	cryptoTabDiff  = 2
	cryptoTabHash  = 3
	cryptoTabJWT   = 4
	cryptoTabCodec = 5
	cryptoTabTools = 6
)

var defaultFavoriteOps = map[string]bool{
	"to_base64":                true,
	"from_base64":              true,
	"to_hex":                   true,
	"from_hex":                 true,
	"url_encode":               true,
	"url_decode":               true,
	"aes_encrypt":              true,
	"aes_decrypt":              true,
	"chacha20poly1305_encrypt": true,
	"chacha20poly1305_decrypt": true,
	"hash_digest":              true,
	"hash_all":                 true,
	"hmac_sign":                true,
	"pbkdf2_derive":            true,
	"argon2_derive":            true,
	"rsa_generate":             true,
	"ed25519_sign":             true,
	"jwt_decode":               true,
	"pem_cert_inspect":         true,
	"gzip_compress":            true,
	"gzip_decompress":          true,
	"uuid_token_generate":      true,
}

type recipeStepUI struct {
	ID         string
	OpID       string
	Disabled   *ui.Signal[bool]
	ParamSigs  map[string]*ui.Signal[string]
	BoolSigs   map[string]*ui.Signal[bool]
	TraceBadge *ui.Signal[string]
	TraceErr   *ui.Signal[string]
}

type cryptoWorkbenchSession struct {
	ctx       core.SessionContext
	activeTab *ui.Signal[int]
	codecSub  *ui.Signal[int] // 0: Base64, 1: URL
	toolsSub  *ui.Signal[int] // 0: Timestamp, 1: UUID/Token, 2: Regex

	jsonSess  *jsonSession
	diffSess  *diffSession
	hashSess  *hashSession
	jwtSess   *jwtSession
	b64Sess   *base64Session
	urlSess   *urlSession
	timeSess  *timeSession
	uuidSess  *uuidSession
	regexSess *regexSession

	opSearch       *ui.Signal[string]
	activeCategory *ui.Signal[string]
	favorites      *ui.Signal[map[string]bool]
	presetChoice   *ui.Signal[string]
	autoBake       *ui.Signal[bool]

	inputText     *ui.Signal[string]
	inputFormat   *ui.Signal[string] // "utf8" | "hex" | "base64" | "hexdump"
	outputViewTab *ui.Signal[string] // "utf8" | "hexdump" | "hex" | "base64" | "trace"
	outputText    *ui.Signal[string]
	outputHexdump *ui.Signal[string]
	outputHex     *ui.Signal[string]
	outputB64     *ui.Signal[string]
	traceText     *ui.Signal[string]
	bakeErr       *ui.Signal[string]
	inputStats    *ui.Signal[string]
	outputStats   *ui.Signal[string]

	stepsRev *ui.Signal[uint64]
	magicRev *ui.Signal[uint64]

	mu         sync.Mutex
	steps      []*recipeStepUI
	lastRawOut []byte
	magicList  []cryptolab.MagicSuggestion
	stepSeq    atomic.Uint64
	baking     bool
}

func newCryptoWorkbenchSession(ctx core.SessionContext) *cryptoWorkbenchSession {
	initialTab := cryptoTabBaker
	codecSub := 0
	toolsSub := 0
	var seedOp string

	switch ctx.FeatureCode {
	case "crypto.json", "codec.json":
		initialTab = cryptoTabJSON
	case "crypto.diff", "codec.diff":
		initialTab = cryptoTabDiff
	case "crypto.hash", "codec.hash":
		if len(ctx.Payload.Files) > 0 {
			initialTab = cryptoTabHash
		} else {
			seedOp = "hash_all"
		}
	case "crypto.jwt", "codec.jwt":
		seedOp = "jwt_decode"
	case "crypto.base64", "codec.base64":
		seedOp = "from_base64"
	case "crypto.url", "codec.url":
		initialTab = cryptoTabCodec
		codecSub = 1
	case "crypto.time", "codec.time":
		initialTab = cryptoTabTools
		toolsSub = 0
	case "crypto.uuid", "codec.uuid":
		initialTab = cryptoTabTools
		toolsSub = 1
	case "crypto.regex", "codec.regex":
		initialTab = cryptoTabTools
		toolsSub = 2
	}

	if seedOp == "" && initialTab == cryptoTabBaker {
		switch {
		case len(ctx.Payload.Files) == 2:
			initialTab = cryptoTabDiff
		case len(ctx.Payload.Files) == 1 && strings.HasSuffix(strings.ToLower(ctx.Payload.Files[0]), ".json"):
			initialTab = cryptoTabJSON
		case ctx.Payload.HasTag(core.PayloadJWT):
			seedOp = "jwt_decode"
		case ctx.Payload.HasTag(core.PayloadJSON):
			initialTab = cryptoTabJSON
		case ctx.Payload.HasTag(core.PayloadBase64):
			seedOp = "from_base64"
		}
	}

	initInput := ""
	if !ctx.Payload.IsEmpty() && strings.TrimSpace(ctx.Payload.Text) != "" && ctx.Payload.Text != ctx.Query {
		initInput = ctx.Payload.Text
	} else if len(ctx.Payload.Files) == 1 && initialTab == cryptoTabBaker {
		if data, err := os.ReadFile(ctx.Payload.Files[0]); err == nil && len(data) <= 4*1024*1024 {
			initInput = string(data)
		}
	}

	favCopy := make(map[string]bool, len(defaultFavoriteOps))
	for k, v := range defaultFavoriteOps {
		favCopy[k] = v
	}

	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set(i18n.T("搜索 83+ 密码学/编码算子 (如 AES, Argon2, RSA, JWT, Base64, Zstd)…", "Search 83+ crypto & encoding operations (AES, Argon2, RSA, JWT, Base64, Zstd)…"))
	}

	isolatedCtx := func() core.SessionContext {
		cp := ctx
		cp.SubInput = ui.NewSignal("")
		cp.SubPlaceholder = ui.NewSignal("")
		return cp
	}

	cw := &cryptoWorkbenchSession{
		ctx:            ctx,
		activeTab:      ui.NewSignal(initialTab),
		codecSub:       ui.NewSignal(codecSub),
		toolsSub:       ui.NewSignal(toolsSub),
		jsonSess:       newJSONSession(isolatedCtx()),
		diffSess:       newDiffSession(isolatedCtx()),
		hashSess:       newHashSession(isolatedCtx()),
		jwtSess:        newJWTSession(isolatedCtx()),
		b64Sess:        newBase64Session(isolatedCtx()),
		urlSess:        newURLSession(isolatedCtx()),
		timeSess:       newTimeSession(isolatedCtx()),
		uuidSess:       newUUIDSession(isolatedCtx()),
		regexSess:      newRegexSession(isolatedCtx()),
		opSearch:       ui.NewSignal(""),
		activeCategory: ui.NewSignal("all"),
		favorites:      ui.NewSignalFunc(favCopy, nil),
		presetChoice:   ui.NewSignal(""),
		autoBake:       ui.NewSignal(true),
		inputText:      ui.NewSignal(initInput),
		inputFormat:    ui.NewSignal("utf8"),
		outputViewTab:  ui.NewSignal("utf8"),
		outputText:     ui.NewSignal(""),
		outputHexdump:  ui.NewSignal(""),
		outputHex:      ui.NewSignal(""),
		outputB64:      ui.NewSignal(""),
		traceText:      ui.NewSignal(""),
		bakeErr:        ui.NewSignal(""),
		inputStats:     ui.NewSignal(fmt.Sprintf("%d B", len(initInput))),
		outputStats:    ui.NewSignal("0 B"),
		stepsRev:       ui.NewSignal[uint64](1),
		magicRev:       ui.NewSignal[uint64](1),
	}

	if cw.jsonSess != nil && cw.jsonSess.st != nil {
		cw.jsonSess.st.NoAutoClose = true
	}

	if seedOp != "" {
		cw.appendStep(seedOp, nil)
	}
	cw.refreshMagicAndBake()
	return cw
}

func (cw *cryptoWorkbenchSession) ManifestID() string   { return "crypto_workbench" }
func (cw *cryptoWorkbenchSession) FeatureCode() string  { return "crypto.workbench" }
func (cw *cryptoWorkbenchSession) Title() string        { return i18n.T("密码学与编码工作台", "Crypto & Encoding Workbench") }
func (cw *cryptoWorkbenchSession) Icon() *ui.SVG        { return uikit.IconCode }
func (cw *cryptoWorkbenchSession) PreferredWidth() int  { return 1200 }
func (cw *cryptoWorkbenchSession) PreferredHeight() int { return 680 }
func (cw *cryptoWorkbenchSession) Close()               {}

func (cw *cryptoWorkbenchSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "bake", Title: i18n.T("立即执行流水线配方 (Bake)", "Run Pipeline Recipe (Bake)"), Shortcut: "CmdOrCtrl+Enter", Run: cw.runBake},
		{ID: "invert", Title: i18n.T("一键反向逆推配方 (Invert)", "Invert Pipeline Recipe"), Run: cw.invertPipeline},
		{ID: "promote-out", Title: i18n.T("将输出提升为新输入", "Use Output as Input"), Run: cw.useOutputAsInput},
		{ID: "clear-recipe", Title: i18n.T("清空全部配方步骤", "Clear Recipe Pipeline"), Run: cw.clearPipeline},
		{ID: "copy-out", Title: i18n.T("复制当前输出结果", "Copy Active Output"), Run: cw.copyOutput},
		{ID: "tab-json", Title: i18n.T("切换至 JSON 工作台", "Switch to JSON Studio"), Run: func() { cw.activeTab.Set(cryptoTabJSON) }},
		{ID: "tab-diff", Title: i18n.T("切换至 Diff 对比器", "Switch to Diff Studio"), Run: func() { cw.activeTab.Set(cryptoTabDiff) }},
		{ID: "tab-hash", Title: i18n.T("切换至大文件哈希校验", "Switch to File Hash Studio"), Run: func() { cw.activeTab.Set(cryptoTabHash) }},
	}
}

func (cw *cryptoWorkbenchSession) appendStep(opID string, initParams map[string]string) {
	spec, ok := cryptolab.LookupOp(opID)
	if !ok {
		return
	}
	id := fmt.Sprintf("step-%d", cw.stepSeq.Add(1))
	st := &recipeStepUI{
		ID:         id,
		OpID:       opID,
		Disabled:   ui.NewSignal(false),
		ParamSigs:  map[string]*ui.Signal[string]{},
		BoolSigs:   map[string]*ui.Signal[bool]{},
		TraceBadge: ui.NewSignal(""),
		TraceErr:   ui.NewSignal(""),
	}
	for _, p := range spec.Params {
		val := p.Default
		if v, exists := initParams[p.Key]; exists {
			val = v
		}
		if p.Kind == cryptolab.ParamBool {
			bSig := ui.NewSignal(strings.EqualFold(val, "true") || val == "1")
			st.BoolSigs[p.Key] = bSig
		} else {
			sSig := ui.NewSignal(val)
			st.ParamSigs[p.Key] = sSig
		}
	}

	cw.mu.Lock()
	cw.steps = append(cw.steps, st)
	cw.mu.Unlock()
	cw.stepsRev.Set(cw.stepsRev.Peek() + 1)
	if cw.autoBake.Peek() {
		cw.runBake()
	}
}

func (cw *cryptoWorkbenchSession) applyRecipeSteps(steps []cryptolab.RecipeStep) {
	cw.mu.Lock()
	cw.steps = nil
	cw.mu.Unlock()
	for _, rs := range steps {
		cw.appendStep(rs.OpID, rs.Params)
	}
	cw.stepsRev.Set(cw.stepsRev.Peek() + 1)
	cw.runBake()
}

func (cw *cryptoWorkbenchSession) snapshotRecipeSteps() ([]cryptolab.RecipeStep, []*recipeStepUI) {
	cw.mu.Lock()
	uiList := slices.Clone(cw.steps)
	cw.mu.Unlock()

	out := make([]cryptolab.RecipeStep, 0, len(uiList))
	for _, st := range uiList {
		params := make(map[string]string, len(st.ParamSigs)+len(st.BoolSigs))
		for k, sig := range st.ParamSigs {
			params[k] = sig.Peek()
		}
		for k, bsig := range st.BoolSigs {
			if bsig.Peek() {
				params[k] = "true"
			} else {
				params[k] = "false"
			}
		}
		out = append(out, cryptolab.RecipeStep{
			ID:       st.ID,
			OpID:     st.OpID,
			Disabled: st.Disabled.Peek(),
			Params:   params,
		})
	}
	return out, uiList
}

func (cw *cryptoWorkbenchSession) decodeInputBytes() ([]byte, error) {
	raw := cw.inputText.Peek()
	switch cw.inputFormat.Peek() {
	case "hex":
		clean := strings.Map(func(r rune) rune {
			if r == ' ' || r == '\n' || r == '\r' || r == '\t' || r == ':' {
				return -1
			}
			return r
		}, raw)
		return hex.DecodeString(clean)
	case "base64":
		trimmed := strings.TrimSpace(raw)
		if b, err := base64.StdEncoding.DecodeString(trimmed); err == nil {
			return b, nil
		}
		if b, err := base64.RawStdEncoding.DecodeString(trimmed); err == nil {
			return b, nil
		}
		if b, err := base64.URLEncoding.DecodeString(trimmed); err == nil {
			return b, nil
		}
		return base64.RawURLEncoding.DecodeString(trimmed)
	case "hexdump":
		return cryptolab.DecodeHexMultiFormat([]byte(raw), "auto")
	default:
		return []byte(raw), nil
	}
}

func (cw *cryptoWorkbenchSession) refreshMagicAndBake() {
	inBytes, err := cw.decodeInputBytes()
	if err == nil {
		cw.inputStats.Set(fmt.Sprintf("%d B", len(inBytes)))
		sug := cryptolab.DetectMagic(inBytes)
		cw.mu.Lock()
		cw.magicList = sug
		cw.mu.Unlock()
		cw.magicRev.Set(cw.magicRev.Peek() + 1)
	}
	if cw.autoBake.Peek() {
		cw.runBake()
	}
}

func (cw *cryptoWorkbenchSession) runBake() {
	if cw.baking {
		return
	}
	cw.baking = true
	defer func() { cw.baking = false }()

	inBytes, err := cw.decodeInputBytes()
	if err != nil {
		cw.bakeErr.Set(i18n.T("输入格式解码失败: ", "Input format decode error: ") + err.Error())
		return
	}
	cw.inputStats.Set(fmt.Sprintf("%d B", len(inBytes)))

	recipe, uiSteps := cw.snapshotRecipeSteps()
	if len(recipe) == 0 {
		cw.mu.Lock()
		cw.lastRawOut = inBytes
		cw.mu.Unlock()
		cw.bakeErr.Set("")
		cw.populateOutputs(inBytes, 0, nil, 0)
		return
	}

	res, bakeErr := cryptolab.Bake(context.Background(), inBytes, recipe)
	traceByIdx := make(map[int]cryptolab.StepTrace, len(res.Traces))
	for _, tr := range res.Traces {
		traceByIdx[tr.StepIndex] = tr
	}
	for idx, st := range uiSteps {
		if st.Disabled.Peek() {
			st.TraceBadge.Set("SKIP")
			st.TraceErr.Set("")
			continue
		}
		if tr, ok := traceByIdx[idx]; ok {
			if tr.Err != "" {
				st.TraceBadge.Set("ERR")
				st.TraceErr.Set(tr.Err)
			} else {
				st.TraceBadge.Set(fmt.Sprintf("%dB · %.2fms", tr.OutputLen, float64(tr.DurationMicros)/1000.0))
				st.TraceErr.Set("")
			}
		} else {
			st.TraceBadge.Set("")
			st.TraceErr.Set("")
		}
	}

	if bakeErr != nil {
		cw.bakeErr.Set(bakeErr.Error())
	} else {
		cw.bakeErr.Set("")
	}

	cw.mu.Lock()
	cw.lastRawOut = res.Output
	cw.mu.Unlock()
	cw.populateOutputs(res.Output, res.EntropyBitsPerByte, res.Traces, res.TotalMicros)
}

func (cw *cryptoWorkbenchSession) populateOutputs(out []byte, entropy float64, traces []cryptolab.StepTrace, totalMicros int64) {
	cw.outputText.Set(string(out))
	cw.outputHex.Set(hex.EncodeToString(out))
	cw.outputB64.Set(base64.StdEncoding.EncodeToString(out))
	if len(out) <= 256*1024 {
		cw.outputHexdump.Set(string(cryptolab.FormatHexdump(out, "canonical", true)))
	} else {
		cw.outputHexdump.Set(string(cryptolab.FormatHexdump(out[:256*1024], "canonical", true)) + "\n... [truncated at 256 KiB]")
	}
	cw.outputStats.Set(fmt.Sprintf("%d B  ·  %.2f bits/B  ·  %.2f ms", len(out), entropy, float64(totalMicros)/1000.0))

	var tb strings.Builder
	for _, tr := range traces {
		status := "OK"
		if tr.Err != "" {
			status = "ERROR: " + tr.Err
		}
		fmt.Fprintf(&tb, "#%d [%s] %s  (-> %d B, %.2f ms)  %s\n",
			tr.StepIndex+1, tr.OpID, tr.OpName, tr.OutputLen, float64(tr.DurationMicros)/1000.0, status)
		if tr.OutputPreview != "" {
			fmt.Fprintf(&tb, "    Preview: %s\n", tr.OutputPreview)
		}
	}
	cw.traceText.Set(tb.String())
}

func (cw *cryptoWorkbenchSession) invertPipeline() {
	recipe, _ := cw.snapshotRecipeSteps()
	if len(recipe) == 0 {
		return
	}
	inv, allRev := cryptolab.InvertRecipe(recipe)
	cw.applyRecipeSteps(inv)
	if !allRev && cw.ctx.Toast != nil {
		cw.ctx.Toast(i18n.T("部分单向算子无法自动取逆，已保留原算子", "Non-reversible steps kept as-is"))
	} else if cw.ctx.Toast != nil {
		cw.ctx.Toast(i18n.T("已反向逆推流水线配方", "Inverted pipeline recipe"))
	}
}

func (cw *cryptoWorkbenchSession) clearPipeline() {
	cw.mu.Lock()
	cw.steps = nil
	cw.mu.Unlock()
	cw.stepsRev.Set(cw.stepsRev.Peek() + 1)
	cw.runBake()
}

func (cw *cryptoWorkbenchSession) moveStep(idx, delta int) {
	cw.mu.Lock()
	next := idx + delta
	if idx >= 0 && idx < len(cw.steps) && next >= 0 && next < len(cw.steps) {
		cw.steps[idx], cw.steps[next] = cw.steps[next], cw.steps[idx]
	}
	cw.mu.Unlock()
	cw.stepsRev.Set(cw.stepsRev.Peek() + 1)
	if cw.autoBake.Peek() {
		cw.runBake()
	}
}

func (cw *cryptoWorkbenchSession) removeStep(idx int) {
	cw.mu.Lock()
	if idx >= 0 && idx < len(cw.steps) {
		cw.steps = slices.Delete(cw.steps, idx, idx+1)
	}
	cw.mu.Unlock()
	cw.stepsRev.Set(cw.stepsRev.Peek() + 1)
	if cw.autoBake.Peek() {
		cw.runBake()
	}
}

func (cw *cryptoWorkbenchSession) useOutputAsInput() {
	cw.mu.Lock()
	raw := append([]byte(nil), cw.lastRawOut...)
	cw.mu.Unlock()
	cw.inputFormat.Set("utf8")
	cw.inputText.Set(string(raw))
	cw.refreshMagicAndBake()
}

func (cw *cryptoWorkbenchSession) activeOutputString() string {
	switch cw.outputViewTab.Peek() {
	case "hexdump":
		return cw.outputHexdump.Peek()
	case "hex":
		return cw.outputHex.Peek()
	case "base64":
		return cw.outputB64.Peek()
	case "trace":
		return cw.traceText.Peek()
	default:
		return cw.outputText.Peek()
	}
}

func (cw *cryptoWorkbenchSession) copyOutput() {
	out := cw.activeOutputString()
	if cw.ctx.CopyText != nil {
		cw.ctx.CopyText(out)
	}
	if cw.ctx.Toast != nil {
		cw.ctx.Toast(i18n.T("已复制输出结果", "Copied output to clipboard"))
	}
}

func (cw *cryptoWorkbenchSession) loadInputFromFile() {
	win := mygo.CurrentWindow()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: "Load Input File"})
		if err != nil || len(paths) == 0 {
			return
		}
		data, err := os.ReadFile(paths[0])
		if err != nil {
			return
		}
		if win != nil {
			win.Update(func() {
				cw.inputFormat.Set("utf8")
				cw.inputText.Set(string(data))
				cw.refreshMagicAndBake()
			})
		}
	}()
}

func (cw *cryptoWorkbenchSession) saveOutputToFile() {
	cw.mu.Lock()
	raw := append([]byte(nil), cw.lastRawOut...)
	cw.mu.Unlock()
	win := mygo.CurrentWindow()
	go func() {
		outPath, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: win, DefaultPath: "crypto-output.bin"})
		if err != nil || outPath == "" {
			return
		}
		_ = store.WriteFileAtomic(outPath, raw)
		if win != nil && cw.ctx.Toast != nil {
			win.Update(func() { cw.ctx.Toast(i18n.T("已保存至 ", "Saved to ") + outPath) })
		}
	}()
}

func (cw *cryptoWorkbenchSession) toggleFavorite(opID string) {
	cur := cw.favorites.Peek()
	next := make(map[string]bool, len(cur)+1)
	for k, v := range cur {
		if v {
			next[k] = true
		}
	}
	if next[opID] {
		delete(next, opID)
	} else {
		next[opID] = true
	}
	cw.favorites.Set(next)
}

func (cw *cryptoWorkbenchSession) Render() {
	ui.Shortcut(ui.Cmd, ui.KeyEnter, cw.runBake)

	if cw.ctx.SubInput != nil {
		uikit.WatchChange(cw.ctx.SubInput, func(v string) {
			cw.opSearch.Set(v)
		})
	}

	ui.Column().Style(uikit.PageFill).Children(func() {
		ui.Row().Style(uikit.ToolbarRow, s.Background(s.Palette.Surface)).Children(func() {
			ui.DynamicOn(i18n.LangSignal.Get, func(lang string) {
				if lang == "en-US" {
					ui.Segmented(
						cw.activeTab,
						"Pipeline Baker (83+ Ops)",
						"JSON Studio",
						"Diff Viewer",
						"File & Multi-Hash",
						"JWT Inspector",
						"Base64 / URL",
						"Time / UUID / Regex",
					).Label("Crypto Workbench Mode").Style(uikit.SquareControl)
				} else {
					ui.Segmented(
						cw.activeTab,
						"流水线配方 (83+ 算子)",
						"JSON 工作台",
						"文本 Diff",
						"文件与多哈希",
						"JWT 解析",
						"Base64 / URL",
						"时间戳 / UUID / 正则",
					).Label("Crypto Workbench Mode").Style(uikit.SquareControl)
				}
			})
		})
		ui.Divider()

		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Height(0)).Children(func() {
			ui.DynamicOn(cw.activeTab.Get, func(tab int) {
				switch tab {
				case cryptoTabJSON:
					cw.jsonSess.Render()
				case cryptoTabDiff:
					cw.diffSess.Render()
				case cryptoTabHash:
					cw.hashSess.Render()
				case cryptoTabJWT:
					cw.jwtSess.Render()
				case cryptoTabCodec:
					cw.renderQuickCodecSubStudio()
				case cryptoTabTools:
					cw.renderQuickToolsSubStudio()
				default:
					cw.renderPipelineBakerBody()
				}
			})
		})
	})
}

func (cw *cryptoWorkbenchSession) renderQuickCodecSubStudio() {
	ui.Column().Style(uikit.PageFill).Children(func() {
		ui.Row().Style(uikit.ToolbarRow).Children(func() {
			ui.DynamicOn(i18n.LangSignal.Get, func(lang string) {
				if lang == "en-US" {
					ui.Segmented(cw.codecSub, "Base64 Bidirectional", "URL & Query Parser").Label("Codec Mode").Style(uikit.SquareControl)
				} else {
					ui.Segmented(cw.codecSub, "Base64 双向编解码", "URL 编解码与参数表").Label("Codec Mode").Style(uikit.SquareControl)
				}
			})
		})
		ui.Divider()
		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Height(0)).Children(func() {
			ui.DynamicOn(cw.codecSub.Get, func(sub int) {
				if sub == 1 {
					cw.urlSess.Render()
				} else {
					cw.b64Sess.Render()
				}
			})
		})
	})
}

func (cw *cryptoWorkbenchSession) renderQuickToolsSubStudio() {
	ui.Column().Style(uikit.PageFill).Children(func() {
		ui.Row().Style(uikit.ToolbarRow).Children(func() {
			ui.DynamicOn(i18n.LangSignal.Get, func(lang string) {
				if lang == "en-US" {
					ui.Segmented(cw.toolsSub, "Unix Timestamp", "UUID / NanoID / Password", "Regex Live Tester").Label("Tools Mode").Style(uikit.SquareControl)
				} else {
					ui.Segmented(cw.toolsSub, "Unix 时间戳转换", "UUID / NanoID / 随机密码", "正则表达式实时测试").Label("Tools Mode").Style(uikit.SquareControl)
				}
			})
		})
		ui.Divider()
		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Height(0)).Children(func() {
			ui.DynamicOn(cw.toolsSub.Get, func(sub int) {
				switch sub {
				case 1:
					cw.uuidSess.Render()
				case 2:
					cw.regexSess.Render()
				default:
					cw.timeSess.Render()
				}
			})
		})
	})
}

func (cw *cryptoWorkbenchSession) renderPipelineBakerBody() {
	uikit.WatchChange(cw.inputText, func(_ string) { cw.refreshMagicAndBake() })
	uikit.WatchChange(cw.inputFormat, func(_ string) { cw.refreshMagicAndBake() })
	uikit.WatchChange(cw.presetChoice, func(id string) {
		if id == "" {
			return
		}
		for _, pr := range cryptolab.BuiltinPresets() {
			if pr.ID == id {
				if cw.inputText.Peek() == "" && pr.SampleInput != "" {
					cw.inputText.Set(pr.SampleInput)
				}
				cw.applyRecipeSteps(pr.Steps)
				break
			}
		}
	})

	ui.Row().Style(uikit.PageFill, s.Direction(s.Horizontal), s.Gap(0)).Children(func() {
		cw.renderPaletteColumn()
		uikit.VDivider()
		cw.renderRecipeColumn()
		uikit.VDivider()
		cw.renderIOColumn()
	})
}

func localizedCategoryLabel(cat cryptolab.CategoryID, zh bool) string {
	if !zh {
		switch cat {
		case cryptolab.CategoryFavorites:
			return "Favorites"
		case cryptolab.CategoryEncoding:
			return "Encoding"
		case cryptolab.CategorySymmetric:
			return "Symmetric Ciphers"
		case cryptolab.CategoryHash:
			return "Hash & MAC"
		case cryptolab.CategoryKDF:
			return "KDF & Passwords"
		case cryptolab.CategoryAsymmetric:
			return "Asymmetric & JWT"
		case cryptolab.CategoryCompression:
			return "Compression"
		case cryptolab.CategoryData:
			return "Data & Network"
		default:
			return string(cat)
		}
	}
	switch cat {
	case cryptolab.CategoryFavorites:
		return "常用收藏"
	case cryptolab.CategoryEncoding:
		return "编码转换 (Base/Hex/URL)"
	case cryptolab.CategorySymmetric:
		return "对称加解密 (AES/ChaCha)"
	case cryptolab.CategoryHash:
		return "哈希与消息认证 (SHA/HMAC)"
	case cryptolab.CategoryKDF:
		return "密钥派生 (Argon2/PBKDF2)"
	case cryptolab.CategoryAsymmetric:
		return "非对称、证书与 JWT"
	case cryptolab.CategoryCompression:
		return "压缩与解压 (Gzip/Zstd)"
	case cryptolab.CategoryData:
		return "数据、熵分析与令牌生成"
	default:
		return string(cat)
	}
}

func (cw *cryptoWorkbenchSession) renderPaletteColumn() {
	ui.Column().Style(
		s.Width(248),
		s.Height(s.Fill),
		s.NoShrink(true),
		s.Background(s.Palette.Surface),
		s.Gap(0),
	).Children(func() {
		ui.Column().Style(s.Padding(8), s.Gap(6), s.Width(s.Fill)).Children(func() {
			ui.TextInput(cw.opSearch).
				Placeholder(i18n.TFunc("检索算子名称或描述…", "Filter operations…")).
				Label("Operation search").
				Style(uikit.SquareInput, s.Width(s.Fill), s.FontSize(12))

			catValues := []string{"all"}
			for _, c := range cryptolab.Categories() {
				catValues = append(catValues, string(c.ID))
			}
			ui.SelectNamed(cw.activeCategory, catValues, func(v string) string {
				zh := i18n.IsZH()
				if v == "all" {
					if zh {
						return "全部分类 (83 项算子)"
					}
					return "All Categories (83 Ops)"
				}
				return localizedCategoryLabel(cryptolab.CategoryID(v), zh)
			}).Label("Operation category").Style(uikit.SquareControl, s.Width(s.Fill))

			presets := cryptolab.BuiltinPresets()
			presetIDs := make([]string, 0, len(presets)+1)
			presetNames := make(map[string]string, len(presets))
			presetIDs = append(presetIDs, "")
			for _, pr := range presets {
				presetIDs = append(presetIDs, pr.ID)
				presetNames[pr.ID] = pr.Name
			}
			ui.SelectNamed(cw.presetChoice, presetIDs, func(id string) string {
				if id == "" {
					return i18n.T("一键载入典型密码学配方…", "Load Built-in Recipe Preset…")
				}
				return presetNames[id]
			}).Label("Recipe preset").Style(uikit.SquareControl, s.Width(s.Fill))
		})
		ui.Divider()

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Height(0), s.Padding(6)).Children(func() {
			ui.Dynamic(func() {
				q := strings.ToLower(strings.TrimSpace(cw.opSearch.Get()))
				cat := cw.activeCategory.Get()
				favs := cw.favorites.Get()
				allOps := cryptolab.Catalog()

				for _, op := range allOps {
					if cat == string(cryptolab.CategoryFavorites) && !favs[op.ID] {
						continue
					} else if cat != "all" && cat != string(cryptolab.CategoryFavorites) && string(op.Category) != cat {
						continue
					}
					if q != "" {
						hay := strings.ToLower(op.ID + " " + op.Name + " " + op.Summary)
						if !strings.Contains(hay, q) {
							continue
						}
					}
					opCopy := op
					isFav := favs[opCopy.ID]
					ui.Row().Style(
						s.Direction(s.Horizontal),
						s.Width(s.Fill),
						s.Align(s.Center),
						s.Gap(4),
						s.Padding(2, 0),
					).Children(func() {
						ui.ButtonBase().
							Label(opCopy.Name).
							Style(uikit.SquareControl, s.Grow(1)).
							OnClick(func() { cw.appendStep(opCopy.ID, nil) }).
							Children(func() {
								ui.Column().Style(
									s.Width(s.Fill),
									s.Padding(5, 8),
									s.Gap(2),
									s.Radius(0),
									s.BorderWidth(1),
									s.BorderColor(s.Palette.Border),
									s.Background(s.Palette.Background),
									s.Hover(s.Background(s.Palette.SurfaceHover), s.BorderColor(s.Palette.Accent)),
								).Children(func() {
									ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Width(s.Fill)).Children(func() {
										ui.Text(opCopy.Name).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.Grow(1), s.SingleLine(true))
										ui.Text("+").Style(s.Font("monospace"), s.FontSize(12), s.TextColor(s.Palette.Accent))
									})
									ui.Text(opCopy.Summary).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
								})
							})

						star := "☆"
						if isFav {
							star = "★"
						}
						ui.Button(star).Label("Favorite " + opCopy.Name).Style(uikit.SquareControl, s.Width(26), s.Padding(0)).OnClick(func() {
							cw.toggleFavorite(opCopy.ID)
						})
					})
				}
			})
		})
	})
}

func (cw *cryptoWorkbenchSession) renderRecipeColumn() {
	ui.Column().Style(
		s.Width(336),
		s.Height(s.Fill),
		s.NoShrink(true),
		s.Gap(0),
	).Children(func() {
		ui.Row().Style(uikit.ToolbarRow).Children(func() {
			ui.Text(i18n.TFunc("配方步骤", "Recipe")).Style(s.FontSize(12.5), s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Dynamic(func() {
				uikit.ToggleSwitch(cw.autoBake, "Auto Bake", i18n.T("实时", "Auto"), func(on bool) {
					if on {
						cw.runBake()
					}
				})
			})
			uikit.PrimaryButtonSM(i18n.TFunc("执行", "Bake"), cw.runBake)
			uikit.SecondaryButtonSM(i18n.TFunc("取逆", "Invert"), cw.invertPipeline)
			uikit.SecondaryButtonSM(i18n.TFunc("清空", "Clear"), cw.clearPipeline)
		})
		ui.Divider()

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Height(0), s.Padding(8)).Children(func() {
			ui.Dynamic(func() {
				_ = cw.stepsRev.Get()
				cw.mu.Lock()
				stepsSnap := slices.Clone(cw.steps)
				cw.mu.Unlock()

				if len(stepsSnap) == 0 {
					ui.Column().Style(
						uikit.CardBox,
						s.Width(s.Fill),
						s.Padding(16),
						s.Gap(6),
					).Children(func() {
						ui.Text(i18n.TFunc("尚未添加密码学/编码算子", "Recipe Pipeline Is Empty")).Style(s.FontSize(12.5), s.FontWeight(s.Semibold))
						ui.Text(i18n.TFunc(
							"点击左侧任意算子（如 AES-GCM、Argon2、RSA、Base64、JWT、Gzip）即可串联多步转换流水线；支持一键取逆解密。",
							"Click any operation on the left to chain transformations, or load a preset.",
						)).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
					})
					return
				}

				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					for i, step := range stepsSnap {
						cw.renderStepCard(i, len(stepsSnap), step)
					}
				})
			})
		})
	})
}

func (cw *cryptoWorkbenchSession) renderStepCard(idx, total int, st *recipeStepUI) {
	spec, ok := cryptolab.LookupOp(st.OpID)
	if !ok {
		return
	}
	idxCopy := idx
	stCopy := st

	for _, sig := range stCopy.ParamSigs {
		uikit.WatchChange(sig, func(_ string) {
			if cw.autoBake.Peek() {
				cw.runBake()
			}
		})
	}

	ui.Column().Style(
		uikit.CardBox,
		s.Width(s.Fill),
		s.Padding(8, 10),
		s.Gap(6),
	).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Width(s.Fill)).Children(func() {
			ui.Text(fmt.Sprintf("#%d %s", idxCopy+1, spec.Name)).
				Style(s.FontSize(12), s.FontWeight(s.Bold), s.Grow(1), s.SingleLine(true))

			ui.Text(func() string { return stCopy.TraceBadge.Get() }).
				Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.Accent))

			if idxCopy > 0 {
				uikit.SecondaryButtonSM("↑", func() { cw.moveStep(idxCopy, -1) })
			}
			if idxCopy+1 < total {
				uikit.SecondaryButtonSM("↓", func() { cw.moveStep(idxCopy, 1) })
			}
			uikit.SecondaryButtonSM(func() string {
				if stCopy.Disabled.Get() {
					return i18n.T("启用", "On")
				}
				return i18n.T("停用", "Skip")
			}, func() {
				stCopy.Disabled.Set(!stCopy.Disabled.Peek())
				if cw.autoBake.Peek() {
					cw.runBake()
				}
			})
			uikit.DangerButtonSM("×", func() { cw.removeStep(idxCopy) })
		})

		if len(spec.Params) > 0 {
			ui.Dynamic(func() {
				curVals := make(map[string]string, len(stCopy.ParamSigs)+len(stCopy.BoolSigs))
				for k, sig := range stCopy.ParamSigs {
					curVals[k] = sig.Get()
				}
				for k, bsig := range stCopy.BoolSigs {
					if bsig.Get() {
						curVals[k] = "true"
					} else {
						curVals[k] = "false"
					}
				}

				for _, p := range spec.Params {
					if !p.VisibleFor(curVals) {
						continue
					}
					pCopy := p
					switch pCopy.Kind {
					case cryptolab.ParamBool:
						bsig := stCopy.BoolSigs[pCopy.Key]
						if bsig != nil {
							uikit.ToggleSwitch(bsig, pCopy.Label, pCopy.Label, func(_ bool) {
								if cw.autoBake.Peek() {
									cw.runBake()
								}
							})
						}
					case cryptolab.ParamSelect:
						ssig := stCopy.ParamSigs[pCopy.Key]
						if ssig != nil {
							optVals := make([]string, 0, len(pCopy.Options))
							optLabels := make(map[string]string, len(pCopy.Options))
							for _, o := range pCopy.Options {
								optVals = append(optVals, o.Value)
								optLabels[o.Value] = o.Label
							}
							ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
								ui.Text(pCopy.Label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Width(84), s.SingleLine(true))
								ui.SelectNamed(ssig, optVals, func(v string) string {
									if lbl, ok := optLabels[v]; ok && lbl != "" {
										return lbl
									}
									return v
								}).Label(pCopy.Label).Style(uikit.SquareControl, s.Grow(1))
							})
						}
					default:
						ssig := stCopy.ParamSigs[pCopy.Key]
						if ssig != nil {
							ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
								ui.Text(pCopy.Label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Width(84), s.SingleLine(true))
								inp := ui.TextInput(ssig).Placeholder(pCopy.Placeholder)
								if pCopy.Kind == cryptolab.ParamSecret {
									inp.Password(true)
								}
								inp.Label(pCopy.Label).Style(uikit.SquareInput, s.Grow(1), s.Font("monospace"), s.FontSize(11.5))
							})
						}
					}
				}
			})
		}

		ui.Dynamic(func() {
			if errStr := stCopy.TraceErr.Get(); errStr != "" {
				ui.Text(errStr).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
			}
		})
	})
}

func (cw *cryptoWorkbenchSession) renderIOColumn() {
	ui.Column().Style(s.Grow(1), s.Width(0), s.Height(s.Fill), s.Gap(0)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(0), s.Padding(8, 10), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
				ui.Text(i18n.TFunc("输入数据 (Input)", "Input")).Style(s.FontSize(12.5), s.FontWeight(s.Bold))
				ui.Text(func() string { return cw.inputStats.Get() }).
					Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Spacer()
				ui.SelectNamed(cw.inputFormat, []string{"utf8", "hex", "base64", "hexdump"}, func(v string) string {
					switch v {
					case "hex":
						return "Hex"
					case "base64":
						return "Base64"
					case "hexdump":
						return "Hexdump"
					default:
						return "UTF-8"
					}
				}).Label("Input format").Style(uikit.SquareControl, s.Width(104))
				uikit.SecondaryButtonSM(i18n.TFunc("粘贴", "Paste"), func() {
					if txt := mygo.Clipboard.ReadText(); txt != "" {
						cw.inputText.Set(txt)
					}
				})
				uikit.SecondaryButtonSM(i18n.TFunc("加载文件…", "File…"), cw.loadInputFromFile)
				uikit.SecondaryButtonSM(i18n.TFunc("清空", "Clear"), func() {
					cw.inputText.Set("")
				})
			})

			ui.Dynamic(func() {
				_ = cw.magicRev.Get()
				cw.mu.Lock()
				sugList := slices.Clone(cw.magicList)
				cw.mu.Unlock()
				if len(sugList) == 0 {
					return
				}
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Wrap(true), s.Width(s.Fill)).Children(func() {
					ui.Text(i18n.TFunc("智能识别:", "Magic Detect:")).
						Style(s.FontSize(11), s.TextColor(s.Palette.Accent), s.FontWeight(s.Semibold))
					for i, sg := range sugList {
						if i >= 3 {
							break
						}
						sgCopy := sg
						uikit.SecondaryButtonSM(sgCopy.Label, func() {
							cw.applyRecipeSteps(sgCopy.Steps)
						})
					}
				})
			})

			ui.TextArea(cw.inputText).
				Label("Pipeline Input").
				Placeholder(i18n.TFunc("在此输入或粘贴明文、密文、Base64、Hexdump、JWT、PEM 证书…", "Type or paste plaintext, ciphertext, Base64, Hexdump, JWT, PEM certificate…")).
				Style(uikit.SquareInput, s.Grow(1), s.Width(s.Fill), s.Height(0), s.Font("monospace"), s.FontSize(12))
		})

		ui.Divider()

		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(0), s.Padding(8, 10), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
				ui.Text(i18n.TFunc("输出结果 (Output)", "Output")).Style(s.FontSize(12.5), s.FontWeight(s.Bold))
				ui.Text(func() string { return cw.outputStats.Get() }).
					Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.Accent))
				ui.Spacer()
				ui.SelectNamed(cw.outputViewTab, []string{"utf8", "hexdump", "hex", "base64", "trace"}, func(v string) string {
					switch v {
					case "hexdump":
						return "Hexdump"
					case "hex":
						return "Hex"
					case "base64":
						return "Base64"
					case "trace":
						return i18n.T("执行轨迹", "Trace")
					default:
						return "UTF-8"
					}
				}).Label("Output format").Style(uikit.SquareControl, s.Width(108))
				uikit.SecondaryButtonSM(i18n.TFunc("↑ 设为输入", "↑ To Input"), cw.useOutputAsInput)
				uikit.SecondaryButtonSM(i18n.TFunc("保存…", "Save…"), cw.saveOutputToFile)
				uikit.PrimaryButtonSM(i18n.TFunc("复制", "Copy"), cw.copyOutput)
			})

			ui.Dynamic(func() {
				if bErr := cw.bakeErr.Get(); bErr != "" {
					ui.Text(bErr).Style(s.FontSize(11.5), s.TextColor(s.Palette.Danger))
				}
			})

			ui.Dynamic(func() {
				view := cw.outputViewTab.Get()
				var activeSig *ui.Signal[string]
				switch view {
				case "hexdump":
					activeSig = cw.outputHexdump
				case "hex":
					activeSig = cw.outputHex
				case "base64":
					activeSig = cw.outputB64
				case "trace":
					activeSig = cw.traceText
				default:
					activeSig = cw.outputText
				}
				ui.TextArea(activeSig).
					ReadOnly(true).
					Label("Pipeline Output").
					Style(uikit.SquareInput, s.Grow(1), s.Width(s.Fill), s.Height(0), s.Font("monospace"), s.FontSize(12))
			})
		})
	})
}
