<!-- waggle-review v1 verdict=must-fix head=01deeda4da70bdc5818c74154166c7e762063912 -->

Risk-Tier: 3 (per the ticket, on the `queen.md` path; this diff itself is a read-only script and README under `examples/dogfood/` only)

## Intent Summary

The branch adds `examples/dogfood/measure.go`, its test, fixtures and a README: a Go program that scores the eight lines of the T-124 section 9 bar from an export folder. Fix round 1 (`01deeda`) made bad inputs fail closed, strips control characters from output, and tightened lines 3 to 8. The diff stays inside the lease, the script has no network, `os/exec` or write path beyond its report, and nothing else in the repo changes. The script cannot yet be trusted for the day-14 verdict: line 1 can pass wrongly, line 4 can pass or fail wrongly on real mirror data, lines 5 and 8 miss PRs named by trailer, and the README export commands produce files the script rejects.

## Evidence

- `go test -race ./... -count=1`, `go vet ./...` and `gofmt -l .` are all clean at `01deeda`; `git status` is clean.
- `git diff --stat c01f6d9..01deeda` shows 14 files, all under `examples/dogfood/`.
- Budget: the first build was 984 non-test lines (target 1050); the head is 1163 (stop 1400).
- I could not run `gh` or the hive scan in this cell; blocking issue 5 rests on `gh`'s documented behaviour, not a run.

## Blocking Issues (Must-Fix Only)

1. **Line 4 silently skips every Backlog.md claim.**
   - `line4` skips a hold with `h.issue == 0` (`measure.go:708`), and the issue number comes only from the record's `issue` field or a `gh-<n>` key (`measure.go:445`, `461`).
   - No production code ever sets `Record.Issue`, and the mirror says so: "Rec.Issue is never used" (`internal/claims/mirror/mirror.go:175-177`). A backlog claim is mirrored to its window issue, found by the `<!-- waggle:task key=K -->` marker.
   - The pass fixture hides this by hand-writing `"issue": 11` into `testdata/pass/claims/bl-demo-1/a1.json`.
   - On Expo, where the 88 task rows are Backlog.md files, line 4 would be judged on GitHub-issue claims alone. A broken backlog mirror would pass.
   - Fix: map backlog keys to window issues (the README export drops the issue body, so it needs the marker or an equivalent), and fail on a claim with no resolvable issue instead of skipping it. Add a fixture with a real-shaped backlog record.

2. **Line 4 reports false drift on scoped claims.**
   - A scope shows on the issue only as an edit of the sticky comment; the label is already there, so no label event follows (`mirror.go:233-247`).
   - The timeline keeps only the comment's latest `updated_at`, and later renewals and the release overwrite it (`mirror.go:278-283`, `297-309`).
   - In a day-14 export the first event at or after `scoped_at` is therefore usually the release, hours later, and `measure.go:726` counts it as over 16 minutes.
   - The queen habit is `scope` on every claim, so an honest run fails line 4. The fixture passes only because its events sit right after each change.
   - Fix: measure scope from data that survives (for example periodic timeline snapshots, documented in the README), or state and test what is checked instead.

3. **Line 1 passes a double pickup that starts on day 2 and never ends.**
   - `count` judges an overlap by its start day only (`measure.go:577-580`); the README states this as intended (line 83).
   - T-124 section 9 line 1 reads "after day 2: never two leads with live claims, or open PRs, on one task". Two queens who open PRs on one task on day 2 and keep them open to day 14 score `line 1: pass 0`.
   - B1's "same overlap on day 2: not counted" covers an overlap that sits on day 2, not one that runs past it.
   - Fix: clip the overlap to the start of day 3 and count what remains over 30 minutes; add that test case.

4. **PRs are matched by title and branch only, not by trailer.**
   - The brief's input table specifies `prs.json` "with commits and trailers", and `docs/claims.md:89` makes the `Waggle-Task: <key>` trailer or `Closes #<n>` the way a PR names its task.
   - `namedKeys` reads only title and head ref (`measure.go:369`, `497`), and the README export drops body and commits.
   - A merged PR named by trailer alone is left out of line 5's total, so a missed release can still show 100 percent. A queen PR that names an unclaimed task by trailer is invisible to line 8.
   - Fix: export and read the PR body and commit trailers, with tests for a trailer-only PR.

5. **The README export commands break past one page.**
   - `gh api --paginate ... --jq '[.[] | ...]'` applies the filter per page, so it writes one array per page, back to back.
   - `decode` uses a single `json.Unmarshal` (`measure.go:210`), which rejects that. It fails closed, but the documented path does not work on a repo with more than 30 issues or PRs, or on a timeline with more than 30 events, which Expo will have.
   - Fix: emit one array (for example `.[]` per page piped to `jq -s`, or `--slurp` without `--jq`).

## Non-blocking notes

- `race.json` with a wrong JSON type in one field (for example a numeric `loser_text`) still fills `winners` and `refusals` and counts as staged, because `line2` does not check `d.bad[inRace]`.
- A `call` line for a claim tool with an empty `id` is dropped silently in `line6` instead of failing as unpaired.
- Line 1 applies the 30-minute tolerance to open-PR overlaps too; the brief gives it only to double holds.

Verdict: must-fix
<!-- waggle-review v1 verdict=must-fix head=136a587a07870b025838fbaa0c38474880e227a6 -->

Risk-Tier: 1 (this diff only; the ticket is Tier 3 solely through the `queen.md` edit, which lives in the separate control PR `t-144c` and is not in this branch)

# T-138 guard review, head `136a587` (confirming round after fix round 3)

## Intent Summary

The branch adds `examples/dogfood/`: a read-only Go program (`measure.go`, 1247 lines, plus two small link-count files), its tests and fixtures, and a README with the export commands. The program scores the eight lines of the T-124 section 9 bar from an export folder. Fix round 3 made four changes: trailers inside fences or indented lines no longer name a task, PR rows with missing, null or 250 commits count as cut, only a queen's sticky-comment edits count, and the README export loop stops on a failed call. Blast radius is small: nothing outside `examples/dogfood/` changes, the package only compiles into `go build ./...`, and the program writes nothing but its report and stdout. The one defect is in the README, not the program: one export command cannot produce its file, so line 5 cannot pass and lines 1 and 8 fail with it.

## Evidence

- **Lease:** `git diff --stat c01f6d9 136a587` shows 19 files, all under `examples/dogfood/`. The working tree is clean.
- **Gate:** `go build ./...`, `go vet ./...` and `gofmt -l .` gave empty output. `go test -race ./... -count=1` passed in every package (`examples/dogfood` in 3.990s).
- **Not run:** the hive scan and the SPDX repo check as standalone commands; my allowed commands do not include them. `TestNoDashes` and the `internal/license` tests passed inside the test run.
- **Round 3 claims, checked against code and tests:**
  - Fenced and indented trailers: `unquoted` at `measure.go:658`, covered by `TestTrailerCode` (9 cases).
  - Missing, null and 250 commits: `measure.go:470`, covered by `TestCommitsFetched` (5 cases, 249 passes and 250 fails).
  - Queen-only edits: `measure.go:423`, covered by the "human edits" case in `TestB4ScopeEdits`.
- **Against the real verbs:**
  - `heldBy` matches the actual refusal text at `cmd/waggle/claims.go:293` (`%s is held by %s (lead %s) until %s`).
  - The label name and both markers match `internal/claims/mirror/render.go:16,37,40`.
  - `ParseRecord` rejects any source other than `backlog` or `github` (`internal/claims/record.go:177`), so the missing default in the line 8 switch cannot let another source pass.
- **Thresholds match the brief:** median lag under 30, drift 16 minutes, merge slack 25 minutes, step cost 10 or under, at most 3 expiries, week 2 from day 8.

## Blocking Issues (Must-Fix Only)

1. **The README commit-message export fails on every pull request that has commits (`README.md:115-116`).**
   - **What happens:** `gh api --jq` prints a string result raw, without JSON quotes. The filter `.[] | .commit.message[0:16384]` therefore emits bare commit text, and the next stage `jq -s ...` cannot parse it. With `pipefail` and `|| exit 1`, the loop stops at the first pull request.
   - **Consequence:** `prs.json` cannot be built from the README as written. The failure is closed (no false pass), but brief section 3 requires the README to give the commands that fill the folder. If the operator leaves commits out, round 3 now counts every row as cut, so lines 1, 5 and 8 fail.
   - **Confidence:** I could not run `gh` here. The repo itself relies on the raw-string behaviour: `.github/workflows/release.yml:65` reads `--jq '.object.type'` into a shell variable as a bare word. The other four export commands emit objects, which `gh` prints as JSON, so they are not affected.
   - **Fix:** emit JSON from the filter, for example `--jq '.[] | .commit.message[0:16384] | tojson'`. The builder should confirm with one real call against any repo before the next round.

## For the queen (not a builder fix)

- **The stop is crossed.** Added non-test lines are 1464 (`measure.go` 1247, `README.md` 189, `nlink_unix.go` 18, `nlink_other.go` 10) against a stop of 1400 in brief section 5. The branch was already at 1426 after fix round 2. The brief says crossing the stop goes to the Head Keeper; I cannot see whether that card exists.
- **`exit 1` in the README loop** closes the operator's shell if the block is pasted into an interactive session. Worth a subshell or a `break` when the line above is fixed; not blocking on its own.

Verdict: must-fix