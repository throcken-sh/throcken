Guard (AWS) review at cfe68aa:

**Verdict: pass**

Findings (must-fix): none.

Checks:
1. Diff touches only `.waggle/control/roles/queen.md` and `.waggle/control/roles/scout.md`. Two commits on 63cb42b.
2. `scout.md:6` matches the "After" line in T-144.md section 7 (only the brief's wrapping backticks excluded). `queen.md:24-25` (Claims heading and paragraph) match T-138.md section 4 line for line (grep -Fx). The section sits between Dispatching workers and Handoff.
3. Commands exist on main: `waggle next --claim` (cmd/waggle/next.go:256), `scope --paths` (claims.go:1238), `renew --mine` (claims.go:1182), `claims --check` (claims.go:940), `release <key>` (claims.go:859); all dispatched in main.go:68-80.
4. Hive's own queen is unchanged: AGENTS.md exists here and has no Claims section (zero matches for "claims"), and the section is gated on "In a repo whose AGENTS.md has a Claims section". Harmless here.
5. Consumers: internal/scaffold reads its embedded `templates/roles/*`, not `.waggle/control/roles`, so nothing reads these two files in a way the edit breaks. `go build ./...` passes. `go test` for scaffold and dispatch pass. internal/runtime has 2 failures, TestEnvIgnoresHomeIgnoreAndAttributes and TestTripwireScratchExemption (`git` not in PATH in the test's subprocess). They are environmental in my sandbox and unrelated to markdown edits; not reproduced on main here, so worth one rerun in CI.
6. Commits: both end with Signed-off-by then Waggle-Ticket, no blank line between. No em or en dashes in added lines.

Nits:
- The brief says the PR title lists T-138 and T-144; confirm the title does.
- The queen template's `## Claims` heading has no blank line issues, but `renew --mine` every 30 minutes assumes the default 2h TTL; fine as written.

Not approved by me; the Head Keeper's approval is still required.
