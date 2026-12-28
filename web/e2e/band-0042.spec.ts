import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The bands of indicators (0.42, criterion 6, on the screens of 0.59): no figure of the head is cut at 1280 px, the head of a broker
// holds in 120 px, and the ways out of the Description of a broker are in the first screen at 1440 x 900. Boxes only: no time, no order.
test.beforeEach(async ({ page }) => {
  await login(page);
});

test('1280 x 800: no figure of the head of a broker is cut, nor of a topic', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  for (const [url, band] of [['/c/demo/b/1?tab=description', 'broker-description-top'], ['/c/demo/b/1?tab=summary', 'through-top'], ['/c/demo/t/orders', '']]) {
    await page.goto(url);
    const strip = band ? page.getByTestId(band) : page.locator('[data-testid^="topic-"][data-testid$="-top"]').first();
    await expect(strip).toBeVisible();
    const cut = await strip.locator('.figure').evaluateAll((els) => els.filter((e) => e.scrollWidth > e.clientWidth + 1).map((e) => e.textContent));
    expect(await strip.locator('.figure').count(), `${url}: figures`).toBeGreaterThan(1);
    expect(cut, `${url}: cut figures`).toEqual([]);
  }
});

test('the head of a broker is at most 120 px high at 1280 x 800 and 1440 x 900', async ({ page }) => {
  for (const [w, h] of [[1280, 800], [1440, 900]]) {
    await page.setViewportSize({ width: w, height: h });
    for (const [url, band] of [['/c/demo/b/1?tab=description', 'broker-description-top'], ['/c/demo/b/1?tab=summary', 'through-top']]) {
      await page.goto(url);
      await expect(page.getByTestId(band)).toBeVisible();
      const box = (await page.getByTestId(band).boundingBox())!;
      expect(box.height, `${w}x${h} ${url}`).toBeLessThanOrEqual(120);
    }
  }
});

test('1440 x 900: the ways out of the Description of a broker start above 900 px', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/c/demo/b/1?tab=description');
  const way = page.getByTestId('broker-to-topology');
  await expect(way).toBeVisible();
  expect((await way.boundingBox())!.y).toBeLessThan(900);
});
