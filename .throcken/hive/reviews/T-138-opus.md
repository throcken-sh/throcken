<!-- waggle-review v1 verdict=must-fix head=2817a168a636975ad8df286371a846f34bc1feca -->

Risk-Tier: 3 (the ticket is Tier 3 because of the `queen.md` edit, which is in the `t-144c` control PR and not in this diff; this diff touches only `examples/dogfood/`)

**Intent Summary:** This change adds `examples/dogfood/`: a Go command (`measure.go`, 890 lines), its README (94 lines), tests and fixtures. The command scores the eight lines of the T-124 section 9 bar from an export folder for the 14-day trial with two queens on Expo. It imports only `internal/claims` and `internal/claims/source`. It reads only the `--data` folder, refuses names containing `..`, symlinks and unusual file types, skips and counts files over 64 KiB, and writes nothing except stdout and an optional report file. There is no network or `os/exec` import. Blast radius: one new `package main` that `go build ./...` and `go test -race ./...` now compile and run. No `.waggle/` path or other package is touched, and the change stays inside the lease. Non-test lines are 984, under the 1050 target, so no split is needed. Checks I ran at head `2817a16`: `go test -race ./... -count=1` passes in every package (dogfood 2.3s), and `go vet ./...` and `gofmt -l .` are clean. SPDX headers match the `examples/**` Apache-2.0 rule, and there is no em or en dash anywhere in `examples/dogfood/`. I could not run the hive scan because the allowed commands don't include it.

**Blocking Issues (Must-Fix Only):**

1. **Line 4 counts any timeline event as the mirror showing a change.** The brief says line 4 measures the time "to the first `claimed` label or sticky comment event on its issue". The code (`loadIssues`, `measure.go:250-265`) instead keeps `created_at` and `updated_at` from every timeline event and never reads `event`, the label name or the comment marker. `line4` (`measure.go:605-642`) then takes the first event of any kind after the claim, and after each scope or release.
   - Effect: a cross-reference from the queen's own PR, an unrelated label, a third party's comment, or `subscribed` or `mentioned` events can each satisfy both the lag median and the 16-minute drift check. Line 4 can therefore pass while the mirror is late or broken. That fails open, against the brief's rule that bad or missing data fails a line and never passes it.
   - The fixtures don't catch this because every event in them is a mirror event.
   - Fix: count only `labeled`/`unlabeled` events whose label name is `claimed`, plus `commented` events for the sticky comment (first-line marker and/or the writer's login, as `internal/claims/mirror` defines it). Extend the README `--jq` so it keeps `label.name` and the comment author and marker. Add a test where an unrelated event inside the window must not count.

2. **Line 3 skips an expiry if the task is finished at export time, not at the expiry's time.** The brief counts `expired` entries "whose task was not at its last status and had no merged PR at the entry's time". `done()` (`measure.go:550-578`) times the merged-PR check correctly (`!p.merge.After(t)`). But it first returns true if the issue is closed now (`d.issues[...]`) or the Backlog.md task is `Done` at the head now, whenever that happened.
   - Effect: a claim that expired on day 3 while work was open, on a task finished on day 10, is never counted. Line 3 ends up counting only abandoned tasks and can pass when it should fail.
   - Fix: decide "done" from the time-checked merged PR, and for GitHub issues from `closed_at <= e.At` (export `closed_at` in `issues.json`). Use the head task status only as a last resort, or not at all, since the export holds no status history. Add a B3 case: an expiry on day 3 for a task merged on day 5 must be counted.

**Non-blocking notes for the queen:**
- `waggle next --claim` (the queen's main habit) reports refusals as `waggle next: tried <key>: already_claimed`, or as JSON `tried[{key, code}]`, with no holder (`cmd/waggle/next.go:141,390`). Line 2 counts every result line containing `already_claimed` and needs `held by <login>` in it, so any contended `next --claim` during the run will fail line 2. This matches the brief's wording, but it is a product gap (holder missing from `next`'s tried list) that will likely surface as a line 2 fail. Raise it before day 0.
- Line 8 checks claim task ids against `tasks/` at the default-branch head only. The brief's input table also lists "at each claim's base", so a task archived or moved during the window would show up as an exception. This fails closed, so it is acceptable, but the README should say so.
- The sticky comment's `updated_at` keeps only its latest edit, so line 4 drift for an earlier scope change may come out against a later release. This fails closed.

Verdict: must-fix
<!-- waggle-review v1 verdict=pass head=64c2dbfba1de7f1a4c188b65c2aded6564a33bb8 -->

Risk-Tier: 3

**Intent Summary:** Branch `t-138` (head `64c2dbf`, three commits: the build plus two fix rounds) adds `examples/dogfood/`. It is a read-only Go command, `measure.go`, that scores the eight lines of the T-124 section 9 bar from an export folder. Alongside it are a README with the read-only export commands, two small build-tagged helpers that read a file's hard-link count, tests in `measure_test.go` and `round2_test.go`, and fixtures in `testdata/pass/`. The script parses claim records and log entries through `internal/claims`, and Backlog.md front matter through `internal/claims/source`. It reads only files inside `--data`, refusing `..` names, symlinks and odd file kinds and enforcing size caps. It writes only stdout and a `--report` file, which must sit outside the data folder and not be a symlink or a hard link. Any missing, oversized, cut-short or unparsed input fails the lines that need it. The blast radius is small. The diff stays inside the lease (`examples/dogfood/` only) and touches nothing under `.waggle/`, `internal/` or `cmd/`. The only effect on the rest of the repo is that `go build ./...` and `go test -race ./...` now compile and run this package. The `queen.md` edit that makes the ticket Tier 3 is not in this branch (it goes in the `t-144c` control PR).

**Evidence**
- `go build ./...`, `go vet ./...` and `gofmt -l .` all came back clean.
- `go test -race ./... -count=1` passed for every package, including `examples/dogfood` (5.2s).
- The diff `c01f6d9..64c2dbf` touches 19 files, all under `examples/dogfood/`.
- No em or en dash in `examples/dogfood/` (grep, and `TestNoDashes`).
- No `net`, `net/http` or `os/exec` import or call in the package. `TestReadOnly` checks this with an import scan of `measure.go`, hashes the read-only tree before and after a run, confirms a symlink and a `../x` name are refused, and confirms the shell-command marker file is never created.
- Every new `.go` and `.md` file has an SPDX `Apache-2.0` header. Testdata and `*.json` files are exempt under `internal/license/rules.go:53-54`.
- All acceptance cases B1 to B8 have tests, plus exit codes, missing inputs, caps, read-only and report-path checks.
- Commit fields use the noreply address, the `T-138:` prefix and a `Waggle-Ticket` trailer.

**Blocking Issues (Must-Fix Only)**
None.

**Non-blocking notes for the queen and Keeper**
1. **The budget stop is crossed.** At head the new non-test lines are 1426: `measure.go` 1223, README 175, nlink helpers 28. The stop is 1400. The first build was 984 lines, under the 1050 target, so no split was owed. The fix rounds count toward the stop, and under D-185 and D-210 crossing it goes to the Head Keeper as a card. That is a process step, not a code defect.
2. **Two of the Keeper's questions are built on assumed answers.** Q-T138-1 and Q-T138-5 are still unruled, and the script builds in answer (a) for both: line 7 counts from the queens' own logs, and `race.json` counts as the staged race for line 2. Either answer is a small change if the Head Keeper rules otherwise.
3. **Line 4 can fail by mistake when the label never changes.** On a takeover, the `claimed` label stays on the issue, so there is no new label event. Lag and release drift are then timed to some later event, and the line can fail even though the mirror worked. The script also ignores sticky-comment events for lag, which the brief allows. This errs toward failing, so a false pass is not possible here.
4. **Some brief details are implemented more strictly, and the README says so.** Line 3 ignores the task's status at head, and `tasks/` is read at head only rather than also at each claim's base. Both can only add failures.
5. **Line 1 may be slow on a large pull-request history.** It recomputes `namedKeys` for every pair of PRs, which is roughly quadratic in the number of PRs. That is fine at fixture scale but could be slow on Expo's full `state=all` history; worth a timing check on the first real export.
6. **The report path has a small race.** It is checked and then written as two separate steps, so a symlink planted in between would be followed. The folder is trusted, so the risk is low. Also, the import scan covers `measure.go` only. Today the other non-test file importing anything beyond `os` is `nlink_unix.go`, which imports `syscall`.

Verdict: pass
<!-- waggle-review v1 verdict=pass head=b36268df5b6f74a108675469c7299b1c12478989 -->

Risk-Tier: 3

**Intent Summary:** The branch adds the T-138 dogfood measuring script and its export guide. It adds `examples/dogfood/measure.go` (a Go `main` package with a small hard-link helper for unix and other platforms), its tests and fixtures, and `README.md` with the read-only export commands. The script reads an export folder and scores the eight lines of the T-124 section 9 bar. It exits 0 when all pass, 1 when any fails, and 2 on a usage error. It reuses `internal/claims` for parsing, caps input sizes, refuses symlinks and `..` names, and writes only stdout and an optional report outside the data folder. This round's changes are small:
- **`0122eb3`:** the README's commit export now passes each message through `tojson` and runs the loop in a subshell.
- **`b36268d`:** a `Waggle-Task:` or `Closes #N` line in a pull request now counts only in the last paragraph of the body or of each commit message, read one message at a time. This replaces the earlier rule that skipped fenced or indented lines.

The blast radius is `examples/dogfood/` only. Nothing touches `.waggle/`, any `internal/` package, the CLI or Expo. The `queen.md` edit is split out to the `t-144c` control PR, as the brief requires.

Evidence (head `b36268d`):
- `go build ./...`, `go vet ./...` and `gofmt -l .` produce no output.
- `go test -race ./... -count=1`: every package is ok, including `examples/dogfood` (4.6s).
- `git diff --stat c01f6d9..b36268d`: all 19 changed files are under `examples/dogfood/`, which is inside the lease.
- No em or en dash under `examples/dogfood/`. The only mention of `net`, `os/exec` or `net/http` is the test's import scan (`measure_test.go:572`).
- All 6 source and doc files carry an SPDX header. The fixtures are JSON, JSONL and task Markdown.
- In this round, `msgs` still feeds the cut check through the joined `text`, so a cut export still fails lines 1, 5 and 8 closed. The new `TestTrailerLastParagraph` covers mid-body examples, tilde and nested fences, CRLF, trailing blank lines and a one-line body.

**Blocking Issues (Must-Fix Only):** None.

Non-blocking notes for the Builder, if there is a later round:
- Git never reads trailers from a message's first paragraph, which is its subject. `lastParagraph` does, so a commit whose whole message is `Waggle-Task: bl-x` names `bl-x`. This only makes lines 1, 5 and 8 stricter, and it makes line 3 more lenient in an unlikely case. The README phrase "read as git reads trailers" overstates the match slightly.
- A last paragraph that is itself a fenced example still counts as a trailer. Git would count it too, so this matches the stated rule.

Verdict: pass