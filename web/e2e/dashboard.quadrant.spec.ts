import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, openNarrow, sizesOf, checkFits } from './dashboard-fit';

// The form `quadrant` of the dashboard: the points of the screen are the points of the route of the block (same names, as a set), nothing
// overflows at its three sizes, the hover (the <title> of a point) names the object and a click leads to its page. Run on `demo`.
// Nothing is assumed of the bench: the spec reads the answer of the real route and compares it with the screen.
const cluster = 'demo';
const path = `/c/${cluster}/dashboard`;
const block = { form: 'quadrant', object: 'topic', selection: { mode: 'top', n: 10, by: 'topic_rate' }, measure: 'topic_rate', measure_y: 'topic_size', window: 'now' };
type Served = { quadrant?: { points: { name: string; x: number | null; y: number | null }[] } };

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, cluster);
});
test.afterEach(async ({ page }) => {
  await empty(page, cluster);
});

/** The names of the points of the route of the block, once the bench has produced some (or after the wait, an empty answer is the answer). */
async function served(page: Page, id: string): Promise<string[]> {
  let got: Served = {};
  await expect
    .poll(
      async () => {
        got = (await (await page.request.get(`${base(cluster)}/blocks/${id}/data`)).json()) as Served;
        return (got.quadrant?.points ?? []).filter((p) => p.x != null && p.y != null).length;
      },
      { timeout: 60_000, intervals: [2000] },
    )
    .toBeGreaterThan(0)
    .catch(() => undefined);
  return (got.quadrant?.points ?? []).filter((p) => p.x != null && p.y != null).map((p) => p.name);
}

test('a quadrant block is drawn without overflow at its three sizes', async ({ page }) => {
  test.setTimeout(300_000);
  expect((await put(page, cluster, 'qd1', block)).ok()).toBe(true);
  await served(page, 'qd1');
  for (const s of await sizesOf(page, 'quadrant')) {
    expect((await put(page, cluster, 'qd1', { ...block, ...s })).ok()).toBe(true);
    await openNarrow(page, path);
    const cell = cells(page).first();
    await expect(cell).toHaveCount(1);
    await expect(cell.getByTestId('dashboard-quadrant')).toBeVisible({ timeout: 60_000 });
    await checkFits(cell, 'quadrant', true, `${s.w}x${s.h}`);
  }
});

test('the points of the screen are the points of the route', async ({ page }) => {
  const [, , max] = await sizesOf(page, 'quadrant');
  expect((await put(page, cluster, 'qd2', { ...block, ...max })).ok()).toBe(true);
  const names = await served(page, 'qd2');
  await openNarrow(page, path);
  const cell = cells(page).first();
  await expect(cell.getByTestId('dashboard-quadrant')).toBeVisible({ timeout: 60_000 });
  console.log(`quadrant ${max.w}x${max.h}: route points=${names.length}`);
  const points = cell.getByTestId('quadrant-point');
  if (names.length === 0) {
    await expect(cell.getByTestId('dashboard-empty-series')).toBeVisible();
    await expect(points).toHaveCount(0);
    return;
  }
  await expect(points).toHaveCount(names.length);
  const drawn = await points.evaluateAll((els) => els.map((e) => e.getAttribute('data-name') ?? ''));
  expect(new Set(drawn)).toEqual(new Set(names));
  // each point is a link to the page of its topic
  const links = cell.getByTestId('quadrant-link');
  await expect(links).toHaveCount(names.length);
  const hrefs = await links.evaluateAll((els) => els.map((e) => decodeURIComponent((e.getAttribute('href') ?? '').split('/').pop() ?? '')));
  expect(new Set(hrefs)).toEqual(new Set(names));
  // the medians cut the plane
  await expect(cell.getByTestId('quadrant-median-x')).toHaveCount(1);
  await expect(cell.getByTestId('quadrant-median-y')).toHaveCount(1);
});

test('the hover names the object and the click leads to the page of its topic', async ({ page }) => {
  const [, , max] = await sizesOf(page, 'quadrant');
  expect((await put(page, cluster, 'qd3', { ...block, ...max })).ok()).toBe(true);
  const names = await served(page, 'qd3');
  test.skip(names.length === 0, 'the bench gives no point to aim at (the empty state is checked by the previous test)');
  await openNarrow(page, path);
  const cell = cells(page).first();
  const point = cell.getByTestId('quadrant-point').first();
  await expect(point).toBeVisible({ timeout: 60_000 });
  const name = (await point.getAttribute('data-name')) as string;
  expect(names).toContain(name);
  // the hover is the <title> of the point: « name · x · y »
  expect(await point.locator('title').first().textContent()).toContain(name);
  const link = point.getByTestId('quadrant-link');
  const href = (await link.getAttribute('href')) as string;
  expect(href).toBe(`/c/${cluster}/t/${encodeURIComponent(name)}`);
  await link.click();
  await expect(page).toHaveURL(new RegExp(`${href.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}$`));
});
