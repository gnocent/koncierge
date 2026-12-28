import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, openNarrow, sizesOf, checkFits } from './dashboard-fit';

// The form `peaks` («peak hours») of the dashboard: the rows of the screen are the objects of the route of the block (drawn by the hour of
// their peak, so in another order), nothing overflows at its three sizes and the hover reads the object. Run on `tidy` (the demo replayed
// over 10 days). Nothing is assumed of the bench: the spec reads the answer of the real route.
const cluster = 'tidy';
const path = `/c/${cluster}/dashboard`;
const block = { form: 'peaks', object: 'topic', selection: { mode: 'top', n: 10, by: 'topic_rate' }, measure: 'topic_rate', window: '24h' };
type Served = { heat?: { rows: { name: string; cells: (number | null)[] }[] } };

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, cluster);
});
test.afterEach(async ({ page }) => {
  await empty(page, cluster);
});

/** The names of the rows of the route of the block, once the replay has produced something (or after the wait, an empty answer is the answer). */
async function served(page: Page, id: string): Promise<string[]> {
  let got: Served = {};
  await expect
    .poll(
      async () => {
        got = (await (await page.request.get(`${base(cluster)}/blocks/${id}/data`)).json()) as Served;
        return (got.heat?.rows ?? []).filter((r) => r.cells.some((v) => v != null && v !== 0)).length;
      },
      { timeout: 60_000, intervals: [2000] },
    )
    .toBeGreaterThan(0)
    .catch(() => undefined);
  return (got.heat?.rows ?? []).map((r) => r.name);
}

test('a peak hours block is drawn without overflow at its three sizes', async ({ page }) => {
  test.setTimeout(300_000);
  expect((await put(page, cluster, 'pk1', block)).ok()).toBe(true);
  await served(page, 'pk1');
  for (const s of await sizesOf(page, 'peaks')) {
    expect((await put(page, cluster, 'pk1', { ...block, ...s })).ok()).toBe(true);
    await openNarrow(page, path);
    const cell = cells(page).first();
    await expect(cell).toHaveCount(1);
    await expect(cell.getByTestId('dashboard-peaks')).toBeVisible({ timeout: 60_000 });
    await checkFits(cell, 'peaks', true, `${s.w}x${s.h}`);
  }
});

test('the rows of the screen are the objects of the route', async ({ page }) => {
  const [, , max] = await sizesOf(page, 'peaks');
  expect((await put(page, cluster, 'pk2', { ...block, ...max })).ok()).toBe(true);
  const names = await served(page, 'pk2');
  await openNarrow(page, path);
  const cell = cells(page).first();
  await expect(cell.getByTestId('dashboard-peaks')).toBeVisible({ timeout: 60_000 });
  console.log(`peaks ${max.w}x${max.h}: route rows=${names.length}`);
  const rows = cell.getByTestId('peaks-row');
  if (names.length === 0) {
    await expect(cell.getByTestId('dashboard-empty-series')).toBeVisible();
    await expect(rows).toHaveCount(0);
    return;
  }
  await expect(rows).toHaveCount(names.length);
  const drawn = await rows.evaluateAll((els) => els.map((e) => e.getAttribute('data-name') ?? ''));
  expect([...drawn].sort()).toEqual([...names].sort());
  // the key of the drawing; one peak at most a row, none on a row said to be stable
  await expect(cell.getByTestId('peaks-legend')).toBeVisible();
  for (let i = 0; i < names.length; i++) {
    const row = rows.nth(i);
    const value = (await row.getByTestId('peaks-value').textContent()) ?? '';
    await expect(row.locator('[data-testid=peaks-cell][data-peak]')).toHaveCount(/stable|—/.test(value) ? 0 : 1);
  }
});

test('the hover reads the object', async ({ page }) => {
  const [, , max] = await sizesOf(page, 'peaks');
  expect((await put(page, cluster, 'pk3', { ...block, ...max })).ok()).toBe(true);
  const names = await served(page, 'pk3');
  test.skip(names.length === 0, 'the bench gives no row to point at (the empty state is checked by the previous test)');
  await openNarrow(page, path);
  const row = cells(page).first().getByTestId('peaks-row').first();
  await expect(row).toBeVisible({ timeout: 60_000 });
  await expect(page.getByTestId('readout')).toBeHidden();
  await row.locator('rect.hit').hover();
  await expect(page.getByTestId('readout')).toBeVisible();
  await expect(page.getByTestId('readout')).toContainText((await row.getAttribute('data-name')) ?? '');
});
