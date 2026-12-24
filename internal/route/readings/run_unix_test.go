// SPDX-License-Identifier: Apache-2.0

//go:build unix

package readings

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func script(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

// The arguments reach the program as they are: no shell reads them.
func TestRunUsesNoShell(t *testing.T) {
	dir := t.TempDir()
	mark := filepath.Join(dir, "mark")
	args := filepath.Join(dir, "args")
	reader := script(t, dir, "reader", `printf '%s\n' "$@" > "`+args+`"
printf '{"plan":"alpha","at":%s,"windows":{"w":{"used":1,"reset":%s}}}\n' `+strconv.FormatInt(now, 10)+" "+strconv.FormatInt(now+60, 10)+"\n")
	tricky := []string{"$(touch " + mark + ")", "; touch " + mark, "a b", "`touch " + mark + "`"}
	if _, err := Run(context.Background(), append([]string{reader}, tricky...), "alpha", 0, clock); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("an argument was run by a shell")
	}
	got, _ := os.ReadFile(args)
	if string(got) != strings.Join(tricky, "\n")+"\n" {
		t.Fatalf("arguments changed on the way:\n%s", got)
	}
}

// A path under the home directory may be written as ~/...
func TestRunExpandsHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	script(t, home, "reader", `printf '{"plan":"alpha","at":`+strconv.FormatInt(now, 10)+`,"windows":{"w":{"used":1,"reset":`+strconv.FormatInt(now+60, 10)+`}}}\n'`+"\n")
	if _, err := Run(context.Background(), []string{"~/reader"}, "alpha", 0, clock); err != nil {
		t.Fatal(err)
	}
}

// A timeout ends the processes the reader started too, and a child that
// holds the output does not keep Run waiting.
func TestRunKillsTheReadersChildren(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	reader := script(t, dir, "reader", "sleep 60 &\necho $! > "+pidFile+"\nwait\n")
	start := time.Now()
	_, err := Run(context.Background(), []string{reader}, "alpha", 300*time.Millisecond, clock)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("got %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("took %s", time.Since(start))
	}
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
	deadline := time.Now().Add(5 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("the reader's child %d outlived the timeout", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The example reader in examples/readers prints a line Run accepts, and
// fails cleanly when the usage text changes (T-219 acceptance 7).
func TestExampleReader(t *testing.T) {
	reader, err := filepath.Abs(filepath.Join("..", "..", "..", "examples", "readers", "reader.sh"))
	if err != nil {
		t.Fatal(err)
	}
	wall := func() int64 { return time.Now().Unix() }
	r, err := Run(context.Background(), []string{reader, "alpha"}, "alpha", 0, wall)
	if err != nil {
		t.Fatal(err)
	}
	w := r.Windows["weekly"]
	if r.Plan != "alpha" || w.Used != 37 || w.Reset-r.At != 52*3600 {
		t.Fatalf("%+v", r)
	}
	_, err = Run(context.Background(), []string{reader, "alpha", "/bin/echo", "Weekly quota: 37 percent"}, "alpha", 0, wall)
	if err == nil || !strings.Contains(err.Error(), "the reader failed: exit status 1") {
		t.Fatalf("changed usage text: %v", err)
	}
}
