package store

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/scriptk1d/myL4uncher/pkg/screencap"
)

// WebBang defines a quick web search prefix (e.g. "gh mygo" -> GitHub search).
type WebBang struct {
	Prefix      string `json:"prefix"`
	Name        string `json:"name"`
	URLTemplate string `json:"url_template"` // "%s" is replaced with URL-escaped query
}

// ExternalAppTarget configures a named external command target for sending screenshots.
type ExternalAppTarget struct {
	Name    string `json:"name"`
	Command string `json:"command"` // "{file}" or "%s" placeholder for image path
}

// MagnifierConfig customizes or hides the F1 snip pixel magnifier loupe.
type MagnifierConfig struct {
	Enabled       bool   `json:"enabled"`        // false = completely hide magnifier
	Style         string `json:"style"`          // "square" | "circle" | "compact" | "minimal"
	Zoom          int    `json:"zoom"`           // 4, 8, 12, 16
	ShowGrid      bool   `json:"show_grid"`      // draw pixel grid lines
	ShowCrosshair bool   `json:"show_crosshair"` // draw center pixel crosshair
	ColorFormat   string `json:"color_format"`   // "hex" | "rgb" | "hsl"
	Size          int    `json:"size"`           // loupe width in DIPs (120..240)
}

// DefaultMagnifierConfig returns the default sharp pixel-loupe configuration.
func DefaultMagnifierConfig() MagnifierConfig {
	return MagnifierConfig{
		Enabled:       true,
		Style:         "square",
		Zoom:          8,
		ShowGrid:      true,
		ShowCrosshair: true,
		ColorFormat:   "hex",
		Size:          160,
	}
}

// HotCornersConfig configures screen-corner trigger actions.
type HotCornersConfig struct {
	Enabled     bool   `json:"enabled"`
	DwellMs     int    `json:"dwell_ms"`     // 100..2000 ms hover dwell before triggering
	TopLeft     string `json:"top_left"`     // action ID or ""
	TopRight    string `json:"top_right"`    // action ID or ""
	BottomLeft  string `json:"bottom_left"`  // action ID or ""
	BottomRight string `json:"bottom_right"` // action ID or ""
}

// ScreenshotConfig stores all capture, annotation palette, pin, and export preferences.
type ScreenshotConfig struct {
	AutoSave            bool                     `json:"auto_save"`
	AutoSaveDir         string                   `json:"auto_save_dir"`
	AutoSaveTemplate    string                   `json:"auto_save_template"`
	AutoSaveFormat      string                   `json:"auto_save_format"` // "png" | "jpg"
	QuickSaveTemplate   string                   `json:"quick_save_template"`
	QuickSaveFormat     string                   `json:"quick_save_format"` // "png" | "jpg"
	DefaultUnit         string                   `json:"default_unit"`      // "px" | "dip"
	DefaultDelaySec     int                      `json:"default_delay_sec"`
	IncludeCursor       bool                     `json:"include_cursor"`
	HideOnManualSave    bool                     `json:"hide_on_manual_save"`
	ShadowEnabled       bool                     `json:"shadow_enabled"`
	ShadowRadius        int                      `json:"shadow_radius"`
	ShadowBorderWidth   int                      `json:"shadow_border_width"`
	CornerRadius        int                      `json:"corner_radius"`
	DefaultThumbW       int                      `json:"default_thumb_w"`
	DefaultThumbH       int                      `json:"default_thumb_h"`
	PinAllWorkspaces    bool                     `json:"pin_all_workspaces"`
	ExportQuality       int                      `json:"export_quality"` // 50..100 for JPEG; 100 = lossless PNG
	TextFontFamily      string                   `json:"text_font_family,omitempty"`
	DefaultTextSize     int                      `json:"default_text_size"`
	DefaultStrokeWidth  int                      `json:"default_stroke_width"`
	DefaultOutlineWidth int                      `json:"default_outline_width"`
	HistoryMaxItems     int                      `json:"history_max_items"`
	AutoDetectQR        bool                     `json:"auto_detect_qr"`
	AutoDetectWindows   bool                     `json:"auto_detect_windows"`
	Magnifier           MagnifierConfig          `json:"magnifier"`
	Palette             *screencap.PaletteConfig `json:"palette,omitempty"`
	ExternalApps        []ExternalAppTarget      `json:"external_apps,omitempty"`
}

// ScreenRecConfig stores default preferences for the Screen Recorder Studio and worker.
type ScreenRecConfig struct {
	DefaultFormat     string `json:"default_format"`    // "mkv" | "mp4" | "mov" | "webm" | "gif"
	DefaultFPS        int    `json:"default_fps"`       // 2..120
	DefaultQuality    string `json:"default_quality"`   // "low" | "medium" | "high"
	DefaultDelaySec   int    `json:"default_delay_sec"` // 0..10
	IncludeCursor     bool   `json:"include_cursor"`
	RecordAudio       bool   `json:"record_audio"`
	BackendPreference string `json:"backend_preference"` // "" | "portal-pipewire" | "ffmpeg-pipe" | "builtin-gif"
	ShowFloatingHUD   bool   `json:"show_floating_hud"`

	// Studio video encoder & output scaling settings.
	VideoEncoder     string `json:"video_encoder"`      // "auto" | "gpu" | "x264" | "hevc" | "vp9"
	RateControl      string `json:"rate_control"`       // "crf" | "cbr" | "vbr"
	CRF              int    `json:"crf"`                // 0 (preset) or 1..51
	VideoBitrateKbps int    `json:"video_bitrate_kbps"` // 0 (preset) or 300..100000
	KeyframeSec      int    `json:"keyframe_sec"`       // 0 (auto) or 1..10
	EncoderPreset    string `json:"encoder_preset"`     // "ultrafast" | "veryfast" | "fast" | "medium"
	OutputResolution string `json:"output_resolution"`  // "native" | "2560x1440" | "1920x1080" | "1280x720" | "854x480"
	ScaleFilter      string `json:"scale_filter"`       // "bicubic" | "lanczos" | "bilinear"
	AutoRemuxMP4     bool   `json:"auto_remux_mp4"`
	ReplayBufferSec  int    `json:"replay_buffer_sec"` // 0 = off, else 15..300

	// Studio dual-track audio mixer settings.
	RecordSystemAudio bool    `json:"record_system_audio"`
	SystemAudioDevice string  `json:"system_audio_device"`
	SystemAudioGainDB float64 `json:"system_audio_gain_db"`
	RecordMicAudio    bool    `json:"record_mic_audio"`
	MicAudioDevice    string  `json:"mic_audio_device"`
	MicAudioGainDB    float64 `json:"mic_audio_gain_db"`
	MicNoiseSuppress  bool    `json:"mic_noise_suppress"`
	AudioSampleRate   int     `json:"audio_sample_rate"` // 48000 | 44100
	AudioBitrateKbps  int     `json:"audio_bitrate_kbps"`
	AudioCodec        string  `json:"audio_codec"` // "aac" | "opus" | "flac"
}

// DefaultScreenRecConfig returns sensible cross-platform defaults for screen recording.
func DefaultScreenRecConfig() ScreenRecConfig {
	return ScreenRecConfig{
		DefaultFormat:     "mp4",
		DefaultFPS:        30,
		DefaultQuality:    "medium",
		DefaultDelaySec:   3,
		IncludeCursor:     true,
		RecordAudio:       false,
		BackendPreference: "",
		ShowFloatingHUD:   true,
		VideoEncoder:      "auto",
		RateControl:       "crf",
		CRF:               0,
		VideoBitrateKbps:  6000,
		KeyframeSec:       2,
		EncoderPreset:     "veryfast",
		OutputResolution:  "native",
		ScaleFilter:       "bicubic",
		AutoRemuxMP4:      true,
		ReplayBufferSec:   0,
		RecordSystemAudio: false,
		SystemAudioDevice: "default",
		SystemAudioGainDB: 0,
		RecordMicAudio:    false,
		MicAudioDevice:    "default",
		MicAudioGainDB:    0,
		MicNoiseSuppress:  true,
		AudioSampleRate:   48000,
		AudioBitrateKbps:  192,
		AudioCodec:        "aac",
	}
}

// DefaultScreenshotConfig returns sensible defaults for the refactored screenshot & pin suite.
func DefaultScreenshotConfig() ScreenshotConfig {
	pal := screencap.DefaultPaletteConfig()
	return ScreenshotConfig{
		AutoSave:            false,
		AutoSaveDir:         "",
		AutoSaveTemplate:    "Capture_{date}_{time}_{w}x{h}",
		AutoSaveFormat:      "png",
		QuickSaveTemplate:   "Capture_{date}_{time}_{w}x{h}",
		QuickSaveFormat:     "png",
		DefaultUnit:         "px",
		DefaultDelaySec:     0,
		IncludeCursor:       false,
		HideOnManualSave:    true,
		ShadowEnabled:       false,
		ShadowRadius:        18,
		ShadowBorderWidth:   1,
		CornerRadius:        0,
		DefaultThumbW:       160,
		DefaultThumbH:       100,
		PinAllWorkspaces:    true,
		ExportQuality:       100,
		TextFontFamily:      "Auto",
		DefaultTextSize:     20,
		DefaultStrokeWidth:  4,
		DefaultOutlineWidth: 0,
		HistoryMaxItems:     40,
		AutoDetectQR:        true,
		AutoDetectWindows:   true,
		Magnifier:           DefaultMagnifierConfig(),
		Palette:             &pal,
	}
}

// Panel position presets for summoning the Main Floating Panel.
const (
	PositionTopCenter = "top-center"
	PositionCenter    = "center"
	PositionCursor    = "cursor"
	PositionCustom    = "custom"

	BlurStyleFrosted     = "frosted"
	BlurStyleLiquidGlass = "liquid-glass"

	TrayActionToggleMain   = "toggle_main"
	TrayActionSnip         = "snip"
	TrayActionSnipLast     = "snip_last"
	TrayActionPinClipboard = "pin_clipboard"
	TrayActionTogglePins   = "toggle_pins"
	TrayActionSuperPanel   = "super_panel"
	TrayActionSettings     = "settings"
	TrayActionMenu         = "menu"
	TrayActionNone         = "none"
)

// Config holds all user-customizable launcher settings.
type Config struct {
	ConfigVersion           int                 `json:"config_version"`
	Language                string              `json:"language"`     // "zh-CN" or "en-US"
	ThemeMode               string              `json:"theme_mode"`   // "system", "light", "dark", "scheme"
	ThemeScheme             string              `json:"theme_scheme"` // nothing/theme built-in scheme name (e.g. "Catppuccin Mocha")
	ThemeFollowSystemAccent bool                `json:"theme_follow_system_accent"`
	UIZoomPct               int                 `json:"ui_zoom_pct"` // 50 .. 250
	GaussianBlur            bool                `json:"gaussian_blur"`
	BlurStyle               string              `json:"blur_style"`     // "frosted" | "liquid-glass"
	WindowOpacity           float64             `json:"window_opacity"` // 0.10 .. 1.00
	BlurChildWindows        bool                `json:"blur_child_windows"`
	SilentStartup           bool                `json:"silent_startup"`
	HideOnBlur              bool                `json:"hide_on_blur"`
	PanelPositionMode       string              `json:"panel_position_mode"` // "top-center", "center", "cursor", "custom"
	PanelOffsetYPct         int                 `json:"panel_offset_y_pct"`  // 1 .. 75 (used in top-center mode)
	PanelCustomX            int                 `json:"panel_custom_x"`
	PanelCustomY            int                 `json:"panel_custom_y"`
	HasCustomPanelPos       bool                `json:"has_custom_panel_pos"`
	AutoAttachClipboardSec  int                 `json:"auto_attach_clipboard_sec"`
	ClipboardMaxItems       int                 `json:"clipboard_max_items"`
	MainShortcut            string              `json:"main_shortcut"`
	SuperPanelShortcut      string              `json:"super_panel_shortcut"`
	FeatureShortcuts        map[string]string   `json:"feature_shortcuts"`    // featureCode -> accelerator
	ShortcutIgnoreApps      map[string][]string `json:"shortcut_ignore_apps"` // "*" | "main" | "super" | featureCode -> app process/title patterns
	CustomAliases           map[string][]string `json:"custom_aliases"`       // featureCode -> aliases
	DisabledFeatures        map[string]bool     `json:"disabled_features"`
	PinnedSuperPanel        map[string]bool     `json:"pinned_super_panel"`
	ExtraAppDirs            []string            `json:"extra_app_dirs"`
	ExcludedAppPatterns     []string            `json:"excluded_app_patterns"`
	WebBangs                []WebBang           `json:"web_bangs"`
	NotesDir                string              `json:"notes_dir"`
	OSSSync                 OSSSyncConfig       `json:"oss_sync"`
	KeePassLastDBPath       string              `json:"keepass_last_db_path"`
	KeePassLastKeyFile      string              `json:"keepass_last_key_file"`
	UpdateChannel           string              `json:"update_channel"` // "stable" | "prerelease"
	ScreenshotSaveDir       string              `json:"screenshot_save_dir"`
	ScreenshotExtCmd        string              `json:"screenshot_ext_cmd"`
	Screenshot              ScreenshotConfig    `json:"screenshot"`
	HotCorners              HotCornersConfig    `json:"hot_corners"`
	TrayLeftClickAction     string              `json:"tray_left_click_action"`
	TrayDoubleClickAction   string              `json:"tray_double_click_action"`
	TrayRightClickAction    string              `json:"tray_right_click_action"`
	ScreenRecSaveDir        string              `json:"screenrec_save_dir"`
	ScreenRec               ScreenRecConfig     `json:"screenrec"`
}

// DefaultWebBangs returns the built-in default web search bangs.
func DefaultWebBangs() []WebBang {
	return []WebBang{
		{Prefix: "g", Name: "Google", URLTemplate: "https://www.google.com/search?q=%s"},
		{Prefix: "gh", Name: "GitHub", URLTemplate: "https://github.com/search?q=%s"},
		{Prefix: "bd", Name: "Baidu", URLTemplate: "https://www.baidu.com/s?wd=%s"},
		{Prefix: "ddg", Name: "DuckDuckGo", URLTemplate: "https://duckduckgo.com/?q=%s"},
		{Prefix: "bili", Name: "Bilibili", URLTemplate: "https://search.bilibili.com/all?keyword=%s"},
		{Prefix: "go", Name: "Go Packages", URLTemplate: "https://pkg.go.dev/search?q=%s"},
		{Prefix: "so", Name: "Stack Overflow", URLTemplate: "https://stackoverflow.com/search?q=%s"},
		{Prefix: "wiki", Name: "Wikipedia", URLTemplate: "https://zh.wikipedia.org/w/index.php?search=%s"},
	}
}

// DefaultConfig returns sensible out-of-the-box defaults across platforms.
func DefaultConfig() Config {
	return Config{
		ConfigVersion:           9,
		Language:                "zh-CN",
		ThemeMode:               "system",
		ThemeScheme:             "Catppuccin Mocha",
		ThemeFollowSystemAccent: true,
		UIZoomPct:               100,
		GaussianBlur:            false,
		BlurStyle:               BlurStyleFrosted,
		WindowOpacity:           1.0,
		BlurChildWindows:        false,
		SilentStartup:           false,
		HideOnBlur:              true,
		PanelPositionMode:       PositionTopCenter,
		PanelOffsetYPct:         22,
		AutoAttachClipboardSec:  0,
		ClipboardMaxItems:       200,
		MainShortcut:            "Alt+Space",
		SuperPanelShortcut:      "Alt+Shift+C",
		FeatureShortcuts: map[string]string{
			"screenshot.snip":          "F1",
			"screenshot.pin_clipboard": "F2",
		},
		ShortcutIgnoreApps: map[string][]string{},
		CustomAliases:      map[string][]string{},
		DisabledFeatures:   map[string]bool{},
		PinnedSuperPanel: map[string]bool{
			"clipboard.history":        true,
			"crypto.workbench":         true,
			"crypto.json":              true,
			"crypto.diff":              true,
			"keepass.vault":            true,
			"fileshare.http":           true,
			"nettopo.local":            true,
			"notes.scratchpad":         true,
			"color.convert":            true,
			"navigator.web_open":       true,
			"screenshot.snip":          true,
			"screenshot.pin_clipboard": true,
			"screenrec.studio":         true,
		},
		ExtraAppDirs:          nil,
		ExcludedAppPatterns:   nil,
		WebBangs:              DefaultWebBangs(),
		OSSSync:               DefaultOSSSyncConfig(),
		Screenshot:            DefaultScreenshotConfig(),
		ScreenRec:             DefaultScreenRecConfig(),
		HotCorners:            HotCornersConfig{Enabled: false, DwellMs: 250},
		TrayLeftClickAction:   TrayActionToggleMain,
		TrayDoubleClickAction: TrayActionSnip,
		TrayRightClickAction:  TrayActionMenu,
	}
}

var defaultReadOnlySnapshot = DefaultConfig()

// DefaultSnapshot returns a shared immutable pointer to out-of-the-box default settings.
func DefaultSnapshot() *Config {
	return &defaultReadOnlySnapshot
}

// ConfigStore manages thread-safe reading and coalesced background atomic persistence of Config.
type ConfigStore struct {
	mu        sync.RWMutex
	writeMu   sync.Mutex
	path      string
	cfg       Config
	snap      atomic.Pointer[Config]
	gen       atomic.Uint64
	dirty     bool
	listeners []func(Config)
	saveCh    chan struct{}
}

// NewConfigStore loads config from filePath or initializes DefaultConfig.
func NewConfigStore(filePath string) *ConfigStore {
	cs := &ConfigStore{
		path:   filePath,
		cfg:    DefaultConfig(),
		saveCh: make(chan struct{}, 1),
	}
	if filePath != "" {
		if data, err := os.ReadFile(filePath); err == nil {
			loaded := DefaultConfig()
			loaded.ConfigVersion = 0
			var rawKeys map[string]json.RawMessage
			if json.Unmarshal(data, &rawKeys) == nil {
				if _, ok := rawKeys["feature_shortcuts"]; ok {
					loaded.FeatureShortcuts = nil
				}
				if _, ok := rawKeys["shortcut_ignore_apps"]; ok {
					loaded.ShortcutIgnoreApps = nil
				}
				if _, ok := rawKeys["custom_aliases"]; ok {
					loaded.CustomAliases = nil
				}
				if _, ok := rawKeys["disabled_features"]; ok {
					loaded.DisabledFeatures = nil
				}
				if _, ok := rawKeys["pinned_super_panel"]; ok {
					loaded.PinnedSuperPanel = nil
				}
			}
			if json.Unmarshal(data, &loaded) == nil {
				migrated := loaded.ConfigVersion < 9
				normalizeConfig(&loaded)
				cs.cfg = loaded
				if migrated {
					if migratedData, mErr := json.MarshalIndent(loaded, "", "  "); mErr == nil {
						_ = WriteFileAtomic(filePath, migratedData)
					}
				}
			}
		}
	}
	initSnap := cloneConfig(cs.cfg)
	cs.snap.Store(&initSnap)
	cs.gen.Store(1)
	if filePath != "" {
		go cs.writerLoop()
	}
	return cs
}

func normalizeConfig(c *Config) {
	if c.ConfigVersion < 2 {
		if c.MainShortcut == "" {
			c.MainShortcut = "Alt+Space"
		}
	}
	if c.ConfigVersion < 3 {
		if c.AutoAttachClipboardSec == 5 {
			c.AutoAttachClipboardSec = 0
		}
	}
	if c.ConfigVersion < 4 {
		if c.PinnedSuperPanel != nil {
			for _, k := range []string{"crypto.workbench", "keepass.vault", "fileshare.http", "nettopo.local"} {
				if _, exists := c.PinnedSuperPanel[k]; !exists {
					c.PinnedSuperPanel[k] = true
				}
			}
		}
		c.ConfigVersion = 4
	}
	if c.ConfigVersion < 5 {
		if c.PinnedSuperPanel != nil {
			for _, k := range []string{"screenshot.studio", "screenshot.pin_clipboard", "screenrec.studio"} {
				if _, exists := c.PinnedSuperPanel[k]; !exists {
					c.PinnedSuperPanel[k] = true
				}
			}
		}
		c.ConfigVersion = 5
	}
	if c.ConfigVersion < 6 {
		if c.FeatureShortcuts == nil {
			c.FeatureShortcuts = map[string]string{}
		}
		if c.FeatureShortcuts["screenshot.snip"] == "" && strings.EqualFold(strings.TrimSpace(c.FeatureShortcuts["screenshot.studio"]), "F1") {
			delete(c.FeatureShortcuts, "screenshot.studio")
			c.FeatureShortcuts["screenshot.snip"] = "F1"
		}
		used := map[string]bool{c.MainShortcut: true, c.SuperPanelShortcut: true}
		for _, v := range c.FeatureShortcuts {
			if v != "" {
				used[v] = true
			}
		}
		if c.FeatureShortcuts["screenshot.snip"] == "" && !used["F1"] {
			c.FeatureShortcuts["screenshot.snip"] = "F1"
		}
		if c.FeatureShortcuts["screenshot.pin_clipboard"] == "" && !used["F2"] {
			c.FeatureShortcuts["screenshot.pin_clipboard"] = "F2"
		}
		if c.PinnedSuperPanel != nil {
			delete(c.PinnedSuperPanel, "screenshot.studio")
			c.PinnedSuperPanel["screenshot.snip"] = true
			c.PinnedSuperPanel["screenshot.pin_clipboard"] = true
		}
		c.ConfigVersion = 6
	}
	if c.ConfigVersion < 7 {
		if c.FeatureShortcuts == nil {
			c.FeatureShortcuts = map[string]string{}
		}
		if strings.EqualFold(strings.TrimSpace(c.FeatureShortcuts["screenshot.studio"]), "F1") {
			snipCur := strings.TrimSpace(c.FeatureShortcuts["screenshot.snip"])
			if snipCur == "" || strings.EqualFold(snipCur, "F1") {
				delete(c.FeatureShortcuts, "screenshot.studio")
				c.FeatureShortcuts["screenshot.snip"] = "F1"
			}
		}
		c.ConfigVersion = 7
	}
	if c.ConfigVersion < 8 {
		c.ThemeFollowSystemAccent = true
		c.Screenshot.HideOnManualSave = true
		c.Screenshot.PinAllWorkspaces = true
		if c.Screenshot.Magnifier.Style == "" {
			c.Screenshot.Magnifier = DefaultMagnifierConfig()
		}
		if c.TrayLeftClickAction == "" {
			c.TrayLeftClickAction = TrayActionToggleMain
		}
		if c.TrayDoubleClickAction == "" {
			c.TrayDoubleClickAction = TrayActionSnip
		}
		if c.TrayRightClickAction == "" {
			c.TrayRightClickAction = TrayActionMenu
		}
		c.ConfigVersion = 8
	}
	if c.ConfigVersion < 9 {
		c.Screenshot.AutoDetectQR = true
		c.Screenshot.AutoDetectWindows = true
		if c.ScreenRec.DefaultFormat == "" {
			c.ScreenRec = DefaultScreenRecConfig()
		}
		c.ConfigVersion = 9
	}
	if c.Language != "en-US" && c.Language != "zh-CN" {
		c.Language = "zh-CN"
	}
	switch c.ThemeMode {
	case "system", "light", "dark", "scheme":
	default:
		c.ThemeMode = "system"
	}
	if c.ThemeScheme == "" {
		c.ThemeScheme = "Catppuccin Mocha"
	}
	if c.UIZoomPct < 50 || c.UIZoomPct > 250 {
		if c.UIZoomPct == 0 {
			c.UIZoomPct = 100
		} else if c.UIZoomPct < 50 {
			c.UIZoomPct = 50
		} else {
			c.UIZoomPct = 250
		}
	}
	if c.BlurStyle != BlurStyleFrosted && c.BlurStyle != BlurStyleLiquidGlass {
		c.BlurStyle = BlurStyleLiquidGlass
	}
	if c.WindowOpacity < 0.10 || c.WindowOpacity > 1.0 {
		c.WindowOpacity = 1.0
	}
	switch c.PanelPositionMode {
	case PositionTopCenter, PositionCenter, PositionCursor, PositionCustom:
	default:
		c.PanelPositionMode = PositionTopCenter
	}
	if c.PanelOffsetYPct < 1 || c.PanelOffsetYPct > 75 {
		if c.PanelOffsetYPct <= 0 {
			c.PanelOffsetYPct = 22
		} else {
			c.PanelOffsetYPct = 75
		}
	}
	if c.AutoAttachClipboardSec < 0 {
		c.AutoAttachClipboardSec = 0
	}
	if c.FeatureShortcuts == nil {
		c.FeatureShortcuts = map[string]string{}
	}
	if c.ShortcutIgnoreApps == nil {
		c.ShortcutIgnoreApps = map[string][]string{}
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
	switch c.OSSSync.Provider {
	case OSSProviderAliyun, OSSProviderAWSS3, OSSProviderTencentCOS, OSSProviderCloudflare, OSSProviderMinIO:
	default:
		c.OSSSync.Provider = OSSProviderAliyun
	}
	if strings.TrimSpace(c.OSSSync.Prefix) == "" {
		c.OSSSync.Prefix = "myl4uncher/notes/"
	}
	if c.OSSSync.SyncIntervalMin <= 0 {
		c.OSSSync.SyncIntervalMin = 15
	}

	// Normalize Screenshot, Magnifier, HotCorners, and Tray action settings.
	if strings.TrimSpace(c.Screenshot.AutoSaveTemplate) == "" {
		c.Screenshot.AutoSaveTemplate = "Capture_{date}_{time}_{w}x{h}"
	}
	if c.Screenshot.AutoSaveFormat != "jpg" && c.Screenshot.AutoSaveFormat != "png" {
		c.Screenshot.AutoSaveFormat = "png"
	}
	if strings.TrimSpace(c.Screenshot.QuickSaveTemplate) == "" {
		c.Screenshot.QuickSaveTemplate = "Capture_{date}_{time}_{w}x{h}"
	}
	if c.Screenshot.QuickSaveFormat != "jpg" && c.Screenshot.QuickSaveFormat != "png" {
		c.Screenshot.QuickSaveFormat = "png"
	}
	if c.Screenshot.DefaultUnit != "dip" {
		c.Screenshot.DefaultUnit = "px"
	}
	if c.Screenshot.DefaultDelaySec < 0 || c.Screenshot.DefaultDelaySec > 30 {
		c.Screenshot.DefaultDelaySec = 0
	}
	if c.Screenshot.ShadowRadius < 0 || c.Screenshot.ShadowRadius > 60 {
		c.Screenshot.ShadowRadius = 18
	}
	if c.Screenshot.ShadowBorderWidth < 0 || c.Screenshot.ShadowBorderWidth > 12 {
		c.Screenshot.ShadowBorderWidth = 1
	}
	if c.Screenshot.CornerRadius < 0 || c.Screenshot.CornerRadius > 64 {
		c.Screenshot.CornerRadius = 0
	}
	if c.Screenshot.DefaultThumbW < 48 || c.Screenshot.DefaultThumbW > 600 {
		c.Screenshot.DefaultThumbW = 160
	}
	if c.Screenshot.DefaultThumbH < 48 || c.Screenshot.DefaultThumbH > 600 {
		c.Screenshot.DefaultThumbH = 100
	}
	switch c.Screenshot.Magnifier.Style {
	case "square", "circle", "compact", "minimal":
	default:
		c.Screenshot.Magnifier.Style = "square"
	}
	if c.Screenshot.Magnifier.Zoom < 4 || c.Screenshot.Magnifier.Zoom > 16 {
		c.Screenshot.Magnifier.Zoom = 8
	}
	switch c.Screenshot.Magnifier.ColorFormat {
	case "hex", "rgb", "hsl":
	default:
		c.Screenshot.Magnifier.ColorFormat = "hex"
	}
	if c.Screenshot.Magnifier.Size < 120 || c.Screenshot.Magnifier.Size > 260 {
		c.Screenshot.Magnifier.Size = 160
	}
	if c.Screenshot.ExportQuality < 50 || c.Screenshot.ExportQuality > 100 {
		c.Screenshot.ExportQuality = 100
	}
	if strings.TrimSpace(c.Screenshot.TextFontFamily) == "" {
		c.Screenshot.TextFontFamily = "Auto"
	}
	if c.Screenshot.DefaultTextSize < 10 || c.Screenshot.DefaultTextSize > 96 {
		c.Screenshot.DefaultTextSize = 20
	}
	if c.Screenshot.DefaultStrokeWidth < 1 || c.Screenshot.DefaultStrokeWidth > 24 {
		c.Screenshot.DefaultStrokeWidth = 4
	}
	if c.Screenshot.DefaultOutlineWidth < 0 || c.Screenshot.DefaultOutlineWidth > 5 {
		c.Screenshot.DefaultOutlineWidth = 0
	}
	if c.Screenshot.HistoryMaxItems < 5 || c.Screenshot.HistoryMaxItems > 200 {
		c.Screenshot.HistoryMaxItems = 40
	}
	switch c.ScreenRec.DefaultFormat {
	case "mkv", "mp4", "mov", "webm", "gif":
	default:
		c.ScreenRec.DefaultFormat = "mp4"
	}
	if c.ScreenRec.DefaultFPS < 2 || c.ScreenRec.DefaultFPS > 120 {
		c.ScreenRec.DefaultFPS = 30
	}
	switch c.ScreenRec.DefaultQuality {
	case "low", "medium", "high":
	default:
		c.ScreenRec.DefaultQuality = "medium"
	}
	if c.ScreenRec.DefaultDelaySec < 0 || c.ScreenRec.DefaultDelaySec > 10 {
		c.ScreenRec.DefaultDelaySec = 3
	}
	switch c.ScreenRec.BackendPreference {
	case "", "portal-pipewire", "ffmpeg-pipe", "builtin-gif":
	default:
		c.ScreenRec.BackendPreference = ""
	}
	switch c.ScreenRec.VideoEncoder {
	case "auto", "gpu", "x264", "hevc", "vp9":
	default:
		c.ScreenRec.VideoEncoder = "auto"
	}
	switch c.ScreenRec.RateControl {
	case "crf", "cbr", "vbr":
	default:
		c.ScreenRec.RateControl = "crf"
	}
	if c.ScreenRec.CRF < 0 || c.ScreenRec.CRF > 51 {
		c.ScreenRec.CRF = 0
	}
	if c.ScreenRec.VideoBitrateKbps < 300 || c.ScreenRec.VideoBitrateKbps > 100000 {
		c.ScreenRec.VideoBitrateKbps = 6000
	}
	if c.ScreenRec.KeyframeSec < 0 || c.ScreenRec.KeyframeSec > 10 {
		c.ScreenRec.KeyframeSec = 2
	}
	switch c.ScreenRec.EncoderPreset {
	case "ultrafast", "superfast", "veryfast", "faster", "fast", "medium":
	default:
		c.ScreenRec.EncoderPreset = "veryfast"
	}
	if c.ScreenRec.OutputResolution == "" {
		c.ScreenRec.OutputResolution = "native"
	}
	switch c.ScreenRec.ScaleFilter {
	case "bicubic", "lanczos", "bilinear":
	default:
		c.ScreenRec.ScaleFilter = "bicubic"
	}
	if c.ScreenRec.ReplayBufferSec < 0 || c.ScreenRec.ReplayBufferSec > 300 {
		c.ScreenRec.ReplayBufferSec = 0
	}
	if c.ScreenRec.AudioSampleRate != 44100 && c.ScreenRec.AudioSampleRate != 48000 {
		c.ScreenRec.AudioSampleRate = 48000
	}
	if c.ScreenRec.AudioBitrateKbps < 64 || c.ScreenRec.AudioBitrateKbps > 512 {
		c.ScreenRec.AudioBitrateKbps = 192
	}
	switch c.ScreenRec.AudioCodec {
	case "aac", "opus", "flac":
	default:
		c.ScreenRec.AudioCodec = "aac"
	}
	if c.Screenshot.Palette == nil {
		defPal := screencap.DefaultPaletteConfig()
		c.Screenshot.Palette = &defPal
	} else {
		c.Screenshot.Palette.Normalize()
	}
	if c.HotCorners.DwellMs < 80 || c.HotCorners.DwellMs > 2000 {
		c.HotCorners.DwellMs = 250
	}
	if c.TrayLeftClickAction == "" {
		c.TrayLeftClickAction = TrayActionToggleMain
	}
	if c.TrayDoubleClickAction == "" {
		c.TrayDoubleClickAction = TrayActionSnip
	}
	if c.TrayRightClickAction == "" {
		c.TrayRightClickAction = TrayActionMenu
	}
}

// Get returns an independent deep copy of the current Config.
func (s *ConfigStore) Get() Config {
	if s == nil {
		return DefaultConfig()
	}
	if p := s.snap.Load(); p != nil {
		return cloneConfig(*p)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneConfig(s.cfg)
}

// Snapshot returns an immutable read-only pointer to the active Config with zero locks
// and zero heap allocations. Callers MUST NOT mutate fields or maps on the returned struct.
func (s *ConfigStore) Snapshot() *Config {
	if s == nil {
		return &defaultReadOnlySnapshot
	}
	if p := s.snap.Load(); p != nil {
		return p
	}
	return &defaultReadOnlySnapshot
}

// Generation returns a monotonic counter incremented on every Update.
func (s *ConfigStore) Generation() uint64 {
	if s == nil {
		return 0
	}
	return s.gen.Load()
}

func (s *ConfigStore) writerLoop() {
	for range s.saveCh {
		_ = s.Flush()
	}
}

// Flush synchronously writes any pending config changes to disk and waits for any in-flight write to complete.
func (s *ConfigStore) Flush() error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	select {
	case <-s.saveCh:
	default:
	}

	s.mu.Lock()
	if !s.dirty || s.path == "" {
		s.mu.Unlock()
		return nil
	}
	snap := cloneConfig(s.cfg)
	path := s.path
	s.dirty = false
	s.mu.Unlock()

	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		s.mu.Lock()
		s.dirty = true
		s.mu.Unlock()
		return err
	}
	if err := WriteFileAtomic(path, data); err != nil {
		s.mu.Lock()
		s.dirty = true
		s.mu.Unlock()
		return err
	}
	return nil
}

// Update mutates the config atomically in memory, schedules coalesced async disk persistence, and notifies listeners.
func (s *ConfigStore) Update(fn func(*Config)) error {
	s.mu.Lock()
	next := cloneConfig(s.cfg)
	fn(&next)
	normalizeConfig(&next)
	s.cfg = next
	immut := cloneConfig(next)
	s.snap.Store(&immut)
	s.gen.Add(1)
	if s.path != "" {
		s.dirty = true
	}
	listeners := append([]func(Config){}, s.listeners...)
	hasPath := s.path != ""
	s.mu.Unlock()

	if hasPath {
		select {
		case s.saveCh <- struct{}{}:
		default:
		}
	}
	for _, l := range listeners {
		l(cloneConfig(next))
	}
	return nil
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
		if v != "" {
			out.FeatureShortcuts[k] = v
		}
	}
	out.ShortcutIgnoreApps = make(map[string][]string, len(c.ShortcutIgnoreApps))
	for k, v := range c.ShortcutIgnoreApps {
		out.ShortcutIgnoreApps[k] = append([]string(nil), v...)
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
	out.ExcludedAppPatterns = append([]string(nil), c.ExcludedAppPatterns...)
	out.WebBangs = append([]WebBang(nil), c.WebBangs...)
	out.Screenshot.ExternalApps = append([]ExternalAppTarget(nil), c.Screenshot.ExternalApps...)
	if c.Screenshot.Palette != nil {
		cp := c.Screenshot.Palette.Clone()
		out.Screenshot.Palette = &cp
	}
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
