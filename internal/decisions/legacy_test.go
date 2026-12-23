// SPDX-License-Identifier: Apache-2.0

package decisions

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A log written before the rename starts with the old header. It is read as
// it is, an append keeps its first lines, and swapping its header for the
// current one is a rewrite like any other.
func TestLegacyHeader(t *testing.T) {
	entries := gateEntries(t, 2)
	old := renderWith(legacyHeader, entries)
	if bytes.Equal(old, Render(entries)) {
		t.Fatal("the two headers render the same log")
	}
	got, err := Parse(old)
	if err != nil || len(got) != 2 {
		t.Fatalf("Parse of a legacy log: %d entries, %v", len(got), err)
	}

	next3 := gateEntries(t, 3)[2]
	if added, err := VerifyTransition(old, true, appended(old, next3), true); err != nil || len(added) != 1 || added[0] != 3 {
		t.Errorf("append to a legacy log: %v %v", added, err)
	}
	if _, err := VerifyTransition(old, true, Render(entries), true); !errors.Is(err, ErrNotAppendOnly) {
		t.Errorf("header swap: %v; want ErrNotAppendOnly", err)
	}
	if _, err := VerifyTransition(old, true, appended(Render(entries), next3), true); !errors.Is(err, ErrNotAppendOnly) {
		t.Errorf("header swap with an append: %v; want ErrNotAppendOnly", err)
	}

	// Append writes after the old bytes and leaves the header alone.
	path := filepath.Join(t.TempDir(), "DECISIONS.md")
	if err := os.WriteFile(path, old, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Append(path, valid(), clock.AddDate(0, 0, 5)); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(after, old) {
		t.Error("Append changed the existing bytes of a legacy log")
	}
	if got, err := Parse(after); err != nil || len(got) != 3 {
		t.Errorf("Parse after Append: %d entries, %v", len(got), err)
	}

	// A new log gets the current header.
	fresh := filepath.Join(t.TempDir(), "DECISIONS.md")
	if _, err := Append(fresh, valid(), clock); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(fresh)
	if !bytes.HasPrefix(data, []byte(header)) {
		t.Errorf("a new log starts with %q", data[:80])
	}
}

// This repository's own log was started before the rename and must keep
// parsing after it.
func TestOwnLogParses(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", ".throcken", "hive", "DECISIONS.md"))
	if err != nil {
		t.Skipf("no hive log here: %v", err)
	}
	entries, err := Parse(data)
	if err != nil {
		t.Fatalf("the hive log does not parse: %v", err)
	}
	if len(entries) < 400 {
		t.Errorf("the hive log has %d entries; expected the full history", len(entries))
	}
}
