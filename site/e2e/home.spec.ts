// SPDX-License-Identifier: Apache-2.0

// The start page: what it says, that a keyboard and a thumb can use it, and
// that it reads at every width (T-199).

import { expect, test } from '@playwright/test';
import { EVENTS } from '../src/analytics/config';

test.beforeEach(async ({ page }) => {
  await page.route('**/ingest/**', (route) => route.fulfill({ status: 204 }));
});

test('the hero line is one heading, and the page names no release label', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Agents forget. Throcken remembers.');
  const text = await page.locator('main').innerText();
  for (const label of ['In the package', 'On main', 'In our setup', 'Keeper', 'nectar', 'queen']) {
    expect(text, label).not.toContain(label);
  }
  await expect(page.locator('pre.lp-term')).toHaveCount(4);
});

test('every tracked button sends a value the analytics allow list keeps', async ({ page }) => {
  await page.goto('/');
  const tracked = await page.locator('[data-track]').evaluateAll((els) => els.map((el) => el.getAttribute('data-track')!));
  expect(tracked.length).toBe(3);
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
