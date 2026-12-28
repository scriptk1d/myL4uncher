package fileshare

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/httpfileshare"
	"github.com/scriptk1d/nothing/components"
)

// Provider manages a background-capable pure-Go LAN HTTP File Share server ported from myterm.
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

type fileShareSession struct {
	prov *Provider
	ctx  core.SessionContext

	rootDirSig     *ui.Signal[string]
	bindAddrSig    *ui.Signal[string]
	pinSig         *ui.Signal[string]
	allowUploadSig *ui.Signal[bool]

	runningSig  *ui.Signal[bool]
	listenSig   *ui.Signal[string]
	shareURLSig *ui.Signal[string]
	statsSig    *ui.Signal[string]
	logsTextSig *ui.Signal[string]
	errTextSig  *ui.Signal[string]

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
		pinSig:         ui.NewSignal(initPIN),
		allowUploadSig: ui.NewSignal(initUpload),
		runningSig:     ui.NewSignal(snap.Running),
		listenSig:      ui.NewSignal(snap.ListenAddr),
		shareURLSig:    ui.NewSignal(snap.ShareURL),
		statsSig:       ui.NewSignal(formatShareStats(snap)),
		logsTextSig:    ui.NewSignal(strings.Join(snap.RecentLogs, "\n")),
		errTextSig:     ui.NewSignal(""),
		stopPoll:       make(chan struct{}),
	}
	go fs.pollStatsLoop()
	return fs
}

func (fs *fileShareSession) ManifestID() string   { return "fileshare" }
func (fs *fileShareSession) FeatureCode() string  { return "fileshare.http" }
func (fs *fileShareSession) Title() string        { return i18n.T("HTTP 局域网文件共享", "HTTP Local File Share") }
func (fs *fileShareSession) Icon() *ui.SVG        { return uikit.IconShare }
func (fs *fileShareSession) PreferredWidth() int  { return 880 }
func (fs *fileShareSession) PreferredHeight() int { return 580 }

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
	for {
		select {
		case <-fs.stopPoll:
			return
		case <-tk.C:
			snap := fs.prov.srv.Stats()
			fs.postUI(func() {
				fs.runningSig.Set(snap.Running)
				fs.listenSig.Set(snap.ListenAddr)
				fs.shareURLSig.Set(snap.ShareURL)
				fs.statsSig.Set(formatShareStats(snap))
				fs.logsTextSig.Set(strings.Join(snap.RecentLogs, "\n"))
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

func (fs *fileShareSession) startServer() {
	dir := core.ExpandUserPath(strings.TrimSpace(fs.rootDirSig.Peek()))
	bind := strings.TrimSpace(fs.bindAddrSig.Peek())
	pin := strings.TrimSpace(fs.pinSig.Peek())
	allowUp := fs.allowUploadSig.Peek()

	if bind == "" {
		bind = "0.0.0.0:8799"
		fs.bindAddrSig.Set(bind)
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
			if u := fs.shareURLSig.Peek(); u != "" && fs.ctx.CopyText != nil {
				fs.ctx.CopyText(u)
				if fs.ctx.Toast != nil {
					fs.ctx.Toast(i18n.T("已复制链接 ", "Copied ") + u)
				}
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

	ui.ScrollView().Style(uikit.PageFill, s.Padding(16, 20)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			// 1. Service Header & Start/Stop Controls
			uikit.Card(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Width(s.Fill)).Children(func() {
					ui.Icon(uikit.IconShare).Style(s.Width(18), s.Height(18), s.TextColor(s.Palette.Accent))
					ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
						ui.Text(i18n.TFunc("HTTP 局域网文件共享服务", "LAN HTTP File Share Server")).
							Style(s.FontSize(14.5), s.FontWeight(s.Bold))
						ui.Text(i18n.TFunc(
							"零配置浏览器文件浏览、流式上传、整目录 ZIP 打包下载与 curl -T 命令行直传（关闭窗口后服务仍可在后台保持运行）",
							"Browser file explorer, multipart & curl -T uploads, folder ZIP download, and PIN auth",
						)).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
					})

					ui.Dynamic(func() {
						running := fs.runningSig.Get()
						if running {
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
				ui.Text(i18n.TFunc("共享根目录 (Shared Directory)", "Shared Root Directory")).Style(uikit.SectionHeading)
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
					ui.TextInput(fs.rootDirSig).
						Placeholder("~/Downloads").
						OnSubmit(func() { fs.applyDirectory(fs.rootDirSig.Peek()) }).
						Label("Shared directory").
						Style(uikit.SquareInput, s.Grow(1), s.Font("monospace"), s.FontSize(12))
					uikit.SecondaryButtonSM(i18n.TFunc("应用", "Apply"), func() {
						fs.applyDirectory(fs.rootDirSig.Peek())
					})
					uikit.SecondaryButtonSM(i18n.TFunc("选择文件夹…", "Browse…"), func() {
						win := mygo.CurrentWindow()
						go func() {
							paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
								Parent:    win,
								Title:     "Select Folder to Share via HTTP",
								Directory: true,
							})
							if err == nil && len(paths) > 0 && win != nil {
								win.Update(func() { fs.applyDirectory(paths[0]) })
							}
						}()
					})
				})

				// Quick directory chips
				if home, err := os.UserHomeDir(); err == nil && home != "" {
					ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Wrap(true)).Children(func() {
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
								uikit.SecondaryButtonSM(pair.label, func() { fs.applyDirectory(pCopy) })
							}
						}
					})
				}

				ui.Divider()

				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(12), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
						ui.Text(i18n.TFunc("监听地址与端口 (0.0.0.0 允许局域网访问)", "Bind Address & Port")).
							Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
						ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Width(s.Fill)).Children(func() {
							ui.TextInput(fs.bindAddrSig).
								Placeholder("0.0.0.0:8799").
								OnSubmit(func() {
									addr := strings.TrimSpace(fs.bindAddrSig.Peek())
									if fs.prov.srv.IsRunning() && isValidBindHostPort(addr) {
										if u, err := fs.prov.srv.Rebind(addr, true); err == nil {
											fs.shareURLSig.Set(u)
											fs.errTextSig.Set("")
										} else {
											fs.errTextSig.Set(err.Error())
										}
									}
								}).
								Label("Bind address").
								Style(uikit.SquareInput, s.Grow(1), s.Font("monospace"), s.FontSize(12))
							uikit.SecondaryButtonSM("0.0.0.0:8799", func() {
								fs.bindAddrSig.Set("0.0.0.0:8799")
								if fs.prov.srv.IsRunning() {
									if u, err := fs.prov.srv.Rebind("0.0.0.0:8799", true); err == nil {
										fs.shareURLSig.Set(u)
									}
								}
							})
							uikit.SecondaryButtonSM("127.0.0.1:8799", func() {
								fs.bindAddrSig.Set("127.0.0.1:8799")
								if fs.prov.srv.IsRunning() {
									if u, err := fs.prov.srv.Rebind("127.0.0.1:8799", true); err == nil {
										fs.shareURLSig.Set(u)
									}
								}
							})
						})
					})

					ui.Column().Style(s.Width(240), s.Gap(4)).Children(func() {
						ui.Text(i18n.TFunc("访问 PIN 口令（留空则免密访问）", "Access PIN (Optional)")).
							Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
						ui.TextInput(fs.pinSig).
							Password(true).
							Placeholder(i18n.TFunc("设置访问口令…", "Optional PIN…")).
							Label("Access PIN").
							Style(uikit.SquareInput, s.Width(s.Fill), s.Font("monospace"), s.FontSize(12))
					})
				})

				ui.Dynamic(func() {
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
					if eStr := fs.errTextSig.Get(); eStr != "" {
						ui.Text(eStr).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
					}
				})
			}, s.Gap(10))

			// 3. Live Share URL, CLI Upload Snippet & Access Telemetry
			ui.Show(fs.runningSig.Get, func() {
				uikit.Card(func() {
					ui.Dynamic(func() {
						shareURL := fs.shareURLSig.Get()
						listenAddr := fs.listenSig.Get()
						stats := fs.statsSig.Get()

						uikit.RenderKVCard(i18n.T("局域网访问链接", "LAN Share URL"), shareURL, i18n.T("复制链接", "Copy URL"), func(v string) {
							if fs.ctx.CopyText != nil {
								fs.ctx.CopyText(v)
							}
							if fs.ctx.Toast != nil {
								fs.ctx.Toast(i18n.T("已复制访问链接", "Copied Share URL"))
							}
						})

						curlCmd := fmt.Sprintf("curl -T ./file.bin %s/", strings.TrimRight(shareURL, "/"))
						if pin := strings.TrimSpace(fs.pinSig.Get()); pin != "" {
							curlCmd = fmt.Sprintf("curl -u :%s -T ./file.bin %s/", pin, strings.TrimRight(shareURL, "/"))
						}
						uikit.RenderKVCard(i18n.T("命令行直传示例", "CLI PUT Upload"), curlCmd, i18n.T("复制命令", "Copy CLI"), func(v string) {
							if fs.ctx.CopyText != nil {
								fs.ctx.CopyText(v)
							}
							if fs.ctx.Toast != nil {
								fs.ctx.Toast(i18n.T("已复制 curl 上传命令", "Copied curl upload command"))
							}
						})

						ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Width(s.Fill)).Children(func() {
							ui.Text(fmt.Sprintf("Listen: %s   ·   Traffic: %s", listenAddr, stats)).
								Style(s.Font("monospace"), s.FontSize(11.5), s.TextColor(s.Palette.Accent), s.Grow(1))
							uikit.SecondaryButtonSM(i18n.TFunc("在浏览器打开", "Open in Browser"), func() {
								if shareURL != "" {
									_ = mygo.Shell.OpenExternal(shareURL)
								}
							})
						})
					})
				}, s.Gap(8))
			})

			// 4. Recent HTTP Access Logs
			uikit.Card(func() {
				ui.Text(i18n.TFunc("实时访问与传输日志", "Live Access & Transfer Logs")).Style(uikit.SectionHeading)
				ui.TextArea(fs.logsTextSig).
					ReadOnly(true).
					Placeholder(i18n.TFunc("等待客户端连接…", "Waiting for HTTP requests…")).
					Label("Access logs").
					Style(uikit.SquareInput, s.Width(s.Fill), s.Height(128), s.Font("monospace"), s.FontSize(11.5))
			}, s.Gap(6))
		})
	})
}
