package uikit

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	"github.com/scriptk1d/myL4uncher/pkg/screenrec"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

type cachedEffectPatch struct {
	key  string
	bmp  *ui.Bitmap
	rect ui.Rect
}

// RecDrawCache caches rasterized transparent effect patches (Mosaic, Blur, freehand Eraser)
// sampled from the immutable base image so committed annotations blit on GPU at zero CPU cost per repaint.
// Existing GPU texture handles are reused in place via Bitmap.Update whenever dimensions match.
type RecDrawCache struct {
	mu              sync.Mutex
	bgPtr           *image.NRGBA
	entries         map[int]cachedEffectPatch
	previewKey      string
	previewBmp      *ui.Bitmap
	previewRect     ui.Rect
	lastPreviewTime time.Time
}

// NewRecDrawCache creates an empty GPU effect patch cache for a screenshot or live recording surface.
func NewRecDrawCache() *RecDrawCache {
	return &RecDrawCache{
		entries: make(map[int]cachedEffectPatch),
	}
}

// Invalidate drops all cached GPU effect patches (e.g. when the base capture or desktop snapshot is refreshed).
func (c *RecDrawCache) Invalidate() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.bgPtr = nil
	c.entries = make(map[int]cachedEffectPatch)
	c.previewKey = ""
	c.previewBmp = nil
	c.previewRect = ui.Rect{}
	c.mu.Unlock()
}

// Evict removes a single cached annotation patch (e.g. after deleting an annotation).
func (c *RecDrawCache) Evict(annID int) {
	if c == nil || annID <= 0 {
		return
	}
	c.mu.Lock()
	delete(c.entries, annID)
	c.mu.Unlock()
}

func effectCacheKey(a screencap.Annotation, r ui.Rect) string {
	nPts := len(a.Points)
	var firstX, firstY, lastX, lastY float64
	if nPts > 0 {
		firstX, firstY = a.Points[0].X, a.Points[0].Y
		lastX, lastY = a.Points[nPts-1].X, a.Points[nPts-1].Y
	}
	return fmt.Sprintf("%d:%s:%s:%.2f,%.2f,%.2f,%.2f:%.1f:%d:%.1f,%.1f:%.1f,%.1f:%d:%d:%.1f:%.2f:%.1f,%.1f:%.0f,%.0f",
		a.ID, a.Tool, a.BrushShape, a.X, a.Y, a.W, a.H, a.RotationDeg,
		nPts, firstX, firstY, lastX, lastY,
		a.MosaicSize, a.BlurRadius, a.StrokeWidth, a.MagnifyZoom,
		a.MagnifyOffsetX, a.MagnifyOffsetY, r.W, r.H)
}

func uploadOrReuseBitmap(prev *ui.Bitmap, img *image.NRGBA) *ui.Bitmap {
	if img == nil {
		return nil
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if prev != nil {
		pw, ph := prev.Size()
		if pw == w && ph == h {
			prev.Update(img)
			return prev
		}
	}
	return ui.NewBitmap(img)
}

func (c *RecDrawCache) getOrBuildImageSpace(bg *image.NRGBA, r ui.Rect, aImg screencap.Annotation, isPreview bool) (*ui.Bitmap, ui.Rect) {
	if bg == nil {
		return nil, ui.Rect{}
	}
	bw := float64(bg.Bounds().Dx())
	bh := float64(bg.Bounds().Dy())
	if bw <= 0 || bh <= 0 {
		return nil, ui.Rect{}
	}
	key := effectCacheKey(aImg, r)

	var reusableBmp *ui.Bitmap
	if c != nil {
		c.mu.Lock()
		if c.bgPtr != bg {
			c.bgPtr = bg
			c.entries = make(map[int]cachedEffectPatch)
			c.previewKey = ""
			c.previewBmp = nil
		}
		if isPreview {
			if c.previewKey == key && c.previewBmp != nil {
				bmp, pr := c.previewBmp, c.previewRect
				c.mu.Unlock()
				return bmp, pr
			}
			// Throttle live preview patch rebuilds to ~30fps so freehand brushing stays ultra-responsive.
			if c.previewBmp != nil && time.Since(c.lastPreviewTime) < 30*time.Millisecond {
				bmp, pr := c.previewBmp, c.previewRect
				c.mu.Unlock()
				return bmp, pr
			}
			reusableBmp = c.previewBmp
		} else if aImg.ID > 0 {
			if ent, ok := c.entries[aImg.ID]; ok {
				if ent.key == key && ent.bmp != nil {
					c.mu.Unlock()
					return ent.bmp, ent.rect
				}
				reusableBmp = ent.bmp
			}
		}
		c.mu.Unlock()
	}

	patchImg, patchBounds := screencap.RenderEffectPatchTransparent(bg, aImg, isPreview)
	if patchImg == nil || patchBounds.Empty() {
		return nil, ui.Rect{}
	}
	bmp := uploadOrReuseBitmap(reusableBmp, patchImg)
	dst := ui.Rect{
		X: r.X + float32(float64(patchBounds.Min.X-bg.Bounds().Min.X)/bw)*r.W,
		Y: r.Y + float32(float64(patchBounds.Min.Y-bg.Bounds().Min.Y)/bh)*r.H,
		W: float32(float64(patchBounds.Dx())/bw) * r.W,
		H: float32(float64(patchBounds.Dy())/bh) * r.H,
	}

	if c != nil {
		c.mu.Lock()
		if c.bgPtr == bg {
			if isPreview {
				c.previewKey = key
				c.previewBmp = bmp
				c.previewRect = dst
				c.lastPreviewTime = time.Now()
			} else if aImg.ID > 0 {
				if len(c.entries) > 128 {
					c.entries = make(map[int]cachedEffectPatch)
				}
				c.entries[aImg.ID] = cachedEffectPatch{key: key, bmp: bmp, rect: dst}
			}
		}
		c.mu.Unlock()
	}
	return bmp, dst
}

func normalizedToImageSpace(a screencap.Annotation, bw, bh float64, r ui.Rect) screencap.Annotation {
	scaled := screenrec.ScaleNormalizedAnnotation(a, bw, bh)
	scaleX := bw / float64(max(1, r.W))
	if scaleX > 0.25 && scaleX < 8.0 {
		scaled.StrokeWidth *= scaleX
		if scaled.CornerRadius > 0 {
			scaled.CornerRadius *= scaleX
		}
		if scaled.FontSizePx > 0 {
			scaled.FontSizePx *= scaleX
		}
		if scaled.OutlineWidth > 0 {
			scaled.OutlineWidth *= scaleX
		}
		if scaled.MosaicSize > 0 {
			scaled.MosaicSize = max(4, int(math.Round(float64(scaled.MosaicSize)*scaleX)))
		}
		if scaled.BlurRadius > 0 {
			scaled.BlurRadius = max(2, int(math.Round(float64(scaled.BlurRadius)*scaleX)))
		}
	}
	return scaled
}

// DrawDocumentAnnotationsGPU composites image-space screenshot annotations directly onto the
// GPU-accelerated Painter layer on top of baseBmp, avoiding full-screen CPU rendering and texture re-uploads.
func DrawDocumentAnnotationsGPU(
	p *ui.Painter,
	r ui.Rect,
	baseImg *image.NRGBA,
	baseBmp *ui.Bitmap,
	cache *RecDrawCache,
	items []screencap.Annotation,
) {
	if p == nil || r.W <= 0 || r.H <= 0 || len(items) == 0 {
		return
	}
	var bw, bh float64
	if baseImg != nil {
		bw = float64(baseImg.Bounds().Dx())
		bh = float64(baseImg.Bounds().Dy())
	} else if baseBmp != nil {
		w, h := baseBmp.Size()
		bw, bh = float64(w), float64(h)
	}
	if bw <= 0 || bh <= 0 {
		return
	}
	for _, a := range items {
		drawAnnotationImageSpaceGPU(p, r, bw, bh, baseImg, baseBmp, cache, a, false)
	}
}

// DrawNormalizedAnnotations renders normalized ([0..1]) live recording annotations directly
// via ui.Painter vector primitives with zero per-frame bitmap or GPU texture allocation.
func DrawNormalizedAnnotations(
	p *ui.Painter,
	r ui.Rect,
	items []screencap.Annotation,
	visible bool,
	dragging bool,
	activeTool screencap.ToolKind,
	activeCol color.NRGBA,
	dragStart, dragCurr screencap.PointF,
	dragPts []screencap.PointF,
) {
	var preview *screencap.Annotation
	if dragging {
		ann := screencap.Annotation{
			Tool:           activeTool,
			X:              dragStart.X,
			Y:              dragStart.Y,
			W:              dragCurr.X - dragStart.X,
			H:              dragCurr.Y - dragStart.Y,
			Color:          screencap.FromNRGBA(activeCol),
			StrokeWidth:    3.5,
			ArrowStyle:     screencap.ArrowClassic,
			ArrowDirection: screencap.ArrowForward,
		}
		if activeTool == screencap.ToolArrow || activeTool == screencap.ToolLine {
			ann.Points = []screencap.PointF{dragStart, dragCurr}
		} else if activeTool == screencap.ToolPencil || activeTool == screencap.ToolMarker {
			ann.Points = dragPts
		}
		preview = &ann
	}
	DrawNormalizedAnnotationsWithPreview(p, r, items, visible, preview)
}

// DrawNormalizedAnnotationsWithPreview renders all committed normalized annotations plus an optional
// fully styled live preview annotation (preserving stroke width, fill, pattern, arrow style, and number style).
func DrawNormalizedAnnotationsWithPreview(
	p *ui.Painter,
	r ui.Rect,
	items []screencap.Annotation,
	visible bool,
	preview *screencap.Annotation,
) {
	DrawNormalizedAnnotationsWithGPU(p, r, nil, nil, nil, items, visible, preview)
}

// DrawNormalizedAnnotationsWithBackdrop renders live recording annotations while reusing the
// screenshot pixel-effect engine (Mosaic, Blur, Magnify) against desktop snapshot bgSnap.
func DrawNormalizedAnnotationsWithBackdrop(
	p *ui.Painter,
	r ui.Rect,
	bgSnap *image.NRGBA,
	cache *RecDrawCache,
	items []screencap.Annotation,
	visible bool,
	preview *screencap.Annotation,
) {
	DrawNormalizedAnnotationsWithGPU(p, r, bgSnap, nil, cache, items, visible, preview)
}

// DrawNormalizedAnnotationsWithGPU renders normalized live recording annotations with full GPU acceleration,
// using bgBmp for zero-CPU GPU hardware magnifier zoom/pan and cached GPU effect textures for mosaic/blur.
func DrawNormalizedAnnotationsWithGPU(
	p *ui.Painter,
	r ui.Rect,
	bgSnap *image.NRGBA,
	bgBmp *ui.Bitmap,
	cache *RecDrawCache,
	items []screencap.Annotation,
	visible bool,
	preview *screencap.Annotation,
) {
	if p == nil || r.W <= 0 || r.H <= 0 {
		return
	}
	bw, bh := float64(r.W), float64(r.H)
	if bgSnap != nil && bgSnap.Bounds().Dx() > 0 && bgSnap.Bounds().Dy() > 0 {
		bw = float64(bgSnap.Bounds().Dx())
		bh = float64(bgSnap.Bounds().Dy())
	} else if bgBmp != nil {
		w, h := bgBmp.Size()
		if w > 0 && h > 0 {
			bw, bh = float64(w), float64(h)
		}
	}
	if visible {
		for _, a := range items {
			aImg := normalizedToImageSpace(a, bw, bh, r)
			drawAnnotationImageSpaceGPU(p, r, bw, bh, bgSnap, bgBmp, cache, aImg, false)
		}
	}
	if preview != nil {
		pImg := normalizedToImageSpace(*preview, bw, bh, r)
		drawAnnotationImageSpaceGPU(p, r, bw, bh, bgSnap, bgBmp, cache, pImg, true)
	}
}

func applyNormDash(path *ui.Path, pat screencap.StrokePattern, sw float32) {
	switch pat {
	case screencap.PatternDashed:
		path.Dash(0, max(6, sw*3.2), max(4, sw*2.2))
	case screencap.PatternDotted:
		path.Dash(0, max(1.5, sw*0.9), max(4, sw*2.2))
	}
}

func withGPURotation(p *ui.Painter, deg float64, cx, cy float32, fn func()) {
	if math.Abs(deg) > 0.05 {
		p.Transform(ui.Rotation(float32(deg)).Around(cx, cy), fn)
		return
	}
	fn()
}

func buildEllipsePath(cx, cy, radX, radY float32) ui.Path {
	const segs = 48
	var path ui.Path
	for i := 0; i <= segs; i++ {
		ang := 2 * math.Pi * float64(i) / float64(segs)
		px := cx + float32(math.Cos(ang))*radX
		py := cy + float32(math.Sin(ang))*radY
		if i == 0 {
			path.MoveTo(px, py)
		} else {
			path.LineTo(px, py)
		}
	}
	path.Close()
	return path
}

func buildRotatedRectPath(box ui.Rect, deg float64) ui.Path {
	cx := box.X + box.W*0.5
	cy := box.Y + box.H*0.5
	hw := box.W * 0.5
	hh := box.H * 0.5
	rad := deg * math.Pi / 180.0
	cosA, sinA := float32(math.Cos(rad)), float32(math.Sin(rad))
	corners := [4][2]float32{
		{-hw, -hh},
		{hw, -hh},
		{hw, hh},
		{-hw, hh},
	}
	var path ui.Path
	for i, pt := range corners {
		rx := cx + pt[0]*cosA - pt[1]*sinA
		ry := cy + pt[0]*sinA + pt[1]*cosA
		if i == 0 {
			path.MoveTo(rx, ry)
		} else {
			path.LineTo(rx, ry)
		}
	}
	path.Close()
	return path
}

func buildRotatedEllipsePath(cx, cy, radX, radY float32, deg float64) ui.Path {
	const segs = 48
	rad := deg * math.Pi / 180.0
	cosA, sinA := float32(math.Cos(rad)), float32(math.Sin(rad))
	var path ui.Path
	for i := 0; i <= segs; i++ {
		ang := 2 * math.Pi * float64(i) / float64(segs)
		lx := float32(math.Cos(ang)) * radX
		ly := float32(math.Sin(ang)) * radY
		px := cx + lx*cosA - ly*sinA
		py := cy + lx*sinA + ly*cosA
		if i == 0 {
			path.MoveTo(px, py)
		} else {
			path.LineTo(px, py)
		}
	}
	path.Close()
	return path
}

func drawNormArrowHead(p *ui.Painter, tipX, tipY, ang float64, headLen, strokeW float32, st screencap.ArrowStyle, col s.Color) {
	hl := float64(headLen)
	halfW := hl * 0.44
	bx := tipX - hl*math.Cos(ang)
	by := tipY - hl*math.Sin(ang)
	nx := -math.Sin(ang)
	ny := math.Cos(ang)

	switch st {
	case screencap.ArrowOpen:
		var wing ui.Path
		wing.MoveTo(float32(bx+nx*halfW), float32(by+ny*halfW))
		wing.LineTo(float32(tipX), float32(tipY))
		wing.LineTo(float32(bx-nx*halfW), float32(by-ny*halfW))
		p.StrokePath(&wing, max(1.5, strokeW), col)
	case screencap.ArrowDiamond:
		midX := tipX - hl*0.5*math.Cos(ang)
		midY := tipY - hl*0.5*math.Sin(ang)
		var tri ui.Path
		tri.MoveTo(float32(tipX), float32(tipY))
		tri.LineTo(float32(midX+nx*halfW*0.85), float32(midY+ny*halfW*0.85))
		tri.LineTo(float32(bx), float32(by))
		tri.LineTo(float32(midX-nx*halfW*0.85), float32(midY-ny*halfW*0.85))
		tri.Close()
		p.FillPath(&tri, col)
	case screencap.ArrowCircle:
		var circ ui.Path
		circ.Circle(float32(tipX-hl*0.35*math.Cos(ang)), float32(tipY-hl*0.35*math.Sin(ang)), float32(hl*0.38))
		p.FillPath(&circ, col)
	case screencap.ArrowHollow:
		var tri ui.Path
		tri.MoveTo(float32(tipX), float32(tipY))
		tri.LineTo(float32(bx+nx*halfW), float32(by+ny*halfW))
		tri.LineTo(float32(bx-nx*halfW), float32(by-ny*halfW))
		tri.Close()
		p.StrokePath(&tri, max(1.5, strokeW*0.85), col)
	case screencap.ArrowStealth:
		notchX := tipX - hl*0.72*math.Cos(ang)
		notchY := tipY - hl*0.72*math.Sin(ang)
		var tri ui.Path
		tri.MoveTo(float32(tipX), float32(tipY))
		tri.LineTo(float32(bx+nx*halfW), float32(by+ny*halfW))
		tri.LineTo(float32(notchX), float32(notchY))
		tri.LineTo(float32(bx-nx*halfW), float32(by-ny*halfW))
		tri.Close()
		p.FillPath(&tri, col)
	case screencap.ArrowBlock:
		var tri ui.Path
		tri.MoveTo(float32(tipX), float32(tipY))
		tri.LineTo(float32(bx+nx*halfW*1.18), float32(by+ny*halfW*1.18))
		tri.LineTo(float32(bx-nx*halfW*1.18), float32(by-ny*halfW*1.18))
		tri.Close()
		p.FillPath(&tri, col)
	default:
		var tri ui.Path
		tri.MoveTo(float32(tipX), float32(tipY))
		tri.LineTo(float32(bx+nx*halfW), float32(by+ny*halfW))
		tri.LineTo(float32(bx-nx*halfW), float32(by-ny*halfW))
		tri.Close()
		p.FillPath(&tri, col)
	}
}

func drawMagnifyHardwareGPU(
	p *ui.Painter,
	r ui.Rect,
	bw, bh float64,
	baseBmp *ui.Bitmap,
	a screencap.Annotation,
	box ui.Rect,
	sw float32,
	col s.Color,
) bool {
	if baseBmp == nil || box.W < 4 || box.H < 4 {
		return false
	}
	bmpW, bmpH := baseBmp.Size()
	if bmpW <= 0 || bmpH <= 0 {
		return false
	}
	x0, y0 := min(a.X, a.X+a.W), min(a.Y, a.Y+a.H)
	x1, y1 := max(a.X, a.X+a.W), max(a.Y, a.Y+a.H)
	cx, cy := (x0+x1)*0.5, (y0+y1)*0.5
	hw, hh := (x1-x0)*0.5, (y1-y0)*0.5
	if hw < 2 || hh < 2 {
		return false
	}
	zoom := a.MagnifyZoom
	if zoom < 1.15 {
		zoom = 2.0
	}
	if zoom > 10.0 {
		zoom = 10.0
	}
	// Map image-pixel source rect into bitmap pixel coordinates (handles DPR-matched or scaled bitmaps).
	sxMul := float64(bmpW) / bw
	syMul := float64(bmpH) / bh
	srcCX := (cx + a.MagnifyOffsetX) * sxMul
	srcCY := (cy + a.MagnifyOffsetY) * syMul
	srcHW := (hw / zoom) * sxMul
	srcHH := (hh / zoom) * syMul

	sx0, sy0 := srcCX-srcHW, srcCY-srcHH
	sx1, sy1 := srcCX+srcHW, srcCY+srcHH
	fullSrcW := sx1 - sx0
	fullSrcH := sy1 - sy0
	if fullSrcW <= 0 || fullSrcH <= 0 {
		return false
	}

	// Clamp source rectangle cleanly inside bitmap bounds and adjust dst proportionally.
	csx0 := max(0.0, sx0)
	csy0 := max(0.0, sy0)
	csx1 := min(float64(bmpW), sx1)
	csy1 := min(float64(bmpH), sy1)

	boxCX := box.X + box.W*0.5
	boxCY := box.Y + box.H*0.5
	rimW := max(float32(2.0), sw)

	drawClippedImage := func() {
		p.Fill(box, s.RGB(18, 20, 28), 0)
		if csx1 > csx0 && csy1 > csy0 {
			u0 := float32((csx0 - sx0) / fullSrcW)
			v0 := float32((csy0 - sy0) / fullSrcH)
			u1 := float32((csx1 - sx0) / fullSrcW)
			v1 := float32((csy1 - sy0) / fullSrcH)
			srcR := ui.Rect{
				X: float32(csx0),
				Y: float32(csy0),
				W: float32(csx1 - csx0),
				H: float32(csy1 - csy0),
			}
			dstR := ui.Rect{
				X: box.X + u0*box.W,
				Y: box.Y + v0*box.H,
				W: (u1 - u0) * box.W,
				H: (v1 - v0) * box.H,
			}
			p.ImageRegion(baseBmp, srcR, dstR)
		}
	}

	withGPURotation(p, a.RotationDeg, boxCX, boxCY, func() {
		if a.BrushShape == screencap.BrushEllipse {
			ep := buildEllipsePath(boxCX, boxCY, box.W*0.5, box.H*0.5)
			p.ClipPath(&ep, drawClippedImage)
			p.StrokePath(&ep, rimW, col)
		} else {
			p.Clip(box, 0, drawClippedImage)
			p.Border(box, col, rimW, 0)
		}
	})
	return true
}

func drawAnnotationImageSpaceGPU(
	p *ui.Painter,
	r ui.Rect,
	bw, bh float64,
	bgSnap *image.NRGBA,
	bgBmp *ui.Bitmap,
	cache *RecDrawCache,
	a screencap.Annotation,
	isPreview bool,
) {
	c := a.Color.ToNRGBA()
	if c.A == 0 {
		c.A = 255
	}
	alpha := float32(c.A) / 255.0
	col := s.RGBA(c.R, c.G, c.B, alpha)

	dipScaleX := float32(r.W) / float32(bw)
	dipScaleY := float32(r.H) / float32(bh)
	sw := float32(a.StrokeWidth) * dipScaleX
	if sw < 1.0 {
		sw = 2.5
	}

	toX := func(ix float64) float32 { return r.X + float32(ix)*dipScaleX }
	toY := func(iy float64) float32 { return r.Y + float32(iy)*dipScaleY }

	normBox := func() (ui.Rect, bool) {
		x0, y0 := toX(a.X), toY(a.Y)
		x1, y1 := toX(a.X+a.W), toY(a.Y+a.H)
		rx, ry := min(x0, x1), min(y0, y1)
		rw, rh := max(x0, x1)-rx, max(y0, y1)-ry
		if rw < 1 || rh < 1 {
			return ui.Rect{}, false
		}
		return ui.Rect{X: rx, Y: ry, W: rw, H: rh}, true
	}

	switch a.Tool {
	case screencap.ToolPencil, screencap.ToolPolyline:
		if len(a.Points) == 0 {
			return
		}
		if len(a.Points) == 1 {
			x, y := toX(a.Points[0].X), toY(a.Points[0].Y)
			rad := max(float32(1.5), sw*0.5)
			var dot ui.Path
			dot.Circle(x, y, rad)
			p.FillPath(&dot, col)
			return
		}
		var path ui.Path
		path.MoveTo(toX(a.Points[0].X), toY(a.Points[0].Y))
		for i := 1; i < len(a.Points); i++ {
			path.LineTo(toX(a.Points[i].X), toY(a.Points[i].Y))
		}
		applyNormDash(&path, a.Pattern, sw)
		p.StrokePath(&path, sw, col)

	case screencap.ToolLine, screencap.ToolArrow:
		var x0, y0, x1, y1 float32
		if len(a.Points) >= 2 {
			x0, y0 = toX(a.Points[0].X), toY(a.Points[0].Y)
			x1, y1 = toX(a.Points[len(a.Points)-1].X), toY(a.Points[len(a.Points)-1].Y)
		} else {
			x0, y0 = toX(a.X), toY(a.Y)
			x1, y1 = toX(a.X+a.W), toY(a.Y+a.H)
		}
		dx := float64(x1 - x0)
		dy := float64(y1 - y0)
		dist := math.Hypot(dx, dy)
		if dist < 2 {
			return
		}
		ang := math.Atan2(dy, dx)
		isArrow := a.Tool == screencap.ToolArrow
		headLen := max(float32(11), sw*3.8)
		if float64(headLen) > dist*0.5 {
			headLen = float32(dist * 0.5)
		}
		sx0, sy0, sx1, sy1 := float64(x0), float64(y0), float64(x1), float64(y1)
		drawFwd := isArrow && (a.ArrowDirection == screencap.ArrowForward || a.ArrowDirection == screencap.ArrowBidirectional || a.ArrowDirection == "")
		drawRev := isArrow && (a.ArrowDirection == screencap.ArrowReverse || a.ArrowDirection == screencap.ArrowBidirectional)
		shorten := float64(headLen) * 0.72
		if a.ArrowStyle == screencap.ArrowOpen {
			shorten = float64(sw) * 0.5
		}
		if drawFwd && dist > shorten+2 {
			sx1 -= shorten * math.Cos(ang)
			sy1 -= shorten * math.Sin(ang)
		}
		if drawRev && dist > shorten+2 {
			sx0 += shorten * math.Cos(ang)
			sy0 += shorten * math.Sin(ang)
		}
		var shaft ui.Path
		shaft.MoveTo(float32(sx0), float32(sy0))
		shaft.LineTo(float32(sx1), float32(sy1))
		applyNormDash(&shaft, a.Pattern, sw)
		p.StrokePath(&shaft, sw, col)

		if drawFwd {
			drawNormArrowHead(p, float64(x1), float64(y1), ang, headLen, sw, a.ArrowStyle, col)
		}
		if drawRev {
			drawNormArrowHead(p, float64(x0), float64(y0), ang+math.Pi, headLen, sw, a.ArrowStyle, col)
		}

	case screencap.ToolRect, screencap.ToolRoundRect:
		box, ok := normBox()
		if !ok {
			return
		}
		rad := float32(0)
		if a.Tool == screencap.ToolRoundRect {
			rad = float32(a.CornerRadius) * dipScaleX
			if rad <= 0 {
				rad = min(14, min(box.W, box.H)*0.22)
			}
		}
		cx, cy := box.X+box.W*0.5, box.Y+box.H*0.5
		withGPURotation(p, a.RotationDeg, cx, cy, func() {
			if a.Filled {
				p.Fill(box, s.RGBA(c.R, c.G, c.B, alpha*0.32), rad)
			}
			if a.Pattern != screencap.PatternSolid && a.Pattern != "" {
				p.StrokeDashed(box, col, rad, sw)
			} else {
				p.Border(box, col, sw, rad)
			}
		})

	case screencap.ToolEllipse:
		box, ok := normBox()
		if !ok || box.W < 2 || box.H < 2 {
			return
		}
		cx, cy := box.X+box.W*0.5, box.Y+box.H*0.5
		withGPURotation(p, a.RotationDeg, cx, cy, func() {
			path := buildEllipsePath(cx, cy, box.W*0.5, box.H*0.5)
			if a.Filled {
				p.FillPath(&path, s.RGBA(c.R, c.G, c.B, alpha*0.32))
			}
			applyNormDash(&path, a.Pattern, sw)
			p.StrokePath(&path, sw, col)
		})

	case screencap.ToolMarker:
		markCol := s.RGBA(c.R, c.G, c.B, min(float32(0.5), alpha*0.5))
		if a.BrushShape == screencap.BrushFreehand && len(a.Points) >= 1 {
			mw := max(float32(10)*dipScaleX, sw*2.4)
			if len(a.Points) == 1 {
				var dot ui.Path
				dot.Circle(toX(a.Points[0].X), toY(a.Points[0].Y), mw*0.5)
				p.FillPath(&dot, markCol)
				return
			}
			var path ui.Path
			path.MoveTo(toX(a.Points[0].X), toY(a.Points[0].Y))
			for i := 1; i < len(a.Points); i++ {
				path.LineTo(toX(a.Points[i].X), toY(a.Points[i].Y))
			}
			p.StrokePath(&path, mw, markCol)
			return
		}
		box, ok := normBox()
		if !ok || box.W < 2 || box.H < 2 {
			return
		}
		cx, cy := box.X+box.W*0.5, box.Y+box.H*0.5
		withGPURotation(p, a.RotationDeg, cx, cy, func() {
			if a.BrushShape == screencap.BrushEllipse {
				ep := buildEllipsePath(cx, cy, box.W*0.5, box.H*0.5)
				p.FillPath(&ep, markCol)
			} else {
				p.Fill(box, markCol, 0)
			}
		})

	case screencap.ToolMagnify:
		if box, ok := normBox(); ok && drawMagnifyHardwareGPU(p, r, bw, bh, bgBmp, a, box, sw, col) {
			return
		}
		// Fallback to cached patch when no GPU base bitmap is attached (e.g. offscreen snapshot only).
		if bgSnap != nil {
			if bmp, dst := cache.getOrBuildImageSpace(bgSnap, r, a, isPreview); bmp != nil && dst.W > 0 && dst.H > 0 {
				p.Image(bmp, dst, ui.FillBox)
				return
			}
		}
		if box, ok := normBox(); ok && box.W >= 4 && box.H >= 4 {
			rad := float32(0)
			if a.BrushShape == screencap.BrushEllipse {
				rad = min(box.W, box.H) * 0.5
			}
			p.Fill(box, s.RGBA(210, 224, 240, 0.38), rad)
			p.StrokeDashed(box, s.Palette.Accent, rad, 1.4)
		}

	case screencap.ToolEraser:
		// Rect/Ellipse erasers restore original baseBmp pixels directly on GPU using ClipPath (handles rotation).
		if bgBmp != nil && a.BrushShape != screencap.BrushFreehand {
			if box, ok := normBox(); ok && box.W >= 2 && box.H >= 2 {
				var clip ui.Path
				if a.BrushShape == screencap.BrushEllipse {
					clip = buildRotatedEllipsePath(box.X+box.W*0.5, box.Y+box.H*0.5, box.W*0.5, box.H*0.5, a.RotationDeg)
				} else {
					clip = buildRotatedRectPath(box, a.RotationDeg)
				}
				p.ClipPath(&clip, func() {
					p.Image(bgBmp, r, ui.FillBox)
				})
				return
			}
		}
		// Freehand eraser uses cached transparent patch restoring baseImg pixels on GPU.
		if bgSnap != nil {
			if bmp, dst := cache.getOrBuildImageSpace(bgSnap, r, a, isPreview); bmp != nil && dst.W > 0 && dst.H > 0 {
				p.Image(bmp, dst, ui.FillBox)
				return
			}
		}

	case screencap.ToolMosaic, screencap.ToolBlur:
		if bgSnap != nil {
			if bmp, dst := cache.getOrBuildImageSpace(bgSnap, r, a, isPreview); bmp != nil && dst.W > 0 && dst.H > 0 {
				p.Image(bmp, dst, ui.FillBox)
				if isPreview && a.BrushShape != screencap.BrushFreehand {
					if box, ok := normBox(); ok {
						rad := float32(0)
						if a.BrushShape == screencap.BrushEllipse {
							rad = min(box.W, box.H) * 0.5
						}
						p.StrokeDashed(box, s.Palette.Accent, rad, 1.2)
					}
				}
				return
			}
		}
		// Fallback indicator when no desktop backdrop snapshot is available (e.g. headless test).
		if a.BrushShape == screencap.BrushFreehand && len(a.Points) >= 1 {
			bwStroke := max(float32(12), sw)
			frost := s.RGBA(210, 224, 240, 0.48)
			if len(a.Points) == 1 {
				var dot ui.Path
				dot.Circle(toX(a.Points[0].X), toY(a.Points[0].Y), bwStroke*0.5)
				p.FillPath(&dot, frost)
				return
			}
			var path ui.Path
			path.MoveTo(toX(a.Points[0].X), toY(a.Points[0].Y))
			for i := 1; i < len(a.Points); i++ {
				path.LineTo(toX(a.Points[i].X), toY(a.Points[i].Y))
			}
			p.StrokePath(&path, bwStroke, frost)
			return
		}
		box, ok := normBox()
		if !ok || box.W < 4 || box.H < 4 {
			return
		}
		rad := float32(0)
		if a.BrushShape == screencap.BrushEllipse {
			rad = min(box.W, box.H) * 0.5
		}
		p.Fill(box, s.RGBA(210, 224, 240, 0.38), rad)
		p.StrokeDashed(box, s.Palette.Accent, rad, 1.4)

	case screencap.ToolText:
		txt := a.Text
		if txt == "" {
			return
		}
		x, y := toX(a.X), toY(a.Y)
		fontSz := float32(a.FontSizePx) * dipScaleX
		if fontSz < 10 {
			fontSz = 20
		}
		attrs := []s.Attr{s.FontSize(fontSz)}
		if a.TextBold {
			attrs = append(attrs, s.FontWeight(s.Bold))
		}
		fam := strings.TrimSpace(a.FontFamily)
		if fam != "" && !strings.EqualFold(fam, "auto") {
			attrs = append(attrs, s.Font(fam))
		}
		tl := p.ShapeText(txt, s.Of(attrs...), max(120, r.W-x+r.X-16))
		if tl == nil {
			return
		}
		const padX, padY = float32(6), float32(4)
		bgW := tl.Width + padX*2
		bgH := tl.Height + padY*2
		cx, cy := x+bgW*0.5, y+bgH*0.5
		drawTextBody := func() {
			if a.Filled {
				fc := a.FillColor.ToNRGBA()
				if fc.A == 0 {
					fc = color.NRGBA{R: 18, G: 22, B: 32, A: 220}
				}
				bgR := ui.Rect{X: x, Y: y, W: bgW, H: bgH}
				p.Fill(bgR, s.RGBA(fc.R, fc.G, fc.B, float32(fc.A)/255.0), 0)
			}
			tx, ty := x+padX, y+padY
			renderGlyphs := func() {
				if a.OutlineWidth > 0 {
					oc := a.OutlineColor.ToNRGBA()
					if oc.A == 0 {
						oc = color.NRGBA{R: 0, G: 0, B: 0, A: 220}
					}
					halo := s.RGBA(oc.R, oc.G, oc.B, float32(oc.A)/255.0)
					ow := max(float32(1), min(float32(3), float32(a.OutlineWidth)*dipScaleX))
					p.Text(tl, tx-ow, ty, halo)
					p.Text(tl, tx+ow, ty, halo)
					p.Text(tl, tx, ty-ow, halo)
					p.Text(tl, tx, ty+ow, halo)
				}
				p.Text(tl, tx, ty, col)
			}
			if a.TextItalic {
				p.Transform(ui.Skewing(-0.22, 0).Around(tx, ty+tl.Height*0.8), renderGlyphs)
			} else {
				renderGlyphs()
			}
		}
		withGPURotation(p, a.RotationDeg, cx, cy, drawTextBody)

	case screencap.ToolNumber:
		cx, cy := toX(a.X), toY(a.Y)
		rad := max(float32(9), min(float32(34), sw*0.5))
		if float32(a.StrokeWidth)*dipScaleX < 12 {
			rad = 12
		}
		ringW := max(float32(2.0), rad*0.18)
		num := a.StepNumber
		if num <= 0 {
			num = 1
		}
		lbl := strconv.Itoa(num)
		txtCol := s.RGB(255, 255, 255)
		txtCY := cy
		fontSz := max(float32(10), rad*1.05)
		if len(lbl) >= 2 {
			fontSz = max(float32(9), rad*0.86)
		}

		switch a.NumberStyle {
		case screencap.NumberHollowCircle:
			var ring ui.Path
			ring.Circle(cx, cy, rad)
			p.StrokePath(&ring, ringW+1.5, s.RGBA(255, 255, 255, 0.78))
			p.StrokePath(&ring, ringW, col)
			txtCol = col
		case screencap.NumberFilledSquare:
			sq := ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}
			p.Fill(sq, col, 0)
			p.Border(sq, s.RGB(255, 255, 255), 1.5, 0)
		case screencap.NumberHollowSquare:
			sq := ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}
			p.Border(sq, s.RGBA(255, 255, 255, 0.78), ringW+1.5, 0)
			p.Border(sq, col, ringW, 0)
			txtCol = col
		case screencap.NumberPin:
			headCY := cy - rad*0.25
			tipY := cy + rad*1.25
			var tail ui.Path
			tail.MoveTo(cx-rad*0.66, headCY+rad*0.36)
			tail.LineTo(cx+rad*0.66, headCY+rad*0.36)
			tail.LineTo(cx, tipY)
			tail.Close()
			p.FillPath(&tail, col)
			var head ui.Path
			head.Circle(cx, headCY, rad)
			p.FillPath(&head, col)
			p.StrokePath(&head, 1.5, s.RGB(255, 255, 255))
			txtCY = headCY
		case screencap.NumberPlain:
			fontSz = max(float32(13), rad*1.32)
			txtCol = col
		default:
			var disc ui.Path
			disc.Circle(cx, cy, rad)
			p.FillPath(&disc, col)
			p.StrokePath(&disc, 1.5, s.RGB(255, 255, 255))
		}
		if tl := p.ShapeText(lbl, s.Of(s.FontSize(fontSz), s.FontWeight(s.Bold)), 80); tl != nil {
			if a.NumberStyle == screencap.NumberPlain || a.NumberStyle == screencap.NumberHollowCircle || a.NumberStyle == screencap.NumberHollowSquare {
				halo := s.RGBA(255, 255, 255, 0.85)
				tx, ty := cx-tl.Width*0.5, txtCY-tl.Height*0.5
				p.Text(tl, tx-1, ty, halo)
				p.Text(tl, tx+1, ty, halo)
				p.Text(tl, tx, ty-1, halo)
				p.Text(tl, tx, ty+1, halo)
			}
			p.Text(tl, cx-tl.Width*0.5, txtCY-tl.Height*0.5, txtCol)
		}
	}
}
