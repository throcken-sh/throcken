<!-- SPDX-License-Identifier: MIT-0 -->
# T-138 report: the two-week claims trial on l19-ltd/Expo

Window: 2026-12-09T02:01:39Z to 2026-12-23T02:01:39Z (`day0-restart.json`). Read about 02:20Z to 02:40Z on 2026-12-23, read only: one `git ls-remote` and one fetch of `refs/waggle/*`, then `gh api` GETs for issues, window issue timelines and the pull request list. Nothing was written to Expo.

## Result of the script

The bar fails: `bar: fail`, exit 1. Only line 3 has a measured count. The other seven lines have no inputs and are **not measured**. They are not passes and not failures of behavior. The full output is in `measure-output.txt`.

| Line | What it scores | Status | Why |
| --- | --- | --- | --- |
| 1 | Double pickups after day 2 | not measured | no claim records |
| 2 | Refusals named, a race recorded | not measured | no chat export |
| 3 | Claims that expired while the task was open | **18, fail** (pass is 3 or fewer) | claim log and pull request list |
| 4 | Mirror lag and drift | not measured | no claim records |
| 5 | Release on merge | not measured | no claim records |
| 6 | Step time of claim, release, next, renew | not measured | no chat export |
| 7 | "Who has this" in chat, days 8 to 14 | not measured | no chat or mail export |
| 8 | Picks come from `backlog` or `github` | not measured | no claim records, no task files |

Inputs the script saw: 0 claim records, 31 claim log entries, 27 issues, 0 timelines, 317 pull requests, 0 chat lines, 0 mail lines, 0 task files.

## Why seven lines have no inputs

- **The claim ref mirror was never set up.** `git ls-remote` on Expo shows only `refs/waggle/claim-log` and `refs/waggle/sweep-state`, and no `refs/waggle/claims/*` ref. Released and expired claims delete their refs, so the claim records are gone. Lines 1, 4, 5 and 8 need them.
- **The chat and mail exports were not part of this first version.** Lines 2, 6 and 7 need them, and so does the count of refused claims. The input that would settle them: each coordinator's session transcript export and mail log, as JSON lines with `ts`, `type`, `id`, `tool`, `text`, one file per coordinator per day under 64 KiB, for 2026-12-09 to 2026-12-23. Refused claims leave no entry in the claim log.

## Counts that follow from the inputs

These come from `claim-log.jsonl` (committed here) unless another source is named.

- The log has 31 entries on 30 distinct keys: 28 Backlog.md tasks and 2 GitHub issues. One key (`bl-expo-38`) ends twice.
- Entries by reason: 18 `expired`, 12 `released`, 1 `merged`. The 18 expired keys are the ones the script lists for line 3.
- Two logins appear as holders: one in 1 entry, the other in 30.
- The 31 entries fall on 6 distinct dates (Dec 13, 14, 18, 20, 21, 22). The log starts at 2026-12-13T07:46Z, so it cannot show claims that ended before that.
- No `refs/waggle/claims/*` ref exists on Expo at the time of reading, so no claim was live.
- Pull requests in the window (source: the pull request list, not committed here): 155, by two logins.

## Estimates that the committed files cannot reproduce

Each of these was worked out by hand from the pull request list, the window issue timelines and Expo's `backlog/tasks` file names, none of which are committed here (they hold Expo pull request titles and bodies, and this repo is public). Treat them as estimates, not scored lines.

- **Line 3, with Expo task ids mapped by hand: 13 of the 18** expired entries had no merged pull request between the claim start and the expiry. The script counts 18 because it cannot map `bl-expo-N` keys to the task ids in pull request titles. The claim start is taken as the creation time of the window issue, so it is an approximation.
- **Same task, pull requests from both logins: 5 tasks.** In 2 of them (T-946, T-947) a pull request from the second login was opened after the window issue of the other login's claim was created. A third (T-955) is uncertain: the window issue for its claim does not exist, so the claim start is unknown.
- **Ended near the merge:** of 13 claims whose pull request merged while claimed, 8 have a log entry within 25 minutes of the merge, 5 do not (about 62 percent, against 100 percent needed for line 5). Line 5 itself is not measured.
- **Labels after expiry:** 14 of the 17 expired claims that have a window issue still carry the `claimed` label when read.

## Not concluded

This report does not say whether claims earned their place, why claims expired, or what to change. The data above cannot show causes: no transcripts, no claim records and no refusal count. The next score needs the mirror running and both exports kept.

## Files in this folder

- `claim-log.jsonl`: the 31 entries of `refs/waggle/claim-log`, oldest first.
- `measure-output.txt`: the script's output over the folder that could be built.
- `race.json`, `day0*.json`, `release-v019.json`: unchanged.
