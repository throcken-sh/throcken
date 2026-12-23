<!-- SPDX-License-Identifier: Apache-2.0 -->
# Try a checkout claim in a temporary repository

Use Git and Throcken on macOS or Linux. This models GitHub issue 123 using a local remote. It needs no GitHub credentials. Run the block in a shell with `throcken` on PATH.

```sh
(
  set -eu
  demo=$(mktemp -d)
  trap 'rm -rf "$demo"' EXIT
  git init -q --bare -b main "$demo/origin.git"
  git init -q -b main "$demo/team"
  cd "$demo/team"
  git remote add origin "$demo/origin.git"
  git -c user.name=Alex -c user.email=alex@example.org commit -q --allow-empty -m Start
  git push -q origin main
  throcken claim gh-123 --paths src/checkout --owner alex
  throcken claims --check gh-123 --owner alex
  throcken claims
  throcken release gh-123 --owner alex
  throcken claims
)
```

Look for Alex's claim before release and an empty list afterward. In a shared repo, check ownership again before editing and stop if the check fails. Release only when work ends or changes hands.

For a required check, use [the ticket gate walkthrough](../gate-walkthrough/README.md). Read [the checkout story](../../docs/direction.md) for the separate roles of claims, review and planned execution support.
