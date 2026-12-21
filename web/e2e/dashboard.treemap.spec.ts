import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, drawing, openNarrow, sizesOf, sweep } from './dashboard-fit';

// The form `treemap` of the dashboard: drawn without overflow at its three sizes, families alone on a narrow block, the window said in the
// legend, a tile that leads to the page of its topic. The blocks are written by the real routes on the simulated cluster of the e2e server.
const block = { form: 'treemap', object: 'topic', selection: { mode: 'top', n: 12, by: 'topic_size' }, measure: 'topic_size', clusters: ['demo'], window: '7d' };
const path = '/c/demo/dashboard';
const family = (name: string) => (name.indexOf('.') > 0 ? name.slice(0, name.indexOf('.')) : name);

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, 'demo');
});
test.afterEach(async ({ page }) => {
  await empty(page, 'demo');
});

/** The topics the block serves, once the collection has some. */
async function served(page: Page, id: string): Promise<{ name: string; value?: number }[]> {
  let objects: { name: string; value?: number }[] = [];
  await expect
    .poll(
      async () => {
        const d = await (await page.request.get(`${base('demo')}/blocks/${id}/data`)).json();
        objects = d.objects ?? [];
        return objects.length;
      },
      { timeout: 90_000, intervals: [2000] },
    )
    .toBeGreaterThan(1);
  return objects;
}

test('a treemap of the topics is drawn without overflow at its three sizes', async ({ page }) => {
  test.setTimeout(300_000);
  expect((await put(page, 'demo', 't1', block)).ok()).toBe(true);
  await served(page, 't1');
  await sweep(page, 'treemap', 'demo', 't1', block, path, {
    each: async (cell) => {
      await expect(cell.getByTestId('treemap-tile').first()).toBeVisible({ timeout: 60_000 });
      await expect(cell.getByTestId('treemap-legend')).toBeVisible();
    },
  });
});

test('in 4 x 3 the tiles are families', async ({ page }) => {
  expect((await put(page, 'demo', 't2', { ...block, w: 4, h: 3 })).ok()).toBe(true);
  const measured = (await served(page, 't2')).filter((o) => (o.value ?? 0) > 0);
  await openNarrow(page, path);
  const cell = cells(page).first();
  await expect(drawing(cell, 'treemap')).toBeVisible();
  const tiles = cell.getByTestId('treemap-tile');
  await expect(tiles).toHaveCount(new Set(measured.map((o) => family(o.name))).size);
  expect(await cell.locator('[data-testid=treemap-tile]:not([data-kind=family], [data-kind=topic])').count()).toBe(0);
});

test('the legend names the window of the block', async ({ page }) => {
  expect((await put(page, 'demo', 't3', block)).ok()).toBe(true);
  await served(page, 't3');
  await openNarrow(page, path);
  const legend = cells(page).first().getByTestId('treemap-legend');
  await expect(legend).toBeVisible();
  await expect(legend).toContainText(/7 j|7 d/);
});

test('a tile leads to the page of its topic', async ({ page }) => {
  const [, , max] = await sizesOf(page, 'treemap');
  expect((await put(page, 'demo', 't4', { ...block, ...max })).ok()).toBe(true);
  await served(page, 't4');
  await openNarrow(page, path);
  // The first tile is the biggest topic: the smallest ones can have no surface to click.
  const link = cells(page).first().getByTestId('treemap-link').first();
  await expect(link).toHaveAttribute('href', /^\/c\/demo\/t\/.+/);
  const href = (await link.getAttribute('href')) as string;
  await link.click();
  await expect(page).toHaveURL(new RegExp(`${href.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}$`));
});
