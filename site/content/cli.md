<!-- SPDX-License-Identifier: Apache-2.0 -->
# CLI reference

`throcken <command> [flags]`. Usage lines and flag help below are the ones defined in `cmd/throcken/`; `throcken <command> -h` prints the same for your build. [Using the Harness commands](/docs/using-the-harness/) walks through them in an empty repo. The commands you need for the gate are `init --gate-only`, `claim`, `release`, `gate` and `doctor`. Other commands manage project roles, worktrees and decisions.

This page is reference. If you want to know what to say to your agent and what you will see, read [Working with your agent](/docs/working-with-your-agent/). If you are an agent, read [For agents](/docs/agents/) first.

## Who runs each command

Most commands are not typed by a person in daily use. This table says who or what runs each one, and where the repository says so. "Coordinator" is a session the person trusts to write claims. "Worker" is the agent that does the task.

### Run by automation

| Command | What runs it | Source |
| :--- | :--- | :--- |
| `throcken gate verify` | The gate workflow, on every pull request. | `internal/scaffold/templates/throcken-gate.yml.tmpl` |
| `throcken rules check --if-configured` | A step of the same workflow. | `internal/scaffold/templates/throcken-gate.yml.tmpl` |
| `throcken nectar gate-receipt` | The workflow's optional `gate-receipt` job, on a push to the default branch. | [The gate spec](/docs/gate/#14-release-records-written-by-the-gate-run) |
| `throcken hook pretooluse` | The agent tool, before each tool call, once `hook install --write` has added the entry. | `cmd/throcken/hook_install.go` |
| `throcken launch lint` | `throcken dispatch` runs the same lint before it claims a ticket. A launch script can call it too. | [Launch lint](/docs/using-the-harness/#launch-lint) |
| `throcken sweep` | A timer on your own host. Nothing else runs it. | `cmd/throcken/init_claims.go`, `examples/sweep/` |
| `throcken usage read` | A scheduler you set up, such as cron or launchd. | [Readings](/docs/using-the-harness/#readings) |

### Run by an agent

| Command | Which agent | Source |
| :--- | :--- | :--- |
| `throcken dispatch`, `throcken dispatch clean --host-record` | The coordinator. It brings every nonzero exit to the person. | `internal/scaffold/templates/roles/queen.md` |
| `throcken dispatch clean <ticket>` | The coordinator, after the person approves. A reviewer's own worktree needs no approval. | `internal/scaffold/templates/roles/queen.md` |
| `throcken claim <task> --dirs`, `throcken release` | The coordinator or a person. Never the worker. | [Who writes the claim](/docs/recipes/#who-writes-the-claim) |
| `throcken force-release` without `--oid` | The coordinator may run this step, which only looks. | `internal/scaffold/templates/roles/queen.md` |
| `throcken gate verify`, on a branch before its pull request | The worker, or a hook in the agent tool. | [Claude Code agent teams](/docs/recipes/claude-code-agent-teams/) |
| `throcken claim <id>` for a Backlog.md task, under the cooperative claims section of `AGENTS.md` | The agent that takes the task. This claim is cooperative and the gate does not read it. | `internal/scaffold/templates/claims-agents.md.tmpl` |
| `throcken next`, `throcken claims`, `throcken scope`, `throcken renew` | An agent or a person working under cooperative claims. | [Project commands](#project-commands) |
| `throcken init --gate-only`, when the person asks for it | Any agent with a shell. | `INSTALL-AGENT.md` |
| Read-only commands: `status`, `claims`, `hives status`, `rules list`, `rules explain`, `rules summary`, `hook audit`, `route`, `pace`, `nectar`, `nectar explain`, `quorum status`, `quorum verify`, `telemetry show`, `version` | Any agent or person. | They change no claim and no tracked file. |

### Run by a person

| Command | Why a person | Source |
| :--- | :--- | :--- |
| `throcken init`, `throcken doctor` | One-time setup. The gate mode is the person's decision. An agent can run them when asked. | [Quick start](/docs/quick-start/) |
| `throcken hook install --write` | It changes what the agent tool may run. | [Register and audit it](/docs/using-the-harness/#register-and-audit-it) |
| `throcken claim`, in a gate-only setup with no coordinator | The gate does not check who wrote a claim, so the worker must not write its own. | [Claims and leases](/docs/claims-and-leases/#who-writes-a-claim) |
| `throcken force-release` with `--oid` | It deletes a claim. Only the first login in `gate.approvers` may, from their own shell. | `internal/scaffold/templates/roles/queen.md` |
| `throcken vote`, `throcken quorum open`, `close` and `veto` | Each signs with the person's SSH key. | [Quorum](/docs/quorum/) |
| `throcken decide`, `throcken rules add` | An agent can prepare the entry. The file is under `.throcken/`, so the change merges only through the project owner: an approval at the head commit for the decisions log under `.throcken/hive/`, a signature or an admin merge for the rules file. | [The gate](/docs/gate/#5-risk-tiers-and-protected-paths) |
| `throcken usage set` | The person types in a number. | [Readings](/docs/using-the-harness/#readings) |
| `throcken upgrade --apply`, `throcken migrate`, `throcken uninstall --apply`, `throcken nectar backfill --apply` | Maintenance that rewrites protected files or records. | The rows below |

A row in "Run by a person" does not mean an agent cannot type the command. It means a person should decide that it runs.

## Exit codes

`throcken -h`, `--help` and `help` print the usage on stdout and exit `0`. `throcken -v` and `--version` print the same line as `throcken version` and exit `0`. With no command, or an unknown one, the CLI prints usage on stderr and exits `2`; an unknown command is named first, with a `did you mean` hint when it is within two edits of a real one. `throcken version` takes no arguments: `throcken version extra` prints `throcken version takes no arguments` on stderr and exits `2`.

`gate` and `doctor` share a convention: `0` pass, `1` a check failed or a required setting is missing, `2` usage, `3` git or I/O error (an unreadable config, forge or default branch).

## Gate commands

### `throcken init`

Scaffold Throcken into the current directory.

| Flag | Default | Meaning |
| :--- | :--- | :--- |
| `--gate-only` | off | Write only `.github/workflows/throcken-gate.yml`, a small `.throcken/control/config.yaml` and `.throcken/hive/DECISIONS.md`. |
| `--mode` | asks, or `guard` | The gate mode to seed in the config: `guard`, `open` or `hold`. `guard` and `hold` fail the check on a finding. `open` reports findings as warnings and passes, for a solo repo. Without the flag, `init` asks on a terminal whether this is a solo repo and writes `guard` when there is no terminal. A config that already exists keeps its mode. |
| `--claims` | off | Claims-only install for cooperative claims on issues and Backlog.md tasks: write `throcken.yml` (skipped where `.throcken/control/config.yaml` already exists), add a Claims section to `AGENTS.md` and create the labels `claimed` and `throcken-task`. It installs no gate, and it cannot be combined with any flag in this table except `--no-labels`. It ends by printing how to set up the `throcken sweep` timer. |
| `--no-labels` | off | With `--claims`, do not create the labels. Print the `gh label create` commands instead. |
| `--profile` | `cli` | Project profile (v0.1: `cli`). |
| `--delivery` | `installed` | `installed` or `hosted`. |
| `--forge` | `github` | Forge adapter (v0.1: `github`). |
| `--comb-mode` | `direct` | Claim ref mode: `direct` (`relay` is accepted but not implemented). |
| `--runtime` | `claude-code` | Local agent runtime: `claude-code` or `none`. |
| `--force` | off | Rewrite managed Throcken files. Seeded files are never overwritten. |

`--gate-only` refuses a build that has neither a clean commit stamp nor a release tag, because it pins the gate Action to that build.

`init` takes no arguments. Exit codes: `0` done, `1` init failed (a refused build, a legacy layout, a bad marker, an I/O error or an unsupported `--runtime`; nothing is written), `2` usage (an unknown flag, a positional argument such as `throcken init foo`, `--no-labels` without `--claims`, `--claims` with a flag it refuses, or an invalid `--profile`, `--delivery`, `--forge`, `--comb-mode` or `--mode`, whose message lists the allowed values).

### `throcken claim`

```
throcken claim <task> --dirs <a,b> --gate light|full [--branch <name>]... [--ttl <duration>] [--owner <id>] [--base <rev>] [--repo <dir>] [--json]
```

Lease directories for a task. A coordinator or trusted contributor runs this before assigning the task. See [Claims and leases](/docs/claims-and-leases/).

| Flag | Meaning |
| :--- | :--- |
| `--dirs` | Comma-separated directories to lease. |
| `--gate` | `light` or `full`. |
| `--branch` | PR branch this claim accepts. Repeatable, up to 4. |
| `--ttl` | Claim lifetime in whole minutes. Default `leases.default_ttl_minutes`. |
| `--owner` | Claim owner, usually your GitHub login. Required without `.throcken/control/local.yaml`; otherwise defaults to its `keeper_id`. |
| `--base` | Revision whose config lists protected paths. Default: `main` on the remote. |
| `--repo` | Repository. Default `.`. |
| `--json` | Print one JSON object. |

### `throcken release`

```
throcken release <task> [--branch <name>] [--unmerged] [--co <id>]... [--owner <id>] [--repo <dir>] [--json]
```

Give back your claim once its branch has merged. The release also records who held the task, in `refs/throcken/receipts/main`; [Reputation](/docs/nectar/) scores from those records.

| Flag | Meaning |
| :--- | :--- |
| `--branch` | The branch: `t-<nnn>` or `throcken/T-<nnn>` with an optional suffix. |
| `--unmerged` | Release without the merged check, for a task that makes no PR or a PR merged by squash or rebase. |
| `--co` | Another contributor who shares the credit with you in the release record. Repeatable, up to 4. |
| `--owner`, `--repo`, `--json` | As for `claim`. |

### `throcken force-release`

```
throcken force-release <task> | --ref <ref> [--oid <id> --reason <text>] [--owner <id>] [--repo <dir>] [--json]
```

Clear a stuck or malformed claim, whoever owns it. Only the first login in `gate.approvers`, read from main on the remote and never from local files, may clear one. It takes two runs and never asks for confirmation.

1. Without `--oid` it only looks. It prints the claim, who may clear it and the exact second command, and writes nothing.
2. With `--oid` and `--reason` it deletes the claim ref, but only if the ref is still at that object id. It records who cleared it and why in `refs/throcken/audit/force-releases`.

| Flag | Meaning |
| :--- | :--- |
| `--ref` | The full claim ref, as `status` or an error printed it, instead of `<task>`. |
| `--oid` | The full object id the first run printed. |
| `--reason` | Why the claim is cleared, 1 to 512 bytes. Stored in the record, never printed. |
| `--owner`, `--repo`, `--json` | As for `claim`. |

The check is advisory: anyone who can push to the remote can delete a claim ref with raw git and leave no record. The command does not run inside a dispatch worktree.

### `throcken gate`

```
throcken gate <check> --base <rev> --head <rev> [--repo <dir>]
```

The merge-gate checks CI runs against a pull request. Each compares `merge-base(base, head)` to head. There is no override flag: an override is an admin merge that bypasses the required check.

| Check | What it does |
| :--- | :--- |
| `verify` | Runs `leases`, `tiers` and `decisions`, reports every failure and exits with the worst code. This is what the workflow runs. |
| `leases` | Every commit is bound to a task and its paths stay inside the claim's directories. |
| `tiers` | No commit touches a Tier 3 path (including `gate.protected_paths` of the base config) or, under a `light` claim, a Tier 2 path. |
| `decisions` | Rejects any change to `DECISIONS.md` that is not a pure append of well-formed entries. |

`--base` and `--head` are required. `--repo` defaults to `.`. `verify`, `leases` and `tiers` also take `--branch <name>` (default `GITHUB_HEAD_REF` under GitHub Actions). Details and the code behind each check are in the [gate spec](/docs/gate/#9-output-and-exit-codes).

### `throcken doctor`

```
throcken doctor [--repo <dir>] [--no-write]
```

Checks that claim refs can be pushed and the gate is a required check. It reports `claim-refs`, `required-gate` and `up-to-date`. It also prints an informational `claims` finding, which names the first malformed claim and the `throcken force-release --ref` line that clears it, and says who may run `force-release`; it never changes the exit code. `--no-write` skips the temporary refs it would otherwise push under `refs/throcken/probe/`. It does not check that PRs are required, required reviews, code-owner review, or which app may post the check. See [the gate spec](/docs/gate/#12-install-and-throcken-doctor).

### `throcken telemetry`

```
throcken telemetry show [--repo <dir>]
```

Prints the exact JSON that this week's telemetry report would hold, computed from local refs. It needs no network, writes nothing and works whether `telemetry.enabled` is true or false. Nothing is sent today: the sender is not built yet, and the `telemetry:` section in `.throcken/control/config.yaml` (`enabled`, default `false`) is only read. An older build ignores the section.

A field with no local source is left out, never guessed. Today that is the stage fields, the gate counts, `forge_capability` and the cycle counts. Any of `claim_rate`, `receipt_rate`, `claim_to_merge_hours` and `ticket_to_merge_hours` is also left out when no receipt merged in the last 7 days. The install id lives in a file under `.git/throcken/`. `show` never creates it: without the file it leaves out `install_id` and prints one line on stderr saying so. The payload holds no login, path, URL, commit SHA or ticket text. Every field and the never-sent list are in [the payload schema](https://github.com/throcken-sh/throcken/blob/main/docs/telemetry.md).

## Harness commands

They send nothing over the network. `throcken rules`, `hook`, `launch` and `newrepo` read files in your repository. `throcken route` and `throcken usage` use two files in your user directories. `throcken usage read` also runs the reader commands your plan file names, and what a reader does is up to its author.

| Command | Usage | Purpose |
| :--- | :--- | :--- |
| `throcken rules` | `throcken rules list [--class a\|b\|c\|d] [--json]`, `check`, `summary`, `explain <id>`, `add [--layer project\|<extra-path>] [--dry-run] (--file <rule.json> \| --id <id> ...)`, each with `[--repo <dir>]` | Read, validate and extend the rules registry at `.throcken/control/rules.json` and its extra layers. `check` exits 0 clean, 1 on problems and 2 when it cannot load. |
| `throcken hook` | `throcken hook pretooluse [--repo <dir>]`, `throcken hook audit [--repo <dir>] [--action block\|override] [--rule <id>] [--since <time>] [--until <time>] [--limit <n>] [--json]`, `throcken hook install [--repo <dir>] [--settings <file>] [--write]` | `pretooluse` reads a tool call on stdin and prints a deny that names the rule, or nothing. `audit` counts the blocks and permission overrides in the local log. `install` prints the settings entry, and merges it with `--write`. |
| `throcken launch` | `throcken launch lint --kind <k> --brief <file> [--repo <name>] [--worktree <w>] [--host <h>] [--template <file>] [--json]` | Check a worker brief against `.throcken/control/launch-template.json`. Exit 0 clean, 1 findings, 2 cannot run. |
| `throcken newrepo` | `throcken newrepo check [--release] [--json] [PATH]` | Run the new-repo checks: `gate`, `config-drift`, `mobile-history` and `keyboard-done`. Exit 0 clean, 1 findings, 2 cannot run. |
| `throcken route` | `throcken route --kind <k> [--exclude <id>]... [--plans <file>] [--readings <file>] [--json]` | Print which of your plans should take a job of kind `<k>` now, and why every other plan was skipped. It reads `throcken/plans.json` in your user config directory and `throcken/readings.jsonl` in your user state directory, and it starts nothing. Exit 0 with a route, 1 with none, 2 when a file is missing or unreadable. |
| `throcken usage` | `throcken usage read [--plan <id>]... [--timeout <d>] [--plans <file>] [--readings <file>] [--allow-repo-file]`, `throcken usage set <plan> --window <name> --used <n> --reset <time> [--plans <file>] [--readings <file>]` | Record how much of each plan is used, for `throcken route`. `read` runs the reader command of each plan, without a shell, and appends the one reading line it prints. `set` appends a reading you type in. Both drop readings over 8 days old. A plan file inside a repository checkout is refused by `read` unless `--allow-repo-file` is given. No reader for any vendor ships. On `main`, not in a release yet (v0.2.0 has no `usage`). Exit 0 done, 1 when a reader failed, 2 cannot run. |

The full walk-through, with every example, is [Using the Harness commands](/docs/using-the-harness/).

## Project commands

These serve the full Throcken project workflow: roles (an **investigator** triages and maps leases, a **builder** implements, a **reviewer** checks the work, a **planner** writes briefs), worktrees and a decisions log. You do not need them to run the gate. The Reputation and Quorum commands are in [their own section](#reputation-and-quorum).

| Command | Usage | Purpose |
| :--- | :--- | :--- |
| `throcken status` | `throcken status [--repo <dir>]` | Active claims, daemon state and per-ticket token use. It also names malformed claims with the `force-release` line that clears them, and warns about two claims whose directories differ only in letter case. It syncs claims once per run, and the table and the warnings read that one sync. |
| `throcken claims` | `throcken claims [--mine] [--check <key>] [--owner <id>] [--repo <dir>] [--json]` | List held claims and project leases. `--mine` lists only yours. `--check <key>` exits 0 only if you still hold the key's live claim, as this clone last wrote it. |
| `throcken next` | `throcken next [--claim] [--source backlog\|github\|hive] [--label <l>]... [--paths a,b] [--lead <name>] [--owner <login>] [--max-per-holder <n>] [--repo <dir>] [--json]` | Print the top task nobody holds, from Backlog.md, GitHub issues and project tasks. Without `--claim` it writes nothing. `--claim` claims the task and tries the next one on a lost race. |
| `throcken scope` | `throcken scope <key> --paths <a,b> [--owner <id>] [--repo <dir>] [--json]` | Set the paths your live claim on a key touches, or clear them with `--paths ""`. A scope that loses an overlap is reverted and the claim stays. |
| `throcken renew` | `throcken renew --mine [--ttl <duration>] [--owner <id>] [--repo <dir>] [--json]` | Renew every claim you hold in one push, then re-check overlaps. `--mine` is required. |
| `throcken sweep` | `throcken sweep [--remote <name>] [--repo <owner/repo>] [--dry-run] [--json]` | Delete claims past expiry and grace (at most 10 a run, each logged), re-render the issues of the claims left, and remember the claims it saw in `refs/throcken/sweep-state`. It never deletes a project `ticket-<n>` ref or a malformed claim. `--dry-run` prints the plan and writes nothing. Run it from a timer on your own host (see [Claims and leases](/docs/claims-and-leases/)). |
| `throcken hives` | `throcken hives status [--registry <file>] [--json]`, `throcken hives plan new\|add\|show\|list\|check\|brief\|rm` | A read-only view across several projects listed in a registry file, and cross-repo plans. |
| `throcken decide` | `throcken decide --file <path \| -> [--repo <dir>] [--dry-run]` | Append one decision entry to `.throcken/hive/DECISIONS.md` from a JSON file. `--dry-run` validates and prints the entry and writes nothing. |
| `throcken dispatch` | `throcken dispatch <ticket> --role builder\|forager --dir <path>... --gate light\|full --no-cell` | Claim a ticket, run a worker in a worktree and check its changes against the claim. Run `throcken dispatch <ticket> --help` for every flag. |
| `throcken pace` | `throcken pace [--repo <dir>] [--tool claude-code\|copilot\|gas-town]`, `throcken pace report [--json] [--plans <file>] [--readings <file>]` | Show the agent pace set for this repo and how to apply it in each agent tool. `report` is separate from the repo: for each plan in your plan file it prints the open usage window (used, burn rate, target rate, and where the burn leads) and the last scored resets, and keeps 12 scores for each plan in `scores.json` next to the readings file. `report` is on `main`, not in a release yet. |
| `throcken upgrade` | `throcken upgrade [--apply] [--diff] [--allow-downgrade] [--runtime=claude-code\|none] [--pr [--author "Name <email>"]] [--to <tag-or-sha>]` | Print the plan to re-render managed files from this build and move `throcken.pin`. `--apply` executes it. `--pr` (needs `--apply`) then commits the changes on a new `throcken/upgrade-<pin>` branch, pushes it and opens a bump PR with `gh`, using `GH_TOKEN` or your `gh auth login`. It never merges and opens nothing if the apply changed nothing. The commit author, committer and `Signed-off-by` line come from `git config user.name` and `user.email`. `--author "Name <email>"` overrides them and is valid only with `--pr`. With neither it refuses before it writes anything. `--pr` refuses when the work tree has uncommitted or untracked files ("work tree is not clean"), so commit or stash first. It stages only the files the apply wrote. Example: `throcken upgrade --apply --pr --author "Jo Doe <jo@example.com>"`. |
| `throcken migrate` | `throcken migrate [--repo <dir>] [--dry-run]`, `throcken migrate --refs [--remote <name>] [--prune] [--repo <dir>] [--dry-run]` | Move a repository set up under the old Waggle names. Without `--refs` it renames `.waggle/` to `.throcken/` with `git mv`, with the gate workflow and the lines that name them, staged and not committed; in a checkout that pulled the move it moves the untracked files left under `.waggle/`. With `--refs` it copies every `refs/waggle/*` ref to `refs/throcken/*` and checks each copy; `--prune` then deletes the old refs. v0.2.0 is the last release whose gate reads the old names on a pull request. |
| `throcken uninstall` | `throcken uninstall [--apply]` | Print the plan to remove everything `init` installed. `--apply` executes it and needs a clean tree. |
| `throcken version` | `throcken version` (also `throcken -v`, `throcken --version`) | Print the version. |

### Role status

`throcken dispatch` runs these roles today.

| Role | Status | What it does |
| :--- | :--- | :--- |
| Builder | Ready | `throcken dispatch <ticket> --role builder` claims the ticket, runs the agent in a worktree and checks its changes against the claim. |
| Investigator | Ready | `--role forager` does triage, repro and lease mapping the same way. |
| Reviewer | Ready | `--role guard` runs the review agent on a branch. The required merge check runs separately. |

## Reputation and Quorum

[Reputation](/docs/nectar/) is the reputation score and [Quorum](/docs/quorum/) the priority rounds weighted by it.

| Command | Usage | Purpose |
| :--- | :--- | :--- |
| `throcken nectar` | `throcken nectar [--repo <dir>] [--keeper <id>] [--now <rfc3339>] [--main <oid>] [--receipts <oid>] [--no-fetch] [--recompute] [--json]` | Print every contributor's score, every count of a rule that gave less than full credit, and the inputs it was scored at. |
| `throcken nectar explain` | `throcken nectar explain <task> [--repo <dir>] [--now <rfc3339>] [--main <oid>] [--receipts <oid>] [--no-fetch] [--json]` | Show why one task earned what it did. |
| `throcken nectar backfill` | `throcken nectar backfill [--apply] [--owner <id>] [--repo <dir>] [--json]` | Add release records for tasks that merged before records existed. |
| `throcken nectar gate-receipt` | `throcken nectar gate-receipt --before <sha> --after <sha> [--actor <id>] [--repo <dir>] [--json]` | Write a release record after a merge for a task that still has a live claim. The gate workflow's optional `gate-receipt` job runs it; see [the recipe](/docs/recipes/gate-run-receipts/). |
| `throcken vote` | `throcken vote --round <n> <item>=<votes>... [--dry-run] [--key <path>] [--now <rfc3339>] [--repo <dir>] [--json]` | Cast a signed ballot in an open round. `--dry-run` checks the votes and prints the cost. |
| `throcken quorum` | `throcken quorum open\|status\|veto\|close\|verify` | Open, show, close and recheck priority rounds. Each subcommand has its own row below. |
| `throcken quorum open` | `throcken quorum open (--items T-101,issue-7 \| --from-roadmap) [--closes <rfc3339>] [--key <path>] [--now <rfc3339>] [--repo <dir>] [--json]` | Start a round. Only a registered key of a `gate.approvers` login can open one. |
| `throcken quorum status` | `throcken quorum status [--round <n>] [--next] [--now <rfc3339>] [--repo <dir>] [--json]` | Scores so far, raw votes, credits left, vetoes and ballots not counted. `--next` lists what can be picked up from a closed round. |
| `throcken quorum veto` | `throcken quorum veto --round <n> --item <id\|all> --decision D-<n> [--key <path>] [--repo <dir>]` | The project owner removes one item, or rejects the round, citing a decision in `DECISIONS.md`. |
| `throcken quorum close` | `throcken quorum close --round <n> [--key <path>] [--repo <dir>] [--json]` | End a round after its close time and record the signed tally. |
| `throcken quorum verify` | `throcken quorum verify --round <n> [--receipt <oid>] [--repo <dir>] [--json]` | Recompute the tally from the refs and fail unless it matches byte for byte. |

Quorum needs OpenSSH `ssh-keygen` with `-Y` support. Exit codes for `vote` and `quorum`: `0` done, `1` a check or validation failed, `2` usage, `3` git, signing tool or file error.

## JSON output

Commands with `--json` print one JSON object on one line of stdout. During 0.x, new keys may be added to these objects but existing keys are not renamed or removed. Read the keys you need and ignore the rest.

`claim`, `release`, `force-release`, `nectar backfill` and `nectar gate-receipt` share an envelope: `version` (now `1`), `command`, `ok`. A failure has `ok: false`, `task` and `error` (`code`, `exit`, `message`); `nectar backfill` and `nectar gate-receipt` leave out `task`. A success adds these top-level keys:

- `claim`: `task`, `outcome`, `claim` (`task`, `owner`, `gate`, `directories`, `claimed_at`, `expires_at`, `ref`, `oid`, `branches`), `notes`, `warnings`.
- `release`: `task`, `outcome`, `oid`, `merged`, `branch`, `receipt`, `warnings`.
- `force-release`: `task`, `outcome`, `ref`, `oid`, `owner`, `gate`, `directories`, `expires_at`, `expired`, `malformed_reason`, `caller`, `first_approver`, `authorized`, `base`, `next`, `audit_oid`, `warnings`.
- `nectar backfill`: `applied`, `written`, `items`, `warnings`.
- `nectar gate-receipt`: `written`, `items`, `warnings`.

`throcken nectar --json` has no envelope. Its keys are `schema_version`, `rules_version`, `repo`, `main_sha`, `computed_at`, `keepers`, `unattributed` and `orphaned`. `throcken hives status --json` has `hives` and `cards`.

`throcken status` and `throcken doctor` have no `--json`. `nectar explain`, `vote`, `quorum`, `hives plan` and `dispatch` also take `--json`; this page does not list their keys yet. Golden files under `cmd/throcken/testdata/json/` pin the shape of `claim`, `release`, `force-release` and `nectar`.
