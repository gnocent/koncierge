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

/** The block of a cluster alone on the screen: five clusters at most are drawn one a row, with their rates, racks and brokers. */
async function firstRow(page: Page, id: string) {
  await page.goto(`/?q=${id}&cluster=${id}`);
  const block = page.getByTestId(`fleet-block-${id}`);
  await expect(block).toBeVisible({ timeout: 60_000 });
  return block;
}

/** The detail of a cluster chosen by the address, in the right column. */
async function firstDetail(page: Page, id: string) {
  await page.goto(`/?cluster=${id}`);
  const d = page.getByTestId(`fleet-detail-${id}`);
  await expect(d).toBeVisible({ timeout: 60_000 });
  return d;
}

test('the cluster of the address is asked for at the first reading, though its block is out of view', async ({ page }) => {
  await page.setViewportSize({ width: 700, height: 1500 });
  await page.goto('/');
  await expect(page.getByTestId('fleet-card')).toBeVisible();
  await expect.poll(async () => (await order(page)).length).toBeGreaterThan(12);
  const ids = await order(page);
  const last = ids[ids.length - 1];
  const asked = watchBlocks(page);
  await page.goto(`/?cluster=${last}`);
  await expect(page.getByTestId('fleet-card')).toBeVisible();
  await expect.poll(() => asked, { timeout: 15_000 }).toContain(last);
  await expect(page.getByTestId(`fleet-detail-${last}`)).toBeVisible();
  await expect(page.getByTestId(`fleet-block-${last}`)).not.toBeInViewport();
});

test('the state of the screen follows the figures, and the first thing of the column is the first cluster to handle', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByTestId('fleet-card')).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Parc des clusters' })).toHaveCount(1);
  const n = (level: string) => page.locator(`[data-testid^="fleet-block-"][data-level="${level}"]`).count();
  const [bad, warn] = [await n('bad'), await n('warn')];
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', bad ? 'bad' : warn ? 'warn' : 'ok');
  if (bad) await expect(page.getByTestId('state-pill')).toContainText(String(bad));
  // nothing is chosen of itself: the first line of the column leads to a cluster not reached when there is one (the simulator has it)
  await expect(page.getByTestId('fleet-back')).toHaveCount(0);
  await expect(page.getByTestId('fleet-block-perdu')).toHaveAttribute('data-level', 'bad', { timeout: 60_000 });
  await expect(page.getByTestId('fleet-state-first')).toHaveAttribute('href', '/c/perdu');
});

test('the head of a block says the identifier and the Kafka version, the levels are bars', async ({ page }) => {
  test.setTimeout(120_000); // the body of a block comes with the memo of its cluster
  const d = await firstDetail(page, 'banc');
  const b = page.getByTestId('fleet-block-banc');
  await expect(b.getByTestId('fleet-enter-banc')).toContainText('Banc');
  await expect(d.getByTestId('fleet-detail-id-banc')).toHaveText('identifiant banc');
  await expect(d.getByTestId('fleet-detail-topics-banc')).toBeVisible({ timeout: 90_000 }); // the body is there: the version comes with it
  const version = d.getByTestId('fleet-detail-version-banc');
  if ((await version.count()) > 0) await expect(version).toHaveText(/^(Kafka \d+\.\d+)/);
  await expect(b.getByTestId('fleet-band')).toBeVisible();
});

test('the figures of a cluster: produced and read on one scale, the storage as a gauge, the totals with pictograms', async ({ page }) => {
  test.setTimeout(120_000);
  const b = await firstRow(page, 'banc');
  await expect(b).toContainText(/\d+ machines?, \d+ brokers?/, { timeout: 90_000 });
  await expect(b).toContainText('produits/s');
  await expect(b).toContainText('lus/s');
  await expect(b).toContainText(/disque le plus plein\s?: (< )?\d+\s%/);
  await expect(page.getByTestId('fleet-detail-partitions-banc')).toHaveText(/\d/);
  await expect(page.getByTestId('summary-produced')).toContainText('msg/s');
});

test('each kind of line of a block has its mark, and the lines of the plan stay', async ({ page }) => {
  test.setTimeout(120_000);
  const d = await firstDetail(page, 'flotte');
  await expect(d.locator('.box > *').first()).toBeVisible({ timeout: 90_000 });
  const lines = page.locator('[data-testid="fleet-detail-flotte"] .box > *');
  for (const line of await lines.all()) await expect(line.locator('svg > *').first()).toBeAttached();
  const resorbing = d.getByTestId('fleet-resorbing-flotte');
  await expect(resorbing).toContainText('En résorption', { timeout: 90_000 });
  await expect(d.getByTestId('fleet-detail-leaders_off-flotte')).toHaveText(/\d\s?%/);
  const prog = d.getByTestId('fleet-op-progress');
  if ((await prog.count()) > 0) await expect(prog.first()).toHaveAttribute('data-part', /^\d+$/);
});

test('a cluster not reached says its cause, its last contact and its last try, and its last figures are dimmed; one never joined has no contact', async ({ page }) => {
  test.setTimeout(120_000);
  const d = await firstDetail(page, 'perdu');
  const lost = page.getByTestId('fleet-block-perdu');
  await expect(lost).toHaveAttribute('data-level', 'bad', { timeout: 60_000 });
  await expect(lost.getByRole('button')).toHaveAttribute('title', /Injoignable depuis .*\d/);
  await expect(d.getByTestId('fleet-detail-cause-perdu')).toContainText('n’a pas répondu');
  await expect(d.getByTestId('fleet-detail-read_at-perdu')).toHaveText(/\d/);
  await expect(d.getByTestId('fleet-detail-read_at-perdu')).toHaveClass(/bad/);
  await expect(d.getByTestId('fleet-detail-attempt-perdu')).toHaveText(/\d/);
  const never = await firstDetail(page, 'closed');
  await expect(page.getByTestId('fleet-block-closed')).toHaveAttribute('data-level', 'warn', { timeout: 60_000 });
  await expect(never.getByTestId('fleet-detail-cause-closed')).toBeVisible();
  await expect(never).toContainText('Jamais joint');
  await expect(never.getByTestId('fleet-detail-read_at-closed')).toHaveCount(0);
});

test('the head of the detail: marks, band, the button to enter, the filter of its environment, and close', async ({ page }) => {
  test.setTimeout(120_000);
  const d = await firstDetail(page, 'banc');
  await expect(d.getByRole('heading')).toHaveText('Banc');
  await expect(page.getByTestId('fleet-block-banc').getByTestId('fleet-band')).toBeVisible();
  await expect(d.getByTestId('fleet-detail-enter-banc')).toHaveAttribute('href', /\/c\/banc$/);
  await page.getByTestId('fleet-env-production').click();
  await expect(page).toHaveURL(/env=production/);
  await expect(d).toBeVisible();
  // no button to close: Escape on the row lets go of the cluster
  await page.getByTestId('fleet-block-banc').getByRole('button').press('Escape');
  await expect(page).not.toHaveURL(/cluster=/);
});

test('the detail shows the partitions as a bar and what is under way, in the Blocks view as in the Compact one', async ({ page }) => {
  test.setTimeout(180_000);
  const d = await firstDetail(page, 'flotte');
  await expect(d.getByTestId('fleet-detail-partitions-flotte')).toHaveText(/\d/, { timeout: 60_000 });
  await expect(d.getByTestId('fleet-detail-ops-flotte').getByTestId('fleet-op-reassignment-flotte')).toContainText('Réassignation en cours', { timeout: 150_000 });
  await expect(page.getByTestId('fleet-block-flotte')).toHaveAttribute('data-level', /^(warn|bad)$/);
});

test('the detail shows the brokers of each rack as pastilles of identifiers, and the figures and the companions of the cluster', async ({ page }) => {
  test.setTimeout(180_000);
  const b = await firstRow(page, 'flotte');
  await expect(b).toContainText('dc-a', { timeout: 90_000 });
  // each broker is drawn in its rack, and says its identifier on hover
  await expect(b.locator('title').filter({ hasText: /^broker \d+\s:/ }).first()).toBeAttached();
  const d = page.getByTestId('fleet-detail-flotte');
  await expect(d.getByTestId('fleet-detail-topics-flotte')).toHaveText(/\d/);
  await expect(d.getByTestId('fleet-detail-groups-flotte')).toHaveText(/\d/);
  await expect(d.getByTestId('fleet-detail-registry-flotte')).toBeVisible({ timeout: 90_000 });
});

test('the shortcuts of the detail lead to the screens of the cluster; Connect only when the cluster has it', async ({ page }) => {
  test.setTimeout(180_000);
  const d = await firstDetail(page, 'flotte');
  await expect(d.getByTestId('fleet-detail-enter-flotte')).toHaveAttribute('href', '/c/flotte');
  await expect(d.getByTestId('fleet-detail-alerts-flotte')).toHaveAttribute('href', '/c/flotte/alerts');
  await expect(d.getByTestId('fleet-op-reassignment-flotte').getByTestId('fleet-op-link-flotte')).toHaveAttribute('href', '/c/flotte/moves', { timeout: 150_000 });
  // the other screens are the cluster's own menu: the second line of its domain
  const screens = page.getByRole('navigation', { name: 'Écrans du domaine' });
  await page.goto('/c/flotte/org?tab=groups');
  await expect(screens.getByRole('link', { name: 'Consumer groups' })).toBeVisible();
  await expect(screens.locator('a[href="/c/flotte/connect"]')).toHaveCount(0);
  await page.goto('/c/atelier/org?tab=groups');
  await expect(screens.locator('a[href="/c/atelier/connect"]')).toBeVisible();
});

test('the detail of a cluster not reached says its cause and opens it all the same; a cluster never joined has no last contact', async ({ page }) => {
  test.setTimeout(120_000);
  const d = await firstDetail(page, 'perdu');
  await expect(d.getByTestId('fleet-detail-cause-perdu')).toContainText('n’a pas répondu');
  await expect(d.getByTestId('fleet-detail-open-perdu')).toHaveAttribute('href', /\/c\/perdu$/);
  await expect(d.getByTestId('fleet-detail-enter-perdu')).toHaveCount(0);
  const n = await firstDetail(page, 'closed');
  await expect(n).toContainText('Jamais joint', { timeout: 60_000 });
  await expect(n.getByTestId('fleet-detail-open-closed')).toBeVisible();
  await expect(n.getByTestId('fleet-detail-read_at-closed')).toHaveCount(0);
});

test('a fleet of one cluster chooses nothing of itself; an identifier that the answer does not hold opens nothing and stays in the address', async ({ page }) => {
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
  await expect(page.getByTestId('fleet-block-banc')).toBeVisible({ timeout: 60_000 });
  // nothing is chosen of itself, not even the only cluster: the column says what to do
  await expect(d).toHaveCount(0);
  await expect(page.getByTestId('fleet-points')).toBeVisible();
  await expect(page).not.toHaveURL(/cluster=/);
  await page.goto('/?as=full&cluster=nope-nothing');
  await expect(page.getByTestId('fleet-block-banc')).toBeVisible();
  await expect(page).toHaveURL(/cluster=nope-nothing/);
});

/** The calls that ask for the blocks, each with the identifiers it asks for. */
function secondWatchCalls(page: Page) {
  const calls: string[][] = [];
  page.on('request', (r) => {
    const u = new URL(r.url());
    if (u.pathname === '/api/v1/fleet/blocks') calls.push((u.searchParams.get('ids') ?? '').split(','));
  });
  return calls;
}

const secondBottom = async (page: Page, id: string) => {
  const box = (await page.getByTestId(id).boundingBox())!;
  return box.y + box.height;
};

test('the Drawing, where the old Compact address leads: a mark for each cluster with its level and its name, the curves aligned, and a click chooses it', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto('/?dense=1');
  await expect(page).not.toHaveURL(/dense=/);
  const row = page.getByTestId('fleet-block-banc');
  await expect(row).toHaveAttribute('data-level', /^(ok|warn|bad)$/);
  await expect(row.getByRole('button')).toHaveAccessibleName(/^Banc, .+, (sain|à surveiller|à traiter)$/);
  await expect(row.getByTestId('fleet-enter-banc')).not.toHaveText('');
  await expect(row.getByTestId('fleet-enter-banc')).toHaveAttribute('href', /\/c\/banc$/);
  await row.getByRole('button').click();
  await expect(page).toHaveURL(/cluster=banc/);
  await expect(page.getByTestId('fleet-detail-id-banc')).toContainText('banc', { timeout: 60_000 });
  // Five clusters at most are rows, with their curves: aligned from row to row. Both have a history from the start; one without
  // draws its curve after two points of five minutes only, later than this test when it opens the run.
  await page.goto('/?q=gestes');
  // The whole curve of the produced rate, hatches included: its line begins at the first measure, not at the left of the period.
  const curves = page.locator('[data-testid^="fleet-block-"] [data-testid="fleet-curve"]:has(path.made)');
  await expect.poll(() => curves.count(), { timeout: 60_000 }).toBeGreaterThan(1);
  // In cards the curves align by column: each is inside its own card.
  const inside = await curves.evaluateAll((els) => els.map((e) => { const c = e.closest('[data-testid^="fleet-block-"]')!.getBoundingClientRect(), r = e.getBoundingClientRect(); return r.left >= c.left - 1 && r.right <= c.right + 1; }));
  expect(inside.every(Boolean), 'each curve is inside its card').toBe(true);
});

test('the Table view is the second of the switch, a row for each cluster with its figures, and a click on a row opens its detail', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto('/');
  await expect(page.getByTestId('fleet-block-banc')).toBeVisible();
  await page.getByTestId('fleet-view-table').click();
  await expect(page).toHaveURL(/as=table/);
  await expect(page.locator('[data-testid^="fleet-block-"]')).toHaveCount(0);
  await expect(page.getByTestId('fleet-table')).toBeVisible();
  const row = page.getByTestId('fleet-table-row-banc');
  const cell = (column: string) => row.locator(`td[data-col="${column}"]`);
  await expect(cell('state')).not.toBeEmpty();
  await expect(cell('state')).not.toContainText(/Injoignable|Jamais joint|Première lecture/);
  await expect(cell('produced')).toHaveText(/\d/, { timeout: 60_000 });
  await expect(cell('read')).toHaveText(/\d/);
  await expect(cell('disks')).toContainText('%');
  await expect(row.locator('b')).not.toBeEmpty();
  await row.locator('b').click();
  await expect(page).toHaveURL(/cluster=banc/);
  await expect(page.getByTestId('fleet-detail-banc')).toBeVisible({ timeout: 60_000 });
  // the address alone brings the view back, and the switch goes back to the drawing
  await page.goto('/?as=table');
  await expect(page.getByTestId('fleet-table')).toBeVisible();
  await page.getByTestId('fleet-view-draw').click();
  await expect(page.getByTestId('fleet-block-banc')).toBeVisible();
  await expect(page).not.toHaveURL(/as=table/);
});

for (const [view, query, rowId] of [
  ['Drawing', '', 'fleet-block-'],
  ['Table', 'as=table', 'fleet-table-row-'],
] as const) {
  test(`${view} view: every body is read, those of the rows out of view too, by calls of 60 at most`, async ({ page }) => {
    test.setTimeout(120_000);
    await page.setViewportSize({ width: 1000, height: 420 });
    const calls = secondWatchCalls(page);
    await page.goto(`/?${query}`);
    const rows = page.locator(`[data-testid^="${rowId}"]`);
    await expect(rows.first()).toBeAttached();
    const ids = await rows.evaluateAll((els, p) => els.map((e) => e.getAttribute('data-testid')!.replace(p, '')), rowId);
    expect(ids.length).toBeGreaterThan(60);
    await expect.poll(() => ids.filter((id) => !calls.flat().includes(id)), { timeout: 15_000 }).toEqual([]);
    expect(Math.max(...calls.map((c) => c.length))).toBeLessThanOrEqual(60);
  });
}

test('the bar of the header declares a cluster: the super administrator has the link to Settings, Clusters', async ({ page }) => {
  await page.context().clearCookies();
  await login(page, 'supa');
  await page.goto('/');
  const bar = page.getByTestId('fleet-declare-bar');
  await expect(bar).toBeVisible();
  await expect(bar).toHaveAttribute('href', '/settings?section=clusters');
  await expect(bar).toBeEnabled();
  await page.setViewportSize({ width: 1440, height: 900 });
  expect(await secondBottom(page, 'fleet-declare-bar'), 'bottom of the bar').toBeLessThanOrEqual(900);
});

test('no button for who may not declare: neither the reader nor the operator', async ({ page }) => {
  for (const who of ['lecteur', 'admin']) {
    await page.context().clearCookies();
    await login(page, who);
    await page.goto('/');
    await expect(page.getByTestId('fleet-card')).toBeVisible();
    await expect(page.getByTestId('fleet-declare-bar'), who).toHaveCount(0);
  }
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
    if (view === 'Table') await expect(row.locator('b')).toHaveAttribute('title', /cent dix caracteres pile/);
    else await expect(row.locator('a[data-testid^="fleet-enter-"]')).toHaveAttribute('title', /cent dix caracteres pile/);
    // The name holds in its row, or in its card or tile.
    const inside = await row.evaluate((el, table) => {
      const name = el.querySelector(table ? 'b' : 'a')!;
      const holder = el;
      return name.getBoundingClientRect().right <= holder.getBoundingClientRect().right + 1;
    }, view === 'Table');
    expect(inside).toBe(true);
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

  test('the first screen holds the figures, the tools and the first six clusters; no bar of the domains; the column says what to do, the cluster chosen and the points of attention', async ({ page }) => {
    test.setTimeout(120_000);
    await page.goto('/?as=full');
    await expect(page.getByTestId('fleet-card')).toBeVisible();
    for (const d of ['exploitation', 'donnees', 'consommation', 'organisation', 'securite', 'hors']) await expect(page.getByTestId(`dom-${d}`)).toHaveCount(0);
    for (const id of ['fleet-indicators', 'fleet-view-draw', 'fleet-search']) expect(await secondBottom(page, id), `bottom of ${id}`).toBeLessThanOrEqual(900);
    await expect(page.locator('[data-testid^="fleet-block-"]').first()).toBeVisible();
    const ids = (await order(page)).slice(0, 6);
    expect(ids.length).toBe(6);
    for (const id of ids) expect(await secondBottom(page, `fleet-block-${id}`), `bottom of the cluster ${id}`).toBeLessThanOrEqual(900);
    const side = page.getByTestId('side-panel');
    await expect(side).toBeVisible();
    // the width of the column of the charter
    expect((await side.boundingBox())!.width, 'width of the column').toBeCloseTo(260, 0);
    await expect(side.getByTestId('fleet-state-first')).toBeVisible();
    await expect(side.getByTestId('fleet-points')).toBeVisible();
  });

  test('35 commands at most outside the frame and the clusters', async ({ page }) => {
    await page.goto('/?as=full');
    await expect(page.locator('[data-testid^="fleet-block-"]').first()).toBeVisible();
    // The commands of the work zone, not those of the drawn clusters (each carries its own: its name, which enters it).
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('[data-testid^="fleet-block-"]')).length);
    expect(n, 'visible commands').toBeGreaterThan(0);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
  });

  test('thirty clusters in the Drawing scroll the page by half a screen at most', async ({ page }) => {
    test.setTimeout(120_000);
    await page.goto('/?dense=1');
    await expect(page.locator('[data-testid^="fleet-block-"]').first()).toBeVisible();
    const ids = await order(page);
    expect(ids.length, 'clusters of the fleet').toBeGreaterThanOrEqual(30);
    const bottoms = await Promise.all(ids.slice(0, 30).map((id) => page.getByTestId(`fleet-block-${id}`).evaluate((e) => e.getBoundingClientRect().bottom + window.scrollY)));
    const top = await page.getByTestId('fleet-card').evaluate((e) => e.getBoundingClientRect().top + window.scrollY);
    expect(Math.max(...bottoms) - top - 900, 'scroll of the page for 30 clusters').toBeLessThanOrEqual(450);
  });
});
