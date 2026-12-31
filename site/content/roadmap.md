<!-- SPDX-License-Identifier: Apache-2.0 -->
# Roadmap

The Throcken command line tool is open source. The router and the timeline run the work of all our repositories from one private setup. Throcken is not finished. This page lists what works today and what is planned. It has no dates.

"Works today" means we can point to it running on our own projects. It does not always mean you can install it, and each item says which.

## Works today

The parts below work on different scopes. Claims and the gate are per repository. The rules, router, pacing, queue and milestones span all our repositories.

### Claims and the merge gate (per repository; you can install this)

Start at the [quick start](/docs/quick-start/). [Working with your agent](/docs/working-with-your-agent/) shows daily use.

- **Claims.** A claim records who holds a task, which directories it may change and which branches may submit it. It lives in git, so every agent and person sees the same record.
- **The merge gate.** A required GitHub check reads every commit in a pull request and fails it if one leaves the claim. It runs on the pull requests of the Throcken repository, and ran on a second repository of ours until that project was paused.
- **Protected paths.** You choose who can approve changes to the paths that steer the project. A claim alone cannot authorize one.
- **A decisions log.** An append-only file of what the team decided, checked by the gate.
- **The next task.** `throcken next` picks the top unclaimed task from Backlog.md or GitHub issues. Our own worker queue uses it to take tickets for one project.
- **Reputation.** `throcken nectar` scores merged work that is still on `main` after 30 days, and takes the credit back if the work is reverted. It scores the Throcken repository's own history today.
- **One view across repositories.** `throcken hives status` lists the claims, open tasks and blocked tasks of every checkout in a registry file you keep. It only reads.
- **One worker per task.** `throcken dispatch` claims a task, runs Claude Code in its own worktree and checks the result against the claim. Claude Code is the only tool it runs.

### Rules that block a repeated mistake (you can install the commands)

A mistake that happens twice becomes an entry in a registry and, where a check can catch it, a check that blocks it. `throcken rules`, `throcken hook`, `throcken launch lint` and `throcken newrepo check` are in the CLI. The [walk-through](/docs/using-the-harness/) starts from an empty repository. We run the private version of the same registry and launch check on our own projects.

### Using every plan you pay for (across all our repositories, not installable)

- **One registry of subscriptions.** Each plan is one row: provider, model, job kinds, how much of each window to keep free and where it resets. Adding a provider is a new row.
- **The right model for each job.** The router reads each plan's live meter and picks one for a build, a review or a hard design. A review skips the model that wrote the change.
- **Included usage only.** A plan that is billing extra usage, has no fresh meter or is nearly full is skipped.
- **Pacing toward the reset.** Work goes to the plan that is behind its window. Every launch writes down which plan it chose, how that plan was pacing and which plans it skipped, with the reason. Each weekly reset is scored as hit target, ran out early or left unused. The first reset it scored ran out about three days early, so hitting the target is still in progress.

### A timeline that updates itself (across all our repositories, not installable)

- **Milestones without dates.** Each project has one finish line and an ordered list of outcomes.
- **Task state read from the work.** Every few minutes a program reads the backlog, pull requests, claims and running workers, and marks each task done, in review, in progress, blocked, ready or waiting on a person.
- **Status, blockers and next step refresh by themselves** from those same sources. A person writes the goals and finish lines.
- **The next job is known.** The top ready task that nothing else holds comes first. A pull queue takes it automatically in one of our repositories, and the others are launched by hand from the same ranked list.

## Planned

- **Claims and the gate in more of our own repositories.** Two of ours have the gate workflow today. The others use the launch check and the merge rules without per-task claims.
- **The router in the CLI.** The first part is built. It is on `main` and not in a release yet. `throcken route` picks a plan for a job from a plan file and usage readings, and says why it skipped the others. `throcken usage` records the readings, from a reader script you write or a number you type in. No reader for any vendor ships, and most subscriptions have no supported way to read usage. `throcken pace report` scores each finished reset as hit target, ran out early, left unused or unmeasured. Starting the job and failover still exist only in our private setup. The [walk-through](/docs/using-the-harness/#route) shows both commands.
- **Failover.** When a plan returns a limit, an auth error or a failed start, the run moves to the next eligible plan. It is written and tested, and it has not had to fire on a real outage yet. We will move it up this page after it has.
- **Hitting the target.** The goal is to use each plan almost fully in the last minutes before it resets. Scoring exists. The first reset it recorded ran out days early, so this is still in progress.
- **A timeline that re-ranks itself.** Today the order of milestones is set by a person. Planned: the order moves when work lands, stalls or is blocked, and a task that has stalled is flagged.
- **The work graph in the CLI.** What waits on what, and what waits on a person, is computed in our private setup only.
- **Priority voting.** Quorum rounds are built into the CLI. We have not run one on our own projects yet.
- **Picking up an interrupted task on another machine**, after rechecking the claim and the current head.
- **Contributors without push access can claim a task for themselves.** Today a maintainer writes the claim.
- **More tools in `throcken dispatch`**, beyond Claude Code.
