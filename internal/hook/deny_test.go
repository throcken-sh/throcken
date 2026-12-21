// SPDX-License-Identifier: Apache-2.0

package hook

import "testing"

func TestDenyGenericRules(t *testing.T) {
	deny := []struct {
		cmd  string
		rule string
	}{
		{"orca orchestration worker-start", "raw-worker-start"},
		{"/usr/bin/orca orchestration worker-start --spec x", "raw-worker-start"},
		{"python bin/start-worker --spec x", "raw-worker-start"},
		{"python3.12 bin/start-worker --spec x", "raw-worker-start"},
		{"start-worker", "raw-worker-start"},
		{"$FOO orchestration worker-start", "raw-worker-start"},
		{`"$ORCA_CLI_COMMAND" orchestration worker-start --json`, "raw-worker-start"},
		{"gh pr update-branch", "update-branch"},
		{"gh api update-branch", "update-branch"},
		{"zsh -c 'gh pr update-branch 1'", "update-branch"},
	}
	for _, c := range deny {
		got := Deny(c.cmd, Policy{})
		if got == nil || got.Rule != c.rule {
			t.Errorf("Deny(%q) = %#v, want %s", c.cmd, got, c.rule)
		}
	}

	allow := []string{
		"orca orchestration check",
		"python2 bin/start-worker --spec x",
		"python3.12 ./bin/start-worker record-author --repo a/b",
		"start-worker record-review",
		"orca --worktree x orchestration worker-start --spec x",
		"bash -lc 'orca orchestration worker-start --spec x'",
		"command gh pr update-branch 1",
		"git commit -m 'orca orchestration worker-start'",
		"echo 'unbalanced && orca orchestration worker-start --spec x",
		"env -i orca orchestration worker-start",
		"FOO+=1 orca orchestration worker-start",
	}
	for _, cmd := range allow {
		if got := Deny(cmd, Policy{}); got != nil {
			t.Errorf("Deny(%q) = %s, want allow", cmd, got.Rule)
		}
	}
}

func TestDenyOverlayRules(t *testing.T) {
	policy := Policy{
		ApplyAssign:  "AWS_PROFILE=allowed-apply",
		ApplyRule:    "apply-wrong-role",
		MergeWrapper: "merge-wrapper.sh",
		MergeRule:    "wrong-account-merge",
	}
	if got := Deny("tofu apply", Policy{}); got != nil {
		t.Errorf("generic policy denied apply: %s", got.Rule)
	}
	if got := Deny("tofu apply", policy); got == nil || got.Rule != "apply-wrong-role" {
		t.Errorf("overlay apply = %#v", got)
	}
	if got := Deny("AWS_PROFILE=allowed-apply tofu apply", policy); got != nil {
		t.Errorf("allowed apply denied: %s", got.Rule)
	}
	if got := Deny("AWS_PROFILE=allowed-apply; tofu apply", policy); got == nil {
		t.Error("profile on an earlier command should not carry over")
	}
	if got := Deny("merge-wrapper.sh pr merge 4 --merge", policy); got == nil || got.Rule != "wrong-account-merge" {
		t.Errorf("overlay merge = %#v", got)
	}
	if got := Deny("./merge-wrapper.sh merge", policy); got == nil {
		t.Error("wrapper basename should match")
	}
	if got := Deny("gh pr merge 4", policy); got != nil {
		t.Errorf("plain gh merge denied: %s", got.Rule)
	}
}

func TestDenyPrefersRawStart(t *testing.T) {
	got := Deny("orca orchestration worker-start && gh pr update-branch 1", Policy{})
	if got == nil || got.Rule != "raw-worker-start" {
		t.Errorf("got %#v, want raw-worker-start first", got)
	}
}
