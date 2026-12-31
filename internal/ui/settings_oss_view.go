package ui

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/nothing/button"
	"github.com/scriptk1d/nothing/desktop"
	"github.com/scriptk1d/nothing/input"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

type ossSettingsState struct {
	notesDir      *ui.Signal[string]
	enabled       *ui.Signal[bool]
	provider      *ui.Signal[string]
	endpoint      *ui.Signal[string]
	region        *ui.Signal[string]
	bucket        *ui.Signal[string]
	prefix        *ui.Signal[string]
	accessKey     *ui.Signal[string]
	secretKey     *ui.Signal[string]
	showSecretKey *ui.Signal[bool]
	pathStyle     *ui.Signal[bool]
	autoSync      *ui.Signal[bool]
	intervalM     *ui.Signal[string]
	statusText    *ui.Signal[string]
	statusErr     *ui.Signal[bool]
	testingBusy   *ui.Signal[bool]

	testMu     sync.Mutex
	testCancel context.CancelFunc
}

func newOSSSettingsState(cfg store.Config) ossSettingsState {
	oss := cfg.OSSSync
	return ossSettingsState{
		notesDir:      ui.NewSignal(cfg.NotesDir),
		enabled:       ui.NewSignal(oss.Enabled),
		provider:      ui.NewSignal(oss.Provider),
		endpoint:      ui.NewSignal(oss.Endpoint),
		region:        ui.NewSignal(oss.Region),
		bucket:        ui.NewSignal(oss.Bucket),
		prefix:        ui.NewSignal(oss.Prefix),
		accessKey:     ui.NewSignal(oss.AccessKeyID),
		secretKey:     ui.NewSignal(oss.SecretAccessKey),
		showSecretKey: ui.NewSignal(false),
		pathStyle:     ui.NewSignal(oss.PathStyle),
		autoSync:      ui.NewSignal(oss.AutoSync),
		intervalM:     ui.NewSignal(strconv.Itoa(max(1, oss.SyncIntervalMin))),
		statusText:    ui.NewSignal(""),
		statusErr:     ui.NewSignal(false),
		testingBusy:   ui.NewSignal(false),
	}
}

// OpenSection switches the Settings window to a specific tab ("general", "shortcuts", "tools", "bangs", "oss", "data").
func (sc *SettingsController) OpenSection(sec string) {
	if sc != nil && sc.section != nil && sec != "" {
		sc.section.Set(sec)
	}
}

func (sc *SettingsController) cancelOSSTest() {
	sc.oss.testMu.Lock()
	cancel := sc.oss.testCancel
	sc.oss.testCancel = nil
	sc.oss.testMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (sc *SettingsController) saveOSSConfig() store.OSSSyncConfig {
	iv, err := strconv.Atoi(strings.TrimSpace(sc.oss.intervalM.Peek()))
	if err != nil || iv <= 0 {
		iv = 15
	}
	ossCfg := store.OSSSyncConfig{
		Enabled:         sc.oss.enabled.Peek(),
		Provider:        sc.oss.provider.Peek(),
		Endpoint:        strings.TrimSpace(sc.oss.endpoint.Peek()),
		Region:          strings.TrimSpace(sc.oss.region.Peek()),
		Bucket:          strings.TrimSpace(sc.oss.bucket.Peek()),
		Prefix:          strings.TrimSpace(sc.oss.prefix.Peek()),
		AccessKeyID:     strings.TrimSpace(sc.oss.accessKey.Peek()),
		SecretAccessKey: strings.TrimSpace(sc.oss.secretKey.Peek()),
		PathStyle:       sc.oss.pathStyle.Peek(),
		AutoSync:        sc.oss.autoSync.Peek(),
		SyncIntervalMin: iv,
	}
	notesDir := strings.TrimSpace(sc.oss.notesDir.Peek())
	_ = sc.cfgStore.Update(func(cfg *store.Config) {
		cfg.NotesDir = notesDir
		cfg.OSSSync = ossCfg
	})
	if sc.hooks.SetNotesDir != nil {
		if err := sc.hooks.SetNotesDir(notesDir); err != nil {
			sc.oss.statusErr.Set(true)
			sc.oss.statusText.Set(i18n.T("更新笔记目录失败: ", "Failed to update notes directory: ") + err.Error())
		}
	}
	return ossCfg
}

func (sc *SettingsController) renderOSSSyncPage(c *ui.Context) {
	uikit.WatchChange(sc.oss.provider, func(v string) {
		if v == store.OSSProviderMinIO {
			sc.oss.pathStyle.Set(true)
		} else if v == store.OSSProviderAliyun || v == store.OSSProviderTencentCOS {
			sc.oss.pathStyle.Set(false)
		}
		sc.saveOSSConfig()
	})

	uikit.Card(func() {
		ui.Dynamic(func() {
			uikit.SectionHeader(
				uikit.IconNote,
				i18n.T("本地 Markdown 笔记存储目录", "Local Markdown Notes Storage"),
				i18n.T("留空则使用默认数据目录下的 notes/ 子文件夹", "Leave blank to use default <dataDir>/notes/ folder"),
				nil,
			)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			ui.TextInput(sc.oss.notesDir).
				Placeholder(i18n.TFunc("默认: <用户数据目录>/notes", "Default: <userData>/notes")).
				OnSubmit(func() {
					sc.saveOSSConfig()
					uikit.Notify(c, i18n.T("已保存笔记本地目录设置", "Saved notes storage directory"))
				}).
				Label("Notes directory").
				Style(uikit.SquareInput, s.Grow(1), s.Font("monospace"), s.FontSize(12))
			uikit.SecondaryButtonSM(i18n.TFunc("选择目录…", "Browse…"), func() {
				win := desktop.CurrentWindow()
				go func() {
					paths, err := desktop.Dialog.Open(desktop.OpenDialogOptions{
						Parent:            win,
						Title:             "Select Markdown Notes Directory",
						Directory:         true,
						CreateDirectories: true,
					})
					if err == nil && len(paths) > 0 && win != nil {
						win.Update(func() {
							sc.oss.notesDir.Set(paths[0])
							sc.saveOSSConfig()
							uikit.Notify(c, i18n.T("已更新笔记本地目录", "Updated local notes directory"))
						})
					}
				}()
			})
			uikit.SecondaryButtonSM(i18n.TFunc("打开目录", "Reveal"), func() {
				dir := core.ExpandUserPath(strings.TrimSpace(sc.oss.notesDir.Peek()))
				if dir != "" {
					_ = desktop.Shell.OpenPath(dir)
				} else if sc.hooks.OpenDataDir != nil {
					sc.hooks.OpenDataDir()
				}
			})
			uikit.PrimaryButtonSM(i18n.TFunc("应用目录", "Apply"), func() {
				sc.saveOSSConfig()
				uikit.Notify(c, i18n.T("已保存笔记本地目录设置", "Saved notes storage directory"))
			})
		})
	}, s.Gap(10))

	uikit.Card(func() {
		ui.Dynamic(func() {
			uikit.SectionHeader(
				uikit.IconCloud,
				i18n.T("对象存储云同步配置", "Object Storage Cloud Sync"),
				i18n.T("配置对象存储连接参数，用于同步本地 Markdown（.md）与加密笔记（.md.enc）目录", "Configure object-storage credentials to sync local Markdown (.md) and encrypted (.md.enc) notes"),
				func() {
					uikit.InfoHelpPopover("Notes & OSS Sync", i18n.TFunc(
						"支持标准对象存储服务（阿里云 OSS、AWS S3、腾讯云 COS、Cloudflare R2、MinIO）。加密笔记（.md.enc）在上传前已于本地完成加密，云端仅存储密文。",
						"Works with standard object storage services (Alibaba Cloud OSS, AWS S3, Tencent COS, Cloudflare R2, MinIO). Encrypted notes (.md.enc) remain encrypted locally and are stored only as ciphertext in the cloud.",
					))
				},
			)
		})

		ui.Dynamic(func() {
			uikit.ToggleSwitch(sc.oss.enabled, "Enable OSS Sync", i18n.T("启用笔记云同步开关", "Enable Notes Cloud Sync"), func(_ bool) {
				sc.saveOSSConfig()
			})
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Text(i18n.TFunc("对象存储服务商", "Storage Vendor")).Style(s.Width(156), s.FontSize(12.5), s.NoShrink(true))
			providerIDs := []string{
				store.OSSProviderAliyun,
				store.OSSProviderAWSS3,
				store.OSSProviderTencentCOS,
				store.OSSProviderCloudflare,
				store.OSSProviderMinIO,
			}
			ui.SelectNamed(sc.oss.provider, providerIDs, func(v string) string {
				zh := i18n.IsZH()
				switch v {
				case store.OSSProviderAliyun:
					if zh {
						return "阿里云 OSS (Aliyun OSS)"
					}
					return "Alibaba Cloud OSS"
				case store.OSSProviderAWSS3:
					return "AWS S3"
				case store.OSSProviderTencentCOS:
					if zh {
						return "腾讯云 COS (Tencent COS)"
					}
					return "Tencent Cloud COS"
				case store.OSSProviderCloudflare:
					return "Cloudflare R2"
				default:
					if zh {
						return "MinIO / 自定义 S3 兼容"
					}
					return "MinIO / Custom S3-Compatible"
				}
			}).Label("OSS Provider").Style(uikit.SquareControl, s.Grow(1))
		})

		renderOSSFieldRow("Endpoint 接入域名", "Endpoint URL", sc.oss.endpoint, "oss-cn-hangzhou.aliyuncs.com")
		renderOSSFieldRow("Region 区域标识", "Region", sc.oss.region, "cn-hangzhou / ap-southeast-1 / auto")
		renderOSSFieldRow("Bucket 存储桶名", "Bucket Name", sc.oss.bucket, "my-notes-bucket")
		renderOSSFieldRow("Prefix 对象路径前缀", "Object Key Prefix", sc.oss.prefix, "myl4uncher/notes/")
		renderOSSFieldRow("AccessKey ID", "AccessKey ID", sc.oss.accessKey, "LTAI...")

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Text("SecretAccessKey").Style(s.Width(156), s.FontSize(12.5), s.NoShrink(true))
			uikit.PasswordInput(sc.oss.secretKey, input.PasswordOptions{
				Placeholder: "••••••••••••",
				Label:       "SecretAccessKey",
				Font:        "monospace",
				FontSize:    12,
				RevealSig:   sc.oss.showSecretKey,
				OuterStyle:  []s.Attr{s.Grow(1), s.Background(s.Palette.Surface)},
			})
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Text(i18n.TFunc("后台自动同步周期 (分钟)", "Auto-Sync Interval (minutes)")).Style(s.Width(156), s.FontSize(12.5), s.NoShrink(true))
			ui.Select(sc.oss.intervalM, []string{"5", "15", "30", "60"}).Label("Sync Interval").Style(uikit.SquareControl, s.Width(140))
		})

		ui.Dynamic(func() {
			uikit.ToggleSwitch(sc.oss.pathStyle, "Path Style", i18n.T("使用路径式寻址（MinIO / 内网 IP 开启；阿里云 OSS / 腾讯云 COS 保持关闭）", "Use Path-Style Addressing (Enable for MinIO/IP; keep OFF for Aliyun OSS / Tencent COS)"), func(_ bool) {
				sc.saveOSSConfig()
			})
			uikit.ToggleSwitch(sc.oss.autoSync, "Auto Sync", i18n.T("修改笔记后自动同步", "Sync automatically after editing notes"), func(_ bool) {
				sc.saveOSSConfig()
			})
		})

		ui.Dynamic(func() {
			msg := sc.oss.statusText.Get()
			if msg == "" {
				return
			}
			uikit.InlineAlertDismissible(msg, sc.oss.statusErr.Get(), func() {
				sc.oss.statusText.Set("")
			})
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			uikit.PrimaryButtonSM(i18n.TFunc("保存同步配置", "Save Sync Settings"), func() {
				sc.saveOSSConfig()
				sc.oss.statusErr.Set(false)
				sc.oss.statusText.Set(i18n.T("已保存云同步配置", "Saved cloud synchronization settings"))
				uikit.Notify(c, i18n.T("已保存云同步配置", "Saved cloud sync settings"))
			})

			ui.Dynamic(func() {
				_ = i18n.LangSignal.Get()
				busy := sc.oss.testingBusy.Get()
				ep := strings.TrimSpace(sc.oss.endpoint.Get())
				bkt := strings.TrimSpace(sc.oss.bucket.Get())
				missingRequired := ep == "" || bkt == ""

				uikit.Button(button.Options{
					Label:          i18n.T("测试连接配置", "Test Connection"),
					LoadingLabel:   i18n.T("正在校验连接…", "Testing…"),
					LoadingTooltip: i18n.T("正在验证对象存储参数与网络连通性", "Validating object storage parameters"),
					Variant:        button.VariantSecondary,
					Size:           button.SizeSM,
					Loading:        busy,
					Disabled:       missingRequired,
					DisabledReason: i18n.T("请先填写 Endpoint 接入域名与 Bucket 存储桶名称", "Enter Endpoint URL and Bucket Name before testing"),
					OnClick: func() {
						ossCfg := sc.saveOSSConfig()
						sc.cancelOSSTest()
						ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
						sc.oss.testMu.Lock()
						sc.oss.testCancel = cancel
						sc.oss.testMu.Unlock()

						sc.oss.testingBusy.Set(true)
						sc.oss.statusErr.Set(false)
						sc.oss.statusText.Set(i18n.T("正在校验云存储连接参数…", "Validating cloud storage parameters…"))

						go func() {
							defer cancel()
							err := store.TestOrValidateOSSSync(ctx, ossCfg, false)
							c.Post(func() {
								sc.oss.testingBusy.Set(false)
								if errors.Is(ctx.Err(), context.Canceled) {
									sc.oss.statusErr.Set(false)
									sc.oss.statusText.Set(i18n.T("已取消连接测试", "Connection test canceled"))
									return
								}
								if errors.Is(err, store.ErrOSSDriverNotBound) {
									sc.oss.statusErr.Set(false)
									sc.oss.statusText.Set(i18n.T(
										"连接参数格式校验通过，云同步配置已保存。",
										"Connection parameters validated and cloud sync settings saved.",
									))
									uikit.Notify(c, i18n.T("云同步配置校验通过", "Cloud sync settings validated"))
									return
								}
								if err != nil {
									sc.oss.statusErr.Set(true)
									sc.oss.statusText.Set(i18n.T("校验未通过: ", "Validation failed: ") + err.Error())
									return
								}
								sc.oss.statusErr.Set(false)
								sc.oss.statusText.Set(i18n.T("云存储连接测试成功 ("+time.Now().Format("15:04:05")+")", "Cloud storage connection verified"))
							})
						}()
					},
				})

				if busy {
					uikit.SecondaryButtonSM(i18n.T("取消", "Cancel"), func() {
						sc.cancelOSSTest()
						sc.oss.testingBusy.Set(false)
						sc.oss.statusErr.Set(false)
						sc.oss.statusText.Set(i18n.T("已取消连接测试", "Connection test canceled"))
					})
				}
			})
		})
	}, s.Gap(10))
}

func renderOSSFieldRow(labelZH, labelEN string, sig *ui.Signal[string], placeholder string) {
	ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Text(i18n.TFunc(labelZH, labelEN)).Style(s.Width(156), s.FontSize(12.5), s.NoShrink(true))
		ui.TextInput(sig).
			Placeholder(placeholder).
			Label(labelEN).
			Style(uikit.SquareInput, s.Grow(1), s.Font("monospace"), s.FontSize(12))
	})
}
