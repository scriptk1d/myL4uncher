package screencap

import (
	"fmt"
	"image"
	"image/color"
	"math"
)

// Render composites the base image and all annotations in d onto a fresh *image.NRGBA.
func (d *Document) Render() *image.NRGBA {
	if d == nil || d.Base == nil {
		return NewWhiteboard(960, 540, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	}
	out := CloneNRGBA(d.Base)
	for _, a := range d.Annotations {
		renderAnnotation(out, d.Base, a)
	}
	return out
}

func renderAnnotation(dst, orig *image.NRGBA, a Annotation) {
	c := a.Color.ToNRGBA()
	if c.A == 0 {
		c = color.NRGBA{R: 239, G: 68, B: 68, A: 255}
	}
	sw := a.StrokeWidth
	if sw < 1 {
		sw = 2
	}

	switch a.Tool {
	case ToolRect:
		drawShapeRect(dst, a, 0, c, sw)
	case ToolRoundRect:
		r := a.CornerRadius
		if r <= 0 {
			r = 14
		}
		drawShapeRect(dst, a, r, c, sw)
	case ToolEllipse:
		drawShapeEllipse(dst, a, c, sw)
	case ToolLine:
		if len(a.Points) >= 2 {
			drawPatternLine(dst, a.Points[0], a.Points[1], sw, c, a.Pattern)
		} else {
			drawPatternLine(dst, PointF{a.X, a.Y}, PointF{a.X + a.W, a.Y + a.H}, sw, c, a.Pattern)
		}
	case ToolPolyline, ToolPencil:
		for i := 0; i < len(a.Points)-1; i++ {
			drawPatternLine(dst, a.Points[i], a.Points[i+1], sw, c, a.Pattern)
		}
	case ToolArrow:
		p0, p1 := PointF{a.X, a.Y}, PointF{a.X + a.W, a.Y + a.H}
		if len(a.Points) >= 2 {
			p0, p1 = a.Points[0], a.Points[len(a.Points)-1]
		}
		drawPatternLine(dst, p0, p1, sw, c, a.Pattern)
		headSize := math.Max(12, sw*4.2)
		if a.ArrowDirection == ArrowForward || a.ArrowDirection == ArrowBidirectional || a.ArrowDirection == "" {
			drawArrowHead(dst, p0, p1, headSize, sw, c, a.ArrowStyle)
		}
		if a.ArrowDirection == ArrowReverse || a.ArrowDirection == ArrowBidirectional {
			drawArrowHead(dst, p1, p0, headSize, sw, c, a.ArrowStyle)
		}
	case ToolMarker:
		mc := c
		if mc.A > 180 {
			mc.A = 128
		}
		if a.BrushShape == BrushFreehand && len(a.Points) >= 2 {
			mw := math.Max(10, sw*2.4)
			for i := 0; i < len(a.Points)-1; i++ {
				drawPatternLine(dst, a.Points[i], a.Points[i+1], mw, mc, PatternSolid)
			}
		} else if a.BrushShape == BrushEllipse {
			fillShapeEllipse(dst, a, mc)
		} else {
			fillShapeRect(dst, a, mc)
		}
	case ToolMosaic:
		applyMosaicRegion(dst, a)
	case ToolBlur:
		applyBlurRegion(dst, a)
	case ToolMagnify:
		applyMagnifyRegion(dst, orig, a)
	case ToolNumber:
		drawStepBadge(dst, a, c)
	case ToolText:
		drawTextAnnotation(dst, a, c)
	case ToolEraser:
		applyEraserRegion(dst, orig, a)
	}
}

func blendPixel(img *image.NRGBA, x, y int, c color.NRGBA) {
	if c.A == 0 || !image.Pt(x, y).In(img.Bounds()) {
		return
	}
	off := img.PixOffset(x, y)
	if c.A == 255 {
		img.Pix[off+0] = c.R
		img.Pix[off+1] = c.G
		img.Pix[off+2] = c.B
		img.Pix[off+3] = 255
		return
	}
	sa := float64(c.A) / 255.0
	da := float64(img.Pix[off+3]) / 255.0
	outA := sa + da*(1-sa)
	if outA <= 0 {
		return
	}
	img.Pix[off+0] = uint8(clampInt(int(math.Round((float64(c.R)*sa+float64(img.Pix[off+0])*da*(1-sa))/outA)), 0, 255))
	img.Pix[off+1] = uint8(clampInt(int(math.Round((float64(c.G)*sa+float64(img.Pix[off+1])*da*(1-sa))/outA)), 0, 255))
	img.Pix[off+2] = uint8(clampInt(int(math.Round((float64(c.B)*sa+float64(img.Pix[off+2])*da*(1-sa))/outA)), 0, 255))
	img.Pix[off+3] = uint8(clampInt(int(math.Round(outA*255)), 0, 255))
}

func drawDisc(img *image.NRGBA, cx, cy, r float64, c color.NRGBA) {
	x0 := int(math.Floor(cx - r - 1))
	x1 := int(math.Ceil(cx + r + 1))
	y0 := int(math.Floor(cy - r - 1))
	y1 := int(math.Ceil(cy + r + 1))
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			d := math.Hypot(float64(x)-cx, float64(y)-cy)
			if d <= r-0.5 {
				blendPixel(img, x, y, c)
			} else if d < r+0.5 {
				cov := clamp01(r + 0.5 - d)
				ac := c
				ac.A = uint8(math.Round(float64(c.A) * cov))
				blendPixel(img, x, y, ac)
			}
		}
	}
}

func drawPatternLine(img *image.NRGBA, p0, p1 PointF, width float64, c color.NRGBA, pat StrokePattern) {
	dist := math.Hypot(p1.X-p0.X, p1.Y-p0.Y)
	if dist < 0.5 {
		drawDisc(img, p0.X, p0.Y, width*0.5, c)
		return
	}
	step := math.Max(0.75, width*0.25)
	steps := int(math.Ceil(dist / step))
	r := math.Max(0.6, width*0.5)
	dashPeriod := math.Max(12, width*4.5)
	dotPeriod := math.Max(6, width*2.4)
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		along := t * dist
		if pat == PatternDashed && math.Mod(along, dashPeriod) > dashPeriod*0.58 {
			continue
		}
		if pat == PatternDotted && math.Mod(along, dotPeriod) > width*0.85 {
			continue
		}
		x := p0.X + (p1.X-p0.X)*t
		y := p0.Y + (p1.Y-p0.Y)*t
		drawDisc(img, x, y, r, c)
	}
}

func drawArrowHead(img *image.NRGBA, from, tip PointF, size, sw float64, c color.NRGBA, style ArrowStyle) {
	ang := math.Atan2(tip.Y-from.Y, tip.X-from.X)
	spread := 0.44
	pL := PointF{tip.X - size*math.Cos(ang-spread), tip.Y - size*math.Sin(ang-spread)}
	pR := PointF{tip.X - size*math.Cos(ang+spread), tip.Y - size*math.Sin(ang+spread)}
	switch style {
	case ArrowOpen:
		drawPatternLine(img, tip, pL, sw, c, PatternSolid)
		drawPatternLine(img, tip, pR, sw, c, PatternSolid)
	case ArrowDiamond:
		back := PointF{tip.X - size*1.3*math.Cos(ang), tip.Y - size*1.3*math.Sin(ang)}
		midL := PointF{tip.X - size*0.65*math.Cos(ang-0.5), tip.Y - size*0.65*math.Sin(ang-0.5)}
		midR := PointF{tip.X - size*0.65*math.Cos(ang+0.5), tip.Y - size*0.65*math.Sin(ang+0.5)}
		fillTriangle(img, tip, midL, back, c)
		fillTriangle(img, tip, back, midR, c)
	case ArrowBlock:
		pL2 := PointF{tip.X - size*1.2*math.Cos(ang-0.52), tip.Y - size*1.2*math.Sin(ang-0.52)}
		pR2 := PointF{tip.X - size*1.2*math.Cos(ang+0.52), tip.Y - size*1.2*math.Sin(ang+0.52)}
		fillTriangle(img, tip, pL2, pR2, c)
	case ArrowStealth:
		notch := PointF{tip.X - size*0.72*math.Cos(ang), tip.Y - size*0.72*math.Sin(ang)}
		pL2 := PointF{tip.X - size*1.25*math.Cos(ang-0.42), tip.Y - size*1.25*math.Sin(ang-0.42)}
		pR2 := PointF{tip.X - size*1.25*math.Cos(ang+0.42), tip.Y - size*1.25*math.Sin(ang+0.42)}
		fillTriangle(img, tip, pL2, notch, c)
		fillTriangle(img, tip, notch, pR2, c)
	case ArrowCircle:
		drawDisc(img, tip.X, tip.Y, math.Max(4, size*0.42), c)
	case ArrowHollow:
		drawPatternLine(img, tip, pL, sw, c, PatternSolid)
		drawPatternLine(img, tip, pR, sw, c, PatternSolid)
		drawPatternLine(img, pL, pR, sw, c, PatternSolid)
	default: // ArrowClassic
		fillTriangle(img, tip, pL, pR, c)
	}
}

func fillTriangle(img *image.NRGBA, a, b, c PointF, col color.NRGBA) {
	minX := int(math.Floor(math.Min(a.X, math.Min(b.X, c.X))))
	maxX := int(math.Ceil(math.Max(a.X, math.Max(b.X, c.X))))
	minY := int(math.Floor(math.Min(a.Y, math.Min(b.Y, c.Y))))
	maxY := int(math.Ceil(math.Max(a.Y, math.Max(b.Y, c.Y))))
	edge := func(p0, p1, p PointF) float64 {
		return (p.X-p0.X)*(p1.Y-p0.Y) - (p.Y-p0.Y)*(p1.X-p0.X)
	}
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			pt := PointF{float64(x) + 0.5, float64(y) + 0.5}
			e1 := edge(a, b, pt)
			e2 := edge(b, c, pt)
			e3 := edge(c, a, pt)
			if (e1 >= 0 && e2 >= 0 && e3 >= 0) || (e1 <= 0 && e2 <= 0 && e3 <= 0) {
				blendPixel(img, x, y, col)
			}
		}
	}
}

func rotatePt(p, center PointF, deg float64) PointF {
	if deg == 0 {
		return p
	}
	rad := deg * math.Pi / 180.0
	cos, sin := math.Cos(rad), math.Sin(rad)
	dx, dy := p.X-center.X, p.Y-center.Y
	return PointF{center.X + dx*cos - dy*sin, center.Y + dx*sin + dy*cos}
}

func drawShapeRect(img *image.NRGBA, a Annotation, radius float64, c color.NRGBA, sw float64) {
	x0, y0, x1, y1 := normBox(a.X, a.Y, a.W, a.H)
	if x1-x0 < 1 || y1-y0 < 1 {
		return
	}
	cx, cy := (x0+x1)*0.5, (y0+y1)*0.5
	hw, hh := (x1-x0)*0.5, (y1-y0)*0.5
	maxR := math.Min(hw, hh)
	if radius > maxR {
		radius = maxR
	}

	if a.Filled {
		fc := a.FillColor.ToNRGBA()
		if fc.A == 0 {
			fc = c
			fc.A = 80
		}
		fillShapeRectWithRadius(img, cx, cy, hw, hh, radius, a.RotationDeg, fc)
	}

	// Sample rounded rectangle perimeter as polyline so dashed/dotted/rotation all work uniformly.
	pts := buildRoundRectPoints(cx, cy, hw, hh, radius, a.RotationDeg)
	for i := 0; i < len(pts)-1; i++ {
		drawPatternLine(img, pts[i], pts[i+1], sw, c, a.Pattern)
	}
}

func buildRoundRectPoints(cx, cy, hw, hh, r, rotDeg float64) []PointF {
	center := PointF{cx, cy}
	if r <= 0.5 {
		corners := []PointF{
			{cx - hw, cy - hh},
			{cx + hw, cy - hh},
			{cx + hw, cy + hh},
			{cx - hw, cy + hh},
			{cx - hw, cy - hh},
		}
		for i := range corners {
			corners[i] = rotatePt(corners[i], center, rotDeg)
		}
		return corners
	}
	const segs = 8
	pts := make([]PointF, 0, segs*4+2)
	addArc := func(acx, acy, a0, a1 float64) {
		for i := 0; i <= segs; i++ {
			ang := a0 + (a1-a0)*float64(i)/float64(segs)
			p := PointF{acx + r*math.Cos(ang), acy + r*math.Sin(ang)}
			pts = append(pts, rotatePt(p, center, rotDeg))
		}
	}
	addArc(cx+hw-r, cy-hh+r, -math.Pi/2, 0)
	addArc(cx+hw-r, cy+hh-r, 0, math.Pi/2)
	addArc(cx-hw+r, cy+hh-r, math.Pi/2, math.Pi)
	addArc(cx-hw+r, cy-hh+r, math.Pi, 1.5*math.Pi)
	pts = append(pts, pts[0])
	return pts
}

func fillShapeRect(img *image.NRGBA, a Annotation, c color.NRGBA) {
	x0, y0, x1, y1 := normBox(a.X, a.Y, a.W, a.H)
	fillShapeRectWithRadius(img, (x0+x1)*0.5, (y0+y1)*0.5, (x1-x0)*0.5, (y1-y0)*0.5, a.CornerRadius, a.RotationDeg, c)
}

func fillShapeRectWithRadius(img *image.NRGBA, cx, cy, hw, hh, r, rotDeg float64, c color.NRGBA) {
	diag := math.Hypot(hw, hh) + 2
	minX := clampInt(int(math.Floor(cx-diag)), img.Bounds().Min.X, img.Bounds().Max.X-1)
	maxX := clampInt(int(math.Ceil(cx+diag)), img.Bounds().Min.X, img.Bounds().Max.X-1)
	minY := clampInt(int(math.Floor(cy-diag)), img.Bounds().Min.Y, img.Bounds().Max.Y-1)
	maxY := clampInt(int(math.Ceil(cy+diag)), img.Bounds().Min.Y, img.Bounds().Max.Y-1)
	rad := -rotDeg * math.Pi / 180.0
	cos, sin := math.Cos(rad), math.Sin(rad)
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			lx := dx*cos - dy*sin
			ly := dx*sin + dy*cos
			if insideRoundRect(lx, ly, hw, hh, r) {
				blendPixel(img, x, y, c)
			}
		}
	}
}

func insideRoundRect(lx, ly, hw, hh, r float64) bool {
	ax, ay := math.Abs(lx), math.Abs(ly)
	if ax > hw || ay > hh {
		return false
	}
	if r <= 0 {
		return true
	}
	if ax <= hw-r || ay <= hh-r {
		return true
	}
	return math.Hypot(ax-(hw-r), ay-(hh-r)) <= r
}

func drawShapeEllipse(img *image.NRGBA, a Annotation, c color.NRGBA, sw float64) {
	x0, y0, x1, y1 := normBox(a.X, a.Y, a.W, a.H)
	rx, ry := (x1-x0)*0.5, (y1-y0)*0.5
	if rx < 1 || ry < 1 {
		return
	}
	cx, cy := (x0+x1)*0.5, (y0+y1)*0.5
	if a.Filled {
		fc := a.FillColor.ToNRGBA()
		if fc.A == 0 {
			fc = c
			fc.A = 80
		}
		fillShapeEllipse(img, a, fc)
	}
	center := PointF{cx, cy}
	segs := clampInt(int(math.Ceil((rx+ry)*0.8)), 36, 180)
	var prev PointF
	for i := 0; i <= segs; i++ {
		ang := 2 * math.Pi * float64(i) / float64(segs)
		pt := rotatePt(PointF{cx + rx*math.Cos(ang), cy + ry*math.Sin(ang)}, center, a.RotationDeg)
		if i > 0 {
			drawPatternLine(img, prev, pt, sw, c, a.Pattern)
		}
		prev = pt
	}
}

func fillShapeEllipse(img *image.NRGBA, a Annotation, c color.NRGBA) {
	x0, y0, x1, y1 := normBox(a.X, a.Y, a.W, a.H)
	rx, ry := (x1-x0)*0.5, (y1-y0)*0.5
	if rx < 1 || ry < 1 {
		return
	}
	cx, cy := (x0+x1)*0.5, (y0+y1)*0.5
	diag := math.Max(rx, ry) + 2
	minX := clampInt(int(math.Floor(cx-diag)), img.Bounds().Min.X, img.Bounds().Max.X-1)
	maxX := clampInt(int(math.Ceil(cx+diag)), img.Bounds().Min.X, img.Bounds().Max.X-1)
	minY := clampInt(int(math.Floor(cy-diag)), img.Bounds().Min.Y, img.Bounds().Max.Y-1)
	maxY := clampInt(int(math.Ceil(cy+diag)), img.Bounds().Min.Y, img.Bounds().Max.Y-1)
	rad := -a.RotationDeg * math.Pi / 180.0
	cos, sin := math.Cos(rad), math.Sin(rad)
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			lx := (dx*cos - dy*sin) / rx
			ly := (dx*sin + dy*cos) / ry
			if lx*lx+ly*ly <= 1.0 {
				blendPixel(img, x, y, c)
			}
		}
	}
}

func pointInAnnotationMask(a Annotation, x, y int) bool {
	if a.BrushShape == BrushFreehand && len(a.Points) >= 1 {
		rad := math.Max(5, a.StrokeWidth*0.5)
		fx, fy := float64(x), float64(y)
		if len(a.Points) == 1 {
			return math.Hypot(fx-a.Points[0].X, fy-a.Points[0].Y) <= rad
		}
		for i := 0; i < len(a.Points)-1; i++ {
			if distPointToSegment(fx, fy, a.Points[i].X, a.Points[i].Y, a.Points[i+1].X, a.Points[i+1].Y) <= rad {
				return true
			}
		}
		return false
	}
	x0, y0, x1, y1 := normBox(a.X, a.Y, a.W, a.H)
	cx, cy := (x0+x1)*0.5, (y0+y1)*0.5
	hw, hh := (x1-x0)*0.5, (y1-y0)*0.5
	if hw < 1 || hh < 1 {
		return false
	}
	rad := -a.RotationDeg * math.Pi / 180.0
	cos, sin := math.Cos(rad), math.Sin(rad)
	dx, dy := float64(x)-cx, float64(y)-cy
	lx := dx*cos - dy*sin
	ly := dx*sin + dy*cos
	if a.BrushShape == BrushEllipse {
		nx, ny := lx/hw, ly/hh
		return nx*nx+ny*ny <= 1.0
	}
	return math.Abs(lx) <= hw && math.Abs(ly) <= hh
}

func maskBounds(a Annotation) (float64, float64, float64, float64) {
	if a.BrushShape == BrushFreehand && len(a.Points) >= 1 {
		x0, y0, x1, y1 := AnnotationBounds(a)
		pad := math.Max(6, a.StrokeWidth*0.55)
		return x0 - pad, y0 - pad, x1 + pad, y1 + pad
	}
	x0, y0, x1, y1 := normBox(a.X, a.Y, a.W, a.H)
	if a.RotationDeg != 0 {
		cx, cy := (x0+x1)*0.5, (y0+y1)*0.5
		diag := math.Hypot((x1-x0)*0.5, (y1-y0)*0.5) + 2
		return cx - diag, cy - diag, cx + diag, cy + diag
	}
	return x0, y0, x1, y1
}

func applyMosaicRegion(dst *image.NRGBA, a Annotation) {
	x0, y0, x1, y1 := maskBounds(a)
	block := clampInt(a.MosaicSize, 4, 48)
	b := dst.Bounds()
	minX := clampInt(int(math.Floor(x0))-block, b.Min.X, b.Max.X)
	maxX := clampInt(int(math.Ceil(x1))+block, b.Min.X, b.Max.X)
	minY := clampInt(int(math.Floor(y0))-block, b.Min.Y, b.Max.Y)
	maxY := clampInt(int(math.Ceil(y1))+block, b.Min.Y, b.Max.Y)

	for by := minY; by < maxY; by += block {
		for bx := minX; bx < maxX; bx += block {
			var sr, sg, sb, sa, cnt int
			for py := by; py < min(by+block, maxY); py++ {
				for px := bx; px < min(bx+block, maxX); px++ {
					c := dst.NRGBAAt(px, py)
					sr += int(c.R)
					sg += int(c.G)
					sb += int(c.B)
					sa += int(c.A)
					cnt++
				}
			}
			if cnt == 0 {
				continue
			}
			avg := color.NRGBA{
				R: uint8(sr / cnt),
				G: uint8(sg / cnt),
				B: uint8(sb / cnt),
				A: uint8(sa / cnt),
			}
			for py := by; py < min(by+block, maxY); py++ {
				for px := bx; px < min(bx+block, maxX); px++ {
					if pointInAnnotationMask(a, px, py) {
						dst.SetNRGBA(px, py, avg)
					}
				}
			}
		}
	}
}

func applyBlurRegion(dst *image.NRGBA, a Annotation) {
	x0, y0, x1, y1 := maskBounds(a)
	rad := clampInt(a.BlurRadius, 2, 24)
	r := image.Rect(int(math.Floor(x0))-rad, int(math.Floor(y0))-rad, int(math.Ceil(x1))+rad, int(math.Ceil(y1))+rad).Intersect(dst.Bounds())
	if r.Empty() {
		return
	}
	sub := Crop(dst, r)
	blurred := boxBlurNRGBA(boxBlurNRGBA(sub, rad), rad)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if pointInAnnotationMask(a, x, y) {
				dst.SetNRGBA(x, y, blurred.NRGBAAt(x-r.Min.X, y-r.Min.Y))
			}
		}
	}
}

func cubicWeight(t float64) float64 {
	t = math.Abs(t)
	if t <= 1.0 {
		return (1.5*t-2.5)*t*t + 1.0
	}
	if t < 2.0 {
		return ((-0.5*t+2.5)*t-4.0)*t + 2.0
	}
	return 0
}

// sampleBicubicNRGBA performs Catmull-Rom bicubic resampling for smooth, anti-aliased magnification.
func sampleBicubicNRGBA(img *image.NRGBA, fx, fy float64) color.NRGBA {
	b := img.Bounds()
	x0 := int(math.Floor(fx))
	y0 := int(math.Floor(fy))
	dx := fx - float64(x0)
	dy := fy - float64(y0)

	var wx, wy [4]float64
	for i := 0; i < 4; i++ {
		wx[i] = cubicWeight(float64(i-1) - dx)
		wy[i] = cubicWeight(float64(i-1) - dy)
	}
	var sr, sg, sb, sa, sw float64
	for j := 0; j < 4; j++ {
		py := clampInt(y0+j-1, b.Min.Y, b.Max.Y-1)
		wRow := wy[j]
		for i := 0; i < 4; i++ {
			px := clampInt(x0+i-1, b.Min.X, b.Max.X-1)
			w := wRow * wx[i]
			off := img.PixOffset(px, py)
			sr += float64(img.Pix[off+0]) * w
			sg += float64(img.Pix[off+1]) * w
			sb += float64(img.Pix[off+2]) * w
			sa += float64(img.Pix[off+3]) * w
			sw += w
		}
	}
	if sw == 0 {
		return img.NRGBAAt(clampInt(x0, b.Min.X, b.Max.X-1), clampInt(y0, b.Min.Y, b.Max.Y-1))
	}
	return color.NRGBA{
		R: uint8(clampInt(int(math.Round(sr/sw)), 0, 255)),
		G: uint8(clampInt(int(math.Round(sg/sw)), 0, 255)),
		B: uint8(clampInt(int(math.Round(sb/sw)), 0, 255)),
		A: uint8(clampInt(int(math.Round(sa/sw)), 0, 255)),
	}
}

func applyMagnifyRegion(dst, orig *image.NRGBA, a Annotation) {
	if orig == nil {
		return
	}
	x0, y0, x1, y1 := normBox(a.X, a.Y, a.W, a.H)
	cx, cy := (x0+x1)*0.5, (y0+y1)*0.5
	hw, hh := (x1-x0)*0.5, (y1-y0)*0.5
	if hw < 4 || hh < 4 {
		return
	}
	zoom := a.MagnifyZoom
	if zoom < 1.15 {
		zoom = 2.0
	}
	if zoom > 10.0 {
		zoom = 10.0
	}
	mx0, my0, mx1, my1 := maskBounds(a)
	b := dst.Bounds()
	minX := clampInt(int(math.Floor(mx0)), b.Min.X, b.Max.X-1)
	maxX := clampInt(int(math.Ceil(mx1)), b.Min.X, b.Max.X-1)
	minY := clampInt(int(math.Floor(my0)), b.Min.Y, b.Max.Y-1)
	maxY := clampInt(int(math.Ceil(my1)), b.Min.Y, b.Max.Y-1)
	srcCX := cx + a.MagnifyOffsetX
	srcCY := cy + a.MagnifyOffsetY
	for y := minY; y <= maxY; y++ {
		sy := srcCY + (float64(y)-cy)/zoom
		for x := minX; x <= maxX; x++ {
			if !pointInAnnotationMask(a, x, y) {
				continue
			}
			sx := srcCX + (float64(x)-cx)/zoom
			dst.SetNRGBA(x, y, sampleBicubicNRGBA(orig, sx, sy))
		}
	}
	// Draw crisp loupe rim.
	rim := a
	rim.Filled = false
	rim.Pattern = PatternSolid
	if a.BrushShape == BrushEllipse {
		drawShapeEllipse(dst, rim, a.Color.ToNRGBA(), math.Max(2, a.StrokeWidth))
	} else {
		drawShapeRect(dst, rim, 0, a.Color.ToNRGBA(), math.Max(2, a.StrokeWidth))
	}
}

func applyEraserRegion(dst, orig *image.NRGBA, a Annotation) {
	if orig == nil {
		return
	}
	b := dst.Bounds().Intersect(orig.Bounds())
	if b.Empty() {
		return
	}
	if a.BrushShape == BrushFreehand && len(a.Points) >= 1 {
		rad := math.Max(5, a.StrokeWidth*0.5)
		r2 := rad * rad
		stampDisc := func(cx, cy float64) {
			minX := clampInt(int(math.Floor(cx-rad)), b.Min.X, b.Max.X-1)
			maxX := clampInt(int(math.Ceil(cx+rad)), b.Min.X, b.Max.X-1)
			minY := clampInt(int(math.Floor(cy-rad)), b.Min.Y, b.Max.Y-1)
			maxY := clampInt(int(math.Ceil(cy+rad)), b.Min.Y, b.Max.Y-1)
			for y := minY; y <= maxY; y++ {
				dy := float64(y) - cy
				for x := minX; x <= maxX; x++ {
					dx := float64(x) - cx
					if dx*dx+dy*dy <= r2 {
						dst.SetNRGBA(x, y, orig.NRGBAAt(x, y))
					}
				}
			}
		}
		stampDisc(a.Points[0].X, a.Points[0].Y)
		step := math.Max(1.5, rad*0.35)
		for i := 0; i < len(a.Points)-1; i++ {
			p0, p1 := a.Points[i], a.Points[i+1]
			dist := math.Hypot(p1.X-p0.X, p1.Y-p0.Y)
			n := max(1, int(math.Ceil(dist/step)))
			for k := 1; k <= n; k++ {
				t := float64(k) / float64(n)
				stampDisc(p0.X+(p1.X-p0.X)*t, p0.Y+(p1.Y-p0.Y)*t)
			}
		}
		return
	}
	x0, y0, x1, y1 := maskBounds(a)
	minX := clampInt(int(math.Floor(x0)), b.Min.X, b.Max.X-1)
	maxX := clampInt(int(math.Ceil(x1)), b.Min.X, b.Max.X-1)
	minY := clampInt(int(math.Floor(y0)), b.Min.Y, b.Max.Y-1)
	maxY := clampInt(int(math.Ceil(y1)), b.Min.Y, b.Max.Y-1)
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			if pointInAnnotationMask(a, x, y) {
				dst.SetNRGBA(x, y, orig.NRGBAAt(x, y))
			}
		}
	}
}

func stepBadgeRadius(a Annotation) float64 {
	if a.StrokeWidth > 0 {
		return math.Max(7.5, math.Min(36, a.StrokeWidth*0.5))
	}
	scale := clampInt(a.FontScale, 1, 10)
	return math.Max(8.5, float64(scale)*5.5)
}

func drawRing(img *image.NRGBA, cx, cy, outerR, innerR float64, c color.NRGBA) {
	if innerR < 0 {
		innerR = 0
	}
	x0 := int(math.Floor(cx - outerR - 1))
	x1 := int(math.Ceil(cx + outerR + 1))
	y0 := int(math.Floor(cy - outerR - 1))
	y1 := int(math.Ceil(cy + outerR + 1))
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			d := math.Hypot(float64(x)-cx, float64(y)-cy)
			if d > outerR+0.5 || d < innerR-0.5 {
				continue
			}
			covOuter := clamp01(outerR + 0.5 - d)
			covInner := clamp01(d - (innerR - 0.5))
			cov := math.Min(covOuter, covInner)
			if cov <= 0 {
				continue
			}
			ac := c
			ac.A = uint8(math.Round(float64(c.A) * cov))
			blendPixel(img, x, y, ac)
		}
	}
}

func fillSquareBadge(img *image.NRGBA, cx, cy, half float64, c color.NRGBA) {
	x0 := int(math.Floor(cx - half))
	x1 := int(math.Ceil(cx + half))
	y0 := int(math.Floor(cy - half))
	y1 := int(math.Ceil(cy + half))
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			blendPixel(img, x, y, c)
		}
	}
}

func strokeSquareBadge(img *image.NRGBA, cx, cy, half, thick float64, c color.NRGBA) {
	x0 := int(math.Floor(cx - half))
	x1 := int(math.Ceil(cx + half))
	y0 := int(math.Floor(cy - half))
	y1 := int(math.Ceil(cy + half))
	t := int(math.Max(1, math.Round(thick)))
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if x-x0 < t || x1-x < t || y-y0 < t || y1-y < t {
				blendPixel(img, x, y, c)
			}
		}
	}
}

func drawStepBadge(dst *image.NRGBA, a Annotation, c color.NRGBA) {
	r := stepBadgeRadius(a)
	borderW := math.Max(1.4, math.Min(2.4, r*0.14))
	ringW := math.Max(2.0, math.Min(4.0, r*0.20))
	label := fmt.Sprintf("%d", max(1, a.StepNumber))
	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	whiteHalo := color.NRGBA{R: 255, G: 255, B: 255, A: 235}

	textCX, textCY := a.X, a.Y
	textFG := white
	textOutline := color.NRGBA{}
	textOutlinePx := 0
	textBold := true

	switch a.NumberStyle {
	case NumberHollowCircle:
		// Crisp hollow ring with subtle contrast halo + bold colored digit inside
		drawRing(dst, a.X, a.Y, r+1.0, r-ringW-0.8, color.NRGBA{R: 255, G: 255, B: 255, A: 190})
		drawRing(dst, a.X, a.Y, r, r-ringW, c)
		textFG = c
		textOutline = color.NRGBA{R: 255, G: 255, B: 255, A: 210}
		textOutlinePx = 1
	case NumberFilledSquare:
		fillSquareBadge(dst, a.X, a.Y, r+borderW, whiteHalo)
		fillSquareBadge(dst, a.X, a.Y, r, c)
	case NumberHollowSquare:
		strokeSquareBadge(dst, a.X, a.Y, r+1.0, ringW+1.6, color.NRGBA{R: 255, G: 255, B: 255, A: 190})
		strokeSquareBadge(dst, a.X, a.Y, r, ringW, c)
		textFG = c
		textOutline = color.NRGBA{R: 255, G: 255, B: 255, A: 210}
		textOutlinePx = 1
	case NumberPin:
		// Teardrop map-pin badge: circle head slightly raised + tapered downward pointer to (a.X, a.Y + r*1.35)
		headCY := a.Y - r*0.25
		tipY := a.Y + r*1.25
		fillTriangle(dst, PointF{X: a.X - r*0.72, Y: headCY + r*0.42}, PointF{X: a.X + r*0.72, Y: headCY + r*0.42}, PointF{X: a.X, Y: tipY + borderW}, whiteHalo)
		drawDisc(dst, a.X, headCY, r+borderW, whiteHalo)
		fillTriangle(dst, PointF{X: a.X - r*0.66, Y: headCY + r*0.36}, PointF{X: a.X + r*0.66, Y: headCY + r*0.36}, PointF{X: a.X, Y: tipY}, c)
		drawDisc(dst, a.X, headCY, r, c)
		textCY = headCY
	case NumberPlain:
		textFG = c
		textOutline = whiteHalo
		textOutlinePx = max(2, int(math.Round(r*0.14)))
	default: // NumberFilledCircle
		drawDisc(dst, a.X, a.Y, r+borderW, whiteHalo)
		drawDisc(dst, a.X, a.Y, r, c)
	}

	glyphR := r
	if a.NumberStyle == NumberPlain {
		glyphR = r * 1.28
	}
	if drawCenteredBadgeGlyphOutlined(dst, textCX, textCY, glyphR, label, textFG, textOutline, textOutlinePx, textBold) {
		return
	}
	scale := max(1, int(math.Round(r/9.5)))
	if len(label) >= 2 && scale > 1 {
		scale = max(1, int(math.Floor(r/10.5)))
	}
	tw := len(label)*6*scale - scale
	th := 7 * scale
	tx := int(math.Round(textCX)) - tw/2
	ty := int(math.Round(textCY)) - th/2
	drawBitmapText(dst, tx, ty, label, scale, textFG, textOutline, textOutlinePx)
}

func drawTextAnnotation(dst *image.NRGBA, a Annotation, c color.NRGBA) {
	drawRichTextAnnotation(dst, a, c)
}

func boxBlurNRGBA(src *image.NRGBA, radius int) *image.NRGBA {
	if src == nil || radius <= 0 {
		return CloneNRGBA(src)
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	tmp := image.NewNRGBA(image.Rect(0, 0, w, h))
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))

	// Horizontal pass.
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var sr, sg, sb, sa, cnt int
			for dx := -radius; dx <= radius; dx++ {
				sx := clampInt(x+dx, 0, w-1)
				off := src.PixOffset(src.Bounds().Min.X+sx, src.Bounds().Min.Y+y)
				sr += int(src.Pix[off+0])
				sg += int(src.Pix[off+1])
				sb += int(src.Pix[off+2])
				sa += int(src.Pix[off+3])
				cnt++
			}
			off := tmp.PixOffset(x, y)
			tmp.Pix[off+0] = uint8(sr / cnt)
			tmp.Pix[off+1] = uint8(sg / cnt)
			tmp.Pix[off+2] = uint8(sb / cnt)
			tmp.Pix[off+3] = uint8(sa / cnt)
		}
	}
	// Vertical pass.
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var sr, sg, sb, sa, cnt int
			for dy := -radius; dy <= radius; dy++ {
				sy := clampInt(y+dy, 0, h-1)
				off := tmp.PixOffset(x, sy)
				sr += int(tmp.Pix[off+0])
				sg += int(tmp.Pix[off+1])
				sb += int(tmp.Pix[off+2])
				sa += int(tmp.Pix[off+3])
				cnt++
			}
			off := dst.PixOffset(x, y)
			dst.Pix[off+0] = uint8(sr / cnt)
			dst.Pix[off+1] = uint8(sg / cnt)
			dst.Pix[off+2] = uint8(sb / cnt)
			dst.Pix[off+3] = uint8(sa / cnt)
		}
	}
	return dst
}

// Compact 5x7 ASCII bitmap font for crisp zero-dependency text, step badges, and color cards.
var font5x7 = map[rune][7]uint8{
	' ': {0, 0, 0, 0, 0, 0, 0},
	'0': {0x0E, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0E},
	'1': {0x04, 0x0C, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'2': {0x0E, 0x11, 0x01, 0x02, 0x04, 0x08, 0x1F},
	'3': {0x1F, 0x02, 0x04, 0x02, 0x01, 0x11, 0x0E},
	'4': {0x02, 0x06, 0x0A, 0x12, 0x1F, 0x02, 0x02},
	'5': {0x1F, 0x10, 0x1E, 0x01, 0x01, 0x11, 0x0E},
	'6': {0x06, 0x08, 0x10, 0x1E, 0x11, 0x11, 0x0E},
	'7': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08},
	'8': {0x0E, 0x11, 0x11, 0x0E, 0x11, 0x11, 0x0E},
	'9': {0x0E, 0x11, 0x11, 0x0F, 0x01, 0x02, 0x0C},
	'A': {0x0E, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'B': {0x1E, 0x11, 0x11, 0x1E, 0x11, 0x11, 0x1E},
	'C': {0x0E, 0x11, 0x10, 0x10, 0x10, 0x11, 0x0E},
	'D': {0x1C, 0x12, 0x11, 0x11, 0x11, 0x12, 0x1C},
	'E': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x1F},
	'F': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x10},
	'G': {0x0E, 0x11, 0x10, 0x17, 0x11, 0x11, 0x0F},
	'H': {0x11, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'I': {0x0E, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'J': {0x07, 0x02, 0x02, 0x02, 0x02, 0x12, 0x0C},
	'K': {0x11, 0x12, 0x14, 0x18, 0x14, 0x12, 0x11},
	'L': {0x10, 0x10, 0x10, 0x10, 0x10, 0x10, 0x1F},
	'M': {0x11, 0x1B, 0x15, 0x15, 0x11, 0x11, 0x11},
	'N': {0x11, 0x19, 0x15, 0x13, 0x11, 0x11, 0x11},
	'O': {0x0E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'P': {0x1E, 0x11, 0x11, 0x1E, 0x10, 0x10, 0x10},
	'Q': {0x0E, 0x11, 0x11, 0x11, 0x15, 0x12, 0x0D},
	'R': {0x1E, 0x11, 0x11, 0x1E, 0x14, 0x12, 0x11},
	'S': {0x0F, 0x10, 0x10, 0x0E, 0x01, 0x01, 0x1E},
	'T': {0x1F, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'U': {0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'V': {0x11, 0x11, 0x11, 0x11, 0x11, 0x0A, 0x04},
	'W': {0x11, 0x11, 0x11, 0x15, 0x15, 0x1B, 0x11},
	'X': {0x11, 0x11, 0x0A, 0x04, 0x0A, 0x11, 0x11},
	'Y': {0x11, 0x11, 0x0A, 0x04, 0x04, 0x04, 0x04},
	'Z': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x10, 0x1F},
	'#': {0x0A, 0x0A, 0x1F, 0x0A, 0x1F, 0x0A, 0x0A},
	'(': {0x02, 0x04, 0x08, 0x08, 0x08, 0x04, 0x02},
	')': {0x08, 0x04, 0x02, 0x02, 0x02, 0x04, 0x08},
	',': {0x00, 0x00, 0x00, 0x00, 0x06, 0x04, 0x08},
	'.': {0x00, 0x00, 0x00, 0x00, 0x00, 0x06, 0x06},
	':': {0x00, 0x06, 0x06, 0x00, 0x06, 0x06, 0x00},
	'-': {0x00, 0x00, 0x00, 0x1F, 0x00, 0x00, 0x00},
	'+': {0x00, 0x04, 0x04, 0x1F, 0x04, 0x04, 0x00},
	'/': {0x01, 0x02, 0x02, 0x04, 0x08, 0x08, 0x10},
	'%': {0x18, 0x19, 0x02, 0x04, 0x08, 0x13, 0x03},
	'!': {0x04, 0x04, 0x04, 0x04, 0x04, 0x00, 0x04},
	'?': {0x0E, 0x11, 0x01, 0x02, 0x04, 0x00, 0x04},
}

func drawBitmapText(img *image.NRGBA, x0, y0 int, text string, scale int, fg, outline color.NRGBA, outlineW int) {
	if scale < 1 {
		scale = 1
	}
	if outlineW > 0 && outline.A > 0 {
		for oy := -outlineW; oy <= outlineW; oy++ {
			for ox := -outlineW; ox <= outlineW; ox++ {
				if ox == 0 && oy == 0 {
					continue
				}
				drawBitmapTextPass(img, x0+ox, y0+oy, text, scale, outline)
			}
		}
	}
	drawBitmapTextPass(img, x0, y0, text, scale, fg)
}

func drawBitmapTextPass(img *image.NRGBA, x0, y0 int, text string, scale int, col color.NRGBA) {
	cx := x0
	for _, r := range text {
		if r >= 'a' && r <= 'z' {
			r = r - 'a' + 'A'
		}
		glyph, ok := font5x7[r]
		if !ok {
			glyph = font5x7['?']
		}
		for row := 0; row < 7; row++ {
			bits := glyph[row]
			for colIdx := 0; colIdx < 5; colIdx++ {
				if bits&(1<<(4-colIdx)) != 0 {
					for sy := 0; sy < scale; sy++ {
						for sx := 0; sx < scale; sx++ {
							blendPixel(img, cx+colIdx*scale+sx, y0+row*scale+sy, col)
						}
					}
				}
			}
		}
		cx += 6 * scale
	}
}
