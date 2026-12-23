<!-- SPDX-License-Identifier: MIT-0 -->
# T-138 report: the two-week claims trial on l19-ltd/Expo

Window: 2026-12-09T02:01:39Z to 2026-12-23T02:01:39Z (`day0-restart.json`). Read on 2026-12-23 about 02:20Z to 02:40Z, read only: `git ls-remote` and one fetch of `refs/waggle/*`, then `gh api` GETs for issues, window-issue timelines (24 calls) and the pull request list. Nothing was written to Expo.

## Verdict

The bar fails, and four of the eight lines cannot be scored from what exists. Claims were used (30 tasks), and they did not stop the same task being built twice, they did not release on merge more than half the time, and 13 claims lapsed while work was still open.

## What could not be measured, and why

- **The claim ref mirror was never set up.** `git ls-remote` on Expo shows only `refs/waggle/claim-log` and `refs/waggle/sweep-state`. There is no `refs/waggle/claims/*` ref at all, and no earlier copy was kept, because the hourly mirror in the dogfood README ("Fill it") was not running. Released and expired claims delete their refs, so the claim records (`claim.json`: lead name, scope, expiry time) are gone. Lines 1, 4 and 8 of the bar need those records, so they are **not measurable** here. They are not passes. The measure script says the same: `fail ... missing input claims`.
- **The two coordinators' chat and mail exports were not part of this version.** They settle lines 2, 6 and 7 and the question of how many claims were refused. The exact input needed: each queen's session transcript export (the laptop queen's and the AWS queen's), as JSON lines with `ts`, `type`, `id`, `tool`, `text`, one file per queen per day under 64 KiB, plus each queen's mail log in the same form, covering 2026-12-09 to 2026-12-23. From them the script counts `already_claimed` results, the step time of each `claim`, `release`, `next` and `renew` call, and "who has this" phrases in days 8 to 14. Refused claims leave no entry in the claim log, so no other source holds that count.
- **Pull request trailers were not fetched** (155 pull requests in the window, one call each, over the shared hourly limit budget for a first version). I matched pull requests to tasks by the Expo task id in the title or branch (`T-946`), mapped to claim keys through the `backlog/tasks` file names. 16 pull request bodies also name a `bl-expo-N` key (15 by `paulternate`, 1 by `paulternate19`), and none has a `Waggle-Task:` trailer line, so the script's trailer rule would not see them.
- **Claim start times are inferred.** The claim commit is gone, so I used the creation time of the window issue (the issue the claim writes, first line `<!-- waggle:task key=KEY -->`). Five claims have no window issue (`bl-expo-110`, `-111`, `-116`, `-118`, `-120`), so their start is not known.
- **Claim lifetime (TTL) is not known**, for the same reason.

## Numbers

| Question | Count | Source |
| --- | --- | --- |
| Tasks claimed | 30 distinct keys (28 Backlog.md tasks `bl-expo-N`, 2 GitHub issues `gh-555` and `gh-567`), 31 claims because `bl-expo-38` was claimed twice | `claim-log.jsonl` (31 entries, every claim that ended; no claim is live now) |
| First visible claim | 2026-12-13T05:26Z, four days after day 0. No claim shows for Dec 9 to 12 | window issues, claim log |
| Different workers claiming | 2 logins. `paulternate19` (AWS queen) held 1 claim, `bl-expo-38` on Dec 13. `paulternate` (laptop queen) held the other 30 | claim log, window issue authors |
| Different workers opening pull requests | 2 logins: `paulternate` 109 and `paulternate19` 46 of 155 in the window (all kinds, records pull requests included) | pull request list |
| How claims ended | 18 expired, 12 released, 1 merged | claim log |
| Claims refused because someone else held the task, on Expo | **Not measurable** (needs the chat exports). The only recorded refusals are the 49 on the throwaway repo `waggle-sh/claim-race-tmp` (Dec 8), which is not Expo | `race.json` |
| Refusals that were right, false alarms | **Not measurable**, same reason | none |
| Claims that expired while work went on | 13 of 18 expired entries (rule: no pull request naming the task merged between claim start and the expiry). The other 5 had merged first | claim log, pull request list, task id map from `backlog/tasks` file names |
| Of those 13 | 9 had a pull request still open or merged only after the expiry (`-38`, `-109`, `-112`, `-119`, `-121`, `-122`, `-123`, `-128`, `-129`); 2 had only pull requests closed unmerged (`-140`, `-141`); 2 had none that applies (`-106`, and `-41`, a task that needs a person to submit it). Five of the 13 (`-123`, `-128`, `-129`, `-140`, `-141`) expired together between 21:46Z and 21:47Z on Dec 22 | same |
| Same task built by both logins | 5 tasks: T-946, T-947, T-955, T-027, T-086 | pull request list |
| Of those, built in spite of a live claim | 3: T-946 (`bl-expo-102`) and T-947 (`-103`), where `paulternate19` opened a pull request about 28 and 26 minutes after `paulternate` claimed; T-955 (`-111`), where `paulternate19` opened a second pull request at 02:19Z after the claim (its first, 541 at 01:32Z, names `bl-expo-111` in its body, the key `paulternate` held; the claim time is inferred, see above). All three `paulternate19` pull requests were closed unmerged and the `paulternate` one merged. T-027: pull request 489 by `paulternate19` stayed open after its claim lapsed on Dec 13, and `paulternate` built it again on Dec 20 (537). T-086 was on Dec 12, before the first visible claim | pull request list, window issues |

### Numbers per bar line, as far as they can be read

1. Double pickups after day 2: **not measurable** (no claim records). The pull request overlaps above are a lower bound: 3 tasks.
2. Refusals named and a race recorded: the race is recorded (`race.json`, 1 winner, 49 refusals, holder named). Refusals on Expo are **open**: needs the chat exports.
3. Expired while open: **13**, pass needs 3 or fewer: **fail**. The script prints 18 because it cannot map `bl-expo-N` to the task ids in pull request titles (Expo's own `T-9xx`); I did that mapping by hand from the `backlog/tasks` file names, giving 13.
4. Mirror lag: **not measurable** (no claim time). On a claim, the `claimed` label lands 1 to 2 seconds after the window issue is made (all 24 issues). On release the label is removed. On expiry it often is not: 14 of the 17 expired claims that have a window issue still carry `claimed` today. Examples: issues 499 and 500 expired Dec 14, still labeled.
5. Release on merge: of 13 claims whose pull request merged while claimed, 8 were ended (released or merged entry) within 25 minutes of the merge and 5 were left to expire 3 to 6 hours later (`-102`, `-103`, `-107`, `-108`, `-111`). That is 62 percent, pass needs 100.
6. Step time: **open**, needs the chat exports.
7. "Who has this" in days 8 to 14: **open**, needs the chat and mail exports.
8. Picks: **not measurable** (no claim records, no `tasks/` copy). Coverage instead: 52 tasks had a build pull request in the window and 26 of them were ever claimed. From Dec 13 on, 25 of 32 tasks with a build pull request were claimed.

## Did claims earn their place on our own repos?

Not yet. They recorded who held what and they were used on 7 of the 11 days from Dec 13 with almost no friction visible in the data (1 to 2 second label writes, 12 clean releases, 8 releases within 25 minutes of a merge), but the three things that should have shown value did not. The same task was still built by both logins three times despite a live claim, so either the second queen did not run `claims --check` before starting or it ran it and went ahead. Claims lapsed mid-work 13 times, most about 6 hours after the claim, with no renewal visible, and each lapse also left a stale `claimed` label. And the evidence needed to say whether any refusal was useful was never collected. Both queens act for one person, so the trial could only test collisions between two agents, and those collisions did happen, mostly Dec 14 and Dec 21.

What should change first: set up the hourly mirror of `refs/waggle/*` and keep the two queens' transcript exports, so the next score can be read; make the expiry also remove the `claimed` label; and make `renew --mine` run on its own for claims whose pull request is still open, because 9 of the 13 lapses had a pull request open or still to merge. Then count refusals from the exports before deciding whether T-137, T-143 and T-134 are worth building.

## Files in this folder

- `claim-log.jsonl`: the 31 entries of `refs/waggle/claim-log`, oldest first, one per line, taken from the entry file of each commit in the chain (the chain starts 2026-12-13T07:46Z).
- `measure-output.txt`: the script's own output over the folder I could build (claim log, issues, pull requests, `race.json`). Seven of eight lines fail only for missing input, and the line 3 count is the script's upper bound.
- `race.json`, `day0*.json`, `release-v019.json`: unchanged.

The raw issue, timeline and pull request exports were not committed. They hold Expo pull request titles and bodies, and this repo is public.
