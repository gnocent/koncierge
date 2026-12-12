import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The page "Santé de Koncierge" at the two ends (v29, lot I1, figures 7a, 7e and 7f): all is well
// and the page stays short; a very long name is cut and whole in its bubble; past eight clusters the ones to look at come first.

test.beforeEach(() => {
  test.setTimeout(150_000);
});

test('7a: an account that reads clusters that are well sees the compact grid, the age alone', async ({ page }) => {
  await login(page, 'sain');
  await expect
    .poll(async () => (await (await page.request.get('/api/v1/koncierge/health')).json()).clusters.every((c: { cells: { source: string; state: string }[] }) => c.cells.filter((x) => x.source === 'offsets')[0]?.state === 'ok'), {
      timeout: 90_000,
    })
    .toBe(true);
  await page.goto('/koncierge/health');
  await expect(page.getByTestId('health-grid')).toHaveAttribute('data-compact', 'true');
  await expect(page.getByTestId('health-verdict')).toHaveAttribute('data-level', 'ok');
  // Nothing under the figures: no state word in the cells, the bubble gives the rest.
  await expect(page.getByTestId('health-cell-banc-metadata').locator('.cs')).toBeHidden();
  await expect(page.getByTestId('health-cell-banc-metadata')).toContainText(/\d+ s|\d+ min/);
});

test('7e: a very long name is cut in the column header and whole in its bubble; the grid keeps its width', async ({ page }) => {
  const long = 'Cluster de production du site principal, région nord, répliqué sur trois datacenters pour la reprise';
  await page.route(/\/api\/v1\/koncierge\/health$/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    body.clusters = body.clusters.map((c: { id: string }) => (c.id === 'banc' ? { ...c, name: long } : c));
    await route.fulfill({ response: res, json: body });
  });
  await login(page, 'sain');
  await page.goto('/koncierge/health');
  const name = page.getByTestId('health-col-banc').locator('b');
  await expect(name).toHaveText(long);
  expect(await name.evaluate((el) => el.scrollWidth > el.clientWidth)).toBe(true);
  await name.hover();
  await expect(page.locator('.tip-bubble')).toHaveText(long);
  // The page does not scroll sideways.
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
});

test('7f: past eight clusters the ones to look at come first, the others are cards, a filter and three blocks narrow them', async ({ page }) => {
  await login(page);
  // The cluster `closed` is never joined: a cluster to look at.
  await expect
    .poll(async () => (await (await page.request.get('/api/v1/koncierge/health')).json()).clusters.some((c: { id: string; level: string }) => c.id === 'closed' && c.level === 'bad'), { timeout: 90_000 })
    .toBe(true);
  await page.goto('/koncierge/health');
  await expect(page.getByTestId('health-wide')).toBeVisible();
  // The cluster to look at is a row of six sources; a cluster that is well is only a card.
  await expect(page.getByTestId('health-row-closed')).toBeVisible();
  await expect(page.getByTestId('health-watch').getByTestId('health-cell-closed-metadata')).toBeVisible();
  await expect(page.getByTestId('health-wall')).toBeVisible();
  const cards = await page.locator('[data-testid^="health-card-"]').count();
  expect(cards).toBeGreaterThan(3);
  // The filter by name.
  await page.getByTestId('health-filter').fill('closed');
  await expect(page.getByTestId('health-row-closed')).toBeVisible();
  await expect(page.locator('[data-testid^="health-card-"]')).toHaveCount(0);
  await page.getByTestId('health-filter').fill('');
  // The blocks: only the clusters that are in time, then only those to look at.
  await page.getByTestId('health-view-ok').click();
  await expect(page.getByTestId('health-row-closed')).toHaveCount(0);
  await page.getByTestId('health-view-look').click();
  await expect(page.getByTestId('health-row-closed')).toBeVisible();
  await expect(page.locator('[data-testid^="health-card-"]')).toHaveCount(0);
  // A card opens into its row.
  await page.getByTestId('health-view-all').click();
  await page.locator('[data-testid^="health-card-"]').first().click();
  expect(await page.locator('[data-testid^="health-card-"]').count()).toBe(cards - 1);
});
