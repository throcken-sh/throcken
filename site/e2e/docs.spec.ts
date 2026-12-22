// SPDX-License-Identifier: Apache-2.0

// Reading the docs: every page is in the sidebar, release labels are defined
// and tagged, wide tables scroll by keyboard, and nothing pushes a phone
// sideways (T-199).

import { expect, test } from '@playwright/test';

test.beforeEach(async ({ page }) => {
  await page.route('**/ingest/**', (route) => route.fulfill({ status: 204 }));
});

test('every docs page is in the sidebar', async ({ page, request }) => {
  const sitemap = await (await request.get('/sitemap-0.xml')).text();
  const pages = [...sitemap.matchAll(/<loc>([^<]+)<\/loc>/g)].map((m) => new URL(m[1]).pathname).filter((p) => p.startsWith('/docs/'));
  await page.goto('/docs/');
  const links = await page.locator('nav.sidebar a').evaluateAll((els) => els.map((el) => new URL((el as HTMLAnchorElement).href).pathname));
  expect(pages.filter((p) => !links.includes(p))).toEqual([]);
});

test('every release label in a table is a tag', async ({ page }) => {
  for (const path of ['/docs/harness/', '/docs/rules/', '/docs/hive/']) {
    await page.goto(path);
    const cells = page.locator('.doc-table td:last-child');
    expect(await cells.count(), path).toBeGreaterThan(0);
    expect(await cells.locator('.doc-tag').count(), path).toBe(await cells.count());
  }
});

test('a wide table is a labelled group that scrolls by keyboard on a phone', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/docs/cli/');
  const region = page.getByRole('group', { name: 'Table: Command, Usage, Purpose' }).first();
  await expect(region.getByRole('table')).toHaveCount(1);
  await region.focus();
  await expect(region).toBeFocused();
  await page.keyboard.press('ArrowRight');
  await expect.poll(() => region.evaluate((el) => el.scrollLeft)).toBeGreaterThan(0);
});

test('a table of release labels shows every label whole on a phone and stays a table', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 700 });
  for (const path of ['/docs/harness/', '/docs/rules/', '/docs/hive/']) {
    await page.goto(path);
    const cut = await page.locator('.doc-tag').evaluateAll((els) =>
      els.filter((el) => el.getBoundingClientRect().right > document.documentElement.clientWidth).length,
    );
    expect(cut, path).toBe(0);
  }
  const table = page.getByRole('table').first();
  await expect(table.getByRole('columnheader')).toHaveText(['Piece', 'What it is', 'Status']);
  await expect(table.getByRole('row').nth(1).getByRole('cell')).toHaveCount(3);
});

test('no docs page scrolls sideways on a phone', async ({ page, request }) => {
  test.setTimeout(60_000);
  await page.setViewportSize({ width: 320, height: 700 });
  const sitemap = await (await request.get('/sitemap-0.xml')).text();
  for (const m of sitemap.matchAll(/<loc>([^<]+)<\/loc>/g)) {
    const { pathname } = new URL(m[1]);
    if (!pathname.startsWith('/docs/')) continue;
    await page.goto(pathname, { waitUntil: 'domcontentloaded' });
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), pathname).toBe(0);
  }
});

test('the phone menu links are 44 px tall', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/docs/gate/');
  await page.locator('.sl-menu-button').click();
  const heights = await page.locator('nav.sidebar .sidebar-content a').evaluateAll((els) => els.map((el) => el.getBoundingClientRect().height));
  expect(heights.length).toBeGreaterThan(10);
  expect(Math.min(...heights)).toBeGreaterThanOrEqual(44);
});
