// SPDX-License-Identifier: Apache-2.0

package hook

import (
	"reflect"
	"testing"
)

func TestParseSplitsAndRespectsQuotes(t *testing.T) {
	cases := []struct {
		in   string
		want []Command
	}{
		{
			in:   "orca orchestration worker-start --spec x",
			want: []Command{{Words: []string{"orca", "orchestration", "worker-start", "--spec", "x"}}},
		},
		{
			in: "git commit -m 'explain orca orchestration worker-start in docs'",
			want: []Command{{Words: []string{
				"git", "commit", "-m", "explain orca orchestration worker-start in docs",
			}}},
		},
		{
			in: "echo hi; orca orchestration worker-start --spec x",
			want: []Command{
				{Words: []string{"echo", "hi"}},
				{Words: []string{"orca", "orchestration", "worker-start", "--spec", "x"}},
			},
		},
		{
			in: "echo hi | orca orchestration check",
			want: []Command{
				{Words: []string{"echo", "hi"}},
				{Words: []string{"orca", "orchestration", "check"}},
			},
		},
		{
			in: "echo hi & date",
			want: []Command{
				{Words: []string{"echo", "hi"}},
				{Words: []string{"date"}},
			},
		},
		{
			in: "echo hi\norca orchestration check",
			want: []Command{
				{Words: []string{"echo", "hi"}},
				{Words: []string{"orca", "orchestration", "check"}},
			},
		},
		{
			in: "FOO=1 BAR=2 orca orchestration check",
			want: []Command{{
				Assigns: []string{"FOO=1", "BAR=2"},
				Words:   []string{"orca", "orchestration", "check"},
			}},
		},
		{
			in: "env FOO=1 orca orchestration check",
			want: []Command{{
				Assigns: []string{"FOO=1"},
				Words:   []string{"orca", "orchestration", "check"},
			}},
		},
		{
			in:   "/usr/bin/env orca orchestration check",
			want: []Command{{Words: []string{"orca", "orchestration", "check"}}},
		},
		{
			in: "echo '$(orca orchestration worker-start)'",
			want: []Command{{Words: []string{
				"echo", "$(orca orchestration worker-start)",
			}}},
		},
		{
			in:   "echo hi # orca orchestration worker-start\ndate",
			want: []Command{{Words: []string{"echo", "hi", "date"}}},
		},
	}
	for _, c := range cases {
		got := Parse(c.in)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("Parse(%q)\n got %#v\nwant %#v", c.in, got, c.want)
		}
	}
}

func TestParseRecursesIntoSubstitutions(t *testing.T) {
	cases := []string{
		"result=$(orca orchestration worker-start --json)",
		"echo \"$(orca orchestration worker-start --spec x)\"",
		"x=`orca orchestration worker-start --spec x`",
		"cat <(orca orchestration worker-start --json)",
		"echo >(orca orchestration worker-start --json)",
		"echo $(echo $(orca orchestration worker-start --spec x))",
	}
	for _, in := range cases {
		got := Parse(in)
		found := false
		for _, cmd := range got {
			if rawStart(cmd.Words) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("Parse(%q) missed the substituted worker-start: %#v", in, got)
		}
	}
}

func TestParseFallsBackWhenQuotesDoNotClose(t *testing.T) {
	got := Parse("echo 'unbalanced && orca orchestration worker-start --spec x")
	if len(got) != 1 {
		t.Fatalf("got %#v, want one fallback command", got)
	}
	if rawStart(got[0].Words) {
		t.Fatalf("fallback treated quoted text as a command: %#v", got[0])
	}
}

func TestParseKeepsCompletedGroupsWhenLaterQuoteFails(t *testing.T) {
	got := Parse(`echo first; echo "unfinished`)
	want := []Command{
		{Words: []string{"echo", "first"}},
		{Words: []string{"echo", "first;", "echo", `"unfinished`}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
	denied := Parse(`orca orchestration worker-start --spec x; echo "unfinished`)
	if len(denied) < 1 || !rawStart(denied[0].Words) {
		t.Fatalf("completed worker-start was dropped: %#v", denied)
	}
}

func TestParseEmptyQuotedWordClosesTheGroup(t *testing.T) {
	got := Parse(`printf '%s' '' tail`)
	want := []Command{
		{Words: []string{"printf", "%s"}},
		{Words: []string{"tail"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
	quoted := Parse(`printf "%s" "" tail`)
	if !reflect.DeepEqual(quoted, want) {
		t.Fatalf("double quotes: got %#v, want %#v", quoted, want)
	}
}

func TestParseKeepsBackslashBeforeDollarInDoubleQuotes(t *testing.T) {
	got := Parse(`echo "cost: \$5"`)
	want := []Command{{Words: []string{"echo", `cost: \$5`}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestTokenizeMatchesHookLexer(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"a && b", []string{"a", "&&", "b"}},
		{"a||b", []string{"a", "||", "b"}},
		{"a\nb", []string{"a", "\n", "b"}},
		{"a\r\nb", []string{"a", "\n", "b"}},
		{"echo 'a;b'", []string{"echo", "a;b"}},
		{`echo "a;b"`, []string{"echo", "a;b"}},
		{`echo a\;b`, []string{"echo", "a;b"}},
		{`echo "a\"b"`, []string{"echo", `a"b`}},
		{`echo "cost: \$5"`, []string{"echo", `cost: \$5`}},
		{`echo "a\\b"`, []string{"echo", `a\b`}},
		{`echo "a\$b"`, []string{"echo", `a\$b`}},
		{"echo hi #comment", []string{"echo", "hi"}},
		{"echo hi#x", []string{"echo", "hi"}},
		{"echo ''", []string{"echo", ""}},
		{`echo ""`, []string{"echo", ""}},
	}
	for _, c := range cases {
		got, err := tokenize(c.in)
		if err != nil {
			t.Errorf("tokenize(%q): %v", c.in, err)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("tokenize(%q) = %#v, want %#v", c.in, got, c.want)
		}
	}
}
