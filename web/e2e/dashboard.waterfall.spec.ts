import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, openNarrow, sizesOf, checkFits } from './dashboard-fit';

// The form `waterfall` of the dashboard: the steps of the screen are the steps of the route of the block (same names, as a set, plus one
// « others » step when the route counts some), the total is said, nothing overflows at its three sizes. Run on `tidy` (the demo replayed over
// 10 days: the first and the last hour of the window have data). When the route gives no start or end, the empty state is the answer.
const cluster = 'tidy';
const path = `/c/${cluster}/dashboard`;
const block = { form: 'waterfall', object: 'cluster', selection: { mode: 'names', names: [cluster] }, measure: 'cluster_size', window: '24h' };
type Wf = { start: number | null; end: number | null; steps: { name: string; delta: number }[]; others?: number };

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, cluster);
});
test.afterEach(async ({ page }) => {
  await empty(page, cluster);
});

/** The waterfall of the route of the block, once the replay has produced something (or after the wait, the answer as it is). */
async function served(page: Page, id: string): Promise<Wf> {
  let got: { waterfall?: Wf } = {};
  await expect
    .poll(
      async () => {
        got = (await (await page.request.get(`${base(cluster)}/blocks/${id}/data`)).json()) as { waterfall?: Wf };
        return got.waterfall?.start != null && got.waterfall?.end != null ? (got.waterfall.steps ?? []).length : 0;
      },
      { timeout: 60_000, intervals: [2000] },
    )
    .toBeGreaterThan(0)
    .catch(() => undefined);
  return got.waterfall ?? { start: null, end: null, steps: [] };
}

test('a waterfall block is drawn without overflow at its three sizes', async ({ page }) => {
  test.setTimeout(300_000);
  expect((await put(page, cluster, 'wf1', block)).ok()).toBe(true);
  await served(page, 'wf1');
  for (const s of await sizesOf(page, 'waterfall')) {
    expect((await put(page, cluster, 'wf1', { ...block, ...s })).ok()).toBe(true);
    await openNarrow(page, path);
    const cell = cells(page).first();
    await expect(cell).toHaveCount(1);
    await expect(cell.getByTestId('dashboard-waterfall')).toBeVisible({ timeout: 60_000 });
    await checkFits(cell, 'waterfall', true, `${s.w}x${s.h}`);
  }
});

test('the steps of the screen are the steps of the route', async ({ page }) => {
  const [, , max] = await sizesOf(page, 'waterfall');
  expect((await put(page, cluster, 'wf2', { ...block, ...max })).ok()).toBe(true);
  const wf = await served(page, 'wf2');
  await openNarrow(page, path);
  const cell = cells(page).first();
  await expect(cell.getByTestId('dashboard-waterfall')).toBeVisible({ timeout: 60_000 });
  const others = (wf.others ?? 0) > 0;
  console.log(`waterfall ${max.w}x${max.h}: start=${wf.start} end=${wf.end} steps=${wf.steps.length} others=${wf.others ?? 0}`);
  if (wf.start == null || wf.end == null) {
    await expect(cell.getByTestId('dashboard-empty-series')).toBeVisible();
    await expect(cell.getByTestId('waterfall-bar')).toHaveCount(0);
    return;
  }
  await expect(cell.getByTestId('waterfall-total')).toBeVisible();
  // two totals (the start and the end), then one bar per step and one for the others
  await expect(cell.locator('[data-testid="waterfall-bar"][data-kind="total"]')).toHaveCount(2);
  const moves = cell.locator('[data-testid="waterfall-bar"][data-kind="up"], [data-testid="waterfall-bar"][data-kind="down"]');
  await expect(moves).toHaveCount(wf.steps.length + (others ? 1 : 0));
  // each step carries its direction: up when its delta is not negative
  const kinds = await moves.evaluateAll((els) => els.map((e) => e.getAttribute('data-kind')));
  expect(kinds.slice(0, wf.steps.length)).toEqual(wf.steps.map((s) => (s.delta >= 0 ? 'up' : 'down')));
  // the named steps are links to the page of their object
  const linked = await cell.getByTestId('waterfall-link').evaluateAll((els) => els.map((e) => e.getAttribute('data-name') ?? ''));
  expect(new Set(linked)).toEqual(new Set(wf.steps.map((s) => s.name)));
});

test('the hover of a step reads its name', async ({ page }) => {
  const [, , max] = await sizesOf(page, 'waterfall');
  expect((await put(page, cluster, 'wf3', { ...block, ...max })).ok()).toBe(true);
  const wf = await served(page, 'wf3');
  test.skip(wf.start == null || wf.end == null || wf.steps.length === 0, 'the bench gives no step to aim at (the empty state is checked by the previous test)');
  await openNarrow(page, path);
  const cell = cells(page).first();
  const bar = cell.locator('[data-testid="waterfall-bar"][data-kind="up"], [data-testid="waterfall-bar"][data-kind="down"]').first();
  await expect(bar).toBeVisible({ timeout: 60_000 });
  await expect(cell.getByTestId('waterfall-tip')).toHaveCount(0);
  await bar.hover();
  await expect(cell.getByTestId('waterfall-tip')).toBeVisible();
  await expect(cell.getByTestId('waterfall-tip')).toContainText((await bar.getAttribute('data-name')) as string);
});
