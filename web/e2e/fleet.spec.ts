import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { enter, detail, openEnv, pickEnv } from './fleet-helpers';

// The home screen of the fleet (v29, lot A1). Every check is on a named cluster of serve.sh, never on a total: the other lots add
// clusters of their own to the suite.

test.beforeEach(async ({ page }) => {
  await login(page);
  await page.goto('/?as=full'); // v35: the blocks of this file are the former tile, now at ?as=full
});

/** The block of a cluster, scrolled into view: only the blocks in view ask for their body. */
async function block(page: Page, id: string) {
  const b = page.getByTestId(`fleet-block-${id}`);
  await b.scrollIntoViewIfNeeded();
  return b;
}

test('flotte: the reassignment and the limit of rate are operations, the lag that is absorbed has its own line, and the leaders their share', async ({ page }) => {
  test.setTimeout(180_000); // the ten minutes of the gap of leaders pass in the replay of the cluster
  // The memo is made every 30 s, and the bodies of the blocks above grow and push this one out of view, where it is no longer asked for:
  // each try brings the block back into view first.
  await expect(async () => {
    const b = await block(page, 'flotte');
    const short = { timeout: 2000 };
    await expect(b.getByTestId('fleet-op-reassignment-flotte')).toContainText('Réassignation en cours : 1 partition', short);
    await expect(b.getByTestId('fleet-op-throttle-flotte')).toContainText('sur les brokers 1, 2, 3', short);
    await expect(b.getByTestId('fleet-resorbing-flotte')).toContainText('Consumer group reindex', short);
    await expect(b.getByTestId('fleet-leaders-flotte')).toContainText('% des partitions menées hors du broker préféré', short);
  }).toPass({ timeout: 150_000, intervals: [2000, 5000, 10_000] });
});

test('saturation: what comes later is not counted with the problems', async ({ page }) => {
  const b = await block(page, 'saturation');
  await expect(b.getByTestId('fleet-upcoming-saturation')).toBeVisible();
  const upcoming = Number(await b.getByTestId('fleet-pill-saturation-upcoming').getAttribute('data-n'));
  expect(upcoming).toBeGreaterThan(0);
  await expect(b.getByTestId('fleet-env-saturation')).toHaveText('Qualification');
});

test('the title of the page is the only one to say Clusters, and Entrer opens the cluster of a block', async ({ page }) => {
  await expect(page.getByRole('heading', { name: 'Clusters', level: 1 })).toHaveCount(1);
  await block(page, 'banc');
  await enter(page, 'banc');
  await expect(page).toHaveURL(/\/c\/banc/);
});

const order = (page: Page) => page.locator('[data-testid^="fleet-block-"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.replace('fleet-block-', '')));

test('the sickest first: flotte comes before nom-long', async ({ page }) => {
  await expect(page.getByTestId('fleet-block-flotte')).toBeVisible();
  const ids = await order(page);
  expect(ids.indexOf('flotte')).toBeLessThan(ids.indexOf('nom-long'));
});

test('an environment keeps its clusters, the address keeps the filter', async ({ page }) => {
  await pickEnv(page, 'production');
  await expect(page).toHaveURL(/env=production/);
  await expect(page.getByTestId('fleet-block-flotte')).toBeVisible();
  await expect(page.getByTestId('fleet-block-demo')).toHaveCount(0);
  await page.reload();
  await openEnv(page);
  await expect(page.getByTestId('fleet-env-production')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('fleet-block-demo')).toHaveCount(0);
});

test('the search is the server\'s: a cluster by its name, and the sort by name is the server\'s too', async ({ page }) => {
  await page.getByTestId('fleet-search').fill('flotte');
  await expect(page.getByTestId('fleet-block-flotte')).toBeVisible();
  await expect(page.getByTestId('fleet-block-banc')).toHaveCount(0);
  await expect(page).toHaveURL(/q=flotte/);
  await page.getByTestId('fleet-search').fill('');
  await page.getByTestId('fleet-sort-name').click();
  await expect(page).toHaveURL(/sort=name/);
  await expect(page.getByTestId('fleet-block-banc')).toBeVisible();
  const ids = await order(page);
  expect(ids.indexOf('agents')).toBeLessThan(ids.indexOf('banc'));
});

test('perdu: unreachable is not ill, it is not known: dashed, no pastille, the cause in words, the last contact, open all the same', async ({ page }) => {
  const b = await block(page, 'perdu');
  await expect(b).toHaveAttribute('data-state', 'unreachable', { timeout: 60_000 });
  await expect(b.getByTestId('fleet-state-perdu')).toHaveText('Injoignable');
  await expect(b.getByTestId('fleet-pills-perdu')).toHaveCount(0);
  await expect(b.getByTestId('fleet-cause-perdu')).toContainText('Koncierge ne joint pas ce cluster');
  await expect(b.getByTestId('fleet-cause-perdu')).toContainText('Dernier contact');
  await expect(b.getByTestId('fleet-cause-perdu')).not.toContainText('context deadline');
  await b.getByTestId('fleet-open-perdu').click();
  await expect(page).toHaveURL(/\/c\/perdu/);
});

test('closed was never joined', async ({ page }) => {
  const b = await block(page, 'closed');
  await expect(b).toHaveAttribute('data-state', 'never', { timeout: 60_000 });
  await expect(b.getByTestId('fleet-state-closed')).toHaveText('Jamais joint');
  await expect(b.getByTestId('fleet-pills-closed')).toHaveCount(0);
});

test('nom-long: a name of 110 characters overflows nothing, and says itself whole in a bubble', async ({ page }) => {
  const b = await block(page, 'nom-long');
  const fits = await b.evaluate((el) => el.scrollWidth <= el.clientWidth + 1);
  expect(fits).toBe(true);
  await expect(b.locator('.name')).toHaveAttribute('aria-description', /cent dix caracteres pile/);
});

test('the filters that keep nothing say so, and a click shows all again', async ({ page }) => {
  await page.getByTestId('fleet-search').fill('zzz-no-such-cluster');
  await expect(page.getByTestId('fleet-nomatch')).toBeVisible();
  await page.getByTestId('fleet-clear').click();
  await expect(page.getByTestId('fleet-block-banc')).toBeVisible();
});

test('a reader sees the clusters, without the changes: the read-only badge', async ({ browser, baseURL }) => {
  const reader = await (await browser.newContext({ baseURL })).newPage();
  await login(reader, 'lecteur');
  await reader.goto('/?as=full');
  const b = await block(reader, 'banc');
  await expect(b.getByTestId('cluster-readonly-banc')).toBeVisible();
});

test('the next actions: the unreachable cluster of the production first, an operation is not an action', async ({ page }) => {
  await expect(page.getByTestId('fleet-actions')).toBeVisible();
  await expect(page.getByTestId('fleet-block-perdu')).toHaveAttribute('data-state', 'unreachable', { timeout: 60_000 });
  const lines = page.getByTestId('fleet-action');
  await expect(lines.first()).toHaveAttribute('data-cluster', 'perdu', { timeout: 60_000 });
  await expect(lines.first()).toHaveAttribute('data-kind', 'cluster_unreachable');
  // flotte: its problems are lines, its reassignment is not
  await page.getByTestId('fleet-actions-all').click();
  await expect(page.locator('[data-testid="fleet-action"][data-cluster="flotte"]').first()).toBeVisible();
  await expect(page.locator('[data-testid="fleet-action"][data-cluster="flotte"][data-kind="reassignment"]')).toHaveCount(0);
  // closed was never joined: one low line. The server cuts the lines at 200 (v29), and with the clusters of the
  // specs the total goes beyond, low lines last: the search narrows the fleet to it, so the line is there whatever the cut.
  await page.getByTestId('fleet-search').fill('closed');
  await expect(page.locator('[data-testid="fleet-action"][data-cluster="closed"][data-kind="cluster_never"]')).toHaveAttribute('data-level', 'info');
});

test('flotte: the detail lists the problems by level, with the registry that answers 401, and its brokers by rack', async ({ page }) => {
  const b = await block(page, 'flotte');
  const d = await detail(page, 'flotte');
  await expect(d).toBeVisible();
  await expect(d.getByTestId('fleet-detail-flotte-warn')).toContainText('Registre de schémas joint mais inutilisable (HTTP 401)');
  await expect(d.getByTestId('fleet-racks-flotte')).toContainText('dc-a');
  // a line leads to the tab that says more
  await d.locator('a.line[data-kind="registry_unreachable"]').click();
  await expect(page).toHaveURL(/\/c\/flotte/);
});

test('the compact density: a tile for each cluster, the same detail on a click with what is under way, the density in the address', async ({ page }) => {
  test.setTimeout(180_000); // the operations come with the memo of the cluster
  await page.getByTestId('fleet-density-dense').click();
  await expect(page).toHaveURL(/dense=1/);
  await expect(page.getByTestId('fleet-grid')).toHaveAttribute('data-density', 'dense');
  const b = await block(page, 'flotte');
  await expect(b.getByTestId('fleet-op-reassignment-flotte')).toHaveCount(0); // the body is the detail's, not the tile's
  const d = await detail(page, 'flotte');
  await expect(d).toBeVisible();
  // the operations under way are in the detail: the reassignment, the limit of rate, and the companions of the cluster
  await expect(async () => {
    await block(page, 'flotte');
    const short = { timeout: 2000 };
    await expect(d.getByTestId('fleet-op-reassignment-flotte')).toContainText('Réassignation en cours : 1 partition', short);
    await expect(d.getByTestId('fleet-op-throttle-flotte')).toContainText('sur les brokers 1, 2, 3', short);
  }).toPass({ timeout: 150_000, intervals: [2000, 5000, 10_000] });
  await expect(d.getByTestId('fleet-registry-flotte')).toContainText('joint mais inutilisable');
});

const isFleet = (u: URL) => u.pathname === '/api/v1/fleet';
const isBlocks = (u: URL) => u.pathname === '/api/v1/fleet/blocks';

/** The identifiers that the page asks the blocks for, as they are asked. */
function watchBlocks(page: Page) {
  const asked: { at: number; ids: string[] }[] = [];
  page.on('request', (r) => {
    const u = new URL(r.url());
    if (u.pathname === '/api/v1/fleet/blocks') asked.push({ at: Date.now(), ids: (u.searchParams.get('ids') ?? '').split(',') });
  });
  return asked;
}

test('the blocks that are out of view are not asked for, and come back in view they are asked for at once', async ({ page }) => {
  await page.setViewportSize({ width: 700, height: 1500 }); // one column, under the bar (the next actions are in the column, under the page at 700 px): most of the blocks are below
  const asked = watchBlocks(page);
  await page.goto('/?as=full');
  await expect(page.getByTestId('fleet-grid')).toBeVisible();
  const ids = await order(page);
  expect(ids.length).toBeGreaterThan(12);
  const last = ids[ids.length - 1];
  await expect.poll(() => asked.length, { timeout: 15_000 }).toBeGreaterThan(0);
  await page.waitForTimeout(1500); // a reading of the fleet goes by: it asks for the blocks in view only
  expect(asked.flatMap((a) => a.ids)).not.toContain(last);
  // the requests are gathered: the blocks of the first screen are not asked for one by one
  expect(asked[0].ids.length).toBeGreaterThan(1);
  // it comes into view: it is asked for
  await page.getByTestId(`fleet-block-${last}`).scrollIntoViewIfNeeded();
  await expect.poll(() => asked.flatMap((a) => a.ids), { timeout: 5000 }).toContain(last);
  // it goes away and comes back: it is asked for again at once, not at the next reading of the fleet (10 s)
  await page.getByTestId(`fleet-block-${ids[0]}`).scrollIntoViewIfNeeded();
  await page.waitForTimeout(500);
  const before = asked.length;
  await page.getByTestId(`fleet-block-${last}`).scrollIntoViewIfNeeded();
  await expect.poll(() => asked.slice(before).flatMap((a) => a.ids), { timeout: 3000 }).toContain(last);
});

test('every block in view is asked for, however many: no silent ceiling, and never more than 60 in a request', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 30_000 }); // all the blocks are in view
  const many = 150;
  await page.goto('about:blank'); // nothing of a page before this one is asked for between the watch and the goto
  await page.route(isFleet, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const model = body.items[0];
    body.items = Array.from({ length: many }, (_, i) => ({ ...model, id: `mass-${i}`, name: `Mass ${i}`, state: 'reading', counts: { severe: 0, warn: 0, info: 0, upcoming: 0 } }));
    await route.fulfill({ response: res, json: body });
  });
  await page.route(isBlocks, async (route) => {
    const ids = (new URL(route.request().url()).searchParams.get('ids') ?? '').split(',');
    await route.fulfill({ json: { blocks: ids.map((id) => ({ id, lines: [], operations: [], summary: {}, band: [] })) } });
  });
  const asked = watchBlocks(page);
  await page.goto('/?as=full');
  await expect(page.getByTestId('fleet-block-mass-149')).toBeVisible();
  await expect.poll(() => new Set(asked.flatMap((a) => a.ids)).size, { timeout: 15_000 }).toBe(many);
  for (const a of asked) expect(a.ids.length).toBeLessThanOrEqual(60);
});

test('a limit of rate more than one: every line is drawn, with its own rate', async ({ page }) => {
  await page.route(isBlocks, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    for (const b of body.blocks) {
      if (b.id === 'flotte') b.operations = [{ kind: 'throttle', rate: 12_345_678, brokers: [7, 8] }, { kind: 'throttle', rate: 23_456_789, brokers: [9] }, ...b.operations];
    }
    await route.fulfill({ response: res, json: body });
  });
  await page.goto('/?as=full');
  const b = await block(page, 'flotte');
  const lines = b.getByTestId('fleet-op-throttle-flotte');
  await expect(lines.filter({ hasText: 'sur les brokers 7, 8' })).toHaveCount(1, { timeout: 30_000 });
  await expect(lines.filter({ hasText: 'sur les brokers 9' })).toHaveCount(1);
  expect(await lines.count()).toBeGreaterThanOrEqual(2);
});

test('the counts of the fleet are beside the title, and the pastilles say their level in words', async ({ page }) => {
  const sum = page.getByTestId('fleet-syn-band');
  await expect(sum).toBeVisible();
  await expect(sum.getByTestId('fleet-summary-sentence')).toContainText(/\d+ clusters?/); // the band has no counter of clusters: its sentence says them
  for (const [id, label] of [['severe', /^à traiter$/], ['warn', /^à surveiller$/], ['info', /^pour info$/]] as const) {
    await expect(sum.getByTestId(`fleet-sum-${id}`).locator('.valeur')).toHaveText(/^\d+$/);
    await expect(sum.getByTestId(`fleet-sum-${id}`).locator('.libelle')).toHaveText(label);
  }
  await expect(page.getByRole('heading', { name: 'Clusters', level: 1 })).toHaveCount(1);
  // a pastille is a count and its level, never a bare figure; a level without problem has none
  const b = await block(page, 'saturation');
  await expect(b.getByTestId('fleet-pill-saturation-upcoming')).toContainText(/^\d+ à venir$/);
  // read in one shot: the bodies of the rows out of view come and go (H1.28), so a list of handles goes stale
  const texts = await page.locator('[data-testid^="fleet-pill-"][data-n]').allTextContents();
  expect(texts.length).toBeGreaterThan(0);
  for (const t of texts) expect(t).toMatch(/\d+ (à traiter|à surveiller|pour info|à venir)/);
  await expect(page.locator('[data-testid^="fleet-pill-"][data-n="0"]')).toHaveCount(0);
});

test('a cluster with nothing to report says so in words', async ({ page }) => {
  await page.route(isFleet, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    for (const it of body.items) if (it.id === 'saturation') it.counts = { severe: 0, warn: 0, info: 0, upcoming: 0 };
    await route.fulfill({ response: res, json: body });
  });
  await page.goto('/?as=full');
  const b = await block(page, 'saturation');
  await expect(b.getByTestId('fleet-pill-none-saturation')).toHaveText('Rien à signaler');
});

test('Connect and the registry are pastilles of the block, in words', async ({ page }) => {
  test.setTimeout(120_000);
  const b = await block(page, 'flotte');
  await expect(b.getByTestId('fleet-connect-flotte')).toContainText('Connect non configuré');
  await expect(b.getByTestId('fleet-registry-flotte')).toContainText('Registre joint mais inutilisable', { timeout: 90_000 });
  const a = await block(page, 'atelier');
  await expect(a.getByTestId('fleet-connect-atelier')).not.toContainText('non configuré');
  await expect(a.getByTestId('fleet-registry-atelier')).toContainText('Registre');
});

test('perdu: the last figures known are said so, with the time', async ({ page }) => {
  const b = await block(page, 'perdu');
  await expect(b).toHaveAttribute('data-state', 'unreachable', { timeout: 60_000 });
  await expect(b.getByTestId('fleet-stale-perdu')).toContainText(/Derniers chiffres connus, à /);
});

test('the bubbles say how the clusters and the actions are ordered, and that an undeclared environment is last', async ({ page }) => {
  const sort = page.getByTestId('fleet-bar').locator('[role="note"]');
  await expect(sort).toHaveAttribute('aria-label', /non déclaré est rangé en dernier|non déclaré.*dernier/);
  await expect(sort).toHaveAttribute('aria-label', /injoignable compte comme un à traiter/);
  const actions = page.getByTestId('fleet-actions').locator('[role="note"]');
  await expect(actions).toHaveAttribute('aria-label', /non déclaré est rangé en dernier/);
});

test('every way out of a line of the detail has the pictogram of the tab it arrives on, before the arrow', async ({ page }) => {
  const b = await block(page, 'flotte');
  const d = await detail(page, 'flotte');
  const marks = d.getByTestId('fleet-go');
  await expect(marks.first()).toBeVisible({ timeout: 90_000 });
  for (const m of await marks.all()) {
    await expect(m.getByTestId('fleet-go-picto')).toHaveCount(1);
    await expect(m).toHaveAttribute('data-picto', /^(overview|cylinder|people|flow|reassign|bell|shield|schema|plug)$/);
    await expect(m).toContainText('↗');
  }
  const lines = page.getByTestId('fleet-action');
  await expect(lines.first()).toBeVisible();
  await expect(lines.first().getByTestId('fleet-go')).toHaveCount(1);
});

test('the reading of the fleet that fails: a clear message and a way to try again, then the last blocks and since when', async ({ page }) => {
  // at the first reading
  await page.route(isFleet, (route) => route.abort());
  await page.goto('/?as=full');
  await expect(page.getByTestId('fleet-error')).toContainText('Impossible de lire la flotte');
  await page.unroute(isFleet);
  await page.getByTestId('fleet-retry').click();
  await expect(page.getByTestId('fleet-grid')).toBeVisible();
  await expect(page.getByTestId('fleet-error')).toHaveCount(0);
  // later: the blocks stay, and the page says since when it fails
  await expect(page.getByTestId('fleet-block-banc')).toBeVisible();
  await page.route(isFleet, (route) => route.abort());
  await expect(page.getByTestId('fleet-failing')).toContainText('Relecture en échec depuis', { timeout: 30_000 });
  await expect(page.getByTestId('fleet-block-banc')).toBeVisible();
  await page.unroute(isFleet);
  await expect(page.getByTestId('fleet-failing')).toHaveCount(0, { timeout: 30_000 });
});

test('a memo that cannot be made again is not shown as fresh: the date of the state, the reading that fails, no colour', async ({ page }) => {
  await page.route(isFleet, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    for (const it of body.items) if (it.id === 'banc') Object.assign(it, { memo_at: Date.now() - 600_000, failing_since: Date.now() - 300_000 });
    await route.fulfill({ response: res, json: body });
  });
  await page.goto('/?as=full');
  const b = await block(page, 'banc');
  await expect(b.getByTestId('fleet-memo-stale-banc')).toContainText('relecture en échec');
  await expect(b.getByTestId('fleet-memo-stale-banc')).toContainText('État du');
  await expect(b.getByTestId('fleet-pills-banc')).toHaveClass(/stale/);
  const other = await block(page, 'agents');
  await expect(other.getByTestId('fleet-memo-stale-agents')).toHaveCount(0);
});
