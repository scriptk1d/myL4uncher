package screenrec

import (
	"image"
	"sync"

	"github.com/scriptk1d/myL4uncher/pkg/screencap"
)

// LiveAnnotationLayer stores resolution-independent normalized ([0..1]) annotations
// drawn during an active screen recording session and composites them onto frames in real time.
type LiveAnnotationLayer struct {
	mu         sync.RWMutex
	visible    bool
	items      []screencap.Annotation
	undoStack  [][]screencap.Annotation
	redoStack  [][]screencap.Annotation
	nextID     int
	nextNumber int
	onChange   func()
}

// NewLiveAnnotationLayer creates an empty, visible live recording annotation layer.
func NewLiveAnnotationLayer() *LiveAnnotationLayer {
	return &LiveAnnotationLayer{
		visible:    true,
		nextID:     1,
		nextNumber: 1,
	}
}

// SetOnChange registers an optional callback invoked whenever annotations or visibility change.
func (l *LiveAnnotationLayer) SetOnChange(fn func()) {
	l.mu.Lock()
	l.onChange = fn
	l.mu.Unlock()
}

func (l *LiveAnnotationLayer) notifyLocked() func() {
	return l.onChange
}

func cloneAnns(src []screencap.Annotation) []screencap.Annotation {
	out := make([]screencap.Annotation, len(src))
	for i, a := range src {
		cp := a
		if len(a.Points) > 0 {
			cp.Points = append([]screencap.PointF(nil), a.Points...)
		}
		out[i] = cp
	}
	return out
}

func (l *LiveAnnotationLayer) pushUndoLocked() {
	l.undoStack = append(l.undoStack, cloneAnns(l.items))
	if len(l.undoStack) > 80 {
		l.undoStack = l.undoStack[len(l.undoStack)-80:]
	}
	l.redoStack = nil
}

// AddNormalized appends a new annotation whose X, Y, W, H, and Points are normalized to [0..1].
func (l *LiveAnnotationLayer) AddNormalized(ann screencap.Annotation) screencap.Annotation {
	l.mu.Lock()
	l.pushUndoLocked()
	ann.ID = l.nextID
	l.nextID++
	if ann.Tool == screencap.ToolNumber && ann.StepNumber <= 0 {
		ann.StepNumber = l.nextNumber
		l.nextNumber++
	}
	if len(ann.Points) > 0 {
		ann.Points = append([]screencap.PointF(nil), ann.Points...)
	}
	l.items = append(l.items, ann)
	cb := l.notifyLocked()
	l.mu.Unlock()
	if cb != nil {
		cb()
	}
	return ann
}

// Undo reverts the most recent annotation change.
func (l *LiveAnnotationLayer) Undo() bool {
	l.mu.Lock()
	if len(l.undoStack) == 0 {
		l.mu.Unlock()
		return false
	}
	l.redoStack = append(l.redoStack, cloneAnns(l.items))
	l.items = l.undoStack[len(l.undoStack)-1]
	l.undoStack = l.undoStack[:len(l.undoStack)-1]
	cb := l.notifyLocked()
	l.mu.Unlock()
	if cb != nil {
		cb()
	}
	return true
}

// Redo reapplies an undone annotation change.
func (l *LiveAnnotationLayer) Redo() bool {
	l.mu.Lock()
	if len(l.redoStack) == 0 {
		l.mu.Unlock()
		return false
	}
	l.undoStack = append(l.undoStack, cloneAnns(l.items))
	l.items = l.redoStack[len(l.redoStack)-1]
	l.redoStack = l.redoStack[:len(l.redoStack)-1]
	cb := l.notifyLocked()
	l.mu.Unlock()
	if cb != nil {
		cb()
	}
	return true
}

// Clear removes all live annotations (undoable).
func (l *LiveAnnotationLayer) Clear() {
	l.mu.Lock()
	if len(l.items) == 0 {
		l.mu.Unlock()
		return
	}
	l.pushUndoLocked()
	l.items = nil
	l.nextNumber = 1
	cb := l.notifyLocked()
	l.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// ResetNumberCounter resets the next ToolNumber sequence counter back to 1.
func (l *LiveAnnotationLayer) ResetNumberCounter() {
	l.mu.Lock()
	l.nextNumber = 1
	cb := l.notifyLocked()
	l.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// EraseAtNormalized removes the topmost annotation intersecting (nx, ny) within radiusNorm (undoable).
func (l *LiveAnnotationLayer) EraseAtNormalized(nx, ny, radiusNorm float64) bool {
	if radiusNorm < 0.008 {
		radiusNorm = 0.015
	}
	l.mu.Lock()
	hitIdx := -1
	for i := len(l.items) - 1; i >= 0; i-- {
		if normalizedAnnotationHit(l.items[i], nx, ny, radiusNorm) {
			hitIdx = i
			break
		}
	}
	if hitIdx < 0 {
		l.mu.Unlock()
		return false
	}
	l.pushUndoLocked()
	l.items = append(l.items[:hitIdx], l.items[hitIdx+1:]...)
	cb := l.notifyLocked()
	l.mu.Unlock()
	if cb != nil {
		cb()
	}
	return true
}

func normalizedAnnotationHit(a screencap.Annotation, nx, ny, tol float64) bool {
	if len(a.Points) >= 2 {
		for i := 0; i < len(a.Points)-1; i++ {
			if distPointToSegmentNorm(nx, ny, a.Points[i].X, a.Points[i].Y, a.Points[i+1].X, a.Points[i+1].Y) <= tol {
				return true
			}
		}
		return false
	}
	if len(a.Points) == 1 {
		dx, dy := nx-a.Points[0].X, ny-a.Points[0].Y
		return dx*dx+dy*dy <= tol*tol
	}
	if a.Tool == screencap.ToolNumber {
		dx, dy := nx-a.X, ny-a.Y
		r := max(tol*1.6, 0.025)
		return dx*dx+dy*dy <= r*r
	}
	if a.Tool == screencap.ToolText {
		w := max(0.06, float64(len([]rune(a.Text)))*0.012)
		if w > 0.35 {
			w = 0.35
		}
		h := 0.055
		return nx >= a.X-tol && nx <= a.X+w+tol && ny >= a.Y-tol && ny <= a.Y+h+tol
	}
	x0, x1 := min(a.X, a.X+a.W), max(a.X, a.X+a.W)
	y0, y1 := min(a.Y, a.Y+a.H), max(a.Y, a.Y+a.H)
	return nx >= x0-tol && nx <= x1+tol && ny >= y0-tol && ny <= y1+tol
}

func distPointToSegmentNorm(px, py, x0, y0, x1, y1 float64) float64 {
	dx, dy := x1-x0, y1-y0
	l2 := dx*dx + dy*dy
	if l2 <= 1e-12 {
		ex, ey := px-x0, py-y0
		return sqrtNorm(ex*ex + ey*ey)
	}
	t := ((px-x0)*dx + (py-y0)*dy) / l2
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	cx, cy := x0+t*dx, y0+t*dy
	ex, ey := px-cx, py-cy
	return sqrtNorm(ex*ex + ey*ey)
}

func sqrtNorm(v float64) float64 {
	if v <= 0 {
		return 0
	}
	z := v
	for i := 0; i < 8; i++ {
		z = 0.5 * (z + v/z)
	}
	return z
}

// SetVisible toggles whether annotations are composited onto recorded frames and overlays.
func (l *LiveAnnotationLayer) SetVisible(v bool) {
	l.mu.Lock()
	l.visible = v
	cb := l.notifyLocked()
	l.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// Visible reports whether live annotations are currently shown.
func (l *LiveAnnotationLayer) Visible() bool {
	l.mu.RLock()
	v := l.visible
	l.mu.RUnlock()
	return v
}

// Count returns the number of active live annotations.
func (l *LiveAnnotationLayer) Count() int {
	l.mu.RLock()
	n := len(l.items)
	l.mu.RUnlock()
	return n
}

// CanUndo reports whether Undo is available.
func (l *LiveAnnotationLayer) CanUndo() bool {
	l.mu.RLock()
	ok := len(l.undoStack) > 0
	l.mu.RUnlock()
	return ok
}

// Snapshot returns a thread-safe cloned copy of all normalized annotations and visibility flags.
func (l *LiveAnnotationLayer) Snapshot() (items []screencap.Annotation, visible bool, canUndo bool) {
	if l == nil {
		return nil, false, false
	}
	l.mu.RLock()
	items = cloneAnns(l.items)
	visible = l.visible
	canUndo = len(l.undoStack) > 0
	l.mu.RUnlock()
	return items, visible, canUndo
}

// ReplaceState replaces the mirrored annotation snapshot without invoking onChange,
// used to synchronize state from an isolated recording worker process.
func (l *LiveAnnotationLayer) ReplaceState(items []screencap.Annotation, visible bool, canUndo bool) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.items = cloneAnns(items)
	l.visible = visible
	if canUndo && len(l.undoStack) == 0 {
		l.undoStack = [][]screencap.Annotation{nil}
	} else if !canUndo {
		l.undoStack = nil
	}
	maxID := 0
	maxNum := 0
	for _, it := range l.items {
		if it.ID > maxID {
			maxID = it.ID
		}
		if it.StepNumber > maxNum {
			maxNum = it.StepNumber
		}
	}
	l.nextID = maxID + 1
	l.nextNumber = maxNum + 1
	l.mu.Unlock()
}

// ScaleNormalizedAnnotation converts a resolution-independent [0..1] live recording annotation
// into concrete pixel coordinates for an image of size (fw, fh), normalizing brush shape and defaults.
func ScaleNormalizedAnnotation(norm screencap.Annotation, fw, fh float64) screencap.Annotation {
	scaled := norm
	scaled.X = norm.X * fw
	scaled.Y = norm.Y * fh
	scaled.W = norm.W * fw
	scaled.H = norm.H * fh
	if len(norm.Points) > 0 {
		pts := make([]screencap.PointF, len(norm.Points))
		for i, pt := range norm.Points {
			pts[i] = screencap.PointF{X: pt.X * fw, Y: pt.Y * fh}
		}
		scaled.Points = pts
	}
	if scaled.StrokeWidth <= 0 {
		scaled.StrokeWidth = max(2, fw*0.004)
	}
	switch scaled.Tool {
	case screencap.ToolMosaic:
		if scaled.MosaicSize <= 0 {
			scaled.MosaicSize = 14
		}
		if scaled.BrushShape == screencap.BrushFreehand && len(scaled.Points) == 0 {
			scaled.BrushShape = screencap.BrushRect
		} else if scaled.BrushShape == "" {
			scaled.BrushShape = screencap.BrushRect
		}
	case screencap.ToolBlur:
		if scaled.BlurRadius <= 0 {
			scaled.BlurRadius = 8
		}
		if scaled.BrushShape == screencap.BrushFreehand && len(scaled.Points) == 0 {
			scaled.BrushShape = screencap.BrushRect
		} else if scaled.BrushShape == "" {
			scaled.BrushShape = screencap.BrushRect
		}
	case screencap.ToolMarker:
		if scaled.BrushShape == screencap.BrushFreehand && len(scaled.Points) == 0 {
			scaled.BrushShape = screencap.BrushRect
		}
	case screencap.ToolMagnify:
		if scaled.MagnifyZoom < 1.15 {
			scaled.MagnifyZoom = 2.2
		}
		if scaled.BrushShape == "" {
			scaled.BrushShape = screencap.BrushEllipse
		}
	case screencap.ToolText:
		if scaled.FontSizePx <= 0 {
			scaled.FontSizePx = 22
		}
	}
	return scaled
}

// CompositeOnto renders all active live annotations onto a copy of frame.
func (l *LiveAnnotationLayer) CompositeOnto(frame *image.NRGBA) (out *image.NRGBA) {
	if frame == nil || l == nil {
		return frame
	}
	out = frame
	defer func() {
		if recover() != nil {
			out = frame
		}
	}()
	l.mu.RLock()
	if !l.visible || len(l.items) == 0 {
		l.mu.RUnlock()
		return frame
	}
	snapshot := cloneAnns(l.items)
	l.mu.RUnlock()

	fw := float64(frame.Bounds().Dx())
	fh := float64(frame.Bounds().Dy())
	if fw <= 0 || fh <= 0 {
		return frame
	}

	doc := screencap.NewDocument(frame)
	for _, norm := range snapshot {
		doc.Annotations = append(doc.Annotations, ScaleNormalizedAnnotation(norm, fw, fh))
	}
	return doc.Render()
}
