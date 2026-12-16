// SPDX-License-Identifier: Apache-2.0

import assert from 'node:assert/strict';
import { existsSync, readFileSync, readdirSync } from 'node:fs';

const root = new URL('../../', import.meta.url);
const read = (path) => readFileSync(new URL(path, root), 'utf8');
const home = 'site/src/pages/index.astro';
const guide = 'site/content/direction.md';
const version = read(guide).match(/^## Available in (v\d+\.\d+\.\d+)$/m)?.[1];
assert.ok(version, 'Identify the verified release in the direction guide');

for (const name of readdirSync(new URL('site/content/', root)).filter(f => f.endsWith('.md'))) {
  const page = read('site/content/' + name);
  assert.doesNotMatch(page, /new commands do not exist|coming soon/i, name);
  for (const [, path] of page.matchAll(/\]\(https:\/\/github\.com\/waggle-sh\/waggle\/blob\/main\/([^#)]+)/g)) {
    assert.ok(existsSync(new URL(path, root)), name + ' links to missing file ' + path);
  }
}
for (const file of [home, 'site/content/cli.md', 'site/content/quick-start.md']) {
  assert.ok(read(file).includes(version), file + ' must agree with ' + guide);
}
for (const title of ['Planned project graph', 'Planned Waggle Harness']) {
  assert.ok(read('site/dist/docs/direction/index.html').includes(title), title);
}
assert.match(read(home), /planned [^.]*project graph/i);
assert.match(read(home), /Waggle Harness is planned/i);
assert.match(read('site/content/cli.md'), /main[ -]only[^\n]*init --claims/i);

// The repository guide ships separately. Compare both release labels once it exists.
if (existsSync(new URL('docs/direction.md', root))) {
  assert.ok(read('docs/direction.md').includes('## Available in ' + version), 'Repository release differs');
  assert.ok(read('README.md').includes(version), 'README release differs');
}
