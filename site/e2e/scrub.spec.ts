// SPDX-License-Identifier: Apache-2.0

// Unit checks for scrubEvent (T-164 review round 1). No browser: these import
// the same config.ts the site bundles.

import { expect, test } from '@playwright/test';
import { scrubEvent, shouldInit } from '../src/analytics/config';

const base = { token: 'phc_x', distinct_id: '$posthog_cookieless', $lib: 'web' };

test('an unlisted property is removed from $pageview and $pageleave', () => {
  for (const event of ['$pageview', '$pageleave']) {
    const out = scrubEvent({
      event,
      properties: {
        ...base,
        $current_url: 'https://getwaggle.dev/docs/?q=a@b.example#x',
        $prev_pageview_pathname: '/docs/?email=a@b.example',
        $prev_pageview_future_url: 'https://getwaggle.dev/?leak=1',
        $referrer: 'https://example.com/?u=a@b.example',
        $set: { email: 'a@b.example' },
        anything: 'a@b.example',
      },
      $set: { email: 'a@b.example' },
    });
    expect(out).not.toBeNull();
    const props = out!.properties!;
    expect(props.$current_url).toBe('https://getwaggle.dev/docs/');
    expect(props.$prev_pageview_future_url).toBeUndefined();
    expect(props.$referrer).toBeUndefined();
    expect(props.$set).toBeUndefined();
    expect(props.anything).toBeUndefined();
    expect(out!.$set).toBeUndefined();
    expect(props.token).toBe('phc_x');
    if (event === '$pageleave') expect(props.$prev_pageview_pathname).toBe('/docs/');
    else expect(props.$prev_pageview_pathname).toBeUndefined();
    expect(JSON.stringify(out)).not.toContain('@');
  }
});

test('a named event keeps only its fixed values', () => {
  const ok = scrubEvent({ event: 'cta_clicked', properties: { ...base, target: 'docs', extra: 'x' } });
  expect(ok!.properties).toEqual({ ...base, target: 'docs' });
  const bad = scrubEvent({ event: 'cta_clicked', properties: { ...base, target: 'a@b.example' } });
  expect(bad!.properties!.target).toBeUndefined();
});

test('prototype names and unknown events are dropped', () => {
  for (const event of ['constructor', 'toString', '__proto__', 'hasOwnProperty', '$autocapture', '$identify', 'other']) {
    expect(scrubEvent({ event, properties: { ...base } }), event).toBeNull();
  }
  const out = scrubEvent({ event: 'cta_clicked', properties: { ...base, constructor: 'x', toString: 'docs' } });
  expect(Object.keys(out!.properties!).sort()).toEqual(Object.keys(base).sort());
});

test('shouldInit refuses GPC, DNT and other hosts', () => {
  expect(shouldInit({ hostname: 'getwaggle.dev', loopback: false })).toBe(true);
  expect(shouldInit({ hostname: 'getwaggle.dev', globalPrivacyControl: true, loopback: false })).toBe(false);
  expect(shouldInit({ hostname: 'getwaggle.dev', doNotTrack: '1', loopback: false })).toBe(false);
  expect(shouldInit({ hostname: 'www.getwaggle.dev', loopback: false })).toBe(false);
  expect(shouldInit({ hostname: 'localhost', loopback: false })).toBe(false);
  expect(shouldInit({ hostname: 'localhost', loopback: true })).toBe(true);
});
