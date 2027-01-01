package screencap

import (
	"context"
	"image"
	"math"
	"sort"
	"strings"
)

// UIElement represents a detected desktop window or nested UI control in display-local logical DIPs.
type UIElement struct {
	ID       string
	ParentID string
	Title    string
	Role     string // "screen", "window", "panel", "control", "element"
	Bounds   image.Rectangle
	Depth    int
	PID      int
	Children []UIElement
}

// DetectUIElements builds a hierarchical UI element tree for visible windows on displayBounds,
// combining native OS child-control enumeration with fast visual sub-region analysis on frozenImg.
func DetectUIElements(
	ctx context.Context,
	windows []DetectedWindow,
	frozenImg *image.NRGBA,
	displayBounds image.Rectangle,
	scaleFactor float64,
	excludePID int,
) []UIElement {
	if displayBounds.Empty() {
		return nil
	}
	if scaleFactor <= 0 {
		scaleFactor = 1.0
	}
	dispLocal := image.Rect(0, 0, displayBounds.Dx(), displayBounds.Dy())
	nativeByWin := detectNativeChildElements(ctx, windows, displayBounds, scaleFactor, excludePID)

	roots := make([]UIElement, 0, len(windows))
	for idx, w := range windows {
		winID := formatElemID("win", idx)
		winElem := UIElement{
			ID:     winID,
			Title:  strings.TrimSpace(w.Title),
			Role:   "window",
			Bounds: w.Bounds.Intersect(dispLocal),
			Depth:  1,
			PID:    w.PID,
		}
		if winElem.Bounds.Dx() < 24 || winElem.Bounds.Dy() < 24 {
			continue
		}

		children := nativeByWin[idx]
		if len(children) == 0 && frozenImg != nil {
			children = DetectVisualSubElements(frozenImg, winElem.Bounds, displayBounds.Dx(), displayBounds.Dy(), winID)
		} else {
			for i := range children {
				children[i].ParentID = winID
				children[i].Bounds = children[i].Bounds.Intersect(winElem.Bounds)
			}
			children = filterValidElements(children, winElem.Bounds)
		}
		winElem.Children = children
		roots = append(roots, winElem)
	}
	return roots
}

// ElementHitStack returns the ordered containment chain from deepest child element up to the
// enclosing window and full display screen for cursor coordinate (x, y) in display-local DIPs.
// Index 0 is the most specific (deepest) element; the last entry is the full screen.
func ElementHitStack(roots []UIElement, x, y, displayW, displayH int) []UIElement {
	pt := image.Pt(x, y)
	var chain []UIElement

	var hitWin *UIElement
	var fallbackWin *UIElement
	for i := range roots {
		w := &roots[i]
		if !pt.In(w.Bounds) {
			continue
		}
		if displayW > 0 && displayH > 0 && w.Bounds.Dx() >= (displayW*98)/100 && w.Bounds.Dy() >= (displayH*98)/100 {
			if fallbackWin == nil {
				fallbackWin = w
			}
			continue
		}
		hitWin = w
		break
	}
	if hitWin == nil {
		hitWin = fallbackWin
	}

	if hitWin != nil {
		var descend func(node UIElement)
		descend = func(node UIElement) {
			// Check children smallest-area-first so nested controls win over container panels.
			var matching []UIElement
			for _, ch := range node.Children {
				if pt.In(ch.Bounds) {
					matching = append(matching, ch)
				}
			}
			sort.SliceStable(matching, func(i, j int) bool {
				ai := matching[i].Bounds.Dx() * matching[i].Bounds.Dy()
				aj := matching[j].Bounds.Dx() * matching[j].Bounds.Dy()
				return ai < aj
			})
			if len(matching) > 0 {
				descend(matching[0])
			}
			if len(chain) == 0 || chain[len(chain)-1].Bounds != node.Bounds {
				chain = append(chain, node)
			}
		}
		descend(*hitWin)
	}

	if displayW > 0 && displayH > 0 {
		screenRect := image.Rect(0, 0, displayW, displayH)
		if len(chain) == 0 || chain[len(chain)-1].Bounds != screenRect {
			chain = append(chain, UIElement{
				ID:     "screen",
				Title:  "Screen",
				Role:   "screen",
				Bounds: screenRect,
				Depth:  0,
			})
		}
	}
	return chain
}

// DetectVisualSubElements inspects a frozen screenshot image inside winBoundsDIP to find crisp
// rectangular UI containers (titlebars, sidebars, toolbars, content panes, cards) when the host
// compositor or toolkit does not expose native child HWND/X11 sub-windows.
func DetectVisualSubElements(img *image.NRGBA, winBoundsDIP image.Rectangle, dispW, dispH int, parentID string) []UIElement {
	if img == nil || dispW <= 0 || dispH <= 0 || winBoundsDIP.Dx() < 64 || winBoundsDIP.Dy() < 64 {
		return nil
	}
	sx := float64(img.Bounds().Dx()) / float64(dispW)
	sy := float64(img.Bounds().Dy()) / float64(dispH)
	if sx <= 0 || sy <= 0 {
		return nil
	}

	ix0 := clampInt(int(math.Round(float64(winBoundsDIP.Min.X)*sx)), img.Bounds().Min.X, img.Bounds().Max.X-1)
	iy0 := clampInt(int(math.Round(float64(winBoundsDIP.Min.Y)*sy)), img.Bounds().Min.Y, img.Bounds().Max.Y-1)
	ix1 := clampInt(int(math.Round(float64(winBoundsDIP.Max.X)*sx)), ix0+1, img.Bounds().Max.X)
	iy1 := clampInt(int(math.Round(float64(winBoundsDIP.Max.Y)*sy)), iy0+1, img.Bounds().Max.Y)
	wPx, hPx := ix1-ix0, iy1-iy0
	if wPx < 64 || hPx < 64 {
		return nil
	}

	// Scan horizontal and vertical structural separator lines across the window.
	hSplits := detectAxisSplits(img, ix0, iy0, wPx, hPx, true)
	vSplits := detectAxisSplits(img, ix0, iy0, wPx, hPx, false)

	var out []UIElement
	seq := 0
	addSub := func(rx0, ry0, rx1, ry1 int, role, title string) {
		dx0 := int(math.Round(float64(rx0) / sx))
		dy0 := int(math.Round(float64(ry0) / sy))
		dx1 := int(math.Round(float64(rx1) / sx))
		dy1 := int(math.Round(float64(ry1) / sy))
		r := image.Rect(dx0, dy0, dx1, dy1).Intersect(winBoundsDIP)
		if r.Dx() < 24 || r.Dy() < 20 {
			return
		}
		if r == winBoundsDIP {
			return
		}
		seq++
		out = append(out, UIElement{
			ID:       parentID + "." + formatElemID("sub", seq),
			ParentID: parentID,
			Title:    title,
			Role:     role,
			Bounds:   r,
			Depth:    2,
		})
	}

	yBounds := append([]int{iy0}, hSplits...)
	yBounds = append(yBounds, iy1)
	xBounds := append([]int{ix0}, vSplits...)
	xBounds = append(xBounds, ix1)

	// Add horizontal bands (header/toolbar/main/footer) and nested grid cells.
	for i := 0; i < len(yBounds)-1; i++ {
		bandY0, bandY1 := yBounds[i], yBounds[i+1]
		if bandY1-bandY0 < 20 {
			continue
		}
		role := "panel"
		if i == 0 && bandY1-bandY0 <= int(72*sy) {
			role = "toolbar"
		}
		addSub(ix0, bandY0, ix1, bandY1, role, "UI Panel")

		if len(vSplits) > 0 {
			for j := 0; j < len(xBounds)-1; j++ {
				cellX0, cellX1 := xBounds[j], xBounds[j+1]
				if cellX1-cellX0 < 24 {
					continue
				}
				if cellX0 == ix0 && cellX1 == ix1 {
					continue
				}
				addSub(cellX0, bandY0, cellX1, bandY1, "element", "UI Element")
			}
		}
	}

	// If no horizontal splits existed, still emit vertical split panes (sidebar / content).
	if len(hSplits) == 0 && len(vSplits) > 0 {
		for j := 0; j < len(xBounds)-1; j++ {
			cellX0, cellX1 := xBounds[j], xBounds[j+1]
			if cellX1-cellX0 < 24 {
				continue
			}
			addSub(cellX0, iy0, cellX1, iy1, "panel", "UI Pane")
		}
	}

	return filterValidElements(out, winBoundsDIP)
}

func detectAxisSplits(img *image.NRGBA, x0, y0, w, h int, horizontal bool) []int {
	const edgeThreshold = 26
	var splits []int
	minGap := 24
	if horizontal {
		stepX := max(1, w/64)
		lastY := y0
		for y := y0 + 18; y < y0+h-18; y++ {
			if y-lastY < minGap {
				continue
			}
			strong := 0
			total := 0
			for x := x0 + 6; x < x0+w-6; x += stepX {
				total++
				c1 := img.NRGBAAt(x, y-1)
				c2 := img.NRGBAAt(x, y)
				diff := absInt(int(c1.R)-int(c2.R)) + absInt(int(c1.G)-int(c2.G)) + absInt(int(c1.B)-int(c2.B))
				if diff >= edgeThreshold {
					strong++
				}
			}
			if total > 0 && strong*100 >= total*72 {
				splits = append(splits, y)
				lastY = y
				if len(splits) >= 6 {
					break
				}
			}
		}
		return splits
	}

	stepY := max(1, h/64)
	lastX := x0
	for x := x0 + 24; x < x0+w-24; x++ {
		if x-lastX < minGap {
			continue
		}
		strong := 0
		total := 0
		for y := y0 + 6; y < y0+h-6; y += stepY {
			total++
			c1 := img.NRGBAAt(x-1, y)
			c2 := img.NRGBAAt(x, y)
			diff := absInt(int(c1.R)-int(c2.R)) + absInt(int(c1.G)-int(c2.G)) + absInt(int(c1.B)-int(c2.B))
			if diff >= edgeThreshold {
				strong++
			}
		}
		if total > 0 && strong*100 >= total*72 {
			splits = append(splits, x)
			lastX = x
			if len(splits) >= 5 {
				break
			}
		}
	}
	return splits
}

func filterValidElements(in []UIElement, parentBounds image.Rectangle) []UIElement {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[image.Rectangle]bool, len(in))
	out := make([]UIElement, 0, len(in))
	for _, el := range in {
		b := el.Bounds.Intersect(parentBounds)
		if b.Dx() < 16 || b.Dy() < 16 || b == parentBounds || seen[b] {
			continue
		}
		seen[b] = true
		el.Bounds = b
		out = append(out, el)
	}
	return out
}

func formatElemID(prefix string, idx int) string {
	return prefix + "-" + itoaSimple(idx)
}

func itoaSimple(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
