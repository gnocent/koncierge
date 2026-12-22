import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, openNarrow, sizesOf, checkFits } from './dashboard-fit';

// The form `horizon` of the dashboard: the rows of the screen are the rows of the route of the block (same objects, same order: the
// component draws the rows as the route gives them), nothing overflows at its three sizes, the hover reads the object and a click leads
// to its page. Run on `tidy` (the demo replayed over 10 days). Nothing is assumed of the bench: the spec reads the answer of the real route.
const cluster = 'tidy';
const path = `/c/${cluster}/dashboard`;
const block = { form: 'horizon', object: 'topic', selection: { mode: 'top', n: 10, by: 'topic_rate' }, measure: 'topic_rate', window: '24h' };
type Served = { horizon?: { rows: { name: string; values: (number | null)[] }[] } };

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
        return (got.horizon?.rows ?? []).filter((r) => r.values.some((v) => v != null && v !== 0)).length;
      },
      { timeout: 60_000, intervals: [2000] },
    )
    .toBeGreaterThan(0)
    .catch(() => undefined);
  return (got.horizon?.rows ?? []).map((r) => r.name);
}

test('a horizon block is drawn without overflow at its three sizes', async ({ page }) => {
  test.setTimeout(300_000);
  expect((await put(page, cluster, 'hz1', block)).ok()).toBe(true);
  await served(page, 'hz1');
  for (const s of await sizesOf(page, 'horizon')) {
    expect((await put(page, cluster, 'hz1', { ...block, ...s })).ok()).toBe(true);
    await openNarrow(page, path);
    const cell = cells(page).first();
    await expect(cell).toHaveCount(1);
    await expect(cell.getByTestId('dashboard-horizon')).toBeVisible({ timeout: 60_000 });
    await checkFits(cell, 'horizon', true, `${s.w}x${s.h}`);
  }
});

test('the rows of the screen are the rows of the route', async ({ page }) => {
  const [, , max] = await sizesOf(page, 'horizon');
  expect((await put(page, cluster, 'hz2', { ...block, ...max })).ok()).toBe(true);
  const names = await served(page, 'hz2');
  await openNarrow(page, path);
  const cell = cells(page).first();
  await expect(cell.getByTestId('dashboard-horizon')).toBeVisible({ timeout: 60_000 });
  console.log(`horizon ${max.w}x${max.h}: route rows=${names.length}`);
  const rows = cell.getByTestId('horizon-row');
  if (names.length === 0) {
    await expect(cell.getByTestId('dashboard-empty-series')).toBeVisible();
    await expect(rows).toHaveCount(0);
    return;
  }
  await expect(rows).toHaveCount(names.length);
  const drawn = await rows.evaluateAll((els) => els.map((e) => e.getAttribute('data-name') ?? ''));
  expect(drawn).toEqual(names);
  // each row is a link to the page of its topic
  const hrefs = await cell.getByTestId('horizon-link').evaluateAll((els) => els.map((e) => decodeURIComponent((e.getAttribute('href') ?? '').split('/').pop() ?? '')));
  expect(hrefs).toEqual(names);
  await expect(cell.getByTestId('horizon-legend')).toBeVisible();
});

test('the hover reads the object and the click leads to the page of its topic', async ({ page }) => {
  const [, , max] = await sizesOf(page, 'horizon');
  expect((await put(page, cluster, 'hz3', { ...block, ...max })).ok()).toBe(true);
  const names = await served(page, 'hz3');
  test.skip(names.length === 0, 'the bench gives no row to point at (the empty state is checked by the previous test)');
  await openNarrow(page, path);
  const cell = cells(page).first();
  const row = cell.getByTestId('horizon-row').first();
  await expect(row).toBeVisible({ timeout: 60_000 });
  const link = cell.getByTestId('horizon-link').first();
  const href = (await link.getAttribute('href')) as string;
  expect(href).toMatch(new RegExp(`^/c/${cluster}/t/.+`));
  const name = decodeURIComponent(href.split('/').pop() as string);
  expect(name).toBe(names[0]);
  await expect(cell.getByTestId('horizon-tip')).toHaveCount(0);
  await row.locator('rect.hit').hover();
  await expect(cell.getByTestId('horizon-tip')).toBeVisible();
  await expect(cell.getByTestId('horizon-tip')).toContainText(name);
  await row.locator('rect.hit').click();
  await expect(page).toHaveURL(new RegExp(`${href.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}$`));
});
