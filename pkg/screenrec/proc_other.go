//go:build windows

package screenrec

import (
	"os/exec"
)

func setChildProcessGroup(_ *exec.Cmd) {}

func signalInterruptProcess(_ *exec.Cmd) {}

func killProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
}
