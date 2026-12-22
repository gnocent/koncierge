import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, openNarrow, sizesOf, sweep } from './dashboard-fit';

// The form `partitions` of the dashboard: a bar per partition of one topic of the simulator, drawn without overflow at its three sizes,
// as many bars as the partitions the block serves, a bubble with the partition and its size at the hover, a click that opens the topic.
// The blocks are written by the real routes.
const block = { form: 'partitions', object: 'topic', selection: { mode: 'names', names: ['orders'] }, window: 'now', clusters: ['demo'] };
const path = '/c/demo/dashboard';

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, 'demo');
});
test.afterEach(async ({ page }) => {
  await empty(page, 'demo');
});

type Part = { id: number; bytes: number; under: boolean };
/** The partitions the block serves, once the collection has some. */
async function served(page: Page, id: string): Promise<Part[]> {
  let parts: Part[] = [];
  await expect
    .poll(
      async () => {
        const d = await (await page.request.get(`${base('demo')}/blocks/${id}/data`)).json();
        parts = d.partitions?.parts ?? [];
        return parts.length;
      },
      { timeout: 90_000, intervals: [2000] },
    )
    .toBeGreaterThan(0);
  return parts;
}

test('the partitions of a topic are drawn without overflow at their three sizes, one bar per partition', async ({ page }) => {
  test.setTimeout(300_000);
  expect((await put(page, 'demo', 'pa-orders', block)).ok()).toBe(true);
  const parts = await served(page, 'pa-orders');
  await sweep(page, 'partitions', 'demo', 'pa-orders', block, path, {
    each: async (cell) => {
      await expect(cell.getByTestId('dashboard-partitions-bar')).toHaveCount(parts.length);
      await expect(cell.getByTestId('dashboard-partitions-summary')).toBeVisible();
    },
  });
});

test('the hover of a bar gives its partition and its size', async ({ page }) => {
  const [, def] = await sizesOf(page, 'partitions');
  expect((await put(page, 'demo', 'pa2', { ...block, ...def })).ok()).toBe(true);
  const parts = await served(page, 'pa2');
  await openNarrow(page, path);
  const bar = cells(page).first().getByTestId('dashboard-partitions-bar').first();
  await expect(bar).toHaveAttribute('data-id', String(parts[0].id));
  await bar.hover();
  await expect(page.locator('#tip-bubble')).toContainText(new RegExp(`^.*${parts[0].id}.* · \\S+ .*· .+`));
  await expect(page.locator('#tip-bubble')).toBeVisible();
});

test('a click on the bars opens the page of the topic', async ({ page }) => {
  const [, def] = await sizesOf(page, 'partitions');
  expect((await put(page, 'demo', 'pa3', { ...block, ...def })).ok()).toBe(true);
  await served(page, 'pa3');
  await openNarrow(page, path);
  const link = cells(page).first().getByTestId('dashboard-partitions-link');
  await expect(link).toHaveAttribute('href', '/c/demo/t/orders');
  await cells(page).first().getByTestId('dashboard-partitions-bar').first().click();
  await expect(page).toHaveURL(/\/c\/demo\/t\/orders/);
});

// The partitions over time (map of heat: a row per partition or range, a column per step), on `tidy`, the demo replayed over 240 h.
// What the screen draws is compared to what the route serves, never to a value written here.
const timed = { form: 'partitions', object: 'topic', selection: { mode: 'names', names: ['orders'] }, measure: 'topic_size', window: '72h', clusters: ['tidy'] };
const tpath = '/c/tidy/dashboard';
type Timed = { ranges: { first: number; last: number }[]; values: (number | null)[][] };
const hasValues = (tm?: Timed) => (tm?.values ?? []).some((r) => r.some((v) => v !== null));

/** The `time` the route serves for the block, once the replay has some. */
async function timeServed(page: Page, id: string): Promise<Timed> {
  let tm: Timed | undefined;
  await expect
    .poll(
      async () => {
        const d = await (await page.request.get(`${base('tidy')}/blocks/${id}/data`)).json();
        tm = d.partitions?.time;
        return hasValues(tm);
      },
      { timeout: 90_000, intervals: [2000] },
    )
    .toBe(true);
  return tm as Timed;
}

test.describe('over time', () => {
  test.beforeEach(async ({ page }) => {
    await empty(page, 'tidy');
  });
  test.afterEach(async ({ page }) => {
    await empty(page, 'tidy');
  });

  test('the size of a topic over 72 h: the rows and the filled cells of the screen are those of the route', async ({ page }) => {
    const [, def] = await sizesOf(page, 'partitions');
    expect((await put(page, 'tidy', 'pt1', { ...timed, ...def })).ok()).toBe(true);
    const tm = await timeServed(page, 'pt1');
    await openNarrow(page, tpath);
    const map = cells(page).first().getByTestId('partitions-time');
    await expect(map).toBeVisible();
    const rows = map.getByTestId('partitions-time-row');
    await expect(rows).toHaveCount(tm.ranges.length);
    for (const [i, r] of tm.ranges.entries()) {
      await expect(rows.nth(i)).toHaveAttribute('data-first', String(r.first));
      await expect(rows.nth(i)).toHaveAttribute('data-last', String(r.last));
    }
    const filled = tm.values.flat().filter((v) => v !== null).length;
    await expect(map.getByTestId('partitions-time-cell')).toHaveCount(tm.values.flat().length);
    await expect(map.locator('[data-testid="partitions-time-cell"]:not([data-v=""])')).toHaveCount(filled);
  });

  test('the map is drawn without overflow at the three sizes, with no legend at the small one', async ({ page }) => {
    test.setTimeout(300_000);
    expect((await put(page, 'tidy', 'pt2', timed)).ok()).toBe(true);
    await timeServed(page, 'pt2');
    await sweep(page, 'partitions', 'tidy', 'pt2', timed, tpath, {
      each: async (cell) => {
        const map = cell.getByTestId('partitions-time');
        await expect(map).toBeVisible();
        const box = await map.boundingBox();
        expect(box).not.toBeNull();
        const small = box!.width < 240 || box!.height < 130;
        await expect(cell.getByTestId('partitions-time-legend')).toHaveCount(small ? 0 : box!.height >= 150 ? 1 : 0);
      },
    });
  });

  test('the hover of a filled cell gives its partition and an hour', async ({ page }) => {
    const [, def] = await sizesOf(page, 'partitions');
    expect((await put(page, 'tidy', 'pt3', { ...timed, ...def })).ok()).toBe(true);
    await timeServed(page, 'pt3');
    await openNarrow(page, tpath);
    const cell = cells(page).first().locator('[data-testid="partitions-time-cell"]:not([data-v=""])').first();
    await expect(cell).toBeVisible();
    await cell.hover();
    await expect(page.locator('#tip-bubble')).toBeVisible();
    await expect(page.locator('#tip-bubble')).toContainText(/p\d+/);
    await expect(page.locator('#tip-bubble')).toContainText(/\d{1,2}[:h]\d{2}/);
  });
});
