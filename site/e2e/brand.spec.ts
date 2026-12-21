// SPDX-License-Identifier: Apache-2.0

import { expect, test } from '@playwright/test';

test('all public pages use the Throcken identity', async ({ page, request }) => {
  const sitemap = await request.get('/sitemap-0.xml');
  expect(sitemap.ok()).toBeTruthy();
  const routes = [...(await sitemap.text()).matchAll(/<loc>([^<]+)<\/loc>/g)].map((m) => new URL(m[1]));
  expect(routes.filter((url) => url.pathname.startsWith('/docs/')).length).toBeGreaterThanOrEqual(16);
  await page.route('**/ingest/**', (route) => route.fulfill({ status: 204 }));
  for (const url of routes) {
    const response = await page.goto(url.pathname, { waitUntil: 'domcontentloaded' });
    expect(response?.ok(), url.pathname).toBeTruthy();
    await expect(page).toHaveTitle(/Throcken/);
    await expect(page.locator('meta[property="og:site_name"]')).toHaveAttribute('content', 'Throcken');
    await expect(page.locator('link[rel="canonical"]')).toHaveAttribute('href', url.href);
    await expect(page.locator('meta[property="og:url"]')).toHaveAttribute('content', url.href);
    // Commands, quoted diagnostics and their generated table of contents
    // still describe the shipped CLI. Check the surrounding prose separately.
    const prose = await page.locator('body').evaluate((body) => {
      const copy = body.cloneNode(true) as HTMLElement;
      copy.querySelectorAll('script, style, pre, code, .expressive-code, starlight-toc, mobile-starlight-toc, .sl-anchor-link').forEach((el) => el.remove());
      return copy.textContent;
    });
    const legacy = /\b(waggle|hives?|queens?|comb|nectar|keepers?|honey|bees?|foragers?)\b/gi;
    expect(prose?.match(legacy), url.pathname).toBeNull();
  }
  await page.goto('/404.html');
  await expect(page).toHaveTitle('Page not found | Throcken');
});

test('the installer is a shell script for the renamed repository', async ({ request }) => {
  const response = await request.get('/install.sh');
  expect(response.status()).toBe(200);
  const script = await response.text();
  expect(script.startsWith('#!/bin/sh\n')).toBeTruthy();
  expect(script).toContain('REPO="throcken-sh/throcken"');
  expect(script).toContain('SHA256SUMS');
});

test('the home page shows the mascot and the face mark', async ({ page, request }) => {
  await page.route('**/ingest/**', (route) => route.fulfill({ status: 204 }));
  await page.goto('/');
  await expect(page.locator('.lp-nav .mark img')).toHaveAttribute('src', '/brand/throcken/throcken-face.svg');
  const mascot = page.locator('header.lp-hero > picture img.lp-mascot');
  await expect(mascot).toHaveAttribute('loading', 'lazy');
  await expect(mascot).toHaveAttribute('width', '560');
  await expect(mascot).toHaveAttribute('height', '560');
  await expect(mascot).toHaveAttribute('alt', /mascot/);
  await expect(page.locator('header.lp-hero picture source[type="image/avif"]')).toHaveCount(1);
  await expect(page.locator('header.lp-hero picture source[type="image/webp"]')).toHaveCount(1);
  await expect(page.locator('header.lp-hero img.lp-sky')).toBeVisible();
  // Beside the hero copy on wide screens, before the example on phones.
  for (const width of [390, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    const pic = (await mascot.boundingBox())!;
    const example = (await page.locator('#how').boundingBox())!;
    expect(pic.y + pic.height, `${width}`).toBeLessThan(example.y);
    if (width === 1280) {
      const copy = (await page.locator('.lp-hero-copy').boundingBox())!;
      expect(pic.x).toBeGreaterThan(copy.x + copy.width);
      expect(pic.y + pic.height).toBeLessThanOrEqual(900);
    }
  }
  await mascot.scrollIntoViewIfNeeded();
  await expect.poll(() => mascot.evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth)).toBeGreaterThan(0);
  for (const href of await page.locator('link[rel="icon"], link[rel="apple-touch-icon"]').evaluateAll((links) => links.map((l) => l.getAttribute('href')))) {
    expect((await request.get(href!)).ok(), href!).toBeTruthy();
  }
});
