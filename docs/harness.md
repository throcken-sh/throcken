<!-- SPDX-License-Identifier: Apache-2.0 -->
# The Harness: rules, hook, launch lint and new-repo checks

The Harness is the part of the CLI that holds your standing rules and checks them where work starts. It has four pieces:

- a **rules registry**, one JSON file that lists every standing rule and how it is held;
- a **hook** that blocks a coding agent's shell command when it breaks a rule;
- a **launch lint** that checks a worker brief before a worker starts;
- **new-repo checks** that a fresh repository passes before it ships.

All four run locally, read files in your repository, and send nothing over the network. The router and pacing, which pick a model per job, are a separate and later milestone. This page covers only what is merged.

The command is `waggle` today. The `throcken` name arrives with its own rename and keeps a `waggle` shim for one release.

## What is new

These commands are merged to `main` and wait for a release. Build from source to use them until then.

| Command | What it does |
| --- | --- |
| `waggle rules list`, `check`, `summary`, `explain`, `add` | Read, validate and extend the rules registry. |
| `waggle hook pretooluse`, `audit`, `install` | Block rule-breaking shell commands, count the blocks, and register the hook. |
| `waggle launch lint` | Check a worker brief against a launch template. `waggle dispatch` runs this check before it claims a ticket. |
| `waggle newrepo check` | Run the new-repo checks and exit 1 on a finding. The scaffolded gate runs them too. |

Nothing here changes claims, leases or the merge gate.

## Rules

A rule is one standing instruction with a class that says how it is held:

| Class | Meaning |
| --- | --- |
| a | Enforced by a named check in code. Status is `proposed`, `drafted` or `enforced`. |
| b | A default clause in the launch template. The launch lint requires it. |
| c | Judgment, kept in prose. The registry caps these at 15 unless a layer sets `limits.max_prose`. |
| d | Stale or duplicate. Kept with a reason until it is retired. |

The registry lives at `.waggle/control/rules.json`. The full file format and every problem code are in `internal/rules/SPEC.md`.

```
waggle rules check              # exit 0 clean, 1 problems, 2 cannot load
waggle rules list [--class a]   # rules in merge order, with their layer
waggle rules summary            # counts by layer, class and status, plus unread sources
waggle rules explain <id>       # where a rule came from and which check holds it
```

`rules check` prints one `<code> <id>: <message>` line per problem. The codes are stable, so a script can match them.

### Adding a rule

`waggle rules add` validates a rule and shows the diff before it writes anything. Pass `--dry-run` to see the diff only.

```
waggle rules add --dry-run --file rule.json
waggle rules add --layer project --file rule.json
```

`--file` takes one rule as JSON. The field flags (`--id`, `--class`, `--check`, `--clause` and the rest) build the same rule from the command line. Run `waggle rules add -h` for the full list.

### Layers and a private overlay

A project often has rules it cannot commit: host names, account names, personal habits. Layers keep those out of the repository.

1. The **project file**, `.waggle/control/rules.json`, is committed and shared.
2. **Extra files** are never committed. List them under `rules.extra` in `.waggle/control/config.yaml`, or in the `WAGGLE_RULES_EXTRA` environment variable. Write several paths as one comma-separated string in config. The variable follows the operating system's path-list separator. A relative path starts at the repository root. The config file takes plain values only, so a list is a comma-separated string, not a YAML sequence.

```yaml
rules:
  extra: .private/rules.json
```

Extra files merge on top of the project file, in the order listed. A later layer can add a rule or a check, and can raise a rule's status from `proposed` to `drafted` to `enforced`. It cannot lower a status, change a class, replace a check that already has an implementation, or delete anything. Each limit takes the strictest value any layer declares. The merged result is validated as one registry, so a private rule can point at a clause or check from the project file.

The format also reserves a built-in layer under the project file. The CLI ships no built-in pack yet, so today you have the project file and your extra files.

Keep generic mechanism in the project file and anything about your own hosts, accounts or people in an extra file. The loader cannot tell the difference. Review is what keeps the line.

### Preset files

A preset is a rules file you share. To start from one, copy it to `.waggle/control/rules.json` for a shared baseline, or list it under `rules.extra` to layer it without committing it. Run `waggle rules check` afterward: it reports any problem the merged registry has.

## The hook

The hook reads a coding agent's tool call before it runs. If the shell command breaks an enforced rule, it answers with a deny that names the rule. Otherwise it prints nothing and the call goes ahead.

The parser reads a command the way a shell does. Quoted text, such as a commit message or a pull request body, is never read as a command. Command substitutions are read too, a leading `env` and `NAME=value` assignments are skipped, and `;`, `&`, `|` and newlines separate commands.

A rule becomes a deny when it is class a, its status is `enforced`, and its check has an `impl` of `hook:<name>`. Two names are built in and generic: `raw-worker-start` and `update-branch`. `apply-wrong-role` and `wrong-account-merge` need a parameter on the check (`apply_assign` and `merge_wrapper`). Any other name is a pattern you write as data, with no code:

```json
{
  "version": 1,
  "checks": {
    "deny-force-push": {
      "impl": "hook:deny-force-push",
      "message": "Never force push. Add a commit on top.",
      "match": { "command": "git", "subcommand": "push", "args_any": ["--force", "-f"] }
    }
  },
  "rules": [
    { "id": "no-force-push", "class": "a", "check": "deny-force-push", "status": "enforced",
      "source": "CONTRIBUTING.md:1", "summary": "Never force push." }
  ]
}
```

A hook that cannot read its input or its rules denies the call instead of allowing it. Input above 1 MiB is denied.

### Register and audit it

```
waggle hook install            # print the settings snippet and the file it goes in
waggle hook install --write    # merge it into <repo>/.claude/settings.json
waggle hook audit              # count blocks and permission overrides from the local log
```

`hook install` prints the snippet first. Nothing is written until you pass `--write`, and the merge keeps every other setting in the file. Use `--settings <file>` to target a different settings file.

Each block, and each run in `bypassPermissions` mode, appends one line to a local log. The default is `bypass.jsonl` under `$XDG_STATE_HOME/waggle`, or `~/.local/state/waggle` when that variable is unset. Set `hook.log` in `config.yaml` to move it. A bypass mode is recorded for audit and never skips a deny rule. `hook audit` filters by `--action`, `--rule`, `--since`, `--until` and `--limit`, and prints JSON with `--json`. The log stays on your machine and telemetry never reads it.

## Launch lint

A launch brief is the text you hand a worker. The lint checks it against `.waggle/control/launch-template.json` before the worker starts.

```
waggle launch lint --kind build --brief brief.md
```

It exits 0 when clean, 1 on a finding and 2 when it cannot run. It reports a task text that is too short, AI attribution wording, an em or en dash, a standing-rules clause the template requires but the brief dropped, an unknown host, a blocked repository, a missing item number and a named path that does not exist. A brief with no acceptance check gets a warning, and warnings do not fail the command. The file format and every finding are in `internal/launch/SPEC.md`.

The lint reads the last `Standing rules:` marker in the brief, so a task cannot forge the clause section. `waggle dispatch` runs the same lint before it claims a ticket.

## New-repo checks

`waggle newrepo check [--release] [--json] [PATH]` runs a set of checks over a repository and exits 1 on a finding.

| Check | What a pass means |
| --- | --- |
| `gate` | A gate entry exists and sits in the needs chain of every deploy job. |
| `config-drift` | A repo with an auth dependency has a script that compares production and staging config. |
| `mobile-history` | A repo with a web UI or a native shell has a history test for it. |
| `keyboard-done` | An app with a text input shows a Done or action key and has a test that presses it. |

A check that does not apply reports `NA`. A platform the repo does not have is skipped, not failed. The checks are on by default. A `newrepo:` section in `config.yaml` maps a repo that does not follow the scaffold layout.

```yaml
newrepo:
  enforce: true
  gate:
    enabled: true
  drift:
    enabled: true
    scripts: scripts/check-drift.sh
  history:
    enabled: true
    web_specs: e2e/history.spec.ts
    ios:
      driver: scripts/gate/native-history.sh
      trace: docs/gate/native-history-ios.json
  keyboard_done:
    enabled: true
    platforms: web, ios
```

With `enforce: false` the command prints findings as advice and exits 0.

### `keyboard_done`

- `enabled` turns the check on or off. It is on by default.
- `platforms` lists `web`, `ios` or `android`. An empty list means every platform that has a text input. A platform you leave out is skipped.
- **A PASS is static.** It means the code gives the keyboard a Done or action key and a test of that key exists. It does not mean anyone ran the app and watched the key work.
- `--release` does not change this check. It tightens the checks that read release evidence.
- A file named like `.tsx`, with no name before the suffix, is a dotfile and is no longer read as a source. The same fix applies to `mobile-history`.

## What is not here yet

The router, the subscription registry and pacing are designed and not built. The design note is `docs/rfc-notes/harness-package.md`. The Harness user guide and site pages for the commands above follow once the site's own pages land.
