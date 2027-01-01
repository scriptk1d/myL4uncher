package screencap

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
	"time"
)

// CaptureMode specifies which screen surface or canvas to capture.
type CaptureMode string

const (
	ModeFullScreen            CaptureMode = "fullscreen"
	ModeRegion                CaptureMode = "region"
	ModeActiveWindow          CaptureMode = "active_window"
	ModeWhiteboard            CaptureMode = "whiteboard"
	ModeTransparentWhiteboard CaptureMode = "transparent_whiteboard"
)

// SizeUnit selects how region dimensions are formatted and entered.
type SizeUnit string

const (
	UnitPX  SizeUnit = "px"
	UnitDIP SizeUnit = "dip"
)

// AspectRatio constrains interactive region selection or custom capture sizing.
type AspectRatio string

const (
	RatioFree AspectRatio = "free"
	Ratio1x1  AspectRatio = "1:1"
	Ratio4x3  AspectRatio = "4:3"
	Ratio3x2  AspectRatio = "3:2"
	Ratio16x9 AspectRatio = "16:9"
	Ratio21x9 AspectRatio = "21:9"
)

// CaptureOptions configures a single screen capture or whiteboard creation request.
type CaptureOptions struct {
	Mode          CaptureMode
	Region        image.Rectangle // Used when Mode == ModeRegion (empty means interactive or full screen)
	DisplayBounds image.Rectangle // Optional target display bounds in logical DIPs for multi-monitor fullscreen snip
	MultiDisplay  bool            // True when host has >1 active display
	DelaySec      int             // 0..30 seconds countdown before capture
	IncludeCursor bool            // Include OS mouse pointer when supported
	CornerRadius  int             // Optional rounded corner radius in pixels (0 = sharp)
	ScaleFactor   float64         // Display DPI scale factor (default 1.0)
	Unit          SizeUnit        // Unit for dimension display/input
	AspectRatio   AspectRatio     // Fixed aspect ratio constraint
	BoardWidth    int             // Whiteboard width in pixels (default 1280)
	BoardHeight   int             // Whiteboard height in pixels (default 720)
	BoardColor    color.NRGBA     // Opaque whiteboard fill color (default white)
}

// CaptureResult holds the captured RGBA frame and capture metadata.
type CaptureResult struct {
	Image      *image.NRGBA
	Region     image.Rectangle
	Mode       CaptureMode
	Backend    string
	CapturedAt time.Time
}

// BackendInfo describes an available or missing capture backend on the host OS.
type BackendInfo struct {
	Name      string
	Available bool
	Detail    string
}

// ConstrainRect applies an AspectRatio constraint to a rectangle anchored at its Min point.
func ConstrainRect(r image.Rectangle, ratio AspectRatio) image.Rectangle {
	r = r.Canon()
	w := r.Dx()
	h := r.Dy()
	if w <= 0 || h <= 0 || ratio == "" || ratio == RatioFree {
		return r
	}
	var target float64
	switch ratio {
	case Ratio1x1:
		target = 1.0
	case Ratio4x3:
		target = 4.0 / 3.0
	case Ratio3x2:
		target = 3.0 / 2.0
	case Ratio16x9:
		target = 16.0 / 9.0
	case Ratio21x9:
		target = 21.0 / 9.0
	default:
		return r
	}
	newH := int(math.Round(float64(w) / target))
	if newH < 1 {
		newH = 1
	}
	return image.Rect(r.Min.X, r.Min.Y, r.Min.X+w, r.Min.Y+newH)
}

// FormatDimension formats pixel dimensions according to the chosen unit and scale factor.
func FormatDimension(w, h int, unit SizeUnit, scale float64) string {
	if scale <= 0 {
		scale = 1.0
	}
	if unit == UnitDIP {
		dw := int(math.Round(float64(w) / scale))
		dh := int(math.Round(float64(h) / scale))
		return fmt.Sprintf("%d x %d dip", dw, dh)
	}
	return fmt.Sprintf("%d x %d px", w, h)
}

// NewWhiteboard creates a clean solid-color canvas for diagramming and annotation.
func NewWhiteboard(w, h int, bg color.NRGBA) *image.NRGBA {
	if w <= 0 {
		w = 1280
	}
	if h <= 0 {
		h = 720
	}
	if bg.A == 0 {
		bg = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		off := y * img.Stride
		for x := 0; x < w; x++ {
			img.Pix[off+0] = bg.R
			img.Pix[off+1] = bg.G
			img.Pix[off+2] = bg.B
			img.Pix[off+3] = bg.A
			off += 4
		}
	}
	return img
}

// NewTransparentWhiteboard creates a fully transparent RGBA canvas for overlay annotations.
func NewTransparentWhiteboard(w, h int) *image.NRGBA {
	if w <= 0 {
		w = 1280
	}
	if h <= 0 {
		h = 720
	}
	return image.NewNRGBA(image.Rect(0, 0, w, h))
}

// Capture acquires a frame according to opts, honoring DelaySec and optional rounded corners.
func Capture(ctx context.Context, opts CaptureOptions) (*CaptureResult, error) {
	if opts.Mode == "" {
		opts.Mode = ModeFullScreen
	}
	if opts.DelaySec > 0 {
		timer := time.NewTimer(time.Duration(opts.DelaySec) * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}

	switch opts.Mode {
	case ModeWhiteboard:
		img := NewWhiteboard(opts.BoardWidth, opts.BoardHeight, opts.BoardColor)
		if opts.CornerRadius > 0 {
			img = ApplyRoundedCorners(img, opts.CornerRadius)
		}
		return &CaptureResult{
			Image:      img,
			Region:     img.Bounds(),
			Mode:       opts.Mode,
			Backend:    "whiteboard",
			CapturedAt: time.Now(),
		}, nil
	case ModeTransparentWhiteboard:
		img := NewTransparentWhiteboard(opts.BoardWidth, opts.BoardHeight)
		return &CaptureResult{
			Image:      img,
			Region:     img.Bounds(),
			Mode:       opts.Mode,
			Backend:    "transparent-whiteboard",
			CapturedAt: time.Now(),
		}, nil
	}

	img, backend, region, err := captureNative(ctx, opts)
	if err != nil {
		return nil, err
	}
	if opts.Mode == ModeRegion && !opts.Region.Empty() {
		r := ConstrainRect(opts.Region, opts.AspectRatio)
		// Only post-crop if the native backend returned the uncropped full desktop rather than the region itself.
		alreadyCropped := img.Bounds().Dx() == opts.Region.Canon().Dx() && img.Bounds().Dy() == opts.Region.Canon().Dy()
		if alreadyCropped {
			if opts.AspectRatio != "" && opts.AspectRatio != RatioFree {
				localR := ConstrainRect(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()), opts.AspectRatio)
				img = Crop(img, localR)
			}
			region = r
		} else if r.Dx() > 0 && r.Dy() > 0 && r.Intersect(img.Bounds()).Dx() > 0 && r.Intersect(img.Bounds()).Dy() > 0 {
			img = Crop(img, r)
			region = r
		}
	}
	if opts.CornerRadius > 0 {
		img = ApplyRoundedCorners(img, opts.CornerRadius)
	}
	return &CaptureResult{
		Image:      img,
		Region:     region,
		Mode:       opts.Mode,
		Backend:    backend,
		CapturedAt: time.Now(),
	}, nil
}
