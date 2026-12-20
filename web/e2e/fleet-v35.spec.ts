import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The home of the fleet in v35: the four views and the address, the band and its strip (at the top of every view), Control and
// Topology (panel by horizon, legend, miniature), the open cluster, the mesh. Every check is on a named cluster of serve.sh.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const view = (page: Page, v: string) => page.getByTestId(`fleet-view-${v}`);

test('the address chooses the view: Control by default (as=synthese too), one view for each « as »; the band is in every view', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByTestId('fleet-syn-band')).toBeVisible();
  await expect(page.locator('.grid.controle')).toBeVisible();
  await expect(view(page, 'synthese')).toHaveCount(0);
  const expected: [string, string][] = [['synthese', '.grid.controle'], ['controle', '.grid.controle'], ['topologie', '.grid.topologie'], ['table', '[data-testid="fleet-table"]'], ['full', '.grid.full']];
  for (const [as, sel] of expected) {
    await page.goto(`/?as=${as}`);
    await expect(page.locator(sel).first()).toBeVisible();
    await expect(page.getByTestId('fleet-syn-band')).toBeVisible();
  }
});

test('the page keeps its order in every view: the bar first under the title, then the band, then the grid; nothing moves when the view changes', async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  const ys: Record<string, number[]> = {};
  for (const as of ['controle', 'topologie', 'dense', 'table']) {
    await page.goto(as === 'dense' ? '/?dense=1' : `/?as=${as}`);
    await expect(page.getByTestId('fleet-syn-band')).toBeVisible();
    const y = async (id: string) => (await page.getByTestId(id).first().boundingBox())!.y;
    const body = as === 'table' ? 'fleet-table' : 'fleet-grid';
    await expect(page.getByTestId(body)).toBeVisible();
    const [bar, band, grid] = [await y('fleet-bar'), await y('fleet-syn-band'), await y(body)];
    expect(bar, `bar above the band (${as})`).toBeLessThan(band);
    expect(band, `band above the grid (${as})`).toBeLessThan(grid);
    ys[as] = [bar, band];
    await expect(page.getByTestId('fleet-summary')).toHaveCount(0); // the row of six indicators is gone
  }
  for (const as of ['topologie', 'dense', 'table']) {
    expect(Math.abs(ys[as][0] - ys.controle[0]), `bar at the same place (${as})`).toBeLessThanOrEqual(1);
    expect(Math.abs(ys[as][1] - ys.controle[1]), `band at the same place (${as})`).toBeLessThanOrEqual(1);
  }
});

test('Lines: two blocks a row at most, one under about 1100 px, and the curves of a block have a readable width', async ({ page }) => {
  test.setTimeout(120_000);
  const cols = async () => page.locator('.grid.dense').evaluate((g) => getComputedStyle(g).gridTemplateColumns.split(' ').length);
  await page.setViewportSize({ width: 2560, height: 1400 });
  await page.goto('/?dense=1');
  await expect(page.locator('.grid.dense')).toBeVisible();
  expect(await cols()).toBe(2);
  await page.setViewportSize({ width: 1280, height: 900 });
  expect(await cols()).toBe(1);
  await page.setViewportSize({ width: 1600, height: 1000 });
  const curve = page.locator('[data-testid^="fleet-row-spark-"]').first();
  await expect(curve).toBeVisible({ timeout: 60_000 });
  const box = await curve.boundingBox();
  expect(box!.width, 'a curve of a row is wide enough to read').toBeGreaterThanOrEqual(40);
});

test('the buttons of the views change the view and the address, and a reload keeps the view', async ({ page }) => {
  await page.goto('/');
  await expect(view(page, 'controle')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('.grid.controle')).toBeVisible();
  await view(page, 'topologie').click();
  await expect(page).toHaveURL(/as=topologie/);
  await expect(page.locator('.grid.topologie')).toBeVisible();
  await page.reload();
  await expect(page.locator('.grid.topologie')).toBeVisible();
  await expect(view(page, 'topologie')).toHaveAttribute('aria-pressed', 'true');
  await view(page, 'controle').click();
  await expect(page).not.toHaveURL(/as=/);
  await expect(page.locator('.grid.controle')).toBeVisible();
  await expect(page.getByTestId('fleet-syn-band')).toBeVisible();
});

test('the band with its counters, and Control: a tile for each cluster', async ({ page }) => {
  await page.goto('/');
  const band = page.getByTestId('fleet-syn-band');
  await expect(band).toBeVisible();
  await expect(band.getByTestId('fleet-summary-sentence')).not.toBeEmpty();
  for (const k of ['severe', 'warn', 'info', 'upcoming', 'unreachable']) {
    await expect(band.getByTestId(`fleet-sum-${k}`).locator('.valeur')).toHaveText(/^\d+$/);
  }
  // the clusters of the simulator that the other specs name: each has its tile, and the lost one says it
  for (const id of ['banc', 'perdu', 'flotte']) await expect(page.locator(`[data-testid="fleet-ctl-tile"][data-cluster="${id}"]`)).toBeVisible();
  await expect(page.locator('[data-testid="fleet-ctl-tile"][data-cluster="perdu"]')).toHaveAttribute('data-state', 'unreachable', { timeout: 60_000 });
  const tiles = await page.getByTestId('fleet-ctl-tile').count();
  const ids = await page.getByTestId('fleet-ctl-tile').evaluateAll((els) => els.map((e) => e.getAttribute('data-cluster')));
  expect(new Set(ids).size).toBe(tiles);
});

test('the strip: 24 h by default, 7 d goes in the address and stays after a reload', async ({ page }) => {
  await page.goto('/');
  const h24 = page.getByTestId('fleet-strip-span-24h');
  const d7 = page.getByTestId('fleet-strip-span-7d');
  await expect(page.getByTestId('fleet-strip')).toBeVisible();
  await expect(h24).toHaveAttribute('aria-pressed', 'true');
  await expect(d7).toHaveAttribute('aria-pressed', 'false');
  await d7.click();
  await expect(page).toHaveURL(/span=7d/);
  await expect(d7).toHaveAttribute('aria-pressed', 'true');
  await page.reload();
  await expect(page).toHaveURL(/span=7d/);
  await expect(page.getByTestId('fleet-strip-span-7d')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('fleet-strip-row').first()).toBeVisible();
  await page.getByTestId('fleet-strip-span-24h').click();
  await expect(page).not.toHaveURL(/span=/);
});

test('Control and Topology: the panel by horizon, the tiles, the legend of the topology', async ({ page }) => {
  await page.goto('/?as=controle');
  const horizon = page.getByTestId('fleet-horizon');
  await expect(horizon).toBeVisible();
  // the simulator holds a cluster not reached: the now group is there, and each group that shows names its horizon
  await expect(page.getByTestId('fleet-horizon-now')).toBeVisible({ timeout: 60_000 });
  for (const h of ['now', 'soon', 'watch']) {
    const g = page.getByTestId(`fleet-horizon-${h}`);
    if ((await g.count()) > 0) await expect(g.locator('h3 .t')).not.toBeEmpty();
  }
  await expect(page.locator('[data-testid="fleet-ctl-tile"][data-cluster="banc"]')).toBeVisible();
  await expect(page.getByTestId('fleet-topo-legend')).toHaveCount(0);

  await view(page, 'topologie').click();
  await expect(page.getByTestId('fleet-horizon')).toBeVisible();
  await expect(page.getByTestId('fleet-topo-legend')).toBeVisible();
  await expect(page.locator('[data-testid="fleet-topo-tile"][data-cluster="banc"]')).toBeVisible();
});

test('Topology: a miniature in the tile of a cluster, with brokers', async ({ page }) => {
  test.setTimeout(120_000); // the body of a tile comes with the memo of its cluster
  await page.goto('/?as=topologie');
  const tile = page.locator('[data-testid="fleet-topo-tile"][data-cluster="banc"]');
  await tile.scrollIntoViewIfNeeded();
  const mini = tile.getByTestId('fleet-miniature');
  await expect(mini).toBeVisible({ timeout: 90_000 });
  await expect(mini.locator('rect[data-state]').first()).toBeVisible({ timeout: 90_000 });
  expect(await mini.locator('rect[data-state]').count()).toBeGreaterThan(0);
});

test('opening a cluster puts its detail in place of the panel, closing it brings the panel back', async ({ page }) => {
  test.setTimeout(120_000);
  for (const [as, panel, tile] of [['controle', 'fleet-horizon', 'fleet-ctl-tile'], ['topologie', 'fleet-horizon', 'fleet-topo-tile']] as const) {
    await page.goto(`/?as=${as}`);
    await expect(page.getByTestId(panel)).toBeVisible();
    await page.locator(`[data-testid="${tile}"][data-cluster="banc"]`).getByTestId(tile.replace('-tile', '-name')).click();
    await expect(page).toHaveURL(/cluster=banc/);
    const d = page.getByTestId('fleet-detail-banc');
    await expect(d).toBeVisible({ timeout: 60_000 });
    await expect(page.getByTestId(panel)).toHaveCount(0);
    await d.getByTestId('fleet-detail-close-banc').click();
    await expect(page).not.toHaveURL(/cluster=/);
    await expect(page.getByTestId('fleet-detail-banc')).toHaveCount(0);
    await expect(page.getByTestId(panel)).toBeVisible();
  }
});

test('a cluster of the address opens its detail at the first reading', async ({ page }) => {
  await page.goto('/?cluster=banc');
  await expect(page.getByTestId('fleet-detail-banc')).toBeVisible({ timeout: 60_000 });
  await expect(page.getByTestId('fleet-horizon')).toHaveCount(0);
  await expect(page.locator('[data-testid="fleet-ctl-tile"][data-cluster="banc"]')).toHaveClass(/open/);
});

test('the mesh: present by default, off from the menu of the account, and the choice stays after a reload', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByTestId('mesh')).toBeAttached();
  const user = page.locator('details.user');
  await user.locator('summary').click();
  const box = page.getByTestId('menu-mesh');
  await expect(box).toBeChecked();
  await box.uncheck();
  await expect(page.getByTestId('mesh')).toHaveCount(0);
  await page.reload();
  await expect(page.getByTestId('fleet-syn-band')).toBeVisible();
  await expect(page.getByTestId('mesh')).toHaveCount(0);
  await page.locator('details.user summary').click();
  await expect(page.getByTestId('menu-mesh')).not.toBeChecked();
  await page.getByTestId('menu-mesh').check(); // back to the default for the next tests
  await expect(page.getByTestId('mesh')).toBeAttached();
});

test('a reader sees the clusters in the new tiles with the read-only badge', async ({ browser, baseURL }) => {
  const reader = await (await browser.newContext({ baseURL })).newPage();
  await login(reader, 'lecteur');
  await reader.goto('/');
  await expect(reader.locator('[data-testid="fleet-ctl-tile"][data-cluster="banc"]').getByTestId('fleet-ctl-readonly')).toBeVisible();
  await reader.close();
});

test('the band is bounded: the fleet line and four cluster lines, a button for the rest, and the height does not follow the number of clusters', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/');
  const band = page.getByTestId('fleet-syn-band');
  await expect(band).toBeVisible();
  const rows = page.getByTestId('fleet-strip-row');
  await expect(rows).toHaveCount(5);
  const more = page.getByTestId('fleet-strip-more');
  await expect(more).toBeVisible();
  const total = (await page.getByTestId('fleet-ctl-tile').count()) || 0;
  const h = (await band.boundingBox())!.height;
  console.log(`band height collapsed: ${Math.round(h)} px, clusters tiles: ${total}`);
  await more.click();
  expect(await rows.count()).toBeGreaterThanOrEqual(30);
  await more.click();
  await expect(rows).toHaveCount(5);
  expect(Math.abs((await band.boundingBox())!.height - h)).toBeLessThan(2);
});

test('the line « Configuration » of the Control tiles says the counts of the morning check, and a click on it opens the checks of the cluster', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 1500 });
  await page.goto('/?view=controle');
  const line = (id: string) => page.locator(`[data-testid="fleet-ctl-tile"][data-cluster="${id}"]`).getByTestId('fleet-ctl-config');
  // `suite` has a finding to watch (min_isr_one), `wide` is sound on the six checks
  await expect(line('suite')).toHaveAttribute('data-state', 'findings', { timeout: 60_000 });
  await expect(line('suite').getByTestId('fleet-ctl-config-warn')).toHaveAttribute('data-n', /^[1-9]\d*$/);
  await expect(line('suite').getByTestId('fleet-ctl-config-icon').first()).toBeVisible();
  await expect(line('wide')).toHaveAttribute('data-state', 'clear', { timeout: 60_000 });
  await expect(line('wide').getByTestId('fleet-ctl-config-clear')).toContainText('Aucun constat');
  // Set CHECKS_SHOTS to keep the capture of the tile of `suite` with its line (the catalogue of the checks).
  if (process.env.CHECKS_SHOTS) await page.locator('[data-testid="fleet-ctl-tile"][data-cluster="suite"]').screenshot({ path: 'captures/v052-controles/accueil.png' });
  await line('suite').getByTestId('fleet-ctl-config-link').click();
  await expect(page).toHaveURL(/\/c\/suite\/checks/);
});

test('the line « Configuration » says that the configuration is not read when the morning check fails, the tile stays whole', async ({ page }) => {
  await page.route('**/api/v1/checks/morning', (r) => r.fulfill({ status: 500, contentType: 'application/json', body: '{"error":"down"}' }));
  await page.goto('/?view=controle');
  const tile = page.locator('[data-testid="fleet-ctl-tile"][data-cluster="suite"]');
  await expect(tile.getByTestId('fleet-ctl-config')).toHaveAttribute('data-state', 'failed', { timeout: 60_000 });
  await expect(tile.getByTestId('fleet-ctl-config-none')).toContainText('n’est pas lue');
  await expect(tile.getByTestId('fleet-ctl-rates')).toBeVisible();
});
