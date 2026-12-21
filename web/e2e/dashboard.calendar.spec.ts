import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, openNarrow, sizesOf, sweep } from './dashboard-fit';

// The form `calendar` of the dashboard: a row per day, a cell per hour, drawn without overflow at its three sizes, as many rows as the days the
// block serves (the row of today only has the hours gone by, so nothing here reads the clock), a bubble with the day, the hour and a value at
// the hover, a click that opens the topic. The blocks are written by the real routes.
const block = { form: 'calendar', object: 'topic', selection: { mode: 'names', names: ['orders'] }, measure: 'topic_size', window: '7d', clusters: ['demo'] };
const path = '/c/demo/dashboard';

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, 'demo');
});
test.afterEach(async ({ page }) => {
  await empty(page, 'demo');
});

/** The days the block serves, once the collection has measured at least one hour. */
async function served(page: Page, id: string): Promise<string[]> {
  let days: string[] = [];
  await expect
    .poll(
      async () => {
        const d = await (await page.request.get(`${base('demo')}/blocks/${id}/data`)).json();
        days = d.calendar?.days ?? [];
        return (d.calendar?.hours ?? []).flat().filter((v: number | null) => v !== null && v !== undefined).length;
      },
      { timeout: 90_000, intervals: [2000] },
    )
    .toBeGreaterThan(0);
  return days;
}

test('the calendar of a topic is drawn without overflow at its three sizes, one row per day', async ({ page }) => {
  test.setTimeout(300_000);
  expect((await put(page, 'demo', 'ca-orders', block)).ok()).toBe(true);
  const days = await served(page, 'ca-orders');
  expect(days.length).toBeGreaterThan(0);
  await sweep(page, 'calendar', 'demo', 'ca-orders', block, path, {
    each: async (cell) => {
      await expect(cell.getByTestId('dashboard-calendar-empty')).toHaveCount(0);
      const rows = await cell.getByTestId('dashboard-calendar-cell').evaluateAll((l) => new Set(l.map((e) => e.getAttribute('data-row'))).size);
      expect(rows, 'a row per day of the data').toBe(days.length);
      await expect(cell.getByTestId('dashboard-calendar-min')).toBeVisible();
      await expect(cell.getByTestId('dashboard-calendar-max')).toBeVisible();
    },
  });
});

test('the hover of a cell gives its day, its hour and its value', async ({ page }) => {
  const [, def] = await sizesOf(page, 'calendar');
  expect((await put(page, 'demo', 'ca2', { ...block, ...def })).ok()).toBe(true);
  await served(page, 'ca2');
  await openNarrow(page, path);
  const cell = cells(page).first().locator('[data-testid=dashboard-calendar-cell]:not([data-none])').first();
  await cell.hover();
  const tip = page.locator('#tip-bubble');
  await expect(tip).toBeVisible();
  await expect(tip).toHaveText(/^\S.*\S · .*\d.* · \S.*\d.*$/);
});

test('a click on the cells opens the page of the topic', async ({ page }) => {
  const [, def] = await sizesOf(page, 'calendar');
  expect((await put(page, 'demo', 'ca3', { ...block, ...def })).ok()).toBe(true);
  await served(page, 'ca3');
  await openNarrow(page, path);
  const link = cells(page).first().getByTestId('dashboard-calendar-link');
  await expect(link).toHaveAttribute('href', '/c/demo/t/orders');
  await cells(page).first().locator('[data-testid=dashboard-calendar-cell]:not([data-none])').first().click();
  await expect(page).toHaveURL(/\/c\/demo\/t\/orders/);
});
