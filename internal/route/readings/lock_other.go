// SPDX-License-Identifier: Apache-2.0

//go:build !unix

package readings

import "time"

// lock takes the lock file lock, see lockExcl.
func lock(lockPath string, wait time.Duration) (func(), error) {
	return lockExcl(lockPath, wait, staleLock)
}
