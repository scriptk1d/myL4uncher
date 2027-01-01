//go:build darwin

package screencap

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
)

// ProbeCaptureBackends reports macOS screencapture availability.
func ProbeCaptureBackends() []BackendInfo {
	_, err := exec.LookPath("screencapture")
	return []BackendInfo{
		{Name: "screencapture", Available: err == nil, Detail: "Native macOS display & region capture"},
	}
}

func captureNative(ctx context.Context, opts CaptureOptions) (*image.NRGBA, string, image.Rectangle, error) {
	bin, err := exec.LookPath("screencapture")
	if err != nil {
		return nil, "", image.Rectangle{}, err
	}
	f, err := os.CreateTemp("", "myl4uncher-cap-darwin-*.png")
	if err != nil {
		return nil, "", image.Rectangle{}, err
	}
	tmp := f.Name()
	_ = f.Close()
	defer os.Remove(tmp)

	args := []string{"-x", "-t", "png"}
	if opts.IncludeCursor {
		args = append(args, "-C")
	}
	switch {
	case opts.Mode == ModeFullScreen && !opts.DisplayBounds.Empty():
		r := opts.DisplayBounds.Canon()
		args = append(args, "-R", fmt.Sprintf("%d,%d,%d,%d", r.Min.X, r.Min.Y, r.Dx(), r.Dy()))
	case opts.Mode == ModeRegion && !opts.Region.Empty():
		r := opts.Region.Canon()
		args = append(args, "-R", fmt.Sprintf("%d,%d,%d,%d", r.Min.X, r.Min.Y, r.Dx(), r.Dy()))
	case opts.Mode == ModeRegion:
		args = append(args, "-i")
	case opts.Mode == ModeActiveWindow:
		args = append(args, "-i", "-w")
	}
	args = append(args, tmp)
	if err := exec.CommandContext(ctx, bin, args...).Run(); err != nil {
		return nil, "", image.Rectangle{}, err
	}
	data, err := os.ReadFile(tmp)
	if err != nil {
		return nil, "", image.Rectangle{}, err
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", image.Rectangle{}, err
	}
	img := ToNRGBA(src)
	return img, "screencapture", img.Bounds(), nil
}
