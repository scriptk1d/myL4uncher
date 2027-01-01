//go:build !windows

package screencap

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// ShareImageNative opens the host OS share or file reveal flow for filePath.
func ShareImageNative(ctx context.Context, filePath, _ string) error {
	clean := strings.TrimSpace(filePath)
	if clean == "" {
		return errors.New("empty file path to share")
	}
	abs, err := filepath.Abs(clean)
	if err == nil {
		clean = abs
	}
	if _, err := os.Stat(clean); err != nil {
		return err
	}
	if runtime.GOOS == "darwin" {
		return exec.CommandContext(ctx, "open", "-R", clean).Start()
	}
	if bin, err := exec.LookPath("xdg-open"); err == nil {
		return exec.CommandContext(ctx, bin, filepath.Dir(clean)).Start()
	}
	return errors.New("system share handler unavailable on this host")
}
