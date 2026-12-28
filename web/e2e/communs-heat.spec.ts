import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { DELAY_STEPS, periodColumns } from '../src/lib/period';

// The pieces of the heatmaps shared by the lots of v28 (lot 1 bis, steps 1a and 1c). The calculations are pure and run outside the browser;
// the gap of a figure to its usual is read on the page of a consumer group whose usual is rewritten on the way.

test('the columns of each period: one table, the window cut in whole steps', () => {
  const table = ['1h', '6h', '24h', '7d', '15d'].map((w) => periodColumns(w));
  expect(table).toEqual([
    { cols: 12, step: 300 },
    { cols: 72, step: 300 },
    { cols: 96, step: 900 },
    { cols: 84, step: 7200 },
    { cols: 90, step: 14_400 },
  ]);
  // Each one covers its window.
  expect(table.map((c) => c.cols * c.step)).toEqual([3600, 21_600, 86_400, 604_800, 1_296_000]);
  // The default window of the screens is the 24 hours.
  expect(periodColumns(null)).toEqual({ cols: 96, step: 900 });
  expect(periodColumns('nope')).toEqual({ cols: 96, step: 900 });
});

test('the steps of a delay: 0, 1 minute, 5 minutes, 15 minutes and more', () => {
  expect([...DELAY_STEPS]).toEqual([0, 60, 300, 900]);
});

const REPLAY = 'kafka4-replay';

/** What the usual of what a consumer group reads says: `value` as usual, `now` over the last hour; the test changes it between two visits. */
const usual = { value: 10, now: 2600 };

async function routeUsual(page: Page) {
  await page.route(new RegExp(`/api/v1/clusters/${REPLAY}/groups/[^/?]+(\\?|$)`), async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    body.summary = { ...body.summary, usual: { ...body.summary?.usual, read: { ...usual, days: 7 } } };
    await route.fulfill({ response: r, json: body });
  });
}

const pillOf = async (page: Page) => {
  const { items } = (await (await page.request.get(`/api/v1/clusters/${REPLAY}/groups?limit=100`)).json()) as { items: { name: string; state: string }[] };
  await page.goto(`/c/${REPLAY}/g/${items.find((g) => g.state === 'Stable')!.name}`);
  return page.getByTestId('group-activity-usual').getByTestId('usual-dev');
};

test.describe('the gap to the usual past +900 %', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('+25 900 % is said « × 260 », in the pill and in its bubble, the percentage staying in data-pct', async ({ page }) => {
    test.setTimeout(120_000);
    Object.assign(usual, { value: 10, now: 2600 });
    await routeUsual(page);
    const pill = await pillOf(page);
    await expect(pill).toHaveText('× 260', { timeout: 60_000 });
    await expect(pill).toHaveAttribute('data-pct', '25900');
    await pill.hover();
    await expect(page.locator('.tip-bubble')).toContainText('× 260 par rapport à l’habitude');
    await expect(page.locator('.tip-bubble')).not.toContainText('%');
  });

  test('+900 % and +850 % stay percentages', async ({ page }) => {
    test.setTimeout(120_000);
    await routeUsual(page);
    Object.assign(usual, { value: 10, now: 100 });
    await expect(await pillOf(page)).toHaveText('+900 %', { timeout: 60_000 });
    Object.assign(usual, { value: 10, now: 95 });
    await expect(await pillOf(page)).toHaveText('+850 %', { timeout: 60_000 });
  });
});
