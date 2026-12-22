import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, openNarrow, sizesOf, checkFits } from './dashboard-fit';

// The form `beforeafter` of the dashboard: the strokes of the screen are the rows of the route of the block, nothing overflows at its three sizes,
// the hover names the object and a click leads to its page. Run on `tidy` (the demo replayed over 10 days: both periods have data).
// Nothing is assumed of the bench: the spec reads the answer of the real route and compares it with the screen.
const cluster = 'tidy';
const path = `/c/${cluster}/dashboard`;
const block = { form: 'beforeafter', object: 'topic', selection: { mode: 'top', n: 10, by: 'topic_rate' }, measure: 'topic_rate', window: '24h' };
type Row = { name: string; before: number | null; after: number | null; change: number | null };
type Served = { beforeafter?: { rows: Row[]; others: number } };

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, cluster);
});
test.afterEach(async ({ page }) => {
  await empty(page, cluster);
});

/** The answer of the route of the block, once the replay has produced something (or after the wait, an empty answer is the answer). */
async function served(page: Page, id: string): Promise<{ rows: Row[]; others: number }> {
  let got: Served = {};
  await expect
    .poll(
      async () => {
        got = (await (await page.request.get(`${base(cluster)}/blocks/${id}/data`)).json()) as Served;
        return (got.beforeafter?.rows ?? []).length;
      },
      { timeout: 60_000, intervals: [2000] },
    )
    .toBeGreaterThan(0)
    .catch(() => undefined);
  return { rows: got.beforeafter?.rows ?? [], others: got.beforeafter?.others ?? 0 };
}

test('a beforeafter block is drawn without overflow at its three sizes', async ({ page }) => {
  test.setTimeout(300_000);
  expect((await put(page, cluster, 'ba1', block)).ok()).toBe(true);
  await served(page, 'ba1');
  for (const s of await sizesOf(page, 'beforeafter')) {
    expect((await put(page, cluster, 'ba1', { ...block, ...s })).ok()).toBe(true);
    await openNarrow(page, path);
    const cell = cells(page).first();
    await expect(cell).toHaveCount(1);
    await expect(cell.getByTestId('dashboard-beforeafter')).toBeVisible({ timeout: 60_000 });
    await checkFits(cell, 'beforeafter', true, `${s.w}x${s.h}`);
  }
});

test('at the biggest size the strokes are the rows of the route and the foot counts the others', async ({ page }) => {
  const [, , max] = await sizesOf(page, 'beforeafter');
  expect((await put(page, cluster, 'ba2', { ...block, ...max })).ok()).toBe(true);
  const d = await served(page, 'ba2');
  await openNarrow(page, path);
  const cell = cells(page).first();
  await expect(cell.getByTestId('dashboard-beforeafter')).toBeVisible({ timeout: 60_000 });
  console.log(`beforeafter ${max.w}x${max.h}: route rows=${d.rows.length} others=${d.others}`);
  const rows = cell.getByTestId('beforeafter-row');
  if (d.rows.length === 0) {
    // Nothing to compare on the bench: the screen says so, like the route.
    await expect(cell.getByTestId('dashboard-empty-series')).toBeVisible();
    await expect(rows).toHaveCount(0);
    return;
  }
  const drawable = d.rows.filter((r) => r.after != null).map((r) => r.name);
  const names = (
    await cell.getByTestId('beforeafter-link').evaluateAll((els) => els.map((e) => decodeURIComponent((e.getAttribute('href') ?? '').split('/').pop() ?? '')))
  ) as string[];
  expect(names.length, 'at least one row').toBeGreaterThanOrEqual(1);
  expect(names.length).toBeLessThanOrEqual(drawable.length);
  // The screen keeps the first rows of the route (it sorts them by height, not by the order of the route).
  expect([...names].sort()).toEqual(drawable.slice(0, names.length).sort());
  const hidden = d.rows.length - names.length;
  const foot = (await cell.getByTestId('beforeafter-others').locator('title').textContent()) ?? '';
  expect(Number(/\d+/.exec(foot)?.[0]), `foot "${foot}": the others of the route plus the hidden rows`).toBe(d.others + hidden);
});

test('the hover names the object and the click leads to the page of its topic', async ({ page }) => {
  const [, , max] = await sizesOf(page, 'beforeafter');
  expect((await put(page, cluster, 'ba3', { ...block, ...max })).ok()).toBe(true);
  const d = await served(page, 'ba3');
  test.skip(d.rows.length === 0, 'the bench gives no row to point at (the empty state is checked by the previous test)');
  await openNarrow(page, path);
  const cell = cells(page).first();
  const row = cell.getByTestId('beforeafter-row').first();
  await expect(row).toBeVisible({ timeout: 60_000 });
  const link = row.getByTestId('beforeafter-link');
  const href = (await link.getAttribute('href')) as string;
  expect(href).toMatch(new RegExp(`^/c/${cluster}/t/.+`));
  const name = decodeURIComponent(href.split('/').pop() as string);
  await row.locator('text.name').hover();
  await expect(row.locator('title')).toContainText(name);
  await expect(link).toHaveAttribute('aria-label', new RegExp(name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')));
  await row.locator('text.name').click();
  await expect(page).toHaveURL(new RegExp(`${href.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}$`));
});
