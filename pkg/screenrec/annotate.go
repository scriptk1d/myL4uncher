package screenrec

import (
	"image"
	"sync"

	"github.com/scriptk1d/myL4uncher/pkg/screencap"
)

// LiveAnnotationLayer stores resolution-independent normalized ([0..1]) annotations
// drawn during an active screen recording session and composites them onto frames in real time.
type LiveAnnotationLayer struct {
	mu          sync.RWMutex
	visible     bool
	items       []screencap.Annotation
	undoStack   [][]screencap.Annotation
	redoStack   [][]screencap.Annotation
	nextID      int
	nextNumber  int
	onChange    func()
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
		doc.Annotations = append(doc.Annotations, scaled)
	}
	return doc.Render()
}
