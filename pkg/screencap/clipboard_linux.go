//go:build linux

package screencap

import (
	"bytes"
	"context"
	"errors"
	"image"
	"os"
	"os/exec"
	"strings"
	"time"
)

func isWaylandSession() bool {
	return strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != "" ||
		strings.EqualFold(strings.TrimSpace(os.Getenv("XDG_SESSION_TYPE")), "wayland")
}

// runDetachedClipboardCmd runs wl-copy or xclip with stdout/stderr explicitly detached (nil -> /dev/null)
// so forked background clipboard daemons never hold Go's exec pipes open and hang cmd.Run().
func runDetachedClipboardCmd(bin string, args []string, payload []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = bytes.NewReader(payload)
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Run()
}

func writeImageToClipboardNative(_ *image.NRGBA, pngBytes []byte, primaryFallback func([]byte) error) error {
	if isWaylandSession() {
		if bin, err := exec.LookPath("wl-copy"); err == nil {
			if err := runDetachedClipboardCmd(bin, []string{"--type", "image/png"}, pngBytes); err == nil {
				return nil
			}
		}
	}

	if primaryFallback != nil {
		if err := primaryFallback(pngBytes); err == nil {
			return nil
		}
	}

	if bin, err := exec.LookPath("xclip"); err == nil {
		if err := runDetachedClipboardCmd(bin, []string{"-selection", "clipboard", "-t", "image/png", "-i"}, pngBytes); err == nil {
			return nil
		}
	}
	if !isWaylandSession() {
		if bin, err := exec.LookPath("wl-copy"); err == nil {
			if err := runDetachedClipboardCmd(bin, []string{"--type", "image/png"}, pngBytes); err == nil {
				return nil
			}
		}
	}
	return errors.New("clipboard image write failed on Linux (install wl-clipboard for Wayland or xclip for X11)")
}

func writeFileToClipboardNative(absPath string, primaryFallback func(...string) error) error {
	uriList := []byte(BuildFileURI(absPath) + "\r\n")

	if isWaylandSession() {
		if bin, err := exec.LookPath("wl-copy"); err == nil {
			if err := runDetachedClipboardCmd(bin, []string{"--type", "text/uri-list"}, uriList); err == nil {
				return nil
			}
		}
	}

	if primaryFallback != nil {
		if err := primaryFallback(absPath); err == nil {
			return nil
		}
	}

	if bin, err := exec.LookPath("xclip"); err == nil {
		if err := runDetachedClipboardCmd(bin, []string{"-selection", "clipboard", "-t", "text/uri-list", "-i"}, uriList); err == nil {
			return nil
		}
	}
	return errors.New("clipboard file write failed on Linux (install wl-clipboard for Wayland or xclip for X11)")
}

func readImageFromClipboardNative() ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if isWaylandSession() {
		if bin, err := exec.LookPath("wl-paste"); err == nil {
			cmd := exec.CommandContext(ctx, bin, "--type", "image/png")
			cmd.Stdin = nil
			if out, err := cmd.Output(); err == nil && len(out) > 0 {
				return out, nil
			}
		}
	}
	if bin, err := exec.LookPath("xclip"); err == nil {
		cmd := exec.CommandContext(ctx, bin, "-selection", "clipboard", "-t", "image/png", "-o")
		cmd.Stdin = nil
		if out, err := cmd.Output(); err == nil && len(out) > 0 {
			return out, nil
		}
	}
	return nil, errors.New("no image in Linux clipboard")
}

func readTextFromClipboardNative() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if isWaylandSession() {
		if bin, err := exec.LookPath("wl-paste"); err == nil {
			cmd := exec.CommandContext(ctx, bin, "--no-newline")
			cmd.Stdin = nil
			if out, err := cmd.Output(); err == nil && len(out) > 0 {
				return string(out), nil
			}
		}
	}
	if bin, err := exec.LookPath("xclip"); err == nil {
		cmd := exec.CommandContext(ctx, bin, "-selection", "clipboard", "-o")
		cmd.Stdin = nil
		if out, err := cmd.Output(); err == nil && len(out) > 0 {
			return string(out), nil
		}
	}
	return "", errors.New("no text in Linux clipboard")
}
