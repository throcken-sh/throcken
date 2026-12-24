// SPDX-License-Identifier: Apache-2.0

package readings

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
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
		if r[0].At < now-Keep {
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

// staleLock is the age after which lockExcl takes over a lock file. A change
// holds the lock for milliseconds, so a lock this old was left by a run that
// died.
const staleLock = 10 * time.Minute

// errTakeover is returned when a takeover of a stale lock was itself left
// unfinished. Nothing is removed then: a person has to look.
var errTakeover = errors.New("a takeover of the readings lock did not finish: when no throcken usage or pace run is active, remove the .lock and .lock.takeover files next to the readings file")

// lockExcl takes a lock by creating the lock file and gives it back by
// removing it. It is the lock of systems without flock.
//
// The lock file holds a token only its holder knows, and release removes
// the file only while it still holds that token, so a run whose lock was
// taken over cannot remove the lock of the run that took it.
//
// A lock older than stale was left by a run that died and is taken over.
// Only one run at a time may do that: see takeOver.
func lockExcl(lockPath string, wait, stale time.Duration) (func(), error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(raw)
	deadline := time.Now().Add(wait)
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, werr := f.WriteString(token)
			if cerr := f.Close(); werr == nil {
				werr = cerr
			}
			if werr != nil {
				os.Remove(lockPath)
				return nil, werr
			}
			return func() {
				if held, err := os.ReadFile(lockPath); err == nil && string(held) == token {
					os.Remove(lockPath)
				}
			}, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		if olderThan(lockPath, stale) {
			if err := takeOver(lockPath, stale); err != nil {
				return nil, err
			}
		}
		if !time.Now().Before(deadline) {
			return nil, errLocked
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// olderThan reports whether the file exists and was last written over age ago.
func olderThan(path string, age time.Duration) bool {
	info, err := os.Stat(path)
	return err == nil && time.Since(info.ModTime()) > age
}

// takeOver removes a stale lock file. Two runs that both find the lock stale
// must not both remove it, or the second would remove the fresh lock of the
// first. So a run removes the lock only while it holds a guard file, created
// exclusively, and looks at the lock again once it holds it. A run that finds
// the guard held does nothing and tries the lock again.
//
// A guard that is itself stale was left by a run that died in the middle of
// a takeover. It is not removed, because that would open the same gap one
// level down. The caller gets errTakeover.
func takeOver(lockPath string, stale time.Duration) error {
	guard := lockPath + ".takeover"
	g, err := os.OpenFile(guard, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		if olderThan(guard, stale) {
			return errTakeover
		}
		return nil
	}
	if err != nil {
		return err
	}
	g.Close()
	defer os.Remove(guard)
	if olderThan(lockPath, stale) {
		os.Remove(lockPath)
	}
	return nil
}
