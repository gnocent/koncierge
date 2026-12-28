import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The page "Santé de Koncierge" at the two ends (v29, lot I1, figures 7a, 7e and 7f): all is well
// and the lines say the age alone; a very long name is cut and whole in its title; past sixteen clusters the well ones stand in boxes.

test.beforeEach(() => {
  test.setTimeout(150_000);
});

test('7a: an account that reads clusters that are well sees the age alone in the cells', async ({ page }) => {
  await login(page, 'sain');
  await expect
    .poll(async () => (await (await page.request.get('/api/v1/koncierge/health')).json()).clusters.every((c: { cells: { source: string; state: string }[] }) => c.cells.filter((x) => x.source === 'offsets')[0]?.state === 'ok'), {
      timeout: 90_000,
    })
    .toBe(true);
  await page.goto('/koncierge/health');
  await expect(page.getByTestId('health-verdict')).toHaveAttribute('data-level', 'ok');
  // Nothing under the figures: no cause under the line, no state word in the cells, the label gives the rest.
  await expect(page.getByTestId('health-cell-banc-metadata')).toHaveText(/^\s*\d+\s?(s|min)\s*$/);
  await expect(page.getByTestId('health-row-banc')).not.toContainText(/muet|manque|échec/);
});

test('7e: a very long name is cut on its line and whole in its title; the page keeps its width', async ({ page }) => {
  const long = 'Cluster de production du site principal, région nord, répliqué sur trois datacenters pour la reprise';
  await page.route(/\/api\/v1\/koncierge\/health$/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    body.clusters = body.clusters.map((c: { id: string }) => (c.id === 'banc' ? { ...c, name: long } : c));
    await route.fulfill({ response: res, json: body });
  });
  await login(page, 'sain');
  await page.goto('/koncierge/health');
  const name = page.getByTestId('health-row-banc').locator('text.pick');
  await expect(name.locator('title')).toHaveText(`${long} (banc)`);
  // What is read on the line is cut.
  expect(await name.evaluate((el) => el.firstChild!.textContent)).toContain('…');
  // The page does not scroll sideways.
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
});

test('7f: past sixteen clusters the ones to look at keep a line, the others stand in boxes, a filter narrows both', async ({ page }) => {
  await login(page);
  // The cluster `closed` is never joined: a cluster to look at.
  await expect
    .poll(async () => (await (await page.request.get('/api/v1/koncierge/health')).json()).clusters.some((c: { id: string; level: string }) => c.id === 'closed' && c.level === 'bad'), { timeout: 90_000 })
    .toBe(true);
  // Twelve more clusters that are well, copies of one, to pass the crowd.
  await page.route(/\/api\/v1\/koncierge\/health$/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const first = body.clusters.find((c: { id: string }) => c.id === 'banc');
    const well = { ...first, level: 'ok', cells: first.cells.map((x: { level: string }) => ({ ...x, level: x.level === 'none' ? 'none' : 'ok' })) };
    body.clusters = [...body.clusters, ...Array.from({ length: 16 }, (_, i) => ({ ...well, id: `x${i}`, name: `Extra ${i}` }))];
    await route.fulfill({ response: res, json: body });
  });
  await page.goto('/koncierge/health');
  // The cluster to look at is a line of six sources; a cluster that is well may be only a box.
  await expect(page.getByTestId('health-row-closed')).toBeVisible();
  await expect(page.getByTestId('health-cell-closed-metadata')).toBeVisible();
  const boxes = page.locator('[data-testid^="health-card-"]');
  await expect(boxes.first()).toBeVisible();
  expect(await boxes.count()).toBeGreaterThan(3);
  // The filter by name.
  await page.getByTestId('health-filter').fill('closed');
  await expect(page.getByTestId('health-row-closed')).toBeVisible();
  await expect(boxes).toHaveCount(0);
  await page.getByTestId('health-filter').fill('');
  // A box opens its cluster in the column.
  const id = (await boxes.first().getAttribute('data-testid'))!.replace('health-card-', '');
  await boxes.first().click();
  await expect(page).toHaveURL(new RegExp(`cluster=${id}$`));
  await expect(page.getByTestId('health-detail')).toBeVisible();
});
