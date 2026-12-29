//go:build !(linux && !android && (amd64 || arm64 || loong64))

package appicon

import "github.com/egoist/mygo"

func bootstrapPlatformAppIcon() {}

func applyPlatformWindowIcon(_ *mygo.Window) {}
