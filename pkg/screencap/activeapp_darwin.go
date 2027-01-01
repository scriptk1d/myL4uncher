//go:build darwin

package screencap

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

func activeApplicationNative(ctx context.Context) (ActiveAppInfo, error) {
	cctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(cctx, "osascript", "-e", `tell application "System Events" to get name of first application process whose frontmost is true`).Output()
	if err != nil {
		return ActiveAppInfo{}, err
	}
	name := strings.TrimSpace(string(out))
	if name == "" {
		return ActiveAppInfo{}, errors.New("empty frontmost app")
	}
	return ActiveAppInfo{ProcessName: name, WindowTitle: name}, nil
}
