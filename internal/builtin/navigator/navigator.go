package navigator

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/nothing/desktop"
	"github.com/scriptk1d/nothing/explorer"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

// Provider handles filesystem path browsing, file quick actions, URL opening, and Web Search Bangs.
type Provider struct {
	cfgStore *store.ConfigStore
}

// NewProvider constructs the navigator provider.
func NewProvider(cfgStore *store.ConfigStore) *Provider {
	return &Provider{cfgStore: cfgStore}
}

// Manifest declares file action, directory browser, and web search features.
func (p *Provider) Manifest() core.ToolManifest {
	return core.ToolManifest{
		ID:            "navigator",
		Name:          "Files & Web Navigator",
		NameZH:        "文件浏览与网页快搜",
		Description:   "Browse filesystem paths, perform file actions, open URLs, and run web search bangs",
		DescriptionZH: "本地路径 Tab 补全浏览、文件快捷动作、URL 直达与自定义网页快搜",
		Icon:          uikit.IconFolder,
		Features: []core.FeatureSpec{
			{
				Code:       "navigator.files",
				Title:      "File & Folder Browser",
				TitleZH:    "本地文件与目录浏览器",
				Subtitle:   "Open, filter, reveal in file manager, copy path, Quick Look, or move files to trash",
				SubtitleZH: "实时浏览本地目录、按名称过滤、定位文件、复制路径或移入回收站",
				Keywords:   []string{"files", "browse", "finder", "explorer", "文件", "目录"},
				Mode:       core.ModeInlineView,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "browse"},
					{Kind: core.TriggerFiles, MinLen: 1, Priority: 75},
				},
			},
			{
				Code:       "navigator.web_open",
				Title:      "Open URL or Search Web",
				TitleZH:    "打开网址或网页搜索",
				Subtitle:   "Open recognized URL in default browser or search the web",
				SubtitleZH: "使用默认浏览器打开链接或一键搜索所选文本",
				Keywords:   []string{"web", "url", "browser", "google", "网页", "搜索"},
				Mode:       core.ModeInstantAction,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerRegex, Semantic: core.PayloadURL, Priority: 80},
					{Kind: core.TriggerOver, Priority: 5},
				},
			},
		},
	}
}

// DynamicCandidates generates instant URL launchers, Web Search Bangs, and live directory completions.
func (p *Provider) DynamicCandidates(query string, payload core.Payload) []core.Candidate {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return nil
	}
	zh := i18n.PeekZH()
	var out []core.Candidate

	// 1. Web Search Bangs (e.g. "gh mygo", "g golang")
	if idx := strings.IndexByte(trimmed, ' '); idx > 0 {
		prefix := strings.ToLower(trimmed[:idx])
		searchTerm := strings.TrimSpace(trimmed[idx+1:])
		if searchTerm != "" {
			for _, bang := range p.webBangs() {
				if strings.ToLower(bang.Prefix) == prefix {
					targetURL := strings.ReplaceAll(bang.URLTemplate, "%s", url.QueryEscape(searchTerm))
					bCopy := bang
					badge := "Web Bang"
					if zh {
						badge = "网页快搜"
					}
					out = append(out, core.Candidate{
						ID:          "bang:" + bCopy.Prefix,
						FeatureCode: "navigator.web_open",
						ToolID:      "navigator",
						Title:       fmt.Sprintf("%s: %s", bCopy.Name, searchTerm),
						Subtitle:    targetURL,
						Badge:       badge,
						Score:       1200,
						Icon:        uikit.IconGlobe,
						Mode:        core.ModeInstantAction,
						Activate: func(host core.HostContext) {
							if host.HideLauncher != nil {
								host.HideLauncher()
							}
							_ = desktop.Shell.OpenExternal(targetURL)
						},
					})
				}
			}
		}
	}

	// 2. Direct URL recognition
	if payload.HasTag(core.PayloadURL) && !strings.ContainsAny(trimmed, " \t\r\n") {
		targetURL := normalizeURL(trimmed)
		title := "Open URL: " + targetURL
		sub := "Open in default web browser"
		if zh {
			title = "打开链接: " + targetURL
			sub = "在系统默认浏览器中访问该网址"
		}
		out = append(out, core.Candidate{
			ID:          "url:" + targetURL,
			FeatureCode: "navigator.web_open",
			ToolID:      "navigator",
			Title:       title,
			Subtitle:    sub,
			Badge:       "URL",
			Score:       1190,
			Icon:        uikit.IconGlobe,
			Mode:        core.ModeInstantAction,
			Activate: func(host core.HostContext) {
				if host.HideLauncher != nil {
					host.HideLauncher()
				}
				_ = desktop.Shell.OpenExternal(targetURL)
			},
		})
	}

	// 3. Live Filesystem Path Completion with Tab drill-down
	if payload.HasTag(core.PayloadPath) {
		expanded := core.ExpandUserPath(trimmed)
		out = append(out, buildPathCandidates(trimmed, expanded, zh)...)
	}

	return out
}

func buildPathCandidates(raw, expanded string, zh bool) []core.Candidate {
	var out []core.Candidate
	dir := expanded
	filterPrefix := ""
	st, err := os.Stat(expanded)
	if err == nil && !st.IsDir() {
		pCopy := expanded
		fileBadge := "File"
		if zh {
			fileBadge = "文件"
		}
		out = append(out, core.Candidate{
			ID:         "path:" + pCopy,
			ToolID:     "navigator",
			Title:      filepath.Base(pCopy),
			Subtitle:   pCopy,
			Badge:      fileBadge,
			Completion: pCopy,
			Score:      1160,
			Icon:       uikit.IconFolder,
			Mode:       core.ModeInstantAction,
			Activate: func(host core.HostContext) {
				if host.HideLauncher != nil {
					host.HideLauncher()
				}
				_ = desktop.Shell.OpenPath(pCopy)
			},
			SecondaryActions: func(host core.HostContext) []core.ActionItem {
				return fileActionItems(pCopy, host)
			},
		})
		dir = filepath.Dir(expanded)
		filterPrefix = strings.ToLower(filepath.Base(expanded))
	} else if err != nil || (!strings.HasSuffix(raw, "/") && !strings.HasSuffix(raw, `\`)) {
		if err != nil {
			dir = filepath.Dir(expanded)
			filterPrefix = strings.ToLower(filepath.Base(expanded))
		}
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	sep := string(os.PathSeparator)
	count := 0
	for _, ent := range entries {
		name := ent.Name()
		if strings.HasPrefix(name, ".") && !strings.HasPrefix(filterPrefix, ".") {
			continue
		}
		if filterPrefix != "" && !strings.HasPrefix(strings.ToLower(name), filterPrefix) {
			continue
		}
		full := filepath.Join(dir, name)
		isDir := ent.IsDir()
		badge := "File"
		if isDir {
			badge = "Folder · Tab"
			if zh {
				badge = "目录 · Tab 进入"
			}
		} else if zh {
			badge = "文件"
		}
		completion := full
		if isDir && !strings.HasSuffix(completion, sep) {
			completion += sep
		}
		out = append(out, core.Candidate{
			ID:         "path:" + full,
			ToolID:     "navigator",
			Title:      name,
			Subtitle:   full,
			Badge:      badge,
			Completion: completion,
			Score:      1100 - count,
			Icon:       uikit.IconFolder,
			Mode:       core.ModeInstantAction,
			Activate: func(host core.HostContext) {
				if host.HideLauncher != nil {
					host.HideLauncher()
				}
				_ = desktop.Shell.OpenPath(full)
			},
			SecondaryActions: func(host core.HostContext) []core.ActionItem {
				return fileActionItems(full, host)
			},
		})
		count++
		if count >= 24 {
			break
		}
	}
	return out
}

func fileActionItems(path string, host core.HostContext) []core.ActionItem {
	openLbl, revLbl, cpLbl, trashLbl := "Open with Default App", "Reveal in File Manager", "Copy Full Path", "Move to Trash"
	if i18n.PeekZH() {
		openLbl, revLbl, cpLbl, trashLbl = "使用默认程序打开", "在文件管理器中定位", "复制完整路径", "移入回收站"
	}
	items := []core.ActionItem{
		{ID: "open", Title: openLbl, Detail: path, Run: func() {
			if host.HideLauncher != nil {
				host.HideLauncher()
			}
			_ = desktop.Shell.OpenPath(path)
		}},
		{ID: "reveal", Title: revLbl, Detail: path, Run: func() {
			if host.HideLauncher != nil {
				host.HideLauncher()
			}
			_ = desktop.Shell.RevealItem(path)
		}},
		{ID: "copy-path", Title: cpLbl, Detail: path, Run: func() {
			if host.CopyText != nil {
				host.CopyText(path)
			}
			if host.Toast != nil {
				host.Toast(i18n.T("已复制路径", "Copied path"))
			}
		}},
	}
	if runtime.GOOS == "darwin" {
		items = append(items, core.ActionItem{
			ID: "quicklook", Title: "Quick Look Preview", Run: func() {
				_ = desktop.Shell.PreviewItem(path)
			},
		})
	}
	items = append(items, core.ActionItem{
		ID: "trash", Title: trashLbl, Destructive: true, Run: func() {
			if err := desktop.Shell.TrashItem(path); err == nil {
				if host.Toast != nil {
					host.Toast(i18n.T("已移入回收站", "Moved to Trash"))
				}
			} else if host.Toast != nil {
				host.Toast("Trash failed: " + err.Error())
			}
		},
	})
	return items
}

// ExecuteInstant opens a URL or runs a web search on payload text.
func (p *Provider) ExecuteInstant(featureCode string, query string, payload core.Payload, host core.HostContext) bool {
	if featureCode != "navigator.web_open" {
		return false
	}
	raw := strings.TrimSpace(payload.Text)
	if raw == "" {
		raw = strings.TrimSpace(query)
	}
	if raw == "" {
		return false
	}
	if host.HideLauncher != nil {
		host.HideLauncher()
	}
	if payload.HasTag(core.PayloadURL) {
		_ = desktop.Shell.OpenExternal(normalizeURL(raw))
	} else {
		bangs := p.webBangs()
		tpl := "https://www.google.com/search?q=%s"
		if len(bangs) > 0 {
			tpl = bangs[0].URLTemplate
		}
		_ = desktop.Shell.OpenExternal(strings.ReplaceAll(tpl, "%s", url.QueryEscape(raw)))
	}
	return true
}

// OpenSession opens a reactive interactive directory & file action browser.
func (p *Provider) OpenSession(ctx core.SessionContext) core.ToolSession {
	startDir, _ := os.UserHomeDir()
	var files []string
	if len(ctx.Payload.Files) > 0 {
		files = slices.Clone(ctx.Payload.Files)
		startDir = filepath.Dir(files[0])
	} else if ctx.Payload.HasTag(core.PayloadPath) {
		exp := core.ExpandUserPath(ctx.Payload.Text)
		if st, err := os.Stat(exp); err == nil && st.IsDir() {
			startDir = exp
		} else {
			startDir = filepath.Dir(exp)
		}
	}
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set(i18n.T("输入目录路径直接跳转，或输入关键字过滤当前目录文件…", "Enter directory path to jump or keyword to filter files…"))
	}
	return &fileSession{
		ctx:        ctx,
		files:      files,
		dir:        ui.NewSignal(startDir),
		showHidden: ui.NewSignal(false),
		rev:        ui.NewSignal(0),
		entriesSig: ui.NewSignalFunc([]navDirEntry(nil), nil),
		readErrSig: ui.NewSignal(""),
	}
}

type navDirEntry struct {
	name  string
	full  string
	meta  string
	isDir bool
}

type fileSession struct {
	ctx        core.SessionContext
	files      []string
	dir        *ui.Signal[string]
	showHidden *ui.Signal[bool]
	rev        *ui.Signal[int]
	entriesSig *ui.Signal[[]navDirEntry]
	readErrSig *ui.Signal[string]
	loadGen    atomic.Uint64
}

func (fs *fileSession) reloadDirAsync(c *ui.Context, targetDir string) {
	gen := fs.loadGen.Add(1)
	go func() {
		entries, err := os.ReadDir(targetDir)
		if fs.loadGen.Load() != gen {
			return
		}
		if err != nil {
			post := func() {
				if fs.loadGen.Load() != gen {
					return
				}
				fs.entriesSig.Set(nil)
				fs.readErrSig.Set("Unable to read directory: " + err.Error())
			}
			if c != nil {
				c.Post(post)
			} else {
				post()
			}
			return
		}
		out := make([]navDirEntry, 0, len(entries))
		for _, ent := range entries {
			name := ent.Name()
			full := filepath.Join(targetDir, name)
			meta := full
			if info, iErr := ent.Info(); iErr == nil {
				if ent.IsDir() {
					meta = fmt.Sprintf("DIR  ·  %s", info.ModTime().Format("2006-01-02 15:04"))
				} else {
					meta = fmt.Sprintf("%s  ·  %s", explorer.FormatSize(info.Size()), info.ModTime().Format("2006-01-02 15:04"))
				}
			}
			out = append(out, navDirEntry{name: name, full: full, meta: meta, isDir: ent.IsDir()})
		}
		post := func() {
			if fs.loadGen.Load() != gen {
				return
			}
			fs.readErrSig.Set("")
			fs.entriesSig.Set(out)
		}
		if c != nil {
			c.Post(post)
		} else {
			post()
		}
	}()
}

func (fs *fileSession) ManifestID() string   { return "navigator" }
func (fs *fileSession) FeatureCode() string  { return "navigator.files" }
func (fs *fileSession) Title() string        { return i18n.T("文件浏览", "File Navigator") }
func (fs *fileSession) Icon() *ui.SVG        { return uikit.IconFolder }
func (fs *fileSession) PreferredHeight() int { return 520 }
func (fs *fileSession) Close()               {}

func (fs *fileSession) goParent() {
	parent := filepath.Dir(fs.dir.Peek())
	fs.dir.Set(parent)
	if fs.ctx.SubInput != nil {
		fs.ctx.SubInput.Set("")
	}
}

func (fs *fileSession) Actions() []core.ActionItem {
	items := []core.ActionItem{
		{ID: "parent-dir", Title: i18n.T("返回上级目录", "Go to Parent Directory"), Shortcut: "Alt+Up", Run: fs.goParent},
		{ID: "toggle-hidden", Title: i18n.T("显示 / 隐藏点文件", "Toggle Hidden Files"), Run: func() {
			fs.showHidden.Set(!fs.showHidden.Peek())
		}},
		{ID: "open-cur-dir", Title: i18n.T("在系统文件管理器中打开当前目录", "Open Current Folder in File Manager"), Run: func() {
			_ = desktop.Shell.OpenPath(fs.dir.Peek())
		}},
		{ID: "copy-cur-dir", Title: i18n.T("复制当前目录路径", "Copy Current Directory Path"), Run: func() {
			cur := fs.dir.Peek()
			if fs.ctx.CopyText != nil {
				fs.ctx.CopyText(cur)
			}
			if fs.ctx.Toast != nil {
				fs.ctx.Toast(i18n.T("已复制路径", "Copied path"))
			}
		}},
	}
	if len(fs.files) > 0 && fs.ctx.SwitchFeature != nil {
		items = append(items, core.ActionItem{
			ID:    "pipe-hash",
			Title: i18n.T("发送到哈希校验生成器", "Compute File Checksum (Hash)"),
			Run:   func() { fs.ctx.SwitchFeature("crypto.hash", core.InspectFiles(fs.files)) },
		})
		if len(fs.files) == 2 {
			items = append(items, core.ActionItem{
				ID:    "pipe-diff",
				Title: i18n.T("使用 Diff 对比这两个文件", "Compare These Two Files in Diff"),
				Run:   func() { fs.ctx.SwitchFeature("crypto.diff", core.InspectFiles(fs.files)) },
			})
		}
	}
	return items
}

func (fs *fileSession) Render() {
	c := ui.Current()
	ui.Shortcut(ui.Alt, ui.KeyUp, fs.goParent)

	if len(fs.files) == 0 {
		ui.Effect(func() {
			curDir := fs.dir.Get()
			_ = fs.rev.Get()
			fs.reloadDirAsync(c, curDir)
		})
		if fs.ctx.SubInput != nil {
			ui.Watch(fs.ctx.SubInput.Get, func(v, _ string) {
				trimmed := strings.TrimSpace(v)
				if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "~") || (len(trimmed) >= 3 && trimmed[1] == ':') {
					exp := core.ExpandUserPath(trimmed)
					if st, err := os.Stat(exp); err == nil && st.IsDir() {
						fs.dir.Set(exp)
					}
				}
			})
		}
	}

	ui.ScrollView().Style(s.Grow(1), s.Padding(14, 16), s.Gap(8)).Children(func() {
		ui.Dynamic(func() {
			if len(fs.files) > 0 {
				_ = fs.rev.Get()
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(fmt.Sprintf(i18n.T("已选中的文件 (%d)", "Selected Files (%d)"), len(fs.files))).Style(uikit.SectionHeading, s.Grow(1))
					if fs.ctx.SwitchFeature != nil {
						uikit.SecondaryButtonSM(i18n.T("→ 哈希校验", "→ Hash"), func() {
							fs.ctx.SwitchFeature("crypto.hash", core.InspectFiles(fs.files))
						})
						if len(fs.files) == 2 {
							uikit.SecondaryButtonSM("→ Diff", func() {
								fs.ctx.SwitchFeature("crypto.diff", core.InspectFiles(fs.files))
							})
						}
					}
				})
				for _, f := range fs.files {
					pCopy := f
					st, _ := os.Stat(pCopy)
					isDir := st != nil && st.IsDir()
					meta := pCopy
					if st != nil && !isDir {
						meta = fmt.Sprintf("%s  ·  %s", explorer.FormatSize(st.Size()), pCopy)
					}
					fs.renderFileRow(filepath.Base(pCopy), pCopy, meta, isDir)
				}
				return
			}

			curDir := fs.dir.Get()
			showDots := fs.showHidden.Get()
			entries := fs.entriesSig.Get()
			readErr := fs.readErrSig.Get()
			filterTerm := ""
			if fs.ctx.SubInput != nil {
				rawSub := strings.TrimSpace(fs.ctx.SubInput.Get())
				if !strings.HasPrefix(rawSub, "/") && !strings.HasPrefix(rawSub, "~") && !(len(rawSub) >= 3 && rawSub[1] == ':') {
					filterTerm = strings.ToLower(rawSub)
				}
			}

			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(curDir).Style(uikit.SectionHeading, s.Grow(1), s.SingleLine(true))
				uikit.ToggleSwitch(fs.showHidden, "Show Hidden Files", i18n.T("隐藏文件", "Hidden"), nil)
				uikit.SecondaryButtonSM(i18n.T("上级 ↑", "Up ↑"), fs.goParent)
				uikit.SecondaryButtonSM(i18n.T("在管理器打开", "Open Dir"), func() {
					_ = desktop.Shell.OpenPath(curDir)
				})
			})

			if readErr != "" {
				ui.Text(readErr).Style(s.TextColor(s.Palette.Danger))
				return
			}
			shown := 0
			for _, ent := range entries {
				if !showDots && strings.HasPrefix(ent.name, ".") {
					continue
				}
				if filterTerm != "" && !strings.Contains(strings.ToLower(ent.name), filterTerm) {
					continue
				}
				fs.renderFileRow(ent.name, ent.full, ent.meta, ent.isDir)
				shown++
				if shown >= 100 {
					break
				}
			}
		})
	})
}

func (fs *fileSession) renderFileRow(name, fullPath, meta string, isDir bool) {
	ui.Row().Style(uikit.CardRow).Children(func() {
		ic := uikit.IconFile
		if isDir {
			ic = uikit.IconFolder
		}
		ui.Icon(ic).Style(s.Width(15), s.Height(15), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
			ui.Text(name).Style(s.SingleLine(true), s.FontSize(13), s.FontWeight(s.Bold))
			ui.Text(meta).Style(s.SingleLine(true), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
		if isDir {
			uikit.SecondaryButtonSM(i18n.T("进入", "Browse"), func() {
				fs.dir.Set(fullPath)
				if fs.ctx.SubInput != nil {
					fs.ctx.SubInput.Set("")
				}
			})
		}
		if runtime.GOOS == "darwin" {
			uikit.SecondaryButtonSM("Quick Look", func() {
				_ = desktop.Shell.PreviewItem(fullPath)
			})
		}
		uikit.SecondaryButtonSM(i18n.T("复制路径", "Copy Path"), func() {
			if fs.ctx.CopyText != nil {
				fs.ctx.CopyText(fullPath)
			}
			if fs.ctx.Toast != nil {
				fs.ctx.Toast(i18n.T("已复制路径", "Copied path"))
			}
		})
		uikit.SecondaryButtonSM(i18n.T("定位", "Reveal"), func() {
			_ = desktop.Shell.RevealItem(fullPath)
		})
		uikit.DangerButtonSM(i18n.T("回收站", "Trash"), func() {
			if err := desktop.Shell.TrashItem(fullPath); err == nil {
				fs.rev.Set(fs.rev.Peek() + 1)
				if fs.ctx.Toast != nil {
					fs.ctx.Toast(i18n.T("已移入回收站", "Moved to Trash"))
				}
			} else if fs.ctx.Toast != nil {
				fs.ctx.Toast("Trash failed: " + err.Error())
			}
		})
		uikit.PrimaryButtonSM(i18n.T("打开", "Open"), func() {
			if fs.ctx.RequestHide != nil {
				fs.ctx.RequestHide()
			}
			_ = desktop.Shell.OpenPath(fullPath)
		})
	})
}

func formatBytes(b int64) string {
	return explorer.FormatSize(b)
}

func (p *Provider) webBangs() []store.WebBang {
	if p.cfgStore != nil {
		return p.cfgStore.Snapshot().WebBangs
	}
	return store.DefaultConfig().WebBangs
}

func normalizeURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") || strings.HasPrefix(trimmed, "mailto:") {
		return trimmed
	}
	return "https://" + trimmed
}
