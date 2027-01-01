//go:build darwin

package screencap

import (
	"context"
	"errors"
	"image"
	"os"
	"os/exec"
	"time"
)

func writeImageToClipboardNative(_ *image.NRGBA, pngBytes []byte, primaryFallback func([]byte) error) error {
	if primaryFallback != nil {
		if err := primaryFallback(pngBytes); err == nil {
			return nil
		}
	}

	tmp, err := os.CreateTemp("", "myl4uncher-clip-*.png")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(pngBytes); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "osascript",
		"-e", "on run argv",
		"-e", "set the clipboard to (read (POSIX file (item 1 of argv)) as «class PNGf»)",
		"-e", "end run",
		"--", tmpPath,
	)
	return cmd.Run()
}

func writeFileToClipboardNative(absPath string, primaryFallback func(...string) error) error {
	if primaryFallback != nil {
		if err := primaryFallback(absPath); err == nil {
			return nil
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "osascript",
		"-e", "on run argv",
		"-e", "set the clipboard to (POSIX file (item 1 of argv))",
		"-e", "end run",
		"--", absPath,
	)
	return cmd.Run()
}

func readImageFromClipboardNative() ([]byte, error) {
	return nil, errors.New("no image in clipboard")
}

func readTextFromClipboardNative() (string, error) {
	return "", errors.New("no text in clipboard")
}
