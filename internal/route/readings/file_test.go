// SPDX-License-Identifier: Apache-2.0

package readings

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/route"
)

func reading(plan string, at int64) route.Reading {
	return route.Reading{Plan: plan, At: at, Windows: map[string]route.Window{"weekly": {Used: 40, Reset: at + 3600}}}
}

func TestAppendCreatesKeepsAndDrops(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "throcken", "readings.jsonl")
	if dropped, err := Append(path, []route.Reading{reading("alpha", now)}, now); err != nil || dropped != 0 {
		t.Fatalf("first append: %d %v", dropped, err)
	}
	if runtime.GOOS != "windows" {
		for _, p := range []string{path, filepath.Dir(path)} {
			info, err := os.Stat(p)
			if err != nil || info.Mode().Perm()&0o077 != 0 {
				t.Errorf("%s must be readable by the user only: %v %v", p, info.Mode(), err)
			}
		}
	}
	// A line written by hand, with its own spacing and an old one, 8 days
	// and a second back. The first stays byte for byte, the old one goes.
	hand := `{"plan": "beta",  "at": 1799999000, "windows": {"w": {"used": 1, "reset": 1800009000}}}`
	old := line("alpha", now-Keep-1, 5, now+60)
	edge := line("alpha", now-Keep, 5, now+60)
	data, _ := os.ReadFile(path)
	if err := os.WriteFile(path, []byte(string(data)+"\n"+hand+"\n"+old+"\n"+edge+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dropped, err := Append(path, []route.Reading{reading("gamma", now+60)}, now)
	if err != nil || dropped != 1 {
		t.Fatalf("second append: %d %v", dropped, err)
	}
	data, _ = os.ReadFile(path)
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != 4 || lines[1] != hand || lines[2] != edge || !strings.Contains(lines[3], `"plan":"gamma"`) {
		t.Fatalf("file:\n%s", data)
	}
	got, err := route.ParseReadings(data)
	if err != nil || len(got) != 4 {
		t.Fatalf("the file must stay a readings file: %v", err)
	}
	// Nothing to add and nothing old: the file is not rewritten.
	before, _ := os.Stat(path)
	if dropped, err := Append(path, nil, now); err != nil || dropped != 0 {
		t.Fatalf("no-op: %d %v", dropped, err)
	}
	after, _ := os.Stat(path)
	if !os.SameFile(before, after) {
		t.Error("an append with nothing to do must not replace the file")
	}
	// Only pruning: later, everything is old.
	if dropped, err := Append(path, nil, now+Keep+3600); err != nil || dropped != 4 {
		t.Fatalf("prune: %d %v", dropped, err)
	}
	if data, _ = os.ReadFile(path); len(data) != 0 {
		t.Fatalf("want an empty file, got %q", data)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) > 2 {
		t.Errorf("a temporary file was left behind: %v", entries)
	}
}

// A file with a line that is not a reading is reported and left alone.
func TestAppendLeavesAnUnreadableFileAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "readings.jsonl")
	body := line("alpha", now-Keep-10, 5, now+60) + "\nnot a reading\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Append(path, []route.Reading{reading("alpha", now)}, now)
	if err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("got %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != body {
		t.Fatalf("the file changed:\n%s", data)
	}
}

// Many appends at once each land as one whole line.
func TestAppendUnderALock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "readings.jsonl")
	const n = 24
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := Append(path, []route.Reading{reading("alpha", now+int64(i))}, now)
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(path)
	got, err := route.ParseReadings(data)
	if err != nil || len(got) != n {
		t.Fatalf("%d readings, %v:\n%s", len(got), err, data)
	}
	seen := map[int64]bool{}
	for _, r := range got {
		seen[r.At] = true
	}
	if len(seen) != n {
		t.Fatalf("an append was lost: %d distinct of %d", len(seen), n)
	}
}

// While another run holds the lock an append waits, then gives up without
// touching the file.
func TestAppendGivesUpWhenLocked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "readings.jsonl")
	release, err := lock(path+".lock", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	oldWait := lockWait
	lockWait = 100 * time.Millisecond
	defer func() { lockWait = oldWait }()
	if _, err := Append(path, []route.Reading{reading("alpha", now)}, now); !errors.Is(err, errLocked) {
		t.Fatalf("held: got %v", err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("the file was written while the lock was held")
	}
	release()
	if _, err := Append(path, []route.Reading{reading("alpha", now)}, now); err != nil {
		t.Fatalf("released: %v", err)
	}
}

// The lock file lock of systems without flock: one holder at a time, and a
// lock left by a dead run is taken over once it is stale.
func TestLockExcl(t *testing.T) {
	lp := filepath.Join(t.TempDir(), "x.lock")
	release, err := lockExcl(lp, time.Second, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockExcl(lp, 60*time.Millisecond, time.Hour); !errors.Is(err, errLocked) {
		t.Fatalf("second holder: %v", err)
	}
	release()
	if _, err := os.Stat(lp); err == nil {
		t.Fatal("release must remove the lock file")
	}
	if err := os.WriteFile(lp, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(lp, past, past); err != nil {
		t.Fatal(err)
	}
	release, err = lockExcl(lp, 60*time.Millisecond, time.Hour)
	if err != nil {
		t.Fatalf("a stale lock must be taken over: %v", err)
	}
	release()
}
