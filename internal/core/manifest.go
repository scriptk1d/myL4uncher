package core

import (
	"regexp"

	"github.com/scriptk1d/nothing/ui"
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
	TitleZH    string
	Subtitle   string
	SubtitleZH string
	Keywords   []string
	Mode       FeatureMode
	SuperPanel bool
	Triggers   []TriggerRule
}

// LocalizedTitle returns TitleZH when zh is true and TitleZH is non-empty.
func (f FeatureSpec) LocalizedTitle(zh bool) string {
	if zh && f.TitleZH != "" {
		return f.TitleZH
	}
	return f.Title
}

// LocalizedSubtitle returns SubtitleZH when zh is true and SubtitleZH is non-empty.
func (f FeatureSpec) LocalizedSubtitle(zh bool) string {
	if zh && f.SubtitleZH != "" {
		return f.SubtitleZH
	}
	return f.Subtitle
}

// ToolManifest describes a built-in module (and mirrors a future plugin.json schema).
type ToolManifest struct {
	ID            string
	Name          string
	NameZH        string
	Description   string
	DescriptionZH string
	Icon          *ui.SVG
	Features      []FeatureSpec
}

// LocalizedName returns NameZH when zh is true and NameZH is non-empty.
func (m ToolManifest) LocalizedName(zh bool) string {
	if zh && m.NameZH != "" {
		return m.NameZH
	}
	return m.Name
}

// LocalizedDescription returns DescriptionZH when zh is true and DescriptionZH is non-empty.
func (m ToolManifest) LocalizedDescription(zh bool) string {
	if zh && m.DescriptionZH != "" {
		return m.DescriptionZH
	}
	return m.Description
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
	FeatureCode         string
	Query               string
	Payload             Payload
	SubInput            *ui.Signal[string]
	SubPlaceholder      *ui.Signal[string]
	AlwaysOnTop         *ui.Signal[bool]
	ToggleAlwaysOnTop   func()
	OpenSettings        func()
	OpenSettingsSection func(section string)
	RequestHide         func()
	RequestExit         func()
	DetachWindow        func()
	SwitchFeature       func(featureCode string, payload Payload)
	Toast               func(msg string)
	ToastError          func(msg string)
	ToastUndo           func(msg, actionLabel string, onUndo func())
	CopyText            func(text string)
}

// NotifyUndo invokes ToastUndo when wired by the host window, falling back cleanly to Toast.
func (sc SessionContext) NotifyUndo(msg, actionLabel string, onUndo func()) {
	if sc.ToastUndo != nil {
		sc.ToastUndo(msg, actionLabel, onUndo)
		return
	}
	if sc.Toast != nil && msg != "" {
		sc.Toast(msg)
	}
}

// NotifyError invokes ToastError when wired by the host window, falling back cleanly to Toast.
func (sc SessionContext) NotifyError(msg string) {
	if sc.ToastError != nil {
		sc.ToastError(msg)
		return
	}
	if sc.Toast != nil && msg != "" {
		sc.Toast(msg)
	}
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

// SizedToolSession is an optional extension allowing wide workbenches to specify their initial window width.
type SizedToolSession interface {
	ToolSession
	PreferredWidth() int
}

// HeaderSearchFreeSession is an optional extension for standalone workbenches that render their own
// dedicated internal search/filter controls and therefore omit the duplicate outer DetachedHost search box.
type HeaderSearchFreeSession interface {
	ToolSession
	HideDetachedSearchInput() bool
}

// DirtySession is an optional extension for tool sessions that track unsaved user edits
// and require a confirmation guard before closing or discarding state (UI5).
type DirtySession interface {
	ToolSession
	HasUnsavedChanges() bool
	ObserveUnsavedChanges() bool
	UnsavedChangesSummary() string
	SaveChanges()
}

// HostContext allows instant features and dynamic candidates to interact with the desktop shell.
type HostContext struct {
	CopyText     func(text string)
	Toast        func(msg string)
	HideLauncher func()
	OpenSession  func(session ToolSession, asWindow bool)
	OpenFeature  func(featureCode string, payload Payload)
	OpenDetached func(featureCode string, payload Payload)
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
	Completion       string // Optional Tab-completion text (e.g. filesystem path)
	Score            int
	Icon             *ui.SVG
	Bitmap           func() *ui.Bitmap
	Mode             FeatureMode
	Payload          Payload
	KeepOpen         bool
	Activate         func(host HostContext)
	SecondaryActions func(host HostContext) []ActionItem
}

// ToolProvider is implemented by every built-in module registered in Registry.
type ToolProvider interface {
	Manifest() ToolManifest
	DynamicCandidates(query string, payload Payload) []Candidate
	OpenSession(ctx SessionContext) ToolSession
	ExecuteInstant(featureCode string, query string, payload Payload, host HostContext) bool
}
