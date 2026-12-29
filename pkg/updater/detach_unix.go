//go:build !windows

// SPDX-License-Identifier: MIT

package updater

import (
	"os/exec"
	"syscall"
)

func configureDetachedSession(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid = true
}
