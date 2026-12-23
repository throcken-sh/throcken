<!-- SPDX-License-Identifier: Apache-2.0 -->
# Design note: the Throcken Harness as a package feature

**Status:** Proposed. Design only, no code is ported by this document. Source: the Head Keeper, Orca item 362, event e20254, "Yes, rules and checks first, then router (Recommended)".

## 1. Summary

Level 19 runs a private Harness in its `l19-hq` repo: a rules registry, a launch gate, a hook that blocks a launch, new-repo checks, and a capacity router with pacing. This RFC moves the generic part into the `throcken` CLI (Go, `cmd/throcken`) in two milestones.

**Milestone 1, rules and checks.** A rules registry, a launch lint, a pre-tool-use hook and a configurable new-repo check set. **Milestone 2, router.** A subscription registry, meters and pacing, designed separately after milestone 1 ships.

`l19-hq` keeps working the whole way. Nothing is deleted there until the package version has run next to a frozen Python baseline with identical output for a full release (section 8).

The command is `throcken` today. Rows that land after T-175 use `throcken` with the shim; the names below follow the rename without redesign.

## 2. What exists today in l19-hq

l19-hq PR 294 merged at `87cc1011`, so the rules, launch gate and hook shapes are settled and the first row is unblocked. The shapes below were read at the PR head `4212850f`; T-178 re-reads the merged files before it fixes the schema. PR 295 is still open, so the new-repo shapes can still move.

| Piece | Where | State |
|---|---|---|
| Rules registry (`ops/rules.json`) and validator (`bin/rules.py`) | l19-hq PR 294, head `4212850f` | merged at `87cc1011` |
| Launch gate (`bin/launch.py`, `ops/launch-template.json`) | PR 294 | merged |
| Enforcement hook (`.claude/hooks/oy-launch-guard.py`) and bypass audit (`bin/launch_audit.py`) | PR 294 | merged, hook drafted and not installed |
| New-repo checks (`harness/newrepo.py`, `harness/README.md`) | l19-hq PR 295 | changes requested |
| Router and pacing (`bin/capacity.py`, `ops/subscriptions.yaml`, `bin/start-worker`) | main | milestone 2 |

The package already has neighbors for these: `internal/dispatch` (claim, worktree, headless run, post-run lease check), `internal/pace` (pace profiles and load reading), `internal/usage` (token and cost ledger) and `internal/config`. The design reuses them instead of adding parallel machinery.

## 3. The rules registry as a package feature

### 3.1 Model

A rule is one standing instruction with a class that says how it is held:

- **a:** enforced by a named check in code. Status is `enforced`, `drafted` or `proposed`.
- **b:** a default clause in the launch template that the launch lint requires.
- **c:** judgment kept in prose. The registry caps these (15 in l19-hq) so prose stays small.
- **d:** stale or duplicate, kept with a reason until retired.

This is the l19-hq model unchanged. Keeping it unchanged is what makes the switch in section 8 a drop-in.

### 3.2 File format

JSON, one file, `.throcken/control/rules.json`. JSON because the l19-hq file is already JSON, Go parses it with the standard library, and a human can still read it. The shape matches `ops/rules.json` at version 1:

```json
{
  "version": 1,
  "sources": [{"path": "docs/POLICY.md", "status": "mapped"}],
  "checks": {
    "launch-lint": {"impl": "builtin:launch-lint", "note": "required clauses present"},
    "no-force-push": {"impl": "hook:deny-force-push", "note": "blocks git push --force"}
  },
  "rules": [
    {"id": "no-force-push", "source": "docs/POLICY.md:12", "class": "a",
     "check": "no-force-push", "status": "enforced",
     "summary": "Never force push; add a commit on top."}
  ]
}
```

Changes from the l19-hq file:

- `impl` is a typed reference: `builtin:<name>` (compiled into throcken), `hook:<name>` (a deny pattern the hook evaluates), `exec:<path>` (an argv the project owns, run with the repo as working directory, exit 0 means pass) or `null` for a proposed check.
- The registry carries a `$schema` pointer to `docs/rules.schema.json` so editors validate it.
- Unknown top-level keys are kept and ignored, so l19-hq's `_doc` and `moved` fields survive a round trip.
- The l19-hq `impl` values (`bin/launch.py`, paths) are read as `exec:` for compatibility during the switch.

The file lives under `.throcken/control/`, which is a hardcoded Tier 3 path. That is deliberate: an agent cannot weaken its own rules without Head Keeper approval.

### 3.3 Layers

The loader merges up to three layers, later layers add rules and may not delete or downgrade an earlier rule's class or status:

1. **Built-in pack.** A small set shipped in the binary (for example the DCO sign-off, no attribution trailer and no force push rules the hive already follows). Opt out by id in config.
2. **Project file.** `.throcken/control/rules.json`, committed.
3. **Extra files.** Paths listed under `rules.extra:` in `.throcken/control/config.yaml`, or the `THROCKEN_RULES_EXTRA` environment variable. These load from outside the repo and are never committed to it.

Layer 3 is how private specifics stay private (section 5).

### 3.4 CLI

| Command | Does |
|---|---|
| `throcken rules list [--class a\|b\|c\|d] [--json]` | One line per rule, with the layer it came from. |
| `throcken rules check` | Validates the merged registry: unique ids, class and status values, check links, clause links, source line numbers inside the file, the prose cap, and that an `enforced` check has an implementation. Exit 1 on any problem. This is the port of `bin/rules.py check`. |
| `throcken rules summary` | Counts per class and status, and unmapped sources. |
| `throcken rules explain ID` | The rule, its source, its check and where the check lives. |
| `throcken rules add` | Appends a rule to the project file after running the same validation, from flags or a JSON body on stdin. It edits the file and prints the diff. It does not commit, so the change goes through the normal lease and review. A new class a rule with status `enforced` is refused unless its check resolves. |

`rules add` never writes to layer 1 or layer 3. A project adds its own rules by running it, or by editing the file by hand and running `rules check` in CI.

### 3.5 Adding a project's own rules

A project does three things. It writes the rule in `.throcken/control/rules.json`. If the rule is class a, it either names a built-in or hook check, or adds an `exec:` check, a small script that exits 1 when the rule is broken. It runs `throcken rules check` in its gate. The gate step is added to the scaffold templates in its own row (T-181), after the CLI row (T-180) ships, so `throcken init` repos get it.

## 4. The hook that blocks a launch

### 4.1 Behavior

`throcken hook pretooluse` reads the hook JSON on stdin (the Claude Code PreToolUse shape), evaluates the deny rules, and prints a deny decision naming the rule and the gate, or prints nothing to allow. This is the port of `oy-launch-guard.py`.

Deny rules are registry entries whose check is `hook:<name>`. A pattern set is data, so a project can add one without code:

```json
{"hook": "deny-force-push", "match": {"command": "git", "args_any": ["--force", "-f"], "subcommand": "push"}}
```

The built-in matchers are the ones l19-hq proves today: raw worker start, update-branch on DCO repos, apply with the wrong role, merge through a wrong-account wrapper. Only the first two are generic. The last two are l19-hq specifics (section 5) and arrive as layer 3 patterns.

### 4.2 The parser is the risky part

The l19-hq hook reads the shell command the way a shell would: quotes respected, so text inside a commit message or PR body is never read as a command; `$( )`, backtick and `<( )` substitutions evaluated recursively; a leading `env` and `NAME=value` assignments skipped; `;`, `&`, `|` and newline as separators. That logic is about 100 lines of Python and carries a large share of the 43 tests in `bin/test_launch.py`.

The Go port must not be a rewrite from memory. The first hook row copies the l19-hq test cases as table fixtures (command string in, deny or allow out) before writing the parser, and the row passes only when every fixture agrees. Fixture commands are sanitized to contain no private hosts or accounts.

### 4.3 Bypass log

Each denial appends one JSON line to a local log (default under the user's state directory, path set by `hook.log` in config). `throcken hook audit` counts gated launches, rule-check failures, blocked bypass attempts and ungated launches, the port of `bin/launch_audit.py`. The log stays on the machine; telemetry (docs/telemetry.md) does not read it.

### 4.4 Install

`throcken hook install` prints the settings snippet and the path to merge it into. It does not write the settings file, so an operator registers the hook on purpose. This matches how the l19-hq draft ships: written, tested, not registered.

## 5. What stays private in l19-hq

The package carries mechanism. l19-hq keeps policy and identity:

- Our hosts, machine names and workspace layout.
- Cloud accounts, profiles, role names and the apply-role rule.
- Operator-specific rules, including prose from the operator home that the registry lists as an unmapped source.
- Test-account and signing identities, and the wrong-account merge wrapper rule.
- The subscription accounts and plan names behind the router (milestone 2).
- The l19-hq launch template clauses that name those things.

They live in l19-hq as a layer 3 file plus its own `exec:` checks. The package never ships them, the conformance fixtures in this repo are sanitized, and `.throcken/control/scripts/scan-hive.sh` scans a branch for the identifiers a public hive must not carry. The PR that ships each row runs it and reports its output.

## 6. Launch lint

l19-hq's `bin/launch.py` does four things: route (pick agent, model, effort), assemble the brief from a per-kind template, lint it, start the worker through `bin/start-worker`, and log the result. Only assemble and lint are rules and checks work.

- `throcken launch lint --kind K --brief FILE` checks the brief against the template's clauses (required text present, paths exist, no attribution, no blocked repo) and exits 1 with the missing clause ids. Clauses are class b rules, so the lint and the registry validate each other.
- The template is `.throcken/control/launch-template.json`, same shape as `ops/launch-template.json`.
- `throcken dispatch` calls the lint before it claims anything, so a failed lint starts nothing. This is a small change inside `internal/dispatch` and falls under its existing tests.
- Routing stays in l19-hq until milestone 2. During milestone 1, `bin/launch.py` keeps choosing the route and calls `throcken launch lint` for the lint step.

## 7. New-repo checks, configurable per project

`harness/newrepo.py` runs four offline, standard-library checks: `gate`, `config-drift`, `mobile-history` and `keyboard-done`. Several assume l19-hq's layout (a particular gate entry, Next.js web specs, a native driver per shell). As a package feature:

- `throcken newrepo check [--release] [--json] [PATH]` runs the enabled checks. Exit 1 if any fail. The check names and the `--json` shape match the Python version.
- Config moves into a `newrepo:` section of `.throcken/control/config.yaml`. Each check has `enabled`, and checks that depend on layout take parameters: the gate entry path, the deploy job name pattern, which platforms the repo has (`web`, `ios`, `android`), the spec and driver globs, and the trace contract file.
- Defaults are conservative: a check whose platform is not listed reports `skipped`, not `failed`.
- Presets (`newrepo.preset: nextjs-expo`) are plain config files. The package ships none that name a private layout. l19-hq's preset lives in its repo and is loaded as an extra file.
- Each check is also usable as a registry check (`builtin:newrepo-gate` and so on), so a rule can say "a new repo must pass the gate check" and `rules check` can verify the link.
- The checks stay heuristic. They prove the pieces exist and agree, not that behavior was observed. The package README says so in the same words l19-hq's does.

PR 295 is still open and may change the check set or the trace contract. The newrepo rows therefore wait on it to merge, and port what merged.

## 8. How l19-hq switches to the package version

The rule for the whole switch: the package is never compared with itself. A frozen Python baseline stays callable in CI from before the first package check runs until after the last wrapper has shipped and one release has passed.

1. **Package ships, nothing changes in l19-hq.** `throcken rules check` runs against a sanitized copy of l19-hq's `ops/rules.json` through a conformance test in this repo, under `internal/rules/testdata`.
2. **Freeze the baseline (T-192).** l19-hq tags the commit whose Python is the reference (`bin/rules.py`, the hook script, `bin/launch.py` lint, `harness/newrepo.py`). The tag is cut only after l19-hq PR 295 has merged, and the row must show `harness/newrepo.py` is present in the tag. A tag without it leaves the new-repo comparison with no Python reference, so the row does not close and CI checks that tag out into a separate directory. Wrappers never replace those files, because the baseline is read from the tag, not from the working tree. The baseline is the only thing the package is compared against.
3. **Parity in l19-hq CI, before any swap.** CI pins the package build and runs the baseline and the package on the same inputs, failing on any difference in the result. Four comparisons are required, in two rows: T-192 runs rules (problem lists), hook (replay the hook fixture commands and compare allow or deny and the named rule) and launch lint (same briefs, same missing-clause ids), and T-193 runs new-repo checks (same repos, same per-check status and `--json` output, using the repos PR 295 was run on). The swap does not start until all four have been green for a full release window.
4. **Swap behind wrappers.** `bin/rules.py`, the hook script and `harness/newrepo.py` shrink to a few lines that exec `throcken`, and `bin/launch.py` calls `throcken launch lint`. The hook settings change from the Python path to `throcken hook pretooluse`. Parity CI keeps running against the tagged baseline. A rollback test runs in the swap PR: revert to the baseline wiring, including the hook settings entry, and the same fixtures still pass. Routing stays in `bin/launch.py` and `bin/start-worker` until milestone 2.
5. **Delete the Python** in a separate later PR, one release after the swap, once parity has stayed green with the wrappers in place. Only that PR retires the tag and the parity step.

l19-hq owns steps 2 to 5 in its own repo and its own review. This repo's rows produce what those steps consume (a release, sanitized fixtures and a documented compatibility contract), and the l19-hq rows are tracked here so their order is visible.

## 9. Milestone 2: router and pacing (separate)

Milestone 2 does not start until milestone 1 has shipped and l19-hq adoption is complete, meaning the Python is deleted (section 8, step 5) and the user guide is released. Recorded here so milestone 1 does not box it in.

- **Subscription registry.** A schema for the subscriptions an operator holds: provider, plan, which agents and models each covers, and its limits. The package ships the schema and an empty example. Accounts and plans stay in l19-hq as layer 3 data.
- **Meters.** Read usage per subscription. `internal/usage` already reads the token and cost ledger, so meters extend it with a per-subscription window instead of adding a second reader.
- **Pacing.** `internal/pace` already holds agent pace profiles and load reading. The router adds a budget view: how much of each window is spent against how much of the window has passed.
- **Router.** `throcken route --kind K` returns agent, model, effort and a reason, and refuses hand-picked ones when the registry says so. `throcken dispatch` and `throcken launch` call it.
- **Port source.** `bin/capacity.py`, `ops/subscriptions.yaml` and `bin/start-worker`. The same parity method applies: a frozen baseline and the package agree on the same recorded inputs before any swap.

Dependencies, named:

- The rules registry and `rules check` (T-179, T-180), because routing refusals are class a rules.
- The launch lint and its dispatch hook (T-186, T-187), because the router plugs in at the same step.
- The hook (T-184), which blocks a raw worker start that skips the router.
- `internal/usage`, `internal/pace` and `internal/dispatch`, which the router extends and calls. Changes to them are Tier 3 neighbors and get two guards (D-205).
- The user guide (T-196) and the Python deletion (T-195), so adoption is complete first.

Milestone 2 opens with its design row (T-197). It defines the remaining rows after the registry schema row (T-198).

## 10. Risks

- **The hook parser port is the main correctness risk.** A permissive parser silently allows a bypass. Mitigation: fixtures first, parity against the frozen baseline, and two guards on different models for that row (D-205).
- **Moving targets.** l19-hq PR 294 is merged, so the rules, launch and hook rows are unblocked. PR 295 is still open, so the new-repo rows wait for it. If its review changes the check set, the affected row's brief is rewritten, not the design.
- **Scope creep into policy.** The built-in pack must stay small. Anything naming a host, account or person goes in layer 3.
- **A package that tests itself.** Wrappers over the package compared with the package prove nothing. Section 8 requires the frozen tag and four comparisons before the swap.

## 11. Rows

See `.throcken/hive/ROADMAP.md`, section "Throcken Harness package". Milestone 1 is T-178 to T-196. Milestone 2 is T-197 and T-198.
