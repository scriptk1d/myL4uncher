package search

import (
	"path/filepath"
	"testing"
)

func TestPinyinAndFuzzyScoring(t *testing.T) {
	wechat := NewTarget("wechat", "微信", "Messaging", nil, 0)
	if s, ok := Score(wechat, "wx"); !ok || s < 800 {
		t.Fatalf("expected Pinyin initials 'wx' to match WeChat strongly, got (%d, %v)", s, ok)
	}
	if s, ok := Score(wechat, "weixin"); !ok || s < 800 {
		t.Fatalf("expected full Pinyin 'weixin' to match WeChat strongly, got (%d, %v)", s, ok)
	}

	// Polyphone test: character with multiple Pinyin readings ("le" and "yue")
	music := NewTarget("music", "网易云音乐", "Music Player", nil, 0)
	if _, ok := Score(music, "wyyyl"); !ok {
		t.Fatalf("expected polyphone initials 'wyyyl' (le) to match")
	}
	if _, ok := Score(music, "wyyyy"); !ok {
		t.Fatalf("expected polyphone initials 'wyyyy' (yue) to match")
	}

	// CamelCase / Acronym test
	vscode := NewTarget("vscode", "Visual Studio Code", "Code Editor", nil, 0)
	if s, ok := Score(vscode, "vsc"); !ok || s < 800 {
		t.Fatalf("expected acronym 'vsc' to match Visual Studio Code, got (%d, %v)", s, ok)
	}
	if _, ok := Score(vscode, "studio code"); !ok {
		t.Fatalf("expected multi-term query 'studio code' to match")
	}
	if _, ok := Score(vscode, "studio photoshop"); ok {
		t.Fatalf("expected unmatched AND term 'studio photoshop' to fail")
	}
}

func TestFrecencyTracker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "frecency.json")
	ft := NewFrecencyTracker(path)
	t.Cleanup(ft.Flush)
	if b := ft.Boost("app:code"); b != 0 {
		t.Fatalf("expected initial boost 0, got %d", b)
	}
	ft.Record("app:code")
	ft.Record("app:code")
	b := ft.Boost("app:code")
	if b <= 0 {
		t.Fatalf("expected positive frecency boost after recording uses, got %d", b)
	}
	recent := ft.RecentIDs(5)
	if len(recent) != 1 || recent[0] != "app:code" {
		t.Fatalf("unexpected recent IDs: %v", recent)
	}
}
