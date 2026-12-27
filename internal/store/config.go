package store

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// WebBang defines a quick web search prefix (e.g. "gh mygo" -> GitHub search).
type WebBang struct {
	Prefix      string `json:"prefix"`
	Name        string `json:"name"`
	URLTemplate string `json:"url_template"` // "%s" is replaced with URL-escaped query
}

// Config holds all user-customizable launcher settings.
type Config struct {
	ThemeMode              string              `json:"theme_mode"` // "system", "light", "dark"
	Vibrancy               bool                `json:"vibrancy"`
	HideOnBlur             bool                `json:"hide_on_blur"`
	AutoAttachClipboardSec int                 `json:"auto_attach_clipboard_sec"`
	ClipboardMaxItems      int                 `json:"clipboard_max_items"`
	MainShortcut           string              `json:"main_shortcut"`
	SuperPanelShortcut     string              `json:"super_panel_shortcut"`
	FeatureShortcuts       map[string]string   `json:"feature_shortcuts"` // featureCode -> accelerator
	CustomAliases          map[string][]string `json:"custom_aliases"`    // featureCode -> aliases
	DisabledFeatures       map[string]bool     `json:"disabled_features"`
	PinnedSuperPanel       map[string]bool     `json:"pinned_super_panel"`
	ExtraAppDirs           []string            `json:"extra_app_dirs"`
	WebBangs               []WebBang           `json:"web_bangs"`
}

// DefaultConfig returns sensible out-of-the-box defaults across platforms.
func DefaultConfig() Config {
	return Config{
		ThemeMode:              "system",
		Vibrancy:               true,
		HideOnBlur:             true,
		AutoAttachClipboardSec: 5,
		ClipboardMaxItems:      200,
		MainShortcut:           "", // Auto-negotiates Alt+Space -> Alt+Shift+Space
		SuperPanelShortcut:     "Alt+Shift+C",
		FeatureShortcuts:       map[string]string{},
		CustomAliases:          map[string][]string{},
		DisabledFeatures:       map[string]bool{},
		PinnedSuperPanel: map[string]bool{
			"clipboard.history":  true,
			"codec.json":         true,
			"codec.hash":         true,
			"codec.base64":       true,
			"codec.time":         true,
			"notes.scratchpad":   true,
			"color.convert":      true,
			"navigator.web_open": true,
		},
		ExtraAppDirs: nil,
		WebBangs: []WebBang{
			{Prefix: "g", Name: "Google Search", URLTemplate: "https://www.google.com/search?q=%s"},
			{Prefix: "gh", Name: "GitHub Search", URLTemplate: "https://github.com/search?q=%s"},
			{Prefix: "ddg", Name: "DuckDuckGo", URLTemplate: "https://duckduckgo.com/?q=%s"},
			{Prefix: "bd", Name: "Baidu Search", URLTemplate: "https://www.baidu.com/s?wd=%s"},
			{Prefix: "go", Name: "Go Packages (pkg.go.dev)", URLTemplate: "https://pkg.go.dev/search?q=%s"},
			{Prefix: "so", Name: "Stack Overflow", URLTemplate: "https://stackoverflow.com/search?q=%s"},
			{Prefix: "wiki", Name: "Wikipedia", URLTemplate: "https://en.wikipedia.org/w/index.php?search=%s"},
		},
	}
}

// ConfigStore manages thread-safe reading and atomic persistence of Config.
type ConfigStore struct {
	mu        sync.RWMutex
	path      string
	cfg       Config
	listeners []func(Config)
}

// NewConfigStore loads config from filePath or initializes DefaultConfig.
func NewConfigStore(filePath string) *ConfigStore {
	cs := &ConfigStore{
		path: filePath,
		cfg:  DefaultConfig(),
	}
	if filePath != "" {
		if data, err := os.ReadFile(filePath); err == nil {
			loaded := DefaultConfig()
			if json.Unmarshal(data, &loaded) == nil {
				ensureMaps(&loaded)
				cs.cfg = loaded
			}
		}
	}
	return cs
}

func ensureMaps(c *Config) {
	if c.FeatureShortcuts == nil {
		c.FeatureShortcuts = map[string]string{}
	}
	if c.CustomAliases == nil {
		c.CustomAliases = map[string][]string{}
	}
	if c.DisabledFeatures == nil {
		c.DisabledFeatures = map[string]bool{}
	}
	if c.PinnedSuperPanel == nil {
		c.PinnedSuperPanel = map[string]bool{}
	}
	if c.ClipboardMaxItems <= 0 {
		c.ClipboardMaxItems = 200
	}
	if c.ThemeMode == "" {
		c.ThemeMode = "system"
	}
}

// Get returns a copy of the current Config.
func (s *ConfigStore) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneConfig(s.cfg)
}

// Update mutates the config atomically, saves to disk, and notifies listeners.
func (s *ConfigStore) Update(fn func(*Config)) error {
	s.mu.Lock()
	next := cloneConfig(s.cfg)
	fn(&next)
	ensureMaps(&next)
	s.cfg = next
	listeners := append([]func(Config){}, s.listeners...)
	path := s.path
	s.mu.Unlock()

	var err error
	if path != "" {
		var data []byte
		data, err = json.MarshalIndent(next, "", "  ")
		if err == nil {
			err = WriteFileAtomic(path, data)
		}
	}
	for _, l := range listeners {
		l(cloneConfig(next))
	}
	return err
}

// OnChange registers a listener called whenever Config is updated.
func (s *ConfigStore) OnChange(fn func(Config)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listeners = append(s.listeners, fn)
}

func cloneConfig(c Config) Config {
	out := c
	out.FeatureShortcuts = make(map[string]string, len(c.FeatureShortcuts))
	for k, v := range c.FeatureShortcuts {
		out.FeatureShortcuts[k] = v
	}
	out.CustomAliases = make(map[string][]string, len(c.CustomAliases))
	for k, v := range c.CustomAliases {
		out.CustomAliases[k] = append([]string(nil), v...)
	}
	out.DisabledFeatures = make(map[string]bool, len(c.DisabledFeatures))
	for k, v := range c.DisabledFeatures {
		out.DisabledFeatures[k] = v
	}
	out.PinnedSuperPanel = make(map[string]bool, len(c.PinnedSuperPanel))
	for k, v := range c.PinnedSuperPanel {
		out.PinnedSuperPanel[k] = v
	}
	out.ExtraAppDirs = append([]string(nil), c.ExtraAppDirs...)
	out.WebBangs = append([]WebBang(nil), c.WebBangs...)
	return out
}

// WriteFileAtomic writes data to path via a sibling temporary file + rename.
func WriteFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
