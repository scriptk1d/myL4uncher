package search

import (
	"strconv"
	"testing"
)

func buildBenchTargets(n int) []Target {
	samples := []struct {
		title    string
		subtitle string
		aliases  []string
	}{
		{"Visual Studio Code", "/usr/share/applications/code.desktop", []string{"code", "vscode", "IDE", "代码编辑器"}},
		{"微信", "/opt/wechat/wechat.desktop", []string{"WeChat", "weixin", "即时通讯"}},
		{"网易云音乐", "/opt/music/cloudmusic.desktop", []string{"CloudMusic", "music", "音乐播放器"}},
		{"Chromium Web Browser", "/usr/share/applications/chromium.desktop", []string{"browser", "web", "浏览器"}},
		{"Blender 3D Studio", "/usr/share/applications/blender.desktop", []string{"3d", "render", "modeling", "三维建模"}},
		{"LibreOffice Writer", "/usr/share/applications/libreoffice-writer.desktop", []string{"doc", "word", "办公文档"}},
		{"JSON Formatter & Query", "Format, minify, and query JSON documents", []string{"json", "jq", "pretty", "格式化"}},
		{"Password Vault Manager", "Unlock and search KDBX 4.1 password databases", []string{"keepass", "kdbx", "totp", "密码库"}},
		{"Local Network Analyzer", "Inspect NICs, routes, ARP neighbors, and sockets", []string{"network", "route", "socket", "网络拓扑"}},
		{"Markdown Scratchpad Notes", "Folder-based notes with optional password lock", []string{"notes", "markdown", "随手记", "笔记"}},
	}
	out := make([]Target, n)
	for i := 0; i < n; i++ {
		s := samples[i%len(samples)]
		suffix := strconv.Itoa(i)
		out[i] = NewTarget("item:"+suffix, s.title+" "+suffix, s.subtitle, s.aliases, 15)
	}
	return out
}

func BenchmarkAnalyzeTextMixed(b *testing.B) {
	inputs := []string{
		"Visual Studio Code",
		"JSONViewerAndDiffWorkbench",
		"网易云音乐",
		"切换深色 / 浅色主题",
		"org.freedesktop.NetworkManager",
		"KeePass Password Vault & TOTP",
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, in := range inputs {
			_ = AnalyzeText(in)
		}
	}
}

func BenchmarkScore500Targets(b *testing.B) {
	targets := buildBenchTargets(500)
	queries := []string{
		"v",
		"vsc",
		"visual code",
		"wx",
		"weixin",
		"yunyin",
		"json",
		"mmk",
		"nonexistentxyz",
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		q := queries[i%len(queries)]
		matched := 0
		for j := range targets {
			if _, ok := Score(targets[j], q); ok {
				matched++
			}
		}
		if matched < 0 {
			b.Fatal("unreachable")
		}
	}
}
