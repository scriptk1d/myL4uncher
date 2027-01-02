package app

import (
	"math"
	"strings"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/store"
	launcherui "github.com/scriptk1d/myL4uncher/internal/ui"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/nothing/desktop"
)

const (
	mainPanelWindowTitle  = "myL4uncher"
	superPanelWindowTitle = "myL4uncher Super Panel"
)

// NormalizePositionMode normalizes stored position mode strings to one of the four canonical modes.
func NormalizePositionMode(mode string) string {
	switch mode {
	case store.PositionTopCenter, store.PositionCenter, store.PositionCursor, store.PositionCustom:
		return mode
	default:
		return store.PositionTopCenter
	}
}

// ComputePanelPosition computes deterministic top-left screen coordinates (x, y) for the
// Main Floating Panel given user config, target display work area, live cursor coordinates,
// and panel dimensions. Using compactH as the vertical header reference ensures the input
// bar never shifts vertically across queries or expanded/collapsed states.
func ComputePanelPosition(
	cfg store.Config,
	area desktop.Rectangle,
	cursor desktop.Point,
	visW, visH, compactH int,
	forSettingsPreview bool,
) (x, y int) {
	if compactH <= 0 {
		compactH = visH
	}
	mode := NormalizePositionMode(cfg.PanelPositionMode)
	pct := cfg.PanelOffsetYPct
	if pct <= 0 {
		pct = 22
	}
	pct = max(1, min(75, pct))

	switch mode {
	case store.PositionCustom:
		if cfg.HasCustomPanelPos || cfg.PanelCustomX != 0 || cfg.PanelCustomY != 0 {
			x = cfg.PanelCustomX
			y = cfg.PanelCustomY
		} else {
			x = area.X + (area.Width-visW)/2
			y = area.Y + (max(0, area.Height-compactH)*pct)/100
		}
	case store.PositionCenter:
		anchorH := min(area.Height, max(compactH, compactH*5))
		x = area.X + (area.Width-visW)/2
		y = area.Y + (area.Height-anchorH)/2
	case store.PositionCursor:
		x = cursor.X - visW/2
		if forSettingsPreview {
			// Offset preview slightly below the cursor so clicking the "Near Cursor"
			// option in Settings never covers the Settings control under the pointer.
			y = cursor.Y + max(20, compactH/2)
		} else {
			y = cursor.Y - compactH/2
		}
	default: // PositionTopCenter
		x = area.X + (area.Width-visW)/2
		y = area.Y + (max(0, area.Height-compactH)*pct)/100
	}

	if area.Width > 0 && area.Height > 0 {
		maxX := max(area.X, area.X+area.Width-min(visW, area.Width))
		// Clamp Y so the top search input bar always stays completely inside the work area.
		maxY := max(area.Y, area.Y+area.Height-min(compactH, area.Height))
		x = max(area.X, min(x, maxX))
		y = max(area.Y, min(y, maxY))
	}
	return x, y
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func (a *Application) scaleDIP(logical int) int {
	z := float64(uikit.ZoomCtrl.Percent.Peek()) / 100.0
	if z <= 0 {
		z = 1.0
	}
	return int(math.Ceil(float64(logical) * z))
}

func (a *Application) resolveCursorPoint(forceFresh bool) desktop.Point {
	pt := desktop.Screen.CursorScreenPoint()
	if a.waylandSession && pt.X == 0 && pt.Y == 0 {
		if forceFresh {
			if wx, wy, ok := desktop.QueryWaylandCursorPosFresh(); ok {
				return desktop.Point{X: wx, Y: wy}
			}
		} else if wx, wy, ok := desktop.QueryWaylandCursorPos(); ok {
			return desktop.Point{X: wx, Y: wy}
		}
	}
	return pt
}

func (a *Application) targetWorkArea(cfg store.Config, forSettingsPreview bool) (area desktop.Rectangle, cursor desktop.Point) {
	mode := NormalizePositionMode(cfg.PanelPositionMode)
	displays := desktop.Screen.Displays()

	if mode == store.PositionCustom && (cfg.HasCustomPanelPos || cfg.PanelCustomX != 0 || cfg.PanelCustomY != 0) {
		pt := desktop.Point{X: cfg.PanelCustomX, Y: cfg.PanelCustomY}
		d := desktop.Screen.DisplayNearestPoint(pt)
		return d.WorkArea, pt
	}

	if mode == store.PositionCursor {
		cursor = a.resolveCursorPoint(true)
		d := desktop.Screen.DisplayNearestPoint(cursor)
		return d.WorkArea, cursor
	}

	// Single-display fast path: avoid synchronous Wayland compositor cursor queries
	// during rapid Settings slider drags or top-center/center summons.
	if len(displays) == 1 {
		area = displays[0].WorkArea
		cursor = desktop.Point{X: area.X + area.Width/2, Y: area.Y + area.Height/2}
		return area, cursor
	}

	if forSettingsPreview && a.settingsWin != nil && !a.settingsWin.IsDestroyed() && a.settingsWin.IsVisible() {
		sb := a.settingsWin.Bounds()
		d := desktop.Screen.DisplayMatching(sb)
		if d.WorkArea.Width > 0 {
			return d.WorkArea, desktop.Point{X: sb.X + sb.Width/2, Y: sb.Y + sb.Height/2}
		}
	}

	cursor = a.resolveCursorPoint(false)
	d := desktop.Screen.DisplayNearestPoint(cursor)
	return d.WorkArea, cursor
}

func (a *Application) clampSizeToArea(area desktop.Rectangle, w, h int) (int, int) {
	if area.Width > 32 && w > area.Width-24 {
		w = area.Width - 24
	}
	if area.Height > 32 && h > area.Height-32 {
		h = area.Height - 32
	}
	return w, h
}

func (a *Application) clampToWorkArea(w, h int) (int, int) {
	displays := desktop.Screen.Displays()
	if len(displays) == 1 {
		return a.clampSizeToArea(displays[0].WorkArea, w, h)
	}
	cursor := a.resolveCursorPoint(false)
	area := desktop.Screen.DisplayNearestPoint(cursor).WorkArea
	return a.clampSizeToArea(area, w, h)
}

func (a *Application) scaledPanelSize(logicalH int) (int, int) {
	if logicalH <= 0 {
		logicalH = launcherui.PanelCompactHeight
	}
	return a.clampToWorkArea(a.scaleDIP(launcherui.PanelWidth), a.scaleDIP(logicalH))
}

func (a *Application) scaledSuperPanelSize() (int, int) {
	return a.clampToWorkArea(a.scaleDIP(launcherui.SuperPanelWidth), a.scaleDIP(launcherui.SuperPanelHeight))
}

func (a *Application) computeTargetBounds(logicalH int, forSettingsPreview bool) (x, y, visW, visH int) {
	cfg := a.cfgStore.Get()
	area, cursor := a.targetWorkArea(cfg, forSettingsPreview)
	effLogicalH := max(launcherui.PanelCompactHeight, logicalH)
	visW, visH = a.clampSizeToArea(area, a.scaleDIP(launcherui.PanelWidth), a.scaleDIP(effLogicalH))
	_, compactH := a.clampSizeToArea(area, a.scaleDIP(launcherui.PanelWidth), a.scaleDIP(launcherui.PanelCompactHeight))
	x, y = ComputePanelPosition(cfg, area, cursor, visW, visH, compactH, forSettingsPreview)
	return x, y, visW, visH
}

func (a *Application) cancelGripDrag() {
	a.gripDragSeq.Add(1)
	a.gripDragUntilNS.Store(0)
}

func (a *Application) onGripDragStart() {
	now := time.Now()
	seq := a.gripDragSeq.Add(1)
	a.gripOriginX.Store(int64(a.anchorX))
	a.gripOriginY.Store(int64(a.anchorY))
	a.gripDragUntilNS.Store(now.Add(2500 * time.Millisecond).UnixNano())
	a.dragBlurGuardNS.Store(now.Add(1400 * time.Millisecond).UnixNano())

	// Fallback single settle readback ONLY for non-KWin Wayland compositors (Hyprland/Sway)
	// where the user explicitly initiated a left-button drag on the lightning bolt grip.
	if a.waylandSession && desktop.NeedsWaylandCompositorMove() {
		go func() {
			time.Sleep(650 * time.Millisecond)
			if a.gripDragSeq.Load() != seq || a.panelWin == nil || a.panelWin.IsDestroyed() {
				return
			}
			wx, wy, ok := desktop.QueryWaylandWindowPos(mainPanelWindowTitle)
			if !ok {
				return
			}
			a.panelWin.Update(func() {
				if a.gripDragSeq.Load() != seq || a.panelWin == nil || a.panelWin.IsDestroyed() || !a.panelWin.IsVisible() {
					return
				}
				origX := int(a.gripOriginX.Load())
				origY := int(a.gripOriginY.Load())
				if absInt(wx-origX) >= 4 || absInt(wy-origY) >= 4 {
					a.commitUserDraggedCoords(wx, wy)
				}
			})
		}()
	}
}

func (a *Application) onNativePanelMoved() {
	if a.panelWin == nil || a.panelWin.IsDestroyed() || !a.panelWin.IsVisible() {
		return
	}
	nowNS := time.Now().UnixNano()
	if nowNS >= a.gripDragUntilNS.Load() {
		// Ignore all programmatic SetPosition/SetBounds and WM configure notifications.
		return
	}
	// Extend active drag window while pointer motion continues.
	now := time.Now()
	a.gripDragUntilNS.Store(now.Add(450 * time.Millisecond).UnixNano())
	a.dragBlurGuardNS.Store(now.Add(700 * time.Millisecond).UnixNano())

	x, y := a.panelWin.Position()
	origX := int(a.gripOriginX.Load())
	origY := int(a.gripOriginY.Load())
	if absInt(x-origX) < 2 && absInt(y-origY) < 2 {
		return
	}
	a.anchorX, a.anchorY = x, y

	seq := a.dragCommitSeq.Add(1)
	time.AfterFunc(140*time.Millisecond, func() {
		if a.dragCommitSeq.Load() != seq || a.panelWin == nil || a.panelWin.IsDestroyed() {
			return
		}
		a.panelWin.Update(func() {
			if a.dragCommitSeq.Load() != seq || a.panelWin == nil || a.panelWin.IsDestroyed() {
				return
			}
			a.commitUserDraggedCoords(x, y)
			if a.panelWin.IsVisible() && !a.isSettingsPreviewHoldActive() {
				a.panelWin.Focus()
				if a.panelCtrl != nil {
					a.panelCtrl.FocusInput()
				}
			}
		})
	})
}

func (a *Application) onWaylandCompositorDragged(x, y int) {
	if a.panelWin == nil || a.panelWin.IsDestroyed() {
		return
	}
	a.gripDragSeq.Add(1)
	a.gripDragUntilNS.Store(0)
	a.dragBlurGuardNS.Store(time.Now().Add(400 * time.Millisecond).UnixNano())
	a.commitUserDraggedCoords(x, y)
	if a.panelWin.IsVisible() && !a.isSettingsPreviewHoldActive() && a.panelCtrl != nil {
		a.panelCtrl.FocusInput()
	}
}

func (a *Application) commitUserDraggedCoords(x, y int) {
	a.anchorX, a.anchorY = x, y
	if a.panelPres != nil {
		a.panelPres.SyncRule(x, y, true)
	}
	cur := a.cfgStore.Get()
	if cur.HasCustomPanelPos && cur.PanelPositionMode == store.PositionCustom && cur.PanelCustomX == x && cur.PanelCustomY == y {
		return
	}
	_ = a.cfgStore.Update(func(c *store.Config) {
		c.PanelPositionMode = store.PositionCustom
		c.PanelCustomX = x
		c.PanelCustomY = y
		c.HasCustomPanelPos = true
	})
	if a.settingsWin != nil && !a.settingsWin.IsDestroyed() && a.settingsCtrl != nil {
		a.settingsWin.Update(func() {
			if a.settingsCtrl != nil {
				a.settingsCtrl.SyncPanelCoords(store.PositionCustom, x, y)
			}
		})
	}
}

func (a *Application) resizeMainPanelHeight(logicalH int) {
	if a.panelWin == nil || a.panelWin.IsDestroyed() || a.panelPres == nil {
		return
	}
	if logicalH <= 0 {
		logicalH = launcherui.PanelCompactHeight
	}
	a.lastPanelLogicalH = logicalH
	visW, visH := a.scaledPanelSize(logicalH)
	if visW == a.lastAppliedVisW && visH == a.lastAppliedVisH {
		return
	}
	a.lastAppliedVisW, a.lastAppliedVisH = visW, visH
	a.panelPres.MoveAndResize(a.anchorX, a.anchorY, visW, visH, true, false)
}

func (a *Application) presentMainPanel(focus, forSettingsPreview bool) {
	if a.panelWin == nil || a.panelWin.IsDestroyed() || a.panelPres == nil {
		return
	}
	a.cancelGripDrag()
	logicalH := max(launcherui.PanelCompactHeight, a.lastPanelLogicalH)
	tx, ty, visW, visH := a.computeTargetBounds(logicalH, forSettingsPreview)
	a.anchorX, a.anchorY = tx, ty
	a.lastAppliedVisW, a.lastAppliedVisH = visW, visH

	if a.fixedPanelCanvas {
		a.panelWin.SetInputRegion([]desktop.Rectangle{{X: 0, Y: 0, Width: visW, Height: visH}})
	}
	if focus {
		a.summonBlurGuardNS.Store(time.Now().Add(260 * time.Millisecond).UnixNano())
	}

	a.panelPres.Present(desktop.PanelPresentOptions{
		X:         tx,
		Y:         ty,
		Width:     visW,
		Height:    visH,
		Focus:     focus,
		KeepAbove: true,
		OnReady: func() {
			if focus && a.panelCtrl != nil {
				a.panelCtrl.FocusInput()
			}
		},
	})
	if focus {
		a.panelWin.Update(func() {
			if a.panelCtrl != nil {
				a.panelCtrl.FocusInput()
			}
		})
	}
}

// ToggleMain hides or summons the Main Floating Panel.
func (a *Application) ToggleMain() {
	if a.panelWin == nil || a.panelWin.IsDestroyed() {
		return
	}
	if a.panelWin.IsVisible() {
		if a.isSettingsPreviewHoldActive() && !a.panelWin.IsFocused() {
			a.setPreviewActive(false)
			a.ShowMain()
			return
		}
		a.lastBlurHideAtNS.Store(0)
		a.hideMainPanel()
		return
	}
	if blurNS := a.lastBlurHideAtNS.Swap(0); blurNS > 0 && time.Since(time.Unix(0, blurNS)) < 90*time.Millisecond {
		return
	}
	a.ShowMain()
}

// ShowMain summons the Main Floating Panel directly at the user's configured position and focuses its input.
func (a *Application) ShowMain() {
	if a.panelWin == nil || a.panelWin.IsDestroyed() {
		return
	}
	a.setPreviewActive(false)
	if a.superWin != nil && !a.superWin.IsDestroyed() && a.superWin.IsVisible() {
		a.hideSuperPanel()
	}

	var recent core.Payload
	autoSec := a.cfgStore.Get().AutoAttachClipboardSec
	if autoSec > 0 {
		if changedNS := a.clipChangedAtNS.Load(); changedNS > 0 && time.Since(time.Unix(0, changedNS)) <= time.Duration(autoSec)*time.Second {
			a.syncPendingClipboard()
		}
		a.clipMu.RLock()
		if !a.lastClipPayload.IsEmpty() && !a.lastClipAt.IsZero() && time.Since(a.lastClipAt) <= time.Duration(autoSec)*time.Second {
			recent = a.lastClipPayload
		}
		a.clipMu.RUnlock()
	}

	if a.panelCtrl != nil {
		a.panelCtrl.PrepareSummon(recent)
	}
	a.presentMainPanel(true, false)
}

// ShowMainWithFeature opens featureCode in a standalone window when ModeWindow, or mounts it inline in the Main Panel.
func (a *Application) ShowMainWithFeature(featureCode string, payload core.Payload) {
	if a.superWin != nil && !a.superWin.IsDestroyed() && a.superWin.IsVisible() {
		a.hideSuperPanel()
	}
	if featureCode == "settings.open" {
		a.OpenSettings()
		return
	}
	if feat, _, prov, ok := a.registry.LookupFeature(featureCode); ok {
		if feat.Mode == core.ModeInstantAction {
			if a.panelWin != nil && !a.panelWin.IsDestroyed() && a.panelWin.IsVisible() {
				a.hideMainPanel()
			}
			skipClip := strings.HasPrefix(featureCode, "screenshot.") &&
				(featureCode != "screenshot.pin_clipboard" || (a.snipHost != nil && a.snipHost.IsActive()))
			if payload.IsEmpty() && !skipClip {
				payload = a.readLiveClipboardPayload()
			}
			prov.ExecuteInstant(featureCode, "", payload, core.HostContext{
				CopyText:     a.safeCopyText,
				Toast:        func(string) {},
				HideLauncher: a.hideMainPanel,
				OpenSettings: a.OpenSettings,
				OpenFeature:  a.ShowMainWithFeature,
				OpenDetached: a.OpenFeatureDetached,
			})
			return
		}
		if feat.Mode == core.ModeWindow {
			a.OpenFeatureDetached(featureCode, payload)
			return
		}
	}
	if a.panelWin == nil || a.panelWin.IsDestroyed() {
		return
	}
	a.setPreviewActive(false)
	if featureCode == "clipboard.history" {
		a.syncPendingClipboard()
	}
	if a.panelCtrl != nil {
		a.panelCtrl.MountFeature(featureCode, payload)
	}
	a.presentMainPanel(true, false)
}

func (a *Application) hideMainPanel() {
	a.cancelGripDrag()
	a.setPreviewActive(false)
	if a.panelWin != nil && !a.panelWin.IsDestroyed() && a.panelCtrl != nil {
		a.panelWin.Update(func() {
			if a.panelCtrl != nil {
				a.panelCtrl.BlurInput()
			}
		})
	}
	if a.panelPres != nil {
		a.panelPres.Hide()
	} else if a.panelWin != nil && !a.panelWin.IsDestroyed() {
		a.panelWin.Hide()
	}
	// Pre-prime the next summon's static coordinates while hidden so non-cursor modes open in 0ns.
	cfg := a.cfgStore.Get()
	if NormalizePositionMode(cfg.PanelPositionMode) != store.PositionCursor {
		tx, ty, _, _ := a.computeTargetBounds(launcherui.PanelCompactHeight, false)
		a.anchorX, a.anchorY = tx, ty
		if a.panelPres != nil {
			a.panelPres.SyncRule(tx, ty, true)
		}
	}
	reclaimMemorySoon(800 * time.Millisecond)
}

func (a *Application) hideSuperPanel() {
	if a.superPres != nil {
		a.superPres.Hide()
		return
	}
	if a.superWin != nil && !a.superWin.IsDestroyed() {
		a.superWin.Hide()
	}
}

func (a *Application) isSettingsPreviewHoldActive() bool {
	return a.previewPanelActive.Load() &&
		a.settingsWin != nil &&
		!a.settingsWin.IsDestroyed() &&
		a.settingsWin.IsVisible()
}

func (a *Application) setPreviewActive(active bool) {
	prev := a.previewPanelActive.Swap(active)
	if prev == active || a.previewActiveSig == nil {
		return
	}
	a.broadcastUIUpdate(func() {
		a.previewActiveSig.Set(active)
	})
}

// applySettingsPositionPreview shows or repositions the Main Floating Panel live on screen
// without stealing keyboard focus away from the Settings window.
func (a *Application) applySettingsPositionPreview(toggleButton bool) {
	if a.panelWin == nil || a.panelWin.IsDestroyed() || a.panelPres == nil {
		return
	}
	a.cancelGripDrag()
	if toggleButton && a.panelWin.IsVisible() && a.previewPanelActive.Load() {
		a.hideMainPanel()
		return
	}
	a.setPreviewActive(true)
	if !a.panelWin.IsVisible() {
		if a.panelCtrl != nil && a.panelCtrl.ActiveSession.Peek() == nil {
			a.panelCtrl.PrepareSummon(core.Payload{})
		}
		a.presentMainPanel(false, true)
		return
	}

	logicalH := max(launcherui.PanelCompactHeight, a.lastPanelLogicalH)
	tx, ty, visW, visH := a.computeTargetBounds(logicalH, true)
	a.anchorX, a.anchorY = tx, ty
	a.lastAppliedVisW, a.lastAppliedVisH = visW, visH
	a.panelPres.MoveAndResize(tx, ty, visW, visH, true, true)
}

func (a *Application) dismissSettingsPreview() {
	if !a.previewPanelActive.Swap(false) {
		return
	}
	if a.previewActiveSig != nil {
		a.broadcastUIUpdate(func() {
			a.previewActiveSig.Set(false)
		})
	}
	if a.panelWin != nil && !a.panelWin.IsDestroyed() && a.panelWin.IsVisible() && !a.panelWin.IsFocused() {
		if a.cfgStore.Get().HideOnBlur && (a.panelCtrl == nil || !a.panelCtrl.Pinned.Peek()) {
			a.hideMainPanel()
		}
	}
}

// ToggleSuperPanel summons or dismisses the cursor-anchored Super Panel.
func (a *Application) ToggleSuperPanel() {
	if a.superWin == nil || a.superWin.IsDestroyed() {
		return
	}
	if a.superWin.IsVisible() {
		a.hideSuperPanel()
		return
	}
	if a.panelWin != nil && !a.panelWin.IsDestroyed() && a.panelWin.IsVisible() && !a.panelCtrl.Pinned.Peek() {
		a.hideMainPanel()
	}

	payload := a.readLiveClipboardPayload()
	if a.superCtrl != nil {
		a.superCtrl.LoadContext(payload)
	}

	spW, spH := a.scaledSuperPanelSize()
	cursor := a.resolveCursorPoint(true)
	area := desktop.Screen.DisplayNearestPoint(cursor).WorkArea
	x := cursor.X + 8
	y := cursor.Y + 8
	if area.Width > 0 && area.Height > 0 {
		x = max(area.X+4, min(x, area.X+max(4, area.Width-spW-4)))
		y = max(area.Y+4, min(y, area.Y+max(4, area.Height-spH-4)))
	}

	a.superBlurGuardNS.Store(time.Now().Add(260 * time.Millisecond).UnixNano())
	if a.superPres != nil {
		a.superPres.Present(desktop.PanelPresentOptions{
			X:         x,
			Y:         y,
			Width:     spW,
			Height:    spH,
			Focus:     true,
			KeepAbove: true,
		})
	} else {
		a.superWin.SetBounds(desktop.Rectangle{X: x, Y: y, Width: spW, Height: spH})
		a.superWin.Show()
		a.superWin.Focus()
	}
}
