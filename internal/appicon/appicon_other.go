//go:build !linux || (!amd64 && !arm64)

package appicon

import "github.com/egoist/mygo"

func bootstrapPlatformAppIcon() {}

func applyPlatformWindowIcon(_ *mygo.Window) {}
