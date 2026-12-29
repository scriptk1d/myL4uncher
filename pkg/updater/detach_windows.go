//go:build windows

// SPDX-License-Identifier: MIT

package updater

import (
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

func configureDetachedSession(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= createNoWindow
}
