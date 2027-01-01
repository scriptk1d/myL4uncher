//go:build linux

package screencap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
	"strings"
)

// ProbeCaptureBackends reports which Linux screen capture tools are installed.
func ProbeCaptureBackends() []BackendInfo {
	candidates := []struct {
		name   string
		detail string
	}{
		{"grim", "Wayland (wlroots) native capture"},
		{"slurp", "Wayland interactive region selector"},
		{"spectacle", "KDE Plasma Wayland/X11 capture"},
		{"gnome-screenshot", "GNOME Wayland/X11 capture"},
		{"maim", "X11 fast region/window capture"},
		{"scrot", "X11 lightweight capture"},
		{"import", "ImageMagick X11 capture"},
	}
	out := make([]BackendInfo, 0, len(candidates))
	for _, c := range candidates {
		_, err := exec.LookPath(c.name)
		out = append(out, BackendInfo{
			Name:      c.name,
			Available: err == nil,
			Detail:    c.detail,
		})
	}
	return out
}

func captureNative(ctx context.Context, opts CaptureOptions) (*image.NRGBA, string, image.Rectangle, error) {
	isWayland := isWaylandSession()

	if isWayland {
		if img, err := captureWithGrim(ctx, opts); err == nil {
			return img, "grim", img.Bounds(), nil
		}
		if img, err := captureWithSpectacle(ctx, opts); err == nil {
			return img, "spectacle", img.Bounds(), nil
		}
		if img, err := captureWithGnomeScreenshot(ctx, opts); err == nil {
			return img, "gnome-screenshot", img.Bounds(), nil
		}
	}

	if img, err := captureWithMaim(ctx, opts); err == nil {
		return img, "maim", img.Bounds(), nil
	}
	if img, err := captureWithScrot(ctx, opts); err == nil {
		return img, "scrot", img.Bounds(), nil
	}
	if img, err := captureWithImport(ctx, opts); err == nil {
		return img, "import", img.Bounds(), nil
	}
	if !isWayland {
		if img, err := captureWithSpectacle(ctx, opts); err == nil {
			return img, "spectacle", img.Bounds(), nil
		}
		if img, err := captureWithGnomeScreenshot(ctx, opts); err == nil {
			return img, "gnome-screenshot", img.Bounds(), nil
		}
	}

	return nil, "", image.Rectangle{}, errors.New("no Linux screen capture tool found (install grim+slurp for Wayland, or maim/scrot/spectacle/gnome-screenshot)")
}

func decodeToNRGBA(data []byte) (*image.NRGBA, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return ToNRGBA(src), nil
}

func createTempPNGPath(prefix string) (string, func(), error) {
	f, err := os.CreateTemp("", prefix+"-*.png")
	if err != nil {
		return "", func() {}, err
	}
	name := f.Name()
	_ = f.Close()
	return name, func() { _ = os.Remove(name) }, nil
}

func captureWithGrim(ctx context.Context, opts CaptureOptions) (*image.NRGBA, error) {
	bin, err := exec.LookPath("grim")
	if err != nil {
		return nil, err
	}
	args := []string{}
	if opts.IncludeCursor {
		args = append(args, "-c")
	}
	if opts.Mode == ModeRegion {
		if !opts.Region.Empty() {
			r := opts.Region.Canon()
			args = append(args, "-g", fmt.Sprintf("%d,%d %dx%d", r.Min.X, r.Min.Y, r.Dx(), r.Dy()))
		} else if slurpBin, err := exec.LookPath("slurp"); err == nil {
			geomBytes, err := exec.CommandContext(ctx, slurpBin).Output()
			if err != nil {
				return nil, err
			}
			if geom := strings.TrimSpace(string(geomBytes)); geom != "" {
				args = append(args, "-g", geom)
			}
		}
	}
	args = append(args, "-")
	out, err := exec.CommandContext(ctx, bin, args...).Output()
	if err != nil {
		return nil, err
	}
	return decodeToNRGBA(out)
}

func captureWithSpectacle(ctx context.Context, opts CaptureOptions) (*image.NRGBA, error) {
	bin, err := exec.LookPath("spectacle")
	if err != nil {
		return nil, err
	}
	tmp, cleanup, err := createTempPNGPath("myl4uncher-cap-spectacle")
	if err != nil {
		return nil, err
	}
	defer cleanup()

	args := []string{"-b", "-n", "-o", tmp}
	switch {
	case opts.Mode == ModeActiveWindow:
		args = append(args, "-a")
	case opts.Mode == ModeRegion && opts.Region.Empty():
		args = append(args, "-r")
	default:
		args = append(args, "-f")
	}
	if opts.IncludeCursor {
		args = append(args, "-p")
	}
	if err := exec.CommandContext(ctx, bin, args...).Run(); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(tmp)
	if err != nil {
		return nil, err
	}
	img, err := decodeToNRGBA(data)
	if err != nil {
		return nil, err
	}
	if opts.Mode == ModeRegion && !opts.Region.Empty() {
		img = Crop(img, opts.Region)
	}
	return img, nil
}

func captureWithGnomeScreenshot(ctx context.Context, opts CaptureOptions) (*image.NRGBA, error) {
	bin, err := exec.LookPath("gnome-screenshot")
	if err != nil {
		return nil, err
	}
	tmp, cleanup, err := createTempPNGPath("myl4uncher-cap-gnome")
	if err != nil {
		return nil, err
	}
	defer cleanup()

	args := []string{"-f", tmp}
	switch {
	case opts.Mode == ModeActiveWindow:
		args = append(args, "-w")
	case opts.Mode == ModeRegion && opts.Region.Empty():
		args = append(args, "-a")
	}
	if opts.IncludeCursor {
		args = append(args, "-p")
	}
	if err := exec.CommandContext(ctx, bin, args...).Run(); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(tmp)
	if err != nil {
		return nil, err
	}
	img, err := decodeToNRGBA(data)
	if err != nil {
		return nil, err
	}
	if opts.Mode == ModeRegion && !opts.Region.Empty() {
		img = Crop(img, opts.Region)
	}
	return img, nil
}

func captureWithMaim(ctx context.Context, opts CaptureOptions) (*image.NRGBA, error) {
	bin, err := exec.LookPath("maim")
	if err != nil {
		return nil, err
	}
	args := []string{"-f", "png"}
	if !opts.IncludeCursor {
		args = append(args, "-u")
	}
	if opts.Mode == ModeRegion {
		if !opts.Region.Empty() {
			r := opts.Region.Canon()
			args = append(args, "-g", fmt.Sprintf("%dx%d+%d+%d", r.Dx(), r.Dy(), r.Min.X, r.Min.Y))
		} else {
			args = append(args, "-s")
		}
	} else if opts.Mode == ModeActiveWindow {
		if xdo, err := exec.LookPath("xdotool"); err == nil {
			if wid, err := exec.CommandContext(ctx, xdo, "getactivewindow").Output(); err == nil {
				if id := strings.TrimSpace(string(wid)); id != "" {
					args = append(args, "-i", id)
				}
			}
		}
	}
	out, err := exec.CommandContext(ctx, bin, args...).Output()
	if err != nil {
		return nil, err
	}
	return decodeToNRGBA(out)
}

func captureWithScrot(ctx context.Context, opts CaptureOptions) (*image.NRGBA, error) {
	bin, err := exec.LookPath("scrot")
	if err != nil {
		return nil, err
	}
	tmp, cleanup, err := createTempPNGPath("myl4uncher-cap-scrot")
	if err != nil {
		return nil, err
	}
	defer cleanup()

	args := []string{"-o", tmp}
	if opts.Mode == ModeActiveWindow {
		args = append(args, "-u")
	}
	if opts.IncludeCursor {
		args = append(args, "-p")
	}
	if err := exec.CommandContext(ctx, bin, args...).Run(); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(tmp)
	if err != nil {
		return nil, err
	}
	img, err := decodeToNRGBA(data)
	if err != nil {
		return nil, err
	}
	if opts.Mode == ModeRegion && !opts.Region.Empty() {
		img = Crop(img, opts.Region)
	}
	return img, nil
}

func captureWithImport(ctx context.Context, opts CaptureOptions) (*image.NRGBA, error) {
	bin, err := exec.LookPath("import")
	if err != nil {
		return nil, err
	}
	args := []string{"-window", "root", "png:-"}
	out, err := exec.CommandContext(ctx, bin, args...).Output()
	if err != nil {
		return nil, err
	}
	img, err := decodeToNRGBA(out)
	if err != nil {
		return nil, err
	}
	if opts.Mode == ModeRegion && !opts.Region.Empty() {
		img = Crop(img, opts.Region)
	}
	return img, nil
}
