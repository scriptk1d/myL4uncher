package screencap

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"sync"
	"time"
)

// PinKind differentiates image pins, text cards, and editable color cards.
type PinKind string

const (
	PinImage     PinKind = "image"
	PinText      PinKind = "text"
	PinColorCard PinKind = "color_card"
)

// PinItem holds all runtime state for one pinned floating window.
type PinItem struct {
	ID            string
	Kind          PinKind
	Title         string
	Group         string
	SourceImage   *image.NRGBA
	ColorCard     color.NRGBA
	TextContent   string
	AlwaysOnTop   bool
	Opacity       float64 // 0.10 .. 1.00
	ZoomPct       int     // 10 .. 500
	RotationSteps int     // 0, 1, 2, 3 (multiples of 90 deg CW)
	FlipH         bool
	FlipV         bool
	Grayscale     bool
	Inverted      bool
	ClickThrough  bool
	ThumbnailMode bool
	ThumbnailW    int // 0 = fixed default 160px; >0 = free-size thumbnail width
	ThumbnailH    int
	AlphaBgMode   AlphaBackgroundMode
	CropRect      image.Rectangle
	ScreenX       int
	ScreenY       int
	HasScreenPos  bool
	LogicalW      int // 0 = use EffectiveImage bounds; >0 = HiDPI logical DIP base width
	LogicalH      int
	Visible       bool
	Selected      bool
	CreatedAt     time.Time
}

// EffectiveImage computes the transformed image for display or export.
func (p *PinItem) EffectiveImage() *image.NRGBA {
	var base *image.NRGBA
	switch p.Kind {
	case PinColorCard:
		base = RenderColorCard(p.ColorCard, 260, 156)
	default:
		if p.SourceImage == nil {
			base = NewWhiteboard(240, 160, color.NRGBA{R: 32, G: 36, B: 48, A: 255})
		} else {
			base = CloneNRGBA(p.SourceImage)
		}
	}
	if !p.CropRect.Empty() {
		base = Crop(base, p.CropRect)
	}
	steps := ((p.RotationSteps % 4) + 4) % 4
	for i := 0; i < steps; i++ {
		base = Rotate90CW(base)
	}
	if p.FlipH {
		base = FlipHorizontal(base)
	}
	if p.FlipV {
		base = FlipVertical(base)
	}
	if p.Grayscale {
		base = ToGrayscale(base)
	}
	if p.Inverted {
		base = InvertColors(base)
	}
	if p.AlphaBgMode != "" && p.AlphaBgMode != AlphaBgTransparent {
		base = CompositeAlphaBackground(base, p.AlphaBgMode)
	}
	if p.ThumbnailMode {
		tw := p.ThumbnailW
		th := p.ThumbnailH
		if tw <= 0 || th <= 0 {
			tw, th = 160, 100
		}
		base = ResizeBilinear(base, tw, th)
	} else if p.ZoomPct > 0 && p.ZoomPct != 100 {
		w := max(24, (base.Bounds().Dx()*p.ZoomPct)/100)
		h := max(24, (base.Bounds().Dy()*p.ZoomPct)/100)
		base = ResizeBilinear(base, w, h)
	}
	return base
}

// PinManager manages floating pin items, groups, Solo mode, and multi-select batch operations.
type PinManager struct {
	mu          sync.RWMutex
	items       []*PinItem
	groups      []string
	activeGroup string
	soloID      string
	preSoloVis  map[string]bool
	nextSeq     int
	listeners   []func()
}

// NewPinManager creates an empty pin manager with the default group.
func NewPinManager() *PinManager {
	return &PinManager{
		groups:      []string{"Default"},
		activeGroup: "Default",
	}
}

// OnChange registers a callback invoked whenever pin items or groups mutate.
func (m *PinManager) OnChange(fn func()) {
	m.mu.Lock()
	m.listeners = append(m.listeners, fn)
	m.mu.Unlock()
}

func (m *PinManager) notify() {
	m.mu.RLock()
	ls := append([]func(){}, m.listeners...)
	m.mu.RUnlock()
	for _, fn := range ls {
		fn()
	}
}

// AddImagePin pins an image into the active group.
func (m *PinManager) AddImagePin(title string, img *image.NRGBA) *PinItem {
	m.mu.Lock()
	m.nextSeq++
	id := fmt.Sprintf("pin-%d", m.nextSeq)
	if strings.TrimSpace(title) == "" {
		title = fmt.Sprintf("Pin #%d", m.nextSeq)
	}
	it := &PinItem{
		ID:          id,
		Kind:        PinImage,
		Title:       title,
		Group:       m.activeGroup,
		SourceImage: CloneNRGBA(img),
		AlwaysOnTop: true,
		Opacity:     1.0,
		ZoomPct:     100,
		AlphaBgMode: AlphaBgCheckerboard,
		Visible:     true,
		CreatedAt:   time.Now(),
	}
	m.items = append([]*PinItem{it}, m.items...)
	m.mu.Unlock()
	m.notify()
	return it
}

// AddColorCardPin creates an editable color card pin.
func (m *PinManager) AddColorCardPin(c color.NRGBA) *PinItem {
	m.mu.Lock()
	m.nextSeq++
	id := fmt.Sprintf("pin-%d", m.nextSeq)
	it := &PinItem{
		ID:          id,
		Kind:        PinColorCard,
		Title:       fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B),
		Group:       m.activeGroup,
		ColorCard:   c,
		AlwaysOnTop: true,
		Opacity:     1.0,
		ZoomPct:     100,
		AlphaBgMode: AlphaBgTransparent,
		Visible:     true,
		CreatedAt:   time.Now(),
	}
	m.items = append([]*PinItem{it}, m.items...)
	m.mu.Unlock()
	m.notify()
	return it
}

// AddTextPin renders text onto a card and pins it.
func (m *PinManager) AddTextPin(text string, dark bool) *PinItem {
	img := RenderTextCard(text, dark)
	it := m.AddImagePin("Text Pin", img)
	m.mu.Lock()
	it.Kind = PinText
	it.TextContent = text
	m.mu.Unlock()
	m.notify()
	return it
}

// Items returns a snapshot slice of all pins, optionally filtered by group (empty = all).
func (m *PinManager) Items(group string) []*PinItem {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*PinItem, 0, len(m.items))
	for _, it := range m.items {
		if group == "" || it.Group == group {
			out = append(out, it)
		}
	}
	return out
}

// Get returns a pin by ID.
func (m *PinManager) Get(id string) *PinItem {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, it := range m.items {
		if it.ID == id {
			return it
		}
	}
	return nil
}

// Update mutates a pin item atomically and notifies listeners.
func (m *PinManager) Update(id string, fn func(*PinItem)) bool {
	m.mu.Lock()
	var found bool
	for _, it := range m.items {
		if it.ID == id {
			fn(it)
			if it.Opacity < 0.10 {
				it.Opacity = 0.10
			}
			if it.Opacity > 1.0 {
				it.Opacity = 1.0
			}
			if it.ZoomPct < 10 {
				it.ZoomPct = 10
			}
			if it.ZoomPct > 500 {
				it.ZoomPct = 500
			}
			if it.Kind == PinColorCard {
				it.Title = fmt.Sprintf("#%02X%02X%02X", it.ColorCard.R, it.ColorCard.G, it.ColorCard.B)
			}
			found = true
			break
		}
	}
	m.mu.Unlock()
	if found {
		m.notify()
	}
	return found
}

// Remove deletes a pin by ID.
func (m *PinManager) Remove(id string) bool {
	m.mu.Lock()
	var removed bool
	for i, it := range m.items {
		if it.ID == id {
			m.items = append(m.items[:i], m.items[i+1:]...)
			if m.soloID == id {
				m.soloID = ""
				m.preSoloVis = nil
			}
			removed = true
			break
		}
	}
	m.mu.Unlock()
	if removed {
		m.notify()
	}
	return removed
}

// Groups returns all group names and the active group name.
func (m *PinManager) Groups() ([]string, string) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]string(nil), m.groups...), m.activeGroup
}

// CreateGroup adds a new pin group if it does not already exist and activates it.
func (m *PinManager) CreateGroup(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	m.mu.Lock()
	for _, g := range m.groups {
		if strings.EqualFold(g, name) {
			m.activeGroup = g
			m.mu.Unlock()
			m.notify()
			return false
		}
	}
	m.groups = append(m.groups, name)
	m.activeGroup = name
	m.mu.Unlock()
	m.notify()
	return true
}

// SetActiveGroup switches the active pin group.
func (m *PinManager) SetActiveGroup(name string) {
	m.mu.Lock()
	for _, g := range m.groups {
		if g == name {
			m.activeGroup = g
			break
		}
	}
	m.mu.Unlock()
	m.notify()
}

// SetGroupVisible shows or hides all pins belonging to group (empty = all pins).
func (m *PinManager) SetGroupVisible(group string, visible bool) {
	m.mu.Lock()
	m.soloID = ""
	m.preSoloVis = nil
	for _, it := range m.items {
		if group == "" || it.Group == group {
			it.Visible = visible
		}
	}
	m.mu.Unlock()
	m.notify()
}

// ToggleSolo isolates a single pin (hiding all others) or restores previous visibility when toggled off.
func (m *PinManager) ToggleSolo(id string) bool {
	m.mu.Lock()
	if m.soloID == id {
		for _, it := range m.items {
			if vis, ok := m.preSoloVis[it.ID]; ok {
				it.Visible = vis
			} else {
				it.Visible = true
			}
		}
		m.soloID = ""
		m.preSoloVis = nil
		m.mu.Unlock()
		m.notify()
		return false
	}
	m.preSoloVis = make(map[string]bool, len(m.items))
	for _, it := range m.items {
		m.preSoloVis[it.ID] = it.Visible
		it.Visible = (it.ID == id)
	}
	m.soloID = id
	m.mu.Unlock()
	m.notify()
	return true
}

// SoloID returns the currently soloed pin ID, or empty string if Solo mode is inactive.
func (m *PinManager) SoloID() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.soloID
}

// AddImagePinAt pins an image with an explicit initial screen position and logical DIP size
// so pressing F2 on a snipped region places the floating sticker 1:1 without shifting by 1 pixel.
func (m *PinManager) AddImagePinAt(title string, img *image.NRGBA, screenX, screenY, logicalW, logicalH int) *PinItem {
	it := m.AddImagePin(title, img)
	m.Update(it.ID, func(p *PinItem) {
		p.ScreenX = screenX
		p.ScreenY = screenY
		p.HasScreenPos = true
		p.LogicalW = logicalW
		p.LogicalH = logicalH
	})
	return m.Get(it.ID)
}
