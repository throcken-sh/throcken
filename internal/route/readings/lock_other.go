// SPDX-License-Identifier: Apache-2.0

//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd)

package readings

import "time"

// lock takes the lock file lock, see lockExcl.
func lock(lockPath string, wait time.Duration) (func(), error) {
	return lockExcl(lockPath, wait, staleLock)
}
