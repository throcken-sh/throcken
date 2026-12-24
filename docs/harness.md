<!-- SPDX-License-Identifier: Apache-2.0 -->
# The Harness commands: rules, hook, launch lint and new-repo checks

These four commands keep a coding agent inside your project's rules. Install `throcken` with the [quick start](/docs/quick-start/). They run locally, read files in your repository and send nothing over the network.

- `throcken rules` keeps a registry of your project's standing rules and validates it.
- `throcken launch lint` checks a task brief against the clauses your rules require.
- `throcken hook` stops an agent's shell command that breaks a rule, and logs each block.
- `throcken newrepo check` looks at a new project's files and test evidence.

A fifth command, `throcken route`, says which of the plans you pay for should take a job. It reads two files outside your repository and starts nothing. `throcken usage` fills one of them: it runs a reader command you write for each plan, or stores a number you type in. `throcken pace report` scores each finished reset. No reader for any vendor is in the package, and neither is failover. See [Route](#route) below and the [roadmap](/docs/roadmap/).

Follow the examples in a new repository, in the order shown.

## Start from an empty repository

`throcken init --gate-only` writes a gate workflow, `.throcken/control/config.yaml` and `.throcken/hive/DECISIONS.md`. It does not write a rules registry or a launch template, so you create those below. Every block in this guide is meant to be pasted in order, in one shell.

```sh
mkdir demo && cd demo && git init -q
throcken init --gate-only
export XDG_STATE_HOME="$PWD/.state"   # keeps the hook log inside the demo
```

## Rules

A rule is one standing instruction with a class that says how it is held:

| Class | Meaning |
| --- | --- |
| a | Enforced by a named check in code. Status is `proposed`, `drafted` or `enforced`. |
| b | A default clause in the launch template. The launch lint requires it. |
| c | Judgment, kept in prose. The registry caps these at 15 unless a layer sets `limits.max_prose`. |
| d | Stale or duplicate. Kept with a reason until it is retired. |

The registry lives at `.throcken/control/rules.json`. A new repo has none, and `throcken rules check` exits 2 until you write one. This is the smallest useful file: one class b rule that the launch template below points back at.

```sh
cat > .throcken/control/rules.json <<'EOF'
{
  "version": 1,
  "rules": [
    {
      "id": "sign-off",
      "class": "b",
      "clause": "sign-off",
      "source": "CONTRIBUTING.md",
      "summary": "Every commit is signed off."
    }
  ]
}
EOF
```

The launch template is the other half of that rule. Write it now so the registry checks out:

```sh
cat > .throcken/control/launch-template.json <<'EOF'
{
  "version": 1,
  "hosts": ["laptop"],
  "clauses": [
    {
      "id": "sign-off",
      "rule": "sign-off",
      "text": "Sign off every commit with git commit -s.",
      "require": "git commit -s"
    }
  ]
}
EOF
```

Now read the registry. `check` prints one `<code> <id>: <message>` line per problem, so a script can match the stable codes, and exits 0 clean, 1 on problems and 2 when it cannot load.

```sh
throcken rules check
throcken rules list
throcken rules summary
throcken rules explain sign-off
```

The full file format and every problem code are in `internal/rules/SPEC.md`.

### A registry that already lives elsewhere

If your project already keeps these files outside `.throcken/control/`, name them in `config.yaml` instead of copying them:

```text
rules:
  path: config/rules.json
  template: config/launch-template.json
```

`rules.path` is the project registry and `rules.template` is the launch template that `rules check` and `launch lint` read. Both are paths inside the repository, and a link in the path is followed before that is checked, so a file or folder that links outside the repository is refused. `rules check`, `hook`, `launch lint` and the scaffolded gate follow links inside the repository. `dispatch` reads the template from the base revision's git objects and refuses a link at the template path even when it stays inside the repository. A file named this way must exist (the hook included, and also when the path is the default location), and `--template` on `launch lint` still overrides `rules.template`.

### Adding a rule

`throcken rules add` validates a rule and shows the diff before it writes. `--dry-run` shows the diff only. `--file` takes one rule as JSON, and `--layer project` (the default) or an extra file's path picks where it is written. Field flags (`--id`, `--class`, `--check`, `--clause` and the rest) build the same rule from the command line; `throcken rules add -h` lists them.

```sh
cat > rule.json <<'EOF'
{
  "id": "small-prs",
  "class": "c",
  "source": "CONTRIBUTING.md",
  "summary": "Keep pull requests small."
}
EOF
throcken rules add --dry-run --file rule.json
throcken rules add --file rule.json
throcken rules check
```

### Layers and a private overlay

A project often has rules it cannot commit: host names, account names, personal habits. Layers keep those out of the repository.

1. The **project file**, `.throcken/control/rules.json`, is committed and shared.
2. **Extra files** are never committed. List them under `rules.extra` in `.throcken/control/config.yaml`, or in the `THROCKEN_RULES_EXTRA` environment variable. The config file takes plain values only, so several paths are one comma-separated string, not a YAML sequence. The variable follows the operating system's path-list separator. A relative path starts at the repository root.

```sh
mkdir .private && echo ".private/" >> .gitignore
cat > .private/rules.json <<'EOF'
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
    {
      "id": "no-force-push",
      "class": "a",
      "check": "deny-force-push",
      "status": "enforced",
      "source": "CONTRIBUTING.md",
      "summary": "Never force push."
    }
  ]
}
EOF
cat >> .throcken/control/config.yaml <<'EOF'

rules:
  extra: .private/rules.json
EOF
throcken rules list
```

The list now shows `no-force-push` from the `extra` layer. Extra files merge on top of the project file, in the order listed. A later layer can add a rule or a check and can raise a rule's status from `proposed` to `drafted` to `enforced`. It cannot lower a status, change a class, replace a check that already has an implementation, or delete anything. Each limit takes the strictest value any layer declares. The merged result is validated as one registry, so a private rule can point at a clause or check from the project file.

The format reserves a built-in layer under the project file. The CLI ships no built-in pack yet, so today you have the project file and your extra files.

Keep generic mechanism in the project file and anything about your own hosts, accounts or people in an extra file. The loader cannot tell the difference. Review keeps the line.

### Preset files

A preset is a rules file you share. To start from one, copy it to `.throcken/control/rules.json` for a shared baseline, or list it under `rules.extra` to layer it without committing it. Run `throcken rules check` afterward: it reports any problem in the merged registry.

### In the scaffolded gate

The gate workflow that `throcken init --gate-only` writes runs `throcken rules check --if-configured` on a pull request. A project with no registry (no `.throcken/control/rules.json` and no `rules.path` or `rules.template` in the config) is skipped and the step says so. A project that names a registry is checked, and when the file it names is missing the gate fails and prints which file. The step passes `--base` with the pull request's base commit, so `rules.path` and `rules.template` come from the base branch, not from the change: if the base names a registry or has `.throcken/control/rules.json`, that file is checked whatever the change does to the config, and a change that moves or removes the setting is judged by the base's (the output says `Judged by the base`). A change to `rules.path`, `rules.template` or `rules.extra` also fails the step with a `G01` finding, because once merged the new value would become the base and weaken the next change. It passes only when the first approver listed in `gate.approvers` signed the head commit, the same approval a Tier 3 path needs, and then the new files are checked as well. The step passes `--head` for that. `.throcken/control/config.yaml` is already a Tier 3 path, so the tier check stops the same change without the signature; the rules step makes the registry itself fail with it. A change that adds the first registry to a project whose base has none is checked by its own settings. A `throcken` build without `--base` uses the checkout's settings, one without `--if-configured` falls back to checking `.throcken/control/rules.json` when it exists, and one with no `rules` command skips the check entirely. `throcken dispatch` reads the launch template that `rules.template` names, from the base revision, and stops when a template named there is missing. The claim, lease and merge checks themselves do not change. The scaffolded gate has no new-repo step. Run `throcken newrepo check` yourself, or from your own workflow.

## The hook

The hook reads a coding agent's tool call before it runs. If the shell command breaks a rule, it answers with a deny that names the rule. Otherwise it prints nothing and the call goes ahead.

The parser reads a command the way a shell does. Quoted text, such as a commit message or a pull request body, is never read as a command. Command substitutions are read too, a leading `env` and `NAME=value` assignments are skipped, and `;`, `&`, `|` and newlines separate commands.

Two denies always run, with no registry at all: starting a worker with `orca orchestration worker-start` or `start-worker` directly, and `gh pr update-branch` (or `gh api` on an `update-branch` route), which makes an unsigned merge commit on a DCO branch. Every other deny comes from your registry. A rule becomes a deny when it is class a, its status is `enforced`, and its check has an `impl` of `hook:<name>`. `apply-wrong-role` and `wrong-account-merge` need a parameter on the check (`apply_assign` and `merge_wrapper`). Any other name is a pattern you write as data, as the `deny-force-push` check above does. The force-push command is allowed until that rule is in a registry, and now it is:

```sh
echo '{"tool_name":"Bash","tool_input":{"command":"git push --force origin main"}}' | throcken hook pretooluse
echo '{"tool_name":"Bash","tool_input":{"command":"git commit -m \"never git push --force\""}}' | throcken hook pretooluse
echo "exit $?"
```

The first call prints a deny that names `[no-force-push]`. The second, a quoted mention of the same words, prints nothing. A hook that cannot read its input or its rules denies the call instead of allowing it, and input above 1 MiB is denied.

### Register and audit it

```sh
throcken hook install
throcken hook audit
```

`hook install` prints the settings snippet and the file it goes in, `<repo>/.claude/settings.json` unless you pass `--settings <file>`. Pass `--write` to merge it. The merge keeps every other setting in the file.

Each block, and each run in `bypassPermissions` mode, appends one line to a local log: `bypass.jsonl` under `$XDG_STATE_HOME/throcken`, or `~/.local/state/throcken` when that variable is unset. Set `hook.log` in `config.yaml` to move it. A bypass mode is recorded for audit and never skips a deny rule. `hook audit` filters by `--action`, `--rule`, `--since`, `--until` and `--limit`, and prints JSON with `--json`. The log stays on your machine and telemetry never reads it.

## Launch lint

A launch brief is the text you hand a worker. The lint checks it against `.throcken/control/launch-template.json`. A brief starts with a header line, then the task, then the standing rules the template requires:

```sh
cat > brief.md <<'EOF'
Item 1. Repo acme/site. Worktree current. Host laptop. Kind build.

Add a contact page to the site. Check that the page tests pass.

Standing rules:
- Sign off every commit with git commit -s.
EOF
throcken launch lint --kind build --brief brief.md
echo "exit $?"
```

A clean brief prints nothing and exits 0. Drop the clause and the lint refuses it. Exit 1 means a finding, and 2 means the lint could not run, for example because the template or brief is missing:

```sh
printf 'Item 1. Repo acme/site. Worktree current. Host laptop. Kind build.\n\nAdd a contact page to the site. Check that the page tests pass.\n\nStanding rules:\n' > bad.md
throcken launch lint --kind build --brief bad.md || echo "exit $?"
```

The second command prints `clause-missing: sign-off (rule sign-off)`. The worktree is a selector (`new-child`, `new-top-level`, `current` or `active`) or an absolute path. The lint also reports a task that is too short, AI attribution wording, an em or en dash, an unknown host, a blocked repository, a missing item number and a named path that does not exist. A brief with no acceptance check gets a warning, and warnings do not fail the command. The format and every finding are in `internal/launch/SPEC.md`.

The lint skips blank lines and one tag line such as `NAME id=0123abcd` above the header, since some assemblers write one. Any other text above the header means the header is not found.

The lint reads the last `Standing rules:` marker, so a task cannot forge the clause section.

`throcken dispatch` runs the same lint before it claims a ticket. It reads the template that `rules.template` names, or else `.throcken/control/launch-template.json`, from the base revision. A repository with neither still dispatches ordinary Markdown briefs, but a template that `rules.template` names must exist or dispatch stops.

## New-repo checks

`throcken newrepo check [--release] [--json] [PATH]` runs a set of checks over a repository and exits 1 on a finding.

| Check | What a pass means |
| --- | --- |
| `gate` | A gate entry exists and sits in the needs chain of every deploy job. |
| `config-drift` | A repo with an auth dependency has a script that compares production and staging config. |
| `mobile-history` | A repo with a web UI or a native shell has a history test for it. |
| `keyboard-done` | An app with a text input shows a Done or action key and has a test that presses it. |

A check that does not apply reports `NA`. A platform the repo does not have is skipped, not failed. The checks are on by default. A `newrepo:` section in `config.yaml` maps a repo that does not follow the scaffold layout. Add one to the demo and run the checks:

```sh
cat >> .throcken/control/config.yaml <<'EOF'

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
EOF
throcken newrepo check || echo "exit $?"
```

The demo has no gate entry (a `scripts/gate/run.*` file or an npm `gate` script) for the check to find, so `gate` prints `FAIL` and the command exits 1. The other three print `NA` because the demo has no auth dependency, no web UI and no text input. With `enforce: false` the command prints findings as advice and exits 0.

Add a gate entry and run it again:

```sh
mkdir -p scripts/gate && printf '#!/bin/sh\nexit 0\n' > scripts/gate/run.sh
throcken newrepo check || echo "exit $?"
```

`gate` now prints `UNKNOWN`: it found the entry, and the demo has no deploy job for the gate to protect, so there is nothing to confirm. The command exits 0. Run it with `--release` and an `UNKNOWN` fails too.

### Desktop apps and source folders

A desktop app has no mobile history and no on-screen keyboard, so `mobile-history` and `keyboard-done` report `NA` for it. The checks decide it from the repo: a dependency on `electron`, `electron-builder`, `electron-vite`, `@tauri-apps/api` or `@tauri-apps/cli`, or a `src-tauri` directory, with no `ios/` or `android/` shell. Set `newrepo.desktop: true` to say it is one, or `false` to run the checks anyway.

Both checks read every folder by default, including `node_modules`, `build` and `out`, so a mockup page with a text input under `design/` is reported. A check that quietly skipped a real page would be worse than a false alarm, so no folder is left out unless you say so. Name the dependency and build folders you do not want read (for example `node_modules, build, out`). `newrepo.exclude` names folders, as paths from the repo root, that the two checks do not read as source, as a comma-separated string:

```text
newrepo:
  desktop: true
  exclude: design, docs
```

### `keyboard_done`

- `enabled` turns the check on or off. It is on by default.
- `platforms` lists `web`, `ios` or `android`. An empty list means every platform that has a text input. A platform you leave out is skipped.
- **A PASS is static.** It means the code gives the keyboard a Done or action key and a test of that key exists. It does not mean anyone ran the app and watched the key work.
- `--release` does not change this check. It tightens the checks that read release evidence.
- A file named like `.tsx`, with no name before the suffix, is a dotfile and is no longer read as a source. The same fix applies to `mobile-history`.

## Route

`throcken route --kind K [--exclude ID]... [--plans FILE] [--readings FILE] [--json]` answers one question: of the plans you pay for, which should take this job now, and why not the others. It prints the answer and starts nothing. It knows no provider: the readings come from a script of yours or from you, through `throcken usage` ([Readings](#readings) below).

It reads two files. Neither is looked for in your repository unless a flag names it, because they describe your subscriptions, not the project.

| File | Default | Holds |
| --- | --- | --- |
| Plans | `throcken/plans.json` in your user config directory: `~/.config` on Linux, or `XDG_CONFIG_HOME`; `~/Library/Application Support` on macOS; `%AppData%` on Windows | One entry for each plan: its model, the job kinds it takes, its order and the headroom to keep free. |
| Readings | `throcken/readings.jsonl` in your user state directory: `XDG_STATE_HOME` when set, else `~/.local/state` | One line for each look at a plan's meter: the percentage used and the reset time of each usage window. |

Write the two files in the demo directory. The plan and vendor names are made up:

```sh
cat > plans.json <<'EOF'
{
  "version": 1,
  "flexible_kinds": ["backlog"],
  "plans": [
    {"id": "alpha", "provider": "vendor-a", "model": "a-large", "review_model": "a-review",
     "kinds": ["*"], "prefers": ["build"], "order": 1, "headroom": 2},
    {"id": "beta", "provider": "vendor-b", "model": "b-large",
     "kinds": ["build", "review"], "order": 2, "headroom": 5},
    {"id": "gamma", "provider": "vendor-c", "model": "c-small",
     "kinds": ["backlog"], "order": 3, "headroom": 0}
  ]
}
EOF
now=$(date +%s)
printf '{"plan":"alpha","at":%s,"windows":{"weekly":{"used":40,"reset":%s}}}\n' \
  "$now" "$((now + 4 * 86400))" > readings.jsonl
```

In a plan, `kinds` lists the job kinds it takes (`*` is every kind, and `review` covers every `review-` kind), `order` breaks a tie between plans at the same pace, and `headroom` is the percentage points kept free in every window so a job does not spill into billed usage. A review kind runs on `review_model` when the plan has one. In a reading, `at` and `reset` are Unix seconds and `used` is the percentage of the window spent. A reading counts for 10 minutes. After that the plan is unknown until a newer one arrives. An unknown field in either file is refused.

Ask for a build:

```sh
throcken route --kind build --plans plans.json --readings readings.jsonl
```

```text
route alpha: a-large on vendor-a, 58.0 points left, pace unknown (burn rate unknown: needs fresh readings 30 minutes apart)
skip  beta: unknown: no reading
skip  gamma: kind: does not take build
```

The first line is the plan to start the job on. A `next` line follows for every other plan that could take it, in the order to try them. A `skip` line names every plan that cannot, with a state and a reason:

| State | Why the plan was skipped |
| --- | --- |
| `kind` | It does not take this job kind. |
| `excluded` | `--exclude` named the plan or the model it would run. |
| `unknown` | It has no reading from the last 10 minutes, or the reading cannot be used. |
| `blocked` | Its reading reports usage billed on top of the plan. |
| `exhausted` | A window has less than the headroom left. The line says when it resets. |
| `throttled` | It is burning ahead of pace and the kind is one of `flexible_kinds`. |

The pace is `unknown` here because one reading shows no burn rate. With readings at least 30 minutes apart it becomes `sprint`, `behind`, `on pace` or `ahead`, and the plans that are behind go first.

`--exclude` takes a plan id or a model id and may repeat. A review passes the model that wrote the change, so the same model does not review its own work:

```sh
throcken route --kind review --exclude a-review --plans plans.json --readings readings.jsonl || echo "exit $?"
```

```text
no route for review
skip  alpha: excluded: plan alpha runs a-review
skip  beta: unknown: no reading
skip  gamma: kind: does not take review
exit 1
```

The command exits 0 with a route and 1 with none. It exits 2 when the plan file is missing, when a file you named with `--readings` is missing, or when either file cannot be read. With no readings file at the default path every plan is `unknown`, the exit is 1 and the message shows the `throcken usage set` line that records one. `--json` prints the whole decision as one JSON object, with the burn rate, the target rate and the share of new work for each route.

### Readings

A reading reaches the file in one of two ways. `throcken usage read` runs a small command for each plan, called a reader, and stores the one line it prints. `throcken usage set` stores a number you type in.

**Most subscriptions have no supported usage reader, and Throcken ships none for any vendor.** A reader is a script of your own. It usually picks numbers out of text a vendor wrote for people, so it may break the day that text changes. When it breaks, `throcken usage read` reports the plan as failed and the plan stops being routed to. The [example reader](https://github.com/throcken-sh/throcken/tree/main/examples/readers) reads a fake usage command and shows the shape.

A plan names its reader in the plan file, as an argument list. Throcken runs it without a shell, with no stdin, with your environment as it is and nothing added, and stops it after 30 seconds (`--timeout`). The first argument is an absolute path, a path that starts with `~/`, or a command name on your `PATH`.

Write a made-up usage command and a reader for it, then give `beta` the reader and let `gamma`, which has no meter a script can read, keep a typed-in number for 12 hours:

```sh
cat > beta-usage <<'EOF'
#!/bin/sh
# Stands in for a vendor's usage command.
echo "Weekly limit: 25% used"
echo "Resets in: 60 hours"
EOF
cat > beta-reader <<'EOF'
#!/bin/sh
set -eu
text=$("$(dirname "$0")/beta-usage")
used=$(printf '%s\n' "$text" | sed -n 's/^Weekly limit: \([0-9.]*\)% used$/\1/p')
hours=$(printf '%s\n' "$text" | sed -n 's/^Resets in: \([0-9]*\) hours$/\1/p')
[ -n "$used" ] && [ -n "$hours" ] || exit 1
now=$(date +%s)
printf '{"plan":"beta","at":%s,"windows":{"weekly":{"used":%s,"reset":%s}}}\n' \
  "$now" "$used" "$((now + hours * 3600))"
EOF
chmod +x beta-usage beta-reader
cat > plans.json <<EOF
{
  "version": 1,
  "flexible_kinds": ["backlog"],
  "plans": [
    {"id": "alpha", "provider": "vendor-a", "model": "a-large", "review_model": "a-review",
     "kinds": ["*"], "prefers": ["build"], "order": 1, "headroom": 2,
     "reader": ["alpha-usage-reader-you-have-not-written"]},
    {"id": "beta", "provider": "vendor-b", "model": "b-large",
     "kinds": ["build", "review"], "order": 2, "headroom": 5,
     "reader": ["$PWD/beta-reader"]},
    {"id": "gamma", "provider": "vendor-c", "model": "c-small",
     "kinds": ["backlog"], "order": 3, "headroom": 0, "fresh_minutes": 720}
  ]
}
EOF
```

A plan file names commands to run. So `throcken usage read` takes reader commands only from the plan file in your user config directory or from one you name with `--plans`, and it refuses a file that sits inside a repository checkout, where someone else may have written it. The demo's file is in one:

```sh
throcken usage read --plans plans.json --readings readings.jsonl || echo "exit $?"
```

It prints `refusing to run reader commands from plans.json`, names the checkout and exits 2. No reader ran. You wrote this file, so say so:

```sh
throcken usage read --plans plans.json --readings readings.jsonl --allow-repo-file || echo "exit $?"
```

```text
fail  alpha: the reader command is not on PATH
read  beta: weekly 25% used
none  gamma: no reader; type a reading in with throcken usage set
exit 1
```

One reader failed, so the exit is 1, and the other still ran: its reading is in the file. A reader has to print exactly one reading line for its own plan. A reader that fails, runs out of time or prints anything else adds nothing. Throcken shows nothing a reader prints, not even a line it could not use, because a reader that fails may print a credential. It reports only how much the reader printed. Run the reader by hand to see what it said.

Type in the number for `gamma`:

```sh
throcken usage set gamma --window monthly --used 12 --reset +20d --plans plans.json --readings readings.jsonl
```

```text
set   gamma: monthly 12% used
```

`--reset` takes RFC 3339 (`2027-01-19T08:00:00Z`), Unix seconds, or a span from now such as `+36h` or `+20d`. For a plan with more than one window, give `--window`, `--used` and `--reset` once for each.

Both plans can now take work. `alpha` is excluded in each run to show them:

```sh
throcken route --kind review --exclude a-review --plans plans.json --readings readings.jsonl
throcken route --kind backlog --exclude alpha --plans plans.json --readings readings.jsonl
```

```text
route beta: b-large on vendor-b, 70.0 points left, pace unknown (burn rate unknown: needs fresh readings 30 minutes apart)
skip  alpha: excluded: plan alpha runs a-review
skip  gamma: kind: does not take review
route gamma: c-small on vendor-c, 88.0 points left, pace unknown (burn rate unknown: needs fresh readings 30 minutes apart)
skip  alpha: excluded: plan alpha runs a-large
skip  beta: kind: does not take backlog
```

`fresh_minutes` is how long a reading of a plan counts: 10 when you leave it out, up to 10080 (7 days). `gamma` keeps its typed-in number for 720 minutes. Once such a reading is over 10 minutes old the plan shows no pace. It is routed by what is left, never pushed to fill, and the line says how old the number is. Type a new number in when it changes much.

Both commands drop readings over 8 days old each time they run, and they write the file under a lock, so two runs at once do not lose a line. On Linux, macOS and the BSDs the system drops the lock when a run ends. On other systems, Windows among them, the lock is a `.lock` file that only the run that made it removes, so a run that dies in the instant it holds the lock leaves the file behind. Later runs then stop and name it, and you remove it by hand. A readings file with a line that is not a reading is reported with its line number and left as it is.

Throcken has no scheduler. To keep readings fresh, run `throcken usage read` every 5 minutes from the one your system has. With cron:

```text
*/5 * * * * /usr/local/bin/throcken usage read >> "$HOME/.local/state/throcken/usage-read.log" 2>&1
```

With launchd on macOS, save this as `~/Library/LaunchAgents/dev.throcken.usage-read.plist` and load it with `launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/dev.throcken.usage-read.plist`:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>dev.throcken.usage-read</string>
  <key>ProgramArguments</key>
  <array>
    <string>/usr/local/bin/throcken</string>
    <string>usage</string>
    <string>read</string>
  </array>
  <key>StartInterval</key><integer>300</integer>
  <key>StandardOutPath</key><string>/tmp/throcken-usage-read.log</string>
  <key>StandardErrorPath</key><string>/tmp/throcken-usage-read.log</string>
</dict>
</plist>
```

Both use the plan file in your user config directory, so neither needs a flag. Change the path to where `throcken` is installed (`command -v throcken`). A scheduler starts with a short `PATH`, so give a reader its full path in the plan file.

### Scoring each reset

`throcken pace report [--json] [--plans FILE] [--readings FILE]` shows how the pacing turned out, so you can judge it by results. For each plan it prints the open window: how much is used, the burn rate, the target rate, and where the present burn leads, either hours full before the target time or points left unused. Under that it prints one line for each reset that has finished.

| Result | When |
| --- | --- |
| `hit target` | The window filled at most an hour before the target time, which is 15 minutes before the reset, so inside the last 75 minutes, and a reading inside those 75 minutes still showed it not full. Or it never filled and 5 points or fewer were left. |
| `ran out early` | The window filled earlier than that. The line gives the hours it sat full, counted from the first reading that showed it full, so the real figure is at least that. |
| `left unused` | More than 5 points were left at the last reading. |
| `unmeasured` | Nobody saw how it ended, so it gets no score. Either the window never showed full and the last reading is over 2 hours before the reset. Or it first showed full inside the last 75 minutes and the reading before that is older, or missing, so it may have filled at any time in the gap. |
| `early reset` | The meter moved the reset more than an hour later before it came. Nothing is judged. |

The scorer follows the one we run on our own plans, except that ours counts a window first seen full inside the last 75 minutes as a hit whatever came before, and counts a reading taken after the reset as the last one; here the first is `unmeasured` when the readings are too sparse to tell, and the second is left out.

**A score needs a reading close to the reset.** Whether points were left can only be said from a reading in the last 2 hours of the window. A plan whose readings stop a day before its reset is `unmeasured`, however full or empty it was. Give `beta` one such past week and ask for the report:

```sh
printf '{"plan":"beta","at":%s,"windows":{"weekly":{"used":55,"reset":%s}}}\n' \
  "$((now - 3 * 86400))" "$((now - 2 * 86400))" >> readings.jsonl
throcken pace report --plans plans.json --readings readings.jsonl
```

```text
alpha: weekly window 40% used, resets 2026-12-28T05:06:15Z, pace unknown
  burn unknown, target 0.61 points an hour (burn rate unknown: needs fresh readings 30 minutes apart)
  no reset scored yet
beta: weekly window 25% used, resets 2026-12-26T17:06:15Z, pace unknown
  burn unknown, target 1.17 points an hour (burn rate unknown: needs fresh readings 30 minutes apart)
  2026-12-22T05:06:15Z weekly: unmeasured, the last reading was 1440 minutes before the reset, 55% used
gamma: monthly window 12% used, resets 2027-01-13T05:06:15Z, pace unknown
  burn unknown, target 0.18 points an hour (burn rate unknown: needs fresh readings 30 minutes apart)
  no reset scored yet
```

Your times differ. A plan with more than one window is scored on the one that resets last, which is also the one that is paced.

The scores are kept in `scores.json` next to the readings file, the last 12 for each plan, so they outlive the 8 days the readings are kept. `throcken usage read` and `throcken usage set` score a finished reset before they drop its readings, so a scheduled `usage read` is enough to keep the record: you do not have to run the report in time. A reset is scored once and the score is not revised. If the scoring fails, for example because `scores.json` cannot be read, those two commands store the new reading, drop nothing and print a warning, so no reading is lost before its reset was scored.
