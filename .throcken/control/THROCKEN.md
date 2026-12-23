<!-- SPDX-License-Identifier: MIT-0 -->
# THROCKEN.md: Hive Architecture and Boundary Map

> **Hardcoded Tier 3 File:** changes to `.throcken/control/**` need Head Keeper approval.

## 1. Repository Overview
- **Profile:** `cli`
- **Delivery Mode:** `installed`
- **Comb Mode:** `direct`

## 2. Module Boundaries (Directory Leases)
Define the top-level modules Builders may lease:
- `cmd/throcken/`: Operator CLI entrypoint
- `examples/`: Copy-in examples a user installs or runs by hand: the AGENTS.md claims example (T-125), the gate walkthrough, and the sweep timer and service units (T-132, Q-T132-10)
- `internal/claims/`: Claims layer for Backlog.md, GitHub issues and hive tasks: keys, the claim record, the ref store, task sources and the issue mirror (T-124, T-127)
- `internal/comb/`: Unified Git ref `CombBackend` implementation
- `internal/config/`: Parses `.throcken/control/config.yaml` into typed options (T-004)
- `internal/decisions/`: Append-only `DECISIONS.md` writer behind `throcken decide` (T-006)
- `internal/dispatch/`: `throcken dispatch` claim, worktree, headless run and post-run lease check (T-023)
- `internal/forge/`: `Forge` interface, `none` and GitHub adapters, `throcken doctor` probes (T-018)
- `internal/license/`: SPDX header rules and repo check (T-025)
- `internal/layout/`: Repo-relative Throcken path constants (T-011)
- `internal/nectar/`: Nectar scorer: units, 30-day survival, revert clawback, derived from `main` and receipts (T-051, T-052)
- `internal/pace/`: Agent pace profiles, load reading and per-tool render (T-043)
- `internal/quorum/`: Quorum rounds, signed ballots, `sqrt(Nectar)` tally and Head Keeper veto records (T-054)
- `internal/relay/`: `/throcken` comment relay: request parser, policy and approval for claims by contributors without push access (T-065)
- `internal/route/`: Plan router: plan registry, usage readings, pace control and route order, pure and provider-neutral (T-198)
- `internal/runtime/`: `AgentRuntime` adapters and token cap monitors
- `internal/scaffold/`: `throcken init` embedded templates
- `internal/usage/`: Token and cost ledger reader behind `throcken status` (T-022)
- `gate/`: Composite GitHub Action that builds and runs the gate from its own pinned tree (T-036, D-270, D-272)
- `relay/`: Composite GitHub Action that builds and runs `throcken relay` from its own pinned tree (T-065)
- `site/`: Docs site, static, deployed to S3 and CloudFront at getwaggle.dev (T-041, T-061)

## 3. Build and Verification Commands
- **Build:** `go build ./...`
- **Test:** `go test -race ./...`
- **Vet:** `go vet ./...`
- **Format:** `gofmt -l .` (lists unformatted files; empty output means clean)

## 4. Hive Overrides
- **Queen summary (D-182, D-215, D-220):** since the T-023 phase F cutover (D-220) the queen's working handoff follows the Handoff section of her role template (`.throcken/control/handoffs/queen-<n>.md`, gitignored). The committed `.throcken/hive/handoff/queen.md` stays a short summary (framing, standing facts, habits, phase status), refreshed only at phase merges and in records batches, and refers to the Keeper by role, never by name, as the queen does in every committed file, card, PR body and handoff. No hook checks either file. The SessionStart hook prints the newest `queen-<n>.md`, else the summary.
- **Hive scan (D-183):** `.throcken/control/scripts/scan-hive.sh [base] [head]` scans a branch's added lines, path names and commit fields for privacy and dash hits and runs `throcken gate decisions`. It scans the net diff, each non-merge commit against its first parent and each merge commit by remerge diff. Hits print as `<file>:<line>: <rule>` without the matched value, but a path-name hit (`<file>:0`) and the changed-paths list print the path as is. Exit 0 means no hit and every change is an added file under `.throcken/hive/reviews/` or `.throcken/hive/media/`, a pure-append `DECISIONS.md` or an edit to `.throcken/hive/handoff/queen.md`; 1 means a hit; 2 means no hit but some other change (anything outside `.throcken/hive/`, any other added, modified, deleted or renamed hive file, a symlink or a `.gitattributes`). A later guard round appended to an existing review file (role template, Dispatching workers item 3) is a modified hive file, so that batch exits 2. It needs git 2.36 or later and exits 3 under an older git. The queen commits a records batch on its own branch from `origin/main` and runs the scan there: on exit 0 she opens the PR, merges after the Head Keeper's `throcken-approve` at its head and tells the Keeper in one line; on exit 1 or 2 she fixes the hit by rewriting the branch, or keeps the opus guard and the Keeper card.
- **Review depth (D-205):** every Tier 3 first review gets two guards on different models. A fix round gets one confirming guard, alternating models round to round, unless its diff changes code that sends signals, deletes files or git state, or touches leases or claims, or it adds more than 100 non-test lines (D-136); those get two. If a single confirming guard finds a must-fix, the other model confirms the next round.
- **Budgets (D-185, D-210, standing since D-216):** the scout doubles its bottom-up line estimate before setting estimate, target and stop, and gives every brief with a target a planned cut. A build that passes its target before review splits along that cut without a Keeper card; fix and polish rounds after review count toward the stop only. Only crossing the stop goes to the Keeper.
