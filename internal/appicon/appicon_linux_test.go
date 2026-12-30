//go:build linux && !android && (amd64 || arm64 || loong64)

package appicon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSeedXDGIconAndDesktopEntryUnifiesIdentityAndTouchesHicolor(t *testing.T) {
	dataHome := t.TempDir()
	appsDir := filepath.Join(dataHome, "applications")
	hicolorDir := filepath.Join(dataHome, "icons", "hicolor")
	if err := os.MkdirAll(appsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(hicolorDir, "256x256", "apps"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Simulate legacy v0.4.1 mixed-case desktop and icon artifacts.
	staleDesktop := filepath.Join(appsDir, "myL4uncher.desktop")
	if err := os.WriteFile(staleDesktop, []byte("[Desktop Entry]\nName=myL4uncher\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	staleIcon := filepath.Join(hicolorDir, "256x256", "apps", "myL4uncher.png")
	if err := os.WriteFile(staleIcon, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	iconsRoot, err := SeedXDGIconAndDesktopEntry(dataHome, "/home/user/Downloads/myL4uncher")
	if err != nil {
		t.Fatalf("SeedXDGIconAndDesktopEntry failed: %v", err)
	}
	if iconsRoot != filepath.Join(dataHome, "icons") {
		t.Fatalf("unexpected iconsRoot: %q", iconsRoot)
	}

	if _, err := os.Stat(staleDesktop); !os.IsNotExist(err) {
		t.Fatalf("expected stale mixed-case desktop entry removed, err=%v", err)
	}
	if _, err := os.Stat(staleIcon); !os.IsNotExist(err) {
		t.Fatalf("expected stale mixed-case icon file removed, err=%v", err)
	}

	canonicalDesktop := filepath.Join(appsDir, "myl4uncher.desktop")
	raw, err := os.ReadFile(canonicalDesktop)
	if err != nil {
		t.Fatalf("expected canonical myl4uncher.desktop written: %v", err)
	}
	if !strings.Contains(string(raw), "StartupWMClass=myl4uncher\n") {
		t.Fatalf("expected StartupWMClass=myl4uncher, got:\n%s", string(raw))
	}

	for _, rel := range []string{
		"32x32/apps/myl4uncher.png",
		"48x48/apps/myl4uncher.png",
		"64x64/apps/myl4uncher.png",
		"128x128/apps/myl4uncher.png",
		"256x256/apps/myl4uncher.png",
		"512x512/apps/myl4uncher.png",
		"scalable/apps/myl4uncher.svg",
		"512x512/apps/io.github.scriptk1d.myl4uncher.png",
	} {
		p := filepath.Join(hicolorDir, filepath.FromSlash(rel))
		if st, err := os.Stat(p); err != nil || st.Size() == 0 {
			t.Fatalf("expected seeded icon %s, err=%v", p, err)
		}
	}

	// Simulate an older top-level hicolor directory mtime lagging behind seeded files,
	// and verify re-seeding advances hicolor's mtime for KIconLoader cache invalidation.
	oldTime := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(hicolorDir, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if _, err := SeedXDGIconAndDesktopEntry(dataHome, "/home/user/Downloads/myL4uncher"); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(hicolorDir)
	if err != nil {
		t.Fatal(err)
	}
	if !st.ModTime().After(oldTime.Add(time.Minute)) {
		t.Fatalf("expected hicolor mtime refreshed from %v, got %v", oldTime, st.ModTime())
	}
}
