<!-- SPDX-License-Identifier: Apache-2.0 -->
# An example usage reader

`throcken usage read` runs one small command for each plan, called a reader, and stores the one line it prints. This folder holds an example reader and a fake usage command for it to read.

**Most subscriptions have no supported usage reader.** Throcken ships none for any vendor. Few vendors offer a documented, stable way to ask how much of a plan is used. A reader is therefore usually a script of your own that picks numbers out of text meant for people, **and it may break the day the vendor changes that text.** When it breaks, the plan stops being routed to until you fix the script. If your plan has nothing a script can read, type the number in with `throcken usage set`.

## What is here

| File | What it is |
| --- | --- |
| `fake-usage.sh` | A stand-in for a vendor's usage command. It prints fixed text. No real tool prints exactly this. |
| `reader.sh` | A reader. It runs a usage command, finds the used percentage and the hours to the reset, and prints one reading line. |

## Try it

```sh
./reader.sh alpha
```

```text
{"plan":"alpha","at":1798084800,"windows":{"weekly":{"used":37,"reset":1798272000}}}
```

`at` is the time of the run, so yours differs. To use it, name it in your plan file, with an absolute path:

```json
{"id": "alpha", "provider": "vendor-a", "model": "a-large", "kinds": ["*"], "order": 1, "headroom": 2,
 "reader": ["/home/you/throcken-readers/reader.sh", "alpha"]}
```

Then `throcken usage read` runs it and appends the line to your readings file. The [Harness guide](../../docs/harness.md#readings) has the rest.

## Writing your own

- Print exactly one line on stdout: `{"plan":"<id>","at":<unix seconds>,"windows":{"<name>":{"used":<0 to 100>,"reset":<unix seconds>}}}`. Add `"billed":true` when the meter shows usage charged on top of the plan.
- Exit non-zero when you cannot find a number. Never guess one: a reading that is wrong sends work to a plan that has none left.
- Anything else you print makes the run fail for that plan. Throcken shows at most the first 200 bytes of an invalid line, with any long unbroken string replaced by `[hidden]`, and nothing from stderr, so do not rely on it for debugging. Run the script by hand.
- That one line is shown in the terminal and lands in a cron log. Never print a key, a token or a cookie, on stdout or anywhere, also when the usage command fails. The hiding catches a typical long token. It is a guard, not a promise.
- The reader is run without a shell, with no stdin, with your environment as it is and nothing added. It is stopped after 30 seconds.
- Keep credentials out of the plan file. If the usage command needs a login, let it use its own.
