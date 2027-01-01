package app

import (
	"sync"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/nothing/desktop"
)

type screenCorner int

const (
	cornerNone screenCorner = iota
	cornerTopLeft
	cornerTopRight
	cornerBottomLeft
	cornerBottomRight
)

// detectScreenCorner classifies pt against display bounds b with margin thresholdPx.
func detectScreenCorner(pt desktop.Point, b desktop.Rectangle, thresholdPx int) screenCorner {
	if b.Width <= 0 || b.Height <= 0 {
		return cornerNone
	}
	if thresholdPx < 2 {
		thresholdPx = 6
	}
	nearLeft := pt.X >= b.X && pt.X <= b.X+thresholdPx
	nearRight := pt.X <= b.X+b.Width && pt.X >= b.X+b.Width-thresholdPx
	nearTop := pt.Y >= b.Y && pt.Y <= b.Y+thresholdPx
	nearBottom := pt.Y <= b.Y+b.Height && pt.Y >= b.Y+b.Height-thresholdPx

	switch {
	case nearTop && nearLeft:
		return cornerTopLeft
	case nearTop && nearRight:
		return cornerTopRight
	case nearBottom && nearLeft:
		return cornerBottomLeft
	case nearBottom && nearRight:
		return cornerBottomRight
	default:
		return cornerNone
	}
}

func actionForCorner(cfg store.HotCornersConfig, c screenCorner) string {
	switch c {
	case cornerTopLeft:
		return cfg.TopLeft
	case cornerTopRight:
		return cfg.TopRight
	case cornerBottomLeft:
		return cfg.BottomLeft
	case cornerBottomRight:
		return cfg.BottomRight
	default:
		return ""
	}
}

// hotCornerMonitor polls cursor screen coordinates lightly when HotCorners are enabled
// and triggers the configured action after the cursor dwells in an active corner.
type hotCornerMonitor struct {
	cfgStore *store.ConfigStore
	dispatch func(action string)

	mu          sync.Mutex
	stopCh      chan struct{}
	running     bool
	curCorner   screenCorner
	enteredAt   time.Time
	firedCorner screenCorner
}

func newHotCornerMonitor(cfgStore *store.ConfigStore, dispatch func(action string)) *hotCornerMonitor {
	return &hotCornerMonitor{
		cfgStore: cfgStore,
		dispatch: dispatch,
	}
}

func (m *hotCornerMonitor) Start() {
	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return
	}
	m.running = true
	stopCh := make(chan struct{})
	m.stopCh = stopCh
	m.mu.Unlock()

	go func() {
		ticker := time.NewTicker(120 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case now := <-ticker.C:
				m.poll(now)
			}
		}
	}()
}

func (m *hotCornerMonitor) Stop() {
	m.mu.Lock()
	if !m.running {
		m.mu.Unlock()
		return
	}
	m.running = false
	close(m.stopCh)
	m.mu.Unlock()
}

func (m *hotCornerMonitor) poll(now time.Time) {
	if m.cfgStore == nil || m.dispatch == nil {
		return
	}
	hc := m.cfgStore.Snapshot().HotCorners
	if !hc.Enabled || (hc.TopLeft == "" && hc.TopRight == "" && hc.BottomLeft == "" && hc.BottomRight == "") {
		m.curCorner = cornerNone
		m.firedCorner = cornerNone
		return
	}
	pt := desktop.Screen.CursorScreenPoint()
	disp := desktop.Screen.DisplayNearestPoint(pt)
	corner := detectScreenCorner(pt, disp.Bounds, 6)
	m.step(now, corner, hc)
}

func (m *hotCornerMonitor) step(now time.Time, corner screenCorner, hc store.HotCornersConfig) {
	if corner == cornerNone {
		m.curCorner = cornerNone
		m.firedCorner = cornerNone
		return
	}
	action := actionForCorner(hc, corner)
	if action == "" || action == store.TrayActionNone {
		return
	}
	if corner != m.curCorner {
		m.curCorner = corner
		m.enteredAt = now
		m.firedCorner = cornerNone
		return
	}
	if m.firedCorner == corner {
		return
	}
	dwell := time.Duration(max(80, hc.DwellMs)) * time.Millisecond
	if now.Sub(m.enteredAt) >= dwell {
		m.firedCorner = corner
		m.dispatch(action)
	}
}
