// SPDX-License-Identifier: Apache-2.0

package newrepo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const historySpec = "await client.send('Input.dispatchTouchEvent', {type: 'touchEnd'}); 'touchCancel'; page.goBack(); page.goForward()"

const nextPkg = `{"dependencies":{"next":"16"}}`

func historyOnly(t *testing.T, root string, release bool, cfg Config) Result {
	t.Helper()
	cfg.Gate.Enabled = false
	cfg.Drift.Enabled = false
	cfg.Keyboard.Enabled = false
	out := Run(root, release, cfg)
	if len(out) != 1 || out[0].Check != "mobile-history" {
		t.Fatalf("results = %+v", out)
	}
	return out[0]
}

type tmap = map[string]any

func edge(want string) tmap {
	return tmap{
		"preview":   want,
		"reversed":  tmap{"route": "current", "draftRetained": true, "transitions": 0, "refreshes": 0},
		"committed": tmap{"route": want, "transitions": 1},
	}
}

func trace(platform, commit string) tmap {
	right := "previous"
	if platform == "ios" {
		right = "next"
	}
	return tmap{
		"platform": platform, "commit": commit,
		"left": edge("previous"), "right": edge(right),
		"forward": tmap{"accessibleName": "Forward", "route": "current", "transitions": 1},
	}
}

func writeJSON(t *testing.T, root, rel string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, rel, string(b))
}

func TestHistorySkipsWhenNoUIOrShell(t *testing.T) {
	const want = "no web UI and no ios/ or android/ shell"
	root := t.TempDir()
	write(t, root, "requirements.txt", "")
	wantDetail(t, historyOnly(t, root, false, DefaultConfig()), "NA", want)
	wantDetail(t, historyOnly(t, t.TempDir(), false, DefaultConfig()), "NA", want)
	bad := t.TempDir()
	write(t, bad, "package.json", "{not json")
	wantDetail(t, historyOnly(t, bad, false, DefaultConfig()), "NA", want)
	// A backend dependency list does not make a web app.
	api := t.TempDir()
	write(t, api, "package.json", `{"dependencies":{"express":"5"}}`)
	wantDetail(t, historyOnly(t, api, true, DefaultConfig()), "NA", want)
	// A history spec alone does not make one either.
	spec := t.TempDir()
	write(t, spec, "e2e/history.spec.ts", historySpec)
	wantDetail(t, historyOnly(t, spec, false, DefaultConfig()), "NA", want)
}

func TestHistoryDetectsEachPlatform(t *testing.T) {
	for _, dep := range []string{"next", "vite", "react", "react-dom", "vue", "svelte", "astro"} {
		for _, field := range []string{"dependencies", "devDependencies"} {
			root := t.TempDir()
			write(t, root, "package.json", `{"`+field+`":{"`+dep+`":"1"}}`)
			if got := historyOnly(t, root, false, DefaultConfig()); got.Status != "FAIL" {
				t.Fatalf("%s in %s: %+v", dep, field, got)
			}
		}
	}
	ios := t.TempDir()
	write(t, ios, "ios/App.swift", "")
	wantDetail(t, historyOnly(t, ios, false, DefaultConfig()), "FAIL", "ios/ shell has no native history driver (scripts/gate/native-history.sh)")
	proj := t.TempDir()
	if err := os.MkdirAll(filepath.Join(proj, "App.xcodeproj"), 0o755); err != nil {
		t.Fatal(err)
	}
	wantDetail(t, historyOnly(t, proj, false, DefaultConfig()), "FAIL", "ios/ shell has no native history driver (scripts/gate/native-history.sh)")
	android := t.TempDir()
	write(t, android, "android/build.gradle", "")
	wantDetail(t, historyOnly(t, android, false, DefaultConfig()), "FAIL", "android/ shell has no native history driver (scripts/gate/native-history.sh)")
	// A file named ios is not a shell.
	file := t.TempDir()
	write(t, file, "ios", "")
	wantDetail(t, historyOnly(t, file, false, DefaultConfig()), "NA", "no web UI and no ios/ or android/ shell")
}

func TestHistoryWebSpec(t *testing.T) {
	web := func(spec string) string {
		root := t.TempDir()
		write(t, root, "package.json", nextPkg)
		if spec != "-" {
			write(t, root, "e2e/history.spec.ts", spec)
		}
		return root
	}
	wantDetail(t, historyOnly(t, web("-"), false, DefaultConfig()), "FAIL",
		"web app has no history spec: reverse edge drags from both edges, then Back and Forward")
	wantDetail(t, historyOnly(t, web("goBack goForward touchEnd"), false, DefaultConfig()), "FAIL",
		"history spec e2e/history.spec.ts lacks a canceled touch")
	wantDetail(t, historyOnly(t, web(""), false, DefaultConfig()), "FAIL",
		"history spec e2e/history.spec.ts lacks a canceled touch, a completed touch, browser Back, browser Forward")
	wantDetail(t, historyOnly(t, web("touchCancel touchEnd"), false, DefaultConfig()), "FAIL",
		"history spec e2e/history.spec.ts lacks browser Back, browser Forward")
	wantDetail(t, historyOnly(t, web(historySpec), false, DefaultConfig()), "PASS", "web spec e2e/history.spec.ts")
}

func TestHistorySpecSearch(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", nextPkg)
	// Wrong suffix and a test name outside the pattern do not count, and neither
	// does a spec in a folder the config excludes.
	write(t, root, "e2e/history.spec.tsx", historySpec)
	write(t, root, "e2e/history.test.ts", historySpec)
	write(t, root, "node_modules/pkg/history.spec.ts", historySpec)
	write(t, root, "dist/history.spec.js", historySpec)
	cfg := DefaultConfig()
	cfg.Exclude = []string{"node_modules", "dist"}
	wantDetail(t, historyOnly(t, root, false, cfg), "FAIL",
		"web app has no history spec: reverse edge drags from both edges, then Back and Forward")
	// The first spec in path order is named, and every spec adds to the text.
	write(t, root, "tests/b/history.spec.mjs", "goBack goForward")
	write(t, root, "tests/a-b/history.spec.js", "touchCancel touchEnd")
	wantDetail(t, historyOnly(t, root, false, cfg), "PASS", "web spec tests/a-b/history.spec.js")
	write(t, root, "tests/a/history.spec.ts", "")
	wantDetail(t, historyOnly(t, root, false, cfg), "PASS", "web spec tests/a/history.spec.ts")
}

func TestHistoryConfiguredWebSpecs(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", `{"devDependencies":{"vite":"7"}}`)
	write(t, root, "tests/e2e/gestures.spec.ts", historySpec)
	wantDetail(t, historyOnly(t, root, false, DefaultConfig()), "FAIL",
		"web app has no history spec: reverse edge drags from both edges, then Back and Forward")
	cfg := DefaultConfig()
	cfg.History.WebSpecs = []string{"tests/e2e/gestures.spec.ts"}
	wantDetail(t, historyOnly(t, root, false, cfg), "PASS", "web spec tests/e2e/gestures.spec.ts")
	// A configured list replaces the name search, even when the search would pass.
	write(t, root, "e2e/history.spec.ts", historySpec)
	cfg.History.WebSpecs = []string{"tests/e2e/missing.spec.ts"}
	wantDetail(t, historyOnly(t, root, false, cfg), "FAIL",
		"web app has no history spec: reverse edge drags from both edges, then Back and Forward")
	// Missing entries are dropped and the first one that exists is named.
	cfg.History.WebSpecs = []string{"nope.ts", "./tests/e2e/gestures.spec.ts", "e2e/history.spec.ts"}
	wantDetail(t, historyOnly(t, root, false, cfg), "PASS", "web spec tests/e2e/gestures.spec.ts")
	// A directory exists but reads as empty.
	cfg.History.WebSpecs = []string{"tests"}
	wantDetail(t, historyOnly(t, root, false, cfg), "FAIL",
		"history spec tests lacks a canceled touch, a completed touch, browser Back, browser Forward")
}

func TestHistoryNativeDriver(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", nextPkg)
	write(t, root, "e2e/history.spec.ts", historySpec)
	if err := os.MkdirAll(filepath.Join(root, "ios"), 0o755); err != nil {
		t.Fatal(err)
	}
	wantDetail(t, historyOnly(t, root, false, DefaultConfig()), "FAIL", "ios/ shell has no native history driver (scripts/gate/native-history.sh)")
	write(t, root, "scripts/gate/native-history.sh", "#!/bin/bash\n")
	wantDetail(t, historyOnly(t, root, false, DefaultConfig()), "PASS", "web spec e2e/history.spec.ts, ios driver")
	// Both problems are reported, web first, then each platform.
	if err := os.MkdirAll(filepath.Join(root, "android"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, root, "e2e/history.spec.ts", "")
	cfg := DefaultConfig()
	cfg.History.Android.Driver = "./android/gate/history.sh"
	wantDetail(t, historyOnly(t, root, false, cfg), "FAIL",
		"history spec e2e/history.spec.ts lacks a canceled touch, a completed touch, browser Back, browser Forward; android/ shell has no native history driver (android/gate/history.sh)")
	// A platform block for a platform the repo lacks changes nothing.
	web := t.TempDir()
	write(t, web, "package.json", nextPkg)
	write(t, web, "e2e/history.spec.ts", historySpec)
	cfg = DefaultConfig()
	cfg.History.IOS.Driver = "ios/missing.sh"
	cfg.History.Android.Trace = "android/trace.json"
	wantDetail(t, historyOnly(t, web, true, cfg), "PASS", "web spec e2e/history.spec.ts")
	// A native-only repo has no web spec to name.
	native := t.TempDir()
	write(t, native, "ios/a", "")
	write(t, native, "android/a", "")
	write(t, native, "scripts/gate/native-history.sh", "")
	wantDetail(t, historyOnly(t, native, false, DefaultConfig()), "PASS", "ios driver, android driver")
}

func TestHistoryReleaseTrace(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", nextPkg)
	write(t, root, "e2e/history.spec.ts", historySpec)
	write(t, root, "ios/a", "")
	write(t, root, "scripts/gate/native-history.sh", "#!/bin/bash\n")
	head := initGit(t, root)
	wantDetail(t, historyOnly(t, root, false, DefaultConfig()), "PASS", "web spec e2e/history.spec.ts, ios driver")
	wantDetail(t, historyOnly(t, root, true, DefaultConfig()), "FAIL", "docs/gate/native-history-ios.json missing or not JSON")

	writeJSON(t, root, "docs/gate/native-history-ios.json", trace("ios", head))
	wantDetail(t, historyOnly(t, root, true, DefaultConfig()), "PASS", "web spec e2e/history.spec.ts, ios driver and observed trace")
	// A short head prefix is the same commit.
	writeJSON(t, root, "docs/gate/native-history-ios.json", trace("ios", head[:9]))
	wantDetail(t, historyOnly(t, root, true, DefaultConfig()), "PASS", "web spec e2e/history.spec.ts, ios driver and observed trace")
	writeJSON(t, root, "docs/gate/native-history-ios.json", trace("ios", strings.Repeat("0", 40)))
	wantDetail(t, historyOnly(t, root, true, DefaultConfig()), "FAIL", "ios: trace commit is not HEAD or evidence-only behind it")

	// Not JSON, or JSON that is not an object, never matches a commit.
	write(t, root, "docs/gate/native-history-ios.json", "{nope")
	wantDetail(t, historyOnly(t, root, true, DefaultConfig()), "FAIL", "docs/gate/native-history-ios.json missing or not JSON")
	write(t, root, "docs/gate/native-history-ios.json", "")
	wantDetail(t, historyOnly(t, root, true, DefaultConfig()), "FAIL", "docs/gate/native-history-ios.json missing or not JSON")
	// Anything after the value is rejected, as json.loads does, except whitespace.
	valid, err := json.Marshal(trace("ios", head))
	if err != nil {
		t.Fatal(err)
	}
	for _, tail := range []string{"]", "}", "]}", "garbage", " x", "{}", "[]", "1", ",", "\x00"} {
		write(t, root, "docs/gate/native-history-ios.json", string(valid)+tail)
		wantDetail(t, historyOnly(t, root, true, DefaultConfig()), "FAIL", "docs/gate/native-history-ios.json missing or not JSON")
	}
	write(t, root, "docs/gate/native-history-ios.json", `{} {}`)
	wantDetail(t, historyOnly(t, root, true, DefaultConfig()), "FAIL", "docs/gate/native-history-ios.json missing or not JSON")
	for _, tail := range []string{"", "\n", "  \n\t\r\n", " "} {
		write(t, root, "docs/gate/native-history-ios.json", "\n "+string(valid)+tail)
		wantDetail(t, historyOnly(t, root, true, DefaultConfig()), "PASS", "web spec e2e/history.spec.ts, ios driver and observed trace")
	}
	for _, body := range []string{`[]`, `"x"`, `null`, `{}`, `{"commit":null}`, `{"commit":["` + head + `"]}`, `{"commit":true}`} {
		write(t, root, "docs/gate/native-history-ios.json", body)
		wantDetail(t, historyOnly(t, root, true, DefaultConfig()), "FAIL", "ios: trace commit is not HEAD or evidence-only behind it")
	}

	// A trace for HEAD with a broken contract names the platform and the reason.
	bad := trace("ios", head)
	bad["platform"] = "android"
	writeJSON(t, root, "docs/gate/native-history-ios.json", bad)
	wantDetail(t, historyOnly(t, root, true, DefaultConfig()), "FAIL", "ios: wrong or missing platform")

	// Evidence-only commits after the traced commit still count; code changes do not.
	writeJSON(t, root, "docs/gate/native-history-ios.json", trace("ios", head))
	commitAll(t, root, "evidence")
	wantDetail(t, historyOnly(t, root, true, DefaultConfig()), "PASS", "web spec e2e/history.spec.ts, ios driver and observed trace")
	write(t, root, "e2e/history.spec.ts", historySpec+" ")
	commitAll(t, root, "code")
	wantDetail(t, historyOnly(t, root, true, DefaultConfig()), "FAIL", "ios: trace commit is not HEAD or evidence-only behind it")
}

func TestHistoryReleaseConfiguredTracePaths(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", nextPkg)
	write(t, root, "e2e/history.spec.ts", historySpec)
	write(t, root, "ios/gate/history.sh", "")
	write(t, root, "android/gate/history.sh", "")
	head := initGit(t, root)
	cfg := DefaultConfig()
	cfg.History.IOS = NativeHistory{Driver: "ios/gate/history.sh", Trace: "ios/gate/trace.json"}
	cfg.History.Android = NativeHistory{Driver: "android/gate/history.sh"}
	writeJSON(t, root, "ios/gate/trace.json", trace("ios", head))
	wantDetail(t, historyOnly(t, root, true, cfg), "FAIL", "docs/gate/native-history-android.json missing or not JSON")
	writeJSON(t, root, "docs/gate/native-history-android.json", trace("android", head))
	wantDetail(t, historyOnly(t, root, true, cfg), "PASS",
		"web spec e2e/history.spec.ts, ios driver and observed trace, android driver and observed trace")
	// The ios trace does not satisfy android, and a missing driver skips the trace read.
	writeJSON(t, root, "docs/gate/native-history-android.json", trace("ios", head))
	wantDetail(t, historyOnly(t, root, true, cfg), "FAIL", "android: wrong or missing platform")
	cfg.History.Android.Driver = "android/gate/none.sh"
	wantDetail(t, historyOnly(t, root, true, cfg), "FAIL", "android/ shell has no native history driver (android/gate/none.sh)")
}

func TestNativeHistoryError(t *testing.T) {
	if got := nativeHistoryError(roundTrip(t, trace("ios", "abc")), "ios"); got != "" {
		t.Fatalf("ios: %q", got)
	}
	if got := nativeHistoryError(roundTrip(t, trace("android", "abc")), "android"); got != "" {
		t.Fatalf("android: %q", got)
	}
	// Android's right edge goes back too, so the ios shape fails there.
	if got := nativeHistoryError(roundTrip(t, trace("ios", "abc")), "android"); got != "wrong or missing platform" {
		t.Fatalf("platform: %q", got)
	}
	wrongRight := trace("ios", "abc")
	wrongRight["right"] = edge("previous")
	wantErr(t, wrongRight, "ios", "right preview or destination is not next")
	android := trace("android", "abc")
	android["right"] = edge("next")
	wantErr(t, android, "android", "right preview or destination is not previous")

	cases := []struct {
		name   string
		mutate func(m tmap)
		want   string
	}{
		{"missing left", func(m tmap) { delete(m, "left") }, "left edge evidence missing"},
		{"left not object", func(m tmap) { m["left"] = "x" }, "left edge evidence missing"},
		{"missing right", func(m tmap) { delete(m, "right") }, "right edge evidence missing"},
		{"preview number", func(m tmap) { m["left"].(tmap)["preview"] = 3 }, "left edge evidence missing"},
		{"reversed text", func(m tmap) { m["left"].(tmap)["reversed"] = "x" }, "left edge evidence missing"},
		{"committed missing", func(m tmap) { delete(m["right"].(tmap), "committed") }, "right edge evidence missing"},
		{"preview object", func(m tmap) { m["left"].(tmap)["preview"] = tmap{} }, "left preview or destination is not previous"},
		{"destination", func(m tmap) { m["left"].(tmap)["committed"].(tmap)["route"] = "current" }, "left preview or destination is not previous"},
		{"reversed route", func(m tmap) { m["left"].(tmap)["reversed"].(tmap)["route"] = "previous" }, "left reversed drag did not keep the page, draft and zero transitions"},
		{"draft dropped", func(m tmap) { m["left"].(tmap)["reversed"].(tmap)["draftRetained"] = false }, "left reversed drag did not keep the page, draft and zero transitions"},
		{"draft missing", func(m tmap) { delete(m["left"].(tmap)["reversed"].(tmap), "draftRetained") }, "left reversed drag did not keep the page, draft and zero transitions"},
		{"draft truthy", func(m tmap) { m["left"].(tmap)["reversed"].(tmap)["draftRetained"] = 1 }, "left reversed drag did not keep the page, draft and zero transitions"},
		{"reversed transition", func(m tmap) { m["left"].(tmap)["reversed"].(tmap)["transitions"] = 1 }, "left reversed drag did not keep the page, draft and zero transitions"},
		{"transitions missing", func(m tmap) { delete(m["left"].(tmap)["reversed"].(tmap), "transitions") }, "left reversed drag did not keep the page, draft and zero transitions"},
		{"refresh", func(m tmap) { m["right"].(tmap)["reversed"].(tmap)["refreshes"] = 1 }, "right reversed drag did not keep the page, draft and zero transitions"},
		{"committed twice", func(m tmap) { m["left"].(tmap)["committed"].(tmap)["transitions"] = 2 }, "left committed drag did not move exactly once"},
		{"committed never", func(m tmap) { delete(m["right"].(tmap)["committed"].(tmap), "transitions") }, "right committed drag did not move exactly once"},
		{"forward missing", func(m tmap) { delete(m, "forward") }, "accessible Forward control evidence missing"},
		{"forward text", func(m tmap) { m["forward"] = "Forward" }, "accessible Forward control evidence missing"},
		{"forward blank", func(m tmap) { m["forward"].(tmap)["accessibleName"] = " \t" }, "accessible Forward control evidence missing"},
		{"forward unnamed", func(m tmap) { delete(m["forward"].(tmap), "accessibleName") }, "accessible Forward control evidence missing"},
		{"forward route", func(m tmap) { m["forward"].(tmap)["route"] = "next" }, "accessible Forward control evidence missing"},
		{"forward moves twice", func(m tmap) { m["forward"].(tmap)["transitions"] = 2 }, "accessible Forward control evidence missing"},
		{"left reported before right", func(m tmap) {
			m["right"].(tmap)["committed"].(tmap)["transitions"] = 2
			m["left"].(tmap)["committed"].(tmap)["transitions"] = 0
		}, "left committed drag did not move exactly once"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := trace("android", "abc")
			c.mutate(m)
			wantErr(t, m, "android", c.want)
		})
	}
}

// Python compares with ==, so the numbers 0.0 and 1.0 and the booleans pass
// where a count is wanted, and a null or other non-string name is nonblank.
func TestNativeHistoryErrorPythonEquality(t *testing.T) {
	ok := func(name string, mutate func(m tmap)) {
		t.Helper()
		m := trace("android", "abc")
		mutate(m)
		wantErr(t, m, "android", "")
		_ = name
	}
	ok("float zero", func(m tmap) { m["left"].(tmap)["reversed"].(tmap)["transitions"] = 0.0 })
	ok("false zero", func(m tmap) { m["left"].(tmap)["reversed"].(tmap)["refreshes"] = false })
	ok("float one", func(m tmap) { m["left"].(tmap)["committed"].(tmap)["transitions"] = 1.0 })
	ok("true one", func(m tmap) { m["forward"].(tmap)["transitions"] = true })
	ok("null name", func(m tmap) { m["forward"].(tmap)["accessibleName"] = nil })
	ok("number name", func(m tmap) { m["forward"].(tmap)["accessibleName"] = 5 })
	ok("empty list name", func(m tmap) { m["forward"].(tmap)["accessibleName"] = []any{} })
	ok("false name", func(m tmap) { m["forward"].(tmap)["accessibleName"] = false })
}

func roundTrip(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func wantErr(t *testing.T, m tmap, platform, want string) {
	t.Helper()
	if got := nativeHistoryError(roundTrip(t, m), platform); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestHistoryDisabledIsNotRun(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", nextPkg)
	cfg := DefaultConfig()
	cfg.Gate.Enabled = false
	cfg.Drift.Enabled = false
	cfg.Keyboard.Enabled = false
	cfg.History.Enabled = false
	if out := Run(root, false, cfg); len(out) != 0 {
		t.Fatalf("results = %+v", out)
	}
	cfg.History.Enabled = true
	out := Run(root, false, cfg)
	if len(out) != 1 || out[0].Check != "mobile-history" {
		t.Fatalf("results = %+v", out)
	}
}
