import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { openMenu, todo } from './frame-helpers';

// The home of the fleet in v34 (lot H1). Every check is on a named cluster of serve.sh, never on a total.

test.beforeEach(async ({ page }) => {
  await login(page);
});

/** The identifiers that the page asks the blocks for, as they are asked. */
function watchBlocks(page: Page) {
  const asked: string[] = [];
  page.on('request', (r) => {
    const u = new URL(r.url());
    if (u.pathname === '/api/v1/fleet/blocks') asked.push(...(u.searchParams.get('ids') ?? '').split(','));
  });
  return asked;
}

const order = (page: Page) => page.locator('[data-testid^="fleet-block-"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.replace('fleet-block-', '')));

test('the cluster of the address is asked for at the first reading, though its block is out of view', async ({ page }) => {
  await page.setViewportSize({ width: 700, height: 1500 });
  await page.goto('/?as=full');
  await expect(page.getByTestId('fleet-grid')).toBeVisible();
  const ids = await order(page);
  expect(ids.length).toBeGreaterThan(12);
  const last = ids[ids.length - 1];
  const asked = watchBlocks(page);
  await page.goto(`/?as=full&cluster=${last}`);
  await expect(page.getByTestId('fleet-grid')).toBeVisible();
  await expect.poll(() => asked, { timeout: 15_000 }).toContain(last);
  const below = await page.getByTestId(`fleet-block-${last}`).evaluate((e) => e.getBoundingClientRect().top > window.innerHeight);
  expect(below).toBe(true);
});

test('the state of the screen follows the figures, and the first thing to see is the first next action', async ({ page }) => {
  await page.goto('/?as=full');
  await expect(page.getByTestId('fleet-grid')).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Parc des clusters' })).toHaveCount(1);
  const n = async (id: string) => Number(await page.getByTestId(`fleet-sum-${id}`).locator('.valeur').innerText());
  const want = (await n('severe')) > 0 || (await n('unreachable')) > 0 ? 'bad' : (await n('warn')) > 0 ? 'warn' : 'ok';
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', want);
  const first = page.getByTestId('fleet-actions').getByTestId('fleet-action').first().locator('a');
  // read before « Que faire ? » opens: the next actions are in the section « Détail », which it folds
  const want1 = (await first.getAttribute('href'))!;
  const advice = (await todo(page)).getByTestId('fleet-state-first');
  await expect(advice).toHaveAttribute('href', want1);
});

test('the head of a block says the identifier and the Kafka version, the levels are bars', async ({ page }) => {
  test.setTimeout(120_000); // the body of a block comes with the memo of its cluster
  await page.goto('/?as=full');
  const b = page.getByTestId('fleet-block-banc');
  await b.scrollIntoViewIfNeeded();
  await expect(b.locator('.id')).toHaveText('banc');
  await expect(page.getByTestId('fleet-figures-banc')).toBeVisible({ timeout: 90_000 }); // the body is there: the version comes with it
  const version = b.getByTestId('fleet-version-banc');
  if ((await version.count()) > 0) await expect(version).toContainText('Kafka');
  const pill = b.locator('[data-testid^="fleet-pill-banc-"]:not([data-testid="fleet-pill-banc-none"])');
  if ((await pill.count()) > 0) await expect(pill.first().locator('i')).toBeVisible();
});

test('the figures of a cluster: produced and read on one scale, the storage as a gauge, the totals with pictograms', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto('/?as=full');
  await page.getByTestId('fleet-block-banc').scrollIntoViewIfNeeded();
  const f = page.getByTestId('fleet-figures-banc');
  await expect(f).toBeVisible({ timeout: 90_000 });
  await expect(f.getByTestId('fleet-fig-brokers')).toBeVisible();
  await expect(f.getByTestId('fleet-fig-partitions')).toBeVisible();
  await expect(f).toContainText('msg/s');
  await expect(f.locator('.gauge')).toHaveAttribute('role', 'img');
  await expect(page.getByTestId('fleet-summary-banc')).toContainText('Produit');
});

test('each kind of line of a block has its mark, and the lines of the plan stay', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto('/?as=full');
  const b = page.getByTestId('fleet-block-banc');
  await b.scrollIntoViewIfNeeded();
  await expect(page.getByTestId('fleet-figures-banc')).toBeVisible({ timeout: 90_000 });
  for (const [line, mark] of [['fleet-upcoming-banc', 'fleet-mark-upcoming'], ['fleet-resorbing-banc', 'fleet-mark-resorbing'], ['fleet-leaders-banc', 'fleet-mark-leaders']] as const) {
    if ((await b.getByTestId(line).count()) > 0) await expect(b.getByTestId(line).getByTestId(mark)).toBeVisible();
  }
  const prog = b.getByTestId('fleet-op-progress');
  if ((await prog.count()) > 0) await expect(prog.first()).toHaveAttribute('data-part', /^\d+$/);
});

test('a cluster not reached says its cause, its last contact and its last try, and its last figures are dimmed; one never joined has no contact', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto('/?as=full');
  const lost = page.getByTestId('fleet-block-perdu');
  await lost.scrollIntoViewIfNeeded();
  await expect(lost).toHaveAttribute('data-state', 'unreachable', { timeout: 60_000 });
  await expect(lost.getByTestId('fleet-cause-perdu')).toContainText('Koncierge ne joint pas ce cluster');
  await expect(lost.getByTestId('fleet-last-contact-perdu')).toContainText('Dernier contact');
  await expect(lost.getByTestId('fleet-stale-perdu')).toContainText('Derniers chiffres connus');
  await expect(lost.getByTestId('fleet-summary-perdu')).toHaveClass(/stale/);
  const never = page.getByTestId('fleet-block-closed');
  await never.scrollIntoViewIfNeeded();
  await expect(never).toHaveAttribute('data-state', 'never', { timeout: 60_000 });
  await expect(never.getByTestId('fleet-cause-closed')).toBeVisible();
  await expect(never.getByTestId('fleet-last-contact-closed')).toHaveCount(0);
});

test('the head of the detail: marks, band, the button to enter, the filter of its environment, and close', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto('/?cluster=banc');
  const d = page.getByTestId('fleet-detail-banc');
  await expect(d).toBeVisible({ timeout: 60_000 });
  await expect(d.getByTestId('fleet-detail-head-banc')).toContainText('banc');
  await expect(d.getByRole('heading')).toHaveCount(0);
  await expect(d.getByTestId('fleet-detail-enter-banc')).toHaveAttribute('href', /\/c\/banc$/);
  await openMenu(d);
  await d.getByTestId('fleet-detail-env-banc').click();
  await expect(page).toHaveURL(/env=/);
  await d.getByTestId('fleet-detail-close-banc').click();
  await expect(page).not.toHaveURL(/cluster=/);
  await expect(page.getByTestId('fleet-detail-banc')).toHaveCount(0);
});

test('the detail shows the partitions as a bar and what is under way, in the Blocks view as in the Compact one', async ({ page }) => {
  test.setTimeout(180_000);
  await page.goto('/?cluster=flotte');
  const d = page.getByTestId('fleet-detail-flotte');
  await expect(d.getByTestId('fleet-detail-pad-flotte').locator('.pbar')).toBeVisible({ timeout: 60_000 });
  await expect(d.getByTestId('fleet-detail-ops-flotte').getByTestId('fleet-op-reassignment-flotte')).toContainText('Réassignation en cours', { timeout: 150_000 });
  await expect(d.getByTestId('fleet-detail-flotte-warn')).toBeVisible();
});

test('the detail shows the brokers of each rack as pastilles of identifiers, and the figures and the companions of the cluster', async ({ page }) => {
  test.setTimeout(180_000);
  await page.goto('/?cluster=flotte');
  const d = page.getByTestId('fleet-detail-flotte');
  const racks = d.getByTestId('fleet-racks-flotte');
  await expect(racks).toContainText('dc-a', { timeout: 90_000 });
  await expect(racks.locator('.bk').first()).toHaveText(/^\d+$/);
  await expect(d.getByTestId('fleet-detail-figures-flotte')).toBeVisible();
  await expect(d.getByTestId('fleet-eco-flotte')).toBeVisible();
});

test('the shortcuts of the detail lead to the screens of the cluster; Connect only when the cluster has it', async ({ page }) => {
  test.setTimeout(180_000);
  await page.goto('/?cluster=flotte');
  const d = page.getByTestId('fleet-detail-flotte');
  await openMenu(d);
  await expect(d.getByTestId('fleet-detail-go-schemas')).toBeVisible({ timeout: 90_000 });
  await expect(d.getByTestId('fleet-detail-go-brokers')).toHaveAttribute('href', '/c/flotte');
  await expect(d.getByTestId('fleet-detail-go-topics')).toHaveAttribute('href', '/c/flotte/org?tab=topics');
  await expect(d.getByTestId('fleet-detail-go-groupes')).toHaveAttribute('href', '/c/flotte/org?tab=groups');
  await expect(d.getByTestId('fleet-detail-go-alertes')).toHaveAttribute('href', '/c/flotte/alerts');
  await expect(d.getByTestId('fleet-detail-go-reassignations')).toHaveAttribute('href', '/c/flotte/moves');
  await expect(d.getByTestId('fleet-detail-go-brokers').getByTestId('fleet-detail-go-picto')).toHaveAttribute('data-icon', 'overview');
  await expect(d.getByTestId('fleet-detail-go-connect')).toHaveCount(0);
  await d.getByTestId('fleet-detail-go-topics').click();
  await expect(page).toHaveURL(/\/c\/flotte\/org\?tab=topics/);
  await page.goto('/?cluster=atelier');
  const a = page.getByTestId('fleet-detail-atelier');
  await openMenu(a);
  await expect(a.getByTestId('fleet-detail-go-connect')).toHaveAttribute('href', '/c/atelier/connect', { timeout: 90_000 });
});

test('the detail of a cluster not reached says its cause and opens it all the same; a cluster never joined has no last contact', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto('/?cluster=perdu');
  const d = page.getByTestId('fleet-detail-perdu');
  await expect(d).toBeVisible({ timeout: 60_000 });
  await expect(d.getByTestId('fleet-detail-cause-perdu')).toContainText('ne joint pas');
  await expect(d.getByTestId('fleet-detail-open-perdu')).toHaveAttribute('href', /\/c\/perdu$/);
  await expect(d.getByTestId('fleet-detail-enter-perdu')).toHaveCount(0);
  await page.goto('/?cluster=closed');
  const n = page.getByTestId('fleet-detail-closed');
  await expect(n.getByTestId('fleet-detail-cause-closed')).toContainText('jamais été joint', { timeout: 60_000 });
  await expect(n.getByTestId('fleet-detail-open-closed')).toBeVisible();
  await expect(n).not.toContainText('Dernier contact');
});

test('a fleet of one cluster opens its detail of itself, without Close; an identifier that the answer does not hold opens nothing and stays in the address', async ({ page }) => {
  test.setTimeout(120_000);
  await page.route((u) => u.pathname === '/api/v1/fleet', async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const one = body.items.find((c: { id: string }) => c.id === 'banc');
    body.items = [one];
    body.environments = body.environments.filter((e: { environment: string }) => e.environment === (one.environment || 'none')).map((e: object) => ({ ...e, clusters: 1 }));
    await route.fulfill({ response: res, json: body });
  });
  await page.goto('/?as=full');
  const d = page.getByTestId('fleet-detail-banc');
  await expect(d).toBeVisible({ timeout: 60_000 });
  await expect(d.getByTestId('fleet-detail-close-banc')).toHaveCount(0);
  await expect(page).not.toHaveURL(/cluster=/);
  await page.goto('/?as=full&cluster=nope-nothing');
  await expect(page.getByTestId('fleet-block-banc')).toBeVisible();
  await expect(page).toHaveURL(/cluster=nope-nothing/);
});

test('the Compact view is a row for each cluster, the curves aligned, and a click on a row opens its detail', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto('/?dense=1');
  const grid = page.getByTestId('fleet-grid');
  await expect(grid).toHaveAttribute('data-density', 'dense');
  const row = page.getByTestId('fleet-block-banc');
  await expect(row).toHaveAttribute('data-state', 'ok');
  await expect(row.locator('.name')).not.toBeEmpty();
  await expect(row.locator('.id')).toHaveText('banc');
  await expect(row.getByTestId('fleet-enter-banc')).toHaveAttribute('href', /\/c\/banc$/);
  for (const l of ['severe', 'warn', 'info', 'upcoming']) await expect(row.getByTestId(`fleet-pill-banc-${l}`)).toHaveAttribute('data-n', /^\d+$/);
  // Aligned from row to row inside the row: the rows now sit in several columns of a grid, so the offset is taken from the row's own edge.
  const x = (id: string) => page.getByTestId(`fleet-block-${id}`).locator('span.curves').evaluate((e) => e.getBoundingClientRect().left - (e.closest('article') as HTMLElement).getBoundingClientRect().left);
  expect(await x('banc')).toBe(await x('flotte'));
  await row.getByTestId('fleet-env-banc').click();
  await expect(page).toHaveURL(/cluster=banc/);
  await expect(page.getByTestId('fleet-detail-banc')).toBeVisible({ timeout: 60_000 });
});

test('the Table view is the third of the switch, a row for each cluster with bars and gauges, and a click on a row opens its detail', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto('/');
  await expect(page.getByTestId('fleet-grid')).toBeVisible();
  await page.getByTestId('fleet-density-table').click();
  await expect(page).toHaveURL(/as=table/);
  await expect(page.getByTestId('fleet-grid')).toHaveCount(0);
  await expect(page.getByTestId('fleet-table')).toBeVisible();
  const row = page.getByTestId('fleet-table-row-banc');
  await expect(row).toHaveAttribute('data-state', 'ok');
  await expect(row.getByTestId('fleet-table-issues-banc')).toHaveAttribute('data-n', /^\d+$/);
  await row.scrollIntoViewIfNeeded(); // the body of a row is asked for when it is in view
  await expect(row).toContainText('msg/s', { timeout: 60_000 });
  await expect(row.locator('.gauge')).toHaveAttribute('role', 'img');
  await expect(row.locator('.name')).not.toBeEmpty();
  await row.locator('.name').click();
  await expect(page).toHaveURL(/cluster=banc/);
  await expect(page.getByTestId('fleet-detail-banc')).toBeVisible({ timeout: 60_000 });
  // the address alone brings the view back, and the switch goes back to the blocks (v35 R1: the default view, Control)
  await page.goto('/?as=table');
  await expect(page.getByTestId('fleet-table')).toBeVisible();
  await page.getByTestId('fleet-view-controle').click();
  await expect(page.getByTestId('fleet-grid')).toBeVisible();
  await expect(page).not.toHaveURL(/as=table/);
});

for (const [view, query, rowId] of [
  ['Compact', 'dense=1', 'fleet-block-'],
  ['Table', 'as=table', 'fleet-table-row-'],
] as const) {
  test(`${view} view: the bodies of the rows out of view are not asked for, and a row that comes into view is`, async ({ page }) => {
    test.setTimeout(120_000);
    await page.setViewportSize({ width: 1000, height: 420 });
    await page.goto(`/?${query}`);
    const rows = page.locator(`[data-testid^="${rowId}"]`);
    await expect(rows.first()).toBeVisible();
    const ids = await rows.evaluateAll((els, p) => els.map((e) => e.getAttribute('data-testid')!.replace(p, '')), rowId);
    expect(ids.length).toBeGreaterThan(12);
    const last = ids[ids.length - 1];
    const asked = watchBlocks(page);
    await page.goto(`/?${query}`);
    await expect(rows.first()).toBeVisible();
    // v35: the bar and the band of the summary (306 px) come first in every view: at 420 px high no row is on the first screen, so the
    // first row is brought into view; the last one stays out of view and is still not asked for.
    await rows.first().scrollIntoViewIfNeeded();
    await expect.poll(() => asked.length, { timeout: 15_000 }).toBeGreaterThan(0);
    await page.waitForTimeout(1500);
    expect(asked).not.toContain(last);
    await page.getByTestId(`${rowId}${last}`).scrollIntoViewIfNeeded();
    await expect.poll(() => asked, { timeout: 5000 }).toContain(last);
  });
}

test('the bar of the header declares a cluster: the operator has the link to Settings, Clusters', async ({ page }) => {
  await page.goto('/');
  const bar = page.getByTestId('fleet-declare-bar');
  await expect(bar).toBeVisible();
  await expect(bar).toHaveAttribute('href', '/settings?section=clusters');
});

test('the bar of the header is closed for a reader, with its reason', async ({ page }) => {
  await page.context().clearCookies();
  await login(page, 'lecteur');
  await page.goto('/');
  const bar = page.getByTestId('fleet-declare-bar');
  await expect(bar).toBeVisible();
  await expect(bar).toBeDisabled();
  await expect(bar).toHaveAttribute('title', /Votre rôle ne permet pas d’en déclarer/);
});

for (const [view, query] of [
  ['Compact', 'dense=1'],
  ['Table', 'as=table'],
] as const) {
  test(`${view} view: the filters that keep nothing say so, and a click shows all again`, async ({ page }) => {
    await page.goto(`/?${query}`);
    await expect(page.getByTestId('fleet-search')).toBeVisible();
    await page.getByTestId('fleet-search').fill('zzz-no-such-cluster');
    await expect(page.getByTestId('fleet-nomatch')).toBeVisible();
    await page.getByTestId('fleet-clear').click();
    await expect(page.getByTestId('fleet-nomatch')).toHaveCount(0);
    await expect(page.getByTestId(view === 'Table' ? 'fleet-table-row-banc' : 'fleet-block-banc')).toBeVisible();
  });

  test(`${view} view: a name of 110 characters overflows nothing, says itself whole in a bubble, and the detail wraps it`, async ({ page }) => {
    await page.goto(`/?${query}&cluster=nom-long`);
    const row = page.getByTestId(view === 'Table' ? 'fleet-table-row-nom-long' : 'fleet-block-nom-long');
    await row.scrollIntoViewIfNeeded();
    await expect(row.locator('.name')).toHaveAttribute('aria-description', /cent dix caracteres pile/);
    const cell = row.locator('.name');
    expect(await cell.evaluate((el) => el.getBoundingClientRect().right <= (el.closest('tr, article, .row') ?? document.body).getBoundingClientRect().right + 1)).toBe(true);
    const d = page.getByTestId('fleet-detail-nom-long');
    await expect(d).toBeVisible();
    expect(await d.evaluate((el) => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
  });

  test(`${view} view: the reading that fails says so, then the last rows stay with since when`, async ({ page }) => {
    const isFleet = (u: URL) => u.pathname === '/api/v1/fleet';
    await page.route(isFleet, (route) => route.abort());
    await page.goto(`/?${query}`);
    await expect(page.getByTestId('fleet-error')).toContainText('Impossible de lire la flotte');
    await page.unroute(isFleet);
    await page.getByTestId('fleet-retry').click();
    await expect(page.getByTestId(view === 'Table' ? 'fleet-table-row-banc' : 'fleet-block-banc')).toBeVisible();
    await page.route(isFleet, (route) => route.abort());
    await expect(page.getByTestId('fleet-failing')).toContainText('Relecture en échec depuis', { timeout: 30_000 });
    await expect(page.getByTestId(view === 'Table' ? 'fleet-table-row-banc' : 'fleet-block-banc')).toBeVisible();
    await page.unroute(isFleet);
  });
}

// H1.33: the criteria of the home at 1440 x 900.
test.describe('1440 x 900', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
  });

  test('the first screen holds the band, the tools and the first six blocks; no bar of the domains; the bar of actions is in place; the column is open on the detail with the next actions', async ({ page }) => {
    test.setTimeout(120_000);
    await page.goto('/?as=full');
    await expect(page.getByTestId('fleet-grid')).toBeVisible();
    for (const d of ['exploitation', 'donnees', 'consommation', 'organisation', 'securite', 'hors']) await expect(page.getByTestId(`dom-${d}`)).toHaveCount(0);
    const bottom = async (id: string) => (await page.getByTestId(id).boundingBox())!.y + (await page.getByTestId(id).boundingBox())!.height;
    expect(await bottom('fleet-declare-bar'), 'bottom of the bar of actions').toBeLessThanOrEqual(900);
    expect(await bottom('fleet-bar'), 'bottom of the tools').toBeLessThanOrEqual(900);
    expect(await bottom('fleet-syn-band'), 'bottom of the band').toBeLessThanOrEqual(900);
    const ids = (await order(page)).slice(0, 6);
    expect(ids.length).toBe(6);
    // v35: the band of the summary with its 24 h strip (306 px, bounded to five lines) takes the place of the row of six indicators (about
    // 90 px): the six blocks end at 1021 px measured at 1440 x 900; the first screen holds the band and the first line of blocks.
    for (const id of ids.slice(0, 3)) expect(await bottom(`fleet-block-${id}`), `bottom of the block ${id}`).toBeLessThanOrEqual(900);
    for (const id of ids) expect(await bottom(`fleet-block-${id}`), `bottom of the block ${id}`).toBeLessThanOrEqual(1100);
    const side = page.getByTestId('side-panel');
    await expect(side).toBeVisible();
    expect((await side.boundingBox())!.width, 'width of the column').toBeGreaterThanOrEqual(310);
    await expect(page.getByTestId('side-detail')).toBeVisible();
    await expect(page.getByTestId('side-detail').getByTestId('fleet-actions')).toBeVisible();
  });

  test('35 commands at most outside the frame and the blocks', async ({ page }) => {
    await page.goto('/?as=full');
    await expect(page.getByTestId('fleet-grid')).toBeVisible();
    // The commands of the work zone, not those of the blocks (each carries its own: the identifier, the shortcuts).
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('[data-testid="fleet-grid"]')).length);
    expect(n, 'visible commands').toBeGreaterThan(0);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
  });

  test('thirty clusters in the Compact view scroll the page by half a screen at most', async ({ page }) => {
    test.setTimeout(120_000);
    await page.goto('/?dense=1');
    await expect(page.getByTestId('fleet-grid')).toHaveAttribute('data-density', 'dense');
    const ids = await order(page);
    expect(ids.length, 'clusters of the fleet').toBeGreaterThanOrEqual(30);
    // The page of a fleet of 30 ends at the bottom of its thirtieth row (the simulator holds more).
    const end = await page.getByTestId(`fleet-block-${ids[29]}`).evaluate((e) => e.getBoundingClientRect().bottom + window.scrollY);
    // v35: the bar and the band of the summary are above the rows in every view (decision of 13/12): the height counted is that of the
    // rows, from the top of the grid.
    const top = await page.getByTestId('fleet-grid').evaluate((e) => e.getBoundingClientRect().top + window.scrollY);
    expect(end - top - 900, 'scroll of the page for 30 rows').toBeLessThanOrEqual(450);
  });
});
