package screencap

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"sync"
	"time"
)

// PinKind differentiates image pins, text cards, file cards, and editable color cards.
type PinKind string

const (
	PinImage     PinKind = "image"
	PinText      PinKind = "text"
	PinFile      PinKind = "file"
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
	FilePaths     []string
	AlwaysOnTop   bool
	AllWorkspaces bool // True = visible across all virtual desktops
	Opacity       float64 // 0.10 .. 1.00
	ZoomPct       int     // 10 .. 500
	RotationSteps int     // 0, 1, 2, 3 (multiples of 90 deg CW)
	FlipH         bool
	FlipV         bool
	Grayscale     bool
	Inverted      bool
	ClickThrough  bool
	ThumbnailMode bool
	ThumbnailFree bool // True = free-size thumbnail; false = fixed-size thumbnail
	ThumbnailW    int  // 0 = fixed default 160px; >0 = custom thumbnail width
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
		ID:            id,
		Kind:          PinImage,
		Title:         title,
		Group:         m.activeGroup,
		SourceImage:   CloneNRGBA(img),
		AlwaysOnTop:   true,
		AllWorkspaces: true,
		Opacity:       1.0,
		ZoomPct:       100,
		AlphaBgMode:   AlphaBgCheckerboard,
		Visible:       true,
		CreatedAt:     time.Now(),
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
		ID:            id,
		Kind:          PinColorCard,
		Title:         fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B),
		Group:         m.activeGroup,
		ColorCard:     c,
		AlwaysOnTop:   true,
		AllWorkspaces: true,
		Opacity:       1.0,
		ZoomPct:       100,
		AlphaBgMode:   AlphaBgTransparent,
		Visible:       true,
		CreatedAt:     time.Now(),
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

// AddFilePin renders one or more local files onto a reference card and pins it.
func (m *PinManager) AddFilePin(paths []string, dark bool) *PinItem {
	img := RenderFileCard(paths, dark)
	title := "File Pin"
	if len(paths) == 1 {
		title = paths[0]
	} else if len(paths) > 1 {
		title = fmt.Sprintf("%d files", len(paths))
	}
	it := m.AddImagePin(title, img)
	m.mu.Lock()
	it.Kind = PinFile
	it.FilePaths = append([]string(nil), paths...)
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
// in a single atomic operation so listeners never observe an intermediate unpositioned item.
func (m *PinManager) AddImagePinAt(title string, img *image.NRGBA, screenX, screenY, logicalW, logicalH int) *PinItem {
	m.mu.Lock()
	m.nextSeq++
	id := fmt.Sprintf("pin-%d", m.nextSeq)
	if strings.TrimSpace(title) == "" {
		title = fmt.Sprintf("Pin #%d", m.nextSeq)
	}
	it := &PinItem{
		ID:            id,
		Kind:          PinImage,
		Title:         title,
		Group:         m.activeGroup,
		SourceImage:   CloneNRGBA(img),
		AlwaysOnTop:   true,
		AllWorkspaces: true,
		Opacity:       1.0,
		ZoomPct:       100,
		AlphaBgMode:   AlphaBgCheckerboard,
		Visible:       true,
		ScreenX:       screenX,
		ScreenY:       screenY,
		HasScreenPos:  true,
		LogicalW:      logicalW,
		LogicalH:      logicalH,
		CreatedAt:     time.Now(),
	}
	m.items = append([]*PinItem{it}, m.items...)
	cp := *it
	m.mu.Unlock()
	m.notify()
	return &cp
}

// SetInitialPositionQuiet stores a pin's initial screen position without firing OnChange listeners,
// preventing re-entrant SyncAllPins -> OpenOrSyncPin loops during initial window creation.
func (m *PinManager) SetInitialPositionQuiet(id string, sx, sy int) {
	m.mu.Lock()
	for _, it := range m.items {
		if it.ID == id {
			it.ScreenX = sx
			it.ScreenY = sy
			it.HasScreenPos = true
			break
		}
	}
	m.mu.Unlock()
}

// RenameGroup renames an existing pin group and migrates all member pins to newName.
func (m *PinManager) RenameGroup(oldName, newName string) bool {
	oldName = strings.TrimSpace(oldName)
	newName = strings.TrimSpace(newName)
	if oldName == "" || newName == "" || oldName == "Default" || strings.EqualFold(oldName, newName) {
		return false
	}
	m.mu.Lock()
	for _, g := range m.groups {
		if strings.EqualFold(g, newName) {
			m.mu.Unlock()
			return false
		}
	}
	idx := -1
	for i, g := range m.groups {
		if g == oldName {
			idx = i
			break
		}
	}
	if idx < 0 {
		m.mu.Unlock()
		return false
	}
	m.groups[idx] = newName
	if m.activeGroup == oldName {
		m.activeGroup = newName
	}
	for _, it := range m.items {
		if it.Group == oldName {
			it.Group = newName
		}
	}
	m.mu.Unlock()
	m.notify()
	return true
}

// DeleteGroup removes a non-default group, moving its pins to moveTo (defaults to "Default")
// or deleting them when moveTo == "" and deletePins is true.
func (m *PinManager) DeleteGroup(name string, deletePins bool) bool {
	name = strings.TrimSpace(name)
	if name == "" || name == "Default" {
		return false
	}
	m.mu.Lock()
	idx := -1
	for i, g := range m.groups {
		if g == name {
			idx = i
			break
		}
	}
	if idx < 0 {
		m.mu.Unlock()
		return false
	}
	m.groups = append(m.groups[:idx], m.groups[idx+1:]...)
	if m.activeGroup == name {
		m.activeGroup = "Default"
	}
	if deletePins {
		kept := m.items[:0]
		for _, it := range m.items {
			if it.Group != name {
				kept = append(kept, it)
			}
		}
		m.items = kept
	} else {
		for _, it := range m.items {
			if it.Group == name {
				it.Group = "Default"
			}
		}
	}
	m.mu.Unlock()
	m.notify()
	return true
}

// MovePinToGroup moves a pin into targetGroup (creating targetGroup if needed).
func (m *PinManager) MovePinToGroup(id, targetGroup string) bool {
	targetGroup = strings.TrimSpace(targetGroup)
	if targetGroup == "" {
		return false
	}
	m.mu.Lock()
	hasGrp := false
	for _, g := range m.groups {
		if g == targetGroup {
			hasGrp = true
			break
		}
	}
	if !hasGrp {
		m.groups = append(m.groups, targetGroup)
	}
	var moved bool
	for _, it := range m.items {
		if it.ID == id {
			it.Group = targetGroup
			moved = true
			break
		}
	}
	m.mu.Unlock()
	if moved {
		m.notify()
	}
	return moved
}

// ToggleSelected flips the multi-select state of pin id and returns the new selection flag.
func (m *PinManager) ToggleSelected(id string) bool {
	m.mu.Lock()
	var next bool
	var found bool
	for _, it := range m.items {
		if it.ID == id {
			it.Selected = !it.Selected
			next = it.Selected
			found = true
			break
		}
	}
	m.mu.Unlock()
	if found {
		m.notify()
	}
	return next
}

// SelectAll sets Selected on all pins in group (empty = all groups).
func (m *PinManager) SelectAll(group string, selected bool) {
	m.mu.Lock()
	for _, it := range m.items {
		if group == "" || it.Group == group {
			it.Selected = selected
		}
	}
	m.mu.Unlock()
	m.notify()
}

// SelectedItems returns all currently multi-selected pins.
func (m *PinManager) SelectedItems() []*PinItem {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []*PinItem
	for _, it := range m.items {
		if it.Selected {
			out = append(out, it)
		}
	}
	return out
}

// UpdateSelected applies fn to every multi-selected pin and returns the mutated count.
func (m *PinManager) UpdateSelected(fn func(*PinItem)) int {
	m.mu.Lock()
	cnt := 0
	for _, it := range m.items {
		if it.Selected {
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
			cnt++
		}
	}
	m.mu.Unlock()
	if cnt > 0 {
		m.notify()
	}
	return cnt
}

// RemoveSelected removes all multi-selected pins and returns the removed IDs.
func (m *PinManager) RemoveSelected() []string {
	m.mu.Lock()
	var removed []string
	kept := m.items[:0]
	for _, it := range m.items {
		if it.Selected {
			removed = append(removed, it.ID)
			if m.soloID == it.ID {
				m.soloID = ""
				m.preSoloVis = nil
			}
			continue
		}
		kept = append(kept, it)
	}
	m.items = kept
	m.mu.Unlock()
	if len(removed) > 0 {
		m.notify()
	}
	return removed
}

// SetPinDimensions sets exact display dimensions (in logical px) or zoom percentage for pin id.
func (m *PinManager) SetPinDimensions(id string, targetW, targetH int, keepAspect bool) bool {
	if targetW <= 0 && targetH <= 0 {
		return false
	}
	return m.Update(id, func(p *PinItem) {
		baseW, baseH := p.LogicalW, p.LogicalH
		if baseW <= 0 || baseH <= 0 {
			if p.SourceImage != nil {
				baseW, baseH = p.SourceImage.Bounds().Dx(), p.SourceImage.Bounds().Dy()
			} else {
				baseW, baseH = 260, 156
			}
		}
		if baseW <= 0 {
			baseW = 240
		}
		if baseH <= 0 {
			baseH = 160
		}
		if p.ThumbnailMode {
			if targetW <= 0 {
				targetW = max(32, (baseW*targetH)/baseH)
			}
			if targetH <= 0 || keepAspect {
				targetH = max(32, (baseH*targetW)/baseW)
			}
			p.ThumbnailFree = true
			p.ThumbnailW = clampInt(targetW, 32, 1200)
			p.ThumbnailH = clampInt(targetH, 32, 1200)
			return
		}
		if targetW > 0 {
			pct := (targetW * 100) / baseW
			p.ZoomPct = clampInt(pct, 10, 500)
		} else if targetH > 0 {
			pct := (targetH * 100) / baseH
			p.ZoomPct = clampInt(pct, 10, 500)
		}
	})
}
