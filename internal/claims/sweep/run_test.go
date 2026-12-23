// SPDX-License-Identifier: Apache-2.0

package sweep

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/throcken-sh/throcken/internal/claims"
	"github.com/throcken-sh/throcken/internal/claims/store"
)

// fake is Claims, Mirror and StateStore at once; calls records the order.
type fake struct {
	calls    []string
	snap     store.Snapshot
	listErr  error
	relErr   map[string]error
	mirErr   map[string]error
	log      []store.LogItem
	state    []byte
	stateOID string
	writeErr error
	onList   func()
	onRel    func()
}

func (f *fake) rec(s string) { f.calls = append(f.calls, s) }

func (f *fake) List(context.Context) (store.Snapshot, error) {
	f.rec("list")
	if f.onList != nil {
		f.onList()
	}
	return f.snap, f.listErr
}

func (f *fake) Release(_ context.Context, c store.Claim, _, reason string) error {
	f.rec("release:" + c.Key + ":" + reason)
	if f.onRel != nil {
		f.onRel()
	}
	return f.relErr[c.Key]
}

func (f *fake) ReadLog(context.Context, int) ([]store.LogItem, error) {
	f.rec("readlog")
	return f.log, nil
}

func (f *fake) Render(_ context.Context, c store.Claim) error {
	f.rec("render:" + c.Key)
	return f.mirErr[c.Key]
}

func (f *fake) RenderHive(_ context.Context, c claims.Claim) error {
	f.rec("renderhive:" + c.Key)
	return f.mirErr[c.Key]
}

func (f *fake) Clear(_ context.Context, key, reason string) error {
	f.rec("clear:" + key + ":" + reason)
	return f.mirErr["clear:"+key]
}

func (f *fake) Vanished(_ context.Context, key, oid string) error {
	f.rec("vanished:" + key + ":" + oid)
	return nil
}

func (f *fake) Read(context.Context) ([]byte, string, error) {
	f.rec("state.read")
	return f.state, f.stateOID, nil
}

func (f *fake) Write(_ context.Context, _ []byte, expect string) (string, error) {
	f.rec("state.write:" + expect)
	return oidFor("new"), f.writeErr
}

func (f *fake) deps(log *bytes.Buffer) Deps {
	return Deps{Claims: f, Mirror: f, State: f, Now: func() time.Time { return t0 }, Log: log,
		Hive: func(context.Context) ([]claims.Claim, error) {
			f.rec("hive")
			return []claims.Claim{{Key: "ticket-9", Holder: "h", Hive: true}}, nil
		}}
}

// scenario holds an expired claim, a live one and a state naming a gone key.
func scenario() (*fake, store.Claim, store.Claim) {
	exp := mk("EXP-1", t0.Add(-5*time.Hour), t0.Add(-3*time.Hour))
	live := mk("LIVE-1", t0.Add(-time.Hour), t0.Add(time.Hour))
	st := State{At: t0.Add(-time.Hour), OIDs: map[string]string{live.Key: live.OID, exp.Key: exp.OID, "bl-gone-1": oidFor("gone")}}
	data, _ := st.Render()
	return &fake{snap: store.Snapshot{Claims: []store.Claim{exp, live}}, state: data, stateOID: oidFor("old")}, exp, live
}

func TestRunOrder(t *testing.T) {
	f, exp, live := scenario()
	var log bytes.Buffer
	res, err := Run(context.Background(), f.deps(&log), false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"state.read", "list", "hive", "readlog", "release:" + exp.Key + ":expired", "clear:" + exp.Key + ":expired",
		"render:" + live.Key, "renderhive:ticket-9", "vanished:bl-gone-1:" + oidFor("gone"), "state.write:" + oidFor("old")}
	if !slices.Equal(f.calls, want) {
		t.Fatalf("calls:\n got %v\nwant %v", f.calls, want)
	}
	if res.Expired != 1 || res.Rendered != 2 || res.Vanished != 1 || !res.StateWritten || len(res.Warnings) != 0 {
		t.Fatalf("result %+v", res)
	}
}

func TestRunFailuresDoNotStopTheRun(t *testing.T) {
	f, exp, live := scenario()
	f.relErr = map[string]error{exp.Key: store.ErrLost}
	var log bytes.Buffer
	res, err := Run(context.Background(), f.deps(&log), false)
	if err != nil || len(res.Warnings) != 0 || res.Expired != 0 || !res.StateWritten {
		t.Fatalf("ErrLost: %+v %v", res, err)
	}
	if !strings.Contains(log.String(), "skipped, moved "+exp.Key) || slices.Contains(f.calls, "clear:"+exp.Key+":expired") {
		t.Fatalf("ErrLost: log %q calls %v", log.String(), f.calls)
	}

	f, exp, live = scenario()
	f.relErr = map[string]error{exp.Key: errors.New("boom")}
	f.mirErr = map[string]error{live.Key: errors.New("boom")}
	res, err = Run(context.Background(), f.deps(&log), false)
	if err != nil || len(res.Warnings) != 2 || !slices.Contains(f.calls, "renderhive:ticket-9") || !slices.Contains(f.calls, "vanished:bl-gone-1:"+oidFor("gone")) {
		t.Fatalf("errors: %+v %v %v", res, err, f.calls)
	}
	for _, w := range res.Warnings {
		if strings.Contains(w, "boom") {
			t.Fatalf("warning carries an error text: %q", w)
		}
	}
}

func TestRunListErrorWritesNothing(t *testing.T) {
	f, _, _ := scenario()
	f.listErr = errors.New("down")
	if _, err := Run(context.Background(), f.deps(&bytes.Buffer{}), false); err == nil {
		t.Fatal("no error")
	}
	if want := []string{"state.read", "list"}; !slices.Equal(f.calls, want) {
		t.Fatalf("calls %v", f.calls)
	}
}

func TestRunCancelledWritesNoState(t *testing.T) {
	f, _, _ := scenario()
	ctx, cancel := context.WithCancel(context.Background())
	f.onRel = cancel
	if _, err := Run(ctx, f.deps(&bytes.Buffer{}), false); !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "state.write") || strings.HasPrefix(c, "render") {
			t.Fatalf("wrote after cancel: %v", f.calls)
		}
	}
}

// R1: a Release that succeeded just as the context ended is still counted and
// printed (every deletion writes one line); the mirror is not touched.
func TestRunReleaseSucceedsAsContextEnds(t *testing.T) {
	f, exp, _ := scenario()
	ctx, cancel := context.WithCancel(context.Background())
	f.onRel = cancel
	var log bytes.Buffer
	res, err := Run(ctx, f.deps(&log), false)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
	if res.Expired != 1 || !strings.HasPrefix(log.String(), "expired "+exp.Key+" ") {
		t.Fatalf("expired %d, log %q", res.Expired, log.String())
	}
	if slices.Contains(f.calls, "clear:"+exp.Key+":expired") {
		t.Fatalf("cleared after cancel: %v", f.calls)
	}
}

func TestRunDryRunWritesNothing(t *testing.T) {
	f, exp, _ := scenario()
	var log bytes.Buffer
	res, err := Run(context.Background(), f.deps(&log), true)
	if err != nil || res.Expired != 1 || res.StateWritten {
		t.Fatalf("%+v %v", res, err)
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "release") || strings.HasPrefix(c, "clear") || strings.HasPrefix(c, "render") ||
			strings.HasPrefix(c, "vanished") || strings.HasPrefix(c, "state.write") {
			t.Fatalf("dry run called %s", c)
		}
	}
	if !strings.Contains(log.String(), "would expire "+exp.Key) {
		t.Fatalf("plan not printed: %q", log.String())
	}
}

func TestRunLostStateRaceIsNotRetried(t *testing.T) {
	f, _, _ := scenario()
	f.writeErr = ErrStateLost
	res, err := Run(context.Background(), f.deps(&bytes.Buffer{}), false)
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, "state.write") {
			n++
		}
	}
	if err != nil || n != 1 || res.StateWritten || len(res.Warnings) != 1 {
		t.Fatalf("%+v %v %d writes", res, err, n)
	}
}

func TestRunLogLines(t *testing.T) {
	f, exp, _ := scenario()
	var log bytes.Buffer
	if _, err := Run(context.Background(), f.deps(&log), false); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(log.String()), "\n")
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "expired "+exp.Key+" "+exp.OID[:12]+" held-for ") || strings.Contains(lines[0], exp.OID[:13]) {
		t.Fatalf("log %q", log.String())
	}
	for _, secret := range []string{"planted-holder", "secret/path"} {
		if strings.Contains(log.String(), secret) {
			t.Fatalf("log carries %q", secret)
		}
	}
}
