<!-- SPDX-License-Identifier: Apache-2.0 -->
# Route: which plan takes the next job

`internal/route` answers one question: of the plans you pay for, which should run this job now, and why not the others. `throcken route` is the command over it. It reads two files you hand it and returns a decision. It reads no clock, opens no network connection and knows no provider.

## The plan registry

One JSON file lists the plans. An unknown field or version is refused.

```json
{
  "version": 1,
  "flexible_kinds": ["backlog"],
  "plans": [
    {"id": "alpha", "provider": "vendor-a", "model": "a-large", "review_model": "a-review",
     "kinds": ["*"], "prefers": ["build"], "order": 1, "headroom": 2,
     "reader": ["/usr/local/bin/alpha-usage"], "fresh_minutes": 10}
  ]
}
```

| Field | Meaning |
| --- | --- |
| `id` | The name readings and decisions use. Lower case letters, digits, dot, dash, underscore. |
| `provider` | A label for the vendor. Nothing in the code depends on its value. |
| `model`, `review_model` | The model a job runs on. A review kind uses `review_model` when set. |
| `kinds` | The job kinds the plan takes. `*` is every kind. `review` also covers every `review-` kind. |
| `prefers` | Kinds that land on this plan first while it is filling. |
| `order` | Lower goes first between plans at the same pace. |
| `headroom` | Percentage points kept free in every window, so a job does not spill into billed usage. |
| `reader` | Optional. A command that prints one reading line for the plan: an argument list, run without a shell. This package only carries it. `internal/route/readings` runs it. |
| `fresh_minutes` | Optional. How long a reading of the plan counts, 0 to 10080. 0 or absent means 10. A plan whose number is typed in by hand sets it higher. |
| `flexible_kinds` | Kinds a plan ahead of pace may hold back. Every other kind only sorts such a plan last. |

## Readings

A reading is one line of JSON in a JSON Lines file. Each line is one look at one plan's meter.

```json
{"plan":"alpha","at":1799999940,"billed":false,"windows":{"session":{"used":12,"reset":1800003600},"weekly":{"used":38.2,"reset":1800345600}}}
```

`at` and `reset` are Unix seconds. `used` is the percentage of the window's included usage spent. `billed` is true when the meter shows usage charged on top of the plan. Window names are yours: the package treats every window the same.

This is the whole provider contract. Anything that can print a used percentage and a reset time can write the line: a vendor's usage command wrapped in a script, a scheduled job, or a person. `internal/route/readings` keeps the file: it runs a plan's `reader`, takes exactly one valid line from it, appends under a lock and drops lines over 8 days old. A blank line is skipped, and any other unreadable line fails the whole file with its line number.

## The decision

`Decide(registry, readings, request)` judges the plans in registry order. A plan is skipped, with a state and a reason, when:

| State | When |
| --- | --- |
| `kind` | It does not take the job kind. |
| `excluded` | The request names its id or the model it would run. A review names the author's model. |
| `unknown` | It has no reading, its newest reading is older than the plan's `fresh_minutes` (10 by default) or over 2 minutes in the future, the reading has no window, or a window has a used figure outside 0 to 100 or a reset that has passed. |
| `blocked` | Its newest reading says `billed`. |
| `exhausted` | A window has less than `headroom` left. `until` is the latest reset among the full windows. |
| `throttled` | It is ahead of pace and the kind is flexible, or another plan is filling. |

The plans left are sorted by pace state (sprint, behind, on pace or unknown, ahead), then `order`, then most points left, then registry position. A filling plan ranks half a step lower for a kind it does not prefer. A plan with under 3 points left never fills and sorts after every other plan. Each route carries its share of new work, from the pace weights.

`Decision.First` is the route a launch starts on: the first that is neither throttled nor nearly empty.

## Pace

The paced window is the one with the latest reset. The target is full use 15 minutes before that reset. The burn rate comes from the readings of that window in the last 6 hours: at least two, at least 30 minutes apart, the last one fresh.

| State | When | Effect |
| --- | --- | --- |
| sprint | The last 6 hours before the target time, 3 points or more left, and the present burn would not use them | Sorts first, weight 4, fills |
| behind | Burn under 0.8 times the target rate | Sorts before neutral plans, weight up to 4, fills |
| on pace | Between | Weight 1 |
| unknown | No burn rate | Weight 1. Never fills |
| ahead | Burn over 1.25 times the target rate | Sorts last, weight down to 0.25. Throttled when it would run out an hour or more before the target time |

A reading over 10 minutes old that still counts, because the plan's `fresh_minutes` is higher, shows no pace: the plan is `unknown`, is routed by what is left and never fills or throttles.

A missing or stale reading never adds work.

## What the tests show

- `testdata/control.json` holds 345 synthetic cases run through the controller this code was ported from, in a private setup. `TestControlMatchesReference` fails on any difference in state, weight, flags, numbers or the sentence.
- The ordering rules have hand-written tests. They are not compared with the private router, which also weighs hosts, cooldowns and stronger models that this package does not have.
- `TestAWeekOfWork` replays a week with four times more work than two plans can carry. Unpaced, both plans fill 126 hours before the target time. Paced, they fill 1.6 hours before it. That is a simulation with a meter that updates at once. It does not show the 15 minute target being met.

## Not here yet

Hosts, cooldowns after a failed run, a stronger model on the same plan, learned job cost, and scoring a finished week. A plan is one meter: two seats that share a meter are one plan.
