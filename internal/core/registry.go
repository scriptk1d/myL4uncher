package core

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/search"
	"github.com/scriptk1d/myL4uncher/internal/store"
)

// Registry indexes all built-in ToolProviders, evaluates keyword/regex/file/image/context
// triggers, and ranks candidates with Pinyin + Fuzzy + Frecency scoring.
type Registry struct {
	mu        sync.RWMutex
	providers []ToolProvider
	byID      map[string]ToolProvider
	byFeature map[string]ToolProvider
	features  map[string]FeatureSpec
	manifests map[string]ToolManifest
	cfgStore  *store.ConfigStore
	frecency  *search.FrecencyTracker
}

// NewRegistry creates a Registry backed by cfgStore and frecency.
func NewRegistry(cfgStore *store.ConfigStore, frecency *search.FrecencyTracker) *Registry {
	return &Registry{
		byID:      map[string]ToolProvider{},
		byFeature: map[string]ToolProvider{},
		features:  map[string]FeatureSpec{},
		manifests: map[string]ToolManifest{},
		cfgStore:  cfgStore,
		frecency:  frecency,
	}
}

// Register mounts a built-in ToolProvider into the registry.
func (r *Registry) Register(p ToolProvider) {
	m := p.Manifest()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.providers = append(r.providers, p)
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
	out := make([]ToolManifest, 0, len(r.providers))
	for _, p := range r.providers {
		out = append(out, r.manifests[p.Manifest().ID])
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
	man := r.manifests[p.Manifest().ID]
	return feat, man, p, true
}

// RecordUse records an activation in the FrecencyTracker.
func (r *Registry) RecordUse(id string) {
	if r.frecency != nil {
		r.frecency.Record(id)
	}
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

	cfg := store.DefaultConfig()
	if r.cfgStore != nil {
		cfg = r.cfgStore.Get()
	}
	zh := cfg.Language != "en-US"

	effectivePayload := attached
	if effectivePayload.IsEmpty() && qTrimmed != "" {
		effectivePayload = InspectText(query)
	}

	r.mu.RLock()
	providers := slices.Clone(r.providers)
	r.mu.RUnlock()

	var candidates []Candidate
	seenFeature := map[string]bool{}

	// 1. Collect dynamic candidates (instant calculator results, path completions, installed apps, bangs)
	for _, p := range providers {
		dyn := p.DynamicCandidates(query, effectivePayload)
		for _, c := range dyn {
			if c.FeatureCode != "" && cfg.DisabledFeatures[c.FeatureCode] {
				continue
			}
			c.Score += r.frecencyBoost(c.ID)
			candidates = append(candidates, c)
		}
	}

	// 2. Match declared FeatureSpec triggers (keywords, custom aliases, regex, files, image, universal text)
	for _, p := range providers {
		man := p.Manifest()
		for _, feat := range man.Features {
			if cfg.DisabledFeatures[feat.Code] || seenFeature[feat.Code] {
				continue
			}
			score, badge, matched, payloadTriggered := r.matchFeature(feat, man, qTrimmed, attached, effectivePayload, cfg, zh, showEmpty)
			if !matched {
				continue
			}
			seenFeature[feat.Code] = true
			candPayload := attached
			if candPayload.IsEmpty() && payloadTriggered {
				candPayload = effectivePayload
			} else if candPayload.IsEmpty() && feat.Mode != ModeWindow {
				candPayload = effectivePayload
			}
			cand := r.featureToCandidate(p, man, feat, query, candPayload, score+r.frecencyBoost("feat:"+feat.Code), badge, zh)
			candidates = append(candidates, cand)
		}
	}

	slices.SortStableFunc(candidates, func(a, b Candidate) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		return cmp.Compare(a.Title, b.Title)
	})

	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	return candidates
}

// SuperPanelCandidates returns context-matched and user-pinned features for a cursor Super Panel summon.
func (r *Registry) SuperPanelCandidates(payload Payload, limit int) []Candidate {
	if limit <= 0 {
		limit = 16
	}
	cfg := store.DefaultConfig()
	if r.cfgStore != nil {
		cfg = r.cfgStore.Get()
	}
	zh := cfg.Language != "en-US"

	r.mu.RLock()
	providers := slices.Clone(r.providers)
	r.mu.RUnlock()

	var candidates []Candidate

	if !payload.IsEmpty() && payload.Text != "" && len(payload.Files) == 0 && len(payload.ImagePNG) == 0 {
		for _, p := range providers {
			if p.Manifest().ID == "apps" {
				continue
			}
			for _, c := range p.DynamicCandidates(payload.Text, payload) {
				if c.FeatureCode != "" && cfg.DisabledFeatures[c.FeatureCode] {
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

	for _, p := range providers {
		man := p.Manifest()
		for _, feat := range man.Features {
			if cfg.DisabledFeatures[feat.Code] {
				continue
			}
			bestScore := -1
			badge := pinnedLabel

			if !payload.IsEmpty() {
				for _, tr := range feat.Triggers {
					if s, ok := evalPayloadTrigger(tr, payload); ok && s > bestScore {
						bestScore = s
						badge = matchedLabel
					}
				}
			}

			if bestScore < 0 && (cfg.PinnedSuperPanel[feat.Code] || (payload.IsEmpty() && feat.SuperPanel)) {
				bestScore = 400 + r.frecencyBoost("feat:"+feat.Code)
			}
			if bestScore < 0 {
				continue
			}
			cand := r.featureToCandidate(p, man, feat, payload.Text, payload, bestScore, badge, zh)
			candidates = append(candidates, cand)
		}
	}

	slices.SortStableFunc(candidates, func(a, b Candidate) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		return cmp.Compare(a.Title, b.Title)
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	return candidates
}

func (r *Registry) matchFeature(
	feat FeatureSpec,
	man ToolManifest,
	qTrimmed string,
	attached Payload,
	effective Payload,
	cfg store.Config,
	zh bool,
	showEmpty bool,
) (int, string, bool, bool) {
	bestScore := -1
	badge := man.LocalizedName(zh)
	payloadTriggered := false

	var aliases []string
	if feat.Title != "" {
		aliases = append(aliases, feat.Title)
	}
	if feat.TitleZH != "" {
		aliases = append(aliases, feat.TitleZH)
	}
	aliases = append(aliases, feat.Keywords...)
	aliases = append(aliases, cfg.CustomAliases[feat.Code]...)
	for _, tr := range feat.Triggers {
		if tr.Kind == TriggerKeyword && tr.Keyword != "" {
			aliases = append(aliases, tr.Keyword)
		}
	}

	if qTrimmed == "" && attached.IsEmpty() {
		if !showEmpty {
			return 0, "", false, false
		}
		boost := r.frecencyBoost("feat:" + feat.Code)
		if boost > 0 || feat.SuperPanel || cfg.PinnedSuperPanel[feat.Code] {
			return 220 + boost, badge, true, false
		}
		return 0, "", false, false
	}

	displayTitle := feat.LocalizedTitle(zh)
	displaySub := feat.LocalizedSubtitle(zh)

	if qTrimmed != "" {
		target := search.NewTarget(feat.Code, displayTitle, displaySub, aliases, 0)
		if s, ok := search.Score(target, qTrimmed); ok {
			bestScore = s
		}
	}

	checkPayload := attached
	isExplicitAttach := !attached.IsEmpty()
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
					target := search.NewTarget(feat.Code, displayTitle, displaySub, aliases, 0)
					qs, qok := search.Score(target, qTrimmed)
					if !qok {
						continue
					}
					s = (s + qs) / 2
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
		if tr.Semantic != "" && p.HasTag(tr.Semantic) {
			return base + 30, true
		}
		trimmed := strings.TrimSpace(p.Text)
		if tr.MinLen > 0 && len(trimmed) < tr.MinLen {
			return 0, false
		}
		if tr.MaxLen > 0 && len(trimmed) > tr.MaxLen {
			return 0, false
		}
		if tr.Compiled != nil && tr.Compiled.MatchString(trimmed) {
			return base + 20, true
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
	query string,
	payload Payload,
	score int,
	badge string,
	zh bool,
) Candidate {
	id := "feat:" + feat.Code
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
				isPinned := r.cfgStore.Get().PinnedSuperPanel[feat.Code]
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

func (r *Registry) frecencyBoost(id string) int {
	if r.frecency == nil {
		return 0
	}
	return r.frecency.Boost(id)
}
