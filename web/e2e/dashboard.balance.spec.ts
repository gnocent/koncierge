import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, openNarrow, sizesOf, sweep } from './dashboard-fit';

// The form `balance` of the dashboard: one dot per broker the route of the block serves, drawn without overflow at its three sizes,
// a title on each dot, a dot that leads to the page of its broker. The blocks are written by the real routes on the simulated cluster.
const block = { form: 'balance', object: 'broker', selection: { mode: 'all' }, measure: 'broker_in', clusters: ['demo'], window: 'now' };
const path = '/c/demo/dashboard';

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, 'demo');
});
test.afterEach(async ({ page }) => {
  await empty(page, 'demo');
});

/** The brokers the route of the block serves, once the collection has some. */
async function served(page: Page, id: string): Promise<number[]> {
  let ids: number[] = [];
  await expect
    .poll(
      async () => {
        const d = await (await page.request.get(`${base('demo')}/blocks/${id}/data`)).json();
        ids = (d.balance?.racks ?? []).flatMap((r: { brokers: { id: number }[] }) => r.brokers.map((b) => b.id));
        return ids.length;
      },
      { timeout: 90_000, intervals: [2000] },
    )
    .toBeGreaterThan(0);
  return ids;
}

test('a balance of the brokers is drawn without overflow at its three sizes, one dot per broker', async ({ page }) => {
  test.setTimeout(300_000);
  expect((await put(page, 'demo', 'b1', block)).ok()).toBe(true);
  const ids = await served(page, 'b1');
  await sweep(page, 'balance', 'demo', 'b1', block, path, {
    each: async (cell) => {
      await expect(cell.getByTestId('balance-bar').first()).toBeVisible({ timeout: 60_000 });
      await expect(cell.getByTestId('balance-bar')).toHaveCount(ids.length);
    },
  });
});

test('a dot has a title that names its broker, and leads to its page', async ({ page }) => {
  const [, , max] = await sizesOf(page, 'balance');
  expect((await put(page, 'demo', 'b2', { ...block, ...max })).ok()).toBe(true);
  await served(page, 'b2');
  await openNarrow(page, path);
  const cell = cells(page).first();
  const link = cell.getByTestId('balance-link').first();
  await expect(link).toBeVisible({ timeout: 60_000 });
  const bar = link.getByTestId('balance-bar');
  const id = (await bar.getAttribute('data-broker')) as string;
  await link.hover();
  const title = (await bar.locator('title').textContent()) ?? '';
  expect(title).toContain('Broker');
  expect(title).toContain(id);
  await expect(link).toHaveAttribute('href', new RegExp(`^/c/demo/b/${id}$`));
  await link.click();
  await expect(page).toHaveURL(new RegExp(`/c/demo/b/${id}$`));
});
