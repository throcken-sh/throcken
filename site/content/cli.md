<!-- SPDX-License-Identifier: Apache-2.0 -->
# CLI reference

`waggle <command> [flags]`. Usage lines and flag help below are the ones the source on `main` defines (`cmd/waggle/`); `waggle <command> -h` prints the same for your build. Everything on this page except the Harness commands is in the current release, v0.1.10. The Harness commands `rules`, `hook`, `launch` and `newrepo` are **on main**: merged, not in a release yet. [Using the Harness commands](/docs/using-the-harness/) walks through them in an empty repo. The commands you need for the gate are `init --gate-only`, `claim`, `release`, `gate` and `doctor`. Other commands manage project roles, worktrees and decisions.

## Exit codes

`waggle -h`, `--help` and `help` print the usage on stdout and exit `0`. `waggle -v` and `--version` print the same line as `waggle version` and exit `0`. With no command, or an unknown one, the CLI prints usage on stderr and exits `2`; an unknown command is named first, with a `did you mean` hint when it is within two edits of a real one. `waggle version` takes no arguments: `waggle version extra` prints `waggle version takes no arguments` on stderr and exits `2`.

`gate` and `doctor` share a convention: `0` pass, `1` a check failed or a required setting is missing, `2` usage, `3` git or I/O error (an unreadable config, forge or default branch).

## Gate commands

### `waggle init`

Scaffold Throcken into the current directory.

| Flag | Default | Meaning |
| :--- | :--- | :--- |
| `--gate-only` | off | Write only `.github/workflows/waggle-gate.yml`, a small `.waggle/control/config.yaml` and `.waggle/hive/DECISIONS.md`. |
| `--profile` | `cli` | Project profile (v0.1: `cli`). |
| `--delivery` | `installed` | `installed` or `hosted`. |
| `--forge` | `github` | Forge adapter (v0.1: `github`). |
| `--comb-mode` | `direct` | Claim ref mode: `direct` (`relay` is accepted but not implemented). |
| `--runtime` | `claude-code` | Local agent runtime: `claude-code` or `none`. |
| `--force` | off | Rewrite managed Throcken files. Seeded files are never overwritten. |

`--gate-only` refuses a build that has neither a clean commit stamp nor a release tag, because it pins the gate Action to that build.

`init` takes no arguments. Exit codes: `0` done, `1` init failed (a refused build, a legacy layout, a bad marker, an I/O error or an unsupported `--runtime`; nothing is written), `2` usage (an unknown flag, a positional argument such as `waggle init foo`, or an invalid `--profile`, `--delivery`, `--forge` or `--comb-mode`, whose message lists the allowed values).

### `waggle claim`

```
waggle claim <task> --dirs <a,b> --gate light|full [--branch <name>]... [--ttl <duration>] [--owner <id>] [--base <rev>] [--repo <dir>] [--json]
```

Lease directories for a task. A coordinator or trusted contributor runs this before assigning the task. See [Claims and leases](/docs/claims-and-leases/).

| Flag | Meaning |
| :--- | :--- |
| `--dirs` | Comma-separated directories to lease. |
| `--gate` | `light` or `full`. |
| `--branch` | PR branch this claim accepts. Repeatable, up to 4. |
| `--ttl` | Claim lifetime in whole minutes. Default `leases.default_ttl_minutes`. |
| `--owner` | Claim owner, usually your GitHub login. Required without `.waggle/control/local.yaml`; otherwise defaults to its `keeper_id`. |
| `--base` | Revision whose config lists protected paths. Default: `main` on the remote. |
| `--repo` | Repository. Default `.`. |
| `--json` | Print one JSON object. |

### `waggle release`

```
waggle release <task> [--branch <name>] [--unmerged] [--co <id>]... [--owner <id>] [--repo <dir>] [--json]
```

Give back your claim once its branch has merged. The release also records who held the task, in `refs/waggle/receipts/main`; [Reputation](/docs/nectar/) scores from those records.

| Flag | Meaning |
| :--- | :--- |
| `--branch` | The branch: `t-<nnn>` or `waggle/T-<nnn>` with an optional suffix. |
| `--unmerged` | Release without the merged check, for a task that makes no PR or a PR merged by squash or rebase. |
| `--co` | Another contributor who shares the credit with you in the release record. Repeatable, up to 4. |
| `--owner`, `--repo`, `--json` | As for `claim`. |

### `waggle force-release`

```
waggle force-release <task> | --ref <ref> [--oid <id> --reason <text>] [--owner <id>] [--repo <dir>] [--json]
```

Clear a stuck or malformed claim, whoever owns it. Only the first login in `gate.approvers`, read from main on the remote and never from local files, may clear one. It takes two runs and never asks for confirmation.

1. Without `--oid` it only looks. It prints the claim, who may clear it and the exact second command, and writes nothing.
2. With `--oid` and `--reason` it deletes the claim ref, but only if the ref is still at that object id. It records who cleared it and why in `refs/waggle/audit/force-releases`.

| Flag | Meaning |
| :--- | :--- |
| `--ref` | The full claim ref, as `status` or an error printed it, instead of `<task>`. |
| `--oid` | The full object id the first run printed. |
| `--reason` | Why the claim is cleared, 1 to 512 bytes. Stored in the record, never printed. |
| `--owner`, `--repo`, `--json` | As for `claim`. |

The check is advisory: anyone who can push to the remote can delete a claim ref with raw git and leave no record. The command does not run inside a dispatch worktree.

### `waggle gate`

```
waggle gate <check> --base <rev> --head <rev> [--repo <dir>]
```

The merge-gate checks CI runs against a pull request. Each compares `merge-base(base, head)` to head. There is no override flag: an override is an admin merge that bypasses the required check.

| Check | What it does |
| :--- | :--- |
| `verify` | Runs `leases`, `tiers` and `decisions`, reports every failure and exits with the worst code. This is what the workflow runs. |
| `leases` | Every commit is bound to a task and its paths stay inside the claim's directories. |
| `tiers` | No commit touches a Tier 3 path (including `gate.protected_paths` of the base config) or, under a `light` claim, a Tier 2 path. |
| `decisions` | Rejects any change to `DECISIONS.md` that is not a pure append of well-formed entries. |

`--base` and `--head` are required. `--repo` defaults to `.`. `verify`, `leases` and `tiers` also take `--branch <name>` (default `GITHUB_HEAD_REF` under GitHub Actions). Details and the code behind each check are in the [gate spec](/docs/gate/#9-output-and-exit-codes).

### `waggle doctor`

```
waggle doctor [--repo <dir>] [--no-write]
```

Checks that claim refs can be pushed and the gate is a required check. It reports `claim-refs`, `required-gate` and `up-to-date`. It also prints an informational `claims` finding, which names the first malformed claim and the `waggle force-release --ref` line that clears it, and says who may run `force-release`; it never changes the exit code. `--no-write` skips the temporary refs it would otherwise push under `refs/waggle/probe/`. It does not check that PRs are required, required reviews, code-owner review, or which app may post the check. See [the gate spec](/docs/gate/#12-install-and-waggle-doctor).

### `waggle telemetry`

```
waggle telemetry show [--repo <dir>]
```

Prints the exact JSON that this week's telemetry report would hold, computed from local refs. It needs no network, writes nothing and works whether `telemetry.enabled` is true or false. Nothing is sent today: the sender is not built yet, and the `telemetry:` section in `.waggle/control/config.yaml` (`enabled`, default `false`) is only read. An older build ignores the section.

A field with no local source is left out, never guessed. Today that is the stage fields, the gate counts, `forge_capability` and the cycle counts. Any of `claim_rate`, `receipt_rate`, `claim_to_merge_hours` and `ticket_to_merge_hours` is also left out when no receipt merged in the last 7 days. The install id lives in a file under `.git/waggle/`. `show` never creates it: without the file it leaves out `install_id` and prints one line on stderr saying so. The payload holds no login, path, URL, commit SHA or ticket text. Every field and the never-sent list are in [the payload schema](https://github.com/throcken-sh/throcken/blob/main/docs/telemetry.md).

## Harness commands

These four commands are on main, not in v0.1.10. Build from source to use them. They read files in your repository and send nothing over the network.

| Command | Usage | Purpose |
| :--- | :--- | :--- |
| `waggle rules` | `waggle rules list [--class a\|b\|c\|d] [--json]`, `check`, `summary`, `explain <id>`, `add [--layer project\|<extra-path>] [--dry-run] (--file <rule.json> \| --id <id> ...)`, each with `[--repo <dir>]` | Read, validate and extend the rules registry at `.waggle/control/rules.json` and its extra layers. `check` exits 0 clean, 1 on problems and 2 when it cannot load. |
| `waggle hook` | `waggle hook pretooluse [--repo <dir>]`, `waggle hook audit [--repo <dir>] [--action block\|override] [--rule <id>] [--since <time>] [--until <time>] [--limit <n>] [--json]`, `waggle hook install [--repo <dir>] [--settings <file>] [--write]` | `pretooluse` reads a tool call on stdin and prints a deny that names the rule, or nothing. `audit` counts the blocks and permission overrides in the local log. `install` prints the settings entry, and merges it with `--write`. |
| `waggle launch` | `waggle launch lint --kind <k> --brief <file> [--repo <name>] [--worktree <w>] [--host <h>] [--template <file>] [--json]` | Check a worker brief against `.waggle/control/launch-template.json`. Exit 0 clean, 1 findings, 2 cannot run. |
| `waggle newrepo` | `waggle newrepo check [--release] [--json] [PATH]` | Run the new-repo checks: `gate`, `config-drift`, `mobile-history` and `keyboard-done`. Exit 0 clean, 1 findings, 2 cannot run. |

The full walk-through, with every example, is [Using the Harness commands](/docs/using-the-harness/).

## Project commands

These serve the full Throcken project workflow: roles (an **investigator** triages and maps leases, a **builder** implements, a **reviewer** checks the work, a **planner** writes briefs), worktrees and a decisions log. You do not need them to run the gate. The Reputation and Quorum commands are in [their own section](#reputation-and-quorum).

| Command | Usage | Purpose |
| :--- | :--- | :--- |
| `waggle status` | `waggle status [--repo <dir>]` | Active claims, daemon state and per-ticket token use. It also names malformed claims with the `force-release` line that clears them, and warns about two claims whose directories differ only in letter case. It syncs claims once per run, and the table and the warnings read that one sync. |
| `waggle claims` | `waggle claims [--mine] [--check <key>] [--owner <id>] [--repo <dir>] [--json]` | List held claims and project leases. `--mine` lists only yours. `--check <key>` exits 0 only if you still hold the key's live claim, as this clone last wrote it. |
| `waggle next` | `waggle next [--claim] [--source backlog\|github\|hive] [--label <l>]... [--paths a,b] [--lead <name>] [--owner <login>] [--max-per-holder <n>] [--repo <dir>] [--json]` | Print the top task nobody holds, from Backlog.md, GitHub issues and project tasks. Without `--claim` it writes nothing. `--claim` claims the task and tries the next one on a lost race. |
| `waggle scope` | `waggle scope <key> --paths <a,b> [--owner <id>] [--repo <dir>] [--json]` | Set the paths your live claim on a key touches, or clear them with `--paths ""`. A scope that loses an overlap is reverted and the claim stays. |
| `waggle renew` | `waggle renew --mine [--ttl <duration>] [--owner <id>] [--repo <dir>] [--json]` | Renew every claim you hold in one push, then re-check overlaps. `--mine` is required. |
| `waggle sweep` | `waggle sweep [--remote <name>] [--repo <owner/repo>] [--dry-run] [--json]` | Delete claims past expiry and grace (at most 10 a run, each logged), re-render the issues of the claims left, and remember the claims it saw in `refs/waggle/sweep-state`. It never deletes a project `ticket-<n>` ref or a malformed claim. `--dry-run` prints the plan and writes nothing. Run it from a timer on your own host (see [Claims and leases](/docs/claims-and-leases/)). |
| `waggle hives` | `waggle hives status [--registry <file>] [--json]`, `waggle hives plan new\|add\|show\|list\|check\|brief\|rm` | A read-only view across several projects listed in a registry file, and cross-repo plans. |
| `waggle decide` | `waggle decide --file <path \| -> [--repo <dir>] [--dry-run]` | Append one decision entry to `.waggle/hive/DECISIONS.md` from a JSON file. `--dry-run` validates and prints the entry and writes nothing. |
| `waggle dispatch` | `waggle dispatch <ticket> --role builder\|forager --dir <path>... --gate light\|full --no-cell` | Claim a ticket, run a worker in a worktree and check its changes against the claim. Run `waggle dispatch <ticket> --help` for every flag. |
| `waggle pace` | `waggle pace [--repo <dir>] [--tool claude-code\|copilot\|gas-town]` | Show the agent pace set for this repo and how to apply it in each agent tool. |
| `waggle upgrade` | `waggle upgrade [--apply] [--diff] [--allow-downgrade] [--runtime=claude-code\|none] [--pr [--author "Name <email>"]] [--to <tag-or-sha>]` | Print the plan to re-render managed files from this build and move `waggle.pin`. `--apply` executes it. `--pr` (needs `--apply`) then commits the changes on a new `waggle/upgrade-<pin>` branch, pushes it and opens a bump PR with `gh`, using `GH_TOKEN` or your `gh auth login`. It never merges and opens nothing if the apply changed nothing. The commit author, committer and `Signed-off-by` line come from `git config user.name` and `user.email`. `--author "Name <email>"` overrides them and is valid only with `--pr`. With neither it refuses before it writes anything. `--pr` refuses when the work tree has uncommitted or untracked files ("work tree is not clean"), so commit or stash first. It stages only the files the apply wrote. Example: `waggle upgrade --apply --pr --author "Jo Doe <jo@example.com>"`. |
| `waggle uninstall` | `waggle uninstall [--apply]` | Print the plan to remove everything `init` installed. `--apply` executes it and needs a clean tree. |
| `waggle version` | `waggle version` (also `waggle -v`, `waggle --version`) | Print the version. |

### Role status

`waggle dispatch` runs these roles today.

| Role | Status | What it does |
| :--- | :--- | :--- |
| Builder | Ready | `waggle dispatch <ticket> --role builder` claims the ticket, runs the agent in a worktree and checks its changes against the claim. |
| Investigator | Ready | `--role forager` does triage, repro and lease mapping the same way. |
| Reviewer | Ready | `--role guard` runs the review agent on a branch. The required merge check runs separately. |

## Reputation and Quorum

[Reputation](/docs/nectar/) is the reputation score and [Quorum](/docs/quorum/) the priority rounds weighted by it.

| Command | Usage | Purpose |
| :--- | :--- | :--- |
| `waggle nectar` | `waggle nectar [--repo <dir>] [--keeper <id>] [--now <rfc3339>] [--main <oid>] [--receipts <oid>] [--no-fetch] [--recompute] [--json]` | Print every contributor's score, every count of a rule that gave less than full credit, and the inputs it was scored at. |
| `waggle nectar explain` | `waggle nectar explain <task> [--repo <dir>] [--now <rfc3339>] [--main <oid>] [--receipts <oid>] [--no-fetch] [--json]` | Show why one task earned what it did. |
| `waggle nectar backfill` | `waggle nectar backfill [--apply] [--owner <id>] [--repo <dir>] [--json]` | Add release records for tasks that merged before records existed. |
| `waggle nectar gate-receipt` | `waggle nectar gate-receipt --before <sha> --after <sha> [--actor <id>] [--repo <dir>] [--json]` | Write a release record after a merge for a task that still has a live claim. The gate workflow's optional `gate-receipt` job runs it; see [the recipe](/docs/recipes/gate-run-receipts/). |
| `waggle vote` | `waggle vote --round <n> <item>=<votes>... [--dry-run] [--key <path>] [--now <rfc3339>] [--repo <dir>] [--json]` | Cast a signed ballot in an open round. `--dry-run` checks the votes and prints the cost. |
| `waggle quorum` | `waggle quorum open\|status\|veto\|close\|verify` | Open, show, close and recheck priority rounds. Each subcommand has its own row below. |
| `waggle quorum open` | `waggle quorum open (--items T-101,issue-7 \| --from-roadmap) [--closes <rfc3339>] [--key <path>] [--now <rfc3339>] [--repo <dir>] [--json]` | Start a round. Only a registered key of a `gate.approvers` login can open one. |
| `waggle quorum status` | `waggle quorum status [--round <n>] [--next] [--now <rfc3339>] [--repo <dir>] [--json]` | Scores so far, raw votes, credits left, vetoes and ballots not counted. `--next` lists what can be picked up from a closed round. |
| `waggle quorum veto` | `waggle quorum veto --round <n> --item <id\|all> --decision D-<n> [--key <path>] [--repo <dir>]` | The project owner removes one item, or rejects the round, citing a decision in `DECISIONS.md`. |
| `waggle quorum close` | `waggle quorum close --round <n> [--key <path>] [--repo <dir>] [--json]` | End a round after its close time and record the signed tally. |
| `waggle quorum verify` | `waggle quorum verify --round <n> [--receipt <oid>] [--repo <dir>] [--json]` | Recompute the tally from the refs and fail unless it matches byte for byte. |

Quorum needs OpenSSH `ssh-keygen` with `-Y` support. Exit codes for `vote` and `quorum`: `0` done, `1` a check or validation failed, `2` usage, `3` git, signing tool or file error.

## JSON output

Commands with `--json` print one JSON object on one line of stdout. During 0.x, new keys may be added to these objects but existing keys are not renamed or removed. Read the keys you need and ignore the rest.

`claim`, `release`, `force-release`, `nectar backfill` and `nectar gate-receipt` share an envelope: `version` (now `1`), `command`, `ok`. A failure has `ok: false`, `task` and `error` (`code`, `exit`, `message`); `nectar backfill` and `nectar gate-receipt` leave out `task`. A success adds these top-level keys:

- `claim`: `task`, `outcome`, `claim` (`task`, `owner`, `gate`, `directories`, `claimed_at`, `expires_at`, `ref`, `oid`, `branches`), `notes`, `warnings`.
- `release`: `task`, `outcome`, `oid`, `merged`, `branch`, `receipt`, `warnings`.
- `force-release`: `task`, `outcome`, `ref`, `oid`, `owner`, `gate`, `directories`, `expires_at`, `expired`, `malformed_reason`, `caller`, `first_approver`, `authorized`, `base`, `next`, `audit_oid`, `warnings`.
- `nectar backfill`: `applied`, `written`, `items`, `warnings`.
- `nectar gate-receipt`: `written`, `items`, `warnings`.

`waggle nectar --json` has no envelope. Its keys are `schema_version`, `rules_version`, `repo`, `main_sha`, `computed_at`, `keepers`, `unattributed` and `orphaned`. `waggle hives status --json` has `hives` and `cards`.

`waggle status` and `waggle doctor` have no `--json`. `nectar explain`, `vote`, `quorum`, `hives plan` and `dispatch` also take `--json`; this page does not list their keys yet. Golden files under `cmd/waggle/testdata/json/` pin the shape of `claim`, `release`, `force-release` and `nectar`.
