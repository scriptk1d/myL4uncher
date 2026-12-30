//go:build !(linux && !android && (amd64 || arm64 || loong64))

package appicon

import "github.com/scriptk1d/nothing/desktop"

// EnsureLinuxPortalIdentity is a no-op on non-Linux platforms.
func EnsureLinuxPortalIdentity() {}

func bootstrapPlatformAppIcon() {}

func applyPlatformWindowIcon(_ *desktop.Window) {}
