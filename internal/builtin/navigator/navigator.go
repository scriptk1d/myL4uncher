package navigator

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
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
		ID:          "navigator",
		Name:        "Files & Web Navigator",
		Description: "Browse filesystem paths, perform file actions, open URLs, and run web search bangs",
		Icon:        uikit.IconFolder,
		Features: []core.FeatureSpec{
			{
				Code:       "navigator.files",
				Title:      "File & Folder Actions",
				Subtitle:   "Open, reveal in file manager, copy path, Quick Look, or move files to trash",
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
				Subtitle:   "Open recognized URL in default browser or search Google",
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
					out = append(out, core.Candidate{
						ID:          "bang:" + bCopy.Prefix,
						FeatureCode: "navigator.web_open",
						ToolID:      "navigator",
						Title:       fmt.Sprintf("%s: %s", bCopy.Name, searchTerm),
						Subtitle:    targetURL,
						Badge:       "Web Bang",
						Score:       1200,
						Icon:        uikit.IconGlobe,
						Mode:        core.ModeInstantAction,
						Activate: func(host core.HostContext) {
							host.HideLauncher()
							_ = mygo.Shell.OpenExternal(targetURL)
						},
					})
				}
			}
		}
	}

	// 2. Direct URL recognition
	if payload.HasTag(core.PayloadURL) && !strings.ContainsAny(trimmed, " \t\r\n") {
		targetURL := normalizeURL(trimmed)
		out = append(out, core.Candidate{
			ID:          "url:" + targetURL,
			FeatureCode: "navigator.web_open",
			ToolID:      "navigator",
			Title:       "Open URL: " + targetURL,
			Subtitle:    "Open in default web browser",
			Badge:       "URL",
			Score:       1190,
			Icon:        uikit.IconGlobe,
			Mode:        core.ModeInstantAction,
			Activate: func(host core.HostContext) {
				host.HideLauncher()
				_ = mygo.Shell.OpenExternal(targetURL)
			},
		})
	}

	// 3. Live Filesystem Path Completion (e.g. "~/", "/etc", "./")
	if payload.HasTag(core.PayloadPath) {
		expanded := core.ExpandUserPath(trimmed)
		out = append(out, buildPathCandidates(trimmed, expanded)...)
	}

	return out
}

func buildPathCandidates(raw, expanded string) []core.Candidate {
	var out []core.Candidate
	dir := expanded
	filterPrefix := ""
	st, err := os.Stat(expanded)
	if err == nil && !st.IsDir() {
		pCopy := expanded
		out = append(out, core.Candidate{
			ID:       "path:" + pCopy,
			ToolID:   "navigator",
			Title:    filepath.Base(pCopy),
			Subtitle: pCopy,
			Badge:    "File",
			Score:    1160,
			Icon:     uikit.IconFolder,
			Mode:     core.ModeInstantAction,
			Activate: func(host core.HostContext) {
				host.HideLauncher()
				_ = mygo.Shell.OpenPath(pCopy)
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
		badge := "File"
		if ent.IsDir() {
			badge = "Folder"
		}
		out = append(out, core.Candidate{
			ID:       "path:" + full,
			ToolID:   "navigator",
			Title:    name,
			Subtitle: full,
			Badge:    badge,
			Score:    1100 - count,
			Icon:     uikit.IconFolder,
			Mode:     core.ModeInstantAction,
			Activate: func(host core.HostContext) {
				host.HideLauncher()
				_ = mygo.Shell.OpenPath(full)
			},
			SecondaryActions: func(host core.HostContext) []core.ActionItem {
				return fileActionItems(full, host)
			},
		})
		count++
		if count >= 20 {
			break
		}
	}
	return out
}

func fileActionItems(path string, host core.HostContext) []core.ActionItem {
	items := []core.ActionItem{
		{ID: "open", Title: "Open with Default App", Detail: path, Run: func() {
			host.HideLauncher()
			_ = mygo.Shell.OpenPath(path)
		}},
		{ID: "reveal", Title: "Reveal in File Manager", Detail: path, Run: func() {
			host.HideLauncher()
			_ = mygo.Shell.RevealItem(path)
		}},
		{ID: "copy-path", Title: "Copy Full Path", Detail: path, Run: func() {
			host.CopyText(path)
			host.Toast("Copied path")
		}},
	}
	if runtime.GOOS == "darwin" {
		items = append(items, core.ActionItem{
			ID: "quicklook", Title: "Quick Look Preview", Run: func() {
				_ = mygo.Shell.PreviewItem(path)
			},
		})
	}
	items = append(items, core.ActionItem{
		ID: "trash", Title: "Move to Trash", Destructive: true, Run: func() {
			if err := mygo.Shell.TrashItem(path); err == nil {
				host.Toast("Moved to Trash")
			} else {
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
	host.HideLauncher()
	if payload.HasTag(core.PayloadURL) {
		_ = mygo.Shell.OpenExternal(normalizeURL(raw))
	} else {
		bangs := p.webBangs()
		tpl := "https://www.google.com/search?q=%s"
		if len(bangs) > 0 {
			tpl = bangs[0].URLTemplate
		}
		_ = mygo.Shell.OpenExternal(strings.ReplaceAll(tpl, "%s", url.QueryEscape(raw)))
	}
	return true
}

// OpenSession opens an interactive directory & file action browser.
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
		ctx.SubPlaceholder.Set("Enter directory path to browse…")
	}
	if ctx.SubInput != nil && len(files) == 0 {
		ctx.SubInput.Set(startDir)
	}
	return &fileSession{
		ctx:   ctx,
		files: files,
		dir:   ui.NewSignal(startDir),
	}
}

type fileSession struct {
	ctx   core.SessionContext
	files []string
	dir   *ui.Signal[string]
}

func (fs *fileSession) ManifestID() string         { return "navigator" }
func (fs *fileSession) FeatureCode() string        { return "navigator.files" }
func (fs *fileSession) Title() string              { return "File Navigator" }
func (fs *fileSession) Icon() *ui.SVG              { return uikit.IconFolder }
func (fs *fileSession) PreferredHeight() int       { return 500 }
func (fs *fileSession) Close()                     {}
func (fs *fileSession) Actions() []core.ActionItem { return nil }

func (fs *fileSession) Render() {
	if len(fs.files) == 0 && fs.ctx.SubInput != nil {
		ui.Watch(fs.ctx.SubInput.Get, func(v, _ string) {
			exp := core.ExpandUserPath(v)
			if st, err := os.Stat(exp); err == nil && st.IsDir() {
				fs.dir.Set(exp)
			}
		})
	}
	ui.ScrollView().Style(s.Grow(1), s.Padding(14, 16), s.Gap(8)).Children(func() {
		if len(fs.files) > 0 {
			ui.Text(fmt.Sprintf("Selected Files (%d)", len(fs.files))).Style(uikit.SectionHeading)
			for _, f := range fs.files {
				pCopy := f
				fs.renderFileRow(filepath.Base(pCopy), pCopy, false)
			}
			return
		}
		curDir := fs.dir.Get()
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(curDir).Style(uikit.SectionHeading, s.Grow(1), s.SingleLine(true))
			ui.Button("Up ↑").OnClick(func() {
				parent := filepath.Dir(curDir)
				fs.dir.Set(parent)
				if fs.ctx.SubInput != nil {
					fs.ctx.SubInput.Set(parent)
				}
			})
			ui.Button("Reveal").OnClick(func() { _ = mygo.Shell.OpenPath(curDir) })
		})
		entries, err := os.ReadDir(curDir)
		if err != nil {
			ui.Text("Unable to read directory: " + err.Error()).Style(s.TextColor(s.Palette.Danger))
			return
		}
		shown := 0
		for _, ent := range entries {
			if strings.HasPrefix(ent.Name(), ".") {
				continue
			}
			full := filepath.Join(curDir, ent.Name())
			fs.renderFileRow(ent.Name(), full, ent.IsDir())
			shown++
			if shown >= 80 {
				break
			}
		}
	})
}

func (fs *fileSession) renderFileRow(name, fullPath string, isDir bool) {
	ui.Row().Style(uikit.CardRow).Children(func() {
		ui.Icon(uikit.IconFolder)
		ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
			ui.Text(name).Style(s.SingleLine(true), s.FontSize(13))
			ui.Text(fullPath).Style(s.SingleLine(true), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
		if isDir {
			ui.Button("Browse").OnClick(func() {
				fs.dir.Set(fullPath)
				if fs.ctx.SubInput != nil {
					fs.ctx.SubInput.Set(fullPath)
				}
			})
		}
		ui.Button("Reveal").OnClick(func() { _ = mygo.Shell.RevealItem(fullPath) })
		ui.PrimaryButton("Open").OnClick(func() {
			if fs.ctx.RequestHide != nil {
				fs.ctx.RequestHide()
			}
			_ = mygo.Shell.OpenPath(fullPath)
		})
	})
}

func (p *Provider) webBangs() []store.WebBang {
	if p.cfgStore != nil {
		return p.cfgStore.Get().WebBangs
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
