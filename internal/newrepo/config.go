// SPDX-License-Identifier: Apache-2.0

package newrepo

// Config is the new-repo check mapping. Empty values mean the scaffold
// defaults. Enforce defaults to true when a caller uses DefaultConfig.
type Config struct {
	Enforce bool
	// Desktop is true for a desktop app, false for one that is not, and nil
	// to detect it. A desktop app has no mobile-history or keyboard-done.
	Desktop *bool
	// Exclude lists top-level directories the history and keyboard checks
	// do not read as source. Empty means every folder is read.
	Exclude  []string
	Gate     GateConfig
	Drift    DriftConfig
	History  HistoryConfig
	Keyboard KeyboardConfig
}

// HistoryConfig maps the mobile-history check. Platform blocks are
// optional: a platform the repo does not have is skipped.
type HistoryConfig struct {
	// Enabled runs the check. Default true.
	Enabled bool
	// WebSpecs lists repo-relative web history specs. When set, they replace
	// the search for history.spec.* files.
	WebSpecs []string
	IOS      NativeHistory
	Android  NativeHistory
}

// NativeHistory maps one native platform. Empty values mean the scaffold
// defaults.
type NativeHistory struct {
	// Driver defaults to scripts/gate/native-history.sh.
	Driver string
	// Trace defaults to docs/gate/native-history-<platform>.json.
	Trace string
}

// KeyboardConfig maps the keyboard-done check.
type KeyboardConfig struct {
	// Enabled runs the check. Default true.
	Enabled bool
	// Platforms limits the check to web, ios and android entries. Empty
	// means every platform that has a text input. A platform left out is
	// skipped.
	Platforms []string
}

// DriftConfig maps the config-drift check.
type DriftConfig struct {
	// Enabled runs the check. Default true.
	Enabled bool
	// Scripts lists repo-relative drift script paths tried first.
	Scripts []string
}

// GateConfig maps a repo whose gate lives outside the scaffold layout.
type GateConfig struct {
	// Enabled runs the gate check. Default true.
	Enabled bool
	// Entry lists extra gate entry paths, or npm:<script> names.
	Entry []string
	// Jobs maps a workflow file name to the job ids that are the gate.
	// Every listed job must sit in a deploy job's needs chain.
	Jobs map[string][]string
	// DeployJobs maps a workflow file name to jobs treated as deploys even
	// when their steps hide the deploy.
	DeployJobs map[string][]string
	// Exempt maps "workflow:job" to a reason. A blank reason fails.
	Exempt map[string]string
	// Deploys is false when the repo declares it does not deploy from Actions.
	// Nil means the key is unset.
	Deploys *bool
	// NoDeployReason is required when Deploys is false.
	NoDeployReason string
	// MergeGate names the pull-request job that protects production, as
	// workflow.yml:job.
	MergeGate string
	// ReleaseEvidence "external" skips the committed release report.
	ReleaseEvidence string
}

// DefaultConfig is the mapping used when no newrepo section is present.
func DefaultConfig() Config {
	return Config{
		Enforce:  true,
		Gate:     GateConfig{Enabled: true},
		Drift:    DriftConfig{Enabled: true},
		History:  HistoryConfig{Enabled: true},
		Keyboard: KeyboardConfig{Enabled: true},
	}
}

// Result is one check outcome. Status is PASS, FAIL, UNKNOWN or NA.
type Result struct {
	Check  string `json:"check"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

func result(name, status, detail string) Result {
	return Result{Check: name, Status: status, Detail: detail}
}
