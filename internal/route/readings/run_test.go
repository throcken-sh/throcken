// SPDX-License-Identifier: Apache-2.0

package readings

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func clock() int64 { return now }

// helperArgs makes this test binary a reader: run with them, TestMain prints
// what mode asks for and exits before any test runs. No environment
// variable marks the helper, so the reader's environment is the caller's.
func helperArgs(mode string, extra ...string) []string {
	return append([]string{os.Args[0], "reader-helper", mode}, extra...)
}

func TestMain(m *testing.M) {
	if len(os.Args) >= 3 && os.Args[1] == "reader-helper" {
		switch os.Args[2] {
		case "good":
			fmt.Println(line("alpha", now-1, 40, now+3600))
		case "env":
			env := os.Environ()
			sort.Strings(env)
			os.WriteFile(os.Args[3], []byte(strings.Join(env, "\n")), 0o600)
			fmt.Println(line("alpha", now-1, 40, now+3600))
		case "stdin":
			buf := make([]byte, 16)
			n, _ := os.Stdin.Read(buf)
			os.WriteFile(os.Args[3], []byte(fmt.Sprint(n)), 0o600)
			fmt.Println(line("alpha", now-1, 40, now+3600))
		case "fail":
			fmt.Println("SECRET-ON-STDOUT")
			fmt.Fprintln(os.Stderr, "SECRET-ON-STDERR")
			os.Exit(3)
		case "noisy":
			fmt.Fprintln(os.Stderr, "SECRET-ON-STDERR")
			fmt.Println(strings.Repeat("x ", 150) + "SECRET-TAIL")
		case "flood":
			chunk := strings.Repeat("y", 1<<10)
			for i := 0; i < 200; i++ {
				fmt.Println(chunk)
			}
		case "sleep":
			time.Sleep(time.Minute)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestRunTakesTheReading(t *testing.T) {
	r, err := Run(context.Background(), helperArgs("good"), "alpha", 0, clock)
	if err != nil || r.Plan != "alpha" || r.Windows["weekly"].Used != 40 {
		t.Fatalf("%+v %v", r, err)
	}
	// The same answer for another plan is refused.
	if _, err := Run(context.Background(), helperArgs("good"), "beta", 0, clock); err == nil || !strings.Contains(err.Error(), "names another plan") {
		t.Fatalf("other plan: %v", err)
	}
}

// The reader gets the caller's environment with nothing added, and no stdin
// (T-219 acceptance 4).
func TestRunAddsNoEnvironmentAndNoStdin(t *testing.T) {
	t.Setenv("READINGS_TEST_MARK", "kept")
	dir := t.TempDir()
	envFile, inFile := filepath.Join(dir, "env"), filepath.Join(dir, "in")
	if _, err := Run(context.Background(), helperArgs("env", envFile), "alpha", 0, clock); err != nil {
		t.Fatal(err)
	}
	want := os.Environ()
	sort.Strings(want)
	got, _ := os.ReadFile(envFile)
	if string(got) != strings.Join(want, "\n") {
		t.Errorf("the reader's environment is not the caller's:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
	if _, err := Run(context.Background(), helperArgs("stdin", inFile), "alpha", 0, clock); err != nil {
		t.Fatal(err)
	}
	if n, _ := os.ReadFile(inFile); string(n) != "0" {
		t.Errorf("the reader read %s bytes of stdin, want none", n)
	}
}

// Nothing a reader prints leaves Run: not its stdout, not its stderr, and
// not a line that was not a valid reading (T-219 acceptance 4).
func TestRunDoesNotPassOnReaderOutput(t *testing.T) {
	_, err := Run(context.Background(), helperArgs("fail"), "alpha", 0, clock)
	if err == nil || !strings.Contains(err.Error(), "the reader failed: exit status 3") || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("failing reader: %v", err)
	}
	_, err = Run(context.Background(), helperArgs("noisy"), "alpha", 0, clock)
	var inv *InvalidError
	if !errors.As(err, &inv) || inv.Lines != 1 || inv.Bytes != 312 || strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "x x") {
		t.Fatalf("noisy reader: %v", err)
	}
	_, err = Run(context.Background(), helperArgs("flood"), "alpha", 0, clock)
	if !errors.As(err, &inv) || inv.Reason != "the reader printed too much" || inv.Bytes != maxOutput || strings.Contains(err.Error(), "yyy") {
		t.Fatalf("flooding reader: %v", err)
	}
}

func TestRunStopsASlowReader(t *testing.T) {
	start := time.Now()
	_, err := Run(context.Background(), helperArgs("sleep"), "alpha", 200*time.Millisecond, clock)
	if err == nil || err.Error() != "the reader timed out after 200ms" {
		t.Fatalf("got %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("took %s", time.Since(start))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Run(ctx, helperArgs("sleep"), "alpha", time.Minute, clock); err == nil || !strings.Contains(err.Error(), "interrupted") {
		t.Fatalf("cancelled: %v", err)
	}
}

func TestRunRefusesWhatIsNotAProgram(t *testing.T) {
	for want, argv := range map[string][]string{
		"has no reader":         nil,
		"must be absolute":      {"./reader.sh"},
		"must be absolute ":     {"bin/reader"},
		"is not on PATH":        {"no-such-reader-command-xyz"},
		"reader did not start":  {filepath.Join(t.TempDir(), "absent")},
		"reader did not start ": {t.TempDir()},
	} {
		_, err := Run(context.Background(), argv, "alpha", 0, clock)
		if err == nil || !strings.Contains(err.Error(), strings.TrimSpace(want)) {
			t.Errorf("%v: got %v", argv, err)
		}
	}
}
