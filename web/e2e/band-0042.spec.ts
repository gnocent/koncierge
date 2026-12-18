import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The bands of indicators of 0.42 (criterion 6): a tile keeps 150 px at 1280 px, the head of a broker holds in 120 px, and the
// Description of a broker shows « Aller voir » in the first screen at 1440 x 900. Heights and widths of boxes only: no time, no order.
test.beforeEach(async ({ page }) => {
  await login(page);
});

const tilesOf = (page: import('@playwright/test').Page, band: string) => page.getByTestId(band).locator(':scope > .tile');

test('1280 x 800: every tile of the band of a broker and of a topic is at least 150 px wide', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  for (const [url, band] of [['/c/demo/b/1?tab=description&flow=1', 'broker-indicators'], ['/c/demo/b/1?tab=summary', 'broker-indicators'], ['/c/demo/t/orders', 'topic-indicators']]) {
    await page.goto(url);
    await expect(page.getByTestId(band)).toBeVisible();
    const widths = await tilesOf(page, band).evaluateAll((els) => els.map((e) => e.getBoundingClientRect().width));
    expect(widths.length, `${url}: tiles`).toBeGreaterThan(1);
    for (const [i, w] of widths.entries()) expect(w, `${url}: tile ${i}`).toBeGreaterThanOrEqual(150);
  }
});

test('the head of a broker (identity on one line and band) is at most 120 px high at 1280 x 800 and 1440 x 900', async ({ page }) => {
  for (const [w, h] of [[1280, 800], [1440, 900]]) {
    await page.setViewportSize({ width: w, height: h });
    for (const url of ['/c/demo/b/1?tab=description&flow=1', '/c/demo/b/1?tab=summary']) {
      await page.goto(url);
      await expect(page.getByTestId('broker-indicators')).toBeVisible();
      const box = (await page.getByTestId('broker-head').boundingBox())!;
      expect(box.height, `${w}x${h} ${url}`).toBeLessThanOrEqual(120);
      const line = (await page.getByTestId('broker-fil-identity').boundingBox())!;
      expect(line.height, 'the identity is one line').toBeLessThanOrEqual(32);
    }
  }
});

test('1440 x 900: « Aller voir » of the Description of a broker starts above 900 px', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/c/demo/b/1?tab=description');
  const goto = page.getByTestId('broker-goto');
  await expect(goto).toBeVisible();
  expect((await goto.boundingBox())!.y).toBeLessThan(900);
});
