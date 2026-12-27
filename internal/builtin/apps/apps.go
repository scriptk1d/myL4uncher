package apps

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/search"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
)

type indexedApp struct {
	app    mygo.InstalledApp
	where  string
	target search.Target
}

// Provider indexes installed desktop applications and exposes system quick commands.
type Provider struct {
	cfgStore *store.ConfigStore
	dataDir  string

	mu      sync.RWMutex
	apps    []indexedApp
	loading bool

	iconMu sync.Mutex
	icons  map[string]*ui.Bitmap

	onUpdated func()
}

// NewProvider creates an application launcher and system command provider.
func NewProvider(cfgStore *store.ConfigStore, dataDir string, onUpdated func()) *Provider {
	return &Provider{
		cfgStore:  cfgStore,
		dataDir:   dataDir,
		icons:     map[string]*ui.Bitmap{},
		onUpdated: onUpdated,
	}
}

// Count returns the currently indexed application count.
func (p *Provider) Count() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.apps)
}

// RefreshAsync scans installed OS applications and user-configured extra directories off the main thread.
func (p *Provider) RefreshAsync() {
	p.mu.Lock()
	if p.loading {
		p.mu.Unlock()
		return
	}
	p.loading = true
	p.mu.Unlock()

	go func() {
		installed, _ := mygo.Shell.InstalledApps()
		extra := p.scanExtraDirs()

		seen := map[string]bool{}
		var list []indexedApp
		for _, a := range append(installed, extra...) {
			key := a.Path
			if key == "" {
				key = a.ID
			}
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			loc := describeLocation(a)
			var aliases []string
			base := strings.TrimSuffix(filepath.Base(a.Path), filepath.Ext(a.Path))
			if base != "" && !strings.EqualFold(base, a.Name) {
				aliases = append(aliases, base)
			}
			if idShort := cleanDesktopID(a.ID); idShort != "" && !strings.EqualFold(idShort, a.Name) {
				aliases = append(aliases, idShort)
			}
			list = append(list, indexedApp{
				app:    a,
				where:  loc,
				target: search.NewTarget("app:"+key, a.Name, loc, aliases, 15),
			})
		}

		p.mu.Lock()
		p.apps = list
		p.loading = false
		p.mu.Unlock()

		if p.onUpdated != nil {
			p.onUpdated()
		}
	}()
}

func (p *Provider) scanExtraDirs() []mygo.InstalledApp {
	if p.cfgStore == nil {
		return nil
	}
	dirs := p.cfgStore.Get().ExtraAppDirs
	var out []mygo.InstalledApp
	for _, dir := range dirs {
		expanded := core.ExpandUserPath(dir)
		entries, err := os.ReadDir(expanded)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			name := ent.Name()
			full := filepath.Join(expanded, name)
			ext := strings.ToLower(filepath.Ext(name))
			switch runtime.GOOS {
			case "darwin":
				if ext == ".app" {
					title := strings.TrimSuffix(name, ".app")
					out = append(out, mygo.InstalledApp{Name: title, ID: full, Path: full})
				}
			case "windows":
				if ext == ".exe" || ext == ".lnk" {
					title := strings.TrimSuffix(name, ext)
					out = append(out, mygo.InstalledApp{Name: title, ID: full, Path: full})
				}
			default:
				if ext == ".desktop" || ext == ".appimage" {
					title := strings.TrimSuffix(name, filepath.Ext(name))
					out = append(out, mygo.InstalledApp{Name: title, ID: name, Path: full})
				}
			}
		}
	}
	return out
}

// Manifest returns the built-in manifest for application search and system commands.
func (p *Provider) Manifest() core.ToolManifest {
	return core.ToolManifest{
		ID:          "apps",
		Name:        "Applications & System",
		Description: "Launch installed applications with Pinyin/fuzzy matching and run system actions",
		Icon:        uikit.IconApps,
		Features: []core.FeatureSpec{
			{
				Code:     "apps.theme_toggle",
				Title:    "Toggle Dark / Light Mode",
				Subtitle: "Switch application appearance between dark and light themes",
				Keywords: []string{"dark", "light", "theme", "appearance", "深色", "浅色", "暗黑", "主题"},
				Mode:     core.ModeInstantAction,
				Triggers: []core.TriggerRule{{Kind: core.TriggerKeyword, Keyword: "theme"}},
			},
			{
				Code:     "apps.reload_index",
				Title:    "Reload Application Index",
				Subtitle: "Rescan installed desktop applications and clear cached icons",
				Keywords: []string{"reload", "refresh", "reindex", "rescan", "刷新应用", "重建索引"},
				Mode:     core.ModeInstantAction,
				Triggers: []core.TriggerRule{{Kind: core.TriggerKeyword, Keyword: "reindex"}},
			},
			{
				Code:     "apps.open_userdata",
				Title:    "Open Data Directory",
				Subtitle: "Reveal myL4uncher configuration, clipboard, and notes folder",
				Keywords: []string{"userdata", "config folder", "data dir", "数据目录", "配置目录"},
				Mode:     core.ModeInstantAction,
				Triggers: []core.TriggerRule{{Kind: core.TriggerKeyword, Keyword: "userdata"}},
			},
			{
				Code:       "settings.open",
				Title:      "Settings & Preferences",
				Subtitle:   "Configure global shortcuts, appearance, built-in tools, and web bangs",
				Keywords:   []string{"settings", "preferences", "config", "hotkey", "shortcut", "设置", "偏好", "快捷键"},
				Mode:       core.ModeWindow,
				SuperPanel: true,
				Triggers:   []core.TriggerRule{{Kind: core.TriggerKeyword, Keyword: "settings"}},
			},
			{
				Code:     "apps.quit",
				Title:    "Quit myL4uncher",
				Subtitle: "Exit the background launcher process completely",
				Keywords: []string{"quit", "exit", "退出"},
				Mode:     core.ModeInstantAction,
				Triggers: []core.TriggerRule{{Kind: core.TriggerKeyword, Keyword: "quit"}},
			},
		},
	}
}

// DynamicCandidates matches installed applications against query.
func (p *Provider) DynamicCandidates(query string, payload core.Payload) []core.Candidate {
	q := strings.TrimSpace(query)
	// When a non-empty clipboard payload chip is explicitly attached and query is empty,
	// let context-matched built-in tools take priority over the full installed app list.
	if q == "" && !payload.IsEmpty() {
		return nil
	}

	p.mu.RLock()
	snapshot := p.apps
	p.mu.RUnlock()

	var out []core.Candidate
	for _, item := range snapshot {
		if q == "" {
			continue
		}
		score, ok := search.Score(item.target, q)
		if !ok {
			continue
		}
		appCopy := item.app
		whereCopy := item.where
		id := item.target.ID
		out = append(out, core.Candidate{
			ID:       id,
			ToolID:   "apps",
			Title:    appCopy.Name,
			Subtitle: whereCopy,
			Badge:    "Application",
			Score:    score,
			Icon:     uikit.IconApps,
			Bitmap:   func() *ui.Bitmap { return p.iconBitmap(appCopy) },
			Mode:     core.ModeInstantAction,
			Activate: func(host core.HostContext) {
				host.HideLauncher()
				_ = mygo.Shell.LaunchApp(appCopy)
			},
			SecondaryActions: func(host core.HostContext) []core.ActionItem {
				actions := []core.ActionItem{
					{
						ID:    "launch",
						Title: "Open Application",
						Run: func() {
							host.HideLauncher()
							_ = mygo.Shell.LaunchApp(appCopy)
						},
					},
				}
				if appCopy.Path != "" && !strings.HasPrefix(appCopy.Path, "shell:") {
					actions = append(actions,
						core.ActionItem{
							ID:     "reveal",
							Title:  "Reveal in File Manager",
							Detail: appCopy.Path,
							Run: func() {
								host.HideLauncher()
								_ = mygo.Shell.RevealItem(appCopy.Path)
							},
						},
						core.ActionItem{
							ID:     "copy-path",
							Title:  "Copy Application Path",
							Detail: appCopy.Path,
							Run: func() {
								host.CopyText(appCopy.Path)
								host.Toast("Copied application path")
							},
						},
					)
				}
				return actions
			},
		})
	}
	return out
}

// OpenSession is unused for apps since all app features are instant or window actions.
func (p *Provider) OpenSession(core.SessionContext) core.ToolSession { return nil }

// ExecuteInstant handles built-in system commands.
func (p *Provider) ExecuteInstant(featureCode string, _ string, _ core.Payload, host core.HostContext) bool {
	switch featureCode {
	case "apps.theme_toggle":
		next := "dark"
		if mygo.Theme.IsDark() {
			next = "light"
			mygo.Theme.SetSource(mygo.ThemeLight)
		} else {
			mygo.Theme.SetSource(mygo.ThemeDark)
		}
		if p.cfgStore != nil {
			_ = p.cfgStore.Update(func(c *store.Config) { c.ThemeMode = next })
		}
		host.Toast("Switched to " + next + " theme")
		return true
	case "apps.reload_index":
		p.iconMu.Lock()
		p.icons = map[string]*ui.Bitmap{}
		p.iconMu.Unlock()
		p.RefreshAsync()
		host.Toast("Refreshing application index…")
		return true
	case "apps.open_userdata":
		if p.dataDir != "" {
			host.HideLauncher()
			_ = mygo.Shell.OpenPath(p.dataDir)
		}
		return true
	case "apps.quit":
		mygo.App.Quit()
		return true
	}
	return false
}

func (p *Provider) iconBitmap(app mygo.InstalledApp) *ui.Bitmap {
	if app.Path == "" {
		return nil
	}
	p.iconMu.Lock()
	if bmp, exists := p.icons[app.Path]; exists {
		p.iconMu.Unlock()
		return bmp
	}
	p.iconMu.Unlock()

	scale := 1.0
	for _, d := range mygo.Screen.Displays() {
		scale = max(scale, d.ScaleFactor)
	}
	var bmp *ui.Bitmap
	if data, err := mygo.Shell.FileIcon(app.Path, int(28*scale)); err == nil {
		bmp, _ = ui.DecodeBitmap(data)
	}
	p.iconMu.Lock()
	p.icons[app.Path] = bmp
	p.iconMu.Unlock()
	return bmp
}

func describeLocation(app mygo.InstalledApp) string {
	switch runtime.GOOS {
	case "darwin":
		dir := filepath.Dir(app.Path)
		if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(dir, home) {
			return "~" + dir[len(home):]
		}
		return strings.TrimPrefix(dir, "/")
	case "windows":
		if idx := strings.LastIndex(app.ID, `\`); idx >= 0 {
			return app.ID[idx+1:]
		}
		return "Application"
	default:
		return strings.TrimSuffix(app.ID, ".desktop")
	}
}

func cleanDesktopID(id string) string {
	s := strings.TrimSuffix(id, ".desktop")
	if idx := strings.LastIndexByte(s, '.'); idx >= 0 && idx+1 < len(s) {
		return s[idx+1:]
	}
	return s
}
