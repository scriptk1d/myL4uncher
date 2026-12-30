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

	// Simulate legacy single-segment and mixed-case desktop and icon artifacts.
	staleMixed := filepath.Join(appsDir, "myL4uncher.desktop")
	if err := os.WriteFile(staleMixed, []byte("[Desktop Entry]\nName=myL4uncher\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	staleSingle := filepath.Join(appsDir, "myl4uncher.desktop")
	if err := os.WriteFile(staleSingle, []byte("[Desktop Entry]\nName=myL4uncher\n"), 0o644); err != nil {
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

	if _, err := os.Stat(staleMixed); !os.IsNotExist(err) {
		t.Fatalf("expected stale mixed-case desktop entry removed, err=%v", err)
	}
	if _, err := os.Stat(staleSingle); !os.IsNotExist(err) {
		t.Fatalf("expected stale single-segment desktop entry removed, err=%v", err)
	}
	if _, err := os.Stat(staleIcon); !os.IsNotExist(err) {
		t.Fatalf("expected stale mixed-case icon file removed, err=%v", err)
	}

	canonicalDesktop := filepath.Join(appsDir, "io.github.scriptk1d.myl4uncher.desktop")
	raw, err := os.ReadFile(canonicalDesktop)
	if err != nil {
		t.Fatalf("expected canonical io.github.scriptk1d.myl4uncher.desktop written: %v", err)
	}
	if !strings.Contains(string(raw), "StartupWMClass=io.github.scriptk1d.myl4uncher\n") {
		t.Fatalf("expected StartupWMClass=io.github.scriptk1d.myl4uncher, got:\n%s", string(raw))
	}
	if strings.Contains(string(raw), "NoDisplay=true") {
		t.Fatalf("did not expect NoDisplay=true when no system desktop entry exists, got:\n%s", string(raw))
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

func TestPortalDesktopEntryWithSystemLegacySetsNoDisplayAndOverridesEnv(t *testing.T) {
	dataHome := t.TempDir()
	sysDir := t.TempDir()
	exePath := "/usr/bin/myl4uncher"

	sysLegacy := filepath.Join(sysDir, "myl4uncher.desktop")
	if err := os.WriteFile(sysLegacy, []byte("[Desktop Entry]\nName=myL4uncher\nExec=/usr/bin/myl4uncher\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := ensureCanonicalReverseDesktopFile(dataHome, exePath, []string{sysDir})
	want := filepath.Join(dataHome, "applications", "io.github.scriptk1d.myl4uncher.desktop")
	if got != want {
		t.Fatalf("expected portal desktop path %q, got %q", want, got)
	}
	raw, err := os.ReadFile(want)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "NoDisplay=true\n") {
		t.Fatalf("expected NoDisplay=true when system myl4uncher.desktop matches exe, got:\n%s", string(raw))
	}

	if !shouldOverridePortalDesktopEnv("") {
		t.Fatal("expected empty env to be overridden")
	}
	if !shouldOverridePortalDesktopEnv(sysLegacy) {
		t.Fatal("expected single-segment myl4uncher.desktop env to be overridden")
	}
	if shouldOverridePortalDesktopEnv(want) {
		t.Fatal("expected valid existing reverse-DNS desktop file env to be preserved")
	}
}

func TestResolveWaylandGTKIMModuleFallbackWhenMissing(t *testing.T) {
	emptyRoot := t.TempDir()
	if next, changed := resolveWaylandGTKIMModule("fcitx", true, []string{emptyRoot}); !changed || next != "wayland" {
		t.Fatalf("expected fallback to wayland when fcitx GTK4 immodule is missing, got next=%q changed=%v", next, changed)
	}
	if next, changed := resolveWaylandGTKIMModule("fcitx", false, []string{emptyRoot}); changed || next != "fcitx" {
		t.Fatalf("expected no change on X11, got next=%q changed=%v", next, changed)
	}

	modDir := filepath.Join(emptyRoot, "4.0.0", "immodules")
	if err := os.MkdirAll(modDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modDir, "libim-fcitx5.so"), []byte("elf"), 0o644); err != nil {
		t.Fatal(err)
	}
	if next, changed := resolveWaylandGTKIMModule("fcitx", true, []string{emptyRoot}); changed || next != "fcitx" {
		t.Fatalf("expected fcitx preserved when GTK4 immodule exists, got next=%q changed=%v", next, changed)
	}
}
