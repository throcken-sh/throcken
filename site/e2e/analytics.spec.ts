// SPDX-License-Identifier: Apache-2.0

// The privacy gate for the site analytics (T-164, L19 analytics standard):
// events go only to /ingest on this host, never to *.posthog.com; no ph_
// cookie or storage key is written; no sent payload contains an @; and Global
// Privacy Control or Do Not Track stops every request. /ingest is answered
// here, so nothing leaves the machine.

import { gunzipSync } from 'node:zlib';
import { expect, test, type Page, type Request } from '@playwright/test';
import { BASE_PROPS, EVENTS, PAGELEAVE_PROPS } from '../src/analytics/config';

interface Seen {
  ingest: Request[];
  posthogHost: string[];
  bodies: string[];
}

function decode(request: Request): string {
  const raw = request.postDataBuffer();
  if (!raw) return '';
  const compression = new URL(request.url()).searchParams.get('compression');
  const gzip = raw.length > 2 && raw[0] === 0x1f && raw[1] === 0x8b;
  if (gzip || compression === 'gzip-js' || compression === 'gzip') return gunzipSync(raw).toString('utf8');
  const text = raw.toString('utf8');
  if (compression === 'base64') {
    const data = new URLSearchParams(text).get('data') ?? text;
    return Buffer.from(data, 'base64').toString('utf8');
  }
  return text;
}

async function watch(page: Page): Promise<Seen> {
  const seen: Seen = { ingest: [], posthogHost: [], bodies: [] };
  page.on('request', (request) => {
    const url = new URL(request.url());
    if (/(^|\.)posthog\.com$/i.test(url.hostname)) seen.posthogHost.push(url.hostname);
    if (url.pathname.startsWith('/ingest/')) {
      seen.ingest.push(request);
      seen.bodies.push(request.url() + '\n' + decode(request));
    }
  });
  // Anything bound for PostHog's own hosts is refused, so a leak fails loudly and sends nothing.
  await page.route(/posthog\.com/, (route) => route.abort());
  await page.route('**/ingest/**', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: '{"status":1}' }),
  );
  return seen;
}

async function storageKeys(page: Page): Promise<string[]> {
  return page.evaluate(() => [
    ...Object.keys(localStorage).map((k) => `local:${k}`),
    ...Object.keys(sessionStorage).map((k) => `session:${k}`),
  ]);
}

test('page views go to /ingest only, with nothing stored and no @ in any payload', async ({ page, context }) => {
  test.setTimeout(120_000);
  const seen = await watch(page);

  // A query string and hash carrying an email: the scrub must drop both.
  await page.goto('/?ref=someone@example.com#mail@example.com');
  await expect.poll(() => seen.bodies.join('\n'), { timeout: 30_000 }).toContain('$pageview');

  await page.locator('.lp-actions').getByRole('link', { name: 'Quick start' }).click();
  await page.waitForURL('**/docs/quick-start/');
  await page.goto('/privacy/?email=a@b.example');
  await expect.poll(() => seen.bodies.filter((b) => b.includes('cta_clicked')).length, { timeout: 30_000 }).toBeGreaterThan(0);
  await expect.poll(() => seen.bodies.filter((b) => b.includes('/privacy/')).length, { timeout: 30_000 }).toBeGreaterThan(0);

  const all = seen.bodies.join('\n');
  expect(all).toContain('"$cookieless_mode":true');
  expect(all).toContain('"distinct_id":"$posthog_cookieless"');
  expect(all).toContain('quick_start');
  expect(seen.posthogHost).toEqual([]);
  for (const body of seen.bodies) expect(body, 'payload contains @').not.toContain('@');

  // Every property that left the page is on the allow list.
  for (const body of seen.bodies) {
    const json = JSON.parse(body.slice(body.indexOf('\n') + 1));
    for (const e of json.batch ?? [json]) {
      const named: Record<string, unknown> = Object.hasOwn(EVENTS, e.event) ? EVENTS[e.event as keyof typeof EVENTS] : {};
      for (const k of Object.keys(e.properties ?? {})) {
        const ok = BASE_PROPS.has(k) || (e.event === '$pageleave' && PAGELEAVE_PROPS.has(k)) || Object.hasOwn(named, k);
        expect(ok, `${e.event} sent ${k}`).toBe(true);
      }
    }
  }

  const cookies = await context.cookies();
  expect(cookies.map((c) => c.name).filter((n) => /^ph_/i.test(n))).toEqual([]);
  expect(cookies).toEqual([]);
  // Starlight keeps its theme and sidebar state; nothing from PostHog may sit beside them.
  expect((await storageKeys(page)).filter((k) => /ph_|posthog/i.test(k))).toEqual([]);
});

for (const [name, script] of [
  ['Global Privacy Control', () => Object.defineProperty(Navigator.prototype, 'globalPrivacyControl', { get: () => true })],
  ['Do Not Track', () => Object.defineProperty(Navigator.prototype, 'doNotTrack', { get: () => '1' })],
] as const) {
  test(`${name} stops every analytics request`, async ({ page }) => {
    await page.addInitScript(script);
    const seen = await watch(page);
    await page.goto('/');
    await page.getByRole('link', { name: 'What works today' }).first().click();
    await page.waitForURL('**/docs/roadmap/');
    await page.waitForTimeout(3_000);
    expect(seen.ingest.map((r) => r.url())).toEqual([]);
    expect(seen.posthogHost).toEqual([]);
  });
}
