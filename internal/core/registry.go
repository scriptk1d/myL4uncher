package core

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/search"
	"github.com/scriptk1d/myL4uncher/internal/store"
)

var candidateScratchPool = sync.Pool{
	New: func() any {
		buf := make([]Candidate, 0, 256)
		return &buf
	},
}

// PreparedDynamicProvider is an optional fast-path interface implemented by ToolProviders
// that accept a pre-parsed search.PreparedQuery so multi-item providers avoid re-tokenizing
// the query string on every keystroke.
type PreparedDynamicProvider interface {
	AppendDynamicCandidates(dst []Candidate, query string, pq *search.PreparedQuery, payload Payload) []Candidate
}

type indexedFeature struct {
	spec                  FeatureSpec
	featID                string
	baseAliases           []string
	targetEN              search.Target
	targetZH              search.Target
	hasNonKeywordTriggers bool
}

type indexedProvider struct {
	provider ToolProvider
	prepProv PreparedDynamicProvider
	manifest ToolManifest
	badgeEN  string
	badgeZH  string
	features []indexedFeature
}

type customAliasTargetKey struct {
	gen  uint64
	code string
	zh   bool
}

// Registry indexes all built-in ToolProviders, evaluates keyword/regex/file/image/context
// triggers, and ranks candidates with Pinyin + Fuzzy + Frecency scoring.
type Registry struct {
	mu           sync.RWMutex
	providers    []ToolProvider
	indexedProvs []indexedProvider
	byID         map[string]ToolProvider
	byFeature    map[string]ToolProvider
	features     map[string]FeatureSpec
	manifests    map[string]ToolManifest
	cfgStore     *store.ConfigStore
	frecency     *search.FrecencyTracker

	aliasMu    sync.RWMutex
	aliasGen   uint64
	aliasCache map[customAliasTargetKey]search.Target
}

// NewRegistry creates a Registry backed by cfgStore and frecency.
func NewRegistry(cfgStore *store.ConfigStore, frecency *search.FrecencyTracker) *Registry {
	return &Registry{
		byID:       map[string]ToolProvider{},
		byFeature:  map[string]ToolProvider{},
		features:   map[string]FeatureSpec{},
		manifests:  map[string]ToolManifest{},
		cfgStore:   cfgStore,
		frecency:   frecency,
		aliasCache: map[customAliasTargetKey]search.Target{},
	}
}

func buildFeatureBaseAliases(feat FeatureSpec) ([]string, bool) {
	var aliases []string
	if feat.Title != "" {
		aliases = append(aliases, feat.Title)
	}
	if feat.TitleZH != "" {
		aliases = append(aliases, feat.TitleZH)
	}
	aliases = append(aliases, feat.Keywords...)
	hasNonKeyword := false
	for _, tr := range feat.Triggers {
		if tr.Kind == TriggerKeyword {
			if tr.Keyword != "" {
				aliases = append(aliases, tr.Keyword)
			}
		} else {
			hasNonKeyword = true
		}
	}
	return aliases, hasNonKeyword
}

// Register mounts a built-in ToolProvider into the registry and pre-analyzes all static Pinyin/fuzzy targets.
func (r *Registry) Register(p ToolProvider) {
	m := p.Manifest()
	ip := indexedProvider{
		provider: p,
		manifest: m,
		badgeEN:  m.LocalizedName(false),
		badgeZH:  m.LocalizedName(true),
		features: make([]indexedFeature, len(m.Features)),
	}
	if pp, ok := p.(PreparedDynamicProvider); ok {
		ip.prepProv = pp
	}
	for idx, feat := range m.Features {
		baseAliases, hasNonKw := buildFeatureBaseAliases(feat)
		ip.features[idx] = indexedFeature{
			spec:                  feat,
			featID:                "feat:" + feat.Code,
			baseAliases:           baseAliases,
			targetEN:              search.NewTarget(feat.Code, feat.LocalizedTitle(false), feat.LocalizedSubtitle(false), baseAliases, 0),
			targetZH:              search.NewTarget(feat.Code, feat.LocalizedTitle(true), feat.LocalizedSubtitle(true), baseAliases, 0),
			hasNonKeywordTriggers: hasNonKw,
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.providers = append(r.providers, p)
	r.indexedProvs = append(r.indexedProvs, ip)
	r.byID[m.ID] = p
	r.manifests[m.ID] = m
	for _, feat := range m.Features {
		r.byFeature[feat.Code] = p
		r.features[feat.Code] = feat
	}
}

// Manifests returns all registered ToolManifests in registration order.
func (r *Registry) Manifests() []ToolManifest {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ToolManifest, len(r.indexedProvs))
	for i := range r.indexedProvs {
		out[i] = r.indexedProvs[i].manifest
	}
	return out
}

var legacyFeatureAliases = map[string]string{
	"codec.json":   "crypto.json",
	"codec.diff":   "crypto.diff",
	"codec.hash":   "crypto.workbench",
	"codec.jwt":    "crypto.workbench",
	"codec.base64": "crypto.workbench",
	"codec.url":    "crypto.workbench",
	"codec.time":   "crypto.workbench",
	"codec.uuid":   "crypto.workbench",
	"codec.regex":  "crypto.workbench",
}

// LookupFeature retrieves a FeatureSpec, its parent ToolManifest, and its ToolProvider.
func (r *Registry) LookupFeature(code string) (FeatureSpec, ToolManifest, ToolProvider, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.byFeature[code]
	resolved := code
	if !ok {
		if target, aliased := legacyFeatureAliases[code]; aliased {
			p, ok = r.byFeature[target]
			resolved = target
		}
	}
	if !ok {
		return FeatureSpec{}, ToolManifest{}, nil, false
	}
	feat := r.features[resolved]
	var man ToolManifest
	for i := range r.indexedProvs {
		if r.indexedProvs[i].provider == p {
			man = r.indexedProvs[i].manifest
			break
		}
	}
	return feat, man, p, true
}

// RecordUse records an activation in the FrecencyTracker.
func (r *Registry) RecordUse(id string) {
	if r.frecency != nil {
		r.frecency.Record(id)
	}
}

func (r *Registry) resolveFeatureTarget(ifx *indexedFeature, cfg *store.Config, cfgGen uint64, zh bool) *search.Target {
	custom := cfg.CustomAliases[ifx.spec.Code]
	if len(custom) == 0 {
		if zh {
			return &ifx.targetZH
		}
		return &ifx.targetEN
	}

	key := customAliasTargetKey{gen: cfgGen, code: ifx.spec.Code, zh: zh}
	r.aliasMu.RLock()
	if r.aliasGen == cfgGen {
		if cached, ok := r.aliasCache[key]; ok {
			r.aliasMu.RUnlock()
			return &cached
		}
	}
	r.aliasMu.RUnlock()

	combined := make([]string, 0, len(ifx.baseAliases)+len(custom))
	combined = append(combined, ifx.baseAliases...)
	combined = append(combined, custom...)
	built := search.NewTarget(
		ifx.spec.Code,
		ifx.spec.LocalizedTitle(zh),
		ifx.spec.LocalizedSubtitle(zh),
		combined,
		0,
	)

	r.aliasMu.Lock()
	if r.aliasGen != cfgGen {
		clear(r.aliasCache)
		r.aliasGen = cfgGen
	}
	r.aliasCache[key] = built
	r.aliasMu.Unlock()
	return &built
}

// Search evaluates query and optional attached payload across all enabled built-ins.
// When query is empty and attached is empty, it returns nil so the launcher stays as a
// single-line collapsed Omni-Bar unless unfoldEmpty is true (e.g. user pressed Down arrow).
func (r *Registry) Search(query string, attached Payload, limit int, unfoldEmpty ...bool) []Candidate {
	if limit <= 0 {
		limit = 40
	}
	qTrimmed := strings.TrimSpace(query)
	showEmpty := len(unfoldEmpty) > 0 && unfoldEmpty[0]
	if qTrimmed == "" && attached.IsEmpty() && !showEmpty {
		return nil
	}

	cfg := store.DefaultSnapshot()
	var cfgGen uint64
	if r.cfgStore != nil {
		cfg = r.cfgStore.Snapshot()
		cfgGen = r.cfgStore.Generation()
	}
	zh := cfg.Language != "en-US"

	effectivePayload := attached
	if effectivePayload.IsEmpty() && qTrimmed != "" {
		effectivePayload = InspectText(query)
	}

	pq := search.PrepareQuery(qTrimmed)
	nowUnix := time.Now().Unix()

	r.mu.RLock()
	provs := r.indexedProvs
	r.mu.RUnlock()

	scratchPtr := candidateScratchPool.Get().(*[]Candidate)
	candidates := (*scratchPtr)[:0]
	var seenBuf [16]string
	seenCodes := seenBuf[:0]
	hasDisabled := len(cfg.DisabledFeatures) > 0

	// 1. Collect dynamic candidates (instant calculator results, path completions, installed apps, bangs)
	for i := range provs {
		ip := &provs[i]
		if ip.prepProv != nil {
			startIdx := len(candidates)
			candidates = ip.prepProv.AppendDynamicCandidates(candidates, query, &pq, effectivePayload)
			wIdx := startIdx
			for j := startIdx; j < len(candidates); j++ {
				if hasDisabled && candidates[j].FeatureCode != "" && cfg.DisabledFeatures[candidates[j].FeatureCode] {
					continue
				}
				candidates[j].Score += r.frecencyBoostAt(candidates[j].ID, nowUnix)
				candidates[wIdx] = candidates[j]
				wIdx++
			}
			candidates = candidates[:wIdx]
			continue
		}
		dyn := ip.provider.DynamicCandidates(query, effectivePayload)
		for j := range dyn {
			c := dyn[j]
			if hasDisabled && c.FeatureCode != "" && cfg.DisabledFeatures[c.FeatureCode] {
				continue
			}
			c.Score += r.frecencyBoostAt(c.ID, nowUnix)
			candidates = append(candidates, c)
		}
	}

	// 2. Match declared FeatureSpec triggers (keywords, custom aliases, regex, files, image, universal text)
	for i := range provs {
		ip := &provs[i]
		manBadge := ip.badgeEN
		if zh {
			manBadge = ip.badgeZH
		}
		for j := range ip.features {
			ifx := &ip.features[j]
			code := ifx.spec.Code
			if (hasDisabled && cfg.DisabledFeatures[code]) || slices.Contains(seenCodes, code) {
				continue
			}
			score, badge, matched, payloadTriggered := r.matchIndexedFeature(
				ifx, manBadge, qTrimmed, &pq, attached, effectivePayload, cfg, cfgGen, zh, showEmpty, nowUnix,
			)
			if !matched {
				continue
			}
			seenCodes = append(seenCodes, code)
			candPayload := attached
			if candPayload.IsEmpty() && (payloadTriggered || ifx.spec.Mode != ModeWindow) {
				candPayload = effectivePayload
			}
			cand := r.featureToCandidate(
				ip.provider, ip.manifest, ifx.spec, ifx.featID, query, candPayload,
				score+r.frecencyBoostAt(ifx.featID, nowUnix), badge, zh,
			)
			candidates = append(candidates, cand)
		}
	}

	slices.SortStableFunc(candidates, func(a, b Candidate) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		return cmp.Compare(a.Title, b.Title)
	})

	n := len(candidates)
	if n > limit {
		n = limit
	}
	var out []Candidate
	if n > 0 {
		out = make([]Candidate, n)
		copy(out, candidates[:n])
	}
	clear(candidates)
	*scratchPtr = candidates[:0]
	candidateScratchPool.Put(scratchPtr)
	return out
}

// SuperPanelCandidates returns context-matched and user-pinned features for a cursor Super Panel summon.
func (r *Registry) SuperPanelCandidates(payload Payload, limit int) []Candidate {
	if limit <= 0 {
		limit = 16
	}
	cfg := store.DefaultSnapshot()
	if r.cfgStore != nil {
		cfg = r.cfgStore.Snapshot()
	}
	zh := cfg.Language != "en-US"
	nowUnix := time.Now().Unix()

	r.mu.RLock()
	provs := r.indexedProvs
	r.mu.RUnlock()

	scratchPtr := candidateScratchPool.Get().(*[]Candidate)
	candidates := (*scratchPtr)[:0]
	hasDisabled := len(cfg.DisabledFeatures) > 0

	if !payload.IsEmpty() && payload.Text != "" && len(payload.Files) == 0 && len(payload.ImagePNG) == 0 {
		for i := range provs {
			ip := &provs[i]
			if ip.manifest.ID == "apps" {
				continue
			}
			for _, c := range ip.provider.DynamicCandidates(payload.Text, payload) {
				if hasDisabled && c.FeatureCode != "" && cfg.DisabledFeatures[c.FeatureCode] {
					continue
				}
				if c.Score >= 950 {
					candidates = append(candidates, c)
				}
			}
		}
	}

	pinnedLabel := "Pinned"
	matchedLabel := "Matched"
	if zh {
		pinnedLabel = "常用"
		matchedLabel = "智能匹配"
	}

	payloadEmpty := payload.IsEmpty()
	for i := range provs {
		ip := &provs[i]
		for j := range ip.features {
			ifx := &ip.features[j]
			feat := ifx.spec
			if hasDisabled && cfg.DisabledFeatures[feat.Code] {
				continue
			}
			bestScore := -1
			badge := pinnedLabel

			if !payloadEmpty && ifx.hasNonKeywordTriggers {
				for _, tr := range feat.Triggers {
					if s, ok := evalPayloadTrigger(tr, payload); ok && s > bestScore {
						bestScore = s
						badge = matchedLabel
					}
				}
			}

			if bestScore < 0 && (cfg.PinnedSuperPanel[feat.Code] || (payloadEmpty && feat.SuperPanel)) {
				bestScore = 400 + r.frecencyBoostAt(ifx.featID, nowUnix)
			}
			if bestScore < 0 {
				continue
			}
			cand := r.featureToCandidate(ip.provider, ip.manifest, feat, ifx.featID, payload.Text, payload, bestScore, badge, zh)
			candidates = append(candidates, cand)
		}
	}

	slices.SortStableFunc(candidates, func(a, b Candidate) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		return cmp.Compare(a.Title, b.Title)
	})
	n := len(candidates)
	if n > limit {
		n = limit
	}
	var out []Candidate
	if n > 0 {
		out = make([]Candidate, n)
		copy(out, candidates[:n])
	}
	clear(candidates)
	*scratchPtr = candidates[:0]
	candidateScratchPool.Put(scratchPtr)
	return out
}

func (r *Registry) matchIndexedFeature(
	ifx *indexedFeature,
	manBadge string,
	qTrimmed string,
	pq *search.PreparedQuery,
	attached Payload,
	effective Payload,
	cfg *store.Config,
	cfgGen uint64,
	zh bool,
	showEmpty bool,
	nowUnix int64,
) (int, string, bool, bool) {
	feat := ifx.spec
	attachedEmpty := attached.IsEmpty()
	if qTrimmed == "" && attachedEmpty {
		if !showEmpty {
			return 0, "", false, false
		}
		boost := r.frecencyBoostAt(ifx.featID, nowUnix)
		if boost > 0 || feat.SuperPanel || cfg.PinnedSuperPanel[feat.Code] {
			return 220 + boost, manBadge, true, false
		}
		return 0, "", false, false
	}

	bestScore := -1
	badge := manBadge
	payloadTriggered := false

	var targetPtr *search.Target
	queryScore := 0
	queryMatched := false
	queryEvaluated := false

	if qTrimmed != "" {
		targetPtr = r.resolveFeatureTarget(ifx, cfg, cfgGen, zh)
		queryScore, queryMatched = search.ScorePrepared(targetPtr, pq)
		queryEvaluated = true
		if queryMatched {
			bestScore = queryScore
		}
	}

	if ifx.hasNonKeywordTriggers {
		isExplicitAttach := !attachedEmpty
		checkPayload := attached
		if !isExplicitAttach {
			checkPayload = effective
		}
		if !checkPayload.IsEmpty() {
			for _, tr := range feat.Triggers {
				if tr.Kind == TriggerKeyword {
					continue
				}
				if tr.Kind == TriggerOver && !isExplicitAttach {
					continue
				}
				if s, ok := evalPayloadTrigger(tr, checkPayload); ok {
					if isExplicitAttach && qTrimmed != "" {
						if !queryEvaluated {
							targetPtr = r.resolveFeatureTarget(ifx, cfg, cfgGen, zh)
							queryScore, queryMatched = search.ScorePrepared(targetPtr, pq)
							queryEvaluated = true
						}
						if !queryMatched {
							continue
						}
						s = (s + queryScore) / 2
					}
					if s > bestScore {
						bestScore = s
						payloadTriggered = true
						if zh {
							badge = "智能识别"
						} else {
							badge = "Auto Match"
						}
					}
				}
			}
		}
	}

	if bestScore < 0 {
		return 0, "", false, false
	}
	return bestScore, badge, true, payloadTriggered
}

func evalPayloadTrigger(tr TriggerRule, p Payload) (int, bool) {
	base := 910 + tr.Priority
	switch tr.Kind {
	case TriggerImage:
		if p.HasTag(PayloadImage) && len(p.ImagePNG) > 0 {
			return base + 40, true
		}
	case TriggerFiles:
		if p.HasTag(PayloadFiles) && len(p.Files) > 0 {
			if tr.MinLen > 0 && len(p.Files) < tr.MinLen {
				return 0, false
			}
			if tr.MaxLen > 0 && len(p.Files) > tr.MaxLen {
				return 0, false
			}
			if tr.Directory != nil || len(tr.Extensions) > 0 {
				matchedFile := false
				for _, f := range p.Files {
					if tr.Directory != nil {
						fi, err := os.Stat(f)
						if err != nil || fi.IsDir() != *tr.Directory {
							continue
						}
					}
					if len(tr.Extensions) > 0 {
						ext := strings.ToLower(filepath.Ext(f))
						if !slices.Contains(tr.Extensions, ext) {
							continue
						}
					}
					matchedFile = true
					break
				}
				if !matchedFile {
					return 0, false
				}
			}
			return base + 35, true
		}
	case TriggerRegex:
		if p.Text == "" {
			return 0, false
		}
		if tr.Semantic != "" {
			if p.HasTag(tr.Semantic) {
				return base + 30, true
			}
			if tr.Compiled == nil {
				return 0, false
			}
		}
		if tr.Compiled != nil {
			trimmed := strings.TrimSpace(p.Text)
			if tr.MinLen > 0 && len(trimmed) < tr.MinLen {
				return 0, false
			}
			if tr.MaxLen > 0 && len(trimmed) > tr.MaxLen {
				return 0, false
			}
			if tr.Compiled.MatchString(trimmed) {
				return base + 20, true
			}
		}
	case TriggerOver:
		if strings.TrimSpace(p.Text) != "" && !p.HasTag(PayloadImage) {
			return 680 + tr.Priority, true
		}
	}
	return 0, false
}

func (r *Registry) featureToCandidate(
	p ToolProvider,
	man ToolManifest,
	feat FeatureSpec,
	id string,
	query string,
	payload Payload,
	score int,
	badge string,
	zh bool,
) Candidate {
	title := feat.LocalizedTitle(zh)
	sub := feat.LocalizedSubtitle(zh)
	return Candidate{
		ID:          id,
		FeatureCode: feat.Code,
		ToolID:      man.ID,
		Title:       title,
		Subtitle:    sub,
		Badge:       badge,
		Score:       score,
		Icon:        man.Icon,
		Mode:        feat.Mode,
		Payload:     payload,
		Activate: func(host HostContext) {
			r.RecordUse(id)
			switch feat.Mode {
			case ModeInstantAction:
				if p.ExecuteInstant(feat.Code, query, payload, host) {
					return
				}
			case ModeWindow:
				if feat.Code == "settings.open" && host.OpenSettings != nil {
					if host.HideLauncher != nil {
						host.HideLauncher()
					}
					host.OpenSettings()
					return
				}
				if host.OpenDetached != nil {
					if host.HideLauncher != nil {
						host.HideLauncher()
					}
					host.OpenDetached(feat.Code, payload)
					return
				}
			}
			if host.OpenFeature != nil && feat.Mode == ModeInlineView {
				host.OpenFeature(feat.Code, payload)
				return
			}
			if host.OpenSession != nil {
				sess := p.OpenSession(SessionContext{
					FeatureCode: feat.Code,
					Query:       query,
					Payload:     payload,
					CopyText:    host.CopyText,
					Toast:       host.Toast,
					RequestHide: host.HideLauncher,
				})
				if sess != nil {
					host.OpenSession(sess, feat.Mode == ModeWindow)
				}
			}
		},
		SecondaryActions: func(host HostContext) []ActionItem {
			var actions []ActionItem
			if feat.Mode == ModeInlineView {
				detachTitle := "Open in Detached Window"
				detachDetail := "Launch tool in a standalone resizable window"
				if i18n.PeekZH() {
					detachTitle = "在独立窗口中打开"
					detachDetail = "将工具分离为可自由缩放与置顶的独立窗口"
				}
				actions = append(actions, ActionItem{
					ID:       "open-detached",
					Title:    detachTitle,
					Detail:   detachDetail,
					Shortcut: "CmdOrCtrl+D",
					Run: func() {
						r.RecordUse(id)
						if host.OpenDetached != nil {
							if host.HideLauncher != nil {
								host.HideLauncher()
							}
							host.OpenDetached(feat.Code, payload)
							return
						}
						if host.OpenSession != nil {
							sess := p.OpenSession(SessionContext{
								FeatureCode: feat.Code,
								Query:       query,
								Payload:     payload,
								CopyText:    host.CopyText,
								Toast:       host.Toast,
								RequestHide: host.HideLauncher,
							})
							if sess != nil {
								if host.HideLauncher != nil {
									host.HideLauncher()
								}
								host.OpenSession(sess, true)
							}
						}
					},
				})
			}
			if r.cfgStore != nil {
				isPinned := r.cfgStore.Snapshot().PinnedSuperPanel[feat.Code]
				pinTitle := "Pin to Super Panel"
				pinDetail := "Always show in Super Panel quick launcher"
				if i18n.PeekZH() {
					pinTitle = "固定到超级面板"
					pinDetail = "在超级面板中常驻显示此功能"
				}
				if isPinned {
					pinTitle = "Unpin from Super Panel"
					pinDetail = "Remove from Super Panel pinned items"
					if i18n.PeekZH() {
						pinTitle = "从超级面板取消固定"
						pinDetail = "不再在超级面板中常驻显示"
					}
				}
				actions = append(actions, ActionItem{
					ID:     "toggle-super-panel",
					Title:  pinTitle,
					Detail: pinDetail,
					Run: func() {
						var nowPinned bool
						_ = r.cfgStore.Update(func(c *store.Config) {
							if c.PinnedSuperPanel == nil {
								c.PinnedSuperPanel = map[string]bool{}
							}
							if c.PinnedSuperPanel[feat.Code] {
								delete(c.PinnedSuperPanel, feat.Code)
								nowPinned = false
							} else {
								c.PinnedSuperPanel[feat.Code] = true
								nowPinned = true
							}
						})
						if host.Toast != nil {
							if nowPinned {
								host.Toast(i18n.T("已固定到超级面板", "Pinned to Super Panel"))
							} else {
								host.Toast(i18n.T("已从超级面板取消固定", "Unpinned from Super Panel"))
							}
						}
					},
				})
			}
			return actions
		},
	}
}

func (r *Registry) frecencyBoostAt(id string, nowUnix int64) int {
	if r.frecency == nil {
		return 0
	}
	return r.frecency.BoostAt(id, nowUnix)
}
