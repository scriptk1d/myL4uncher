package screencap

import (
	"context"
	"encoding/json"
	"image"
	"regexp"
	"strconv"
	"strings"
)

// DetectedWindow describes a visible desktop window's logical bounds relative to a target display.
type DetectedWindow struct {
	Title  string
	Bounds image.Rectangle // Logical DIP coordinates relative to target display (0,0 .. dispW,dispH)
	PID    int
}

// DetectVisibleWindows enumerates visible normal desktop windows intersecting displayBounds,
// ordered from frontmost (top of Z-order) to backmost, converted into display-local logical DIPs.
func DetectVisibleWindows(ctx context.Context, displayBounds image.Rectangle, scaleFactor float64, excludePID int) []DetectedWindow {
	if displayBounds.Empty() {
		return nil
	}
	if scaleFactor <= 0 {
		scaleFactor = 1.0
	}
	raw := detectVisibleWindowsNative(ctx, displayBounds, scaleFactor, excludePID)
	dispLocal := image.Rect(0, 0, displayBounds.Dx(), displayBounds.Dy())
	out := make([]DetectedWindow, 0, len(raw))
	for _, w := range raw {
		if excludePID > 0 && w.PID == excludePID {
			continue
		}
		titleTrim := strings.TrimSpace(w.Title)
		if titleTrim == "myL4uncher" || titleTrim == "myL4uncher Super Panel" ||
			strings.Contains(titleTrim, "myL4uncher Snip Overlay") ||
			strings.Contains(titleTrim, "Live Recording Annotations") {
			continue
		}
		local := w.Bounds.Sub(displayBounds.Min).Intersect(dispLocal)
		if local.Dx() < 24 || local.Dy() < 24 {
			continue
		}
		out = append(out, DetectedWindow{
			Title:  strings.TrimSpace(w.Title),
			Bounds: local,
			PID:    w.PID,
		})
	}
	return out
}

// HitTestWindow returns the frontmost visible window containing (x, y) in display-local DIPs.
// Because windows are ordered frontmost-to-backmost (or when overlapping at the same level,
// child/dialog windows are smaller than full-desktop wallpaper windows), it returns the first
// non-desktop-sized window hit, falling back to full-display bounds if none match.
func HitTestWindow(windows []DetectedWindow, x, y int, displayW, displayH int) (DetectedWindow, bool) {
	pt := image.Pt(x, y)
	var fallback *DetectedWindow
	for i := range windows {
		w := &windows[i]
		if !pt.In(w.Bounds) {
			continue
		}
		// Skip desktop/wallpaper shell surfaces that cover >=98% of the screen unless nothing else matches.
		if displayW > 0 && displayH > 0 && w.Bounds.Dx() >= (displayW*98)/100 && w.Bounds.Dy() >= (displayH*98)/100 {
			if fallback == nil {
				fallback = w
			}
			continue
		}
		return *w, true
	}
	if fallback != nil {
		return *fallback, true
	}
	if displayW > 0 && displayH > 0 {
		return DetectedWindow{
			Title:  "Screen",
			Bounds: image.Rect(0, 0, displayW, displayH),
		}, false
	}
	return DetectedWindow{}, false
}

// --- Pure-Go Parsers for Linux Wayland / X11 Compositors (Unit-Testable on All OSes) ---

var (
	reKWinGeom      = regexp.MustCompile(`(-?\d+(?:\.\d+)?)\s*,\s*(-?\d+(?:\.\d+)?)\s+([0-9]+(?:\.\d+)?)\s*x\s*([0-9]+(?:\.\d+)?)`)
	reKWinGeom4     = regexp.MustCompile(`(-?\d+(?:\.\d+)?)\s*,\s*(-?\d+(?:\.\d+)?)\s*,\s*([0-9]+(?:\.\d+)?)\s*,\s*([0-9]+(?:\.\d+)?)`)
	reKWinPair      = regexp.MustCompile(`(-?\d+(?:\.\d+)?)\s*[,xX]\s*(-?\d+(?:\.\d+)?)`)
	reXWinLine      = regexp.MustCompile(`^\s*(0x[0-9a-fA-F]+)\s+(?:"([^"]*)"|\(has no name\)).*?:\s+\([^\)]*\)\s+(\d+)x(\d+)\+(-?\d+)\+(-?\d+)\s+\+(-?\d+)\+(-?\d+)`)
)

// ParseKWinSupportInfo parses visible normal windows from `org.kde.KWin.supportInformation` output
// across KDE Plasma 5 and KDE Plasma 6 Wayland/X11, returning frontmost-first order.
func ParseKWinSupportInfo(dump string) []DetectedWindow {
	// KWin supportInformation lists windows under "Windows" / "=== Windows ===" / "Client" blocks in stacking order (bottom-to-top).
	idx := strings.Index(dump, "\nWindows\n")
	if idx < 0 {
		idx = strings.Index(dump, "=== Windows ===")
	}
	if idx < 0 {
		idx = strings.Index(dump, "Screens\n")
	}
	section := dump
	if idx >= 0 {
		section = dump[idx:]
	}

	type kwinBlock struct {
		caption     string
		resClass    string
		x, y, w, h  int
		hasPos      bool
		hasSize     bool
		hasGeom     bool
		minimized   bool
		hidden      bool
		deleted     bool
		desktopWin  bool
		dockWin     bool
		popupWin    bool
		pid         int
		inWinRecord bool
	}

	var blocks []kwinBlock
	var cur kwinBlock
	flush := func() {
		if !cur.inWinRecord {
			return
		}
		if !cur.minimized && !cur.hidden && !cur.deleted && !cur.desktopWin && !cur.dockWin && !cur.popupWin &&
			((cur.hasPos && cur.hasSize) || cur.hasGeom) && cur.w >= 24 && cur.h >= 24 {
			if cur.caption == "" {
				cur.caption = cur.resClass
			}
			blocks = append(blocks, cur)
		}
		cur = kwinBlock{}
	}

	parseFloatInt := func(s string) (int, bool) {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil {
			return 0, false
		}
		if f < 0 {
			return int(f - 0.5), true
		}
		return int(f + 0.5), true
	}

	for _, rawLine := range strings.Split(section, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "window ") || strings.HasPrefix(lower, "client ") ||
			strings.HasPrefix(lower, "x11window") || strings.HasPrefix(lower, "xdgtoplevelwindow") ||
			strings.HasPrefix(lower, "waylandwindow") || strings.HasPrefix(lower, "internalwindow") ||
			strings.HasPrefix(lower, "kwin::") {
			flush()
			cur.inWinRecord = true
			if strings.Contains(lower, "popup") || strings.Contains(lower, "layer") {
				cur.popupWin = true
			}
			continue
		}
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:colon]))
		val := strings.TrimSpace(line[colon+1:])

		if key == "caption" {
			if cur.inWinRecord && ((cur.hasPos && cur.hasSize) || cur.hasGeom) {
				flush()
			}
			cur.inWinRecord = true
			cur.caption = strings.Trim(val, `"'`)
			continue
		}
		if !cur.inWinRecord {
			continue
		}

		switch key {
		case "resourceclass", "resource class", "desktopfilename", "desktop file name":
			if cur.resClass == "" {
				cur.resClass = strings.Trim(val, `"'`)
			}
		case "position", "pos":
			if m := reKWinPair.FindStringSubmatch(val); len(m) == 3 {
				x, ok1 := parseFloatInt(m[1])
				y, ok2 := parseFloatInt(m[2])
				if ok1 && ok2 {
					cur.x, cur.y, cur.hasPos = x, y, true
				}
			}
		case "size":
			if m := reKWinPair.FindStringSubmatch(val); len(m) == 3 {
				w, ok1 := parseFloatInt(m[1])
				h, ok2 := parseFloatInt(m[2])
				if ok1 && ok2 {
					cur.w, cur.h, cur.hasSize = w, h, true
				}
			}
		case "geometry", "framegeometry", "frame geometry", "buffergeometry", "clientgeometry":
			if m := reKWinGeom.FindStringSubmatch(val); len(m) == 5 {
				x, _ := parseFloatInt(m[1])
				y, _ := parseFloatInt(m[2])
				w, _ := parseFloatInt(m[3])
				h, _ := parseFloatInt(m[4])
				cur.x, cur.y, cur.w, cur.h, cur.hasGeom = x, y, w, h, true
			} else if m := reKWinGeom4.FindStringSubmatch(val); len(m) == 5 {
				x, _ := parseFloatInt(m[1])
				y, _ := parseFloatInt(m[2])
				w, _ := parseFloatInt(m[3])
				h, _ := parseFloatInt(m[4])
				cur.x, cur.y, cur.w, cur.h, cur.hasGeom = x, y, w, h, true
			}
		case "minimized":
			cur.minimized = strings.EqualFold(val, "true") || val == "1"
		case "hidden", "is hidden", "hiddenbyshowdesktop":
			if strings.EqualFold(val, "true") || val == "1" {
				cur.hidden = true
			}
		case "deleted", "zombie":
			cur.deleted = strings.EqualFold(val, "true") || val == "1"
		case "desktopwindow", "is desktop":
			cur.desktopWin = strings.EqualFold(val, "true") || val == "1"
		case "dock", "is dock", "panel":
			cur.dockWin = strings.EqualFold(val, "true") || val == "1"
		case "windowtype", "window type":
			lv := strings.ToLower(val)
			if strings.Contains(lv, "desktop") {
				cur.desktopWin = true
			}
			if strings.Contains(lv, "dock") || strings.Contains(lv, "panel") {
				cur.dockWin = true
			}
		case "pid":
			if p, err := strconv.Atoi(val); err == nil {
				cur.pid = p
			}
		}
	}
	flush()

	// Reverse stacking order so frontmost (top of stack) comes first.
	out := make([]DetectedWindow, 0, len(blocks))
	for i := len(blocks) - 1; i >= 0; i-- {
		b := blocks[i]
		out = append(out, DetectedWindow{
			Title:  b.caption,
			Bounds: image.Rect(b.x, b.y, b.x+b.w, b.y+b.h),
			PID:    b.pid,
		})
	}
	return out
}

// ParseHyprctlClientsJSON parses visible mapped windows from `hyprctl clients -j`.
func ParseHyprctlClientsJSON(data []byte) []DetectedWindow {
	var clients []struct {
		Title  string `json:"title"`
		At     [2]int `json:"at"`
		Size   [2]int `json:"size"`
		Mapped bool   `json:"mapped"`
		Hidden bool   `json:"hidden"`
		PID    int    `json:"pid"`
		Pinned bool   `json:"pinned"`
	}
	if err := json.Unmarshal(data, &clients); err != nil {
		return nil
	}
	out := make([]DetectedWindow, 0, len(clients))
	for _, c := range clients {
		if !c.Mapped || c.Hidden || c.Size[0] < 24 || c.Size[1] < 24 {
			continue
		}
		out = append(out, DetectedWindow{
			Title:  c.Title,
			Bounds: image.Rect(c.At[0], c.At[1], c.At[0]+c.Size[0], c.At[1]+c.Size[1]),
			PID:    c.PID,
		})
	}
	return out
}

type swayNode struct {
	Name          string     `json:"name"`
	Type          string     `json:"type"`
	Visible       bool       `json:"visible"`
	PID           int        `json:"pid"`
	Rect          swayRect   `json:"rect"`
	Nodes         []swayNode `json:"nodes"`
	FloatingNodes []swayNode `json:"floating_nodes"`
}

type swayRect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// ParseSwayTreeJSON parses visible windows from `swaymsg -t get_tree` (floating windows first, then tiled).
func ParseSwayTreeJSON(data []byte) []DetectedWindow {
	var root swayNode
	if err := json.Unmarshal(data, &root); err != nil {
		return nil
	}
	var floating, tiled []DetectedWindow
	var walk func(n swayNode, isFloat bool)
	walk = func(n swayNode, isFloat bool) {
		for i := len(n.FloatingNodes) - 1; i >= 0; i-- {
			walk(n.FloatingNodes[i], true)
		}
		for i := len(n.Nodes) - 1; i >= 0; i-- {
			walk(n.Nodes[i], isFloat)
		}
		if (n.PID > 0 || n.Type == "con" || n.Type == "floating_con") && len(n.Nodes) == 0 && len(n.FloatingNodes) == 0 {
			if n.Visible && n.Rect.Width >= 24 && n.Rect.Height >= 24 {
				dw := DetectedWindow{
					Title:  n.Name,
					Bounds: image.Rect(n.Rect.X, n.Rect.Y, n.Rect.X+n.Rect.Width, n.Rect.Y+n.Rect.Height),
					PID:    n.PID,
				}
				if isFloat {
					floating = append(floating, dw)
				} else {
					tiled = append(tiled, dw)
				}
			}
		}
	}
	walk(root, false)
	return append(floating, tiled...)
}

// XWinCandidate holds a parsed X11 child window and its hex window ID for viewability filtering.
type XWinCandidate struct {
	ID     string
	Window DetectedWindow
}

// ParseXWinInfoCandidates parses top-level X11 windows and their hex IDs from `xwininfo -root -children` (frontmost first).
func ParseXWinInfoCandidates(out string) []XWinCandidate {
	lines := strings.Split(out, "\n")
	var parsed []XWinCandidate
	for _, line := range lines {
		m := reXWinLine.FindStringSubmatch(line)
		if len(m) != 9 {
			continue
		}
		wid := m[1]
		title := m[2]
		w, _ := strconv.Atoi(m[3])
		h, _ := strconv.Atoi(m[4])
		absX, _ := strconv.Atoi(m[7])
		absY, _ := strconv.Atoi(m[8])
		if w < 32 || h < 32 {
			continue
		}
		parsed = append(parsed, XWinCandidate{
			ID: wid,
			Window: DetectedWindow{
				Title:  title,
				Bounds: image.Rect(absX, absY, absX+w, absY+h),
			},
		})
	}
	// xwininfo -root -children outputs stacking order bottom-to-top; reverse for frontmost-first.
	for i, j := 0, len(parsed)-1; i < j; i, j = i+1, j-1 {
		parsed[i], parsed[j] = parsed[j], parsed[i]
	}
	return parsed
}

// ParseXWinInfoChildren parses top-level X11 windows from `xwininfo -root -children` (frontmost first).
func ParseXWinInfoChildren(out string) []DetectedWindow {
	cands := ParseXWinInfoCandidates(out)
	wins := make([]DetectedWindow, 0, len(cands))
	for _, c := range cands {
		wins = append(wins, c.Window)
	}
	return wins
}
