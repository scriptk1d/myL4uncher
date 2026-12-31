package fileshare

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/httpfileshare"
	"github.com/scriptk1d/nothing/button"
	"github.com/scriptk1d/nothing/components"
	"github.com/scriptk1d/nothing/desktop"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

// Provider manages a background-capable LAN HTTP File Share server.
type Provider struct {
	srv *httpfileshare.Server

	mu          sync.Mutex
	bindAddr    string
	rootDir     string
	accessPIN   string
	allowUpload bool
}

// NewProvider initializes the HTTP File Share built-in provider.
func NewProvider() *Provider {
	defaultDir := ""
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dl := filepath.Join(home, "Downloads")
		if info, sErr := os.Stat(dl); sErr == nil && info.IsDir() {
			defaultDir = dl
		} else {
			defaultDir = home
		}
	}
	return &Provider{
		srv:         httpfileshare.NewServer(),
		bindAddr:    "0.0.0.0:8799",
		rootDir:     defaultDir,
		allowUpload: true,
	}
}

// Manifest declares the HTTP Local File Share workbench feature and folder trigger.
func (p *Provider) Manifest() core.ToolManifest {
	dirTrue := true
	return core.ToolManifest{
		ID:            "fileshare",
		Name:          "HTTP File Share",
		NameZH:        "HTTP 文件共享",
		Description:   "LAN HTTP file sharing server with web upload/download, ZIP streaming, curl -T PUT, and PIN protection",
		DescriptionZH: "局域网 HTTP 文件快传共享服务器，支持网页上传下载、整目录 ZIP 流式打包、curl -T 直传与 PIN 访问认证",
		Icon:          uikit.IconShare,
		Features: []core.FeatureSpec{
			{
				Code:       "fileshare.http",
				Title:      "HTTP Local File Share Server",
				TitleZH:    "HTTP 局域网文件共享服务",
				Subtitle:   "Share any local folder over LAN HTTP with browser upload, folder ZIP, and PIN auth",
				SubtitleZH: "一键将任意本地文件夹通过局域网 HTTP 共享，支持网页上传、ZIP 打包下载与 PIN 口令保护",
				Keywords:   []string{"http", "share", "fileshare", "lan", "upload", "serve", "server", "文件共享", "局域网共享", "快传", "http共享"},
				Mode:       core.ModeWindow,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "share"},
					{Kind: core.TriggerKeyword, Keyword: "fileshare"},
					{Kind: core.TriggerKeyword, Keyword: "serve"},
					{Kind: core.TriggerFiles, Directory: &dirTrue, MaxLen: 1, Priority: 64},
				},
			},
		},
	}
}

// DynamicCandidates is unused for HTTP File Share.
func (p *Provider) DynamicCandidates(string, core.Payload) []core.Candidate { return nil }

// ExecuteInstant is unused for HTTP File Share.
func (p *Provider) ExecuteInstant(string, string, core.Payload, core.HostContext) bool { return false }

// OpenSession opens the HTTP File Share control studio window.
func (p *Provider) OpenSession(ctx core.SessionContext) core.ToolSession {
	return newFileShareSession(p, ctx)
}

type reachableEndpoint struct {
	Iface string
	URL   string
}

type previewDirEntry struct {
	Name    string
	RelPath string
	IsDir   bool
	Size    uint64
	ModTime string
}

type fileShareSession struct {
	prov *Provider
	ctx  core.SessionContext

	rootDirSig     *ui.Signal[string]
	bindAddrSig    *ui.Signal[string]
	bindTouchedSig *ui.Signal[bool]
	pinSig         *ui.Signal[string]
	showPINSig     *ui.Signal[bool]
	allowUploadSig *ui.Signal[bool]

	runningSig    *ui.Signal[bool]
	listenSig     *ui.Signal[string]
	shareURLSig   *ui.Signal[string]
	statsSig      *ui.Signal[string]
	logsTextSig   *ui.Signal[string]
	errTextSig    *ui.Signal[string]
	previewSubSig *ui.Signal[string]
	previewRevSig *ui.Signal[uint64]

	uiMu     sync.Mutex
	uiCtx    *ui.Context
	closed   bool
	stopPoll chan struct{}
	stopOnce sync.Once
}

func newFileShareSession(prov *Provider, ctx core.SessionContext) *fileShareSession {
	prov.mu.Lock()
	initDir := prov.rootDir
	initBind := prov.bindAddr
	initPIN := prov.accessPIN
	initUpload := prov.allowUpload
	prov.mu.Unlock()

	if len(ctx.Payload.Files) == 1 {
		cand := ctx.Payload.Files[0]
		if st, err := os.Stat(cand); err == nil {
			if st.IsDir() {
				initDir = cand
			} else {
				initDir = filepath.Dir(cand)
			}
			if prov.srv.IsRunning() {
				_ = prov.srv.SetRootDir(initDir)
			}
			prov.mu.Lock()
			prov.rootDir = initDir
			prov.mu.Unlock()
		}
	}

	snap := prov.srv.Stats()
	if snap.Running && snap.RootDir != "" {
		initDir = snap.RootDir
	}

	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set(i18n.T("输入或粘贴要共享的本地文件夹路径…", "Type or paste local directory path to share…"))
	}

	fs := &fileShareSession{
		prov:           prov,
		ctx:            ctx,
		rootDirSig:     ui.NewSignal(initDir),
		bindAddrSig:    ui.NewSignal(initBind),
		bindTouchedSig: ui.NewSignal(false),
		pinSig:         ui.NewSignal(initPIN),
		showPINSig:     ui.NewSignal(false),
		allowUploadSig: ui.NewSignal(initUpload),
		runningSig:     ui.NewSignal(snap.Running),
		listenSig:      ui.NewSignal(snap.ListenAddr),
		shareURLSig:    ui.NewSignal(snap.ShareURL),
		statsSig:       ui.NewSignal(formatShareStats(snap)),
		logsTextSig:    ui.NewSignal(strings.Join(snap.RecentLogs, "\n")),
		errTextSig:     ui.NewSignal(""),
		previewSubSig:  ui.NewSignal(""),
		previewRevSig:  ui.NewSignal[uint64](1),
		stopPoll:       make(chan struct{}),
	}
	go fs.pollStatsLoop()
	return fs
}

func (fs *fileShareSession) ManifestID() string  { return "fileshare" }
func (fs *fileShareSession) FeatureCode() string { return "fileshare.http" }
func (fs *fileShareSession) Title() string {
	return i18n.T("HTTP 局域网文件共享", "HTTP Local File Share")
}
func (fs *fileShareSession) Icon() *ui.SVG                 { return uikit.IconShare }
func (fs *fileShareSession) PreferredWidth() int           { return 1040 }
func (fs *fileShareSession) PreferredHeight() int          { return 660 }
func (fs *fileShareSession) HideDetachedSearchInput() bool { return true }

func (fs *fileShareSession) Close() {
	fs.stopOnce.Do(func() {
		fs.uiMu.Lock()
		fs.closed = true
		fs.uiCtx = nil
		fs.uiMu.Unlock()
		close(fs.stopPoll)
	})
}

func (fs *fileShareSession) postUI(fn func()) {
	fs.uiMu.Lock()
	c := fs.uiCtx
	closed := fs.closed
	fs.uiMu.Unlock()
	if closed || c == nil || fn == nil {
		return
	}
	c.Post(func() {
		fs.uiMu.Lock()
		stillOpen := !fs.closed
		fs.uiMu.Unlock()
		if stillOpen {
			fn()
		}
	})
}

func (fs *fileShareSession) pollStatsLoop() {
	tk := time.NewTicker(1 * time.Second)
	defer tk.Stop()
	var prevUp, prevDown uint64
	for {
		select {
		case <-fs.stopPoll:
			return
		case <-tk.C:
			snap := fs.prov.srv.Stats()
			changedFiles := snap.UploadedFiles != prevUp || snap.DownloadedFiles != prevDown
			prevUp = snap.UploadedFiles
			prevDown = snap.DownloadedFiles
			fs.postUI(func() {
				fs.runningSig.Set(snap.Running)
				fs.listenSig.Set(snap.ListenAddr)
				fs.shareURLSig.Set(snap.ShareURL)
				fs.statsSig.Set(formatShareStats(snap))
				fs.logsTextSig.Set(strings.Join(snap.RecentLogs, "\n"))
				if changedFiles {
					fs.previewRevSig.Set(fs.previewRevSig.Peek() + 1)
				}
			})
		}
	}
}

func formatShareStats(snap httpfileshare.Snapshot) string {
	return fmt.Sprintf("↑ %d (%s)   ·   ↓ %d (%s)",
		snap.UploadedFiles, humanBytes(snap.BytesUploaded),
		snap.DownloadedFiles, humanBytes(snap.BytesDownloaded),
	)
}

func humanBytes(b uint64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := uint64(unit), 0
	for n := b / unit; n >= unit && exp < 4; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}

func generateNumericPIN(digits int) string {
	if digits <= 0 {
		digits = 6
	}
	out := make([]byte, digits)
	ten := big.NewInt(10)
	for i := range out {
		n, err := rand.Int(rand.Reader, ten)
		if err != nil {
			out[i] = byte('0' + (i % 10))
			continue
		}
		out[i] = byte('0' + n.Int64())
	}
	return string(out)
}

func isLoopbackBind(addr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func enumerateReachableURLs(listenAddr, primaryURL string) []reachableEndpoint {
	_, port, err := net.SplitHostPort(strings.TrimSpace(listenAddr))
	if err != nil || port == "" {
		if primaryURL != "" {
			return []reachableEndpoint{{Iface: "Primary", URL: primaryURL}}
		}
		return nil
	}
	host, _, _ := net.SplitHostPort(strings.TrimSpace(listenAddr))
	if ip := net.ParseIP(host); ip != nil && !ip.IsUnspecified() {
		lbl := "Bound"
		if ip.IsLoopback() {
			lbl = "Loopback"
		}
		return []reachableEndpoint{{Iface: lbl, URL: fmt.Sprintf("http://%s", net.JoinHostPort(host, port))}}
	}

	var list []reachableEndpoint
	seen := map[string]bool{}
	ifaces, err := net.Interfaces()
	if err == nil {
		for _, ifc := range ifaces {
			if ifc.Flags&net.FlagUp == 0 {
				continue
			}
			addrs, aErr := ifc.Addrs()
			if aErr != nil {
				continue
			}
			for _, a := range addrs {
				var ip net.IP
				switch v := a.(type) {
				case *net.IPNet:
					ip = v.IP
				case *net.IPAddr:
					ip = v.IP
				}
				ip4 := ip.To4()
				if ip4 == nil || ip4.IsLoopback() {
					continue
				}
				u := fmt.Sprintf("http://%s:%s", ip4.String(), port)
				if !seen[u] {
					seen[u] = true
					list = append(list, reachableEndpoint{Iface: ifc.Name, URL: u})
				}
			}
		}
	}
	loopURL := fmt.Sprintf("http://127.0.0.1:%s", port)
	if !seen[loopURL] {
		list = append(list, reachableEndpoint{Iface: "lo (本机)", URL: loopURL})
	}
	return list
}

func readDirectoryPreview(rootDir, relSub string) ([]previewDirEntry, int, string) {
	cleanRoot := core.ExpandUserPath(strings.TrimSpace(rootDir))
	if cleanRoot == "" {
		return nil, 0, ""
	}
	cleanSub := strings.Trim(filepath.ToSlash(relSub), "/")
	if strings.Contains(cleanSub, "..") {
		cleanSub = ""
	}
	target := cleanRoot
	if cleanSub != "" {
		target = filepath.Join(cleanRoot, filepath.FromSlash(cleanSub))
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return nil, 0, err.Error()
	}
	total := len(entries)
	out := make([]previewDirEntry, 0, min(len(entries), 120))
	for _, de := range entries {
		name := de.Name()
		isDir := de.IsDir()
		var sz uint64
		modStr := ""
		if info, iErr := de.Info(); iErr == nil {
			if !isDir && info.Size() > 0 {
				sz = uint64(info.Size())
			}
			modStr = info.ModTime().Local().Format("01-02 15:04")
		}
		rel := name
		if cleanSub != "" {
			rel = cleanSub + "/" + name
		}
		out = append(out, previewDirEntry{
			Name:    name,
			RelPath: rel,
			IsDir:   isDir,
			Size:    sz,
			ModTime: modStr,
		})
		if len(out) >= 160 {
			break
		}
	}
	slices.SortFunc(out, func(a, b previewDirEntry) int {
		if a.IsDir != b.IsDir {
			if a.IsDir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	if len(out) > 120 {
		out = out[:120]
	}
	return out, total, ""
}

func buildItemDownloadURL(baseURL, relPath string, isDir bool) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" || relPath == "" {
		return ""
	}
	segs := strings.Split(strings.Trim(relPath, "/"), "/")
	for i, seg := range segs {
		segs[i] = url.PathEscape(seg)
	}
	query := "?dl=1"
	if isDir {
		query = "?zip=1"
	}
	return base + "/" + strings.Join(segs, "/") + query
}

func bindValidationMessage() string {
	return i18n.T(
		"监听地址格式无效：请输入 host:port（端口需为 0 或 1024–65535），您的输入已保留。",
		"Invalid bind address: enter host:port (port 0 or 1024–65535); input preserved.",
	)
}

func (fs *fileShareSession) startServer() {
	dir := core.ExpandUserPath(strings.TrimSpace(fs.rootDirSig.Peek()))
	bind := strings.TrimSpace(fs.bindAddrSig.Peek())
	pin := strings.TrimSpace(fs.pinSig.Peek())
	allowUp := fs.allowUploadSig.Peek()

	if bind == "" {
		bind = "0.0.0.0:8799"
		fs.bindAddrSig.Set(bind)
	}
	fs.bindTouchedSig.Set(true)
	if !isValidBindHostPort(bind) {
		fs.errTextSig.Set(bindValidationMessage())
		return
	}

	fs.prov.mu.Lock()
	fs.prov.rootDir = dir
	fs.prov.bindAddr = bind
	fs.prov.accessPIN = pin
	fs.prov.allowUpload = allowUp
	fs.prov.mu.Unlock()

	shareURL, err := fs.prov.srv.Start(httpfileshare.Config{
		BindAddr:          bind,
		AllowPortFallback: true,
		RootDir:           dir,
		AllowUpload:       allowUp,
		AccessPIN:         pin,
	})
	if err != nil {
		fs.errTextSig.Set(err.Error())
		return
	}
	fs.errTextSig.Set("")
	snap := fs.prov.srv.Stats()
	fs.runningSig.Set(snap.Running)
	fs.listenSig.Set(snap.ListenAddr)
	fs.shareURLSig.Set(shareURL)
	fs.statsSig.Set(formatShareStats(snap))
	fs.logsTextSig.Set(strings.Join(snap.RecentLogs, "\n"))
	fs.previewRevSig.Set(fs.previewRevSig.Peek() + 1)

	if fs.ctx.CopyText != nil && shareURL != "" {
		fs.ctx.CopyText(shareURL)
	}
	if fs.ctx.Toast != nil {
		fs.ctx.Toast(i18n.T("HTTP 共享已启动并复制访问地址: ", "Started & copied URL: ") + shareURL)
	}
}

func (fs *fileShareSession) stopServer() {
	fs.prov.srv.Stop()
	snap := fs.prov.srv.Stats()
	fs.runningSig.Set(false)
	fs.listenSig.Set("")
	fs.shareURLSig.Set("")
	fs.statsSig.Set(formatShareStats(snap))
	if fs.ctx.Toast != nil {
		fs.ctx.Toast(i18n.T("已停止 HTTP 文件共享服务", "Stopped HTTP File Share server"))
	}
}

func (fs *fileShareSession) applyDirectory(dir string) {
	clean := core.ExpandUserPath(strings.TrimSpace(dir))
	if clean == "" {
		return
	}
	if st, err := os.Stat(clean); err == nil && !st.IsDir() {
		clean = filepath.Dir(clean)
	}
	fs.rootDirSig.Set(clean)
	fs.previewSubSig.Set("")
	fs.previewRevSig.Set(fs.previewRevSig.Peek() + 1)
	fs.prov.mu.Lock()
	fs.prov.rootDir = clean
	fs.prov.mu.Unlock()

	if fs.prov.srv.IsRunning() {
		if err := fs.prov.srv.SetRootDir(clean); err != nil {
			fs.errTextSig.Set(err.Error())
			return
		}
		fs.errTextSig.Set("")
		snap := fs.prov.srv.Stats()
		fs.logsTextSig.Set(strings.Join(snap.RecentLogs, "\n"))
	}
}

func (fs *fileShareSession) commitBindAddr() {
	fs.bindTouchedSig.Set(true)
	addr := strings.TrimSpace(fs.bindAddrSig.Peek())
	if addr == "" {
		return
	}
	if !isValidBindHostPort(addr) {
		fs.errTextSig.Set(bindValidationMessage())
		return
	}
	fs.errTextSig.Set("")
	if fs.prov.srv.IsRunning() {
		if u, err := fs.prov.srv.Rebind(addr, true); err == nil {
			fs.prov.mu.Lock()
			fs.prov.bindAddr = addr
			fs.prov.mu.Unlock()
			fs.shareURLSig.Set(u)
			fs.listenSig.Set(fs.prov.srv.Stats().ListenAddr)
		} else {
			fs.errTextSig.Set(err.Error())
		}
	}
}

func (fs *fileShareSession) copyToast(val, msg string) {
	if val == "" {
		return
	}
	if fs.ctx.CopyText != nil {
		fs.ctx.CopyText(val)
	}
	if fs.ctx.Toast != nil && msg != "" {
		fs.ctx.Toast(msg)
	}
}

func isValidBindHostPort(addr string) bool {
	_, pStr, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false
	}
	p, err := strconv.Atoi(pStr)
	if err != nil {
		return false
	}
	return p == 0 || (p >= 1024 && p <= 65535)
}

func (fs *fileShareSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "toggle", Title: i18n.T("启动 / 停止 HTTP 共享服务", "Start / Stop HTTP Share"), Run: func() {
			if fs.prov.srv.IsRunning() {
				fs.stopServer()
			} else {
				fs.startServer()
			}
		}},
		{ID: "copy-url", Title: i18n.T("复制局域网共享链接", "Copy LAN Share URL"), Run: func() {
			if u := fs.shareURLSig.Peek(); u != "" {
				fs.copyToast(u, i18n.T("已复制链接 ", "Copied ")+u)
			}
		}},
		{ID: "open-folder", Title: i18n.T("在文件管理器打开共享目录", "Open Shared Folder in File Manager"), Run: func() {
			if d := core.ExpandUserPath(strings.TrimSpace(fs.rootDirSig.Peek())); d != "" {
				_ = desktop.Shell.OpenPath(d)
			}
		}},
	}
}

func (fs *fileShareSession) Render() {
	fs.uiMu.Lock()
	fs.uiCtx = ui.Current()
	fs.uiMu.Unlock()
	if fs.ctx.SubInput != nil {
		uikit.WatchChange(fs.ctx.SubInput, func(v string) {
			if trimmed := strings.TrimSpace(v); trimmed != "" {
				fs.applyDirectory(trimmed)
			}
		})
	}
	uikit.WatchChange(fs.pinSig, func(v string) {
		pin := strings.TrimSpace(v)
		fs.prov.mu.Lock()
		fs.prov.accessPIN = pin
		fs.prov.mu.Unlock()
		fs.prov.srv.UpdateAccessPIN(pin)
	})
	uikit.WatchChange(fs.bindAddrSig, func(v string) {
		if isValidBindHostPort(v) && fs.errTextSig.Peek() == bindValidationMessage() {
			fs.errTextSig.Set("")
		}
	})

	ui.ScrollView().Style(uikit.PageFill, s.Padding(14, 18)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			// 1. Service Header & Start/Stop Controls
			uikit.Card(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Width(s.Fill)).Children(func() {
					ui.Icon(uikit.IconShare).Style(s.Width(18), s.Height(18), s.TextColor(s.Palette.Accent))
					ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
						ui.Text(i18n.TFunc("HTTP 局域网文件共享服务", "LAN HTTP File Share Server")).
							Style(s.FontSize(14.5), s.FontWeight(s.Bold))
						ui.Text(i18n.TFunc(
							"零配置浏览器文件浏览、拖拽流式上传、整目录 ZIP 打包下载与 curl -T 直传（关闭窗口后服务仍可在后台保持运行）",
							"Browser file explorer, multipart & curl -T uploads, folder ZIP download, and PIN auth",
						)).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
					})

					ui.Dynamic(func() {
						running := fs.runningSig.Get()
						stats := fs.statsSig.Get()
						if running {
							ui.Text(stats).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.Accent))
							uikit.StatusBadge(i18n.T("运行中", "RUNNING"), components.ToneSuccess)
							uikit.DangerButtonSM(i18n.TFunc("停止共享", "Stop Server"), fs.stopServer)
						} else {
							uikit.StatusBadge(i18n.T("已停止", "STOPPED"), components.ToneNeutral)
							uikit.PrimaryButton(i18n.TFunc("启动共享服务", "Start Server"), fs.startServer)
						}
					})
				})
			})

			// 2. Shared Folder, Listen Address, PIN & Upload Permissions
			uikit.Card(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).Children(func() {
					ui.Text(i18n.TFunc("共享根目录 (Shared Directory)", "Shared Root Directory")).Style(uikit.SectionHeading, s.Grow(1))
					if home, err := os.UserHomeDir(); err == nil && home != "" {
						for _, pair := range []struct {
							label string
							path  string
						}{
							{"Home (~)", home},
							{"Downloads", filepath.Join(home, "Downloads")},
							{"Desktop", filepath.Join(home, "Desktop")},
							{"Documents", filepath.Join(home, "Documents")},
						} {
							if info, sErr := os.Stat(pair.path); sErr == nil && info.IsDir() {
								pCopy := pair.path
								lblCopy := pair.label
								uikit.ChipButton(lblCopy, pCopy, false, func() { fs.applyDirectory(pCopy) })
							}
						}
					}
				})

				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
					ui.TextInput(fs.rootDirSig).
						Placeholder("~/Downloads").
						OnSubmit(func() { fs.applyDirectory(fs.rootDirSig.Peek()) }).
						Label("Shared directory").
						Style(uikit.SquareInput, s.Grow(1), s.Font("monospace"), s.FontSize(12))
					uikit.SecondaryButtonSM(i18n.TFunc("应用", "Apply"), func() {
						fs.applyDirectory(fs.rootDirSig.Peek())
					})
					uikit.SecondaryButtonSM(i18n.TFunc("选择目录…", "Browse…"), func() {
						win := desktop.CurrentWindow()
						go func() {
							paths, err := desktop.Dialog.Open(desktop.OpenDialogOptions{
								Parent:    win,
								Title:     "Select Folder to Share via HTTP",
								Directory: true,
							})
							if err == nil && len(paths) > 0 && win != nil {
								win.Update(func() { fs.applyDirectory(paths[0]) })
							}
						}()
					})
					uikit.SecondaryButtonSM(i18n.TFunc("打开目录", "Reveal"), func() {
						if d := core.ExpandUserPath(strings.TrimSpace(fs.rootDirSig.Peek())); d != "" {
							_ = desktop.Shell.OpenPath(d)
						}
					})
				})

				ui.Divider()

				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(14), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
						ui.Text(i18n.TFunc("监听地址与端口 (0.0.0.0 允许局域网访问)", "Bind Address & Port")).
							Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
						ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Width(s.Fill)).Children(func() {
							bindInp := ui.TextInput(fs.bindAddrSig).
								Placeholder("0.0.0.0:8799").
								OnSubmit(fs.commitBindAddr)
							bindInp.OnFocus(func(focused bool) {
								if !focused {
									fs.bindTouchedSig.Set(true)
									addr := strings.TrimSpace(fs.bindAddrSig.Peek())
									if addr != "" && !isValidBindHostPort(addr) {
										fs.errTextSig.Set(bindValidationMessage())
									}
								}
							}).Label("Bind address").Style(uikit.SquareInput, s.Grow(1), s.Font("monospace"), s.FontSize(12))
							uikit.SecondaryButtonSM(i18n.TFunc("局域网 0.0.0.0", "LAN 0.0.0.0"), func() {
								fs.bindAddrSig.Set("0.0.0.0:8799")
								fs.commitBindAddr()
							})
							uikit.SecondaryButtonSM(i18n.TFunc("仅本机 127.0.0.1", "Localhost"), func() {
								fs.bindAddrSig.Set("127.0.0.1:8799")
								fs.commitBindAddr()
							})
						})
					})

					ui.Column().Style(s.Width(350), s.NoShrink(true), s.Gap(4)).Children(func() {
						ui.Text(i18n.TFunc("访问 PIN 口令（留空免密；支持运行中热更新）", "Access PIN (Optional; live hot-reload)")).
							Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
						ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Width(s.Fill)).Children(func() {
							ui.Dynamic(func() {
								show := fs.showPINSig.Get()
								inp := ui.TextInput(fs.pinSig).
									Placeholder(i18n.TFunc("免密访问…", "No PIN…"))
								if !show {
									inp.Password(true)
								}
								inp.Label("Access PIN").Style(uikit.SquareInput, s.Grow(1), s.Font("monospace"), s.FontSize(12))
							})
							uikit.SecondaryButtonSM(func() string {
								if fs.showPINSig.Get() {
									return i18n.T("隐藏", "Hide")
								}
								return i18n.T("显示", "Show")
							}, func() {
								fs.showPINSig.Set(!fs.showPINSig.Peek())
							})
							uikit.SecondaryButtonSM(i18n.TFunc("随机 PIN", "Gen PIN"), func() {
								pin := generateNumericPIN(6)
								fs.showPINSig.Set(true)
								fs.pinSig.Set(pin)
							})
							ui.Show(func() bool { return strings.TrimSpace(fs.pinSig.Get()) != "" }, func() {
								uikit.SecondaryButtonSM(i18n.TFunc("清空", "Clear"), func() {
									fs.pinSig.Set("")
								})
							})
						})
					})
				})

				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Width(s.Fill)).Children(func() {
					uikit.ToggleSwitch(
						fs.allowUploadSig,
						"Allow Remote Uploads",
						i18n.T("允许访客通过网页拖拽或 curl -T 上传文件与创建子文件夹（支持实时热切换）", "Allow browser & curl -T file uploads and mkdir (live toggle)"),
						func(on bool) {
							fs.prov.mu.Lock()
							fs.prov.allowUpload = on
							fs.prov.mu.Unlock()
							fs.prov.srv.SetAllowUpload(on)
						},
					)
				})

				ui.Dynamic(func() {
					bind := fs.bindAddrSig.Get()
					pin := strings.TrimSpace(fs.pinSig.Get())
					if isValidBindHostPort(bind) && !isLoopbackBind(bind) && pin == "" {
						ui.Row().Style(
							s.Direction(s.Horizontal),
							s.Align(s.Center),
							s.Gap(8),
							s.Padding(6, 10),
							s.Width(s.Fill),
							s.Background(s.Palette.Background),
							s.BorderWidth(1, 1, 1, 3),
							s.BorderColor(s.Palette.Warning),
						).Children(func() {
							ui.Text(i18n.T(
								"提示：当前监听全部局域网网卡且未设置 PIN 口令，同一局域网内设备均可直接浏览文件。公共 Wi-Fi 环境建议设置随机 PIN。",
								"Notice: Bound to non-loopback interfaces without an Access PIN. Anyone on the local network can browse shared files.",
							)).Style(s.FontSize(11.5), s.TextColor(s.Palette.Warning))
						})
					}
					if eStr := fs.errTextSig.Get(); eStr != "" {
						uikit.InlineAlertDismissible(eStr, true, func() {
							fs.errTextSig.Set("")
						})
					}
				})
			}, s.Gap(8))

			// 3. Multi-NIC Reachable URLs & CLI Upload Snippet (visible while running)
			ui.Show(fs.runningSig.Get, func() {
				uikit.Card(func() {
					ui.Dynamic(func() {
						shareURL := fs.shareURLSig.Get()
						listenAddr := fs.listenSig.Get()
						pin := strings.TrimSpace(fs.pinSig.Get())
						endpoints := enumerateReachableURLs(listenAddr, shareURL)

						ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).Children(func() {
							ui.Text(i18n.T("可达访问地址矩阵 (Multi-NIC Endpoints)", "Reachable Network URLs")).Style(uikit.SectionHeading, s.Grow(1))
							ui.Text("Listen: "+listenAddr).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.Accent))
						})

						for _, ep := range endpoints {
							epCopy := ep
							ui.Row().ContextMenu(func(m *ui.Menu) {
								uikit.StyleMenu(m)
								m.Item(i18n.T("复制访问链接", "Copy Share URL")).OnClick(func() {
									fs.copyToast(epCopy.URL, i18n.T("已复制访问链接: ", "Copied URL: ")+epCopy.URL)
								})
								m.Item(i18n.T("在浏览器打开", "Open in Browser")).OnClick(func() {
									_ = desktop.Shell.OpenExternal(epCopy.URL)
								})
							}).Style(uikit.CardRow, s.Padding(6, 10)).Children(func() {
								ui.Text("["+epCopy.Iface+"]").
									Style(s.Width(108), s.Font("monospace"), s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent), s.NoShrink(true))
								ui.Text(epCopy.URL).Style(uikit.MonoValue).Selectable()
								uikit.SecondaryButtonSM(i18n.T("复制链接", "Copy URL"), func() {
									fs.copyToast(epCopy.URL, i18n.T("已复制访问链接: ", "Copied URL: ")+epCopy.URL)
								})
								uikit.SecondaryButtonSM(i18n.T("浏览器打开", "Open"), func() {
									_ = desktop.Shell.OpenExternal(epCopy.URL)
								})
							})
						}

						if fs.allowUploadSig.Get() && shareURL != "" {
							shQuote := func(v string) string {
								return "'" + strings.ReplaceAll(v, "'", "'\\''") + "'"
							}
							quotedURL := shQuote(strings.TrimRight(shareURL, "/") + "/")
							curlCmd := "curl -T ./file.bin " + quotedURL
							if pin != "" {
								curlCmd = "curl -u " + shQuote(":"+pin) + " -T ./file.bin " + quotedURL
							}
							uikit.RenderKVCard(i18n.T("命令行直传 (PUT)", "CLI PUT Upload"), curlCmd, i18n.T("复制命令", "Copy CLI"), func(v string) {
								fs.copyToast(v, i18n.T("已复制 curl 上传命令", "Copied curl upload command"))
							})
						}
					})
				}, s.Gap(6))
			})

			// 4. Two-Column Live Directory Preview & Access Logs
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(10), s.Width(s.Fill), s.Align(s.Start)).Children(func() {
				// Left: Shared Directory File Preview
				uikit.Card(func() {
					ui.Dynamic(func() {
						_ = fs.previewRevSig.Get()
						root := fs.rootDirSig.Get()
						sub := fs.previewSubSig.Get()
						_, total, _ := readDirectoryPreview(root, sub)
						ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
							title := i18n.T("共享目录内容预览", "Shared Folder Contents")
							if sub != "" {
								title += "  /" + sub
							}
							ui.Text(fmt.Sprintf("%s (%d)", title, total)).Style(uikit.SectionHeading, s.Grow(1), s.SingleLine(true))
							if sub != "" {
								uikit.SecondaryButtonSM(i18n.T("↑ 上级", "↑ Up"), func() {
									parent := path.Dir(sub)
									if parent == "." || parent == "/" {
										parent = ""
									}
									fs.previewSubSig.Set(parent)
								})
							}
							uikit.SecondaryButtonSM(i18n.T("刷新", "Refresh"), func() {
								fs.previewRevSig.Set(fs.previewRevSig.Peek() + 1)
							})
						})
					})

					// Keep ScrollView outside previewRevSig Dynamic so auto-refresh preserves scroll position.
					ui.ScrollView().Style(s.Width(s.Fill), s.Height(196), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Padding(4, 6)).Children(func() {
						ui.Dynamic(func() {
							_ = fs.previewRevSig.Get()
							root := fs.rootDirSig.Get()
							sub := fs.previewSubSig.Get()
							running := fs.runningSig.Get()
							shareURL := fs.shareURLSig.Get()
							items, _, readErr := readDirectoryPreview(root, sub)
							if readErr != "" {
								ui.Text(readErr).Style(s.FontSize(11.5), s.TextColor(s.Palette.Danger), s.Padding(8))
								return
							}
							if len(items) == 0 {
								ui.Text(i18n.T("目录为空", "Directory is empty")).
									Style(s.Padding(10), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
								return
							}
							for _, item := range items {
								itCopy := item
								fullDiskPath := filepath.Join(core.ExpandUserPath(strings.TrimSpace(root)), filepath.FromSlash(itCopy.RelPath))
								ui.Row().ContextMenu(func(m *ui.Menu) {
									uikit.StyleMenu(m)
									if itCopy.IsDir {
										m.Item(i18n.T("进入此子目录", "Open Subdirectory")).OnClick(func() {
											fs.previewSubSig.Set(itCopy.RelPath)
										})
										if running && shareURL != "" {
											zipURL := buildItemDownloadURL(shareURL, itCopy.RelPath, true)
											m.Item(i18n.T("复制目录 ZIP 下载直链", "Copy Folder ZIP URL")).OnClick(func() {
												fs.copyToast(zipURL, i18n.T("已复制目录 ZIP 下载直链", "Copied folder ZIP download URL"))
											})
										}
									} else if running && shareURL != "" {
										dlURL := buildItemDownloadURL(shareURL, itCopy.RelPath, false)
										m.Item(i18n.T("复制文件下载直链", "Copy Direct Download URL")).OnClick(func() {
											fs.copyToast(dlURL, i18n.T("已复制文件下载直链", "Copied file download URL"))
										})
									}
									m.Item(i18n.T("在文件管理器中定位", "Reveal in File Manager")).OnClick(func() {
										_ = desktop.Shell.RevealItem(fullDiskPath)
									})
									m.Item(i18n.T("复制文件名", "Copy Name")).OnClick(func() {
										fs.copyToast(itCopy.Name, i18n.T("已复制名称: ", "Copied name: ")+itCopy.Name)
									})
								}).Style(
									s.Direction(s.Horizontal),
									s.Align(s.Center),
									s.Gap(8),
									s.Height(26),
									s.Padding(0, 6),
									s.Width(s.Fill),
									s.Hover(s.Background(s.Palette.SurfaceHover)),
								).Children(func() {
									if itCopy.IsDir {
										ui.Icon(uikit.IconFolder).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.Accent), s.NoShrink(true))
										ui.ButtonBase().
											Focusable().
											Label(itCopy.Name).
											Style(uikit.SquareControl, s.Grow(1), s.Height(24), s.Justify(s.Start), s.Align(s.Center), s.Cursor(s.CursorPointer)).
											OnClick(func() { fs.previewSubSig.Set(itCopy.RelPath) }).
											Children(func() {
												ui.Text(itCopy.Name+"/").
													Style(s.Font("monospace"), s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent), s.SingleLine(true))
											})
										ui.Text("DIR").Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
										if running && shareURL != "" {
											zipURL := buildItemDownloadURL(shareURL, itCopy.RelPath, true)
											uikit.ChipButton("ZIP", zipURL, false, func() {
												fs.copyToast(zipURL, i18n.T("已复制目录 ZIP 下载直链", "Copied folder ZIP download URL"))
											})
										}
									} else {
										ui.Icon(uikit.IconFile).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
										ui.ButtonBase().
											Focusable().
											Label(itCopy.Name).
											Tooltip(i18n.T("点击或按回车复制文件名", "Click or press Enter to copy filename")).
											Style(uikit.SquareControl, s.Grow(1), s.Height(24), s.Justify(s.Start), s.Align(s.Center), s.Cursor(s.CursorPointer)).
											OnClick(func() {
												fs.copyToast(itCopy.Name, i18n.T("已复制名称: ", "Copied name: ")+itCopy.Name)
											}).
											Children(func() {
												ui.Text(itCopy.Name).Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true))
											})
										ui.Text(humanBytes(itCopy.Size)).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
										if running && shareURL != "" {
											dlURL := buildItemDownloadURL(shareURL, itCopy.RelPath, false)
											uikit.ChipButton(i18n.T("复制直链", "Copy URL"), dlURL, false, func() {
												fs.copyToast(dlURL, i18n.T("已复制文件下载直链", "Copied file download URL"))
											})
										}
									}
								})
							}
						})
					})
				}, s.Grow(1), s.Width(0), s.Gap(6))

				// Right: Live HTTP Access & Transfer Logs
				uikit.Card(func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).Children(func() {
						ui.Text(i18n.TFunc("实时访问与传输日志", "Live Access & Transfer Logs")).Style(uikit.SectionHeading, s.Grow(1))
						ui.Dynamic(func() {
							logs := strings.TrimSpace(fs.logsTextSig.Get())
							empty := logs == ""
							uikit.Button(button.Options{
								Label:          i18n.T("复制日志", "Copy Logs"),
								Variant:        button.VariantSecondary,
								Size:           button.SizeSM,
								Disabled:       empty,
								DisabledReason: i18n.T("当前暂无访问或传输日志可复制", "No access or transfer logs to copy yet"),
								OnClick: func() {
									fs.copyToast(fs.logsTextSig.Peek(), i18n.T("已复制访问日志", "Copied access logs"))
								},
							})
						})
					})
					ui.TextArea(fs.logsTextSig).
						ReadOnly(true).
						Placeholder(i18n.TFunc("启动服务后将在此实时显示客户端访问、文件下载与上传记录…", "Start the server to inspect live HTTP requests and file transfers…")).
						Label("Access logs").
						Style(uikit.SquareInput, s.Width(s.Fill), s.Height(196), s.Font("monospace"), s.FontSize(11.5))
				}, s.Grow(1), s.Width(0), s.Gap(6))
			})
		})
	})
}
