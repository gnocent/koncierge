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

/** The row of a cluster alone on the Drawing (the search keeps it), with the column of its detail. */
async function firstRow(page: Page, id: string) {
  await page.goto(`/?q=${id}&cluster=${id}`);
  const b = page.getByTestId(`fleet-block-${id}`);
  await expect(b).toBeVisible({ timeout: 60_000 });
  return b;
}

/** The detail of a cluster chosen by the address, in the right column: its body is asked for though it is out of view. */
async function firstDetail(page: Page, id: string) {
  await page.goto(`/?cluster=${id}`);
  const d = page.getByTestId(`fleet-detail-${id}`);
  await expect(d).toBeVisible({ timeout: 60_000 });
  return d;
}

type FirstCluster = { id: string; name: string; counts: { upcoming: number } };
const firstServed = async (page: Page, id: string): Promise<FirstCluster> => ((await (await page.request.get('/api/v1/fleet')).json()).items as FirstCluster[]).find((c) => c.id === id)!;

const firstOrder = (page: Page) => page.locator('[data-testid^="fleet-table-row-"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.replace('fleet-table-row-', '')));
const order = (page: Page) => page.locator('[data-testid^="fleet-block-"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.replace('fleet-block-', '')));

test('flotte: the reassignment and the limit of rate are operations, the lag that is absorbed has its own line, and the leaders their share', async ({ page }) => {
  test.setTimeout(180_000); // the ten minutes of the gap of leaders pass in the replay of the cluster
  const d = await firstDetail(page, 'flotte'); // the chosen cluster is read again as long as it is chosen
  await expect(d.getByTestId('fleet-op-reassignment-flotte')).toContainText('Réassignation en cours : 1 partition', { timeout: 150_000 });
  await expect(d.getByTestId('fleet-op-throttle-flotte')).toContainText('sur les brokers 1, 2, 3', { timeout: 150_000 });
  const resorbing = d.getByTestId('fleet-resorbing-flotte');
  await expect(resorbing).toContainText('En résorption : absorbé dans', { timeout: 150_000 });
  await expect(resorbing).toContainText('reindex');
  await expect(resorbing).toHaveAttribute('href', /\/c\/flotte\/g\/reindex$/);
  await expect(d.getByTestId('fleet-detail-leaders_off-flotte')).toHaveText(/^\d+(,\d+)?\s%\sde leaders déplacés$/, { timeout: 150_000 });
});

test('saturation: what comes later is not counted with the problems', async ({ page }) => {
  const b = await firstRow(page, 'saturation');
  await expect(b.getByRole('button')).toHaveAttribute('title', /Qualification/);
  const served = await firstServed(page, 'saturation');
  expect(served.counts.upcoming).toBeGreaterThan(0);
  // among the points of attention, what comes later says so in its words and is not painted as a problem to act on
  await page.goto('/');
  const ahead = page.getByTestId('fleet-park-ahead');
  await expect(ahead).toBeVisible({ timeout: 60_000 });
  if (await ahead.locator('button.plus').count()) await ahead.locator('button.plus').click();
  const later = ahead.locator(`a[title="${served.name}"]`).filter({ hasText: 'bientôt' }).first();
  await expect(later).toBeVisible();
  await expect(later.locator('.bad')).toHaveCount(0);
});

test('the title of the page is the only one to say Clusters, and Entrer opens the cluster of a block', async ({ page }) => {
  await expect(page.getByRole('heading', { name: 'Clusters', level: 1 })).toHaveCount(1);
  await block(page, 'banc');
  await enter(page, 'banc');
  await expect(page).toHaveURL(/\/c\/banc/);
});

test('the sickest first: flotte comes before nom-long', async ({ page }) => {
  await page.goto('/?as=table'); // the table without a sort of its own keeps the order of the server
  await expect(page.getByTestId('fleet-table-row-flotte')).toBeVisible();
  const ids = await firstOrder(page);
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
  await page.getByTestId('fleet-view-table').click();
  await page.getByTestId('sort-name').click();
  await expect(page).toHaveURL(/sort=name/);
  await expect(page.getByTestId('fleet-table-row-banc')).toBeVisible();
  const ids = await firstOrder(page);
  expect(ids.indexOf('agents')).toBeLessThan(ids.indexOf('banc'));
});

test('perdu: unreachable is to act on: hatched and dashed, the cause in words, the last contact, open all the same', async ({ page }) => {
  const b = await firstRow(page, 'perdu');
  await expect(b).toContainText(/Injoignable depuis/, { timeout: 60_000 });
  await expect(b).toHaveAttribute('data-level', 'bad');
  await expect(b.getByRole('button')).toHaveAttribute('aria-label', /à traiter$/);
  await expect(b.locator('rect[fill="url(#gd-missing)"]').first()).toBeAttached();
  const d = page.getByTestId('fleet-detail-perdu');
  await expect(d.getByTestId('fleet-detail-cause-perdu')).toContainText('n’a pas répondu');
  await expect(d.getByTestId('fleet-detail-cause-perdu')).not.toContainText('context deadline');
  await expect(d.getByTestId('fleet-detail-read_at-perdu')).toBeVisible();
  await d.getByTestId('fleet-detail-open-perdu').click();
  await expect(page).toHaveURL(/\/c\/perdu/);
});

test('closed was never joined', async ({ page }) => {
  const b = await firstRow(page, 'closed');
  await expect(b).toContainText('Jamais joint depuis sa déclaration', { timeout: 60_000 });
  await expect(b).toContainText('Jamais joint');
  await expect(b).toHaveAttribute('data-level', 'warn');
  await expect(page.getByTestId('fleet-detail-closed')).toBeVisible();
  await expect(page.getByTestId('fleet-detail-read_at-closed')).toHaveCount(0);
});

test('nom-long: a name of 110 characters overflows nothing, and says itself whole in a bubble', async ({ page }) => {
  const b = await firstRow(page, 'nom-long');
  const card = page.getByTestId('fleet-card');
  expect(await card.evaluate((el) => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
  const row = (await b.boundingBox())!;
  const name = (await b.getByTestId('fleet-enter-nom-long').boundingBox())!;
  expect(name.x + name.width).toBeLessThanOrEqual(row.x + row.width);
  await expect(b.getByTestId('fleet-enter-nom-long')).toHaveAttribute('title', /cent dix caracteres pile/);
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
  const d = await firstDetail(reader, 'banc');
  await expect(d.getByTestId('fleet-detail-access-banc')).toHaveText('lecture seule');
});

test('the next actions: the unreachable cluster of the production first, an operation is not an action', async ({ page }) => {
  const points = page.getByTestId('fleet-points');
  await expect(points).toBeVisible({ timeout: 60_000 });
  const perdu = (await firstServed(page, 'perdu')).name;
  const lines = page.getByTestId('fleet-park-act').locator('a');
  await expect(lines.first()).toHaveAttribute('title', perdu, { timeout: 60_000 });
  await expect(lines.first()).toHaveAttribute('href', '/c/perdu');
  // flotte: its problems are lines, its reassignment is not
  for (const more of await points.locator('button.plus').all()) await more.click();
  await expect(points.locator('a[href^="/c/flotte"]').first()).toBeVisible({ timeout: 60_000 });
  await expect(points).not.toContainText('Réassignation');
  // closed was never joined: one medium line, on its row when the search narrows the fleet to it
  const b = await firstRow(page, 'closed');
  await expect(b).toContainText('Jamais joint depuis sa déclaration');
  await expect(b).toHaveAttribute('data-level', 'warn');
});

test('flotte: the detail lists the problems by level, with the registry that answers 401, and its brokers by rack', async ({ page }) => {
  test.setTimeout(120_000);
  const b = await firstRow(page, 'flotte');
  await expect(b).toContainText('dc-a', { timeout: 90_000 });
  const d = page.getByTestId('fleet-detail-flotte');
  await expect(d.getByTestId('fleet-detail-registry-flotte')).toContainText('joint mais inutilisable', { timeout: 90_000 });
  await expect(d.locator('.box a').first()).toBeVisible();
  // the registry is one of its points, with the status it answers, and the line leads to the tab that says more
  await page.goto('/');
  const flotte = (await firstServed(page, 'flotte')).name;
  const points = page.getByTestId('fleet-points');
  await expect(points).toBeVisible({ timeout: 60_000 });
  for (const more of await points.locator('button.plus').all()) await more.click();
  const line = points.locator('a[title*="HTTP 401"], a:has-text("HTTP 401")').first();
  await line.click();
  await expect(page).toHaveURL(/\/c\/flotte/);
});

test('the Drawing, where the old compact address leads, leaves what is under way to the detail of the cluster clicked, and the view stays in the address', async ({ page }) => {
  test.setTimeout(180_000); // the operations come with the memo of the cluster
  await page.goto('/?dense=1&q=flotte');
  await expect(page).not.toHaveURL(/dense=/);
  const b = await block(page, 'flotte');
  await expect(b).toBeVisible();
  await expect(b).not.toContainText('Réassignation en cours'); // the operations are the detail's, not the drawing's
  await page.getByTestId('fleet-view-table').click();
  await expect(page).toHaveURL(/as=table/);
  await page.getByTestId('fleet-table-row-flotte').click();
  const d = page.getByTestId('fleet-detail-flotte');
  await expect(d).toBeVisible();
  // the operations under way are in the detail: the reassignment, the limit of rate, and the companions of the cluster
  await expect(d.getByTestId('fleet-op-reassignment-flotte')).toContainText('Réassignation en cours : 1 partition', { timeout: 150_000 });
  await expect(d.getByTestId('fleet-op-throttle-flotte')).toContainText('sur les brokers 1, 2, 3', { timeout: 150_000 });
  await expect(d.getByTestId('fleet-detail-registry-flotte')).toContainText('joint mais inutilisable');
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

/** A cluster chosen by the address: its detail in the right column (v059). */
async function secondDetail(page: Page, id: string) {
  await page.goto(`/?cluster=${id}`);
  const d = page.getByTestId(`fleet-detail-${id}`);
  await expect(d).toBeVisible({ timeout: 60_000 });
  return d;
}

/** The fleet narrowed to one cluster: five at most are drawn one a row. */
async function secondRow(page: Page, id: string) {
  await page.goto(`/?q=${id}&cluster=${id}`);
  const b = page.getByTestId(`fleet-block-${id}`);
  await expect(b).toBeVisible({ timeout: 60_000 });
  return b;
}

// v059: the screen counts over every cluster, so every body is read, in view or not (F3 § 3).
test('the blocks out of view are asked for too, gathered, and again at the next reading', async ({ page }) => {
  await page.setViewportSize({ width: 700, height: 600 });
  const asked = watchBlocks(page);
  await page.goto('/');
  await expect(page.getByTestId('fleet-card')).toBeVisible();
  await expect.poll(async () => (await order(page)).length).toBeGreaterThan(12);
  const ids = await order(page);
  const last = ids[ids.length - 1];
  await expect(page.getByTestId(`fleet-block-${last}`)).not.toBeInViewport();
  await expect.poll(() => asked.flatMap((a) => a.ids), { timeout: 15_000 }).toContain(last);
  // the requests are gathered: the blocks are not asked for one by one
  expect(asked[0].ids.length).toBeGreaterThan(1);
  // its body may change while it is away: the next reading of the fleet (10 s) asks for it again
  const before = asked.length;
  await expect.poll(() => asked.slice(before).flatMap((a) => a.ids), { timeout: 20_000 }).toContain(last);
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
  const d = await secondDetail(page, 'flotte');
  const lines = d.getByTestId('fleet-op-throttle-flotte');
  await expect(lines.filter({ hasText: 'sur les brokers 7, 8' })).toHaveCount(1, { timeout: 30_000 });
  await expect(lines.filter({ hasText: 'sur les brokers 9' })).toHaveCount(1);
  expect(await lines.count()).toBeGreaterThanOrEqual(2);
});

test('the counts of the fleet are beside the title, and each cluster says its level in words', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Parc des clusters', level: 1 })).toHaveCount(1);
  await expect(page.getByTestId('fleet-indicators')).toBeVisible();
  // the pill of the title is a count and its level, never a bare figure, and it counts the clusters drawn red
  const pill = page.getByTestId('state-pill');
  await expect(pill).toContainText(/\d+ à traiter/);
  await expect.poll(async () => (await pill.textContent())!.match(/(\d+) à traiter/)?.[1]).toBe(String(await page.locator('[data-testid^="fleet-block-"][data-level="bad"]').count()));
  await expect(page.getByTestId('fleet-points')).toBeVisible();
  // every cluster says its level in words, for who does not see the colour
  const names = await page.locator('[data-testid^="fleet-block-"] [role="button"]').evaluateAll((els) => els.map((e) => e.getAttribute('aria-label') ?? ''));
  expect(names.length).toBeGreaterThan(0);
  for (const n of names) expect(n).toMatch(/, (à traiter|à surveiller|sain|pas lu)$/);
  // what comes later is said in words on the line of its cluster, and is counted with the points
  const b = await secondRow(page, 'saturation');
  await expect(b).toContainText(/\d+\s*à venir/);
});

test('a cluster with nothing to report says so in words', async ({ page }) => {
  await page.route(isFleet, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    for (const it of body.items) if (it.id === 'saturation') Object.assign(it, { counts: { severe: 0, warn: 0, info: 0, upcoming: 0 }, level: { state: 'ok' } });
    await route.fulfill({ response: res, json: body });
  });
  await page.route(isBlocks, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    for (const b of body.blocks) if (b.id === 'saturation') b.lines = [];
    await route.fulfill({ response: res, json: body });
  });
  const b = await secondRow(page, 'saturation');
  await expect(b).toHaveAttribute('data-level', 'ok');
  await expect(b).toContainText('Aucun point d’attention');
});

// v059: a companion with nothing wrong is left to the cluster; the column names the one that fails (F3 § 4).
test('a registry that fails is said in words in the column, a companion with nothing wrong is not', async ({ page }) => {
  test.setTimeout(120_000);
  const d = await secondDetail(page, 'flotte');
  await expect(d.getByTestId('fleet-detail-registry-flotte')).toContainText('joint mais inutilisable', { timeout: 90_000 });
  await expect(d).toContainText('Registre');
  await expect(d.getByTestId('fleet-detail-connect-flotte')).toHaveCount(0); // not configured: nothing wrong
  const a = await secondDetail(page, 'atelier');
  await expect(a.getByTestId('fleet-detail-topics-atelier')).toBeVisible();
  await expect(a).not.toContainText('non configuré');
});

test('perdu: the last figures known are said so, with the time', async ({ page }) => {
  const d = await secondDetail(page, 'perdu');
  await expect(d.getByTestId('fleet-detail-cause-perdu')).toBeVisible({ timeout: 60_000 });
  await expect(d.getByTestId('fleet-detail-topics-perdu')).toBeVisible();
  await expect(d).toContainText('lu à');
  await expect(d.getByTestId('fleet-detail-read_at-perdu')).toContainText(/\d{2}:\d{2}/);
  await expect(page.getByTestId('fleet-block-perdu')).toHaveAttribute('data-level', 'bad');
});

test('the bubble of the title says how the clusters and the points are ordered, and that an undeclared environment is last', async ({ page }) => {
  await page.goto('/');
  // The button that explains the screen carries the bubble of the title.
  await page.getByTestId('aide-bouton').hover();
  const help = page.locator('#tip-bubble');
  await expect(help).toContainText('Le plus malade d’abord');
  await expect(help).toContainText(/non déclaré est rangé en dernier/);
  await expect(help).toContainText(/injoignable compte comme un à traiter/);
  await expect(help).toContainText(/rangé par sujet, ceux qui portent sur un objet marqué critique d’abord/);
});

// v059: the shortcuts to the tabs left the column (F3 § 4); what stays is a pictogram on every point and the arrow on every way in.
test('every point of the column has its pictogram and leads somewhere, and every way in has its arrow', async ({ page }) => {
  const d = await secondDetail(page, 'flotte');
  await expect(d.locator('.box > *').first()).toBeVisible({ timeout: 90_000 });
  for (const li of await d.locator('.box > *').all()) await expect(li.locator('svg').first()).toBeVisible();
  for (const id of ['enter', 'alerts']) {
    await expect(d.getByTestId(`fleet-detail-${id}-flotte`)).toContainText('↗');
  }
  await page.goto('/');
  const lines = page.getByTestId('fleet-points').locator('.li > a');
  await expect(lines.first()).toBeVisible({ timeout: 60_000 });
  for (const li of await lines.all()) {
    await expect(li.locator('svg').first()).toBeVisible();
    await expect(li).toHaveAttribute('href', /^\/c\//);
  }
});

test('the reading of the fleet that fails: a clear message and a way to try again, then the last blocks and since when', async ({ page }) => {
  // at the first reading
  await page.route(isFleet, (route) => route.abort());
  await page.goto('/');
  await expect(page.getByTestId('fleet-error')).toContainText('Impossible de lire la flotte');
  await page.unroute(isFleet);
  await page.getByTestId('fleet-retry').click();
  await expect(page.getByTestId('fleet-card')).toBeVisible();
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
  const b = await secondRow(page, 'banc');
  // chosen by its address, the card shows the loupe in place of the date: its bubble says the sentence
  await expect(b.getByRole('button')).toHaveAttribute('title', /état de .*\d{2}:\d{2}, lecture en échec/);
  await expect(b).toHaveCSS('filter', 'grayscale(1)');
  // among the whole fleet too, and the column says it
  const d = await secondDetail(page, 'banc');
  await expect(d.getByTestId('fleet-detail-stale-banc')).toContainText('lecture en échec');
  await expect(page.getByTestId('fleet-block-banc')).toHaveCSS('filter', 'grayscale(1)');
  await expect(page.getByTestId('fleet-block-agents')).toHaveCSS('filter', 'none');
});
