// SPDX-License-Identifier: Apache-2.0

package newrepo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func keyboardOnly(t *testing.T, root string, cfg Config) Result {
	t.Helper()
	cfg.Gate.Enabled = false
	cfg.Drift.Enabled = false
	cfg.History.Enabled = false
	out := Run(root, false, cfg)
	if len(out) != 1 || out[0].Check != "keyboard-done" {
		t.Fatalf("results = %+v", out)
	}
	return out[0]
}

const (
	noAffordanceWeb = "web has text inputs (%s) but no keyboard Done or action key (enterkeyhint, submitLabel, keyboard toolbar, imeOptions)"
	noWebTest       = "no web test presses the keyboard action key"
)

type kbCase struct {
	Name   string
	Files  map[string]string
	Status string
	Detail string
}

// kbCases were run through harness/newrepo.py check_keyboard_done (l19-hq
// PR 295) on the same files. Each status and detail is the Python result.
var kbCases = []kbCase{
	{"empty repo", map[string]string{}, "NA", "no text input found"},
	{"input without affordance or test", map[string]string{"src/a.tsx": `<input name="a" />`}, "FAIL",
		"web has text inputs (src/a.tsx) but no keyboard Done or action key (enterkeyhint, submitLabel, keyboard toolbar, imeOptions); no web test presses the keyboard action key"},
	{"web pass", map[string]string{
		"src/a.tsx":         `<input enterkeyhint="done" />`,
		"e2e/login.spec.ts": `await page.keyboard.press('Enter')`,
	}, "PASS", "web affordance, web test"},
	{"web affordance only", map[string]string{"src/a.tsx": `<input enterKeyHint="send" />`}, "FAIL", "no web test presses the keyboard action key"},
	{"web test only", map[string]string{"src/a.tsx": `<textarea></textarea>`, "tests/e.ts": `x.press("Enter")`}, "FAIL",
		"web has text inputs (src/a.tsx) but no keyboard Done or action key (enterkeyhint, submitLabel, keyboard toolbar, imeOptions)"},
	{"non text inputs", map[string]string{"src/a.tsx": `<input type="checkbox"/><input type='radio'><input type="button"><input type="submit"><input type="hidden"><input type="range"><input type="file">`}, "NA", "no text input found"},
	{"type far from tag start", map[string]string{"src/a.tsx": "<input\n  name=\"a\"\n  type=\"checkbox\">"}, "NA", "no text input found"},
	{"type after the tag closes", map[string]string{"src/a.tsx": `<input name="a"> type="checkbox"`}, "FAIL",
		"web has text inputs (src/a.tsx) but no keyboard Done or action key (enterkeyhint, submitLabel, keyboard toolbar, imeOptions); no web test presses the keyboard action key"},
	{"type text is a text input", map[string]string{"src/a.tsx": `<input type="text">`}, "FAIL",
		"web has text inputs (src/a.tsx) but no keyboard Done or action key (enterkeyhint, submitLabel, keyboard toolbar, imeOptions); no web test presses the keyboard action key"},
	{"checkbox then text input", map[string]string{"src/a.tsx": `<input type="checkbox"><input type="text">`}, "FAIL",
		"web has text inputs (src/a.tsx) but no keyboard Done or action key (enterkeyhint, submitLabel, keyboard toolbar, imeOptions); no web test presses the keyboard action key"},
	{"input word edge", map[string]string{"src/a.tsx": `<inputs><input_x><input2><inputé>`}, "NA", "no text input found"},
	{"input at end of file", map[string]string{"src/a.tsx": `<input`}, "FAIL",
		"web has text inputs (src/a.tsx) but no keyboard Done or action key (enterkeyhint, submitLabel, keyboard toolbar, imeOptions); no web test presses the keyboard action key"},
	{"input before a lookahead tag", map[string]string{"src/a.tsx": `<input<input type="radio">`}, "NA", "no text input found"},
	{"component names", map[string]string{"src/a.tsx": `<Input /><Textarea /><TextInput />`}, "FAIL",
		"web has text inputs (src/a.tsx) but no keyboard Done or action key (enterkeyhint, submitLabel, keyboard toolbar, imeOptions); no web test presses the keyboard action key"},
	{"component word edge", map[string]string{"src/a.tsx": `<Inputs /><TextInputs /><Textareas />`}, "NA", "no text input found"},
	{"unicode space in affordance", map[string]string{"src/a.tsx": "<input enterkeyhint = \"done\">", "t/a.test.ts": "x.press(　'Enter')"}, "PASS", "web affordance, web test"},
	{"vertical tab in affordance", map[string]string{"src/a.tsx": "<input enterkeyhint\v=\v\"go\">", "t/a.test.ts": "x.press('Enter')"}, "PASS", "web affordance, web test"},
	{"ascii only space class missed by RE2", map[string]string{"src/a.tsx": "<input enterkeyhint\x1c=\x1d\"go\">", "t/a.test.ts": "x.press('Enter')"}, "PASS", "web affordance, web test"},
	{"affordance across two files", map[string]string{"src/a.tsx": "<input name=a>\nenterkeyhint", "src/b.tsx": "=done", "t/a.spec.js": "keyboard.press('Enter')"}, "PASS", "web affordance, web test"},
	{"dotless i in the hint", map[string]string{"src/a.tsx": "<input enterkeyhınt=\"DONE\">", "t/a.spec.js": "x.press('Enter')"}, "PASS", "web affordance, web test"},
	{"dotted capital i in the hint", map[string]string{"src/a.tsx": "<input enterkeyhİnt=\"done\">", "t/a.spec.js": "x.press('Enter')"}, "PASS", "web affordance, web test"},
	{"kelvin sign in the hint", map[string]string{"src/a.tsx": "<input enterKeyhint=\"done\">", "t/a.spec.js": "x.press('Enter')"}, "PASS", "web affordance, web test"},
	{"long s in the hint", map[string]string{"src/a.tsx": "<input enterkeyhint=\"ſend\">", "t/a.spec.js": "x.press('Enter')"}, "PASS", "web affordance, web test"},
	{"long s in a test path", map[string]string{"src/a.tsx": `<input enterkeyhint="done">`, "e2e/teſt/a.ts": "x.press('Enter')"}, "PASS", "web affordance, web test"},
	{"returnKeyType braces", map[string]string{"src/a.tsx": `<TextInput returnKeyType={"done"} />`, "t/a.test.tsx": `x.submitWithEnter()`}, "PASS", "web affordance, web test"},
	{"returnKeyType needs a quote or brace", map[string]string{"src/a.tsx": `<TextInput returnKeyType=done />`, "t/a.test.tsx": `x.press('Enter')`}, "FAIL",
		"web has text inputs (src/a.tsx) but no keyboard Done or action key (enterkeyhint, submitLabel, keyboard toolbar, imeOptions)"},
	{"input accessory view", map[string]string{"src/a.tsx": `<TextInput inputaccessoryview />`, "t/a.test.tsx": `submitWithEnter`}, "PASS", "web affordance, web test"},
	{"submitWithEnter word edge", map[string]string{"src/a.tsx": `<input enterkeyhint="done">`, "t/a.test.ts": `xsubmitWithEnterx`}, "FAIL", noWebTest},
	{"submitWithEnter unicode word edge", map[string]string{"src/a.tsx": `<input enterkeyhint="done">`, "t/a.test.ts": "ésubmitWithEnter"}, "FAIL", noWebTest},
	{"test via import", map[string]string{
		"src/a.tsx":         `<input enterkeyhint="done">`,
		"e2e/login.spec.ts": `import { flow } from './lib/flows'`,
		"e2e/lib/flows.ts":  `await page.keyboard.press('Enter')`,
	}, "PASS", "web affordance, web test"},
	{"test via index import", map[string]string{
		"src/a.tsx":         `<input enterkeyhint="done">`,
		"e2e/login.spec.ts": `const f = await import("./lib")`,
		"e2e/lib/index.mjs": `page.press('Enter')`,
	}, "PASS", "web affordance, web test"},
	{"test via alias import", map[string]string{
		"src/a.tsx":           `<input enterkeyhint="done">`,
		"e2e/login.spec.ts":   `const f = require("@/helpers/keys")`,
		"src/helpers/keys.ts": `page.press('Enter')`,
	}, "PASS", "web affordance, web test"},
	{"test via root alias import", map[string]string{
		"src/a.tsx":         `<input enterkeyhint="done">`,
		"e2e/login.spec.ts": `import x from '~/helpers/keys.js'`,
		"helpers/keys.js":   `page.press('Enter')`,
	}, "PASS", "web affordance, web test"},
	{"import from a native family file does not count", map[string]string{
		"src/a.tsx":         `<input enterkeyhint="done">`,
		"e2e/login.spec.ts": `import x from './Login'`,
		"e2e/Login.kt":      `x.press('Enter')`,
	}, "FAIL", noWebTest},
	{"import escaping the repo", map[string]string{
		"src/a.tsx":         `<input enterkeyhint="done">`,
		"e2e/login.spec.ts": `import x from '../../keys'`,
		"keys.ts":           `page.press('Enter')`,
	}, "FAIL", noWebTest},
	{"import with an absolute alias tail", map[string]string{
		"src/a.tsx":         `<input enterkeyhint="done">`,
		"e2e/login.spec.ts": `import x from '@//keys'`,
		"keys.ts":           `page.press('Enter')`,
	}, "FAIL", noWebTest},
	{"bare import is not a helper", map[string]string{
		"src/a.tsx":         `<input enterkeyhint="done">`,
		"e2e/login.spec.ts": `import x from 'keys'`,
		"keys.ts":           `page.press('Enter')`,
	}, "FAIL", noWebTest},
	{"dotfile suffix is not a suffix", map[string]string{".tsx": `<input>`, ".swift": `TextField(`}, "NA", "no text input found"},
	{"skipped directories", map[string]string{
		"node_modules/a.tsx": `<input>`, ".git/a.tsx": `<input>`, "dist/a.tsx": `<input>`, "build/a.tsx": `<input>`,
		".next/a.tsx": `<input>`, "out/a.tsx": `<input>`, "Pods/a.swift": `TextField(`, ".dashboard/a.tsx": `<input>`,
	}, "NA", "no text input found"},
	{"first source in path order", map[string]string{"a.x/b.tsx": `<input>`, "a/z.tsx": `<input>`, "a/b/c.tsx": `<input>`}, "FAIL",
		"web has text inputs (a/b/c.tsx) but no keyboard Done or action key (enterkeyhint, submitLabel, keyboard toolbar, imeOptions); no web test presses the keyboard action key"},
	{"invalid utf8 in a source", map[string]string{"src/a.tsx": "\xff\xfe<input enterkeyhint=\"done\">\x80", "t/a.test.ts": "\xc3x.press('Enter')"}, "PASS", "web affordance, web test"},
	{"invalid utf8 before a word", map[string]string{"src/a.swift": "\xff" + "TextField(\"a\")"}, "FAIL",
		"ios has text inputs (src/a.swift) but no keyboard Done or action key (enterkeyhint, submitLabel, keyboard toolbar, imeOptions); no ios test presses the keyboard action key"},
	{"swift pass", map[string]string{
		"App/Login.swift":             `TextField("a", text: $a).submitLabel(.done)`,
		"AppUITests/LoginTests.swift": "app.keyboards.buttons[\"Done\"].tap()",
	}, "PASS", "ios affordance, ios test"},
	{"swift keyboard toolbar and typeText", map[string]string{
		"App/Login.swift":      "SecureField(\"p\", text: $p)\n.toolbar { ToolbarItemGroup(placement: .keyboard) { } }",
		"UITests/a.test.swift": `field.typeText("x\n")`,
	}, "PASS", "ios affordance, ios test"},
	{"swift test must be on one line", map[string]string{
		"App/Login.swift":      `TextEditor(text: $a).submitLabel(.send)`,
		"UITests/a.test.swift": "app.keyboards\n.buttons[\"Done\"]",
	}, "FAIL", "no ios test presses the keyboard action key"},
	{"swift test with a lone carriage return", map[string]string{
		"App/Login.swift":      `TextField("a", text: $a).submitLabel(.go)`,
		"UITests/a.test.swift": "app.keyboards\r.buttons[\"Done\"]",
	}, "FAIL", "no ios test presses the keyboard action key"},
	{"swift test across a carriage return and newline", map[string]string{
		"App/Login.swift":      `TextField("a", text: $a).submitLabel(.go)`,
		"UITests/a.test.swift": "app.keyboards\r\n.buttons[\"Done\"]",
	}, "FAIL", "no ios test presses the keyboard action key"},
	{"swift test, bracket spans lines", map[string]string{
		"App/Login.swift":      `TextField("a", text: $a).submitLabel(.go)`,
		"UITests/a.test.swift": "app.keyboards.buttons[\n\"Done\"]",
	}, "PASS", "ios affordance, ios test"},
	{"swift inputs in a Tests directory are not surfaces", map[string]string{"AppTests/a.swift": `TextField("a", text: $a)`}, "NA", "no text input found"},
	{"swift directory named tests is a surface", map[string]string{"tests/a.swift": `TextField ("a", text: $a)`}, "FAIL",
		"ios has text inputs (tests/a.swift) but no keyboard Done or action key (enterkeyhint, submitLabel, keyboard toolbar, imeOptions); no ios test presses the keyboard action key"},
	{"TextField word edge", map[string]string{"App/a.swift": `MyTextField(x) UITextFieldX 3TextField( _TextField(`}, "NA", "no text input found"},
	{"TextField unicode word edge", map[string]string{"App/a.swift": "éTextField(x) éUITextField"}, "NA", "no text input found"},
	{"TextField after punctuation", map[string]string{"App/a.swift": "x.TextField (x)"}, "FAIL",
		"ios has text inputs (App/a.swift) but no keyboard Done or action key (enterkeyhint, submitLabel, keyboard toolbar, imeOptions); no ios test presses the keyboard action key"},
	{"uikit names", map[string]string{"App/a.swift": `let f = UITextView()`, "App/b.swift": "f.returnKeyType = .done"}, "FAIL", "no ios test presses the keyboard action key"},
	{"swift returnKeyType affordance", map[string]string{"App/a.swift": `let f = UITextField()
f.returnKeyType	=
  .search`, "UITests/KeyboardDone.swift": ``}, "FAIL", "no ios test presses the keyboard action key"},
	{"KeyboardDone has no word edge", map[string]string{"App/a.swift": `UITextField inputAccessoryView`, "UITests/a.swift": `xKeyboardDonex`}, "PASS", "ios affordance, ios test"},
	{"android test in androidTest", map[string]string{
		"app/src/main/res/layout/a.xml":          `<EditText android:imeOptions="actionDone"/>`,
		"app/src/androidTest/java/LoginFlow.kt":  `onView().perform(pressImeActionButton())`,
		"app/src/main/java/com/Login.kt":         `// not a test`,
		"app/src/sharedTest/kotlin/ignored.java": `EditText`,
	}, "PASS", "android affordance, android test"},
	{"android pass with test in a code dir", map[string]string{
		"app/src/main/res/layout/a.xml":  `<EditText android:imeOptions="actionDone"/>`,
		"app/src/main/java/LoginSpec.kt": `KEYCODE_ENTER`,
	}, "PASS", "android affordance, android test"},
	{"android compose", map[string]string{
		"app/src/main/kotlin/a.kt": `TextField(keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done))`,
		"app/src/main/java/B.java": `EditText e; e.setImeOptions(1); // imeOptions = 'actionGo'`,
		"app/src/test/T.kt":        `ImeAction`,
	}, "PASS", "android affordance, android test"},
	{"android affordance only in a test directory", map[string]string{
		"app/src/main/res/layout/a.xml": `<EditText/>`,
		"app/src/test/res/b.xml":        `android:imeOptions="actionDone"`,
		"app/src/main/java/ASpec.kt":    `pressImeActionButton`,
	}, "FAIL", "android has text inputs (app/src/main/res/layout/a.xml) but no keyboard Done or action key (enterkeyhint, submitLabel, keyboard toolbar, imeOptions)"},
	{"android EditText word edge", map[string]string{"a.xml": `<EditTextView/> <MyEditText/> <EditText2/>`}, "NA", "no text input found"},
	{"web and ios both missing", map[string]string{"a/Login.tsx": `<input>`, "b/Login.swift": `TextField(`}, "FAIL",
		"web has text inputs (a/Login.tsx) but no keyboard Done or action key (enterkeyhint, submitLabel, keyboard toolbar, imeOptions); no web test presses the keyboard action key; ios has text inputs (b/Login.swift) but no keyboard Done or action key (enterkeyhint, submitLabel, keyboard toolbar, imeOptions); no ios test presses the keyboard action key"},
	{"web fine, a native test does not count for web", map[string]string{
		"a/Login.tsx":       `<input enterkeyhint="done">`,
		"b/LoginSpec.swift": `x.keyboards.buttons["Done"]`,
	}, "FAIL", noWebTest},
	{"web test does not count for ios", map[string]string{
		"b/Login.swift": `TextField("a", text: $a).submitLabel(.done)`,
		"b/spec.ts":     `x.press('Enter')`,
	}, "FAIL", "no ios test presses the keyboard action key"},
	{"web, ios and android pass", map[string]string{
		"w/a.vue":        `<input enterkeyhint="done">`,
		"w/a.spec.mjs":   `x.press("Enter")`,
		"i/a.swift":      `TextField(x).submitLabel(.done)`,
		"i/a.test.swift": `x.keyboards.buttons["Return"]`,
		"a/res/a.xml":    `<EditText android:imeOptions="actionSend"/>`,
		"a/a.spec.java":  `KEYCODE_ENTER`,
	}, "PASS", "web affordance, web test, ios affordance, ios test, android affordance, android test"},
	{"svelte and html surfaces", map[string]string{"a.svelte": `<textarea>`, "b.html": `<input enterkeyhint=enter>`, "c.jsx": `x`, "t.spec.ts": `.press('Enter')`}, "PASS", "web affordance, web test"},
	{"ts and js are not surfaces", map[string]string{"a.ts": `<input>`, "b.js": `<input>`, "c.mjs": `<input>`}, "NA", "no text input found"},
	{"test names are case insensitive", map[string]string{"a.tsx": `<input enterkeyhint="done">`, "E2E/Login.TEST.TS": `x.press('Enter')`, "x/SPEC.ts": ``}, "FAIL", noWebTest},
	{"test directory name", map[string]string{"a.tsx": `<input enterkeyhint="done">`, "Testing/k.js": `x.press('Enter')`}, "PASS", "web affordance, web test"},
	{"press with a double quote and a newline", map[string]string{"a.tsx": `<input enterkeyhint="done">`, "t.spec.ts": ".press(\n  \"Enter\")"}, "PASS", "web affordance, web test"},
	{"press Enter wrong case", map[string]string{"a.tsx": `<input enterkeyhint="done">`, "t.spec.ts": ".press('enter')"}, "FAIL", noWebTest},
}

func TestKeyboardDoneMatchesPython(t *testing.T) {
	for _, c := range kbCases {
		t.Run(c.Name, func(t *testing.T) {
			root := t.TempDir()
			for rel, text := range c.Files {
				write(t, root, rel, text)
			}
			wantDetail(t, keyboardOnly(t, root, DefaultConfig()), c.Status, c.Detail)
		})
	}
}

func TestKeyboardDonePlatformParams(t *testing.T) {
	root := t.TempDir()
	write(t, root, "w/a.tsx", `<input>`)
	write(t, root, "i/a.swift", `TextField(x).submitLabel(.done)`)
	write(t, root, "i/a.test.swift", `x.keyboards.buttons["Done"]`)
	cfg := DefaultConfig()
	wantDetail(t, keyboardOnly(t, root, cfg), "FAIL",
		"web has text inputs (w/a.tsx) but no keyboard Done or action key (enterkeyhint, submitLabel, keyboard toolbar, imeOptions); no web test presses the keyboard action key")
	cfg.Keyboard.Platforms = []string{"ios"}
	wantDetail(t, keyboardOnly(t, root, cfg), "PASS", "ios affordance, ios test")
	cfg.Keyboard.Platforms = []string{"android"}
	wantDetail(t, keyboardOnly(t, root, cfg), "NA", "no text input found in android")
	cfg.Keyboard.Platforms = []string{"web", "android"}
	got := keyboardOnly(t, root, cfg)
	if got.Status != "FAIL" || strings.Contains(got.Detail, "ios") {
		t.Fatalf("got %+v", got)
	}
	cfg.Keyboard.Platforms = []string{"ios", "web"}
	if got := keyboardOnly(t, root, cfg); got.Status != "FAIL" || !strings.HasPrefix(got.Detail, "web has text inputs") {
		t.Fatalf("report order follows the check, not the config: %+v", got)
	}
	// A platform with sources but no text input is skipped even when listed.
	write(t, root, "a/res/a.xml", `<TextView/>`)
	cfg.Keyboard.Platforms = []string{"android"}
	wantDetail(t, keyboardOnly(t, root, cfg), "NA", "no text input found in android")
}

func TestKeyboardDoneDisabledIsNotRun(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.tsx", `<input>`)
	cfg := DefaultConfig()
	cfg.Gate.Enabled = false
	cfg.Drift.Enabled = false
	cfg.History.Enabled = false
	cfg.Keyboard.Enabled = false
	if out := Run(root, false, cfg); len(out) != 0 {
		t.Fatalf("results = %+v", out)
	}
}

func TestKeyboardDoneReleaseModeIsStatic(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.tsx", `<input enterkeyhint="done">`)
	write(t, root, "t.spec.ts", `x.press('Enter')`)
	cfg := DefaultConfig()
	cfg.Gate.Enabled, cfg.Drift.Enabled, cfg.History.Enabled = false, false, false
	out := Run(root, true, cfg)
	if len(out) != 1 {
		t.Fatal(out)
	}
	wantDetail(t, out[0], "PASS", "web affordance, web test")
}

func TestKeyboardDoneSymlinkedRoot(t *testing.T) {
	real := t.TempDir()
	write(t, real, "src/a.tsx", `<input>`)
	write(t, real, "e2e/l.spec.ts", `import x from './lib/k'`)
	write(t, real, "e2e/lib/k.ts", `x.press('Enter')`)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	want := "web has text inputs (src/a.tsx) but no keyboard Done or action key (enterkeyhint, submitLabel, keyboard toolbar, imeOptions)"
	wantDetail(t, keyboardOnly(t, link, DefaultConfig()), "FAIL", want)
	write(t, real, "src/b.tsx", `<input enterkeyhint="done">`)
	wantDetail(t, keyboardOnly(t, link, DefaultConfig()), "PASS", "web affordance, web test")
	// A relative path to the symlinked root behaves the same.
	cwd, _ := os.Getwd()
	defer os.Chdir(cwd)
	if err := os.Chdir(filepath.Dir(link)); err != nil {
		t.Fatal(err)
	}
	wantDetail(t, keyboardOnly(t, "link", DefaultConfig()), "PASS", "web affordance, web test")
}

func TestKeyboardDoneSymlinksInsideTheRepo(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	write(t, outside, "x.tsx", `<input>`)
	write(t, outside, "dir/y.tsx", `<input>`)
	write(t, root, "a.tsx", `<input enterkeyhint="done">`)
	// A symlinked directory is not entered, as with pathlib's rglob.
	if err := os.Symlink(filepath.Join(outside, "dir"), filepath.Join(root, "linked")); err != nil {
		t.Skip(err)
	}
	// A symlinked file counts, and so does a dangling one as an empty file.
	if err := os.Symlink(filepath.Join(outside, "x.tsx"), filepath.Join(root, "b.tsx")); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(filepath.Join(outside, "missing.tsx"), filepath.Join(root, "c.tsx")); err != nil {
		t.Skip(err)
	}
	// A directory named like a source file is not a file.
	if err := os.MkdirAll(filepath.Join(root, "d.tsx"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, root, "t.spec.ts", `x.press('Enter')`)
	wantDetail(t, keyboardOnly(t, root, DefaultConfig()), "PASS", "web affordance, web test")
	// An import is resolved to a physical path but the extensions are added
	// afterwards, so a symlinked helper file is not found, as in Python.
	write(t, root, "e2e/s.spec.ts", `import k from './kk'`)
	if err := os.Remove(filepath.Join(root, "t.spec.ts")); err != nil {
		t.Fatal(err)
	}
	write(t, root, "real/k.ts", `x.press('Enter')`)
	if err := os.Symlink(filepath.Join(root, "real", "k.ts"), filepath.Join(root, "e2e", "kk.ts")); err != nil {
		t.Skip(err)
	}
	wantDetail(t, keyboardOnly(t, root, DefaultConfig()), "FAIL", noWebTest)
	// A symlinked directory in the import path is resolved.
	if err := os.Symlink(filepath.Join(root, "real"), filepath.Join(root, "e2e", "lib")); err != nil {
		t.Skip(err)
	}
	write(t, root, "e2e/s.spec.ts", `import k from './lib/k'`)
	wantDetail(t, keyboardOnly(t, root, DefaultConfig()), "PASS", "web affordance, web test")
}

func TestKeyboardDoneUnreadableSourceIsEmpty(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	root := t.TempDir()
	write(t, root, "a.tsx", `<input enterkeyhint="done">`)
	write(t, root, "b.tsx", `<input>`)
	if err := os.Chmod(filepath.Join(root, "b.tsx"), 0); err != nil {
		t.Fatal(err)
	}
	write(t, root, "t.spec.ts", `x.press('Enter')`)
	// b.tsx reads as empty, so it holds no input and a.tsx carries the hint.
	wantDetail(t, keyboardOnly(t, root, DefaultConfig()), "PASS", "web affordance, web test")
}

func TestPySuffix(t *testing.T) {
	for in, want := range map[string]string{
		".tsx": "", "a.tsx": ".tsx", "a.b.tsx": ".tsx", "..tsx": ".tsx", "a.": "", "a": "", "": "", ".": "", "..": "", ".a.b": ".b",
	} {
		if got := pySuffix(in); got != want {
			t.Errorf("pySuffix(%q) = %q, want %q", in, got, want)
		}
	}
}
