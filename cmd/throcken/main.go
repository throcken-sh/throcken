// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"io"
	"os"
	"sort"
)

// version is set by the release build: -ldflags "-X main.version=<tag without v>".
// It feeds the version command only, never throcken.pin.
var version = "0.1.0-dev"

// printVersion writes the version line to w.
func printVersion(w io.Writer) {
	fmt.Fprintf(w, "throcken v%s\n", version)
}

// Exit codes shared by run: 0 done, 1 failed, 2 usage.
const exitUsage = 2

func main() {
	os.Exit(runMain(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.Getenv))
}

// runMain dispatches one throcken invocation and returns its exit code. args
// excludes the program name.
func runMain(args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) < 1 {
		printUsageTo(stderr)
		return exitUsage
	}
	rest := args[1:]

	if msg := legacyRefusal(args[0], rest); msg != "" {
		fmt.Fprintln(stderr, msg)
		return 1
	}
	switch args[0] {
	case "-h", "--help", "help":
		printUsageTo(stdout)
		return 0
	case "-v", "--version":
		printVersion(stdout)
		return 0
	case "version":
		if len(rest) > 0 {
			fmt.Fprintln(stderr, "throcken version takes no arguments")
			return exitUsage
		}
		printVersion(stdout)
		return 0
	case "init":
		cwd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(stderr, "error resolving working directory: %v\n", err)
			return 1
		}
		return runInit(rest, cwd, stdout, stderr)
	case "decide":
		return runDecide(rest, stdin, stdout, stderr)
	case "gate":
		return runGate(rest, stdout, stderr, getenv)
	case "uninstall":
		return runUninstall(rest, stdout, stderr)
	case "dispatch":
		return runDispatch(rest, stdout, stderr)
	case "claim":
		return runClaim(rest, stdout, stderr)
	case "release":
		return runTaskRelease(rest, stdout, stderr)
	case "claims":
		return runClaims(rest, stdout, stderr)
	case "sweep":
		return runSweep(rest, stdout, stderr, getenv)
	case "next":
		return runNext(rest, stdout, stderr, getenv)
	case "hook":
		return runHook(rest, stdin, stdout, stderr, getenv)
	case "rules":
		return runRules(rest, stdout, stderr, getenv)
	case "launch":
		return runLaunch(rest, stdin, stdout, stderr)
	case "newrepo":
		return runNewrepo(rest, stdout, stderr)
	case "scope":
		return runScope(rest, stdout, stderr)
	case "renew":
		return runRenew(rest, stdout, stderr)
	case "force-release":
		return runForceRelease(rest, stdout, stderr)
	case "nectar":
		return runNectar(rest, stdout, stderr)
	case "vote":
		return runVote(rest, stdout, stderr)
	case "quorum":
		return runQuorum(rest, stdout, stderr)
	case "status":
		return runStatus(rest, stdout, stderr)
	case "hives":
		return runHives(rest, stdout, stderr, getenv)
	case "pace":
		if len(rest) > 0 && rest[0] == "report" {
			return runPaceReport(rest[1:], stdout, stderr, getenv)
		}
		return runPace(rest, stdout, stderr)
	case "route":
		return runRoute(rest, stdout, stderr, getenv)
	case "usage":
		return runUsage(rest, stdout, stderr, getenv)
	case "upgrade":
		return runUpgrade(rest, stdout, stderr)
	case "migrate":
		return runMigrate(rest, stdout, stderr)
	case "doctor":
		return runDoctor(rest, stdout, stderr, getenv)
	case "telemetry":
		return runTelemetry(rest, stdout, stderr)
	}
	fmt.Fprintf(stderr, "Unknown subcommand %q\n", args[0])
	if near := nearCommand(args[0]); near != "" {
		fmt.Fprintf(stderr, "did you mean %q?\n", near)
	}
	fmt.Fprintln(stderr)
	printUsageTo(stderr)
	return exitUsage
}

// commandNames lists every subcommand, for "did you mean" hints.
var commandNames = []string{"init", "decide", "gate", "dispatch", "claim", "claims", "sweep", "next", "hook", "rules", "launch", "newrepo", "scope", "renew", "release", "force-release", "nectar", "vote", "quorum", "uninstall", "status", "hives", "pace", "route", "usage", "upgrade", "migrate", "doctor", "telemetry", "version", "help"}

// nearCommand returns the command closest to word within edit distance 2,
// or "" when none is that close.
func nearCommand(word string) string {
	names := append([]string(nil), commandNames...)
	sort.Strings(names)
	best, bestD := "", 3
	for _, n := range names {
		if d := editDistance(word, n); d < bestD {
			best, bestD = n, d
		}
	}
	return best
}

// editDistance is the Levenshtein distance between a and b.
func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}

// printUsage writes the usage to stdout.
func printUsage() { printUsageTo(os.Stdout) }

// printUsageTo writes the usage to w.
func printUsageTo(w io.Writer) {
	fmt.Fprintln(w, `throcken - task claims and a merge gate for AI coding agents on Git

Usage:
  throcken <command> [flags]

Commands:
  init      Scaffold .throcken/control/, .throcken/hive/, the gate workflow, and local runtime shims (--gate-only: the gate workflow, a small config and DECISIONS.md; --claims: only throcken.yml, an AGENTS.md section and two labels)
  decide    Append one decision entry to .throcken/hive/DECISIONS.md from a JSON file (--file)
  gate      Merge-gate checks CI runs against a pull request: verify, decisions, leases, tiers
  dispatch  Claim a ticket, run a worker in a worktree, check its changes against the claim (throcken dispatch <ticket> --help)
  claim     Claim a task or key: throcken claim <task|key> --dirs <a,b> --gate light|full for a ticket, --paths <a,b> for a key [--json]
  claims    List held claims and directory leases, or check one: throcken claims [--mine] [--check <key>] [--json]
  sweep     Delete expired claims, re-render their issues and remember what it saw in refs/throcken/sweep-state: throcken sweep [--remote <name>] [--repo <owner/repo>] [--dry-run] [--json]
  next      Print the top task nobody holds, from Backlog.md, GitHub issues and Throcken task files; --claim claims it, trying the next on a lost race: throcken next [--claim] [--source s] [--json]
  scope     Set the paths of your claim on a key, or clear them: throcken scope <key> --paths <a,b> [--json]
  renew     Renew every claim you hold in one push: throcken renew --mine [--ttl <duration>] [--json]
  release   Give back your claim for a <task|key> once its branch has merged [--json]
  force-release  Clear a stuck or malformed claim: inspect first, then run again with --oid and --reason (first login in gate.approvers only)
  nectar    Reputation score from merged tasks that last 30 days on main without a revert: throcken nectar [--json] [explain <task>]; backfill adds missing release records
  vote      Spend your credits on task and issue priority in an open round: throcken vote --round <n> T-101=3
  quorum    Open, show, close and recheck priority rounds weighted by Nectar: throcken quorum open|status|veto|close|verify
  uninstall Print the plan to remove everything init installed; --apply executes it (clean tree required)
  status    Active claims, daemon state and per-ticket token use
  hives     Read-only view across your hives from a registry file: throcken hives status [--registry <file>] [--json]; cross-repo plans: throcken hives plan
  pace      Show the agent pace set for this repo and how to apply it in each agent tool [--tool]; throcken pace report scores each finished reset of your plans and shows each open window [--json]
  route     Print which of your plans should take a job now, and why each other plan was skipped: throcken route --kind <k> [--exclude <id>]... [--json]
  usage     Record how much of each plan is used, for throcken route: throcken usage read runs each plan's reader command, throcken usage set <plan> --window <name> --used <n> --reset <time> types one in
  rules     The standing-rules registry: throcken rules list|check|summary|explain|add [--repo <dir>]
  hook      Block an agent's tool call that breaks a rule, and audit the blocks: throcken hook pretooluse|audit|install
  launch    Check a worker brief against the launch template: throcken launch lint --kind <k> --brief <file>
  newrepo   New-repo checks (gate, config-drift, mobile-history, keyboard-done): throcken newrepo check [--release] [--json] [PATH]
  upgrade   Print the plan to re-render managed files from this build and move throcken.pin; --apply executes it
  migrate   Move a repository set up as Waggle to the Throcken names: the control folder (.waggle/ to .throcken/), or with --refs the claim and record refs
  doctor    Check that claim refs can be pushed and the gate is a required check [--no-write]
  telemetry Print the exact weekly telemetry report, with no network: throcken telemetry show [--repo <dir>]
  version   Print version`)
}
