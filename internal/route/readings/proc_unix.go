// SPDX-License-Identifier: Apache-2.0

//go:build unix

package readings

import (
	"os/exec"
	"syscall"
)

// ownGroup starts the reader in its own process group and makes a kill reach
// the whole group, so a script's children end with it.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
