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
