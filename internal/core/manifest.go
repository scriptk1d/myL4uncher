package core

import (
	"regexp"

	"github.com/egoist/mygo/ui"
)

// TriggerKind classifies how a built-in feature (or future external extension) is matched.
type TriggerKind string

const (
	TriggerKeyword TriggerKind = "keyword"
	TriggerRegex   TriggerKind = "regex"
	TriggerFiles   TriggerKind = "files"
	TriggerImage   TriggerKind = "image"
	TriggerOver    TriggerKind = "over"
)

// TriggerRule defines one activation rule for a FeatureSpec.
type TriggerRule struct {
	Kind       TriggerKind
	Keyword    string
	Pattern    string
	Compiled   *regexp.Regexp
	Semantic   PayloadKind // Optional direct match against ContextInspector semantic tag
	Extensions []string    // Optional lowercase extensions like ".json", ".png"
	Directory  *bool       // nil: any, true: directory only, false: file only
	MinLen     int
	MaxLen     int
	Priority   int
}

// NewRegexTrigger compiles pattern and builds a TriggerRule.
func NewRegexTrigger(pattern string, priority int) TriggerRule {
	return TriggerRule{
		Kind:     TriggerRegex,
		Pattern:  pattern,
		Compiled: regexp.MustCompile(pattern),
		Priority: priority,
	}
}

// FeatureMode controls how an activated feature presents itself.
type FeatureMode string

const (
	ModeInlineView    FeatureMode = "inline"  // Mounts inline below Omni-Bar (and can be detached)
	ModeInstantAction FeatureMode = "instant" // Executes immediately (e.g. launch app, copy calc result)
	ModeWindow        FeatureMode = "window"  // Opens directly in its own OS window (e.g. Settings)
)

// FeatureSpec declares one user-invokable capability within a ToolManifest.
type FeatureSpec struct {
	Code       string
	Title      string
	Subtitle   string
	Keywords   []string
	Mode       FeatureMode
	SuperPanel bool
	Triggers   []TriggerRule
}

// ToolManifest describes a built-in module (and mirrors a future plugin.json schema).
type ToolManifest struct {
	ID          string
	Name        string
	Description string
	Icon        *ui.SVG
	Features    []FeatureSpec
}

// ActionItem represents a primary or secondary action exposed in footer hints and Cmd/Ctrl+K.
type ActionItem struct {
	ID          string
	Title       string
	Detail      string
	Shortcut    string
	Destructive bool
	Run         func()
}

// SessionContext supplies host callbacks and reactive bindings to an active ToolSession.
type SessionContext struct {
	FeatureCode    string
	Query          string
	Payload        Payload
	SubInput       *ui.Signal[string]
	SubPlaceholder *ui.Signal[string]
	RequestHide    func()
	RequestExit    func()
	DetachWindow   func()
	Toast          func(msg string)
	CopyText       func(text string)
}

// ToolSession controls a live interactive tool view mounted inline or in a detached window.
type ToolSession interface {
	ManifestID() string
	FeatureCode() string
	Title() string
	Icon() *ui.SVG
	PreferredHeight() int
	Actions() []ActionItem
	Render()
	Close()
}

// HostContext allows instant features and dynamic candidates to interact with the desktop shell.
type HostContext struct {
	CopyText     func(text string)
	Toast        func(msg string)
	HideLauncher func()
	OpenSession  func(session ToolSession, asWindow bool)
	OpenSettings func()
}

// Candidate is a ranked item displayed in the Main Launcher list or Super Panel.
type Candidate struct {
	ID               string
	FeatureCode      string
	ToolID           string
	Title            string
	Subtitle         string
	Badge            string
	Score            int
	Icon             *ui.SVG
	Bitmap           func() *ui.Bitmap
	Mode             FeatureMode
	Payload          Payload
	KeepOpen         bool // If true, activating an instant action does not hide the panel
	Activate         func(host HostContext)
	SecondaryActions func(host HostContext) []ActionItem
}

// ToolProvider is implemented by every built-in module registered in Registry.
type ToolProvider interface {
	Manifest() ToolManifest
	// DynamicCandidates returns query- or payload-driven instant results (e.g. apps, math, paths).
	DynamicCandidates(query string, payload Payload) []Candidate
	// OpenSession creates an interactive ToolSession for ModeInlineView / ModeWindow features.
	OpenSession(ctx SessionContext) ToolSession
	// ExecuteInstant handles ModeInstantAction features when activated via static FeatureSpec match.
	ExecuteInstant(featureCode string, query string, payload Payload, host HostContext) bool
}
