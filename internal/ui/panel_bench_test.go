package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/scriptk1d/myL4uncher/internal/builtin/apps"
	"github.com/scriptk1d/myL4uncher/internal/builtin/calc"
	"github.com/scriptk1d/myL4uncher/internal/builtin/clipboard"
	"github.com/scriptk1d/myL4uncher/internal/builtin/codec"
	"github.com/scriptk1d/myL4uncher/internal/builtin/colornotes"
	"github.com/scriptk1d/myL4uncher/internal/builtin/fileshare"
	"github.com/scriptk1d/myL4uncher/internal/builtin/keepass"
	"github.com/scriptk1d/myL4uncher/internal/builtin/navigator"
	"github.com/scriptk1d/myL4uncher/internal/builtin/nettopo"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/search"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/nothing/ui"
)

func buildBenchFullSuite(b *testing.B, extraApps int) (*store.ConfigStore, *core.Registry) {
	b.Helper()
	tmp := b.TempDir()
	appsDir := filepath.Join(tmp, "extra_apps")
	if err := os.MkdirAll(appsDir, 0o755); err != nil {
		b.Fatal(err)
	}
	templates := []struct {
		slug, nameEN, nameZH, keywords string
	}{
		{"code-editor", "Visual Studio Code", "代码工作台", "ide;editor;code;"},
		{"cloud-music", "Cloud Music Player", "网易云音乐", "music;audio;player;"},
		{"instant-chat", "WeChat Messenger", "微信客户端", "chat;im;weixin;"},
		{"blender-3d", "Blender Studio", "三维创作套件", "3d;render;mesh;"},
		{"doc-writer", "LibreOffice Writer", "文档编辑器", "office;document;writer;"},
		{"packet-shark", "Packet Analyzer", "网络抓包分析", "pcap;network;packet;"},
		{"image-studio", "GIMP Image Studio", "图像设计工具", "image;photo;paint;"},
		{"container-box", "Container Engine", "容器管理中心", "container;pod;oci;"},
	}
	for i := 0; i < extraApps; i++ {
		tpl := templates[i%len(templates)]
		deskPath := filepath.Join(appsDir, fmt.Sprintf("%s-%03d.desktop", tpl.slug, i))
		body := fmt.Sprintf("[Desktop Entry]\nType=Application\nName=%s %d\nName[zh_CN]=%s %d\nExec=/usr/bin/%s-%d\nKeywords=%s\n",
			tpl.nameEN, i, tpl.nameZH, i, tpl.slug, i, tpl.keywords)
		if err := os.WriteFile(deskPath, []byte(body), 0o644); err != nil {
			b.Fatal(err)
		}
	}

	cfgStore := store.NewConfigStore(filepath.Join(tmp, "config.json"))
	_ = cfgStore.Update(func(c *store.Config) {
		c.Language = "zh-CN"
		c.ExtraAppDirs = []string{appsDir}
	})
	i18n.Set("zh-CN")

	frecency := search.NewFrecencyTracker(filepath.Join(tmp, "frecency.json"))
	clipStore := store.NewClipboardStore(filepath.Join(tmp, "clipboard"), 100)
	for i := 0; i < 40; i++ {
		clipStore.AddText(fmt.Sprintf("clipboard snippet %d: https://example.org/item/%d", i, i))
	}
	noteStore := store.NewNotesStore(filepath.Join(tmp, "notes.json"))

	reg := core.NewRegistry(cfgStore, frecency)
	appsProv := apps.NewProvider(cfgStore, tmp, nil)
	reg.Register(appsProv)
	reg.Register(calc.NewProvider())
	reg.Register(clipboard.NewProvider(clipStore))
	reg.Register(codec.NewProvider())
	reg.Register(navigator.NewProvider(cfgStore))
	reg.Register(colornotes.NewProvider(noteStore, cfgStore))
	reg.Register(keepass.NewProvider(cfgStore))
	reg.Register(fileshare.NewProvider())
	reg.Register(nettopo.NewProvider())

	appsProv.RefreshExtraDirsSync()
	if appsProv.Count() != extraApps {
		b.Fatalf("expected %d indexed apps, got %d", extraApps, appsProv.Count())
	}

	b.Cleanup(func() {
		_ = cfgStore.Flush()
		frecency.Flush()
		clipStore.Flush()
		noteStore.Flush()
	})
	return cfgStore, reg
}

func BenchmarkRegistrySearchFull350Apps(b *testing.B) {
	_, reg := buildBenchFullSuite(b, 350)
	queries := []string{
		"v",
		"vs",
		"vsc",
		"wx",
		"yunyin",
		"json",
		"gh nothing",
		"(1024 * 64) + 255",
		"2048 mib to gib",
		`{"hello":"world","items":[1,2,3]}`,
		"#4f7cff",
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		q := queries[i%len(queries)]
		res := reg.Search(q, core.Payload{}, 45, false)
		if len(res) < 0 {
			b.Fatal("unreachable")
		}
	}
}

func BenchmarkOmniBarKeystrokeToFrame(b *testing.B) {
	_, reg := buildBenchFullSuite(b, 350)
	panel := NewPanelController(reg, PanelCallbacks{})
	panel.FixedCanvas = true
	tt := ui.NewTester(panel.View, PanelWidth, PanelCanvasHeight)
	defer tt.Close()
	tt.Advance(0)

	sequence := []string{"", "v", "vs", "vsc", "wx", "json", "1024 mib to gib", ""}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		panel.Query.Set(sequence[i%len(sequence)])
		tt.Advance(0)
	}
}
