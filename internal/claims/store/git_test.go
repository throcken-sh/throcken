// SPDX-License-Identifier: Apache-2.0

package store

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/throcken-sh/throcken/internal/comb"
)

var (
	oidA = strings.Repeat("a", 40)
	oidB = strings.Repeat("b", 40)
)

func lsLine(oid, ref string) string { return oid + "\t" + ref + "\n" }

func TestParseLsRemote(t *testing.T) {
	hashKey := "h-" + strings.Repeat("0123456789", 2)
	in := lsLine(oidA, "refs/throcken/claims/bl-a") +
		lsLine(oidA, "refs/throcken/claims/gh-9") +
		lsLine(oidB, "refs/throcken/claims/"+hashKey) +
		lsLine(oidA, "refs/throcken/claims/ticket-124") +
		lsLine(oidA, "refs/throcken/claims/bl-a/b") +
		lsLine(oidA, "refs/throcken/claims/BL-A") +
		lsLine(oidA, "refs/throcken/claims/a..b") +
		lsLine(oidA, "refs/heads/main") +
		lsLine("abc123", "refs/throcken/claims/bl-short") +
		lsLine(strings.Repeat("A", 40), "refs/throcken/claims/bl-upper") +
		oidA + " refs/throcken/claims/bl-notab\n" +
		oidA + "\trefs/throcken/claims/bl-two\textra\n" +
		lsLine(oidB, LogRef) +
		lsLine(oidA, "refs/throcken/claims/bl-dup") +
		lsLine(oidB, "refs/throcken/claims/bl-dup")
	res, err := parseLsRemote([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"bl-a": oidA, "gh-9": oidA, hashKey: oidB, "bl-dup": oidB}
	if fmt.Sprint(res.Refs) != fmt.Sprint(want) {
		t.Fatalf("refs = %v, want %v", res.Refs, want)
	}
	if res.Hive != 1 || res.LogOID != oidB {
		t.Fatalf("hive %d log %q", res.Hive, res.LogOID)
	}
	sha256oid := strings.Repeat("c", 64)
	if r, _ := parseLsRemote([]byte(lsLine(sha256oid, "refs/throcken/claims/bl-x"))); r.Refs["bl-x"] != sha256oid {
		t.Fatal("a 64 hex oid is valid")
	}
}

func TestParseLsRemoteCaps(t *testing.T) {
	var b strings.Builder
	for i := 0; i < MaxListed; i++ {
		b.WriteString(lsLine(oidA, fmt.Sprintf("refs/throcken/claims/bl-%d", i)))
	}
	if r, err := parseLsRemote([]byte(b.String())); err != nil || len(r.Refs) != MaxListed {
		t.Fatalf("%d refs: %v", len(r.Refs), err)
	}
	b.WriteString(lsLine(oidA, "refs/throcken/claims/bl-over"))
	if _, err := parseLsRemote([]byte(b.String())); !errors.Is(err, ErrTooMany) {
		t.Fatalf("1001 refs: %v", err)
	}
	if _, err := parseLsRemote(make([]byte, maxLsRemote+1)); err == nil {
		t.Fatal("output over 4 MiB must fail")
	}
}

func TestPushArgv(t *testing.T) {
	const ref = "refs/throcken/claims/bl-a"
	tests := []struct {
		name string
		ws   []refWrite
		want []string // must appear, in this order
	}{
		{"create", []refWrite{{ref, oidA, ""}},
			[]string{"--force-with-lease=" + ref + ":", "origin", oidA + ":" + ref}},
		{"renew", []refWrite{{ref, oidB, oidA}},
			[]string{"--force-with-lease=" + ref + ":" + oidA, "origin", oidB + ":" + ref}},
		{"release", []refWrite{{ref, "", oidA}, {LogRef, oidB, oidA}},
			[]string{"--force-with-lease=" + ref + ":" + oidA, "--force-with-lease=" + LogRef + ":" + oidA,
				"origin", ":" + ref, oidB + ":" + LogRef}},
		{"first log entry", []refWrite{{ref, "", oidA}, {LogRef, oidB, ""}},
			[]string{"--force-with-lease=" + LogRef + ":", "origin"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args, err := pushArgv("origin", tt.ws)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range []string{"push", "--atomic", "--porcelain", "--no-verify"} {
				if !slices.Contains(args, f) {
					t.Errorf("missing %s in %v", f, args)
				}
			}
			at := 0
			for _, w := range tt.want {
				i := slices.Index(args[at:], w)
				if i < 0 {
					t.Fatalf("%q missing or out of order in %v", w, args)
				}
				at += i
			}
			remote := slices.Index(args, "origin")
			leases := 0
			for i, a := range args {
				switch {
				case strings.HasPrefix(a, "--force-with-lease="):
					leases++
					if i > remote {
						t.Errorf("lease after the remote: %v", args)
					}
				case a == "--force", a == "--mirror", a == "--prune", a == "--delete", strings.HasPrefix(a, "+"):
					t.Errorf("forbidden argument %q", a)
				case i > remote && strings.HasPrefix(a, "+"):
					t.Errorf("forced refspec %q", a)
				}
			}
			if leases != len(tt.ws) || len(args)-remote-1 != len(tt.ws) {
				t.Errorf("want one lease and one refspec per ref: %v", args)
			}
		})
	}
}

func TestPushArgvRefuses(t *testing.T) {
	const ref = "refs/throcken/claims/bl-a"
	for name, c := range map[string]struct {
		remote string
		ws     []refWrite
	}{
		"hive key":        {"origin", []refWrite{{"refs/throcken/claims/ticket-124", oidA, ""}}},
		"nested name":     {"origin", []refWrite{{ref + "/b", oidA, ""}}},
		"outside the set": {"origin", []refWrite{{"refs/heads/main", oidA, ""}}},
		"sweep ref":       {"origin", []refWrite{{"refs/throcken/sweep-state", oidA, ""}}},
		"seen mirror":     {"origin", []refWrite{{seenPrefix + "bl-a", oidA, ""}}},
		"dash remote":     {"-x", []refWrite{{ref, oidA, ""}}},
		"remote with sp":  {"a b", []refWrite{{ref, oidA, ""}}},
		"bad new oid":     {"origin", []refWrite{{ref, "xyz", ""}}},
		"bad lease oid":   {"origin", []refWrite{{ref, oidA, "ABC"}}},
		"unleased delete": {"origin", []refWrite{{ref, "", ""}}},
		"delete the log":  {"origin", []refWrite{{LogRef, "", oidA}}},
		"same ref twice":  {"origin", []refWrite{{ref, oidA, ""}, {ref, oidB, ""}}},
		"nothing":         {"origin", nil},
	} {
		if args, err := pushArgv(c.remote, c.ws); err == nil {
			t.Errorf("%s: want a refusal, got %v", name, args)
		}
	}
}

func TestParsePorcelain(t *testing.T) {
	ok := "To origin\n*\trefs/x:refs/throcken/claims/bl-a\t[new reference]\nDone\n"
	stale := "To origin\n!\t" + oidA + ":refs/throcken/claims/bl-a\t[rejected] (stale info)\n" +
		"!\t" + oidB + ":refs/throcken/claim-log\t[rejected] (atomic push failed)\nDone\n"
	if got := parsePorcelain([]byte(ok)); len(got) != 0 {
		t.Errorf("success: %v", got)
	}
	got := parsePorcelain([]byte(stale))
	if !slices.Equal(got, []string{"refs/throcken/claims/bl-a", LogRef}) {
		t.Errorf("rejected = %v", got)
	}
	if got := parsePorcelain([]byte("fatal: unable to access\n")); len(got) != 0 {
		t.Errorf("transport failure: %v", got)
	}
}

func TestChildEnv(t *testing.T) {
	var parent []string
	for _, k := range scrubbedGitEnv {
		parent = append(parent, k+"=x", strings.ToLower(k)+"=y")
	}
	want := []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_PREFIX",
		"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_QUARANTINE_PATH", "GIT_NAMESPACE",
		"GIT_CEILING_DIRECTORIES", "GIT_DISCOVERY_ACROSS_FILESYSTEM", "GIT_REPLACE_REF_BASE",
		"GIT_NO_REPLACE_OBJECTS", "GIT_GRAFT_FILE", "GIT_SHALLOW_FILE"}
	if !slices.Equal(scrubbedGitEnv, want) {
		t.Fatalf("scrub list drifted: %v", scrubbedGitEnv)
	}
	parent = append(parent, "GIT_SSH_COMMAND=ssh -i k", "PATH=/bin")
	got := childEnv(parent, []string{"X=1"}, []string{"Y=2"})
	exp := []string{"GIT_SSH_COMMAND=ssh -i k", "PATH=/bin", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C",
		"GIT_NO_REPLACE_OBJECTS=1", "X=1", "Y=2"}
	if !slices.Equal(got, exp) {
		t.Fatalf("env = %v", got)
	}
}

func TestConstantsMatchComb(t *testing.T) {
	if MaxBlobBytes != comb.MaxLeaseBytes {
		t.Fatal("MaxBlobBytes drifted from comb.MaxLeaseBytes")
	}
	if claimPrefix != comb.ClaimRefPrefix {
		t.Fatal("claimPrefix drifted from comb.ClaimRefPrefix")
	}
	if strings.HasPrefix(seenPrefix, claimPrefix) {
		t.Fatal("the mirror must not live under the claim prefix")
	}
}
