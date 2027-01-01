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
	if p == nil || r.W <= 0 || r.H <= 0 {
		return
	}
	if visible {
		for _, a := range items {
			drawOneNormalizedAnnotation(p, r, a)
		}
	}
	if !dragging {
		return
	}
	preview := screencap.Annotation{
		Tool:        activeTool,
		X:           dragStart.X,
		Y:           dragStart.Y,
		W:           dragCurr.X - dragStart.X,
		H:           dragCurr.Y - dragStart.Y,
		Color:       screencap.FromNRGBA(activeCol),
		StrokeWidth: 3.5,
	}
	if activeTool == screencap.ToolArrow {
		preview.Points = []screencap.PointF{dragStart, dragCurr}
	} else if activeTool == screencap.ToolPencil {
		preview.Points = dragPts
	}
	drawOneNormalizedAnnotation(p, r, preview)
}

func drawOneNormalizedAnnotation(p *ui.Painter, r ui.Rect, a screencap.Annotation) {
	c := a.Color.ToNRGBA()
	if c.A == 0 {
		c.A = 255
	}
	alpha := float32(c.A) / 255.0
	col := s.RGBA(c.R, c.G, c.B, alpha)
	sw := float32(a.StrokeWidth)
	if sw < 1.5 {
		sw = 3.0
	}

	toX := func(nx float64) float32 { return r.X + float32(nx)*r.W }
	toY := func(ny float64) float32 { return r.Y + float32(ny)*r.H }

	switch a.Tool {
	case screencap.ToolPencil:
		if len(a.Points) == 0 {
			return
		}
		if len(a.Points) == 1 {
			x, y := toX(a.Points[0].X), toY(a.Points[0].Y)
			rad := max(float32(2), sw*0.5)
			p.Fill(ui.Rect{X: x - rad, Y: y - rad, W: rad * 2, H: rad * 2}, col, rad)
			return
		}
		var path ui.Path
		path.MoveTo(toX(a.Points[0].X), toY(a.Points[0].Y))
		for i := 1; i < len(a.Points); i++ {
			path.LineTo(toX(a.Points[i].X), toY(a.Points[i].Y))
		}
		p.StrokePath(&path, sw, col)

	case screencap.ToolArrow:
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
		ux, uy := dx/dist, dy/dist
		headLen := math.Min(dist*0.45, math.Max(11, float64(sw)*4.2))
		headHalfW := headLen * 0.48
		shaftX := x1 - float32(ux*headLen*0.72)
		shaftY := y1 - float32(uy*headLen*0.72)
		var shaft ui.Path
		shaft.MoveTo(x0, y0)
		shaft.LineTo(shaftX, shaftY)
		p.StrokePath(&shaft, sw, col)

		bx := float64(x1) - ux*headLen
		by := float64(y1) - uy*headLen
		px, py := -uy*headHalfW, ux*headHalfW
		var head ui.Path
		head.MoveTo(x1, y1)
		head.LineTo(float32(bx+px), float32(by+py))
		head.LineTo(float32(bx-px), float32(by-py))
		head.Close()
		p.FillPath(&head, col)

	case screencap.ToolRect:
		x0, y0 := toX(a.X), toY(a.Y)
		x1, y1 := toX(a.X+a.W), toY(a.Y+a.H)
		rx, ry := min(x0, x1), min(y0, y1)
		rw, rh := max(x0, x1)-rx, max(y0, y1)-ry
		if rw < 1 || rh < 1 {
			return
		}
		p.Border(ui.Rect{X: rx, Y: ry, W: rw, H: rh}, col, sw, 0)

	case screencap.ToolEllipse:
		x0, y0 := toX(a.X), toY(a.Y)
		x1, y1 := toX(a.X+a.W), toY(a.Y+a.H)
		rx, ry := min(x0, x1), min(y0, y1)
		rw, rh := max(x0, x1)-rx, max(y0, y1)-ry
		if rw < 2 || rh < 2 {
			return
		}
		cx, cy := rx+rw*0.5, ry+rh*0.5
		radX, radY := rw*0.5, rh*0.5
		const segs = 40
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
		p.StrokePath(&path, sw, col)

	case screencap.ToolMarker:
		x0, y0 := toX(a.X), toY(a.Y)
		x1, y1 := toX(a.X+a.W), toY(a.Y+a.H)
		rx, ry := min(x0, x1), min(y0, y1)
		rw, rh := max(x0, x1)-rx, max(y0, y1)-ry
		if rw < 2 || rh < 2 {
			return
		}
		markCol := s.RGBA(c.R, c.G, c.B, 0.36)
		p.Fill(ui.Rect{X: rx, Y: ry, W: rw, H: rh}, markCol, 0)

	case screencap.ToolNumber:
		cx, cy := toX(a.X), toY(a.Y)
		rad := float32(11)
		p.Fill(ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}, col, rad)
		p.Border(ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}, s.RGB(255, 255, 255), 1.5, rad)
		num := a.StepNumber
		if num <= 0 {
			num = 1
		}
		lbl := strconv.Itoa(num)
		if tl := p.ShapeText(lbl, s.Of(s.FontSize(11), s.FontWeight(s.Semibold)), 60); tl != nil {
			p.Text(tl, cx-tl.Width*0.5, cy-tl.Height*0.5, s.RGB(255, 255, 255))
		}
	}
}
