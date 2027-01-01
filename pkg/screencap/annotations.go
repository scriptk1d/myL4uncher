package screencap

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"math"
)

// ToolKind identifies an annotation or selection tool.
type ToolKind string

const (
	ToolSelect    ToolKind = "select"
	ToolRect      ToolKind = "rect"
	ToolRoundRect ToolKind = "round_rect"
	ToolEllipse   ToolKind = "ellipse"
	ToolLine      ToolKind = "line"
	ToolPolyline  ToolKind = "polyline"
	ToolArrow     ToolKind = "arrow"
	ToolPencil    ToolKind = "pencil"
	ToolMarker    ToolKind = "marker"
	ToolMosaic    ToolKind = "mosaic"
	ToolBlur      ToolKind = "blur"
	ToolNumber    ToolKind = "number"
	ToolMagnify   ToolKind = "magnify"
	ToolText      ToolKind = "text"
	ToolEraser    ToolKind = "eraser"
)

// StrokePattern controls solid, dashed, or dotted strokes.
type StrokePattern string

const (
	PatternSolid  StrokePattern = "solid"
	PatternDashed StrokePattern = "dashed"
	PatternDotted StrokePattern = "dotted"
)

// ArrowStyle selects the arrowhead geometry.
type ArrowStyle string

const (
	ArrowClassic ArrowStyle = "classic"
	ArrowOpen    ArrowStyle = "open"
	ArrowDiamond ArrowStyle = "diamond"
	ArrowBlock   ArrowStyle = "block"
	ArrowStealth ArrowStyle = "stealth"
	ArrowCircle  ArrowStyle = "circle"
	ArrowHollow  ArrowStyle = "hollow"
)

// ArrowDirection selects forward, reverse, or bidirectional arrowheads.
type ArrowDirection string

const (
	ArrowForward       ArrowDirection = "forward"
	ArrowReverse       ArrowDirection = "reverse"
	ArrowBidirectional ArrowDirection = "bidirectional"
)

// BrushShape selects rectangular, elliptical/circular, or freehand bounds for marker, mosaic, blur, magnify, and eraser.
type BrushShape string

const (
	BrushRect     BrushShape = "rect"
	BrushEllipse  BrushShape = "ellipse"
	BrushFreehand BrushShape = "freehand"
)

// NumberStyle selects the frame and visual treatment for ToolNumber step badges.
type NumberStyle string

const (
	NumberFilledCircle NumberStyle = "filled_circle" // solid circle + white digit (default)
	NumberHollowCircle NumberStyle = "hollow_circle" // outlined ring + colored digit
	NumberFilledSquare NumberStyle = "filled_square" // solid square badge + white digit
	NumberHollowSquare NumberStyle = "hollow_square" // outlined square + colored digit
	NumberPin          NumberStyle = "pin"           // teardrop/pin marker + white digit
	NumberPlain        NumberStyle = "plain"         // bold outlined digit without border frame
)

// PointF is a floating-point coordinate in image space.
type PointF struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// RGBAJSON is a JSON-serializable color value.
type RGBAJSON struct {
	R uint8 `json:"r"`
	G uint8 `json:"g"`
	B uint8 `json:"b"`
	A uint8 `json:"a"`
}

// ToNRGBA converts RGBAJSON to color.NRGBA.
func (c RGBAJSON) ToNRGBA() color.NRGBA {
	return color.NRGBA{R: c.R, G: c.G, B: c.B, A: c.A}
}

// FromNRGBA wraps color.NRGBA for JSON serialization.
func FromNRGBA(c color.NRGBA) RGBAJSON {
	return RGBAJSON{R: c.R, G: c.G, B: c.B, A: c.A}
}

// Annotation represents one editable, rotatable vector or effect overlay item.
type Annotation struct {
	ID             int            `json:"id"`
	Tool           ToolKind       `json:"tool"`
	X              float64        `json:"x"`
	Y              float64        `json:"y"`
	W              float64        `json:"w"`
	H              float64        `json:"h"`
	Points         []PointF       `json:"points,omitempty"`
	Color          RGBAJSON       `json:"color"`
	FillColor      RGBAJSON       `json:"fill_color"`
	OutlineColor   RGBAJSON       `json:"outline_color"`
	StrokeWidth    float64        `json:"stroke_width"`
	OutlineWidth   float64        `json:"outline_width"`
	CornerRadius   float64        `json:"corner_radius"`
	Pattern        StrokePattern  `json:"pattern"`
	ArrowStyle     ArrowStyle     `json:"arrow_style"`
	ArrowDirection ArrowDirection `json:"arrow_direction"`
	BrushShape     BrushShape     `json:"brush_shape"`
	Filled         bool           `json:"filled"`
	Text           string         `json:"text,omitempty"`
	FontScale      int            `json:"font_scale"`
	FontSizePx     float64        `json:"font_size_px,omitempty"`
	FontFamily     string         `json:"font_family,omitempty"`
	TextBold       bool           `json:"text_bold,omitempty"`
	TextItalic     bool           `json:"text_italic,omitempty"`
	StepNumber     int            `json:"step_number"`
	NumberStyle    NumberStyle    `json:"number_style,omitempty"`
	MosaicSize     int            `json:"mosaic_size"`
	BlurRadius     int            `json:"blur_radius"`
	MagnifyZoom    float64        `json:"magnify_zoom"`
	MagnifyOffsetX float64        `json:"magnify_offset_x,omitempty"`
	MagnifyOffsetY float64        `json:"magnify_offset_y,omitempty"`
	RotationDeg    float64        `json:"rotation_deg"`
}

// CanRotate reports whether annotations of tool support rotation (all except line-based tools).
func CanRotate(tool ToolKind) bool {
	switch tool {
	case ToolLine, ToolPolyline, ToolArrow, ToolPencil:
		return false
	default:
		return true
	}
}

// PaletteConfig stores 1-5 pen-size slots, per-tool remembered colors, opacity, and custom swatches.
type PaletteConfig struct {
	PenCount   int                   `json:"pen_count"` // 1 .. 5
	PenSizes   [5]int                `json:"pen_sizes"`
	ActiveSlot int                   `json:"active_slot"`
	OpacityPct int                   `json:"opacity_pct"`
	Swatches   []RGBAJSON            `json:"swatches"`
	ToolColors map[ToolKind]RGBAJSON `json:"tool_colors"`
}

// DefaultPaletteConfig returns a balanced high-contrast palette with 5 pen size presets.
func DefaultPaletteConfig() PaletteConfig {
	red := RGBAJSON{R: 239, G: 68, B: 68, A: 255}
	amber := RGBAJSON{R: 245, G: 158, B: 11, A: 255}
	emerald := RGBAJSON{R: 16, G: 185, B: 129, A: 255}
	sky := RGBAJSON{R: 56, G: 189, B: 248, A: 255}
	violet := RGBAJSON{R: 168, G: 85, B: 247, A: 255}
	pink := RGBAJSON{R: 236, G: 72, B: 153, A: 255}
	white := RGBAJSON{R: 248, G: 250, B: 252, A: 255}
	ink := RGBAJSON{R: 24, G: 24, B: 37, A: 255}
	return PaletteConfig{
		PenCount:   5,
		PenSizes:   [5]int{2, 4, 8, 14, 22},
		ActiveSlot: 1,
		OpacityPct: 100,
		Swatches:   []RGBAJSON{red, amber, emerald, sky, violet, pink, white, ink},
		ToolColors: map[ToolKind]RGBAJSON{
			ToolRect:      red,
			ToolRoundRect: sky,
			ToolEllipse:   violet,
			ToolLine:      amber,
			ToolPolyline:  amber,
			ToolArrow:     red,
			ToolPencil:    emerald,
			ToolMarker:    {R: 250, G: 204, B: 21, A: 140},
			ToolNumber:    red,
			ToolMagnify:   sky,
			ToolText:      white,
		},
	}
}

// Clone returns a deep copy of PaletteConfig.
func (p PaletteConfig) Clone() PaletteConfig {
	out := p
	out.Swatches = append([]RGBAJSON(nil), p.Swatches...)
	if p.ToolColors != nil {
		out.ToolColors = make(map[ToolKind]RGBAJSON, len(p.ToolColors))
		for k, v := range p.ToolColors {
			out.ToolColors[k] = v
		}
	}
	out.Normalize()
	return out
}

// Normalize enforces valid PenCount (1..5), PenSizes, OpacityPct (10..100), and non-empty Swatches.
func (p *PaletteConfig) Normalize() {
	def := DefaultPaletteConfig()
	if p.PenCount < 1 || p.PenCount > 5 {
		p.PenCount = 5
	}
	for i := range p.PenSizes {
		if p.PenSizes[i] <= 0 {
			p.PenSizes[i] = def.PenSizes[i]
		}
	}
	if p.ActiveSlot < 0 || p.ActiveSlot >= p.PenCount {
		p.ActiveSlot = min(1, p.PenCount-1)
	}
	if p.OpacityPct < 10 || p.OpacityPct > 100 {
		p.OpacityPct = 100
	}
	if len(p.Swatches) == 0 {
		p.Swatches = append([]RGBAJSON(nil), def.Swatches...)
	}
	if p.ToolColors == nil {
		p.ToolColors = map[ToolKind]RGBAJSON{}
		for k, v := range def.ToolColors {
			p.ToolColors[k] = v
		}
	}
}

// ColorForTool returns the remembered color for tool with the current OpacityPct applied.
func (p *PaletteConfig) ColorForTool(tool ToolKind) color.NRGBA {
	base := RGBAJSON{R: 239, G: 68, B: 68, A: 255}
	if p.ToolColors != nil {
		if c, ok := p.ToolColors[tool]; ok {
			base = c
		}
	} else if len(p.Swatches) > 0 {
		base = p.Swatches[0]
	}
	op := p.OpacityPct
	if op <= 0 {
		op = 100
	}
	if op > 100 {
		op = 100
	}
	if tool == ToolMarker {
		base.A = uint8(clampInt((op*150)/100, 20, 210))
	} else {
		base.A = uint8(clampInt((op*255)/100, 10, 255))
	}
	return base.ToNRGBA()
}

// SetToolColor remembers a color specifically for tool.
func (p *PaletteConfig) SetToolColor(tool ToolKind, c color.NRGBA) {
	if p.ToolColors == nil {
		p.ToolColors = map[ToolKind]RGBAJSON{}
	}
	p.ToolColors[tool] = FromNRGBA(c)
}

// EffectivePenCount returns the configured number of pen tips clamped to [1, 5].
func (p *PaletteConfig) EffectivePenCount() int {
	if p.PenCount < 1 || p.PenCount > 5 {
		return 5
	}
	return p.PenCount
}

// ActivePenSize returns the pixel stroke width of the active pen slot (0..PenCount-1).
func (p *PaletteConfig) ActivePenSize() float64 {
	slot := clampInt(p.ActiveSlot, 0, p.EffectivePenCount()-1)
	sz := p.PenSizes[slot]
	if sz <= 0 {
		return 4
	}
	return float64(sz)
}

// MoveSwatch reorders a swatch from index fromIdx to toIdx.
func (p *PaletteConfig) MoveSwatch(fromIdx, toIdx int) bool {
	if fromIdx < 0 || fromIdx >= len(p.Swatches) || toIdx < 0 || toIdx >= len(p.Swatches) || fromIdx == toIdx {
		return false
	}
	item := p.Swatches[fromIdx]
	rest := append(append([]RGBAJSON{}, p.Swatches[:fromIdx]...), p.Swatches[fromIdx+1:]...)
	out := make([]RGBAJSON, 0, len(p.Swatches))
	out = append(out, rest[:toIdx]...)
	out = append(out, item)
	out = append(out, rest[toIdx:]...)
	p.Swatches = out
	return true
}

// AddSwatch appends a custom color swatch (up to 16 swatches) if not already identical.
func (p *PaletteConfig) AddSwatch(c color.NRGBA) bool {
	if len(p.Swatches) >= 16 {
		return false
	}
	c.A = 255
	for _, s := range p.Swatches {
		if s.R == c.R && s.G == c.G && s.B == c.B {
			return false
		}
	}
	p.Swatches = append(p.Swatches, FromNRGBA(c))
	return true
}

// RemoveSwatch removes the swatch at idx while keeping at least 1 swatch.
func (p *PaletteConfig) RemoveSwatch(idx int) bool {
	if len(p.Swatches) <= 1 || idx < 0 || idx >= len(p.Swatches) {
		return false
	}
	p.Swatches = append(p.Swatches[:idx], p.Swatches[idx+1:]...)
	return true
}

// AdjustOpacity steps OpacityPct by delta clamped to [10, 100].
func (p *PaletteConfig) AdjustOpacity(delta int) int {
	if p.OpacityPct <= 0 {
		p.OpacityPct = 100
	}
	p.OpacityPct = clampInt(p.OpacityPct+delta, 10, 100)
	return p.OpacityPct
}

// ExportPaletteJSON serializes the customizable palette for sharing.
func (p PaletteConfig) ExportPaletteJSON() (string, error) {
	p.Normalize()
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ImportPaletteJSON restores a shared palette configuration.
func ImportPaletteJSON(raw string) (PaletteConfig, error) {
	var cfg PaletteConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return PaletteConfig{}, err
	}
	if len(cfg.Swatches) == 0 {
		return PaletteConfig{}, fmt.Errorf("palette contains no swatches")
	}
	cfg.Normalize()
	return cfg, nil
}

// Document holds a captured base image, its non-destructive annotation list, selection, and undo/redo stacks.
type Document struct {
	Base        *image.NRGBA
	Annotations []Annotation
	SelectedID  int
	NextID      int
	NextStepNum int

	undoStack [][]Annotation
	redoStack [][]Annotation
}

// NewDocument creates an annotation document backed by base.
func NewDocument(base *image.NRGBA) *Document {
	if base == nil {
		base = NewWhiteboard(960, 540, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	}
	return &Document{
		Base:        CloneNRGBA(base),
		NextID:      1,
		NextStepNum: 1,
	}
}

// RefreshBaseImage swaps the underlying screenshot while preserving all existing annotations intact.
func (d *Document) RefreshBaseImage(newBase *image.NRGBA) {
	if newBase == nil {
		return
	}
	d.Base = CloneNRGBA(newBase)
}

func cloneAnnotations(src []Annotation) []Annotation {
	if len(src) == 0 {
		return nil
	}
	out := make([]Annotation, len(src))
	for i, a := range src {
		out[i] = a
		if len(a.Points) > 0 {
			out[i].Points = append([]PointF(nil), a.Points...)
		}
	}
	return out
}

func (d *Document) pushUndo() {
	d.undoStack = append(d.undoStack, cloneAnnotations(d.Annotations))
	if len(d.undoStack) > 100 {
		d.undoStack = d.undoStack[len(d.undoStack)-100:]
	}
	d.redoStack = nil
}

// Add appends a new annotation, assigns an ID (and step number for ToolNumber), and records undo history.
func (d *Document) Add(a Annotation) Annotation {
	d.pushUndo()
	a.ID = d.NextID
	d.NextID++
	if a.Tool == ToolNumber && a.StepNumber <= 0 {
		a.StepNumber = d.NextStepNum
		d.NextStepNum++
	}
	if a.StrokeWidth <= 0 {
		a.StrokeWidth = 3
	}
	if a.MosaicSize <= 0 {
		a.MosaicSize = 10
	}
	if a.BlurRadius <= 0 {
		a.BlurRadius = 6
	}
	if a.MagnifyZoom <= 1 {
		a.MagnifyZoom = 2.0
	}
	if a.FontScale <= 0 {
		a.FontScale = 2
	}
	if a.Pattern == "" {
		a.Pattern = PatternSolid
	}
	if a.ArrowStyle == "" {
		a.ArrowStyle = ArrowClassic
	}
	if a.ArrowDirection == "" {
		a.ArrowDirection = ArrowForward
	}
	if a.BrushShape == "" {
		switch a.Tool {
		case ToolMarker, ToolMosaic, ToolBlur, ToolEraser:
			a.BrushShape = BrushFreehand
		default:
			a.BrushShape = BrushRect
		}
	}
	d.Annotations = append(d.Annotations, a)
	d.SelectedID = a.ID
	return a
}

// BeginEdit snapshots the current document once at the start of an interactive drag/resize/rotate gesture.
func (d *Document) BeginEdit() {
	d.pushUndo()
}

// Update replaces an existing annotation by ID for re-editing, moving, resizing, or rotating.
func (d *Document) Update(updated Annotation) bool {
	for i := range d.Annotations {
		if d.Annotations[i].ID == updated.ID {
			d.pushUndo()
			d.Annotations[i] = updated
			return true
		}
	}
	return false
}

// MoveBy shifts the selected annotation by (dx, dy) in image space.
func (d *Document) MoveBy(id int, dx, dy float64) bool {
	for i := range d.Annotations {
		if d.Annotations[i].ID == id {
			d.pushUndo()
			return d.MoveByNoUndo(id, dx, dy)
		}
	}
	return false
}

// MoveByNoUndo shifts an annotation during an active drag after BeginEdit.
func (d *Document) MoveByNoUndo(id int, dx, dy float64) bool {
	for i := range d.Annotations {
		if d.Annotations[i].ID == id {
			d.Annotations[i].X += dx
			d.Annotations[i].Y += dy
			for j := range d.Annotations[i].Points {
				d.Annotations[i].Points[j].X += dx
				d.Annotations[i].Points[j].Y += dy
			}
			return true
		}
	}
	return false
}

// Resize updates the bounding box of an existing annotation (scaling polyline points proportionally if present).
func (d *Document) Resize(id int, x, y, w, h float64) bool {
	for i := range d.Annotations {
		if d.Annotations[i].ID == id {
			d.pushUndo()
			return d.ResizeNoUndo(id, x, y, w, h)
		}
	}
	return false
}

// ResizeNoUndo updates bounding box during an active resize gesture after BeginEdit.
func (d *Document) ResizeNoUndo(id int, x, y, w, h float64) bool {
	for i := range d.Annotations {
		if d.Annotations[i].ID == id {
			a := &d.Annotations[i]
			oldX0, oldY0, oldX1, oldY1 := AnnotationBounds(*a)
			oldW, oldH := oldX1-oldX0, oldY1-oldY0
			if len(a.Points) >= 2 && oldW > 1 && oldH > 1 {
				for j := range a.Points {
					tx := (a.Points[j].X - oldX0) / oldW
					ty := (a.Points[j].Y - oldY0) / oldH
					a.Points[j].X = x + tx*w
					a.Points[j].Y = y + ty*h
				}
			}
			a.X, a.Y, a.W, a.H = x, y, w, h
			return true
		}
	}
	return false
}

// SetEndpointNoUndo moves a single endpoint (0 = start, 1 = end) of a Line or Arrow annotation.
func (d *Document) SetEndpointNoUndo(id, idx int, pt PointF) bool {
	for i := range d.Annotations {
		if d.Annotations[i].ID == id {
			a := &d.Annotations[i]
			if len(a.Points) < 2 {
				a.Points = []PointF{{X: a.X, Y: a.Y}, {X: a.X + a.W, Y: a.Y + a.H}}
			}
			if idx < 0 || idx >= len(a.Points) {
				return false
			}
			a.Points[idx] = pt
			a.X = a.Points[0].X
			a.Y = a.Points[0].Y
			a.W = a.Points[len(a.Points)-1].X - a.Points[0].X
			a.H = a.Points[len(a.Points)-1].Y - a.Points[0].Y
			return true
		}
	}
	return false
}

// PanMagnifyNoUndo shifts the sampled viewport offset of a ToolMagnify annotation during an active pan gesture.
func (d *Document) PanMagnifyNoUndo(id int, dx, dy float64) bool {
	for i := range d.Annotations {
		if d.Annotations[i].ID == id && d.Annotations[i].Tool == ToolMagnify {
			d.Annotations[i].MagnifyOffsetX += dx
			d.Annotations[i].MagnifyOffsetY += dy
			return true
		}
	}
	return false
}

// RotateBy rotates a non-line annotation by deltaDeg degrees.
func (d *Document) RotateBy(id int, deltaDeg float64) bool {
	for i := range d.Annotations {
		if d.Annotations[i].ID == id {
			if !CanRotate(d.Annotations[i].Tool) {
				return false
			}
			d.pushUndo()
			d.Annotations[i].RotationDeg = math.Mod(d.Annotations[i].RotationDeg+deltaDeg, 360)
			return true
		}
	}
	return false
}

// SetRotation sets the absolute rotation angle of a non-line annotation.
func (d *Document) SetRotation(id int, deg float64) bool {
	for i := range d.Annotations {
		if d.Annotations[i].ID == id {
			if !CanRotate(d.Annotations[i].Tool) {
				return false
			}
			d.pushUndo()
			d.Annotations[i].RotationDeg = math.Mod(deg, 360)
			return true
		}
	}
	return false
}

// SetRotationNoUndo updates rotation angle during an active drag after BeginEdit.
func (d *Document) SetRotationNoUndo(id int, deg float64) bool {
	for i := range d.Annotations {
		if d.Annotations[i].ID == id {
			if !CanRotate(d.Annotations[i].Tool) {
				return false
			}
			d.Annotations[i].RotationDeg = math.Mod(deg, 360)
			return true
		}
	}
	return false
}

// Delete removes an annotation by ID.
func (d *Document) Delete(id int) bool {
	for i := range d.Annotations {
		if d.Annotations[i].ID == id {
			d.pushUndo()
			d.Annotations = append(d.Annotations[:i], d.Annotations[i+1:]...)
			if d.SelectedID == id {
				d.SelectedID = 0
			}
			return true
		}
	}
	return false
}

// Clear removes all annotations with full Undo support.
func (d *Document) Clear() {
	if len(d.Annotations) == 0 {
		return
	}
	d.pushUndo()
	d.Annotations = nil
	d.SelectedID = 0
	d.NextStepNum = 1
}

// CanUndo reports whether an undo snapshot exists.
func (d *Document) CanUndo() bool { return len(d.undoStack) > 0 }

// CanRedo reports whether a redo snapshot exists.
func (d *Document) CanRedo() bool { return len(d.redoStack) > 0 }

// Undo reverts the last annotation mutation.
func (d *Document) Undo() bool {
	if len(d.undoStack) == 0 {
		return false
	}
	d.redoStack = append(d.redoStack, cloneAnnotations(d.Annotations))
	d.Annotations = d.undoStack[len(d.undoStack)-1]
	d.undoStack = d.undoStack[:len(d.undoStack)-1]
	if d.Selected() == nil {
		d.SelectedID = 0
	}
	return true
}

// Redo re-applies the last undone annotation mutation.
func (d *Document) Redo() bool {
	if len(d.redoStack) == 0 {
		return false
	}
	d.undoStack = append(d.undoStack, cloneAnnotations(d.Annotations))
	d.Annotations = d.redoStack[len(d.redoStack)-1]
	d.redoStack = d.redoStack[:len(d.redoStack)-1]
	if d.Selected() == nil {
		d.SelectedID = 0
	}
	return true
}

// Selected returns a pointer to the currently selected annotation, or nil.
func (d *Document) Selected() *Annotation {
	for i := range d.Annotations {
		if d.Annotations[i].ID == d.SelectedID {
			return &d.Annotations[i]
		}
	}
	return nil
}

// AnnotationBounds returns the unrotated axis-aligned bounding box (x0, y0, x1, y1) of a in image space.
func AnnotationBounds(a Annotation) (float64, float64, float64, float64) {
	if len(a.Points) >= 2 {
		minX, minY := a.Points[0].X, a.Points[0].Y
		maxX, maxY := minX, minY
		for _, pt := range a.Points[1:] {
			if pt.X < minX {
				minX = pt.X
			}
			if pt.Y < minY {
				minY = pt.Y
			}
			if pt.X > maxX {
				maxX = pt.X
			}
			if pt.Y > maxY {
				maxY = pt.Y
			}
		}
		pad := math.Max(4, a.StrokeWidth*0.5)
		return minX - pad, minY - pad, maxX + pad, maxY + pad
	}
	if a.Tool == ToolNumber {
		r := stepBadgeRadius(a) + 2
		return a.X - r, a.Y - r, a.X + r, a.Y + r
	}
	if a.Tool == ToolText {
		tw, th := measureRichTextForAnnotation(a)
		return a.X, a.Y, a.X + float64(tw), a.Y + float64(th)
	}
	return normBox(a.X, a.Y, a.W, a.H)
}

// HitTest finds the topmost annotation near point (px, py) for free selection and re-editing.
func (d *Document) HitTest(px, py float64) int {
	const tol = 8.0
	for i := len(d.Annotations) - 1; i >= 0; i-- {
		a := d.Annotations[i]
		if hitAnnotation(a, px, py, tol) {
			return a.ID
		}
	}
	return 0
}

func hitAnnotation(a Annotation, px, py, tol float64) bool {
	if len(a.Points) >= 2 && (a.Tool == ToolLine || a.Tool == ToolPolyline || a.Tool == ToolArrow || a.Tool == ToolPencil || a.BrushShape == BrushFreehand) {
		for i := 0; i < len(a.Points)-1; i++ {
			if distPointToSegment(px, py, a.Points[i].X, a.Points[i].Y, a.Points[i+1].X, a.Points[i+1].Y) <= tol+a.StrokeWidth*0.5 {
				return true
			}
		}
		return false
	}
	if a.Tool == ToolNumber {
		r := stepBadgeRadius(a)
		return math.Hypot(px-a.X, py-a.Y) <= r+tol
	}
	x0, y0, x1, y1 := AnnotationBounds(a)
	if a.RotationDeg != 0 {
		cx, cy := (x0+x1)*0.5, (y0+y1)*0.5
		rad := -a.RotationDeg * math.Pi / 180.0
		cos, sin := math.Cos(rad), math.Sin(rad)
		dx, dy := px-cx, py-cy
		px = cx + dx*cos - dy*sin
		py = cy + dx*sin + dy*cos
	}
	return px >= x0-tol && px <= x1+tol && py >= y0-tol && py <= y1+tol
}

func normBox(x, y, w, h float64) (float64, float64, float64, float64) {
	x0, x1 := x, x+w
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	y0, y1 := y, y+h
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	return x0, y0, x1, y1
}

func distPointToSegment(px, py, x1, y1, x2, y2 float64) float64 {
	dx, dy := x2-x1, y2-y1
	lenSq := dx*dx + dy*dy
	if lenSq < 1e-6 {
		return math.Hypot(px-x1, py-y1)
	}
	t := clamp01(((px-x1)*dx + (py-y1)*dy) / lenSq)
	projX := x1 + t*dx
	projY := y1 + t*dy
	return math.Hypot(px-projX, py-projY)
}
