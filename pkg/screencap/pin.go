package screencap

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"math"
	"strings"
	"sync"
	"time"
)

// PinKind differentiates image pins, animated GIF pins, text cards, file cards, and editable color cards.
type PinKind string

const (
	PinImage     PinKind = "image"
	PinGIF       PinKind = "gif"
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
	Doc           *Document // Shared annotation document pipeline (P21)
	ColorCard     color.NRGBA
	ColorFormat   string // "hex", "hexa", "rgb", "rgba", "hsl" (P18)
	TextContent   string
	FilePaths     []string
	Frames        []*image.NRGBA  // Decoded composite GIF frames (P19)
	FrameDelays   []time.Duration // Per-frame GIF delays (P19)
	FrameIdx      int
	AnimPaused    bool
	AnimSpeed     float64 // 0.25 .. 4.0 (default 1.0)
	AlwaysOnTop   bool
	AllWorkspaces bool    // True = visible across all virtual desktops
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
	FreeThumbW    int // Per-pin remembered free thumbnail dimensions (P07)
	FreeThumbH    int
	HasPreThumb   bool
	PreThumbX     int
	PreThumbY     int
	PreThumbW     int
	PreThumbH     int
	PreThumbZoom  int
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

	// Compact PNG storage used while a closed pin sits in PinManager.closedQueue (saves ~50x RAM).
	closedPNG  []byte
	closedAnns []Annotation
}

func (p *PinItem) compactForClosedQueue() {
	if p == nil || p.Kind != PinImage {
		return
	}
	if p.SourceImage != nil && len(p.closedPNG) == 0 {
		if data, err := EncodePNG(p.SourceImage); err == nil && len(data) > 0 {
			p.closedPNG = data
		}
	}
	if p.Doc != nil && len(p.Doc.Annotations) > 0 {
		p.closedAnns = cloneAnnotations(p.Doc.Annotations)
	}
	if len(p.closedPNG) > 0 {
		p.SourceImage = nil
		p.Doc = nil
	}
}

func (p *PinItem) expandFromClosedQueue() {
	if p == nil || len(p.closedPNG) == 0 {
		return
	}
	if p.SourceImage == nil {
		if img, _, err := image.Decode(bytes.NewReader(p.closedPNG)); err == nil && img != nil {
			p.SourceImage = ToNRGBA(img)
		}
	}
	if len(p.closedAnns) > 0 && p.Doc == nil && p.SourceImage != nil {
		doc := NewDocument(p.SourceImage)
		doc.Annotations = cloneAnnotations(p.closedAnns)
		p.Doc = doc
	}
	if p.SourceImage != nil {
		p.closedPNG = nil
		p.closedAnns = nil
	}
}

// Document returns the pin's shared annotation Document, initializing it lazily from SourceImage.
func (p *PinItem) Document() *Document {
	if p == nil {
		return nil
	}
	if p.Doc == nil {
		base := p.rawBaseImage()
		p.Doc = NewDocument(base)
	}
	return p.Doc
}

// FormattedColor returns the editable color card's formatted string according to ColorFormat (P18).
func (p *PinItem) FormattedColor() string {
	if p == nil {
		return ""
	}
	return FormatColor(p.ColorCard, p.ColorFormat)
}

// SetColorText parses raw color text and updates ColorCard, ColorFormat, and Title atomically (P18).
func (p *PinItem) SetColorText(raw string) bool {
	if p == nil {
		return false
	}
	c, fmtName, ok := ParseColorText(raw)
	if !ok {
		return false
	}
	p.ColorCard = c
	p.ColorFormat = fmtName
	p.Title = FormatColor(c, fmtName)
	return true
}

func (p *PinItem) rawBaseImage() *image.NRGBA {
	switch p.Kind {
	case PinColorCard:
		return RenderColorCard(p.ColorCard, 260, 156)
	case PinGIF:
		if len(p.Frames) > 0 {
			idx := ((p.FrameIdx % len(p.Frames)) + len(p.Frames)) % len(p.Frames)
			return CloneNRGBA(p.Frames[idx])
		}
	}
	if p.SourceImage == nil {
		return NewWhiteboard(240, 160, color.NRGBA{R: 32, G: 36, B: 48, A: 255})
	}
	return CloneNRGBA(p.SourceImage)
}

// renderedUnscaled returns the current image after shared Document annotations (before crop/transform/bg/zoom).
func (p *PinItem) renderedUnscaled() *image.NRGBA {
	if p.Kind == PinColorCard {
		return RenderColorCard(p.ColorCard, 260, 156)
	}
	if p.Kind == PinGIF && len(p.Frames) > 0 {
		idx := ((p.FrameIdx % len(p.Frames)) + len(p.Frames)) % len(p.Frames)
		frame := CloneNRGBA(p.Frames[idx])
		if p.Doc != nil && len(p.Doc.Annotations) > 0 {
			tmp := NewDocument(frame)
			tmp.Annotations = append([]Annotation(nil), p.Doc.Annotations...)
			return tmp.Render()
		}
		return frame
	}
	if p.Doc != nil && len(p.Doc.Annotations) > 0 {
		return p.Doc.Render()
	}
	return p.rawBaseImage()
}

// ExportImage renders the pin at full resolution with annotations, non-destructive crop,
// rotation/flip, and grayscale/invert filters. Alpha background compositing is opt-in (default false, P14).
func (p *PinItem) ExportImage(includeAlphaBg bool) *image.NRGBA {
	base := p.renderedUnscaled()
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
	if includeAlphaBg && p.AlphaBgMode != "" && p.AlphaBgMode != AlphaBgTransparent {
		base = CompositeAlphaBackground(base, p.AlphaBgMode)
	}
	return base
}

// DisplayUnscaledImage computes the transformed display image (including display-only AlphaBgMode)
// without CPU bilinear scaling, allowing the GPU compositor to scale the cached texture smoothly at 120 FPS.
func (p *PinItem) DisplayUnscaledImage() *image.NRGBA {
	base := p.ExportImage(false)
	if p.AlphaBgMode != "" && p.AlphaBgMode != AlphaBgTransparent {
		base = CompositeAlphaBackground(base, p.AlphaBgMode)
	}
	return base
}

// RenderCacheKey returns a lightweight signature of all pixel-affecting properties on p
// so UI hosts skip pixel regeneration and GPU bitmap uploads when only zoom, opacity, or position changes.
func (p *PinItem) RenderCacheKey() string {
	if p == nil {
		return ""
	}
	annCount := 0
	if p.Doc != nil {
		annCount = len(p.Doc.Annotations)
	}
	return fmt.Sprintf("%s|%s|%d|%d|%v|%v|%v|%v|%s|%d|%d,%d,%d,%d|%s",
		p.Kind, p.CropRect.String(), p.RotationSteps, p.FrameIdx,
		p.FlipH, p.FlipV, p.Grayscale, p.Inverted,
		p.AlphaBgMode, annCount,
		p.ColorCard.R, p.ColorCard.G, p.ColorCard.B, p.ColorCard.A, p.ColorFormat,
	)
}

// HasTransparency reports whether img contains any non-opaque pixel (e.g. drop shadow, rounded corners, or transparent PNG).
func HasTransparency(img *image.NRGBA) bool {
	if img == nil {
		return false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return false
	}
	// Fast check on corners first (catches rounded corners and drop-shadow margins in O(1)).
	corners := [][2]int{{0, 0}, {w - 1, 0}, {0, h - 1}, {w - 1, h - 1}}
	for _, c := range corners {
		if img.NRGBAAt(b.Min.X+c[0], b.Min.Y+c[1]).A < 255 {
			return true
		}
	}
	// Strided scan across the rest of the image.
	step := max(1, (w*h)/4096)
	for i := 3; i < len(img.Pix); i += 4 * step {
		if img.Pix[i] < 255 {
			return true
		}
	}
	return false
}

// DisplayImage computes the display-ready image (including display-only AlphaBgMode and Thumbnail/Zoom scaling).
func (p *PinItem) DisplayImage() *image.NRGBA {
	base := p.DisplayUnscaledImage()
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

// EffectiveImage computes the transformed display image for pin window rendering.
func (p *PinItem) EffectiveImage() *image.NRGBA {
	return p.DisplayImage()
}

// WindowToSourcePoint inverse-maps a window pixel (wx, wy) inside (winW x winH) back through
// zoom/thumbnail -> flip -> 90-degree rotation -> non-destructive crop into the pin's uncropped source coordinates (P03/P08/P21).
func (p *PinItem) WindowToSourcePoint(wx, wy, winW, winH int) (image.Point, bool) {
	if p == nil || winW <= 0 || winH <= 0 || wx < 0 || wy < 0 || wx >= winW || wy >= winH {
		return image.Point{}, false
	}
	src := p.renderedUnscaled()
	sb := src.Bounds()
	crop := sb
	if !p.CropRect.Empty() {
		clamped := p.CropRect.Canon().Intersect(sb)
		if !clamped.Empty() {
			crop = clamped
		}
	}
	cw, ch := crop.Dx(), crop.Dy()
	steps := ((p.RotationSteps % 4) + 4) % 4
	rotW, rotH := cw, ch
	if steps%2 != 0 {
		rotW, rotH = ch, cw
	}
	// Map window space -> transformed (post-rotate, post-flip) pixel space.
	u := (float64(wx) + 0.5) * float64(rotW) / float64(winW)
	v := (float64(wy) + 0.5) * float64(rotH) / float64(winH)
	tx := clampInt(int(math.Floor(u)), 0, rotW-1)
	ty := clampInt(int(math.Floor(v)), 0, rotH-1)
	// Undo vertical / horizontal flip (applied after rotation).
	if p.FlipV {
		ty = rotH - 1 - ty
	}
	if p.FlipH {
		tx = rotW - 1 - tx
	}
	// Undo steps * 90° CW rotation: Rotate90CW maps (x, y) -> (H-1-y, x).
	var cx, cy int
	switch steps {
	case 0:
		cx, cy = tx, ty
	case 1:
		// (x, y) -> (ch-1-y, x) => x = ty, y = ch-1-tx
		cx, cy = ty, ch-1-tx
	case 2:
		cx, cy = cw-1-tx, ch-1-ty
	case 3:
		// 270 CW = 90 CCW: (x, y) -> (y, cw-1-x) => x = cw-1-ty, y = tx
		cx, cy = cw-1-ty, tx
	}
	return image.Pt(crop.Min.X+cx, crop.Min.Y+cy), true
}

// SampleSourcePixel samples the pin's un-dimmed rendered pixel at window coordinates (wx, wy),
// unaffected by window opacity or display-only alpha background preview (P21).
func (p *PinItem) SampleSourcePixel(wx, wy, winW, winH int) (ColorSample, image.Point, bool) {
	pt, ok := p.WindowToSourcePoint(wx, wy, winW, winH)
	if !ok {
		return ColorSample{}, image.Point{}, false
	}
	src := p.renderedUnscaled()
	if p.Grayscale {
		src = ToGrayscale(src)
	}
	if p.Inverted {
		src = InvertColors(src)
	}
	return SamplePixel(src, pt.X, pt.Y), pt, true
}

// DecodeGIF decodes an animated GIF into full-frame composited NRGBA images and frame durations (P19).
func DecodeGIF(data []byte) ([]*image.NRGBA, []time.Duration, error) {
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		return nil, nil, err
	}
	if len(g.Image) == 0 {
		return nil, nil, errors.New("gif has no frames")
	}
	w, h := g.Config.Width, g.Config.Height
	if w <= 0 || h <= 0 {
		b := g.Image[0].Bounds()
		w, h = b.Dx(), b.Dy()
	}
	canvas := image.NewNRGBA(image.Rect(0, 0, w, h))
	frames := make([]*image.NRGBA, 0, len(g.Image))
	delays := make([]time.Duration, 0, len(g.Image))

	for i, src := range g.Image {
		var prev *image.NRGBA
		disp := byte(gif.DisposalNone)
		if i < len(g.Disposal) {
			disp = g.Disposal[i]
		}
		if disp == gif.DisposalPrevious {
			prev = CloneNRGBA(canvas)
		}
		draw.Draw(canvas, src.Bounds(), src, src.Bounds().Min, draw.Over)
		frames = append(frames, CloneNRGBA(canvas))

		d := 100 * time.Millisecond
		if i < len(g.Delay) && g.Delay[i] > 0 {
			d = time.Duration(g.Delay[i]) * 10 * time.Millisecond
		}
		delays = append(delays, d)

		switch disp {
		case gif.DisposalBackground:
			draw.Draw(canvas, src.Bounds(), image.Transparent, image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			if prev != nil {
				copy(canvas.Pix, prev.Pix)
			}
		}
	}
	return frames, delays, nil
}

// PinManager manages floating pin items, groups, Solo mode, restore queue, and multi-select batch operations.
type PinManager struct {
	mu          sync.RWMutex
	items       []*PinItem
	closedQueue []*PinItem // Recently closed pins available for restore (P20)
	maxClosed   int
	groups      []string
	activeGroup string
	soloID      string
	preSoloVis  map[string]bool
	allHidden   bool
	preHideVis  map[string]bool
	nextSeq     int
	listeners   []func()
}

// NewPinManager creates an empty pin manager with the default group.
func NewPinManager() *PinManager {
	return &PinManager{
		groups:      []string{"Default"},
		activeGroup: "Default",
		maxClosed:   30,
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
		AlphaBgMode:   AlphaBgTransparent,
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
				it.Title = it.FormattedColor()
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

// Remove permanently deletes a pin by ID (restoring pre-solo visibility if it was the active solo pin).
func (m *PinManager) Remove(id string) bool {
	return m.removeInternal(id, false)
}

func (m *PinManager) removeInternal(id string, pushToRestore bool) bool {
	m.mu.Lock()
	var removed bool
	for i, it := range m.items {
		if it.ID == id {
			m.items = append(m.items[:i], m.items[i+1:]...)
			if pushToRestore {
				cp := *it
				cp.Selected = false
				cp.compactForClosedQueue()
				m.closedQueue = append(m.closedQueue, &cp)
				capMax := m.maxClosed
				if capMax <= 0 {
					capMax = 30
				}
				if len(m.closedQueue) > capMax {
					m.closedQueue = m.closedQueue[len(m.closedQueue)-capMax:]
				}
			}
			if m.soloID == id {
				for _, rem := range m.items {
					if vis, ok := m.preSoloVis[rem.ID]; ok {
						rem.Visible = vis
					}
				}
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
		AlphaBgMode:   AlphaBgTransparent,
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

// AddGIFPin decodes animated GIF bytes and adds a PinGIF into the active group (P19).
func (m *PinManager) AddGIFPin(title string, data []byte) (*PinItem, error) {
	frames, delays, err := DecodeGIF(data)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.nextSeq++
	id := fmt.Sprintf("pin-%d", m.nextSeq)
	if strings.TrimSpace(title) == "" {
		title = fmt.Sprintf("GIF #%d", m.nextSeq)
	}
	it := &PinItem{
		ID:            id,
		Kind:          PinGIF,
		Title:         title,
		Group:         m.activeGroup,
		SourceImage:   CloneNRGBA(frames[0]),
		Frames:        frames,
		FrameDelays:   delays,
		FrameIdx:      0,
		AnimPaused:    false,
		AnimSpeed:     1.0,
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
	return it, nil
}

// StepFrame advances or rewinds a GIF pin by delta frames, wrapping cyclically (P19).
func (m *PinManager) StepFrame(id string, delta int) int {
	nextIdx := -1
	m.Update(id, func(p *PinItem) {
		if len(p.Frames) == 0 {
			return
		}
		p.FrameIdx = ((p.FrameIdx+delta)%len(p.Frames) + len(p.Frames)) % len(p.Frames)
		nextIdx = p.FrameIdx
	})
	return nextIdx
}

// ToggleAnimPause toggles pause/play on an animated GIF pin and returns the new paused state (P19).
func (m *PinManager) ToggleAnimPause(id string) bool {
	paused := false
	m.Update(id, func(p *PinItem) {
		p.AnimPaused = !p.AnimPaused
		paused = p.AnimPaused
	})
	return paused
}

// SetAnimSpeed sets playback speed multiplier (clamped to 0.25..4.0) on a GIF pin (P19).
func (m *PinManager) SetAnimSpeed(id string, mult float64) float64 {
	if mult < 0.25 {
		mult = 0.25
	}
	if mult > 4.0 {
		mult = 4.0
	}
	out := mult
	m.Update(id, func(p *PinItem) {
		p.AnimSpeed = mult
		out = p.AnimSpeed
	})
	return out
}

// ClosePin closes a pin and pushes it onto the restore queue so it can be recovered later (P20).
func (m *PinManager) ClosePin(id string) bool {
	return m.removeInternal(id, true)
}

// DestroyPin permanently removes a pin without pushing it onto the restore queue (P20).
func (m *PinManager) DestroyPin(id string) bool {
	return m.removeInternal(id, false)
}

// RestoreLastClosed pops the most recently closed pin from the restore queue and makes it visible (P20).
func (m *PinManager) RestoreLastClosed() *PinItem {
	m.mu.Lock()
	if len(m.closedQueue) == 0 {
		m.mu.Unlock()
		return nil
	}
	it := m.closedQueue[len(m.closedQueue)-1]
	m.closedQueue = m.closedQueue[:len(m.closedQueue)-1]
	it.expandFromClosedQueue()
	it.Visible = true
	m.items = append([]*PinItem{it}, m.items...)
	m.mu.Unlock()
	m.notify()
	return it
}

// ClosedCount returns the number of closed pins currently available in the restore queue (P20).
func (m *PinManager) ClosedCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.closedQueue)
}

// PurgeClosed clears the closed-pin restore queue (P20).
func (m *PinManager) PurgeClosed() {
	m.mu.Lock()
	m.closedQueue = nil
	m.mu.Unlock()
}

// SetMaxClosedHistory configures the maximum closed-pin restore queue capacity (S07/P20).
func (m *PinManager) SetMaxClosedHistory(n int) {
	if n < 1 {
		n = 1
	}
	m.mu.Lock()
	m.maxClosed = n
	if len(m.closedQueue) > n {
		m.closedQueue = m.closedQueue[len(m.closedQueue)-n:]
	}
	m.mu.Unlock()
}

// ToggleAllVisible hides all currently visible pins (recording prior individual visibility)
// or restores their exact pre-hide visibility on the second toggle (P20).
func (m *PinManager) ToggleAllVisible() bool {
	m.mu.Lock()
	if m.allHidden {
		for _, it := range m.items {
			if vis, ok := m.preHideVis[it.ID]; ok {
				it.Visible = vis
			} else {
				it.Visible = true
			}
		}
		m.allHidden = false
		m.preHideVis = nil
		m.mu.Unlock()
		m.notify()
		return true
	}
	m.preHideVis = make(map[string]bool, len(m.items))
	for _, it := range m.items {
		m.preHideVis[it.ID] = it.Visible
		it.Visible = false
	}
	m.allHidden = true
	m.mu.Unlock()
	m.notify()
	return false
}

// DisableAllClickThrough clears ClickThrough on every pin so mouse-passthrough pins are always recoverable (P20).
func (m *PinManager) DisableAllClickThrough() int {
	m.mu.Lock()
	cnt := 0
	for _, it := range m.items {
		if it.ClickThrough {
			it.ClickThrough = false
			cnt++
		}
	}
	m.mu.Unlock()
	if cnt > 0 {
		m.notify()
	}
	return cnt
}

// ToggleFixedThumbnail switches pin id into a fixed-size thumbnail (clamped to maxEdge on its longest side)
// saving its pre-thumbnail position/size/zoom, or restores exact pre-thumbnail state when toggled off (P04).
func (m *PinManager) ToggleFixedThumbnail(id string, maxEdge int) bool {
	if maxEdge < 32 {
		maxEdge = 160
	}
	entered := false
	m.Update(id, func(p *PinItem) {
		if p.ThumbnailMode && !p.ThumbnailFree {
			p.ThumbnailMode = false
			if p.HasPreThumb {
				p.ScreenX = p.PreThumbX
				p.ScreenY = p.PreThumbY
				p.LogicalW = p.PreThumbW
				p.LogicalH = p.PreThumbH
				p.ZoomPct = p.PreThumbZoom
				p.HasPreThumb = false
			}
			entered = false
			return
		}
		if !p.ThumbnailMode {
			p.PreThumbX = p.ScreenX
			p.PreThumbY = p.ScreenY
			p.PreThumbW = p.LogicalW
			p.PreThumbH = p.LogicalH
			p.PreThumbZoom = p.ZoomPct
			p.HasPreThumb = true
		}
		base := p.ExportImage(false)
		bw, bh := max(1, base.Bounds().Dx()), max(1, base.Bounds().Dy())
		var tw, th int
		if bw >= bh {
			tw = maxEdge
			th = max(24, (bh*maxEdge)/bw)
		} else {
			th = maxEdge
			tw = max(24, (bw*maxEdge)/bh)
		}
		p.ThumbnailMode = true
		p.ThumbnailFree = false
		p.ThumbnailW = tw
		p.ThumbnailH = th
		entered = true
	})
	return entered
}

// ToggleFreeThumbnail switches pin id into a free-size thumbnail without altering its original ZoomPct,
// remembering per-pin free thumbnail size and restoring pre-thumbnail state on exit (P07).
func (m *PinManager) ToggleFreeThumbnail(id string, w, h int) bool {
	entered := false
	m.Update(id, func(p *PinItem) {
		if p.ThumbnailMode && p.ThumbnailFree {
			p.FreeThumbW = p.ThumbnailW
			p.FreeThumbH = p.ThumbnailH
			p.ThumbnailMode = false
			p.ThumbnailFree = false
			if p.HasPreThumb {
				p.ScreenX = p.PreThumbX
				p.ScreenY = p.PreThumbY
				p.LogicalW = p.PreThumbW
				p.LogicalH = p.PreThumbH
				p.ZoomPct = p.PreThumbZoom
				p.HasPreThumb = false
			}
			entered = false
			return
		}
		if !p.ThumbnailMode {
			p.PreThumbX = p.ScreenX
			p.PreThumbY = p.ScreenY
			p.PreThumbW = p.LogicalW
			p.PreThumbH = p.LogicalH
			p.PreThumbZoom = p.ZoomPct
			p.HasPreThumb = true
		}
		tw, th := w, h
		if tw <= 0 || th <= 0 {
			if p.FreeThumbW > 0 && p.FreeThumbH > 0 {
				tw, th = p.FreeThumbW, p.FreeThumbH
			} else {
				tw, th = 220, 140
			}
		}
		p.ThumbnailMode = true
		p.ThumbnailFree = true
		p.ThumbnailW = clampInt(tw, 32, 1200)
		p.ThumbnailH = clampInt(th, 32, 1200)
		p.FreeThumbW = p.ThumbnailW
		p.FreeThumbH = p.ThumbnailH
		entered = true
	})
	return entered
}

// ReorderGroup moves group at index from to index to (P16).
func (m *PinManager) ReorderGroup(from, to int) bool {
	m.mu.Lock()
	if from < 0 || from >= len(m.groups) || to < 0 || to >= len(m.groups) || from == to {
		m.mu.Unlock()
		return false
	}
	g := m.groups[from]
	m.groups = append(m.groups[:from], m.groups[from+1:]...)
	m.groups = append(m.groups[:to], append([]string{g}, m.groups[to:]...)...)
	m.mu.Unlock()
	m.notify()
	return true
}
