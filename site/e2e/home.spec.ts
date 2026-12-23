// SPDX-License-Identifier: Apache-2.0

// The start page: what it says, that a keyboard and a thumb can use it, and
// that it reads at every width (T-199).

import { expect, test } from '@playwright/test';
import { EVENTS } from '../src/analytics/config';

test.beforeEach(async ({ page }) => {
  await page.route('**/ingest/**', (route) => route.fulfill({ status: 204 }));
});

test('the hero line is one heading, and the page uses no release label or team word', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Agents forget. Throcken remember.');
  const text = await page.locator('main').innerText();
  for (const word of ['In the package', 'On main', 'In our setup', 'Keeper', 'nectar', 'queen', 'lease and', 'ineligible', 'throttled', 'must-fix', 'ready lint']) {
    expect(text, word).not.toContain(word);
  }
  // The only place that says what is not installable yet is the first screen.
  expect(text.match(/not installable|not finished|not yet/gi) ?? []).toEqual([]);
  await expect(page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'GitHub' })).toHaveAttribute('href', 'https://github.com/throcken-sh/throcken');
});

for (const width of [320, 390, 1440]) {
  test(`every example reads without sideways scrolling at ${width}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/');
    const blocks = page.locator('pre.lp-term');
    expect(await blocks.count()).toBeGreaterThanOrEqual(6);
    const wide = await blocks.evaluateAll((els) =>
      els.filter((el) => el.scrollWidth > el.clientWidth + 1).map((el) => (el.textContent ?? '').slice(0, 40)),
    );
    expect(wide).toEqual([]);
    // The reason a change fails sits inside the viewport.
    const fail = page.locator('.lp-term .bad', { hasText: 'path is outside the claim directories' });
    await expect(fail).toBeVisible();
    const box = await fail.boundingBox();
    expect(box!.x + box!.width).toBeLessThanOrEqual(width);
  });
}

test('every tracked button sends a value the analytics allow list keeps', async ({ page }) => {
  await page.goto('/');
  const tracked = await page.locator('[data-track]').evaluateAll((els) => els.map((el) => el.getAttribute('data-track')!));
  expect(tracked.length).toBe(2);
  for (const value of tracked) {
    const [event, target] = value.split(':');
    expect(event).toBe('cta_clicked');
    expect(EVENTS.cta_clicked.target).toContain(target);
  }
});

test('the first Tab stop skips to the content', async ({ page }) => {
  await page.goto('/');
  await page.keyboard.press('Tab');
  const skip = page.getByRole('link', { name: 'Skip to content' });
  await expect(skip).toBeFocused();
  await expect(skip).toHaveCSS('clip-path', 'none');
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/#main$/);
  await expect(page.locator('main#main')).toHaveCount(1);
});

for (const path of ['/', '/privacy/', '/404.html']) {
  test(`${path} fits a phone and its links are 44 px tall`, async ({ page }) => {
    await page.goto(path);
    for (const width of [320, 390, 768, 1024, 1440, 1920, 2560]) {
      await page.setViewportSize({ width, height: 844 });
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), `${width}`).toBe(0);
    }
    await page.setViewportSize({ width: 390, height: 844 });
    // Links inside a sentence are exempt (WCAG 2.2, 2.5.8); everything that stands alone is not.
    const short = await page.locator('nav a, .lp-actions a, a.lp-more').evaluateAll((els) =>
      els.filter((el) => el.getBoundingClientRect().height < 44).map((el) => el.textContent),
    );
    expect(short).toEqual([]);
  });
}

test('the hero does not animate when reduced motion is asked for', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto('/');
  await expect(page.locator('.lp-forget')).toHaveCSS('animation-name', 'none');
});

test('on a phone the headline, the name line and the first button fit on the first screen', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/');
  for (const target of [page.getByRole('heading', { level: 1 }), page.locator('.lp-name'), page.locator('.lp-actions a').first()]) {
    const box = await target.boundingBox();
    expect(box!.y + box!.height).toBeLessThanOrEqual(844);
  }
});
