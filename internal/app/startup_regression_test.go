package app

import (
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	"github.com/scriptk1d/nothing/desktop"
)

type mockInstantProvider struct {
	code   string
	called int
}

func (m *mockInstantProvider) Manifest() core.ToolManifest {
	return core.ToolManifest{
		ID:   "mockinstant",
		Name: "Mock Instant",
		Features: []core.FeatureSpec{
			{
				Code:  m.code,
				Title: "Mock Instant Feature",
				Mode:  core.ModeInstantAction,
			},
		},
	}
}

func (m *mockInstantProvider) DynamicCandidates(string, core.Payload) []core.Candidate { return nil }

func (m *mockInstantProvider) ExecuteInstant(featureCode, _ string, _ core.Payload, _ core.HostContext) bool {
	if featureCode == m.code {
		m.called++
		return true
	}
	return false
}

func (m *mockInstantProvider) OpenSession(core.SessionContext) core.ToolSession { return nil }

func TestToolShortcutDescription_NoRecursionAndFullStartupHotkeys(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("MYL4UNCHER_DATA_DIR", tmpDir)

	// Simulate an upgraded config containing legacy and custom tool shortcuts
	// that triggered infinite self-recursion in v0.6.1.
	cfgJSON := `{
  "config_version": 6,
  "main_shortcut": "Alt+Space",
  "super_panel_shortcut": "Alt+Shift+C",
  "feature_shortcuts": {
    "screenshot.studio": "F1",
    "screenshot.pin_clipboard": "F2",
    "clipboard.history": "Alt+V",
    "notes.scratchpad": "Alt+N",
    "screenrec.studio": "Alt+R",
    "legacy.removed_tool": "Alt+L"
  }
}`
	if err := os.WriteFile(filepath.Join(tmpDir, "config.json"), []byte(cfgJSON), 0o644); err != nil {
		t.Fatalf("write config.json: %v", err)
	}

	launcher := newApplication(false)
	registered := map[string]desktop.GlobalShortcutOptions{}
	launcher.registerShortcutFn = func(accel string, opts desktop.GlobalShortcutOptions, _ func()) error {
		registered[accel] = opts
		return nil
	}
	launcher.unregisterShortcutFn = func(accel string) {
		delete(registered, accel)
	}
	launcher.unregisterAllShortFn = func() {
		clear(registered)
	}

	cfg := launcher.cfgStore.Get()
	if cfg.FeatureShortcuts["screenshot.snip"] != "F1" {
		t.Fatalf("expected legacy screenshot.studio F1 binding migrated to screenshot.snip, got %+v", cfg.FeatureShortcuts)
	}
	if _, stillHasStudio := cfg.FeatureShortcuts["screenshot.studio"]; stillHasStudio {
		t.Fatalf("expected legacy screenshot.studio F1 binding removed after migration, got %+v", cfg.FeatureShortcuts)
	}

	// Verify toolShortcutDescription for every built-in feature and arbitrary unknown feature codes.
	codes := []string{
		"screenshot.snip",
		"screenshot.pin_clipboard",
		"screenshot.studio",
		"screenrec.studio",
		"clipboard.history",
		"notes.scratchpad",
		"crypto.workbench",
		"keepass.vault",
		"fileshare.http",
		"nettopo.local",
		"legacy.removed_tool",
	}
	for _, code := range codes {
		desc := launcher.toolShortcutDescription(code)
		if strings.TrimSpace(desc) == "" {
			t.Fatalf("empty shortcut description for %q", code)
		}
	}
	if got := launcher.toolShortcutDescription("screenshot.snip"); got != "Screen Snip & Annotate (F1)" {
		t.Fatalf("unexpected snip description: %q", got)
	}
	if got := launcher.toolShortcutDescription("screenshot.pin_clipboard"); got != "Pin Screenshot or Clipboard to Screen (F2)" {
		t.Fatalf("unexpected pin description: %q", got)
	}
	if got := launcher.toolShortcutDescription("legacy.removed_tool"); got != "Open myL4uncher tool: legacy.removed_tool" {
		t.Fatalf("unexpected fallback description: %q", got)
	}

	// Exercise registerInitialHotkeys, pauseHotkeys, rebindToolHotkey, and recoverAfterSystemResume end-to-end.
	launcher.registerInitialHotkeys(cfg)
	for _, expectedAccel := range []string{"Alt+Space", "Alt+Shift+C", "F1", "F2", "Alt+V", "Alt+N", "Alt+R", "Alt+L"} {
		opts, ok := registered[expectedAccel]
		if !ok {
			t.Fatalf("expected accelerator %q registered, got %+v", expectedAccel, registered)
		}
		if strings.TrimSpace(opts.ID) == "" || strings.TrimSpace(opts.Description) == "" {
			t.Fatalf("expected non-empty ID and Description for %q, got %+v", expectedAccel, opts)
		}
	}

	launcher.pauseHotkeys(true)
	if len(registered) != 0 {
		t.Fatalf("expected all shortcuts unregistered when paused on X11, got %d", len(registered))
	}
	launcher.pauseHotkeys(false)
	if len(registered) != 8 {
		t.Fatalf("expected all 8 shortcuts restored on resume, got %d", len(registered))
	}

	if err := launcher.rebindToolHotkey("clipboard.history", "Alt+Shift+V"); err != nil {
		t.Fatalf("rebindToolHotkey failed: %v", err)
	}
	if _, ok := registered["Alt+Shift+V"]; !ok {
		t.Fatalf("expected rebound Alt+Shift+V registered")
	}

	launcher.recoverAfterSystemResume("test-resume")
	if _, ok := registered["Alt+Shift+V"]; !ok {
		t.Fatalf("expected Alt+Shift+V preserved after system resume recovery")
	}

	// Verify HandleCommandArgs processes second-instance args starting at index 0 (as forwarded by OnSecondInstance).
	mp := &mockInstantProvider{code: "mock.instant"}
	launcher.registry.Register(mp)
	// Bypass clipboard read by pretending snipHost is active for non-snip or registering screenshot.snip-style call:
	launcher.clipReading.Store(true)
	defer launcher.clipReading.Store(false)
	launcher.HandleCommandArgs([]string{"--feature", "mock.instant"})
	if mp.called != 1 {
		t.Fatalf("expected HandleCommandArgs([--feature, mock.instant]) to execute instant action once, got %d", mp.called)
	}
	launcher.HandleCommandArgs([]string{"myl4uncher", "--feature", "mock.instant"})
	if mp.called != 2 {
		t.Fatalf("expected HandleCommandArgs with argv[0] prefix to also execute instant action, got %d", mp.called)
	}
}

func TestComputeLinuxRendererEnvSync_DisablesVulkanProbeOnCairoAndVirtioFallback(t *testing.T) {
	cases := []struct {
		name   string
		goos   string
		env    map[string]string
		wantOK bool
		want   string
	}{
		{
			name:   "linux cairo fallback from PrepareLinuxRuntime",
			goos:   "linux",
			env:    map[string]string{"GSK_RENDERER": "cairo", "GDK_DISABLE": "gl,vulkan"},
			wantOK: true,
			want:   "0",
		},
		{
			name:   "linux GTK 4.14 GDK_DEBUG vulkan-disable",
			goos:   "linux",
			env:    map[string]string{"GDK_DEBUG": "gl-disable,vulkan-disable"},
			wantOK: true,
			want:   "0",
		},
		{
			name:   "explicit user MYGO_GPU=1 respected",
			goos:   "linux",
			env:    map[string]string{"GSK_RENDERER": "cairo", "MYGO_GPU": "1"},
			wantOK: false,
		},
		{
			name:   "hardware vulkan active",
			goos:   "linux",
			env:    map[string]string{"GSK_RENDERER": "vulkan", "GDK_DISABLE": "gl"},
			wantOK: false,
		},
		{
			name:   "non-linux untouched",
			goos:   "darwin",
			env:    map[string]string{"GSK_RENDERER": "cairo"},
			wantOK: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := computeLinuxRendererEnvSync(tc.goos, func(k string) string {
				return tc.env[k]
			})
			val, ok := got["MYGO_GPU"]
			if ok != tc.wantOK || val != tc.want {
				t.Fatalf("computeLinuxRendererEnvSync = (%q, %v), want (%q, %v)", val, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestPinWindowHost_DismissMarksPinHidden(t *testing.T) {
	pm := screencap.NewPinManager()
	it := pm.AddColorCardPin(color.NRGBA{R: 240, G: 110, B: 60, A: 255})
	if !pm.Get(it.ID).Visible {
		t.Fatal("expected newly created pin to start visible")
	}
	host := newPinWindowHost(pm)
	host.dismissPin(it.ID)
	if pm.Get(it.ID).Visible {
		t.Fatal("expected dismissPin to mark PinItem.Visible=false in PinManager")
	}
}

func TestSnipHotkeyFallbackWhenF1Occupied(t *testing.T) {
	t.Setenv("MYL4UNCHER_DATA_DIR", t.TempDir())
	launcher := newApplication(false)
	launcher.waylandSession = false
	launcher.registerShortcutFn = func(accel string, _ desktop.GlobalShortcutOptions, _ func()) error {
		if accel == "F1" {
			return os.ErrPermission
		}
		return nil
	}
	launcher.unregisterShortcutFn = func(string) {}
	launcher.unregisterAllShortFn = func() {}

	cfg := launcher.cfgStore.Get()
	launcher.registerInitialHotkeys(cfg)

	if got := launcher.activeToolKeys["screenshot.snip"]; got != "Alt+F1" {
		t.Fatalf("expected fallback screenshot.snip hotkey Alt+F1 when F1 is occupied, got %q", got)
	}
	if launcher.portalHotkeyNote == "" {
		t.Fatal("expected non-empty hotkey fallback notice when F1 is occupied")
	}
}
