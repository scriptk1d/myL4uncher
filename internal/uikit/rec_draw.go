package uikit

import (
	"image/color"
	"math"
	"strconv"

	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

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
	if p == nil || r.W <= 0 || r.H <= 0 {
		return
	}
	if visible {
		for _, a := range items {
			drawOneNormalizedAnnotation(p, r, a)
		}
	}
	if preview != nil {
		drawOneNormalizedAnnotation(p, r, *preview)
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

func drawOneNormalizedAnnotation(p *ui.Painter, r ui.Rect, a screencap.Annotation) {
	c := a.Color.ToNRGBA()
	if c.A == 0 {
		c.A = 255
	}
	alpha := float32(c.A) / 255.0
	col := s.RGBA(c.R, c.G, c.B, alpha)
	sw := float32(a.StrokeWidth)
	if sw < 1.0 {
		sw = 3.0
	}

	toX := func(nx float64) float32 { return r.X + float32(nx)*r.W }
	toY := func(ny float64) float32 { return r.Y + float32(ny)*r.H }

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
	case screencap.ToolPencil:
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
			rad = float32(a.CornerRadius)
			if rad <= 0 {
				rad = min(14, min(box.W, box.H)*0.22)
			}
		}
		if a.Filled {
			p.Fill(box, s.RGBA(c.R, c.G, c.B, alpha*0.32), rad)
		}
		if a.Pattern != screencap.PatternSolid && a.Pattern != "" {
			p.StrokeDashed(box, col, rad, sw)
		} else {
			p.Border(box, col, sw, rad)
		}

	case screencap.ToolEllipse:
		box, ok := normBox()
		if !ok || box.W < 2 || box.H < 2 {
			return
		}
		cx, cy := box.X+box.W*0.5, box.Y+box.H*0.5
		radX, radY := box.W*0.5, box.H*0.5
		const segs = 44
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
		if a.Filled {
			p.FillPath(&path, s.RGBA(c.R, c.G, c.B, alpha*0.32))
		}
		applyNormDash(&path, a.Pattern, sw)
		p.StrokePath(&path, sw, col)

	case screencap.ToolMarker:
		markCol := s.RGBA(c.R, c.G, c.B, min(float32(0.45), alpha*0.42))
		if a.BrushShape == screencap.BrushFreehand && len(a.Points) >= 1 {
			mw := max(float32(10), sw*2.4)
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
		rad := float32(0)
		if a.BrushShape == screencap.BrushEllipse {
			rad = min(box.W, box.H) * 0.5
		}
		p.Fill(box, markCol, rad)

	case screencap.ToolMosaic:
		box, ok := normBox()
		if !ok || box.W < 4 || box.H < 4 {
			return
		}
		cell := float32(max(8, a.MosaicSize))
		if cell > 32 {
			cell = 32
		}
		p.Clip(box, 0, func() {
			for y := box.Y; y < box.Y+box.H; y += cell {
				rowIdx := int((y - box.Y) / cell)
				for x := box.X; x < box.X+box.W; x += cell {
					colIdx := int((x - box.X) / cell)
					shade := uint8(34)
					if (rowIdx+colIdx)%2 == 1 {
						shade = 56
					}
					p.Fill(ui.Rect{X: x, Y: y, W: min(cell, box.X+box.W-x), H: min(cell, box.Y+box.H-y)}, s.RGBA(shade, shade+4, shade+12, 0.90), 0)
				}
			}
		})
		p.Border(box, s.RGBA(255, 255, 255, 0.55), 1, 0)

	case screencap.ToolNumber:
		cx, cy := toX(a.X), toY(a.Y)
		rad := max(float32(9), min(float32(34), sw*0.5))
		if a.StrokeWidth < 12 {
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
