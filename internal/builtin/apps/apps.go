package apps

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/search"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
)

type indexedApp struct {
	app    mygo.InstalledApp
	nameZH string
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
		var excluded []string
		if p.cfgStore != nil {
			excluded = p.cfgStore.Get().ExcludedAppPatterns
		}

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

			var nameZH string
			var extraTokens []string
			if runtime.GOOS == "linux" && strings.HasSuffix(strings.ToLower(a.Path), ".desktop") {
				nameZH, extraTokens = parseDesktopEntryAliases(a.Path)
			}

			if matchesExcludedPattern(a, nameZH, excluded) {
				continue
			}

			loc := describeLocation(a)
			var aliases []string
			base := strings.TrimSuffix(filepath.Base(a.Path), filepath.Ext(a.Path))
			if base != "" && !strings.EqualFold(base, a.Name) {
				aliases = append(aliases, base)
			}
			if idShort := cleanDesktopID(a.ID); idShort != "" && !strings.EqualFold(idShort, a.Name) {
				aliases = append(aliases, idShort)
			}
			aliases = append(aliases, extraTokens...)
			if nameZH != "" && !strings.EqualFold(nameZH, a.Name) {
				aliases = append(aliases, a.Name, nameZH)
			}

			list = append(list, indexedApp{
				app:    a,
				nameZH: nameZH,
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

func matchesExcludedPattern(a mygo.InstalledApp, nameZH string, patterns []string) bool {
	if len(patterns) == 0 {
		return false
	}
	fields := []string{
		strings.ToLower(a.Name),
		strings.ToLower(a.ID),
		strings.ToLower(a.Path),
		strings.ToLower(nameZH),
	}
	for _, raw := range patterns {
		pat := strings.ToLower(strings.TrimSpace(raw))
		if pat == "" {
			continue
		}
		isGlob := strings.ContainsAny(pat, "*?[")
		for _, f := range fields {
			if f == "" {
				continue
			}
			if isGlob {
				if ok, err := filepath.Match(pat, f); err == nil && ok {
					return true
				}
				if ok, err := filepath.Match(pat, filepath.Base(f)); err == nil && ok {
					return true
				}
			}
			if strings.Contains(f, pat) {
				return true
			}
		}
	}
	return false
}

// parseDesktopEntryAliases extracts localized Chinese names and search keywords from a freedesktop .desktop file.
func parseDesktopEntryAliases(path string) (string, []string) {
	f, err := os.Open(path)
	if err != nil {
		return "", nil
	}
	defer f.Close()

	var nameZH string
	var tokens []string
	inEntry := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			inEntry = line == "[Desktop Entry]"
			if !inEntry && nameZH != "" {
				break
			}
			continue
		}
		if !inEntry {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || v == "" {
			continue
		}
		switch k {
		case "Name[zh_CN]", "Name[zh_TW]", "Name[zh]":
			if nameZH == "" {
				nameZH = v
			}
			tokens = append(tokens, v)
		case "GenericName", "GenericName[zh_CN]":
			tokens = append(tokens, v)
		case "Keywords", "Keywords[zh_CN]":
			for _, kw := range strings.Split(v, ";") {
				if kw = strings.TrimSpace(kw); kw != "" {
					tokens = append(tokens, kw)
				}
			}
		}
	}
	return nameZH, tokens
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
		ID:            "apps",
		Name:          "Applications & System",
		NameZH:        "应用启动与系统命令",
		Description:   "Launch installed applications with Pinyin/fuzzy matching and run system actions",
		DescriptionZH: "支持拼音全拼/首字母/模糊匹配启动本地应用及系统快捷操作",
		Icon:          uikit.IconApps,
		Features: []core.FeatureSpec{
			{
				Code:       "apps.theme_toggle",
				Title:      "Toggle Dark / Light Mode",
				TitleZH:    "切换深色 / 浅色主题",
				Subtitle:   "Switch application appearance between dark and light themes",
				SubtitleZH: "在深色与浅色界面外观之间一键切换",
				Keywords:   []string{"dark", "light", "theme", "appearance", "深色", "浅色", "暗黑", "主题"},
				Mode:       core.ModeInstantAction,
				Triggers:   []core.TriggerRule{{Kind: core.TriggerKeyword, Keyword: "theme"}},
			},
			{
				Code:       "apps.lock",
				Title:      "Lock Screen",
				TitleZH:    "锁定屏幕",
				Subtitle:   "Immediately lock the current desktop session",
				SubtitleZH: "立即锁定当前系统桌面会话",
				Keywords:   []string{"lock", "lockscreen", "screen", "锁屏", "锁定屏幕"},
				Mode:       core.ModeInstantAction,
				Triggers:   []core.TriggerRule{{Kind: core.TriggerKeyword, Keyword: "lock"}},
			},
			{
				Code:       "apps.sleep",
				Title:      "Sleep / Suspend",
				TitleZH:    "休眠 / 睡眠",
				Subtitle:   "Put this computer to sleep",
				SubtitleZH: "使当前计算机进入睡眠/挂起状态",
				Keywords:   []string{"sleep", "suspend", "休眠", "睡眠", "待机"},
				Mode:       core.ModeInstantAction,
				Triggers:   []core.TriggerRule{{Kind: core.TriggerKeyword, Keyword: "sleep"}},
			},
			{
				Code:       "apps.open_downloads",
				Title:      "Open Downloads Folder",
				TitleZH:    "打开下载目录 (Downloads)",
				Subtitle:   "Open user's Downloads directory in the system file manager",
				SubtitleZH: "在系统文件管理器中打开当前用户的 Downloads 下载文件夹",
				Keywords:   []string{"downloads", "dl", "下载", "下载目录"},
				Mode:       core.ModeInstantAction,
				Triggers:   []core.TriggerRule{{Kind: core.TriggerKeyword, Keyword: "downloads"}},
			},
			{
				Code:       "apps.reload_index",
				Title:      "Reload Application Index",
				TitleZH:    "刷新重建应用索引",
				Subtitle:   "Rescan installed desktop applications and clear cached icons",
				SubtitleZH: "重新扫描系统已安装应用与附加目录并清空图标缓存",
				Keywords:   []string{"reload", "refresh", "reindex", "rescan", "刷新应用", "重建索引"},
				Mode:       core.ModeInstantAction,
				Triggers:   []core.TriggerRule{{Kind: core.TriggerKeyword, Keyword: "reindex"}},
			},
			{
				Code:       "apps.open_userdata",
				Title:      "Open Data Directory",
				TitleZH:    "打开配置与数据目录",
				Subtitle:   "Reveal myL4uncher configuration, clipboard, and notes folder",
				SubtitleZH: "打开存放配置文件、剪贴板历史和随手记的本地目录",
				Keywords:   []string{"userdata", "config folder", "data dir", "数据目录", "配置目录"},
				Mode:       core.ModeInstantAction,
				Triggers:   []core.TriggerRule{{Kind: core.TriggerKeyword, Keyword: "userdata"}},
			},
			{
				Code:       "settings.open",
				Title:      "Settings & Preferences",
				TitleZH:    "设置与偏好中心",
				Subtitle:   "Configure global shortcuts, Gaussian blur, opacity, built-in tools, and web bangs",
				SubtitleZH: "配置全局快捷键、高斯模糊、透明度、内建工具开关与网页快搜",
				Keywords:   []string{"settings", "preferences", "config", "hotkey", "shortcut", "设置", "偏好", "快捷键"},
				Mode:       core.ModeWindow,
				SuperPanel: true,
				Triggers:   []core.TriggerRule{{Kind: core.TriggerKeyword, Keyword: "settings"}},
			},
			{
				Code:       "apps.quit",
				Title:      "Quit myL4uncher",
				TitleZH:    "退出 myL4uncher",
				Subtitle:   "Exit the background launcher process completely",
				SubtitleZH: "完全退出后台常驻启动器进程",
				Keywords:   []string{"quit", "exit", "退出"},
				Mode:       core.ModeInstantAction,
				Triggers:   []core.TriggerRule{{Kind: core.TriggerKeyword, Keyword: "quit"}},
			},
		},
	}
}

// DynamicCandidates matches installed applications against query.
func (p *Provider) DynamicCandidates(query string, payload core.Payload) []core.Candidate {
	q := strings.TrimSpace(query)
	if q == "" && !payload.IsEmpty() {
		return nil
	}
	if q == "" {
		return nil
	}

	zh := i18n.PeekZH()
	badgeLabel := "Application"
	if zh {
		badgeLabel = "应用程序"
	}

	p.mu.RLock()
	snapshot := p.apps
	p.mu.RUnlock()

	var out []core.Candidate
	for _, item := range snapshot {
		score, ok := search.Score(item.target, q)
		if !ok {
			continue
		}
		appCopy := item.app
		displayTitle := appCopy.Name
		if zh && item.nameZH != "" {
			displayTitle = item.nameZH
		}
		whereCopy := item.where
		id := item.target.ID
		out = append(out, core.Candidate{
			ID:       id,
			ToolID:   "apps",
			Title:    displayTitle,
			Subtitle: whereCopy,
			Badge:    badgeLabel,
			Score:    score,
			Icon:     uikit.IconApps,
			Bitmap:   func() *ui.Bitmap { return p.iconBitmap(appCopy) },
			Mode:     core.ModeInstantAction,
			Activate: func(host core.HostContext) {
				if host.HideLauncher != nil {
					host.HideLauncher()
				}
				_ = mygo.Shell.LaunchApp(appCopy)
			},
			SecondaryActions: func(host core.HostContext) []core.ActionItem {
				openLbl, revLbl, cpLbl := "Open Application", "Reveal in File Manager", "Copy Application Path"
				if i18n.PeekZH() {
					openLbl, revLbl, cpLbl = "启动应用程序", "在文件管理器中显示", "复制应用路径"
				}
				actions := []core.ActionItem{
					{
						ID:    "launch",
						Title: openLbl,
						Run: func() {
							if host.HideLauncher != nil {
								host.HideLauncher()
							}
							_ = mygo.Shell.LaunchApp(appCopy)
						},
					},
				}
				if appCopy.Path != "" && !strings.HasPrefix(appCopy.Path, "shell:") {
					actions = append(actions,
						core.ActionItem{
							ID:     "reveal",
							Title:  revLbl,
							Detail: appCopy.Path,
							Run: func() {
								if host.HideLauncher != nil {
									host.HideLauncher()
								}
								_ = mygo.Shell.RevealItem(appCopy.Path)
							},
						},
						core.ActionItem{
							ID:     "copy-path",
							Title:  cpLbl,
							Detail: appCopy.Path,
							Run: func() {
								if host.CopyText != nil {
									host.CopyText(appCopy.Path)
								}
								if host.Toast != nil {
									host.Toast(i18n.T("已复制应用路径", "Copied application path"))
								}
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
		if host.Toast != nil {
			host.Toast(i18n.T("已切换主题模式: ", "Switched theme: ") + next)
		}
		return true
	case "apps.lock":
		if host.HideLauncher != nil {
			host.HideLauncher()
		}
		if err := lockScreen(); err != nil && host.Toast != nil {
			host.Toast(i18n.T("锁屏失败: ", "Lock screen failed: ") + err.Error())
		}
		return true
	case "apps.sleep":
		if host.HideLauncher != nil {
			host.HideLauncher()
		}
		if err := sleepSystem(); err != nil && host.Toast != nil {
			host.Toast(i18n.T("休眠失败: ", "Sleep failed: ") + err.Error())
		}
		return true
	case "apps.open_downloads":
		if home, err := os.UserHomeDir(); err == nil {
			dl := filepath.Join(home, "Downloads")
			if host.HideLauncher != nil {
				host.HideLauncher()
			}
			_ = mygo.Shell.OpenPath(dl)
		}
		return true
	case "apps.reload_index":
		p.iconMu.Lock()
		p.icons = map[string]*ui.Bitmap{}
		p.iconMu.Unlock()
		p.RefreshAsync()
		if host.Toast != nil {
			host.Toast(i18n.T("正在后台刷新应用索引…", "Refreshing application index…"))
		}
		return true
	case "apps.open_userdata":
		if p.dataDir != "" {
			if host.HideLauncher != nil {
				host.HideLauncher()
			}
			_ = mygo.Shell.OpenPath(p.dataDir)
		}
		return true
	case "apps.quit":
		mygo.App.Quit()
		return true
	}
	return false
}

func runFirstCommand(candidates [][]string) error {
	var lastErr error
	for _, argv := range candidates {
		if len(argv) == 0 {
			continue
		}
		path, err := exec.LookPath(argv[0])
		if err != nil {
			lastErr = err
			continue
		}
		if err := exec.Command(path, argv[1:]...).Start(); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	return lastErr
}

func lockScreen() error {
	switch runtime.GOOS {
	case "darwin":
		return runFirstCommand([][]string{
			{"osascript", "-e", `tell application "System Events" to keystroke "q" using {control down, command down}`},
			{"pmset", "displaysleepnow"},
		})
	case "windows":
		return runFirstCommand([][]string{
			{"rundll32.exe", "user32.dll,LockWorkStation"},
		})
	default:
		return runFirstCommand([][]string{
			{"loginctl", "lock-session"},
			{"xdg-screensaver", "lock"},
			{"qdbus6", "org.freedesktop.ScreenSaver", "/ScreenSaver", "Lock"},
			{"qdbus", "org.freedesktop.ScreenSaver", "/ScreenSaver", "Lock"},
			{"gnome-screensaver-command", "-l"},
		})
	}
}

func sleepSystem() error {
	switch runtime.GOOS {
	case "darwin":
		return runFirstCommand([][]string{
			{"pmset", "sleepnow"},
		})
	case "windows":
		return runFirstCommand([][]string{
			{"rundll32.exe", "powrprof.dll,SetSuspendState", "0,1,0"},
		})
	default:
		return runFirstCommand([][]string{
			{"systemctl", "suspend"},
			{"loginctl", "suspend"},
		})
	}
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
