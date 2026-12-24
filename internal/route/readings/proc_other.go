// SPDX-License-Identifier: Apache-2.0

//go:build !unix

package readings

import "os/exec"

// ownGroup does nothing here: only the reader itself is killed, and Run
// stops waiting for its output after killWait.
func ownGroup(cmd *exec.Cmd) {}
