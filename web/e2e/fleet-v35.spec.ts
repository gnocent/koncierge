import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The home of the fleet in v35: the four views and the address, the band and its strip (at the top of every view), Control and
// Topology (panel by horizon, legend, miniature), the open cluster, the mesh. Every check is on a named cluster of serve.sh.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const view = (page: Page, v: string) => page.getByTestId(`fleet-view-${v}`);

// The fleet of 0.59: two views (Dessin, Tableau); five clusters at most are drawn one a row, six and more as cards and tiles.
const firstView = (page: Page, v: 'draw' | 'table') => page.getByTestId(`fleet-view-${v}`);
const firstBlock = (page: Page, id: string) => page.getByTestId(`fleet-block-${id}`);
/** One row a cluster: production holds few clusters in serve.sh, banc among them. */
const FIRST_ROWS = '/?env=production';

test('the address chooses the view: Dessin by default (the old « as » too), Tableau by as=table; the band is in every view', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByTestId('fleet-indicators-verdict')).toBeVisible();
  await expect(firstView(page, 'draw')).toHaveAttribute('aria-pressed', 'true');
  await expect(firstBlock(page, 'banc')).toBeVisible();
  await expect(view(page, 'synthese')).toHaveCount(0);
  for (const old of ['as=synthese', 'as=controle', 'as=topologie', 'as=full', 'dense=1']) {
    await page.goto(`/?${old}`);
    await expect(page).not.toHaveURL(/as=|dense=/);
    await expect(firstView(page, 'draw')).toHaveAttribute('aria-pressed', 'true');
    await expect(firstBlock(page, 'banc')).toBeVisible();
    await expect(page.getByTestId('fleet-indicators-verdict')).toBeVisible();
  }
  await page.goto('/?as=table');
  await expect(firstView(page, 'table')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('fleet-table')).toBeVisible();
  await expect(page.getByTestId('fleet-indicators-verdict')).toBeVisible();
});

test('the page keeps its order in every view: the band first under the title, then the choice line, then the clusters; nothing moves when the view changes', async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  const ys: Record<string, number[]> = {};
  for (const as of ['draw', 'table']) {
    await page.goto(as === 'table' ? '/?as=table' : '/');
    await expect(page.getByTestId('fleet-state-first')).toBeVisible(); // the advice of the header is there, nothing comes to push the rest
    await expect(page.getByTestId(as === 'table' ? 'fleet-table' : 'fleet-block-banc')).toBeVisible();
    const y = async (l: ReturnType<Page['locator']>) => (await l.first().boundingBox())!.y;
    const title = await y(page.getByRole('heading', { level: 1 }));
    const [band, bar, card] = [await y(page.getByTestId('fleet-indicators')), await y(page.getByTestId('fleet-line')), await y(page.getByTestId('fleet-card'))];
    expect(title, `title above the band (${as})`).toBeLessThan(band);
    expect(band, `band above the choice line (${as})`).toBeLessThan(bar);
    expect(bar, `choice line above the clusters (${as})`).toBeLessThan(card);
    ys[as] = [band, bar, card];
    await expect(page.getByTestId('fleet-summary')).toHaveCount(0); // the row of six indicators is gone
  }
  ys.draw.forEach((v, i) => expect(Math.abs(ys.table[i] - v), `block ${i} at the same place`).toBeLessThanOrEqual(1));
});

test('rows: one cluster a row at any width, and the curves of a row have a readable width', async ({ page }) => {
  test.setTimeout(120_000);
  const boxes = async () => Promise.all(['banc', 'perdu'].map(async (id) => (await firstBlock(page, id).locator('rect.row').boundingBox())!));
  await page.goto(FIRST_ROWS);
  await expect(firstBlock(page, 'banc')).toBeVisible();
  for (const [width, height] of [[2560, 1400], [1280, 900], [1600, 1000]]) {
    await page.setViewportSize({ width, height });
    await expect(async () => {
      const [a, b] = await boxes();
      expect(Math.abs(a.x - b.x), `one column at ${width}`).toBeLessThanOrEqual(1);
      expect(Math.abs(a.y - b.y), `two rows at ${width}`).toBeGreaterThanOrEqual(a.height);
    }).toPass({ timeout: 10_000 });
  }
  const curve = firstBlock(page, 'banc').getByTestId('fleet-curve').first();
  await expect(curve).toBeVisible({ timeout: 60_000 });
  const box = await curve.boundingBox();
  expect(box!.width, 'a curve of a row is wide enough to read').toBeGreaterThanOrEqual(40);
});

test('the buttons of the views change the view and the address, and a reload keeps the view', async ({ page }) => {
  await page.goto('/');
  await expect(firstView(page, 'draw')).toHaveAttribute('aria-pressed', 'true');
  await expect(firstBlock(page, 'banc')).toBeVisible();
  await firstView(page, 'table').click();
  await expect(page).toHaveURL(/as=table/);
  await expect(page.getByTestId('fleet-table')).toBeVisible();
  await page.reload();
  await expect(page.getByTestId('fleet-table')).toBeVisible();
  await expect(firstView(page, 'table')).toHaveAttribute('aria-pressed', 'true');
  await firstView(page, 'draw').click();
  await expect(page).not.toHaveURL(/as=/);
  await expect(firstBlock(page, 'banc')).toBeVisible();
  await expect(page.getByTestId('fleet-indicators-verdict')).toBeVisible();
});

test('the band with its verdict and figures, and the drawing: a block for each cluster', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByTestId('fleet-indicators-verdict')).toHaveAttribute('data-niveau', 'bad', { timeout: 60_000 }); // one is not reached
  await expect(page.getByTestId('fleet-indicators-verdict')).not.toBeEmpty();
  for (const k of ['produced', 'read', 'disks', 'brokers']) {
    await expect(page.getByTestId(`summary-${k}`)).toContainText(/\d/, { timeout: 60_000 });
  }
  await expect(page.getByTestId('fleet-points-count')).toHaveText(/^\d[\d\s]*$/);
  // the clusters of the simulator that the other specs name: each has its block, and the lost one says it
  for (const id of ['banc', 'perdu', 'flotte']) await expect(firstBlock(page, id)).toBeVisible();
  await expect(firstBlock(page, 'perdu')).toHaveAttribute('data-level', 'bad', { timeout: 60_000 });
  await expect(firstBlock(page, 'perdu')).toContainText('njoignable');
  const ids = await page.locator('[data-testid^="fleet-block-"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')));
  expect(new Set(ids).size).toBe(ids.length);
});

test('the period of the health bands: 24 h by default, 7 d goes in the address and stays after a reload', async ({ page }) => {
  await page.goto(FIRST_ROWS);
  const h24 = page.getByTestId('fleet-span-24h');
  const d7 = page.getByTestId('fleet-span-7d');
  const band = firstBlock(page, 'banc').getByTestId('fleet-band').locator('title');
  await expect(band).toHaveText(/24 h/);
  await expect(h24).toHaveAttribute('aria-pressed', 'true');
  await expect(d7).toHaveAttribute('aria-pressed', 'false');
  await d7.click();
  await expect(page).toHaveURL(/span=7d/);
  await expect(d7).toHaveAttribute('aria-pressed', 'true');
  await page.reload();
  await expect(page).toHaveURL(/span=7d/);
  await expect(page.getByTestId('fleet-span-7d')).toHaveAttribute('aria-pressed', 'true');
  await expect(band).toHaveText(/7 j/);
  await page.getByTestId('fleet-span-24h').click();
  await expect(page).not.toHaveURL(/span=/);
});

test('the points of attention, gravest first, and the legend of the drawing', async ({ page }) => {
  test.setTimeout(120_000); // the points come with the memos of the clusters
  await page.setViewportSize({ width: 1600, height: 1000 });
  await page.goto('/?cluster=banc');
  const points = page.getByTestId('fleet-points');
  await expect(points).toBeVisible({ timeout: 60_000 });
  // the simulator holds a cluster not reached: unfolded, its point is there, with the grave ones at the head of the list
  await page.getByTestId('fleet-points-all').click();
  await expect(points.locator('li[data-kind="cluster_unreachable"]').first()).toBeVisible({ timeout: 60_000 });
  await expect(points.locator('li').first()).toHaveClass(/bad/);
  for (const li of (await points.locator('li').all()).slice(0, 5)) {
    await expect(li.locator('b')).not.toBeEmpty();
    await expect(li.locator('.under')).not.toBeEmpty();
  }
  await expect(firstBlock(page, 'banc')).toBeVisible();
  const card = page.getByTestId('fleet-card');
  // six clusters and more: the legend of the cards and tiles, without the hours that no band of theirs shares
  // (a tile whose disks are at fault says « disques » too)
  await expect(card.getByRole('group', { name: /légende/ }).getByText('disques', { exact: true })).toBeVisible();
  await expect(card.getByText('maintenant', { exact: true })).toHaveCount(0);

  await firstView(page, 'table').click();
  await expect(points).toBeVisible();
  await expect(card.getByText('disques', { exact: true })).toHaveCount(0);

  // the rows keep theirs
  await page.goto(FIRST_ROWS);
  await expect(card.getByText('un broker, son disque')).toBeVisible();
  await expect(card.getByText('maintenant', { exact: true })).toBeVisible();
});

test('the drawing of a cluster: its brokers, in its row', async ({ page }) => {
  test.setTimeout(120_000); // the shape of a cluster comes with its block
  await page.goto(FIRST_ROWS);
  const brokers = firstBlock(page, 'banc').locator('title', { hasText: /^broker \d+ : / });
  await expect(brokers.first()).toBeAttached({ timeout: 90_000 });
  expect(await brokers.count()).toBeGreaterThan(1);
});

// The second half of this file (v0.59): a cluster is always chosen, its detail stands over the points of attention in the right
// column; the fleet has two views, the drawing and the table.
const secondRow = (page: Page, id: string) => page.getByTestId(`fleet-block-${id}`).locator(`[data-row="${id}"]`);

test('choosing a cluster puts its detail in the column, Escape on its row goes back to the first one', async ({ page }) => {
  test.setTimeout(120_000);
  for (const as of ['draw', 'table']) {
    await page.goto(`/?as=${as}`);
    await expect(page.getByTestId('fleet-points')).toBeVisible({ timeout: 60_000 });
    const row = as === 'table' ? page.getByTestId('fleet-table-row-banc') : secondRow(page, 'banc');
    await expect(page.getByTestId('fleet-detail-banc')).toHaveCount(0);
    await row.focus();
    await row.press('Enter');
    await expect(page).toHaveURL(/cluster=banc/);
    await expect(page.getByTestId('fleet-detail-banc')).toBeVisible({ timeout: 60_000 });
    await expect(page.locator('[data-testid^="fleet-detail-enter-"], [data-testid^="fleet-detail-open-"]')).toHaveCount(1); // one detail at a time
    await expect(page.getByTestId('fleet-points')).toBeVisible();
    if (as === 'table') continue; // the table has no key to leave a row
    await row.press('Escape');
    await expect(page).not.toHaveURL(/cluster=/);
    await expect(page.getByTestId('fleet-detail-banc')).toHaveCount(0);
    await expect(page.locator('[data-testid^="fleet-detail-enter-"], [data-testid^="fleet-detail-open-"]')).toHaveCount(1);
  }
});

test('a cluster of the address opens its detail at the first reading', async ({ page }) => {
  await page.goto('/?cluster=banc');
  await expect(page.getByTestId('fleet-detail-banc')).toBeVisible({ timeout: 60_000 });
  await expect(secondRow(page, 'banc')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('[data-row][aria-pressed="true"]')).toHaveCount(1);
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
  await expect(page.getByTestId('fleet-indicators')).toBeVisible();
  await expect(page.getByTestId('mesh')).toHaveCount(0);
  await page.locator('details.user summary').click();
  await expect(page.getByTestId('menu-mesh')).not.toBeChecked();
  await page.getByTestId('menu-mesh').check(); // back to the default for the next tests
  await expect(page.getByTestId('mesh')).toBeAttached();
});

test('a reader sees a cluster said read-only in its detail', async ({ browser, baseURL }) => {
  const reader = await (await browser.newContext({ baseURL })).newPage();
  await login(reader, 'lecteur');
  await reader.goto('/?cluster=banc');
  await expect(reader.getByTestId('fleet-detail-access-banc')).toContainText('Lecture seule', { timeout: 60_000 });
  await reader.close();
});

test('the line of figures of the fleet is bounded: its height does not follow the number of clusters, each cluster keeps its health band', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const figures = page.getByTestId('fleet-indicators');
  const blocks = page.locator('[data-testid^="fleet-block-"]');
  await page.goto('/?env=production');
  await expect(blocks.first()).toBeVisible({ timeout: 60_000 });
  const few = await blocks.count();
  const h = (await figures.boundingBox())!.height;
  await page.goto('/');
  await expect.poll(() => blocks.count(), { timeout: 60_000 }).toBeGreaterThanOrEqual(30);
  expect(await blocks.count()).toBeGreaterThan(few);
  await expect(page.getByTestId('fleet-band')).toHaveCount(await blocks.count());
  expect(Math.abs((await figures.boundingBox())!.height - h)).toBeLessThan(2);
});

test('the block of a cluster ends its points with what is in default', async ({ page }) => {
  // without its points, which the shared fleet piles up: the grey line has its place
  await page.route((u) => u.pathname === '/api/v1/fleet/blocks', async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    for (const b of body.blocks) if (b.id === 'suite') b.lines = [];
    await route.fulfill({ response: res, json: body });
  });
  await page.goto('/?cluster=suite&q=suite');
  await expect(page.getByTestId('fleet-block-suite')).toContainText(/Configuration.* en défaut/, { timeout: 60_000 });
});

test('the detail of a cluster says the counts of its morning check, and no line when the six checks are clear', async ({ page }) => {
  const line = (id: string) => page.getByTestId(`fleet-detail-config-${id}`);
  // `suite` has a finding to watch (min_isr_one), `wide` is sound on the six checks
  await page.goto('/?cluster=suite');
  await expect(line('suite')).toContainText(/[1-9]\d*\s+à\s+surveiller/, { timeout: 60_000 });
  if (process.env.CHECKS_SHOTS) await page.getByTestId('fleet-detail-suite').screenshot({ path: 'captures/v052-controles/accueil.png' });
  await page.goto('/?cluster=wide');
  await expect(page.getByTestId('fleet-detail-partitions-wide')).toHaveText(/\d/, { timeout: 60_000 });
  await expect(line('wide')).toHaveCount(0);
  await expect(page.getByTestId('fleet-detail-checks-wide')).toHaveCount(0);
  await page.goto('/?cluster=suite');
  await page.getByTestId('fleet-detail-checks-suite').click();
  await expect(page).toHaveURL(/\/c\/suite\/checks/);
});

test('the detail says that the configuration is not read when the morning check fails, the cluster stays whole', async ({ page }) => {
  await page.route('**/api/v1/checks/morning', (r) => r.fulfill({ status: 500, contentType: 'application/json', body: '{"error":"down"}' }));
  await page.goto('/?cluster=suite');
  await expect(page.getByTestId('fleet-detail-config-suite')).toContainText('n’est pas lue', { timeout: 60_000 });
  await expect(page.getByTestId('fleet-block-suite')).toContainText('produits/s', { timeout: 60_000 });
  await expect(page.getByTestId('fleet-detail-partitions-suite')).toHaveText(/\d/);
});
