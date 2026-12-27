package core

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
	"sync"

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

// LookupFeature retrieves a FeatureSpec, its parent ToolManifest, and its ToolProvider.
func (r *Registry) LookupFeature(code string) (FeatureSpec, ToolManifest, ToolProvider, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.byFeature[code]
	if !ok {
		return FeatureSpec{}, ToolManifest{}, nil, false
	}
	feat := r.features[code]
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
func (r *Registry) Search(query string, attached Payload, limit int) []Candidate {
	if limit <= 0 {
		limit = 40
	}
	cfg := store.DefaultConfig()
	if r.cfgStore != nil {
		cfg = r.cfgStore.Get()
	}

	effectivePayload := attached
	qTrimmed := strings.TrimSpace(query)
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
			score, badge, matched := r.matchFeature(feat, man, qTrimmed, attached, effectivePayload, cfg)
			if !matched {
				continue
			}
			seenFeature[feat.Code] = true
			cand := r.featureToCandidate(p, man, feat, query, effectivePayload, score+r.frecencyBoost("feat:"+feat.Code), badge)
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

	r.mu.RLock()
	providers := slices.Clone(r.providers)
	r.mu.RUnlock()

	var candidates []Candidate

	// Include top instant dynamic results when payload has math/url/path/timestamp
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

	for _, p := range providers {
		man := p.Manifest()
		for _, feat := range man.Features {
			if cfg.DisabledFeatures[feat.Code] {
				continue
			}
			bestScore := -1
			badge := "Pinned"

			if !payload.IsEmpty() {
				for _, tr := range feat.Triggers {
					if s, ok := evalPayloadTrigger(tr, payload); ok && s > bestScore {
						bestScore = s
						badge = "Matched"
					}
				}
			}

			if bestScore < 0 && (cfg.PinnedSuperPanel[feat.Code] || (payload.IsEmpty() && feat.SuperPanel)) {
				bestScore = 400 + r.frecencyBoost("feat:"+feat.Code)
			}
			if bestScore < 0 {
				continue
			}
			cand := r.featureToCandidate(p, man, feat, payload.Text, payload, bestScore, badge)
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
) (int, string, bool) {
	bestScore := -1
	badge := man.Name

	// Build keyword list = TriggerKeyword rules + FeatureSpec.Keywords + User CustomAliases
	var aliases []string
	aliases = append(aliases, feat.Keywords...)
	aliases = append(aliases, cfg.CustomAliases[feat.Code]...)
	for _, tr := range feat.Triggers {
		if tr.Kind == TriggerKeyword && tr.Keyword != "" {
			aliases = append(aliases, tr.Keyword)
		}
	}

	// Empty query with no attached payload: surface recently used or core built-in features
	if qTrimmed == "" && attached.IsEmpty() {
		boost := r.frecencyBoost("feat:" + feat.Code)
		if boost > 0 || feat.SuperPanel {
			return 220 + boost, man.Name, true
		}
		return 0, "", false
	}

	// 1. Keyword / Pinyin / Alias matching against typed query
	if qTrimmed != "" {
		target := search.NewTarget(feat.Code, feat.Title, feat.Subtitle, aliases, 0)
		if s, ok := search.Score(target, qTrimmed); ok {
			bestScore = s
		}
	}

	// 2. Context / Regex / File / Image / Over matching against attached payload or typed input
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
			// Universal "over" triggers only activate automatically when an explicit payload chip is attached,
			// or when no higher keyword match exists on multi-word raw text.
			if tr.Kind == TriggerOver && !isExplicitAttach {
				continue
			}
			if s, ok := evalPayloadTrigger(tr, checkPayload); ok {
				// Filter by typed query if user both attached a payload AND typed a filter term!
				if isExplicitAttach && qTrimmed != "" {
					target := search.NewTarget(feat.Code, feat.Title, feat.Subtitle, aliases, 0)
					qs, qok := search.Score(target, qTrimmed)
					if !qok {
						continue
					}
					s = (s + qs) / 2
				}
				if s > bestScore {
					bestScore = s
					badge = "Auto Match"
				}
			}
		}
	}

	if bestScore < 0 {
		return 0, "", false
	}
	return bestScore, badge, true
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
			if len(tr.Extensions) > 0 {
				matchedExt := false
				for _, f := range p.Files {
					ext := strings.ToLower(filepath.Ext(f))
					if slices.Contains(tr.Extensions, ext) {
						matchedExt = true
						break
					}
				}
				if !matchedExt {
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
) Candidate {
	id := "feat:" + feat.Code
	return Candidate{
		ID:          id,
		FeatureCode: feat.Code,
		ToolID:      man.ID,
		Title:       feat.Title,
		Subtitle:    feat.Subtitle,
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
					host.HideLauncher()
					host.OpenSettings()
					return
				}
			}
			if host.OpenSession != nil {
				sess := p.OpenSession(SessionContext{
					FeatureCode: feat.Code,
					Query:       query,
					Payload:     payload,
				})
				if sess != nil {
					host.OpenSession(sess, feat.Mode == ModeWindow)
				}
			}
		},
		SecondaryActions: func(host HostContext) []ActionItem {
			var actions []ActionItem
			if feat.Mode == ModeInlineView {
				actions = append(actions, ActionItem{
					ID:       "open-detached",
					Title:    "Open in Detached Window",
					Detail:   "Launch tool in a standalone resizable window",
					Shortcut: "CmdOrCtrl+D",
					Run: func() {
						r.RecordUse(id)
						if host.OpenSession != nil {
							sess := p.OpenSession(SessionContext{
								FeatureCode: feat.Code,
								Query:       query,
								Payload:     payload,
							})
							if sess != nil {
								host.HideLauncher()
								host.OpenSession(sess, true)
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
