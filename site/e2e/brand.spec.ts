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
    const legacy = /\b(throcken|hives?|queens?|comb|nectar|keepers?|honey|bees?|foragers?)\b/gi;
    expect(prose?.match(legacy), url.pathname).toBeNull();
  }
  await page.goto('/404.html');
  await expect(page).toHaveTitle('Page not found | Throcken');
  await expect(page.locator('main.lp-top > picture.lp-scene img')).toBeVisible();
});

test('the installer is a shell script for the renamed repository', async ({ request }) => {
  const response = await request.get('/install.sh');
  expect(response.status()).toBe(200);
  const script = await response.text();
  expect(script.startsWith('#!/bin/sh\n')).toBeTruthy();
  expect(script).toContain('REPO="throcken-sh/throcken"');
  expect(script).toContain('SHA256SUMS');
});

test('the home page shows the scene and the face mark', async ({ page, request }) => {
  await page.route('**/ingest/**', (route) => route.fulfill({ status: 204 }));
  await page.goto('/');
  await expect(page.locator('.lp-nav .mark img')).toHaveAttribute('src', '/brand/throcken/throcken-face.svg');
  const scene = page.locator('header.lp-top > picture.lp-scene');
  const img = scene.locator('img');
  await expect(img).toHaveAttribute('loading', 'eager');
  await expect(img).toHaveAttribute('fetchpriority', 'high');
  await expect(img).toHaveAttribute('width', '1672');
  await expect(img).toHaveAttribute('height', '941');
  await expect(img).toHaveAttribute('alt', /rock beside a red rose .* broken bridge/);
  // Two crops, each as AVIF and WebP.
  await expect(scene.locator('source[type="image/avif"]')).toHaveCount(2);
  await expect(scene.locator('source[type="image/webp"]')).toHaveCount(2);
  for (const width of [320, 390, 768, 1024, 1440, 1920, 2560]) {
    await page.setViewportSize({ width, height: 900 });
    // The phone crop on phones, the wide one everywhere else.
    await expect.poll(() => img.evaluate((el: HTMLImageElement) => el.complete && el.currentSrc), `${width}`).toMatch(width <= 640 ? /bridge-phone/ : /bridge-wide/);
    const pic = (await scene.boundingBox())!;
    const copy = (await page.locator('.lp-hero-copy').boundingBox())!;
    // The picture ends at the window's right edge.
    expect(Math.abs(pic.x + pic.width - width), `${width}`).toBeLessThanOrEqual(1);
    if (width < 961) expect(pic.y, `${width}`).toBeGreaterThanOrEqual(copy.y + copy.height);
    // The moon's left edge is 49% of the way across the wide crop.
    else expect(copy.x + copy.width, `${width}`).toBeLessThan(pic.x + pic.width * 0.49);
  }
  for (const href of await page.locator('link[rel="icon"], link[rel="apple-touch-icon"]').evaluateAll((links) => links.map((l) => l.getAttribute('href')))) {
    expect((await request.get(href!)).ok(), href!).toBeTruthy();
  }
});
