// SPDX-License-Identifier: Apache-2.0

package readings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/throcken-sh/throcken/internal/route"
)

// lockWait is how long Append waits for another run to finish.
var lockWait = 10 * time.Second

// Append adds readings to the file at path and drops every line older than
// Keep before now. It holds a lock next to the file for the whole change,
// and replaces the file by rename, so a reader of the file sees the old
// lines or the new ones and never half of either. It creates the file and
// its directory when they are missing, readable by the user only.
//
// A file with a line that is not a reading is left as it is and reported
// with the line number: a line is never dropped because it cannot be read.
// dropped is the number of old lines removed.
func Append(path string, add []route.Reading, now int64) (dropped int, err error) {
	return write(path, add, now, true)
}

// AppendOnly adds readings and drops nothing, however old. A caller uses it
// when the old lines still hold something it could not save elsewhere.
func AppendOnly(path string, add []route.Reading, now int64) error {
	_, err := write(path, add, now, false)
	return err
}

func write(path string, add []route.Reading, now int64, prune bool) (dropped int, err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	release, err := lock(path+".lock", lockWait)
	if err != nil {
		return 0, err
	}
	defer release()

	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, err
	}
	if _, err := route.ParseReadings(old); err != nil {
		return 0, err
	}
	var keep bytes.Buffer
	for _, line := range bytes.Split(old, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		// The whole file parsed above, so each line parses to one reading.
		r, err := route.ParseReadings(line)
		if err != nil || len(r) != 1 {
			return 0, fmt.Errorf("readings: a line stopped being readable")
		}
		if prune && r[0].At < now-Keep {
			dropped++
			continue
		}
		keep.Write(line)
		keep.WriteByte('\n')
	}
	for _, r := range add {
		line, err := json.Marshal(r)
		if err != nil {
			return 0, err
		}
		keep.Write(line)
		keep.WriteByte('\n')
	}
	if len(add) == 0 && dropped == 0 {
		return 0, nil
	}
	tmp, err := os.CreateTemp(dir, ".readings-*")
	if err != nil {
		return 0, err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(keep.Bytes()); err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return 0, err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return 0, err
	}
	return dropped, nil
}

// errLocked is returned when the lock stayed held for the whole wait.
var errLocked = errors.New("the readings file is locked by another run")

// staleLock is the age from which a lock file is taken to be left by a run
// that died. A change holds the lock for milliseconds.
const staleLock = 10 * time.Minute

// LeftLockError is returned when the lock file is so old that the run that
// made it must have died. It is not removed: see lockExcl.
type LeftLockError struct{ Path string }

func (e *LeftLockError) Error() string {
	return fmt.Sprintf("a run that died left the lock file %s: remove it when no throcken usage or pace run is active", e.Path)
}

// lockExcl takes a lock by creating the lock file and gives it back by
// removing it. It is the lock of systems without flock.
//
// Only the run that created the file ever removes it. So there is no moment
// at which one run can remove the lock of another: no takeover of an old
// lock and no check before a removal that another run could slip into. Two
// runs never hold the lock together.
//
// The price is one case a person has to clear. A run that dies while it
// holds the lock, a matter of milliseconds, leaves the file behind, and
// every later run stops with a LeftLockError that names it once it is
// older than stale. Nothing is lost and nothing is written until then. The
// flock lock has no such case, since the system drops it with the process.
func lockExcl(lockPath string, wait, stale time.Duration) (func(), error) {
	deadline := time.Now().Add(wait)
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			return func() { os.Remove(lockPath) }, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		if info, serr := os.Stat(lockPath); serr == nil && time.Since(info.ModTime()) > stale {
			return nil, &LeftLockError{Path: lockPath}
		}
		if !time.Now().Before(deadline) {
			return nil, errLocked
		}
		time.Sleep(20 * time.Millisecond)
	}
}
