package codec

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/cryptolab"
	"github.com/scriptk1d/nothing/button"
	"github.com/scriptk1d/nothing/desktop"
	"github.com/scriptk1d/nothing/dialog"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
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

var localizedOpNamesZH = map[string]string{
	// Encoding (20)
	"to_base64":        "Base64 编码 (To Base64)",
	"from_base64":      "Base64 解码 (From Base64)",
	"to_base32":        "Base32 编码 (To Base32)",
	"from_base32":      "Base32 解码 (From Base32)",
	"to_base58":        "Base58 编码 (To Base58)",
	"from_base58":      "Base58 解码 (From Base58)",
	"to_ascii85":       "ASCII85 编码 (To ASCII85)",
	"from_ascii85":     "ASCII85 解码 (From ASCII85)",
	"to_hex":           "Hex 十六进制编码 (To Hex)",
	"from_hex":         "Hex 十六进制解码 (From Hex)",
	"to_binary":        "二进制比特串编码 (To Binary)",
	"from_binary":      "二进制比特串解码 (From Binary)",
	"url_encode":       "URL 百分号编码 (URL Encode)",
	"url_decode":       "URL 百分号解码 (URL Decode)",
	"html_encode":      "HTML 实体编码 (HTML Encode)",
	"html_decode":      "HTML 实体解码 (HTML Decode)",
	"unicode_escape":   "Unicode \\uXXXX 转义",
	"unicode_unescape": "Unicode \\uXXXX 反转义",
	"punycode_encode":  "Punycode 国际化域名编码",
	"punycode_decode":  "Punycode 国际化域名解码",

	// Symmetric (22)
	"aes_encrypt":              "AES 对称加密 (GCM / CBC / CTR)",
	"aes_decrypt":              "AES 对称解密 (GCM / CBC / CTR)",
	"chacha20poly1305_encrypt": "ChaCha20-Poly1305 认证加密",
	"chacha20poly1305_decrypt": "ChaCha20-Poly1305 认证解密",
	"chacha20_stream":          "ChaCha20 流密码加解密",
	"des_encrypt":              "DES 对称加密",
	"des_decrypt":              "DES 对称解密",
	"triple_des_encrypt":       "3DES (Triple-DES) 加密",
	"triple_des_decrypt":       "3DES (Triple-DES) 解密",
	"blowfish_encrypt":         "Blowfish 对称加密",
	"blowfish_decrypt":         "Blowfish 对称解密",
	"twofish_encrypt":          "Twofish 对称加密",
	"twofish_decrypt":          "Twofish 对称解密",
	"cast5_encrypt":            "CAST5 对称加密",
	"cast5_decrypt":            "CAST5 对称解密",
	"xtea_encrypt":             "XTEA 分组加密",
	"xtea_decrypt":             "XTEA 分组解密",
	"rc4_stream":               "RC4 流密码变换",
	"salsa20_stream":           "Salsa20 流密码变换",
	"xor_cipher":               "XOR 异或加解密",
	"xor_bruteforce":           "XOR 单字节暴力破译",
	"rot_caesar":               "ROT13 / 凯撒移位 / ROT47",

	// Hash & MAC (4)
	"hash_digest": "单算法哈希摘要 (SHA2 / SHA3 / BLAKE)",
	"hash_all":    "全算法哈希矩阵 (MD5 / SHA / BLAKE3)",
	"hmac_sign":   "HMAC 消息认证码计算与校验",
	"checksum":    "CRC32 / CRC64 / Adler-32 校验和",

	// KDF (6)
	"pbkdf2_derive": "PBKDF2 密钥派生",
	"argon2_derive": "Argon2id / Argon2d 密钥派生",
	"scrypt_derive": "scrypt 密钥派生",
	"hkdf_derive":   "HKDF 密钥扩展派生",
	"bcrypt_hash":   "bcrypt 密码哈希生成",
	"bcrypt_verify": "bcrypt 密码哈希校验",

	// Asymmetric & Tokens (13)
	"rsa_generate":     "RSA 密钥对生成 (PEM)",
	"rsa_encrypt":      "RSA 公钥加密 (OAEP / PKCS1v15)",
	"rsa_decrypt":      "RSA 私钥解密 (OAEP / PKCS1v15)",
	"rsa_sign":         "RSA 私钥签名 (SHA-256)",
	"rsa_verify":       "RSA 公钥验签 (SHA-256)",
	"ed25519_sign":     "Ed25519 私钥签名与密钥生成",
	"ed25519_verify":   "Ed25519 公钥验签",
	"ecdsa_sign":       "ECDSA 椭圆曲线签名 (P-256 / P-384)",
	"ecdsa_verify":     "ECDSA 椭圆曲线验签 (P-256 / P-384)",
	"x25519_ecdh":      "X25519 ECDH 共享密钥协商",
	"jwt_decode":       "JWT 令牌解析与签名校验",
	"jwt_sign":         "JWT 令牌签发 (HS256 / RS256 / EdDSA)",
	"pem_cert_inspect": "PEM / X.509 证书 / SSH 密钥深度解析",

	// Compression (8)
	"gzip_compress":      "Gzip 压缩",
	"gzip_decompress":    "Gzip 解压",
	"zlib_compress":      "Zlib 压缩",
	"zlib_decompress":    "Zlib 解压",
	"deflate_compress":   "Raw Deflate 压缩",
	"deflate_decompress": "Raw Deflate 解压",
	"zstd_compress":      "Zstandard (Zstd) 压缩",
	"zstd_decompress":    "Zstandard (Zstd) 解压",

	// Data & Generators (10)
	"json_beautify":       "JSON 格式化美化",
	"json_minify":         "JSON 单行压缩",
	"to_hexdump":          "生成标准 Hexdump 视图",
	"from_hexdump":        "解析 Hexdump 还原字节",
	"timestamp_convert":   "Unix 时间戳与日期双向转换",
	"cidr_calc":           "CIDR 子网掩码与网段计算",
	"entropy_analyze":     "香农信息熵与字节分布分析",
	"regex_process":       "正则表达式提取与替换",
	"byte_transform":      "字节序反转 / 大小写 / 行排序变换",
	"uuid_token_generate": "UUID v4/v7 · NanoID · 随机令牌生成",
}

func categorySortRank(cat cryptolab.CategoryID) int {
	switch cat {
	case cryptolab.CategoryEncoding:
		return 1
	case cryptolab.CategorySymmetric:
		return 2
	case cryptolab.CategoryHash:
		return 3
	case cryptolab.CategoryKDF:
		return 4
	case cryptolab.CategoryAsymmetric:
		return 5
	case cryptolab.CategoryCompression:
		return 6
	case cryptolab.CategoryData:
		return 7
	default:
		return 8
	}
}

func orderedCatalogOps() []cryptolab.OpSpec {
	ops := slices.Clone(cryptolab.Catalog())
	slices.SortStableFunc(ops, func(a, b cryptolab.OpSpec) int {
		ra, rb := categorySortRank(a.Category), categorySortRank(b.Category)
		if ra != rb {
			return ra - rb
		}
		return 0
	})
	return ops
}

func displayOpName(op cryptolab.OpSpec, zh bool) string {
	if zh {
		if loc, ok := localizedOpNamesZH[op.ID]; ok && loc != "" {
			return loc
		}
	}
	return op.Name
}

type savedCustomRecipe struct {
	ID    string                 `json:"id"`
	Name  string                 `json:"name"`
	Steps []cryptolab.RecipeStep `json:"steps"`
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
	ctx         core.SessionContext
	activeTab   *ui.Signal[int]
	codecSub    *ui.Signal[int] // 0: Base64, 1: URL
	toolsSub    *ui.Signal[int] // 0: Timestamp, 1: UUID/Token, 2: Regex
	confirmCtrl *uikit.ConfirmController

	jsonSess  *jsonSession
	diffSess  *diffSession
	hashSess  *hashSession
	jwtSess   *jwtSession
	b64Sess   *base64Session
	urlSess   *urlSession
	timeSess  *timeSession
	uuidSess  *uuidSession
	regexSess *regexSession

	paletteOpen    *ui.Signal[bool]
	opSearch       *ui.Signal[string]
	activeCategory *ui.Signal[string]
	favorites      *ui.Signal[map[string]bool]
	presetChoice   *ui.Signal[string]
	showSaveRecipe *ui.Signal[bool]
	saveRecipeName *ui.Signal[string]
	recipesRev     *ui.Signal[uint64]
	autoBake       *ui.Signal[bool]
	bakingSig      *ui.Signal[bool]
	hasOutputSig   *ui.Signal[bool]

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

	mu               sync.Mutex
	steps            []*recipeStepUI
	customRecipes    []savedCustomRecipe
	lastRawOut       []byte
	rawInOverride    []byte
	rawInDisplaySnap string
	magicList        []cryptolab.MagicSuggestion
	stepSeq          atomic.Uint64
	baking           bool
	bakeGen          uint64
	bakeCancel       context.CancelFunc
}

func customRecipesFilePath() string {
	if custom := strings.TrimSpace(os.Getenv("MYL4UNCHER_DATA_DIR")); custom != "" {
		return filepath.Join(custom, "crypto_recipes.json")
	}
	if dir, err := desktop.App.Path(desktop.PathUserData); err == nil && dir != "" {
		return filepath.Join(dir, "crypto_recipes.json")
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		return filepath.Join(cfgDir, "myL4uncher", "crypto_recipes.json")
	}
	return ""
}

func loadSavedCustomRecipes() []savedCustomRecipe {
	p := customRecipesFilePath()
	if p == "" {
		return nil
	}
	raw, err := os.ReadFile(p)
	if err != nil || len(raw) == 0 {
		return nil
	}
	var list []savedCustomRecipe
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil
	}
	return list
}

func persistSavedCustomRecipes(list []savedCustomRecipe) {
	p := customRecipesFilePath()
	if p == "" {
		return
	}
	if raw, err := json.MarshalIndent(list, "", "  "); err == nil {
		_ = store.WriteFileAtomic(p, raw)
	}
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

	var initRawFile []byte
	initInput := ""
	if !ctx.Payload.IsEmpty() && strings.TrimSpace(ctx.Payload.Text) != "" && ctx.Payload.Text != ctx.Query {
		initInput = ctx.Payload.Text
	} else if len(ctx.Payload.Files) == 1 && initialTab == cryptoTabBaker {
		if data, err := os.ReadFile(ctx.Payload.Files[0]); err == nil && len(data) <= 8*1024*1024 {
			initRawFile = data
		}
	}

	favCopy := make(map[string]bool, len(defaultFavoriteOps))
	for k, v := range defaultFavoriteOps {
		favCopy[k] = v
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
		confirmCtrl:    uikit.NewConfirmController(),
		jsonSess:       newJSONSession(isolatedCtx()),
		diffSess:       newDiffSession(isolatedCtx()),
		hashSess:       newHashSession(isolatedCtx()),
		jwtSess:        newJWTSession(isolatedCtx()),
		b64Sess:        newBase64Session(isolatedCtx()),
		urlSess:        newURLSession(isolatedCtx()),
		timeSess:       newTimeSession(isolatedCtx()),
		uuidSess:       newUUIDSession(isolatedCtx()),
		regexSess:      newRegexSession(isolatedCtx()),
		paletteOpen:    ui.NewSignal(true),
		opSearch:       ui.NewSignal(""),
		activeCategory: ui.NewSignal("all"),
		favorites:      ui.NewSignalFunc(favCopy, nil),
		presetChoice:   ui.NewSignal(""),
		showSaveRecipe: ui.NewSignal(false),
		saveRecipeName: ui.NewSignal(""),
		recipesRev:     ui.NewSignal[uint64](1),
		autoBake:       ui.NewSignal(true),
		bakingSig:      ui.NewSignal(false),
		hasOutputSig:   ui.NewSignal(len(initInput) > 0 || len(initRawFile) > 0),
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
		customRecipes:  loadSavedCustomRecipes(),
	}

	if cw.jsonSess != nil && cw.jsonSess.st != nil {
		cw.jsonSess.st.NoAutoClose = true
	}
	if len(initRawFile) > 0 {
		cw.setRawInputBytes(initRawFile)
	}
	if seedOp != "" {
		cw.appendStep(seedOp, nil)
	}
	cw.refreshMagicAndBake()
	return cw
}

func (cw *cryptoWorkbenchSession) ManifestID() string  { return "crypto_workbench" }
func (cw *cryptoWorkbenchSession) FeatureCode() string { return "crypto.workbench" }
func (cw *cryptoWorkbenchSession) Title() string {
	return i18n.T("密码学与编码工作台", "Crypto & Encoding Workbench")
}
func (cw *cryptoWorkbenchSession) Icon() *ui.SVG                 { return uikit.IconCode }
func (cw *cryptoWorkbenchSession) PreferredWidth() int           { return 1240 }
func (cw *cryptoWorkbenchSession) PreferredHeight() int          { return 700 }
func (cw *cryptoWorkbenchSession) HideDetachedSearchInput() bool { return true }
func (cw *cryptoWorkbenchSession) Close() {
	cw.cancelActiveBake(false)
	if cw.hashSess != nil {
		cw.hashSess.Close()
	}
}

func (cw *cryptoWorkbenchSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "bake", Title: i18n.T("立即执行流水线配方 (Bake)", "Run Pipeline Recipe (Bake)"), Shortcut: "CmdOrCtrl+Enter", Run: cw.runBake},
		{ID: "invert", Title: i18n.T("一键反向逆推配方 (Invert)", "Invert Pipeline Recipe"), Run: cw.invertPipeline},
		{ID: "swap-io", Title: i18n.T("无损互换输入与输出数据", "Swap Input and Output"), Run: cw.swapInputAndOutput},
		{ID: "clear-recipe", Title: i18n.T("清空全部配方步骤", "Clear Recipe Pipeline"), Destructive: true, Run: cw.clearPipeline},
		{ID: "copy-out", Title: i18n.T("复制当前输出结果", "Copy Active Output"), Run: cw.copyOutput},
		{ID: "tab-json", Title: i18n.T("切换至 JSON 工作台", "Switch to JSON Studio"), Run: func() { cw.activeTab.Set(cryptoTabJSON) }},
		{ID: "tab-diff", Title: i18n.T("切换至 Diff 对比器", "Switch to Diff Studio"), Run: func() { cw.activeTab.Set(cryptoTabDiff) }},
		{ID: "tab-hash", Title: i18n.T("切换至大文件哈希校验", "Switch to File Hash Studio"), Run: func() { cw.activeTab.Set(cryptoTabHash) }},
	}
}

func isPrintableUTF8(b []byte) bool {
	for _, c := range b {
		if c < 0x20 && c != '\n' && c != '\r' && c != '\t' {
			return false
		}
	}
	return strings.ToValidUTF8(string(b), "\ufffd") == string(b)
}

func formatDisplayBytes(raw []byte, format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "hex":
		return hex.EncodeToString(raw)
	case "base64":
		return base64.StdEncoding.EncodeToString(raw)
	case "hexdump":
		return string(cryptolab.FormatHexdump(raw, "canonical", false))
	default:
		if len(raw) == 0 {
			return ""
		}
		if !bytes.ContainsRune(raw, 0) && isPrintableUTF8(raw) {
			return string(raw)
		}
		return cryptolab.FormatBinaryTextPreview(raw, 65536)
	}
}

func (cw *cryptoWorkbenchSession) setRawInputBytes(b []byte) {
	if len(b) == 0 {
		cw.mu.Lock()
		cw.rawInOverride = nil
		cw.rawInDisplaySnap = ""
		cw.mu.Unlock()
		cw.inputText.Set("")
		cw.inputStats.Set("0 B")
		return
	}
	inFmt := cw.inputFormat.Peek()
	if inFmt != "" && inFmt != "utf8" {
		formatted := formatDisplayBytes(b, inFmt)
		cw.mu.Lock()
		cw.rawInOverride = append([]byte(nil), b...)
		cw.rawInDisplaySnap = formatted
		cw.mu.Unlock()
		cw.inputText.Set(formatted)
		cw.inputStats.Set(fmt.Sprintf("%d B", len(b)))
		return
	}
	if !bytes.ContainsRune(b, 0) && isPrintableUTF8(b) {
		cw.mu.Lock()
		cw.rawInOverride = nil
		cw.rawInDisplaySnap = ""
		cw.mu.Unlock()
		cw.inputText.Set(string(b))
		cw.inputStats.Set(fmt.Sprintf("%d B", len(b)))
		return
	}
	disp := cryptolab.FormatBinaryTextPreview(b, 65536)
	cw.mu.Lock()
	cw.rawInOverride = append([]byte(nil), b...)
	cw.rawInDisplaySnap = disp
	cw.mu.Unlock()
	cw.inputText.Set(disp)
	cw.inputStats.Set(fmt.Sprintf("%d B", len(b)))
}

func (cw *cryptoWorkbenchSession) buildVisualStep(opID string, initParams map[string]string, disabled bool) (*recipeStepUI, bool) {
	spec, ok := cryptolab.LookupOp(opID)
	if !ok {
		return nil, false
	}
	id := fmt.Sprintf("step-%d", cw.stepSeq.Add(1))
	st := &recipeStepUI{
		ID:         id,
		OpID:       opID,
		Disabled:   ui.NewSignal(disabled),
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
			st.BoolSigs[p.Key] = ui.NewSignal(strings.EqualFold(val, "true") || val == "1")
		} else {
			st.ParamSigs[p.Key] = ui.NewSignal(val)
		}
	}
	return st, true
}

func (cw *cryptoWorkbenchSession) appendStep(opID string, initParams map[string]string) {
	st, ok := cw.buildVisualStep(opID, initParams, false)
	if !ok {
		return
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
	vis := make([]*recipeStepUI, 0, len(steps))
	for _, rs := range steps {
		if st, ok := cw.buildVisualStep(rs.OpID, rs.Params, rs.Disabled); ok {
			vis = append(vis, st)
		}
	}
	cw.mu.Lock()
	cw.steps = vis
	cw.mu.Unlock()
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
	cw.mu.Lock()
	if len(cw.rawInOverride) > 0 && raw == cw.rawInDisplaySnap {
		cp := append([]byte(nil), cw.rawInOverride...)
		cw.mu.Unlock()
		return cp, nil
	}
	cw.rawInOverride = nil
	cw.rawInDisplaySnap = ""
	cw.mu.Unlock()

	switch cw.inputFormat.Peek() {
	case "hex":
		if strings.TrimSpace(raw) == "" {
			return []byte{}, nil
		}
		return cryptolab.DecodeHexMultiFormat([]byte(raw), "raw")
	case "base64":
		cleaned := strings.Map(func(r rune) rune {
			if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
				return -1
			}
			return r
		}, raw)
		if cleaned == "" {
			return []byte{}, nil
		}
		if b, err := base64.StdEncoding.DecodeString(cleaned); err == nil {
			return b, nil
		}
		if b, err := base64.RawStdEncoding.DecodeString(cleaned); err == nil {
			return b, nil
		}
		if b, err := base64.URLEncoding.DecodeString(cleaned); err == nil {
			return b, nil
		}
		return base64.RawURLEncoding.DecodeString(cleaned)
	case "hexdump":
		if strings.TrimSpace(raw) == "" {
			return []byte{}, nil
		}
		return cryptolab.DecodeHexMultiFormat([]byte(raw), "hexdump")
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

func (cw *cryptoWorkbenchSession) cancelActiveBake(reportCanceled bool) {
	cw.mu.Lock()
	cancel := cw.bakeCancel
	cw.bakeCancel = nil
	cw.bakeGen++
	cw.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	cw.bakingSig.Set(false)
	if reportCanceled {
		cw.bakeErr.Set(i18n.T("已取消当前流水线执行", "Pipeline execution canceled"))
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
		cw.cancelActiveBake(false)
		cw.mu.Lock()
		cw.lastRawOut = inBytes
		cw.mu.Unlock()
		cw.bakeErr.Set("")
		cw.populateOutputs(inBytes, 0, nil, 0)
		return
	}

	applyResult := func(res cryptolab.BakeResult, bakeErr error) {
		cw.bakingSig.Set(false)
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

	win := desktop.CurrentWindow()
	if win == nil {
		res, bakeErr := cryptolab.Bake(context.Background(), inBytes, recipe)
		applyResult(res, bakeErr)
		return
	}

	cw.mu.Lock()
	if cw.bakeCancel != nil {
		cw.bakeCancel()
	}
	cw.bakeGen++
	myGen := cw.bakeGen
	bakeCtx, cancel := context.WithCancel(context.Background())
	cw.bakeCancel = cancel
	cw.mu.Unlock()

	cw.bakingSig.Set(true)
	go func() {
		defer cancel()
		res, bakeErr := cryptolab.Bake(bakeCtx, inBytes, recipe)
		if errors.Is(bakeCtx.Err(), context.Canceled) {
			return
		}
		win.Update(func() {
			cw.mu.Lock()
			stale := myGen != cw.bakeGen
			cw.mu.Unlock()
			if stale {
				return
			}
			applyResult(res, bakeErr)
		})
	}()
}

func (cw *cryptoWorkbenchSession) populateOutputs(out []byte, entropy float64, traces []cryptolab.StepTrace, totalMicros int64) {
	cw.hasOutputSig.Set(len(out) > 0 || len(traces) > 0)
	cw.outputText.Set(formatDisplayBytes(out, "utf8"))
	cw.outputHex.Set(hex.EncodeToString(out))
	cw.outputB64.Set(base64.StdEncoding.EncodeToString(out))
	if len(out) <= 64*1024 {
		cw.outputHexdump.Set(string(cryptolab.FormatHexdump(out, "canonical", true)))
	} else {
		cw.outputHexdump.Set(string(cryptolab.FormatHexdump(out[:64*1024], "canonical", true)) + "\n... [truncated at 64 KiB; use Save to export all bytes]")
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
	prevSteps, _ := cw.snapshotRecipeSteps()
	if len(prevSteps) == 0 {
		return
	}
	prevPreset := cw.presetChoice.Peek()
	cw.mu.Lock()
	cw.steps = nil
	cw.mu.Unlock()
	cw.presetChoice.Set("")
	cw.stepsRev.Set(cw.stepsRev.Peek() + 1)
	cw.runBake()

	cw.ctx.NotifyUndo(
		fmt.Sprintf(i18n.T("已清空 %d 个流水线步骤", "Cleared %d pipeline steps"), len(prevSteps)),
		i18n.T("撤销", "Undo"),
		func() {
			cw.presetChoice.Set(prevPreset)
			cw.applyRecipeSteps(prevSteps)
		},
	)
}

func (cw *cryptoWorkbenchSession) moveStep(idx, delta int) {
	cw.mu.Lock()
	target := idx + delta
	if idx < 0 || idx >= len(cw.steps) || target < 0 || target >= len(cw.steps) {
		cw.mu.Unlock()
		return
	}
	cw.steps[idx], cw.steps[target] = cw.steps[target], cw.steps[idx]
	cw.mu.Unlock()
	cw.stepsRev.Set(cw.stepsRev.Peek() + 1)
	if cw.autoBake.Peek() {
		cw.runBake()
	}
}

func (cw *cryptoWorkbenchSession) removeStep(idx int) {
	prevSteps, _ := cw.snapshotRecipeSteps()
	if idx < 0 || idx >= len(prevSteps) {
		return
	}
	removedOpID := prevSteps[idx].OpID
	removedName := removedOpID
	if spec, ok := cryptolab.LookupOp(removedOpID); ok {
		removedName = displayOpName(spec, i18n.PeekZH())
	}

	cw.mu.Lock()
	if idx >= 0 && idx < len(cw.steps) {
		cw.steps = slices.Delete(cw.steps, idx, idx+1)
	}
	cw.mu.Unlock()
	cw.stepsRev.Set(cw.stepsRev.Peek() + 1)
	if cw.autoBake.Peek() {
		cw.runBake()
	}

	cw.ctx.NotifyUndo(
		i18n.T("已移除步骤: ", "Removed step: ")+removedName,
		i18n.T("撤销", "Undo"),
		func() {
			cw.applyRecipeSteps(prevSteps)
		},
	)
}

func (cw *cryptoWorkbenchSession) swapStepPair(idx int, pairOpID string) {
	snap, _ := cw.snapshotRecipeSteps()
	if idx < 0 || idx >= len(snap) || pairOpID == "" {
		return
	}
	snap[idx].OpID = pairOpID
	cw.applyRecipeSteps(snap)
}

func (cw *cryptoWorkbenchSession) useOutputAsInput() {
	cw.mu.Lock()
	raw := append([]byte(nil), cw.lastRawOut...)
	cw.mu.Unlock()
	if len(raw) == 0 {
		return
	}
	if !bytes.ContainsRune(raw, 0) && isPrintableUTF8(raw) {
		cw.inputFormat.Set("utf8")
		cw.setRawInputBytes(raw)
	} else {
		cw.inputFormat.Set("hex")
		cw.setRawInputBytes(raw)
	}
	cw.refreshMagicAndBake()
}

func (cw *cryptoWorkbenchSession) swapInputAndOutput() {
	inBytes, err := cw.decodeInputBytes()
	if err != nil {
		cw.bakeErr.Set(err.Error())
		return
	}
	cw.mu.Lock()
	outBytes := append([]byte(nil), cw.lastRawOut...)
	cw.lastRawOut = append([]byte(nil), inBytes...)
	cw.mu.Unlock()

	if len(outBytes) > 0 && (bytes.ContainsRune(outBytes, 0) || !isPrintableUTF8(outBytes)) {
		cw.inputFormat.Set("hex")
	} else {
		cw.inputFormat.Set("utf8")
	}
	cw.setRawInputBytes(outBytes)
	cw.populateOutputs(inBytes, 0, nil, 0)
	cw.bakeErr.Set("")
}

func (cw *cryptoWorkbenchSession) copyOutput() {
	var text string
	switch cw.outputViewTab.Peek() {
	case "hexdump":
		text = cw.outputHexdump.Peek()
	case "hex":
		text = cw.outputHex.Peek()
	case "base64":
		text = cw.outputB64.Peek()
	case "trace":
		text = cw.traceText.Peek()
	default:
		text = cw.outputText.Peek()
	}
	if text == "" {
		return
	}
	if cw.ctx.CopyText != nil {
		cw.ctx.CopyText(text)
	}
	if cw.ctx.Toast != nil {
		cw.ctx.Toast(i18n.T("已复制输出结果", "Copied output to clipboard"))
	}
}

func (cw *cryptoWorkbenchSession) loadInputFromFile() {
	win := desktop.CurrentWindow()
	go func() {
		paths, err := desktop.Dialog.Open(desktop.OpenDialogOptions{Parent: win, Title: "Load Input File"})
		if err != nil || len(paths) == 0 {
			return
		}
		info, err := os.Stat(paths[0])
		if err != nil {
			if win != nil {
				win.Update(func() { cw.bakeErr.Set(err.Error()) })
			}
			return
		}
		if info.Size() > 8*1024*1024 {
			if win != nil {
				win.Update(func() {
					cw.bakeErr.Set(i18n.T("文件超过 8 MiB 交互处理上限，请切换至“文件与多哈希”分页校验大文件", "File exceeds 8 MiB interactive cap; use File & Multi-Hash tab for large files"))
				})
			}
			return
		}
		data, err := os.ReadFile(paths[0])
		if err != nil {
			if win != nil {
				win.Update(func() { cw.bakeErr.Set(err.Error()) })
			}
			return
		}
		if win != nil {
			win.Update(func() {
				cw.inputFormat.Set("utf8")
				cw.setRawInputBytes(data)
				cw.refreshMagicAndBake()
			})
		}
	}()
}

func (cw *cryptoWorkbenchSession) saveOutputToFile() {
	cw.mu.Lock()
	raw := append([]byte(nil), cw.lastRawOut...)
	cw.mu.Unlock()
	win := desktop.CurrentWindow()
	go func() {
		outPath, err := desktop.Dialog.Save(desktop.SaveDialogOptions{Parent: win, DefaultPath: "crypto-output.bin"})
		if err != nil || outPath == "" {
			return
		}
		if wErr := store.WriteFileAtomic(outPath, raw); wErr != nil {
			if win != nil {
				win.Update(func() { cw.ctx.NotifyError(i18n.T("保存失败: ", "Save failed: ") + wErr.Error()) })
			}
			return
		}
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

func (cw *cryptoWorkbenchSession) saveCurrentCustomRecipe() {
	name := strings.TrimSpace(cw.saveRecipeName.Peek())
	if name == "" {
		return
	}
	steps, _ := cw.snapshotRecipeSteps()
	if len(steps) == 0 {
		cw.ctx.NotifyError(i18n.T("请先添加至少一个算子再保存配方", "Add at least one step before saving a recipe"))
		return
	}
	rec := savedCustomRecipe{
		ID:    fmt.Sprintf("custom-%d", time.Now().UnixNano()),
		Name:  name,
		Steps: steps,
	}
	cw.mu.Lock()
	cw.customRecipes = append(cw.customRecipes, rec)
	snap := slices.Clone(cw.customRecipes)
	cw.mu.Unlock()
	persistSavedCustomRecipes(snap)
	cw.saveRecipeName.Set("")
	cw.showSaveRecipe.Set(false)
	cw.recipesRev.Set(cw.recipesRev.Peek() + 1)
	cw.presetChoice.Set("custom:" + rec.ID)
	if cw.ctx.Toast != nil {
		cw.ctx.Toast(i18n.T("已保存自定义配方: ", "Saved custom recipe: ") + name)
	}
}

func (cw *cryptoWorkbenchSession) requestDeleteSelectedCustomRecipe() {
	sel := cw.presetChoice.Peek()
	if !strings.HasPrefix(sel, "custom:") {
		return
	}
	cid := strings.TrimPrefix(sel, "custom:")
	cw.mu.Lock()
	var found *savedCustomRecipe
	for i := range cw.customRecipes {
		if cw.customRecipes[i].ID == cid {
			cp := cw.customRecipes[i]
			found = &cp
			break
		}
	}
	cw.mu.Unlock()
	if found == nil {
		return
	}
	recCopy := *found
	cw.confirmCtrl.Ask(uikit.ConfirmRequest{
		Title:        i18n.T("删除自定义配方预设", "Delete Custom Recipe Preset"),
		Message:      fmt.Sprintf(i18n.T("确定要删除已保存的配方预设“%s”吗？", "Delete saved custom recipe \"%s\"?"), recCopy.Name),
		Impact:       i18n.T("将从自定义预设列表中移除该配方（当前流水线中的步骤不会被清空，且可通过通知一键撤销）。", "Removes this preset from your saved recipes without clearing the active pipeline. Undoable via toast."),
		Severity:     dialog.SeverityDanger,
		ConfirmLabel: i18n.T("删除预设", "Delete Preset"),
		OnConfirm: func() {
			cw.mu.Lock()
			cw.customRecipes = slices.DeleteFunc(cw.customRecipes, func(r savedCustomRecipe) bool { return r.ID == recCopy.ID })
			snap := slices.Clone(cw.customRecipes)
			cw.mu.Unlock()
			persistSavedCustomRecipes(snap)
			cw.presetChoice.Set("")
			cw.recipesRev.Set(cw.recipesRev.Peek() + 1)
			cw.ctx.NotifyUndo(
				i18n.T("已删除自定义配方: ", "Deleted custom recipe: ")+recCopy.Name,
				i18n.T("撤销", "Undo"),
				func() {
					cw.mu.Lock()
					cw.customRecipes = append(cw.customRecipes, recCopy)
					restored := slices.Clone(cw.customRecipes)
					cw.mu.Unlock()
					persistSavedCustomRecipes(restored)
					cw.recipesRev.Set(cw.recipesRev.Peek() + 1)
					cw.presetChoice.Set("custom:" + recCopy.ID)
				},
			)
		},
	})
}

func (cw *cryptoWorkbenchSession) Render() {
	ui.Shortcut(ui.Cmd, ui.KeyEnter, cw.runBake)
	cw.confirmCtrl.Mount()

	if cw.ctx.SubInput != nil {
		uikit.WatchChange(cw.ctx.SubInput, func(v string) {
			cw.opSearch.Set(v)
		})
	}

	ui.Column().Style(uikit.PageFill).Children(func() {
		ui.Row().Style(uikit.ToolbarRow, s.Background(s.Palette.Surface), s.Wrap(true)).Children(func() {
			ui.Show(func() bool { return cw.activeTab.Get() == cryptoTabBaker }, func() {
				ui.Dynamic(func() {
					open := cw.paletteOpen.Get()
					uikit.ChipButton(i18n.T("算子目录", "Catalog"), i18n.T("展开/收起左侧 83 项算子面板", "Toggle operation catalog"), open, func() {
						cw.paletteOpen.Set(!cw.paletteOpen.Peek())
					})
				})
			})

			ui.DynamicOn(i18n.LangSignal.Get, func(lang string) {
				if lang == "en-US" {
					ui.Segmented(
						cw.activeTab,
						"Pipeline Baker (83 Ops)",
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
						"流水线配方 (83 算子)",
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
	uikit.WatchChange(cw.inputFormat, func(_ string) {
		cw.mu.Lock()
		cw.rawInOverride = nil
		cw.rawInDisplaySnap = ""
		cw.mu.Unlock()
		cw.refreshMagicAndBake()
	})
	uikit.WatchChange(cw.presetChoice, func(sel string) {
		if sel == "" {
			return
		}
		if strings.HasPrefix(sel, "builtin:") {
			pid := strings.TrimPrefix(sel, "builtin:")
			for _, pr := range cryptolab.BuiltinPresets() {
				if pr.ID == pid {
					if strings.TrimSpace(cw.inputText.Peek()) == "" && pr.SampleInput != "" {
						cw.inputText.Set(pr.SampleInput)
					}
					cw.applyRecipeSteps(pr.Steps)
					break
				}
			}
		} else if strings.HasPrefix(sel, "custom:") {
			cid := strings.TrimPrefix(sel, "custom:")
			cw.mu.Lock()
			customs := slices.Clone(cw.customRecipes)
			cw.mu.Unlock()
			for _, cr := range customs {
				if cr.ID == cid {
					cw.applyRecipeSteps(cr.Steps)
					break
				}
			}
		}
	})

	ui.Row().Style(uikit.PageFill, s.Direction(s.Horizontal), s.Gap(0)).Children(func() {
		ui.Show(cw.paletteOpen.Get, func() {
			cw.renderPaletteColumn()
			uikit.VDivider()
		})
		cw.renderRecipeColumn()
		uikit.VDivider()
		cw.renderIOColumn()
	})
}

func shortCategoryChipLabel(cat cryptolab.CategoryID, zh bool) string {
	if !zh {
		switch cat {
		case cryptolab.CategoryFavorites:
			return "★ Fav"
		case cryptolab.CategoryEncoding:
			return "Encode"
		case cryptolab.CategorySymmetric:
			return "Cipher"
		case cryptolab.CategoryHash:
			return "Hash"
		case cryptolab.CategoryKDF:
			return "KDF"
		case cryptolab.CategoryAsymmetric:
			return "PKI/JWT"
		case cryptolab.CategoryCompression:
			return "Compress"
		case cryptolab.CategoryData:
			return "Data"
		default:
			return string(cat)
		}
	}
	switch cat {
	case cryptolab.CategoryFavorites:
		return "★ 常用"
	case cryptolab.CategoryEncoding:
		return "编码"
	case cryptolab.CategorySymmetric:
		return "对称加密"
	case cryptolab.CategoryHash:
		return "哈希/MAC"
	case cryptolab.CategoryKDF:
		return "KDF派生"
	case cryptolab.CategoryAsymmetric:
		return "非对称/JWT"
	case cryptolab.CategoryCompression:
		return "压缩"
	case cryptolab.CategoryData:
		return "数据/令牌"
	default:
		return string(cat)
	}
}

func (cw *cryptoWorkbenchSession) renderPaletteColumn() {
	ui.Column().Style(
		s.Width(276),
		s.Height(s.Fill),
		s.NoShrink(true),
		s.Background(s.Palette.Surface),
		s.Gap(0),
	).Children(func() {
		ui.Column().Style(s.Padding(8), s.Gap(6), s.Width(s.Fill)).Children(func() {
			uikit.SearchInput(cw.opSearch, i18n.TFunc("搜索算子 (AES / Base64 / 加密 / 哈希 / JWT)…", "Search 83 operations (AES, Base64, Hash, JWT)…"), nil)

			ui.Dynamic(func() {
				zh := i18n.IsZH()
				curCat := cw.activeCategory.Get()
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(4), s.Wrap(true), s.Width(s.Fill)).Children(func() {
					allLbl := "All (83)"
					if zh {
						allLbl = "全部 (83)"
					}
					uikit.ChipButton(allLbl, "", curCat == "all", func() { cw.activeCategory.Set("all") })
					for _, c := range cryptolab.Categories() {
						cID := string(c.ID)
						uikit.ChipButton(shortCategoryChipLabel(c.ID, zh), "", curCat == cID, func() {
							cw.activeCategory.Set(cID)
						})
					}
				})
			})
		})
		ui.Divider()

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Height(0), s.Padding(6, 8)).Children(func() {
			ui.Dynamic(func() {
				zh := i18n.IsZH()
				q := strings.ToLower(strings.TrimSpace(cw.opSearch.Get()))
				cat := cw.activeCategory.Get()
				favs := cw.favorites.Get()
				allOps := orderedCatalogOps()

				var matchedOps []cryptolab.OpSpec
				for _, op := range allOps {
					if cat == string(cryptolab.CategoryFavorites) && !favs[op.ID] {
						continue
					} else if cat != "all" && cat != string(cryptolab.CategoryFavorites) && string(op.Category) != cat {
						continue
					}
					dispName := displayOpName(op, zh)
					if q != "" {
						normSep := strings.NewReplacer("-", " ", "_", " ", "/", " ", "(", " ", ")", " ")
						qTokens := strings.Fields(normSep.Replace(q))
						hay := normSep.Replace(strings.ToLower(op.ID + " " + op.Name + " " + dispName + " " + op.Summary))
						matched := true
						for _, tok := range qTokens {
							if !strings.Contains(hay, tok) {
								matched = false
								break
							}
						}
						if !matched {
							continue
						}
					}
					matchedOps = append(matchedOps, op)
				}

				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					if q != "" || cat != "all" {
						ui.Row().Style(
							s.Direction(s.Horizontal),
							s.Align(s.Center),
							s.Gap(6),
							s.Padding(4, 8),
							s.Width(s.Fill),
							s.Background(s.Palette.Background),
							s.BorderWidth(1),
							s.BorderColor(s.Palette.Border),
						).Children(func() {
							ui.Text(fmt.Sprintf(i18n.T("显示 %d / %d 项算子", "Showing %d of %d ops"), len(matchedOps), len(allOps))).
								Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.SingleLine(true))
							uikit.SecondaryButtonSM(i18n.T("重置", "Reset"), func() {
								cw.opSearch.Set("")
								cw.activeCategory.Set("all")
								if cw.ctx.SubInput != nil {
									cw.ctx.SubInput.Set("")
								}
							})
						})
					}

					for _, op := range matchedOps {
						opCopy := op
						dispName := displayOpName(opCopy, zh)
						isFav := favs[opCopy.ID]
						star := "☆"
						starCol := s.Palette.TextMuted
						if isFav {
							star = "★"
							starCol = s.Hex("#f59e0b")
						}

						ui.Column().ContextMenu(func(m *ui.Menu) {
							uikit.StyleMenu(m)
							m.Item(i18n.T("添加到流水线配方", "Add to Pipeline Recipe")).OnClick(func() {
								cw.appendStep(opCopy.ID, nil)
							})
							if isFav {
								m.Item(i18n.T("取消收藏此算子", "Remove from Favorites")).OnClick(func() {
									cw.toggleFavorite(opCopy.ID)
								})
							} else {
								m.Item(i18n.T("收藏此算子", "Add to Favorites")).OnClick(func() {
									cw.toggleFavorite(opCopy.ID)
								})
							}
							if cw.ctx.CopyText != nil {
								m.Separator()
								m.Item(i18n.T("复制算子名称", "Copy Operation Name")).OnClick(func() {
									cw.ctx.CopyText(dispName)
								})
							}
						}).Style(
							s.Width(s.Fill),
							s.Padding(6, 8),
							s.Gap(2),
							s.Radius(0),
							s.BorderWidth(1),
							s.BorderColor(s.Palette.Border),
							s.Background(s.Palette.Background),
							s.Hover(s.Background(s.Palette.SurfaceHover), s.BorderColor(s.Palette.Accent)),
						).Children(func() {
							ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Width(s.Fill)).Children(func() {
								ui.ButtonBase().
									Focusable().
									Label(dispName).
									OnClick(func() { cw.appendStep(opCopy.ID, nil) }).
									Style(uikit.SquareControl, s.Grow(1), s.MinWidth(0), s.Height(24), s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorPointer)).
									Children(func() {
										ui.Text(dispName).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.SingleLine(true), s.Overflow(s.Clip))
									})

								// 24x24 minimum hit targets for Favorite and Add icon controls (UI4)
								ui.ButtonBase().
									Focusable().
									Label("Favorite "+opCopy.Name).
									Tooltip(i18n.T("收藏 / 取消收藏算子", "Toggle favorite")).
									OnClick(func() { cw.toggleFavorite(opCopy.ID) }).
									Style(
										s.Width(24),
										s.Height(24),
										s.Radius(0),
										s.Align(s.Center),
										s.Justify(s.Center),
										s.Hover(s.Background(s.Palette.Surface)),
										s.Cursor(s.CursorPointer),
										s.NoShrink(true),
									).
									Children(func() {
										ui.Text(star).Style(s.FontSize(12.5), s.TextColor(starCol))
									})

								ui.ButtonBase().
									Focusable().
									Label("Add "+opCopy.Name).
									Tooltip(i18n.T("添加到流水线", "Add to pipeline")).
									OnClick(func() { cw.appendStep(opCopy.ID, nil) }).
									Style(
										s.Width(24),
										s.Height(24),
										s.Radius(0),
										s.Align(s.Center),
										s.Justify(s.Center),
										s.Hover(s.Background(s.Palette.Surface)),
										s.Cursor(s.CursorPointer),
										s.NoShrink(true),
									).
									Children(func() {
										ui.Text("+").Style(s.Font("monospace"), s.FontSize(13.5), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
									})
							})

							ui.Row().OnClick(func() {
								cw.appendStep(opCopy.ID, nil)
							}).Style(s.Width(s.Fill), s.Cursor(s.CursorPointer)).Children(func() {
								ui.Text(opCopy.Summary).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Overflow(s.Clip))
							})
						})
					}

					if len(matchedOps) == 0 {
						ui.Text(i18n.TFunc("未找到匹配的算子", "No matching operations")).
							Style(s.Padding(12, 4), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
					}
				})
			})
		})
	})
}

func (cw *cryptoWorkbenchSession) renderRecipeColumn() {
	ui.Column().Style(
		s.Width(374),
		s.Height(s.Fill),
		s.NoShrink(true),
		s.Gap(0),
	).Children(func() {
		// Row 1: Preset selector & recipe save/delete triggers
		ui.Row().Style(s.Direction(s.Horizontal), s.Padding(7, 8), s.Gap(6), s.Align(s.Center), s.Width(s.Fill), s.Background(s.Palette.Surface)).Children(func() {
			ui.Dynamic(func() {
				_ = cw.recipesRev.Get()
				_ = i18n.LangSignal.Get()
				builtins := cryptolab.BuiltinPresets()
				cw.mu.Lock()
				customs := slices.Clone(cw.customRecipes)
				cw.mu.Unlock()

				opts := make([]string, 0, 1+len(builtins)+len(customs))
				labels := make(map[string]string, 1+len(builtins)+len(customs))
				opts = append(opts, "")
				labels[""] = i18n.T("载入典型密码学配方预设…", "Load Recipe Preset…")
				for _, cr := range customs {
					id := "custom:" + cr.ID
					opts = append(opts, id)
					labels[id] = "★ " + cr.Name
				}
				for _, pr := range builtins {
					id := "builtin:" + pr.ID
					opts = append(opts, id)
					labels[id] = pr.Name
				}
				ui.SelectNamed(cw.presetChoice, opts, func(v string) string {
					return labels[v]
				}).Label("Recipe preset").Style(uikit.SquareControl, s.Grow(1), s.MinWidth(0))
			})

			ui.Show(func() bool { return strings.HasPrefix(cw.presetChoice.Get(), "custom:") }, func() {
				uikit.DangerButtonSM(i18n.TFunc("删预设", "Del"), cw.requestDeleteSelectedCustomRecipe)
			})

			uikit.SecondaryButtonSM(i18n.TFunc("存为配方", "Save"), func() {
				cw.showSaveRecipe.Set(!cw.showSaveRecipe.Peek())
			})
		})

		ui.Show(cw.showSaveRecipe.Get, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Padding(4, 8, 7, 8), s.Gap(6), s.Align(s.Center), s.Width(s.Fill), s.Background(s.Palette.Surface)).Children(func() {
				ui.TextInput(cw.saveRecipeName).
					Placeholder(i18n.TFunc("自定义配方名称…", "Custom recipe name…")).
					OnSubmit(cw.saveCurrentCustomRecipe).
					Label("Custom recipe name").
					Style(uikit.SquareInput, s.Grow(1), s.FontSize(12))
				uikit.PrimaryButtonSM(i18n.TFunc("保存", "OK"), cw.saveCurrentCustomRecipe)
				uikit.SecondaryButtonSM(i18n.TFunc("取消", "Cancel"), func() { cw.showSaveRecipe.Set(false) })
			})
		})
		ui.Divider()

		// Row 2: Pipeline Step Count + Auto-Run + Bake / Cancel / Invert / Clear
		ui.Row().Style(s.Direction(s.Horizontal), s.Padding(7, 8), s.Gap(6), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			ui.Text(func() string {
				_ = cw.stepsRev.Get()
				cw.mu.Lock()
				cnt := len(cw.steps)
				cw.mu.Unlock()
				return fmt.Sprintf(i18n.T("流水线步骤 (%d)", "Pipeline (%d)"), cnt)
			}).Style(s.FontSize(12), s.FontWeight(s.Bold), s.SingleLine(true))

			ui.Spacer()

			uikit.ToggleSwitch(cw.autoBake, "Auto Bake", i18n.T("自动", "Auto"), func(on bool) {
				if on {
					cw.runBake()
				}
			})

			ui.Dynamic(func() {
				_ = cw.stepsRev.Get()
				busy := cw.bakingSig.Get()
				cw.mu.Lock()
				cnt := len(cw.steps)
				cw.mu.Unlock()
				emptyPipe := cnt == 0
				emptyReason := i18n.T("请先从左侧目录添加至少一个流水线步骤", "Add at least one operation to the pipeline first")

				uikit.Button(button.Options{
					Label:          i18n.T("执行", "Bake"),
					Variant:        button.VariantPrimary,
					Size:           button.SizeSM,
					Loading:        busy,
					LoadingLabel:   i18n.T("执行中…", "Baking…"),
					LoadingTooltip: i18n.T("正在后台运行密码学流水线配方…", "Running cryptographic recipe pipeline…"),
					OnClick:        cw.runBake,
				})
				if busy {
					uikit.DangerButtonSM(i18n.T("取消", "Cancel"), func() {
						cw.cancelActiveBake(true)
					})
				}
				uikit.Button(button.Options{
					Label:          i18n.T("取逆", "Invert"),
					Variant:        button.VariantSecondary,
					Size:           button.SizeSM,
					Disabled:       emptyPipe || busy,
					DisabledReason: emptyReason,
					OnClick:        cw.invertPipeline,
				})
				uikit.Button(button.Options{
					Label:          i18n.T("清空", "Clear"),
					Variant:        button.VariantSecondary,
					Size:           button.SizeSM,
					Disabled:       emptyPipe || busy,
					DisabledReason: emptyReason,
					OnClick:        cw.clearPipeline,
				})
			})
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
						ui.Text(i18n.TFunc("尚未添加流水线步骤", "Pipeline Is Empty")).Style(s.FontSize(12.5), s.FontWeight(s.Semibold))
						ui.Text(i18n.TFunc(
							"点击左侧算子（如 Base64、AES-GCM、ChaCha20、Argon2id、SHA-256、JWT、Gzip）或上方预设即可串联多步处理流水线；所有可逆算子均支持一键 ⇄ 切换正逆操作与整条配方取逆解密。",
							"Click any operation on the left or pick a preset above to chain steps. Reversible steps support 1-click ⇄ swap and full pipeline inversion.",
						)).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.45))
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

	pairedFormatSpecs := make(map[string]cryptolab.ParamSpec)
	consumedFormatKeys := make(map[string]bool)
	for _, sp := range spec.Params {
		if sp.Kind == cryptolab.ParamSelect && strings.HasSuffix(sp.Key, "_format") {
			baseKey := strings.TrimSuffix(sp.Key, "_format")
			for _, other := range spec.Params {
				if other.Key == baseKey && other.Kind != cryptolab.ParamSelect && other.Kind != cryptolab.ParamBool {
					pairedFormatSpecs[baseKey] = sp
					consumedFormatKeys[sp.Key] = true
					break
				}
			}
		}
	}

	ui.Column().ContextMenu(func(m *ui.Menu) {
		uikit.StyleMenu(m)
		if spec.ReversiblePairID != "" {
			pairID := spec.ReversiblePairID
			m.Item(i18n.T("切换正/逆操作 (⇄)", "Swap Reversible Pair (⇄)")).OnClick(func() {
				cw.swapStepPair(idxCopy, pairID)
			})
		}
		m.Item(i18n.T("复制当前步骤副本", "Duplicate Step")).OnClick(func() {
			paramsCopy := make(map[string]string, len(stCopy.ParamSigs)+len(stCopy.BoolSigs))
			for k, sig := range stCopy.ParamSigs {
				paramsCopy[k] = sig.Peek()
			}
			for k, bsig := range stCopy.BoolSigs {
				if bsig.Peek() {
					paramsCopy[k] = "true"
				} else {
					paramsCopy[k] = "false"
				}
			}
			cw.appendStep(stCopy.OpID, paramsCopy)
		})
		m.Item(i18n.T("上移步骤 (↑)", "Move Step Up (↑)")).Disabled(idxCopy == 0).OnClick(func() {
			cw.moveStep(idxCopy, -1)
		})
		m.Item(i18n.T("下移步骤 (↓)", "Move Step Down (↓)")).Disabled(idxCopy+1 >= total).OnClick(func() {
			cw.moveStep(idxCopy, 1)
		})
		if stCopy.Disabled.Peek() {
			m.Item(i18n.T("启用此步骤", "Enable Step")).OnClick(func() {
				stCopy.Disabled.Set(false)
				if cw.autoBake.Peek() {
					cw.runBake()
				}
			})
		} else {
			m.Item(i18n.T("跳过此步骤", "Skip Step")).OnClick(func() {
				stCopy.Disabled.Set(true)
				if cw.autoBake.Peek() {
					cw.runBake()
				}
			})
		}
		m.Separator()
		m.Item(i18n.T("移除此步骤", "Remove Step")).Danger().OnClick(func() {
			cw.removeStep(idxCopy)
		})
	}).Style(
		uikit.CardBox,
		s.Width(s.Fill),
		s.Padding(8, 10),
		s.Gap(6),
	).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Width(s.Fill)).Children(func() {
			ui.Text(fmt.Sprintf("#%d", idxCopy+1)).
				Style(s.Font("monospace"), s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
			ui.Text(func() string { return displayOpName(spec, i18n.IsZH()) }).
				Style(s.FontSize(12), s.FontWeight(s.Bold), s.Grow(1), s.SingleLine(true), s.Overflow(s.Clip))

			if spec.ReversiblePairID != "" {
				pairID := spec.ReversiblePairID
				uikit.Button(button.Options{
					Label:   "⇄",
					Tooltip: i18n.T("一键切换正/逆向操作", "Swap reversible operation pair"),
					Variant: button.VariantSecondary,
					Size:    button.SizeSM,
					OnClick: func() { cw.swapStepPair(idxCopy, pairID) },
				})
			}
			// Keep ↑ and ↓ permanently aligned in fixed positions with DisabledReason at bounds (UI1 + strict alignment)
			uikit.Button(button.Options{
				Label:          "↑",
				Tooltip:        i18n.T("上移步骤", "Move up"),
				Variant:        button.VariantSecondary,
				Size:           button.SizeSM,
				Disabled:       idxCopy == 0,
				DisabledReason: i18n.T("已在第一步，无法继续上移", "Already at the first step"),
				OnClick:        func() { cw.moveStep(idxCopy, -1) },
			})
			uikit.Button(button.Options{
				Label:          "↓",
				Tooltip:        i18n.T("下移步骤", "Move down"),
				Variant:        button.VariantSecondary,
				Size:           button.SizeSM,
				Disabled:       idxCopy+1 >= total,
				DisabledReason: i18n.T("已在最后一步，无法继续下移", "Already at the last step"),
				OnClick:        func() { cw.moveStep(idxCopy, 1) },
			})
			uikit.SecondaryButtonSM(func() string {
				if stCopy.Disabled.Get() {
					return i18n.T("启用", "On")
				}
				return i18n.T("跳过", "Skip")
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
					if consumedFormatKeys[p.Key] || !p.VisibleFor(curVals) {
						continue
					}
					pCopy := p
					switch pCopy.Kind {
					case cryptolab.ParamBool:
						if bsig := stCopy.BoolSigs[pCopy.Key]; bsig != nil {
							uikit.ToggleSwitch(bsig, pCopy.Label, pCopy.Label, func(_ bool) {
								if cw.autoBake.Peek() {
									cw.runBake()
								}
							})
						}
					case cryptolab.ParamSelect:
						if ssig := stCopy.ParamSigs[pCopy.Key]; ssig != nil {
							optVals := make([]string, 0, len(pCopy.Options))
							optLabels := make(map[string]string, len(pCopy.Options))
							for _, o := range pCopy.Options {
								optVals = append(optVals, o.Value)
								optLabels[o.Value] = o.Label
							}
							ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
								ui.Text(pCopy.Label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Width(88), s.SingleLine(true))
								ui.SelectNamed(ssig, optVals, func(v string) string {
									if lbl, ok := optLabels[v]; ok && lbl != "" {
										return lbl
									}
									return v
								}).Label(pCopy.Label).Style(uikit.SquareControl, s.Grow(1))
							})
						}
					default:
						if ssig := stCopy.ParamSigs[pCopy.Key]; ssig != nil {
							fmtSpec, hasPairedFmt := pairedFormatSpecs[pCopy.Key]
							lowKey := strings.ToLower(pCopy.Key)
							canRandHex := pCopy.Kind == cryptolab.ParamSecret ||
								strings.Contains(lowKey, "key") ||
								strings.Contains(lowKey, "secret") ||
								strings.Contains(lowKey, "iv") ||
								strings.Contains(lowKey, "nonce") ||
								strings.Contains(lowKey, "salt")

							ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
								ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Width(s.Fill)).Children(func() {
									ui.Text(pCopy.Label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
									if canRandHex {
										uikit.SecondaryButtonSM(i18n.TFunc("随机 Hex", "Rand Hex"), func() {
											nBytes := 32
											switch {
											case strings.Contains(lowKey, "nonce"):
												nBytes = 12
											case strings.Contains(lowKey, "iv"), strings.Contains(lowKey, "salt"):
												nBytes = 16
											}
											buf := make([]byte, nBytes)
											_, _ = rand.Read(buf)
											ssig.Set(hex.EncodeToString(buf))
											if fmtSig, ok := stCopy.ParamSigs[pCopy.Key+"_format"]; ok {
												fmtSig.Set("hex")
											} else if fmtSig2, ok2 := stCopy.ParamSigs["key_format"]; ok2 && strings.Contains(lowKey, "key") {
												fmtSig2.Set("hex")
											} else if fmtSig3, ok3 := stCopy.ParamSigs["iv_format"]; ok3 && (strings.Contains(lowKey, "iv") || strings.Contains(lowKey, "nonce")) {
												fmtSig3.Set("hex")
											}
											if cw.autoBake.Peek() {
												cw.runBake()
											}
										})
									}
								})

								ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
									ph := pCopy.Placeholder
									if ph == "" {
										ph = pCopy.Default
									}
									ui.TextInput(ssig).
										Placeholder(ph).
										Label(pCopy.Label).
										Style(uikit.SquareInput, s.Grow(1), s.Font("monospace"), s.FontSize(11.5))

									if hasPairedFmt {
										if fSig := stCopy.ParamSigs[fmtSpec.Key]; fSig != nil {
											fVals := make([]string, 0, len(fmtSpec.Options))
											fLabels := make(map[string]string, len(fmtSpec.Options))
											for _, o := range fmtSpec.Options {
												fVals = append(fVals, o.Value)
												fLabels[o.Value] = o.Label
											}
											ui.SelectNamed(fSig, fVals, func(v string) string {
												if l, ok := fLabels[v]; ok && l != "" {
													return l
												}
												return v
											}).Label(fmtSpec.Label).Style(uikit.SquareControl, s.Width(86), s.NoShrink(true))
										}
									}
								})
							})
						}
					}
				}
			})
		}

		ui.Dynamic(func() {
			errStr := stCopy.TraceErr.Get()
			badge := stCopy.TraceBadge.Get()
			if errStr != "" {
				ui.Text(errStr).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.Danger))
			} else if badge != "" {
				ui.Text("OK · "+badge).Style(s.Font("monospace"), s.FontSize(10), s.TextColor(s.Palette.TextMuted))
			}
		})
	})
}

func (cw *cryptoWorkbenchSession) renderIOColumn() {
	ui.Column().Style(s.Grow(1), s.Width(0), s.Height(s.Fill), s.Gap(0)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(0), s.Padding(8, 10), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Wrap(true), s.Width(s.Fill)).Children(func() {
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
				}).Label("Input format").Style(uikit.SquareControl, s.Width(100))
				uikit.SecondaryButtonSM(i18n.TFunc("粘贴", "Paste"), func() {
					if txt := desktop.Clipboard.ReadText(); txt != "" {
						cw.mu.Lock()
						cw.rawInOverride = nil
						cw.rawInDisplaySnap = ""
						cw.mu.Unlock()
						cw.inputText.Set(txt)
					}
				})
				uikit.SecondaryButtonSM(i18n.TFunc("加载文件…", "File…"), cw.loadInputFromFile)
				ui.Dynamic(func() {
					inEmpty := cw.inputText.Get() == ""
					uikit.Button(button.Options{
						Label:          i18n.T("清空", "Clear"),
						Variant:        button.VariantSecondary,
						Size:           button.SizeSM,
						Disabled:       inEmpty,
						DisabledReason: i18n.T("输入内容已为空", "Input is already empty"),
						OnClick: func() {
							cw.setRawInputBytes(nil)
							cw.refreshMagicAndBake()
						},
					})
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
				ui.Row().Style(
					s.Direction(s.Horizontal),
					s.Align(s.Center),
					s.Gap(6),
					s.Wrap(true),
					s.Padding(5, 8),
					s.Background(s.Palette.Surface),
					s.BorderWidth(1, 1, 1, 3),
					s.BorderColor(s.Palette.Accent),
					s.Width(s.Fill),
				).Children(func() {
					ui.Icon(uikit.IconBolt).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.Accent))
					ui.Text(i18n.TFunc("智能编码识别:", "Magic Auto-Detect:")).
						Style(s.FontSize(11), s.TextColor(s.Palette.Accent), s.FontWeight(s.Semibold))
					for i, sg := range sugList {
						if i >= 3 {
							break
						}
						sgCopy := sg
						uikit.ChipButton(sgCopy.Label, sgCopy.Preview, true, func() {
							cw.applyRecipeSteps(sgCopy.Steps)
						})
					}
				})
			})

			ui.TextArea(cw.inputText).
				Placeholder(i18n.TFunc("在此输入或粘贴明文、密文、Base64、Hexdump、JWT、PEM 证书…", "Type or paste plaintext, ciphertext, Base64, Hexdump, JWT, PEM certificate…")).
				Label("Pipeline Input").
				Style(uikit.SquareInput, s.Grow(1), s.Width(s.Fill), s.Height(0), s.Font("monospace"), s.FontSize(12))
		})

		ui.Divider()

		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(0), s.Padding(8, 10), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
				ui.Text(i18n.TFunc("输出结果 (Output)", "Output")).Style(s.FontSize(12.5), s.FontWeight(s.Bold))
				ui.Text(func() string { return cw.outputStats.Get() }).
					Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.Accent), s.SingleLine(true))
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
				}).Label("Output format").Style(uikit.SquareControl, s.Width(104))
			})
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Wrap(true), s.Width(s.Fill)).Children(func() {
				uikit.SecondaryButtonSM(i18n.TFunc("⇅ 互换输入输出", "⇅ Swap I/O"), cw.swapInputAndOutput)
				ui.Dynamic(func() {
					hasOut := cw.hasOutputSig.Get()
					emptyOutReason := i18n.T("当前尚无输出结果", "Output is currently empty")
					uikit.Button(button.Options{
						Label:          i18n.T("↑ 设为输入", "↑ To Input"),
						Variant:        button.VariantSecondary,
						Size:           button.SizeSM,
						Disabled:       !hasOut,
						DisabledReason: emptyOutReason,
						OnClick:        cw.useOutputAsInput,
					})
					uikit.Button(button.Options{
						Label:          i18n.T("保存…", "Save…"),
						Variant:        button.VariantSecondary,
						Size:           button.SizeSM,
						Disabled:       !hasOut,
						DisabledReason: emptyOutReason,
						OnClick:        cw.saveOutputToFile,
					})
					uikit.Button(button.Options{
						Label:          i18n.T("复制", "Copy"),
						Variant:        button.VariantPrimary,
						Size:           button.SizeSM,
						Disabled:       !hasOut,
						DisabledReason: emptyOutReason,
						OnClick:        cw.copyOutput,
					})
				})
			})

			ui.Dynamic(func() {
				if bErr := cw.bakeErr.Get(); bErr != "" {
					uikit.InlineAlertDismissible(bErr, true, func() {
						cw.bakeErr.Set("")
					})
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
