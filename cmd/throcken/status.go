// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/throcken-sh/throcken/internal/comb"
	"github.com/throcken-sh/throcken/internal/config"
	"github.com/throcken-sh/throcken/internal/layout"
	"github.com/throcken-sh/throcken/internal/scaffold"
	"github.com/throcken-sh/throcken/internal/usage"
)

// Injection points for tests, which never run in parallel in this package.
// socketExists is the whole daemon check for now: there is no socket protocol
// yet. When throckend lands, a ping over the socket replaces it.
var (
	statusClock  = time.Now
	socketExists = func(path string) bool { _, err := os.Lstat(path); return err == nil }
)

// header is the hive line and the daemon line of the report.
type header struct {
	Name   string            // repo root basename
	Pin    string            // throcken.pin as written in config.yaml
	Mode   string            // forge.comb_mode
	Remote string            // forge.remote; "" prints as (local)
	Daemon bool              // the throckend socket exists
	Pace   string            // the pace line; "" when config.yaml has no pace: section
	Other  []comb.OtherClaim // claim refs this build does not own (T-136)
}

// runStatus implements `throcken status`. Exit codes: 0 report printed (even
// with malformed claims), 1 refused (not a hive, legacy layout, config
// invalid), 2 usage, 3 git or I/O failure. It writes nothing anywhere.
func runStatus(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprintln(stderr, "Usage: throcken status [--repo <dir>]"); fs.PrintDefaults() }
	repo := fs.String("repo", "", "Repository directory (default: the current work tree root)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	exit := func(code int, format string, a ...any) int {
		fmt.Fprintf(stderr, "throcken status "+format+"\n", a...)
		return code
	}
	if fs.NArg() > 0 {
		return exit(2, "unexpected argument %q", fs.Arg(0))
	}

	root, err := repoRoot(*repo)
	if err != nil {
		if code, ok := noRepoExit(stderr, "status", err); ok {
			return code
		}
		return exit(3, "failed: %v", err)
	}
	d, fault := loadStatus(root, false)
	if fault != nil {
		return exit(fault.code, "%s", fault.msg)
	}
	if len(d.BadUsage) > 0 {
		fmt.Fprintf(stderr, "warning: %d unreadable ledger lines (first: line %d: %v)\n", len(d.BadUsage), d.BadUsage[0].Line, d.BadUsage[0].Err)
	}
	root, cfg, cfgPath, leases, malformed, recs := d.Root, d.Cfg, d.CfgPath, d.Leases, d.Malformed, d.Usage
	h := header{
		Name: filepath.Base(root), Pin: readPin(cfgPath),
		Mode: cfg.Forge.CombMode, Remote: cfg.Forge.Remote,
		Daemon: socketExists(filepath.Join(root, layout.Socket)),
	}
	var paceWarns []string
	h.Pace, paceWarns = paceStatus(root)
	for _, w := range paceWarns {
		fmt.Fprintln(stderr, w)
	}
	h.Other = d.Other
	block := usage.Render(usage.Summarize(recs), layout.Usage)
	stdout.Write(renderStatus(h, leases, malformed, d.Collisions, block, statusClock()))
	return 0
}

// statusData is everything `throcken status` reads from one hive.
type statusData struct {
	Root, CfgPath string
	Cfg           *config.Config
	Leases        []comb.Lease
	Malformed     *comb.MalformedClaimsError
	Usage         []usage.Record
	BadUsage      []usage.BadLine
	Collisions    []comb.CaseCollision
	Other         []comb.OtherClaim
}

// statusFault is a refusal or failure of loadStatus: the exit code and the
// message that follows "throcken status ".
type statusFault struct {
	code int
	msg  string
}

// loadStatus reads the claims and the usage ledger of the hive at root. With
// noFetch it never syncs claim refs from the remote, so it writes nothing to
// the repository at all; `throcken hives status` uses that. Plain status keeps
// the sync, as it always did.
func loadStatus(root string, noFetch bool) (*statusData, *statusFault) {
	fault := func(code int, format string, a ...any) (*statusData, *statusFault) {
		return nil, &statusFault{code, fmt.Sprintf(format, a...)}
	}
	cfgPath := filepath.Join(root, layout.Config)
	if _, err := os.Stat(cfgPath); err != nil {
		for _, legacy := range []string{layout.Root + "/config.yaml", layout.Root + "/roles"} {
			if _, err := os.Stat(filepath.Join(root, legacy)); err == nil {
				return fault(1, "refused: found %s: %v", legacy, scaffold.ErrLegacyLayout)
			}
		}
		return fault(1, "refused: not a Throcken repo: %s not found; run throcken init", layout.Config)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fault(1, "refused: %v", err)
	}
	opts, err := cfg.CombOptions(root)
	if err != nil {
		return fault(1, "refused: %v", err)
	}
	if noFetch {
		opts.Remote = ""
	}
	opts.Now = statusClock
	backend, err := comb.NewGitBackend(opts)
	if err != nil {
		return fault(1, "refused: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// One sync and one scan feed both the table and the collision warnings.
	leases, leasesErr, collisions, err := backend.ClaimsView(ctx)
	if err != nil {
		return fault(3, "failed: %v", err)
	}
	var malformed *comb.MalformedClaimsError
	if leasesErr != nil && !errors.As(leasesErr, &malformed) {
		return fault(3, "failed: %v", leasesErr)
	}
	// Display only: a failure here never fails status (T-136).
	other, _ := backend.OtherClaims(ctx)
	recs, bad, err := usage.Read(filepath.Join(root, layout.Usage))
	if err != nil {
		return fault(3, "failed: %v", err)
	}
	return &statusData{Root: root, CfgPath: cfgPath, Cfg: cfg, Leases: leases, Malformed: malformed, Usage: recs, BadUsage: bad, Collisions: collisions, Other: other}, nil
}

// repoRoot resolves the work tree root of dir ("" means the current
// directory) with git rev-parse --show-toplevel.
func repoRoot(dir string) (string, error) {
	dir = cmp.Or(dir, ".")
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if gitNotRepo(stderr.String()) {
			return "", &notRepoError{dir}
		}
		return "", fmt.Errorf("git rev-parse --show-toplevel in %s: %v: %s", dir, err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

// readPin returns the throcken.pin scalar of the config file at path, or
// scaffold.Unpinned when the key is absent or empty. The config package parses
// the throcken section for well-formedness only (T-004), so this is a minimal
// scan of the block throcken init writes: a top-level "throcken:" key, then an
// indented "pin:" child with an optional trailing comment and optional quotes.
// A read error also yields Unpinned; the caller has already loaded the file.
func readPin(path string) string {
	data, _ := os.ReadFile(path)
	inThrocken := false
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "" || strings.HasPrefix(trimmed, "#"):
		case !strings.HasPrefix(line, " "):
			inThrocken = trimmed == "throcken:"
		case inThrocken && strings.HasPrefix(trimmed, "pin:"):
			v, _, _ := strings.Cut(strings.TrimPrefix(trimmed, "pin:"), "#")
			return cmp.Or(strings.Trim(strings.TrimSpace(v), `"'`), scaffold.Unpinned)
		}
	}
	return scaffold.Unpinned
}

// renderStatus renders the report; it is pure so tests use golden output.
// Leases print sorted by ticket number (the backend already filters expired
// ones) with role names as the backend returns them. Each case collision
// prints as one warning line after the claims table.
func renderStatus(h header, leases []comb.Lease, malformed *comb.MalformedClaimsError, collisions []comb.CaseCollision, usageBlock []byte, now time.Time) []byte {
	var b bytes.Buffer
	pin := h.Pin
	if len(pin) == 40 && strings.Trim(pin, "0123456789abcdef") == "" {
		pin = pin[:7] + "..."
	}
	fmt.Fprintf(&b, "Repo: %s  pin %s  claim refs %s (%s)\n", h.Name, pin, h.Mode, cmp.Or(h.Remote, "local"))
	if h.Daemon {
		b.WriteString("daemon: running (socket present)\n")
	} else {
		fmt.Fprintf(&b, "daemon: stopped (no %s)\n", layout.Socket)
	}
	if h.Pace != "" {
		b.WriteString(h.Pace + "\n")
	}

	sorted := append([]comb.Lease(nil), leases...)
	sort.SliceStable(sorted, func(i, j int) bool { return ticketNum(sorted[i].TicketID) < ticketNum(sorted[j].TicketID) })
	fmt.Fprintf(&b, "\nClaims (%d active):\n", len(sorted))
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, l := range sorted {
		// Directories are stored without a trailing slash; print them as dirs.
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s/\texpires in %s\n", l.TicketID, l.Role, l.KeeperID, l.Gate,
			strings.Join(l.Directories, "/ "), expiresIn(l.ExpiresAt.Sub(now)))
	}
	tw.Flush()
	if len(h.Other) > 0 {
		renderOther(&b, h.Other, now)
	}
	if malformed != nil && len(malformed.Claims) > 0 {
		first := malformed.Claims[0]
		fmt.Fprintf(&b, "  malformed: %d (%s: %s); the first login in gate.approvers can clear it: throcken force-release --ref %s\n",
			len(malformed.Claims), first.Ref, first.Reason, first.Ref)
	}
	for _, c := range collisions {
		fmt.Fprintf(&b, "  %s\n", collisionWarning(c))
	}

	b.WriteByte('\n')
	b.Write(usageBlock)
	return b.Bytes()
}

// ticketNum is the number of a canonical T-<n> ticket id, 0 when unparsable.
func ticketNum(id string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(id, "T-"))
	return n
}

// expiresIn formats a duration as whole minutes rounded down: 1h42m, 12m, 0m.
func expiresIn(d time.Duration) string {
	mins := int(max(d, 0) / time.Minute)
	if mins >= 60 {
		return fmt.Sprintf("%dh%dm", mins/60, mins%60)
	}
	return fmt.Sprintf("%dm", mins)
}

// renderOther prints the second table, one row per claim ref this build does
// not own, in the order given (key byte order). Holder and lead come from a
// record anyone who can push wrote, so they are cleaned and capped.
func renderOther(b *bytes.Buffer, other []comb.OtherClaim, now time.Time) {
	fmt.Fprintf(b, "\nOther claims (%d):\n", len(other))
	tw := tabwriter.NewWriter(b, 0, 0, 2, ' ', 0)
	for _, o := range other {
		if !o.Readable {
			fmt.Fprintf(tw, "  %s\tunreadable\n", o.Key)
			continue
		}
		exp := "expired"
		if d := o.ExpiresAt.Sub(now); d > 0 {
			exp = "expires in " + expiresIn(d)
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", o.Key, otherCell(o.Holder), otherCell(o.Lead), exp)
	}
	tw.Flush()
}

// otherCell drops control characters from s and cuts it to 64 bytes.
func otherCell(s string) string {
	s = clean(s)
	if len(s) > 64 {
		s = strings.ToValidUTF8(s[:64], "")
	}
	return s
}
