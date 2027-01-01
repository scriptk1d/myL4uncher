package screencap

import (
	"image"
	"image/draw"
)

// ScrollDirection controls vertical or horizontal scrolling capture stitching.
type ScrollDirection string

const (
	ScrollVertical   ScrollDirection = "vertical"
	ScrollHorizontal ScrollDirection = "horizontal"
)

// StitchVertical stitches nextFrame below base by detecting the exact overlapping band
// using row-sampled sum-of-absolute-differences. Returns the stitched image and the number
// of newly appended pixel rows (0 if frames are identical).
func StitchVertical(base, nextFrame *image.NRGBA) (*image.NRGBA, int) {
	if base == nil {
		return CloneNRGBA(nextFrame), 0
	}
	if nextFrame == nil {
		return CloneNRGBA(base), 0
	}
	bw, bh := base.Bounds().Dx(), base.Bounds().Dy()
	nw, nh := nextFrame.Bounds().Dx(), nextFrame.Bounds().Dy()
	if bw <= 0 || bh <= 0 || nw <= 0 || nh <= 0 {
		return CloneNRGBA(base), 0
	}
	w := min(bw, nw)

	// Skip static scrollbars on right edge (last 18px) and thin header/border margins.
	sampleX0 := min(12, w/8)
	sampleX1 := max(sampleX0+1, w-min(22, w/6))
	stepX := max(1, (sampleX1-sampleX0)/48)

	// Compare a strip near the top of nextFrame against the bottom portion of base.
	// Allow up to 15% static sticky header at the top of nextFrame.
	stickyTop := min(nh/6, 64)
	matchStripH := min(32, max(8, (nh-stickyTop)/4))
	maxSearchOverlap := min(bh-1, nh-stickyTop)
	if maxSearchOverlap < matchStripH {
		return appendVertical(base, nextFrame, 0), nh
	}

	bestOverlap := 0
	bestScore := int64(1 << 60)

	// Candidate overlap is the number of rows from the bottom of base that overlap with nextFrame[stickyTop:].
	for overlap := matchStripH; overlap <= maxSearchOverlap; overlap++ {
		baseStartY := bh - overlap
		nextStartY := stickyTop
		var sad int64
		var count int64
		for dy := 0; dy < matchStripH; dy += 2 {
			by := base.Bounds().Min.Y + baseStartY + dy
			ny := nextFrame.Bounds().Min.Y + nextStartY + dy
			for x := sampleX0; x < sampleX1; x += stepX {
				bo := base.PixOffset(base.Bounds().Min.X+x, by)
				no := nextFrame.PixOffset(nextFrame.Bounds().Min.X+x, ny)
				sad += int64(absInt(int(base.Pix[bo+0]) - int(nextFrame.Pix[no+0])))
				sad += int64(absInt(int(base.Pix[bo+1]) - int(nextFrame.Pix[no+1])))
				sad += int64(absInt(int(base.Pix[bo+2]) - int(nextFrame.Pix[no+2])))
				count += 3
			}
			if sad > bestScore {
				break
			}
		}
		if count > 0 && sad < bestScore {
			bestScore = sad
			bestOverlap = overlap
		}
	}

	samplesPerStrip := int64(((matchStripH + 1) / 2) * (((sampleX1 - sampleX0) + stepX - 1) / stepX) * 3)
	avgDiff := float64(bestScore) / float64(max(1, samplesPerStrip))
	if avgDiff > 16.0 {
		// No reliable overlap detected; append cleanly with zero overlap.
		return appendVertical(base, nextFrame, 0), nh
	}

	// Effective overlap in nextFrame coordinates includes stickyTop.
	cutY := stickyTop + bestOverlap
	if cutY >= nh {
		return CloneNRGBA(base), 0
	}
	appended := nh - cutY
	return appendVertical(base, nextFrame, cutY), appended
}

func appendVertical(base, nextFrame *image.NRGBA, nextCutY int) *image.NRGBA {
	w := min(base.Bounds().Dx(), nextFrame.Bounds().Dx())
	bh := base.Bounds().Dy()
	addH := nextFrame.Bounds().Dy() - nextCutY
	if addH <= 0 {
		return CloneNRGBA(base)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, bh+addH))
	draw.Draw(dst, image.Rect(0, 0, w, bh), base, base.Bounds().Min, draw.Src)
	draw.Draw(dst, image.Rect(0, bh, w, bh+addH), nextFrame, image.Pt(nextFrame.Bounds().Min.X, nextFrame.Bounds().Min.Y+nextCutY), draw.Src)
	return dst
}

// StitchHorizontal stitches nextFrame to the right of base by detecting horizontal overlap.
func StitchHorizontal(base, nextFrame *image.NRGBA) (*image.NRGBA, int) {
	if base == nil {
		return CloneNRGBA(nextFrame), 0
	}
	if nextFrame == nil {
		return CloneNRGBA(base), 0
	}
	bw, bh := base.Bounds().Dx(), base.Bounds().Dy()
	nw, nh := nextFrame.Bounds().Dx(), nextFrame.Bounds().Dy()
	if bw <= 0 || bh <= 0 || nw <= 0 || nh <= 0 {
		return CloneNRGBA(base), 0
	}
	h := min(bh, nh)
	sampleY0 := min(12, h/8)
	sampleY1 := max(sampleY0+1, h-min(22, h/6))
	stepY := max(1, (sampleY1-sampleY0)/48)

	matchStripW := min(32, max(8, nw/4))
	maxSearchOverlap := min(bw-1, nw)
	if maxSearchOverlap < matchStripW {
		return appendHorizontal(base, nextFrame, 0), nw
	}

	bestOverlap := 0
	bestScore := int64(1 << 60)
	for overlap := matchStripW; overlap <= maxSearchOverlap; overlap++ {
		baseStartX := bw - overlap
		var sad int64
		for dx := 0; dx < matchStripW; dx += 2 {
			bx := base.Bounds().Min.X + baseStartX + dx
			nx := nextFrame.Bounds().Min.X + dx
			for y := sampleY0; y < sampleY1; y += stepY {
				bo := base.PixOffset(bx, base.Bounds().Min.Y+y)
				no := nextFrame.PixOffset(nx, nextFrame.Bounds().Min.Y+y)
				sad += int64(absInt(int(base.Pix[bo+0]) - int(nextFrame.Pix[no+0])))
				sad += int64(absInt(int(base.Pix[bo+1]) - int(nextFrame.Pix[no+1])))
				sad += int64(absInt(int(base.Pix[bo+2]) - int(nextFrame.Pix[no+2])))
			}
			if sad > bestScore {
				break
			}
		}
		if sad < bestScore {
			bestScore = sad
			bestOverlap = overlap
		}
	}

	samplesPerStrip := int64(((matchStripW + 1) / 2) * (((sampleY1 - sampleY0) + stepY - 1) / stepY) * 3)
	avgDiff := float64(bestScore) / float64(max(1, samplesPerStrip))
	if avgDiff > 16.0 {
		return appendHorizontal(base, nextFrame, 0), nw
	}
	if bestOverlap >= nw {
		return CloneNRGBA(base), 0
	}
	return appendHorizontal(base, nextFrame, bestOverlap), nw - bestOverlap
}

func appendHorizontal(base, nextFrame *image.NRGBA, nextCutX int) *image.NRGBA {
	h := min(base.Bounds().Dy(), nextFrame.Bounds().Dy())
	bw := base.Bounds().Dx()
	addW := nextFrame.Bounds().Dx() - nextCutX
	if addW <= 0 {
		return CloneNRGBA(base)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, bw+addW, h))
	draw.Draw(dst, image.Rect(0, 0, bw, h), base, base.Bounds().Min, draw.Src)
	draw.Draw(dst, image.Rect(bw, 0, bw+addW, h), nextFrame, image.Pt(nextFrame.Bounds().Min.X+nextCutX, nextFrame.Bounds().Min.Y), draw.Src)
	return dst
}

// ScrollStitchSession accumulates sequential viewport frames for Super Snip long scrolling captures.
type ScrollStitchSession struct {
	Direction ScrollDirection
	Composite *image.NRGBA
	Frames    int
	undoStack []*image.NRGBA
}

// NewScrollStitchSession initializes a scrolling stitch accumulator from initialFrame.
func NewScrollStitchSession(initialFrame *image.NRGBA, dir ScrollDirection) *ScrollStitchSession {
	if dir == "" {
		dir = ScrollVertical
	}
	return &ScrollStitchSession{
		Direction: dir,
		Composite: CloneNRGBA(initialFrame),
		Frames:    1,
	}
}

// Append stitches nextFrame onto Composite and returns pixels added.
func (s *ScrollStitchSession) Append(nextFrame *image.NRGBA) int {
	if nextFrame == nil {
		return 0
	}
	if s.Composite == nil {
		s.Composite = CloneNRGBA(nextFrame)
		s.Frames = 1
		return nextFrame.Bounds().Dy()
	}
	prev := CloneNRGBA(s.Composite)
	var stitched *image.NRGBA
	var added int
	if s.Direction == ScrollHorizontal {
		stitched, added = StitchHorizontal(s.Composite, nextFrame)
	} else {
		stitched, added = StitchVertical(s.Composite, nextFrame)
	}
	if added > 0 {
		s.undoStack = append(s.undoStack, prev)
		if len(s.undoStack) > 25 {
			s.undoStack = s.undoStack[len(s.undoStack)-25:]
		}
		s.Composite = stitched
		s.Frames++
	}
	return added
}

// UndoFrame reverts the most recent stitched frame.
func (s *ScrollStitchSession) UndoFrame() bool {
	if len(s.undoStack) == 0 {
		return false
	}
	s.Composite = s.undoStack[len(s.undoStack)-1]
	s.undoStack = s.undoStack[:len(s.undoStack)-1]
	if s.Frames > 1 {
		s.Frames--
	}
	return true
}
