package app

import (
	"context"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	"github.com/scriptk1d/nothing/desktop"
)

const (
	linuxAppDesktopSlug = "io.github.scriptk1d.myl4uncher"
	mainShortcutID      = "toggle-main-panel"
	superShortcutID     = "toggle-super-panel"
)

var (
	defaultMainShortcuts  = []string{"Alt+Space", "Alt+Shift+Space", "CmdOrCtrl+Alt+Shift+Space"}
	defaultSuperShortcuts = []string{"Alt+Shift+C", "Ctrl+Space", "CmdOrCtrl+Shift+Space"}
)

func (a *Application) regShortcut(accel string, opts desktop.GlobalShortcutOptions, fn func()) error {
	if a != nil && a.registerShortcutFn != nil {
		return a.registerShortcutFn(accel, opts, fn)
	}
	return desktop.GlobalShortcut.RegisterWith(accel, opts, fn)
}

func (a *Application) unregShortcut(accel string) {
	if a != nil && a.unregisterShortcutFn != nil {
		a.unregisterShortcutFn(accel)
		return
	}
	desktop.GlobalShortcut.Unregister(accel)
}

func (a *Application) unregAllShortcuts() {
	if a != nil && a.unregisterAllShortFn != nil {
		a.unregisterAllShortFn()
		return
	}
	desktop.GlobalShortcut.UnregisterAll()
}

func toolShortcutID(featureCode string) string {
	return "tool-" + strings.ReplaceAll(featureCode, ".", "-")
}

func shouldProbeFallbackShortcuts(waylandSession bool) bool {
	return !waylandSession
}

func formatUnboundMainShortcutNote(requested string) string {
	return i18n.T(
		"提示："+requested+" 当前已被系统默认搜索或其他程序占用。可在系统设置 → 快捷键中为 myL4uncher 指定快捷键，或在下方直接点击录制新热键（如 Alt+Shift+Space）。",
		"Note: "+requested+" is currently used by a system shortcut or another app. Assign a shortcut for myL4uncher in System Settings -> Shortcuts, or click below to record a new shortcut (such as Alt+Shift+Space).",
	)
}

func (a *Application) shouldIgnoreShortcut(scope string) bool {
	if a == nil || a.cfgStore == nil {
		return false
	}
	snap := a.cfgStore.Snapshot()
	if len(snap.ShortcutIgnoreApps) == 0 {
		return false
	}
	var patterns []string
	if global := snap.ShortcutIgnoreApps["*"]; len(global) > 0 {
		patterns = append(patterns, global...)
	}
	if scoped := snap.ShortcutIgnoreApps[scope]; len(scoped) > 0 {
		patterns = append(patterns, scoped...)
	}
	if len(patterns) == 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	var info screencap.ActiveAppInfo
	var err error
	if a.activeAppFn != nil {
		info, err = a.activeAppFn(ctx)
	} else {
		info, err = screencap.ActiveApplication(ctx)
	}
	if err != nil {
		return false
	}
	return screencap.MatchesIgnoreList(info, patterns)
}

func (a *Application) onMainHotkeyPressed() {
	if a.hkPausedAtomic.Load() || a.shouldIgnoreShortcut("main") {
		return
	}
	a.ToggleMain()
}

func (a *Application) onSuperHotkeyPressed() {
	if a.hkPausedAtomic.Load() || a.shouldIgnoreShortcut("super") {
		return
	}
	a.ToggleSuperPanel()
}

func formatToolShortcutDescription(featureCode, featureTitle string) string {
	switch featureCode {
	case "screenshot.snip":
		return "Screen Snip & Annotate (F1)"
	case "screenshot.pin_clipboard":
		return "Pin Screenshot or Clipboard to Screen (F2)"
	default:
		if title := strings.TrimSpace(featureTitle); title != "" {
			return "Open myL4uncher tool: " + title
		}
		return "Open myL4uncher tool: " + featureCode
	}
}

func (a *Application) toolShortcutDescription(featureCode string) string {
	var title string
	if a != nil && a.registry != nil {
		if feat, _, _, ok := a.registry.LookupFeature(featureCode); ok {
			title = feat.Title
		}
	}
	return formatToolShortcutDescription(featureCode, title)
}

func (a *Application) onToolHotkeyPressed(featureCode string) {
	if a.hkPausedAtomic.Load() || a.shouldIgnoreShortcut(featureCode) {
		return
	}
	if featureCode == "screenshot.snip" ||
		featureCode == "screenshot.repeat_last" ||
		featureCode == "screenshot.snip_delay" ||
		featureCode == "screenshot.active_window" ||
		featureCode == "screenshot.super_snip" ||
		featureCode == "screenshot.whiteboard" ||
		featureCode == "screenshot.transparent_whiteboard" ||
		featureCode == "screenshot.toggle_pins" {
		a.ShowMainWithFeature(featureCode, core.Payload{})
		return
	}
	if featureCode == "screenshot.pin_clipboard" && a.snipHost != nil && a.snipHost.IsActive() {
		a.ShowMainWithFeature(featureCode, core.Payload{})
		return
	}
	a.ShowMainWithFeature(featureCode, a.readLiveClipboardPayload())
}

func (a *Application) mainShortcutOpts(requested string) desktop.GlobalShortcutOptions {
	return desktop.GlobalShortcutOptions{
		ID:          mainShortcutID,
		Description: "Summon or hide myL4uncher search bar",
		OnKeys: func(bound string) {
			var note string
			var finalKey string
			a.hkMu.Lock()
			if bound != "" {
				a.activeMainKey = bound
				finalKey = bound
				a.portalHotkeyNote = ""
			} else {
				note = formatUnboundMainShortcutNote(requested)
				a.portalHotkeyNote = note
			}
			a.hkMu.Unlock()

			a.broadcastUIUpdate(func() {
				if a.portalNoteSig != nil {
					a.portalNoteSig.Set(note)
				}
				if finalKey != "" && a.panelCtrl != nil {
					a.panelCtrl.ShortcutHint.Set(finalKey)
				}
				a.refreshTrayMenu()
			})
		},
	}
}

func (a *Application) superShortcutOpts() desktop.GlobalShortcutOptions {
	return desktop.GlobalShortcutOptions{
		ID:          superShortcutID,
		Description: "Summon or hide myL4uncher Super Panel",
		OnKeys: func(bound string) {
			if bound == "" {
				return
			}
			a.hkMu.Lock()
			a.activeSuperKey = bound
			a.hkMu.Unlock()
			a.broadcastUIUpdate(func() {
				if a.superCtrl != nil {
					a.superCtrl.ShortcutHint.Set(bound)
				}
				a.refreshTrayMenu()
			})
		},
	}
}

func buildShortcutCandidates(configured string, defaults []string, allowFallbacks bool) []string {
	var out []string
	if configured != "" {
		out = append(out, configured)
	}
	if allowFallbacks || len(out) == 0 {
		for _, d := range defaults {
			if !slices.Contains(out, d) {
				out = append(out, d)
			}
			if !allowFallbacks && len(out) > 0 {
				break
			}
		}
	}
	return out
}

func (a *Application) registerInitialHotkeys(cfg store.Config) {
	a.hkMu.Lock()
	defer a.hkMu.Unlock()

	allowFallbacks := shouldProbeFallbackShortcuts(a.waylandSession)

	mainCands := buildShortcutCandidates(strings.TrimSpace(cfg.MainShortcut), defaultMainShortcuts, allowFallbacks)
	var mainBound string
	for idx, acc := range mainCands {
		if err := a.regShortcut(acc, a.mainShortcutOpts(acc), a.onMainHotkeyPressed); err == nil {
			mainBound = acc
			if idx > 0 && !a.waylandSession {
				first := mainCands[0]
				note := i18n.T(
					"提示："+first+" 已被系统占用，当前已自动绑定备用热键 "+acc+"。",
					"Note: "+first+" is unavailable; bound fallback "+acc+" instead.",
				)
				a.portalHotkeyNote = note
				if a.portalNoteSig != nil {
					a.portalNoteSig.Set(note)
				}
			}
			break
		}
	}
	if mainBound != "" {
		a.activeMainKey = mainBound
		if a.panelCtrl != nil {
			a.panelCtrl.ShortcutHint.Set(mainBound)
		}
	} else if len(mainCands) > 0 {
		note := formatUnboundMainShortcutNote(mainCands[0])
		a.portalHotkeyNote = note
		if a.portalNoteSig != nil {
			a.portalNoteSig.Set(note)
		}
	}

	superCands := buildShortcutCandidates(strings.TrimSpace(cfg.SuperPanelShortcut), defaultSuperShortcuts, allowFallbacks)
	for _, acc := range superCands {
		if acc == a.activeMainKey {
			continue
		}
		if err := a.regShortcut(acc, a.superShortcutOpts(), a.onSuperHotkeyPressed); err == nil {
			a.activeSuperKey = acc
			if a.superCtrl != nil {
				a.superCtrl.ShortcutHint.Set(acc)
			}
			break
		}
	}

	defaultSnipFallbacks := []string{"F1", "Alt+F1", "Ctrl+Alt+A", "Ctrl+Shift+A"}
	// Register screenshot.snip first so it gets priority and falls back cleanly on Windows/X11/macOS
	// if another app has already claimed F1.
	orderedCodes := make([]string, 0, len(cfg.FeatureShortcuts))
	if _, hasSnip := cfg.FeatureShortcuts["screenshot.snip"]; hasSnip {
		orderedCodes = append(orderedCodes, "screenshot.snip")
	}
	for code := range cfg.FeatureShortcuts {
		if code != "screenshot.snip" {
			orderedCodes = append(orderedCodes, code)
		}
	}

	for _, code := range orderedCodes {
		acc := strings.TrimSpace(cfg.FeatureShortcuts[code])
		if acc == "" || acc == a.activeMainKey || acc == a.activeSuperKey {
			continue
		}
		cCopy := code
		opts := desktop.GlobalShortcutOptions{
			ID:          toolShortcutID(cCopy),
			Description: a.toolShortcutDescription(cCopy),
		}
		cands := []string{acc}
		if cCopy == "screenshot.snip" && allowFallbacks {
			cands = buildShortcutCandidates(acc, defaultSnipFallbacks, true)
		}
		var bound string
		var firstErr error
		for idx, cand := range cands {
			if cand == "" || cand == a.activeMainKey || cand == a.activeSuperKey {
				continue
			}
			if err := a.regShortcut(cand, opts, func() {
				a.onToolHotkeyPressed(cCopy)
			}); err == nil {
				bound = cand
				if idx > 0 && cCopy == "screenshot.snip" && !a.waylandSession {
					note := i18n.T(
						"提示：截图热键 "+acc+" 已被其他程序占用，已自动改用备用热键 "+cand+"（可在快捷键设置中修改）。",
						"Note: Screenshot hotkey "+acc+" is occupied by another app; bound fallback "+cand+" instead.",
					)
					log.Printf("myL4uncher: screenshot hotkey %s unavailable (%v); using fallback %s", acc, firstErr, cand)
					if a.portalHotkeyNote == "" {
						a.portalHotkeyNote = note
						if a.portalNoteSig != nil {
							a.portalNoteSig.Set(note)
						}
					}
				}
				break
			} else if firstErr == nil {
				firstErr = err
			}
		}
		if bound != "" {
			a.activeToolKeys[cCopy] = bound
		} else if firstErr != nil {
			log.Printf("myL4uncher: failed to register tool shortcut %s (%s): %v", cCopy, acc, firstErr)
			if cCopy == "screenshot.snip" && !a.waylandSession && a.portalHotkeyNote == "" {
				note := i18n.T(
					"提示：截图热键 "+acc+" 注册失败（可能被其他程序占用），请在「快捷键」设置中更换组合键。",
					"Note: Failed to register screenshot hotkey "+acc+" (possibly occupied by another app). Rebind it in Global Shortcuts.",
				)
				a.portalHotkeyNote = note
				if a.portalNoteSig != nil {
					a.portalNoteSig.Set(note)
				}
			}
		}
	}
}

func (a *Application) pauseHotkeys(paused bool) {
	a.hkMu.Lock()
	defer a.hkMu.Unlock()
	if a.hotkeysPaused == paused {
		return
	}
	a.hotkeysPaused = paused
	a.hkPausedAtomic.Store(paused)
	if a.waylandSession {
		// Keep the Wayland desktop shortcut session alive across ShortcutRecorder focus
		// transitions so portal registrations are never torn down or re-prompted.
		return
	}
	if paused {
		if a.activeMainKey != "" {
			a.unregShortcut(a.activeMainKey)
		}
		if a.activeSuperKey != "" {
			a.unregShortcut(a.activeSuperKey)
		}
		for _, acc := range a.activeToolKeys {
			if acc != "" {
				a.unregShortcut(acc)
			}
		}
		return
	}
	if a.activeMainKey != "" {
		_ = a.regShortcut(a.activeMainKey, a.mainShortcutOpts(a.activeMainKey), a.onMainHotkeyPressed)
	}
	if a.activeSuperKey != "" {
		_ = a.regShortcut(a.activeSuperKey, a.superShortcutOpts(), a.onSuperHotkeyPressed)
	}
	for code, acc := range a.activeToolKeys {
		cCopy := code
		if acc != "" {
			opts := desktop.GlobalShortcutOptions{
				ID:          toolShortcutID(cCopy),
				Description: a.toolShortcutDescription(cCopy),
			}
			_ = a.regShortcut(acc, opts, func() {
				a.onToolHotkeyPressed(cCopy)
			})
		}
	}
}

func (a *Application) rebindMainHotkey(accel string) error {
	accel = strings.TrimSpace(accel)
	a.hkMu.Lock()
	prev := a.activeMainKey
	if accel != "" && accel == prev && a.portalHotkeyNote == "" {
		a.hkMu.Unlock()
		return nil
	}
	live := !a.hotkeysPaused || a.waylandSession
	if prev != "" && live {
		a.unregShortcut(prev)
	}
	if a.waylandSession {
		desktop.ResetLinuxPortalShortcut(linuxAppDesktopSlug, mainShortcutID)
	}
	a.portalHotkeyNote = ""
	if accel == "" {
		a.activeMainKey = ""
		a.hkMu.Unlock()
		if a.portalNoteSig != nil {
			a.portalNoteSig.Set("")
		}
		if a.panelCtrl != nil {
			a.panelCtrl.ShortcutHint.Set("")
		}
		a.refreshTrayMenu()
		return nil
	}
	if live {
		if err := a.regShortcut(accel, a.mainShortcutOpts(accel), a.onMainHotkeyPressed); err != nil {
			if prev != "" {
				if rbErr := a.regShortcut(prev, a.mainShortcutOpts(prev), a.onMainHotkeyPressed); rbErr != nil {
					a.activeMainKey = ""
				}
			}
			a.hkMu.Unlock()
			return err
		}
	}
	a.activeMainKey = accel
	a.hkMu.Unlock()
	if a.portalNoteSig != nil {
		a.portalNoteSig.Set("")
	}
	if a.panelCtrl != nil {
		a.panelCtrl.ShortcutHint.Set(accel)
	}
	a.refreshTrayMenu()
	return nil
}

func (a *Application) rebindSuperHotkey(accel string) error {
	accel = strings.TrimSpace(accel)
	a.hkMu.Lock()
	prev := a.activeSuperKey
	if accel != "" && accel == prev {
		a.hkMu.Unlock()
		return nil
	}
	live := !a.hotkeysPaused || a.waylandSession
	if prev != "" && live {
		a.unregShortcut(prev)
	}
	if a.waylandSession {
		desktop.ResetLinuxPortalShortcut(linuxAppDesktopSlug, superShortcutID)
	}
	if accel == "" {
		a.activeSuperKey = ""
		a.hkMu.Unlock()
		if a.superCtrl != nil {
			a.superCtrl.ShortcutHint.Set("")
		}
		a.refreshTrayMenu()
		return nil
	}
	if live {
		if err := a.regShortcut(accel, a.superShortcutOpts(), a.onSuperHotkeyPressed); err != nil {
			if prev != "" {
				if rbErr := a.regShortcut(prev, a.superShortcutOpts(), a.onSuperHotkeyPressed); rbErr != nil {
					a.activeSuperKey = ""
				}
			}
			a.hkMu.Unlock()
			return err
		}
	}
	a.activeSuperKey = accel
	a.hkMu.Unlock()
	if a.superCtrl != nil {
		a.superCtrl.ShortcutHint.Set(accel)
	}
	a.refreshTrayMenu()
	return nil
}

func (a *Application) rebindToolHotkey(featureCode, accel string) error {
	accel = strings.TrimSpace(accel)
	a.hkMu.Lock()
	defer a.hkMu.Unlock()
	old := a.activeToolKeys[featureCode]
	if accel != "" && accel == old {
		return nil
	}
	live := !a.hotkeysPaused || a.waylandSession
	if old != "" && live {
		a.unregShortcut(old)
	}
	scID := toolShortcutID(featureCode)
	if a.waylandSession {
		desktop.ResetLinuxPortalShortcut(linuxAppDesktopSlug, scID)
	}
	if accel == "" {
		delete(a.activeToolKeys, featureCode)
		return nil
	}
	opts := desktop.GlobalShortcutOptions{
		ID:          scID,
		Description: a.toolShortcutDescription(featureCode),
	}
	if live {
		if err := a.regShortcut(accel, opts, func() {
			a.onToolHotkeyPressed(featureCode)
		}); err != nil {
			if old != "" {
				if rbErr := a.regShortcut(old, opts, func() {
					a.onToolHotkeyPressed(featureCode)
				}); rbErr != nil {
					delete(a.activeToolKeys, featureCode)
				}
			}
			return err
		}
	}
	a.activeToolKeys[featureCode] = accel
	return nil
}

// detectSuspendWallJump reports whether wall-clock time jumped significantly ahead of
// monotonic elapsed time, indicating a system suspend/hibernate wake.
func detectSuspendWallJump(wallDelta, monoDelta time.Duration) bool {
	return wallDelta-monoDelta > 15*time.Second
}

func (a *Application) startSleepWakeWatchdog() {
	go func() {
		prev := time.Now()
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for now := range ticker.C {
			wallDelta := now.Round(0).Sub(prev.Round(0))
			monoDelta := now.Sub(prev)
			prev = now
			if detectSuspendWallJump(wallDelta, monoDelta) {
				a.schedulePostResumeRecovery("clock-jump")
			}
		}
	}()
}

func (a *Application) schedulePostResumeRecovery(reason string) {
	seq := a.resumeSeq.Add(1)
	time.AfterFunc(1500*time.Millisecond, func() {
		if a.resumeSeq.Load() != seq {
			return
		}
		a.recoverAfterSystemResume(reason)
	})
}

func (a *Application) recoverAfterSystemResume(reason string) {
	if a.hkPausedAtomic.Load() {
		return
	}
	nowNS := time.Now().UnixNano()
	prevNS := a.lastResumeAtNS.Load()
	if prevNS > 0 && time.Duration(nowNS-prevNS) < 4*time.Second {
		return
	}
	if !a.lastResumeAtNS.CompareAndSwap(prevNS, nowNS) {
		return
	}

	a.hkMu.Lock()
	if a.hotkeysPaused {
		a.hkMu.Unlock()
		return
	}
	mainKey := a.activeMainKey
	superKey := a.activeSuperKey
	toolKeys := make(map[string]string, len(a.activeToolKeys))
	for code, acc := range a.activeToolKeys {
		if acc != "" {
			toolKeys[code] = acc
		}
	}
	a.hkMu.Unlock()

	if mainKey == "" && superKey == "" && len(toolKeys) == 0 {
		return
	}

	log.Printf("myL4uncher refreshing global shortcuts after %s", reason)
	a.unregAllShortcuts()

	if mainKey != "" {
		_ = a.regShortcut(mainKey, a.mainShortcutOpts(mainKey), a.onMainHotkeyPressed)
	}
	if superKey != "" {
		_ = a.regShortcut(superKey, a.superShortcutOpts(), a.onSuperHotkeyPressed)
	}
	for code, acc := range toolKeys {
		cCopy := code
		opts := desktop.GlobalShortcutOptions{
			ID:          toolShortcutID(cCopy),
			Description: a.toolShortcutDescription(cCopy),
		}
		_ = a.regShortcut(acc, opts, func() {
			a.onToolHotkeyPressed(cCopy)
		})
	}
	if a.panelPres != nil {
		a.panelPres.SyncRule(a.anchorX, a.anchorY, true)
	}
}
