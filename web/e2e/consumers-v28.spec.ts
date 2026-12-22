import { test, expect, type Page } from '@playwright/test';
import { openMenu, view } from './frame-helpers';
import { expectSummaryBand } from './communs-band';
import { login, scenario } from './helpers';
import { openFilters, readsTwoTopics, crossingUrl, crossingTab, expectCrossingView } from './conso-helpers';

// The consumers of v28 (lot 5), one `describe` a step. `kafka4-replay` has 72 hours of history (serve.sh), `storm` rebalances, `demo`
// the groups billing and analytics, `wide` an archive that reads 2,000 topics.
const REPLAY = 'kafka4-replay';

test.beforeEach(async ({ page }) => {
  await login(page);
});

interface LagGrid {
  from: number;
  step: number;
  hours: number;
  read_rate?: number;
  at: number;
  rows: { partition: number; cells: (number | null)[]; produced?: (number | null)[]; read?: (number | null)[] }[];
}

/** Waits for the replay of the cluster to be over: its clock is at the date of the browser, and the pages ask for the period that ends now. */
async function replayed(page: Page) {
  await expect
    .poll(async () => ((await (await page.request.get(`/api/v1/clusters/${REPLAY}/groups/clickstream-agg/lag-grid`, { params: { topic: 'clickstream' } })).json()) as LagGrid).at, {
      timeout: 200_000,
      intervals: [2000],
    })
    .toBeGreaterThan(Date.now() - 120_000);
}

/** Opens a page and gives the answer of the grid of the lag that it asked for. */
async function gridOf(page: Page, path: string): Promise<LagGrid> {
  const asked = page.waitForResponse((r) => r.url().includes('/lag-grid'), { timeout: 120_000 });
  await page.goto(path);
  return (await (await asked).json()) as LagGrid;
}

test.describe('step 1: the heatmap of the group follows the band', () => {
  test.setTimeout(300_000);

  test('12 columns of 5 minutes for 1 h, 96 of 15 minutes for 24 h, the legend in time', async ({ page }) => {
    await replayed(page);

    // 0.57: the heatmap is the third band of the Trajectoire; it asks one grid of the lag over the columns of the band above.
    const hour = await gridOf(page, `/c/${REPLAY}/g/clickstream-agg?view=topics&sub=trajectory&win=1h`);
    expect(hour.rows[0].cells).toHaveLength(hour.hours);
    // The page asks for the rate of the whole topic only (rates=read): no series of speeds by row. With rates=1 the speeds ride with the rows.
    expect(hour.rows[0].produced).toBeUndefined();
    expect(hour.read_rate ?? 0).toBeGreaterThan(0);
    const to = Date.now();
    const full = (await (await page.request.get(`/api/v1/clusters/${REPLAY}/groups/clickstream-agg/lag-grid`, { params: { topic: 'clickstream', from: to - 3_600_000, to, cols: 12, rates: 1 } })).json()) as LagGrid;
    expect(full.rows[0].produced).toHaveLength(12);
    expect(full.rows[0].read).toHaveLength(12);
    const heat = page.getByTestId('group-trajectory-heat');
    await expect(heat.getByTestId('group-trajectory-heat-group').first()).toBeVisible({ timeout: 30_000 });

    const day = await gridOf(page, `/c/${REPLAY}/g/clickstream-agg?view=topics&sub=trajectory`);
    expect(day.rows[0].cells).toHaveLength(day.hours);
    expect(day.hours).toBeGreaterThan(hour.hours);
    await expect(heat.getByTestId('group-trajectory-heat-group').first()).toBeVisible({ timeout: 30_000 });
  });

  test('a period longer than the history still draws the heatmap of the trajectory', async ({ page }) => {
    await replayed(page);
    // clickstream-agg reads, and the cluster keeps 72 h: a week has columns before the history. (The « h sans historique » sentence is gone with the former heatmap.)
    await page.goto(`/c/${REPLAY}/g/clickstream-agg?view=topics&sub=trajectory&win=7d`);
    await expect(page.getByTestId('group-trajectory-heat').getByTestId('group-trajectory-heat-group').first()).toBeVisible({ timeout: 30_000 });
  });
});

test.describe('step 2b: the map of the topics read', () => {
  test('a group that reads thousands of topics draws the 200 partitions most behind and counts the others', async ({ page }) => {
    // `archive` of `wide` reads 2,000 topics and is stopped: nothing is read, so no lag has a delay and the tiles are grey.
    await page.goto('/c/wide/g/archive?view=topics&by=topic');
    await expect(page.getByTestId('group-axis-map')).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId('group-axis-map-tile')).toHaveCount(200, { timeout: 30_000 });
    await expect(page.getByTestId('group-axis-map-more')).toContainText('partitions de plus');
    // A click on a tile opens its sheet on the right.
    const tile = page.getByTestId('group-axis-map-tile').first();
    const topic = (await tile.getAttribute('data-topic')) ?? '';
    expect(topic).not.toBe('');
    await tile.click();
    await expect(page.getByTestId('group-part-sheet')).toHaveAttribute('data-topic', topic);
    await page.getByTestId('group-part-sheet-close').click();
  });

  test('the sub-views of the lag are blocks kept in the address: the map and the trajectory', async ({ page }) => {
    // billing is up to date on orders, analytics is stopped with lag; both read one topic, which has no map of topics.
    await page.goto('/c/banc/g/analytics?view=topics&by=topic');
    await expect(page.locator('[data-testid="group-axis-map-tile"][data-topic="orders"]').first()).toBeVisible({ timeout: 30_000 });
    await page.getByTestId('group-sub-trajectory').click();
    await expect(page).toHaveURL(/sub=trajectory/);
    await expect(page.getByTestId('group-trajectory')).toBeVisible();
    await page.getByTestId('group-sub-map').click();
    await expect(page.getByTestId('group-axis-map')).toBeVisible();
  });
});

test.describe('step 2c: the sub-views of the lag', () => {
  test('the lag in messages: one table of the partitions read, a row each with its member, under titles, the topic leading to the crossing', async ({ page }) => {
    // analytics is stopped on orders (6 partitions, nobody holds them); billing keeps up with two members.
    await page.goto('/c/banc/g/analytics?view=topics&sub=map&form=table');
    const table = page.getByTestId('group-lag-table');
    const orders = page.locator('[data-testid="group-lag-row"][data-topic="orders"]');
    await expect(orders.first()).toBeVisible({ timeout: 30_000 });
    await expect(orders).toHaveCount(6);
    await expect(table.locator('thead')).toContainText('Partition');
    await expect(table.locator('thead')).toContainText('Retard');
    await expect(table.locator('thead')).toContainText('Membre');
    await expect(orders.first()).toContainText('personne');
    await expect(page.getByTestId('group-lag-legend')).toContainText('Une ligne par partition lue');
    await expect(orders.first().getByRole('link', { name: /orders/ })).toHaveAttribute('href', /\/c\/banc\/g\/analytics\/t\/orders/);

    await page.goto('/c/banc/g/billing?view=topics&sub=messages'); // the old address folds into the table form of the map
    await expect(page.getByTestId('group-lag-row').first().locator('td.member')).toContainText('billing-', { timeout: 30_000 });
    await expect(page.getByTestId('group-sub-map')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('group-form-table')).toHaveAttribute('aria-pressed', 'true');
    await page.goto('/c/banc/g/billing?view=time'); // view=time of before the tabs opens the lag, on the map
    await expect(page.getByTestId('group-view-topics')).toHaveAttribute('aria-current', 'page');
    await expect(page.getByTestId('group-sub-map')).toHaveAttribute('aria-pressed', 'true');
  });

  test('the lag in time: the tiles of a topic open the sheet of their partition, with the two shortcuts', async ({ page }) => {
    // 0.57: the former « Temps » rows are the tiles of the map; the sheet of a partition leads to the topic and to the crossing.
    await page.goto('/c/banc/g/analytics?view=time');
    const tiles = page.locator('[data-testid="group-axis-map-tile"][data-topic="orders"]');
    await expect(tiles.first()).toBeVisible({ timeout: 30_000 });
    await expect(tiles).toHaveCount(6);
    await tiles.first().click();
    await expect(page.getByTestId('group-part-sheet')).toHaveAttribute('data-topic', 'orders');
    await page.getByTestId('group-part-sheet-menu-more').click();
    await expect(page.getByTestId('group-part-sheet-topic-link')).toHaveAttribute('href', /\/c\/banc\/t\/orders/);
    await expect(page.getByTestId('group-part-sheet-crossing')).toHaveAttribute('href', /\/c\/banc\/g\/analytics\/t\/orders/);
  });

  test('the positions of the group are exported as the page holds them', async ({ page }) => {
    await page.goto('/c/banc/g/analytics?view=messages');
    await expect(page.getByTestId('group-partition').first()).toBeVisible({ timeout: 30_000 });
    await page.getByTestId('export-button').click();
    await expect(page.getByTestId('export-file')).toContainText('group-positions');
    const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
    const text = await (await import('node:fs/promises')).readFile((await download.path()) ?? '', 'utf8');
    expect(text).toContain('topic,partition,member,commit,end,lag');
    expect(text.split('\r\n').filter((l) => l.startsWith('orders,'))).toHaveLength(6);
  });

  test('a group past the end of its log does not say "up to date" in its legend, nor "0 message" beside a distance', async ({ page }) => {
    test.setTimeout(150_000);
    // 0.57: the sign of a position past the end of the log is on the tile of the map; the legend and the cards of the former members view are gone.
    await page.goto('/c/rewind/g/audit-archivage?view=topics&by=topic');
    await expect(page.getByTestId('group-pg-note-beyond')).toBeVisible({ timeout: 100_000 });
    await expect(page.locator('[data-testid="group-axis-map-tile"][data-sign="beyond"]').first()).toBeVisible();
    await page.goto('/c/rewind/g/audit-archivage?view=members&sub=balance');
    const topic = page.getByTestId('group-topic-audit.evenements');
    await expect(topic).toContainText('au-delà de la fin de', { timeout: 100_000 });
    await expect(topic).not.toContainText('0 message de retard');
  });
});

test.describe('step 3a: the members', () => {
  test('a block for each member, one block for each machine; one machine says so', async ({ page }) => {
    // billing of `banc` has two members, which the simulator puts on one address.
    // 0.57: the former treemap and machines of the members are the map of the lag by member and by machine; the balance is the view of the members.
    await page.goto('/c/banc/g/billing?view=members&sub=treemap');
    await expect(page.getByTestId('group-axis-map')).toBeVisible({ timeout: 30_000 });
    await expect(page).toHaveURL(/view=topics/);
    await expect(page.getByTestId('group-axis-map-block')).toHaveCount(2);
    await expect(page.getByTestId('group-axis-map-block').first()).toHaveAttribute('data-value', /./);
    await page.goto('/c/banc/g/billing?view=members&sub=machines');
    await expect(page.getByTestId('group-axis-map-block')).toHaveCount(1, { timeout: 30_000 });
    await page.goto('/c/banc/g/billing?view=members&sub=time');
    await expect(page.getByTestId('group-sub-balance')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('balance-member')).toHaveCount(2);

    // Two machines, forced on a real answer: two blocks.
    await page.route(/\/api\/v1\/clusters\/banc\/groups\/billing(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.group.members.forEach((m: { client_host: string }, i: number) => (m.client_host = `/10.160.62.${11 + i}`));
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/banc/g/billing?view=members&sub=machines');
    await expect(page.getByTestId('group-axis-map-block')).toHaveCount(2, { timeout: 30_000 });
    await expect(page.getByTestId('group-axis-map-block').first()).toHaveAttribute('data-value', /10\.160\.62\.1[12]/);
  });

  test('the address of before the tabs, view=messages, opens the members by member; a manual group has no sub-view', async ({ page }) => {
    await page.goto('/c/banc/g/billing?view=messages');
    await expect(page.getByTestId('group-view-members')).toHaveAttribute('aria-current', 'page');
    await expect(page.getByTestId('group-sub-balance')).toHaveAttribute('aria-pressed', 'true');
    await page.goto('/c/manual/g/ledger-sink?view=members');
    await expect(page.getByTestId('group-committed')).toBeVisible({ timeout: 30_000 });
    await expect(page.locator('[data-testid^="group-sub-"]:not([data-testid$="-icon"])')).toHaveCount(0);
  });
});

test.describe('step 4: the history with the bands of the rebalances', () => {
  test('the rebalances of a group are bands over its curves and its heatmap, each with a badge that leads to its detail', async ({ page }) => {
    test.setTimeout(150_000);
    // stock-reservations of `storm` loses a member and gets it back every two minutes, read in __consumer_offsets at their exact time.
    await expect
      .poll(async () => (await (await page.request.get('/api/v1/clusters/storm/groups/stock-reservations')).json()).summary?.rebalances?.count ?? 0, { timeout: 90_000, intervals: [1000] })
      .toBeGreaterThanOrEqual(5);
    await page.goto('/c/storm/g/stock-reservations?view=activity');
    const changes = page.getByTestId('group-change');
    await expect(changes.first()).toBeVisible({ timeout: 30_000 });
    const n = await page.locator('[data-testid="group-change"][data-type="group_rebalanced"]').count();
    expect(n).toBeGreaterThanOrEqual(5);
    // A light list: the time, the cause in a few words, and the link to its detail in the tab of the rebalances.
    const first = page.locator('[data-testid="group-change"][data-type="group_rebalanced"]').first();
    await expect(first).toContainText(/un membre est (parti|arrivé)/);
    await expect(first.getByTestId('group-change-detail')).toHaveAttribute('href', /^(?=.*view=activity)(?=.*[?&]rb=\d+)/);
    // 0.57: the rebalances are the episodes of the Trajectoire (the curves, the heatmap and the pills of their bands are gone from the lag of a group).
    // The chronicle is written: two episodes kept by the Trajectoire (growing_lag, retention_risk), one it leaves out, and an event.
    const now = Date.now();
    const obj = { kind: 'group', name: 'stock-reservations' };
    await page.route('**/chronicle?*', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.items = [
        { source: 'episode', type: 'growing_lag', ts_lo: now - 40 * 60_000, ts: now - 30 * 60_000, object: obj, relation: 'self' },
        { source: 'episode', type: 'retention_risk', ts_lo: now - 20 * 60_000, ts: now, ongoing: true, object: obj, relation: 'self' },
        { source: 'episode', type: 'group_stalled', ts_lo: now - 50 * 60_000, ts: now - 45 * 60_000, object: obj, relation: 'self' },
        { source: 'event', type: 'group_rebalanced', ref: 7, ts: now - 10 * 60_000, object: obj, relation: 'self' },
      ];
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/storm/g/stock-reservations?view=topics&sub=trajectory');
    await expect(page.getByTestId('group-trajectory')).toBeVisible({ timeout: 30_000 });
    const kept = ['growing_lag', 'retention_risk'];
    await expect(page.getByTestId('group-trajectory-episode')).toHaveCount(kept.length, { timeout: 30_000 });
    await expect(page.locator('[data-testid="group-trajectory-episode"]:not([data-type="growing_lag"]):not([data-type="retention_risk"])')).toHaveCount(0);
    // The event is drawn as a mark of the rebalances, which leads to the tab of the activity.
    const mark = page.getByTestId('group-trajectory-rebalance');
    await expect(mark).toHaveCount(1, { timeout: 30_000 });
    await expect(mark).toBeVisible();
    await expect(mark).toHaveAttribute('href', /view=activity/);
    await expect(mark).toHaveAttribute('href', /[?&]rb=/);
  });
});

test.describe('step 5: the tab of the rebalances', () => {
  const group = 'stock-reservations';
  const rebalances = async (page: import('@playwright/test').Page) => {
    await expect
      .poll(async () => (await (await page.request.get(`/api/v1/clusters/storm/groups/${group}`)).json()).summary?.rebalances?.count ?? 0, { timeout: 90_000, intervals: [1000] })
      .toBeGreaterThanOrEqual(5);
  };

  test('a line a rebalance, the most recent first, opened on its members and on the partitions that moved', async ({ page }) => {
    test.setTimeout(150_000);
    await rebalances(page);
    await page.goto(`/c/storm/g/${group}?view=rebalances`);
    await view(page, 'group-rebalances-view-table');
    const lines = page.getByTestId('group-rebalance');
    await expect(lines.first()).toBeVisible({ timeout: 30_000 });
    await expect.poll(() => lines.count(), { timeout: 60_000 }).toBeGreaterThanOrEqual(3);
    const first = lines.first();
    // The entries of the chronicle are lines above the rebalances in the frieze: a line reads its members when it comes into view.
    await first.scrollIntoViewIfNeeded();
    // Folded: the time, the length (what the event says: 48 s on this preset, or not known), the cause, the generation, the partitions moved,
    // the arrivals and the departures apart.
    // What the event of that very line says (a newer one may have come since the page was read, so the line names its own event).
    const id0 = Number(await first.getAttribute('data-id'));
    const now = Date.now();
    const events = (await (await page.request.get(`/api/v1/clusters/storm/events`, { params: { from: now - 86_400_000, to: now, subject: group, types: 'group_rebalanced', limit: 200 } })).json()).items as { id: number; ts_hi: number; details: { duration_ms?: number } }[];
    const latest = events.find((e) => e.id === id0);
    expect(latest, 'the event of the first line').toBeTruthy();
    const took = latest?.details.duration_ms ? `durée ${Math.round(latest.details.duration_ms / 1000)} s` : 'durée inconnue';
    await expect(first.getByTestId('group-rebalance-took')).toHaveText(took);
    await expect(first.getByTestId('group-rebalance-generation')).toContainText(/\d+ → \d+/);
    await expect(first.getByTestId('group-rebalance-counts')).toContainText(/\d+ arrivés · \d+ partis/);
    await expect(first.getByTestId('group-rebalance-unseen')).toHaveCount(0);
    // A line is read once the group has settled 30 s after its end: before, it says « … », and its members are not read yet.
    // Between 20 and 45 s the page may or may not have read it yet (it reads the line from 30 s on): nothing is claimed then, only what is sure
    // on each side (the test waited 45 s for « … » while the page reads at 30 s: a limit of the test, not of the page).
    const age = Date.now() - (latest?.ts_hi ?? Date.now());
    const settled = age > 45_000;
    if (settled) await expect(first.getByTestId('group-rebalance-moved-count')).toContainText('partition', { timeout: 30_000 });
    else if (age < 20_000) await expect(first.getByTestId('group-rebalance-moved-count')).toHaveText('…');
    // The order: the most recent on top.
    const ids = await lines.evaluateAll((els) => els.map((e) => Number(e.getAttribute('data-id'))));
    expect(ids).toEqual([...ids].sort((a, b) => b - a));
    // Opened: the members before and after, with their client and address, the protocol and the two shortcuts.
    await first.getByTestId('group-rebalance-toggle').click();
    const body = first.getByTestId('group-rebalance-body');
    await expect(body.getByTestId('group-rebalance-before')).toContainText('Membres avant');
    await expect(body.getByTestId('group-rebalance-after')).toContainText('Membres après');
    if (settled) await expect(body.getByTestId('group-rebalance-member').first()).toContainText(group, { timeout: 30_000 });
    await expect(body.getByTestId('group-rebalance-history')).toHaveAttribute('href', /^(?=.*view=topics)(?=.*sub=curves)/);
    await expect(body.getByTestId('group-rebalance-flow')).toHaveAttribute('href', /\/c\/storm\/flow\?at=\d+&group=stock-reservations/);
    await first.getByTestId('group-rebalance-toggle').click();
    await expect(body).toHaveCount(0);
    // The address of a rebalance opens it, from a badge or the list of the history.
    const id = ids[1];
    await page.goto(`/c/storm/g/${group}?view=rebalances&rb=${id}`);
    await expect(page.locator(`[data-testid="group-rebalance"][data-id="${id}"]`)).toHaveAttribute('data-open', 'true', { timeout: 30_000 });
  });

  test('a rebalance seen between two captures says so and does not know its length', async ({ page }) => {
    test.setTimeout(150_000);
    await rebalances(page);
    // The events of the group, as a cluster that does not read __consumer_offsets would have them: members that changed.
    await page.route(/\/api\/v1\/clusters\/storm\/events\?/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.items = (body.items ?? []).map((e: { type: string; ts_lo: number; ts_hi: number; details: Record<string, unknown> }) =>
        e.type === 'group_rebalanced' ? { ...e, type: 'group_members_changed', ts_lo: e.ts_hi - 15_000, details: { joined: ['a'], left: [] } } : e,
      );
      await route.fulfill({ response: res, json: body });
    });
    await page.goto(`/c/storm/g/${group}?view=rebalances`);
    await view(page, 'group-rebalances-view-table');
    const first = page.getByTestId('group-rebalance').first();
    await expect(first.getByTestId('group-rebalance-unseen')).toContainText('vu entre deux captures (± 15 s)', { timeout: 30_000 });
    await expect(first.getByTestId('group-rebalance-took')).toHaveText('durée inconnue');
    await expect(first).toContainText('un membre est arrivé');
  });
});

test.describe('step 6a: the tabs of the crossing', () => {
  test('flow first, then partitions, members, history, rebalances, retention, access', async ({ page }) => {
    test.setTimeout(120_000);
    await page.goto(crossingUrl('banc', 'billing', 'orders', 'flow'));
    // v34: the views of the crossing are the panes of the group (no tabs of its own) and the sub-views of Retard.
    for (const v of ['topics', 'members', 'access', 'activity']) await expect(page.getByTestId(`group-view-${v}`)).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId('crossing-views')).toHaveCount(0);
    await expectCrossingView(page, 'flow');
    await expect(page.getByTestId('crossing-flowchart')).toBeVisible({ timeout: 30_000 });

    await crossingTab(page, 'partitions');
    await expect(page).toHaveURL(/view=topics&sub=messages/);
    await expect(page.getByTestId('crossing-partitions')).toBeVisible();
    // Members: the ones that hold a partition of the topic.
    await crossingTab(page, 'members');
    await expect(page.getByTestId('crossing-members').getByTestId('crossing-holder')).toHaveCount(2);
    // History: the lag of the group on this topic, and the grid of its partitions, fixed on the topic.
    await crossingTab(page, 'history');
    await expect(page.getByTestId('curve-group_lag')).toBeVisible();
    // Since the review of L2 the curves and the heatmap of the crossing are two views of the switch of Lag (M5): the grid is read under its own.
    await crossingTab(page, 'heatmap');
    const heat = page.getByTestId('group-heat');
    await expect(heat).toHaveAttribute('data-topic', 'orders', { timeout: 30_000 });
    await expect(heat.getByTestId('heat-topic').getByRole('button')).toHaveCount(1);
    // Rebalances, retention of this topic alone, and the access of the group.
    await crossingTab(page, 'rebalances');
    await expect(page.getByTestId('group-rebalance-list')).toBeVisible();
    // Retention: asked of the server for this topic alone.
    const asked = page.waitForRequest((r) => /\/groups\/billing\/retention\?(?=.*topic=orders)/.test(r.url()));
    await crossingTab(page, 'retention');
    await asked;
    await expect(page.getByTestId('group-retention')).toBeVisible({ timeout: 30_000 });
    // Access: the one of the group, not of the topic.
    await crossingTab(page, 'access');
    await expect(page).toHaveURL(/view=access/);
    await expect(page.getByTestId('access-acls')).toHaveAttribute('href', /type=group&name=billing/);
    await crossingTab(page, 'flow');
    await expect(page).toHaveURL(/view=topics&sub=flow/);
  });

  test('the corridor of retention can be asked for one topic', async ({ page }) => {
    const all = await (await page.request.get('/api/v1/clusters/banc/groups/billing/retention?all=1')).json();
    const one = await (await page.request.get('/api/v1/clusters/banc/groups/billing/retention?all=1&topic=orders')).json();
    expect(one.items.every((p: { topic: string }) => p.topic === 'orders')).toBe(true);
    expect(one.total).toBe(all.items.filter((p: { topic: string }) => p.topic === 'orders').length);
    const none = await (await page.request.get('/api/v1/clusters/banc/groups/billing/retention?topic=nothing')).json();
    expect(none.total).toBe(0);
  });
});

test.describe('no overflow at 1280 px', () => {
  const overflow = (page: import('@playwright/test').Page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  test('the page of a group and the crossing, in each of their tabs', async ({ page }) => {
    test.setTimeout(240_000);
    await page.setViewportSize({ width: 1280, height: 800 });
    const urls = [
      '/c/banc/g/billing',
      '/c/banc/g/billing?view=topics',
      '/c/banc/g/billing?view=topics&sub=messages',
      '/c/banc/g/billing?view=topics&sub=time',
      '/c/banc/g/billing?view=members',
      '/c/banc/g/billing?view=members&sub=machines',
      '/c/banc/g/billing?view=members&sub=messages',
      '/c/banc/g/billing?view=history',
      '/c/banc/g/billing?view=rebalances',
      '/c/banc/g/billing?view=retention',
      crossingUrl('banc', 'billing', 'orders'),
      crossingUrl('banc', 'billing', 'orders', 'partitions'),
      crossingUrl('banc', 'billing', 'orders', 'members'),
      crossingUrl('banc', 'billing', 'orders', 'history'),
      crossingUrl('banc', 'billing', 'orders', 'rebalances'),
      crossingUrl('banc', 'billing', 'orders', 'timeline'),
      crossingUrl('banc', 'billing', 'orders', 'retention'),
    ];
    for (const url of urls) {
      await page.goto(url);
      await expect(page.getByRole('heading', { level: 1 })).toBeVisible({ timeout: 30_000 });
      await page.waitForTimeout(1500);
      expect(await overflow(page), url).toBeLessThanOrEqual(0);
    }
  });
});

test.describe('step 6b: the partitions of the crossing', () => {
  test('titled columns, two micro-curves a row over the period of the band, the two shortcuts, the export', async ({ page }) => {
    test.setTimeout(240_000);
    await replayed(page);
    await page.goto(crossingUrl(REPLAY, 'clickstream-agg', 'clickstream', 'partitions'));
    const rows = page.getByTestId('crossing-partition');
    // v29 (B2a, step 26): beyond 8 rows the table is folded onto 4, and unfolds on a click.
    await expect(rows).toHaveCount(4, { timeout: 30_000 });
    await page.getByTestId('crossing-rows-more').click();
    await expect(rows).toHaveCount(12);
    // v29 (B2a, step 25): the columns of the validated design, the speeds of production and reading give way to the curves of the position and of the lag.
    await expect(page.locator('main table thead th')).toContainText(['Partition', 'Membre · machine', 'Position validée', 'Fin du log', 'Retard en messages', 'Position validée, 24 h', 'Retard, 24 h', 'Placement']);
    // The replay cluster is closed to actions: no column of gestures.
    await expect(page.locator('main table thead th', { hasText: 'Gestes sur la partition' })).toHaveCount(0);
    // Two micro-curves a row, 64 px; they follow the 24 columns of the period.
    await expect(page.getByTestId('crossing-spark-position')).toHaveCount(12, { timeout: 30_000 });
    await expect(page.getByTestId('crossing-spark-lag')).toHaveCount(12);
    const points = await page.getByTestId('crossing-spark-lag').first().getAttribute('data-points');
    expect(Number(points)).toBeGreaterThan(10);
    const box = await page.getByTestId('crossing-spark-lag').first().boundingBox();
    expect(Math.round(box?.width ?? 0)).toBe(64);
    // The two shortcuts of a row, each with the pictogram of the page it leads to.
    const first = rows.first();
    const p = await first.getAttribute('data-partition');
    await expect(first.getByTestId(`crossing-around-${p}`)).toContainText('Lire autour ↗');
    await expect(first.getByTestId(`crossing-around-${p}`).locator('svg')).toHaveCount(1);
    await expect(first.getByTestId(`crossing-placement-${p}`)).toHaveAttribute('href', /\/c\/kafka4-replay\/t\/clickstream\?tab=placement&partition=\d+$/);
    await expect(first.getByTestId(`crossing-placement-${p}`)).toContainText('Placement de la partition ↗');
    // The export: the partitions as the page shows them.
    await page.getByTestId('export-button').click();
    await expect(page.getByTestId('export-file')).toContainText('crossing-partitions');
    const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
    const text = await (await import('node:fs/promises')).readFile((await download.path()) ?? '', 'utf8');
    expect(text).toContain('partition,member,commit,end,lag,read_rate');
  });

  test('a row beyond the partitions that the grid draws has no curve, and says why', async ({ page }) => {
    await page.route(/\/groups\/billing\/lag-grid\?/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.rows = (body.rows ?? []).slice(0, 1);
      await route.fulfill({ response: res, json: body });
    });
    await page.goto(crossingUrl('banc', 'billing', 'orders', 'partitions'));
    await expect(page.getByTestId('crossing-partition')).toHaveCount(6, { timeout: 30_000 });
    await expect(page.locator('[data-testid="crossing-spark-lag"][data-na]')).toHaveCount(5, { timeout: 30_000 });
    await expect(page.locator('[data-testid="crossing-spark-lag"]:not([data-na])')).toHaveCount(1);
  });
});

test.describe('step 7: the retention and the words', () => {
  test('a group of many topics has a block a topic, the first ten open, the others folded, and every partition can be asked for', async ({ page }) => {
    test.setTimeout(180_000);
    await page.goto('/c/wide/g/archive?view=retention');
    const blocks = page.getByTestId('retention-topic');
    await expect(blocks.first()).toBeVisible({ timeout: 60_000 });
    expect(await blocks.count()).toBeGreaterThanOrEqual(11);
    await expect(page.locator('[data-testid="retention-topic"][open]')).toHaveCount(10);
    await expect(blocks.nth(10)).not.toHaveAttribute('open', '');
    // Beyond 48 partitions there is a way to see them all, up to the bound of the server, and it says what it left out.
    await expect(page.getByTestId('retention-all')).toHaveText('Voir les 240 partitions');
    await page.getByTestId('retention-all').click();
    await expect(page.getByTestId('retention-partition')).toHaveCount(240, { timeout: 90_000 });
    await expect(page.getByTestId('retention-top')).toContainText('Les 240 partitions les plus menacées sur');
  });

  test('the state Empty of Kafka is said in French in the filters and in the list of the streams', async ({ page }) => {
    await page.goto('/c/demo/org?tab=groups');
    await openFilters(page);
    await expect(page.getByTestId('org-state-Empty')).toContainText('Vide', { timeout: 30_000 });
    await page.goto('/c/streams/streams');
    await expect(page.locator('[data-testid="stream-row"][data-state="Empty"] .pill').first()).toContainText('Vide', { timeout: 30_000 });
  });
});

test.describe('the findings of the review', () => {
  test('the heatmap of the trajectory colours a cell by the lag over the rate of a partition (lag ÷ read rate ÷ partitions)', async ({ page }) => {
    test.setTimeout(240_000);
    await replayed(page);
    // The grid of the route, written: 2 partitions that the group reads at 12 msg/s together, so 6 msg/s each; 0 is the green end, 5,400 (15 min) the red end.
    await page.route(/\/groups\/clickstream-agg\/lag-grid\?/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      const n = (body.rows?.[0]?.cells ?? []).length || 96;
      const cells = (v: number[]) => Array.from({ length: n }, (_, i) => (i >= n - 4 ? v[i - (n - 4)] : null));
      Object.assign(body, { partitions: 2, read: 2, measured: 2, complete: true, read_rate: 12, rest: undefined, rows: [0, 1].map((partition) => ({ partition, max: 5400, cells: cells([0, 360, 1800, 5400]) })) });
      await route.fulfill({ response: res, json: body });
    });
    await page.goto(`/c/${REPLAY}/g/clickstream-agg?view=topics&sub=trajectory`);
    const heat = page.getByTestId('group-trajectory-heat');
    await expect(heat.getByTestId('group-trajectory-heat-group').first()).toBeVisible({ timeout: 30_000 });
    // 360, 1800 and 5400 messages at 6 msg/s are 60 s, 300 s and 900 s: the steps a12, a22 and a31 (thresholds 0, 60, 300, 900, 7200 s).
    for (const tier of ['a0', 'a12', 'a22', 'a31']) await expect(heat.locator(`rect[fill="var(--hm-${tier})"]`).first()).toBeAttached();
  });

  test('the lag in time of a partition is its lag converted: ≈ in the table form', async ({ page }) => {
    test.setTimeout(240_000);
    await replayed(page);
    await page.goto(`/c/${REPLAY}/g/clickstream-agg?view=topics&sub=map&form=table`);
    await expect(page.getByTestId('group-lag-row').first().locator('td.cell').nth(1)).toContainText('≈', { timeout: 30_000 });
  });

  test('the rebalances of the crossing are the ones that moved partitions of its topic', async ({ page }) => {
    test.setTimeout(150_000);
    const group = 'stock-reservations';
    const topic = 'stock.reservations';
    const T = Date.now() - 6 * 60_000;
    await expect
      .poll(async () => (await (await page.request.get(`/api/v1/clusters/storm/groups/${group}`)).json()).summary?.rebalances?.count ?? 0, { timeout: 90_000, intervals: [1000] })
      .toBeGreaterThanOrEqual(1);
    // One rebalance, an hour ago, written; the members before and after it are written too: what moves is the topic asked, or another one.
    let moves = 'other';
    await page.route(/\/api\/v1\/clusters\/storm\/events\?/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.items = [{ id: 9001, ts_lo: T, ts_hi: T, type: 'group_rebalanced', severity: 'info', subject: group, details: { generation: 5, previous_generation: 4, joined: [], left: ['x'], members: 3, duration_ms: 20_000 } }];
      await route.fulfill({ response: res, json: body });
    });
    await page.route(new RegExp(`/api/v1/clusters/storm/groups/${group}\\?`), async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      const at = Number(new URL(route.request().url()).searchParams.get('at'));
      if (at && body.group?.members?.length >= 2) {
        const before = at < T;
        const [a, b] = body.group.members;
        a.assigned = before ? { [topic]: [0], other: [0] } : { other: [0] };
        b.assigned = before ? {} : { [topic]: [0] };
        if (moves === 'other') {
          a.assigned = before ? { [topic]: [0], other: [0] } : { [topic]: [0] };
          b.assigned = before ? {} : { other: [0] };
        }
      }
      await route.fulfill({ response: res, json: body });
    });
    await page.goto(crossingUrl('storm', group, topic, 'rebalances'));
    // What moves is another topic: the crossing has nothing to list, the group page lists it.
    await expect(page.getByTestId('group-rebalance-none')).toBeVisible({ timeout: 60_000 });
    await page.goto(`/c/storm/g/${group}?view=rebalances`);
    await view(page, 'group-rebalances-view-table');
    // The list sits under the facts of the one-block Activity: a line reads its members when it comes into view.
    await page.getByTestId('group-rebalance').first().scrollIntoViewIfNeeded({ timeout: 60_000 });
    await expect(page.getByTestId('group-rebalance').first().getByTestId('group-rebalance-moved-count')).toContainText('1 partition déplacée', { timeout: 60_000 });
    // What moves is the topic of the crossing: the line stays.
    moves = 'topic';
    await page.goto(crossingUrl('storm', group, topic, 'rebalances'));
    await expect(page.getByTestId('group-rebalance').first().getByTestId('group-rebalance-moved-count')).toContainText('1 partition déplacée', { timeout: 60_000 });
    await expect(page.getByTestId('group-rebalance-count')).toContainText('1 sur la période');
    await expect(page.getByTestId('group-rebalance-exact')).toContainText('exact (__consumer_offsets)');
  });
});

test.describe('step 8a: the band of the groups', () => {
  test('six blocks above the bar of the view, at 1280 px', async ({ page }) => {
    test.setTimeout(120_000);
    await page.goto('/c/banc/org?tab=groups');
    await expect(page.getByTestId('summary-groups')).toBeVisible({ timeout: 30_000 });
    for (const key of ['groups', 'read', 'lag', 'trouble', 'idle', 'types']) await expect(page.getByTestId(`summary-${key}`)).toBeVisible();
    await expectSummaryBand(page);
    // The groups in trouble are the verdicts that are neither healthy, idle nor unknown, as the API counts them; analytics, stopped with lag, is one.
    // The words of the validated figure: « N groupes », « N actifs · N arrêtés · N inactif(s) », « le plus en retard : … », « (lent) » after a name.
    await expect(page.getByTestId('summary-groups')).toContainText('consumer groups');
    await expect(page.getByTestId('summary-groups')).toContainText(/\d+ actifs? · \d+ arrêtés? · \d+ inactifs?/);
    await expect(page.getByTestId('summary-lag-detail')).toContainText('le plus en retard : ');
    await expect(page.getByTestId('summary-trouble-detail')).toContainText(/analytics \([^)]+\)/);
    await expect(page.getByTestId('summary-idle').locator('.fig')).toHaveText(/^\d+ consumer groups?$/);
    await expect(page.getByTestId('summary-types').locator('b')).toHaveText(/^\d+ classic/);
    const counts = ((await (await page.request.get('/api/v1/clusters/banc/groups?limit=1')).json()) as { counts: { verdict: Record<string, number> } }).counts.verdict;
    const troubled = ['retention', 'stuck', 'stopped', 'hot_partition', 'slow'].reduce((n, v) => n + counts[v], 0);
    expect(troubled).toBeGreaterThanOrEqual(1);
    await expect(page.getByTestId('summary-trouble').locator('.fig')).toHaveText(`${troubled} consumer group${troubled > 1 ? 's' : ''}`);
    await expect(page.getByTestId('summary-trouble')).toContainText('analytics');
  });

  test('the delay of the band is the lag of the group furthest behind converted at its rate: ≈, and the source in its bubble', async ({ page }) => {
    test.setTimeout(240_000);
    await replayed(page);
    // A history of 72 h has no usual: the rate is the mean of the period, read once for the group and kept.
    const grids: string[] = [];
    page.on('request', (r) => r.url().includes('/grid?') && r.url().includes('kind=group_commit') && grids.push(r.url()));
    await page.goto(`/c/${REPLAY}/org?tab=groups`);
    const lag = page.getByTestId('summary-lag');
    await expect(lag.locator('.fig')).toContainText('≈', { timeout: 60_000 });
    await lag.locator('.fig').hover();
    await expect(page.locator('#tip-bubble')).toContainText('débit lu moyen de la période');
    await expect(page.locator('#tip-bubble')).toContainText('messages de retard');
    // The band is read again every 10 s live: the mean of the period is not.
    const before = grids.length;
    await page.waitForTimeout(25_000);
    expect(grids.length, 'grid calls over 25 s').toBe(before);
  });

  test('a long name of a group is cut in the band with its bubble, on one line at 1280 px', async ({ page }) => {
    const name = 'logistics-parcels-sync-warehouse-eu-west-replica-consumer-v2';
    await page.route(/\/api\/v1\/clusters\/banc\/groups\?.*sort=lag/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      if (body.items?.[0]) body.items[0].name = name;
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/banc/org?tab=groups');
    await expect(page.getByTestId('summary-lag-detail')).toContainText(name, { timeout: 30_000 });
    await expectSummaryBand(page);
  });

  test('a cluster without any group counts 0 and says why the rates and the delay are not told', async ({ page }) => {
    await page.route(/\/api\/v1\/clusters\/banc\/groups\?/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.items = [];
      body.total = 0;
      body.counts = { type: { classic: 0, consumer: 0, streams: 0, share: 0 }, coordination: { coordinated: 0, manual: 0 }, activity: { active: 0, inactive: 0, unknown: 0 }, verdict: Object.fromEntries(['retention', 'stuck', 'stopped', 'hot_partition', 'slow', 'healthy', 'idle', 'unknown'].map((v) => [v, 0])) };
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/banc/org?tab=groups');
    await expect(page.getByTestId('summary-groups')).toContainText('0 consumer group', { timeout: 30_000 });
    await expect(page.getByTestId('summary-trouble')).toContainText('0 consumer group');
    for (const key of ['read', 'lag']) await expect(page.getByTestId(`summary-${key}`)).toContainText('—');
    await expectSummaryBand(page);
  });

  test('the last advance of a group that reads is not an empty cell, and the list says where its verdict comes from', async ({ page }) => {
    // The list as the server gives it for a group in good order: no date of last advance, nothing in its verdict to date it.
    await page.route(/\/api\/v1\/clusters\/demo\/groups\?/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      for (const g of body.items ?? []) {
        delete g.last_advance;
        if (g.verdict) g.verdict.proofs = [];
      }
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/demo/org?tab=groups&as=table');
    // A group that reads and has no date to give says it moves; none has an empty cell.
    await expect(page.getByTestId('org-groups')).toContainText('avance', { timeout: 30_000 });
  });

  test('the bubble of the last advance says where the verdict comes from (the stream of __consumer_offsets, or the captures)', async ({ page }) => {
    await page.route(/\/api\/v1\/clusters\/demo\/groups\?/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      for (const g of body.items ?? []) {
        delete g.last_advance;
        if (g.verdict) g.verdict.proofs = [{ code: 'x', values: { source: 'stream' } }];
      }
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/demo/org?tab=groups&as=table');
    const cell = page.locator('[data-testid="org-groups"] td[data-col="last_advance"]').first();
    await expect(cell).toBeVisible({ timeout: 30_000 });
    await cell.hover();
    await expect(page.locator('#tip-bubble')).toContainText('D’après __consumer_offsets');
  });

  test('a verdict that names no source (stopped with no member, slow, hot partition) is said to come from the captures', async ({ page }) => {
    await page.route(/\/api\/v1\/clusters\/demo\/groups\?/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      for (const g of body.items ?? []) {
        delete g.last_advance;
        delete g.active_source;
        if (g.verdict) g.verdict = { ...g.verdict, name: 'slow', proofs: [] };
      }
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/demo/org?tab=groups&as=table');
    const cell = page.locator('[data-testid="org-groups"] td[data-col="last_advance"]').first();
    await expect(cell).toBeVisible({ timeout: 30_000 });
    await cell.hover();
    await expect(page.locator('#tip-bubble')).toContainText('D’après les relevés');
  });
});

test.describe('step 8b: the view Temporel of the groups', () => {
  test('a row a group over the period, what it reads or its lag in time, the size greyed with its reason', async ({ page }) => {
    test.setTimeout(240_000);
    await replayed(page);
    await page.goto(`/c/${REPLAY}/org?tab=groups&as=time`);
    const time = page.getByTestId('org-time');
    await expect(time).toHaveAttribute('data-of', 'groups', { timeout: 60_000 });
    // The groups open on their size, as the topics do: the partitions they have a position on (the series group_parts), in partitions.
    await expect(time).toHaveAttribute('data-by', 'size');
    await expect(page.getByTestId('org-by-size')).toBeEnabled();
    const rows = page.getByTestId('heat-org').getByTestId('heat-row');
    await expect(rows.first()).toBeVisible({ timeout: 30_000 });
    await expect(rows.filter({ hasText: 'clickstream-agg' })).toContainText('12 partitions');
    // A point of colour before the name: the health of the group, as the list of the groups says it.
    await expect(rows.filter({ hasText: 'clickstream-agg' }).getByTestId('heat-state')).toHaveAttribute('data-state', /^(ok|warn|bad)$/);
    await page.getByTestId('org-by-read').click();
    await expect(time).toHaveAttribute('data-by', 'read');
    // A row leads to the page of its group.
    await expect(rows.filter({ hasText: 'clickstream-agg' }).locator('a').first()).toHaveAttribute('href', new RegExp(`/c/${REPLAY}/g/clickstream-agg`));
    // The bytes a second of what is read are an estimate.
    await page.getByTestId('org-unit-bytes').click();
    await expect(page.getByTestId('org-time-note')).toContainText('estim');
    // The lag, on the scale A in time, its value in messages and in time.
    await page.getByTestId('org-by-lag').click();
    await expect(page.getByTestId('org-time')).toHaveAttribute('data-by', 'lag');
    const row = page.getByTestId('heat-org').getByTestId('heat-row').filter({ hasText: 'clickstream-agg' });
    await expect(row).toContainText('≈', { timeout: 30_000 });
    await expect(page.getByTestId('heat-legend')).toContainText('15 min et plus');
    // The view is in the address, and a filter by name narrows the rows.
    await expect(page).toHaveURL(/as=time/);
    await page.goto(`/c/${REPLAY}/org?tab=groups&as=time&q=clickstream`);
    await expect(page.getByTestId('heat-org').getByTestId('heat-row')).toHaveCount(1, { timeout: 30_000 });
  });

  test('a size asked in the address opens on the size of the groups, at the scale of each row', async ({ page }) => {
    await page.goto('/c/banc/org?tab=groups&as=time&by=size');
    await expect(page.getByTestId('org-time')).toHaveAttribute('data-by', 'size', { timeout: 30_000 });
    await expect(page.getByTestId('heat-legend')).toContainText('médiane');
  });
});

test.describe('step 8c: the log timeline of the crossing', () => {
  test('the strip of the topic with this group alone set above: its position on each partition, the hook of its delay, a click reads there', async ({ page }) => {
    test.setTimeout(240_000);
    await scenario(page); // the replay of `demo` is over: the axis ends now, and its last minutes have data
    await page.goto(crossingUrl('demo', 'clickstream-agg', 'clickstream', 'timeline', { win: '1h' }));
    const strip = page.getByTestId('time-strip');
    await expect(strip).toBeVisible({ timeout: 60_000 });
    await expectCrossingView(page, 'timeline');
    // One line a partition, the position of the group on each (a bracket), and a hook that says where it stands (a date, not a lag).
    await expect(strip).toHaveAttribute('data-mode', 'lines');
    await expect(page.getByTestId('time-band-0-clickstream-agg')).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId('time-hook')).toContainText('clickstream-agg en est au message de');
    await expect(page.getByTestId('time-hook')).toContainText('selon la partition');
    await expect(page.getByTestId('time-hook')).not.toContainText('retard');
    await expect(strip).toHaveClass(/solo/);
    // A click on a line picks the date and stays in the tab; the messages are one link away, around the position of the group.
    // (the data of `demo` are those of its last minutes: the click is at the right end, where the strip has some)
    const lane = page.getByTestId('time-line-3');
    await expect(async () => {
      const box = (await lane.boundingBox())!;
      await page.mouse.move(box.x + box.width * 0.9, box.y + box.height / 2);
      await expect(page.getByTestId('time-cursor-date')).toBeVisible({ timeout: 500 });
    }).toPass();
    await page.mouse.click((await lane.boundingBox())!.x + (await lane.boundingBox())!.width * 0.9, (await lane.boundingBox())!.y + 10);
    await expect(page).toHaveURL(/view=topics&sub=time/);
    await expect(page.getByTestId('time-fixed')).toBeVisible();
    await expect(page.getByTestId('crossing-picked')).toContainText('Date choisie');
    const link = page.getByTestId('crossing-read-around');
    await expect(link).toContainText('Lire autour de la position ↗');
    await expect(link.locator('svg')).toHaveCount(1);
    await expect(link).toHaveAttribute('href', /\/c\/demo\/messages\?.*partition=3.*around=\d+/);
  });
  test('a failed reading of the axis is said where it is drawn, and a past date has no mark of the group', async ({ page }) => {
    test.setTimeout(240_000);
    await scenario(page);
    await page.route(/\/topics\/clickstream\/timeline\?/, (route) => route.fulfill({ status: 500, json: { error: 'no axis' } }));
    await page.goto(crossingUrl('demo', 'clickstream-agg', 'clickstream', 'timeline', { win: '1h' }));
    await expect(page.getByTestId('time-error')).toBeVisible({ timeout: 60_000 });
    await page.unroute(/\/topics\/clickstream\/timeline\?/);
    // A group is dated by the marks of the present only: at a date, the strip has the topic and none of its marks.
    await page.goto(crossingUrl('demo', 'clickstream-agg', 'clickstream', 'timeline', { win: '1h', at: String(Date.now() - 120_000) }));
    await expect(page.getByTestId('time-strip')).toBeVisible({ timeout: 60_000 });
    await expect(page.locator('[data-testid^="time-band-0-"]')).toHaveCount(0);
  });
});

test.describe('step 9: the flow of the group and of the crossing', () => {
  test('« Ouvrir dans Flux » keeps the detail of the consumers, and the member opens on its partitions filtered', async ({ page }) => {
    test.setTimeout(120_000);
    await page.goto('/c/demo/g/billing?view=description');
    await expect(page.getByTestId('group-flow')).toHaveAttribute('href', /\/c\/demo\/flow\?.*group=billing.*members=1/);
    // The flow with the detail of the consumers is behind the block « Partitions et membres » of the summary.
    await page.getByTestId('group-flow-block-partitions').click();
    const member = page.locator('[data-testid^="flow-node-m:billing/"]').first();
    await expect(member).toBeVisible({ timeout: 30_000 });
    await member.locator('.name').click();
    // Outside the page Flux the panel keeps its folded menu behind « Autres actions ▾ ».
    await expect(page.getByTestId('flow-panel-menu-more')).toBeVisible();
    await openMenu(page.getByTestId('flow-panel'));
    const parts = page.getByTestId('flow-panel-exit-parts');
    const href = (await parts.getAttribute('href')) ?? '';
    await parts.click();
    await expect(page).toHaveURL(new RegExp('/c/demo/g/billing/t/orders\\?.*member='));
    // The table keeps the partitions of that member, and says so.
    await expect(page.getByTestId('crossing-member-filter')).toBeVisible({ timeout: 30_000 });
    const rows = await page.getByTestId('crossing-partition').count();
    expect(rows).toBeGreaterThan(0);
    expect(rows).toBeLessThan(6);
    expect(href).toContain('view=partitions');
    await page.getByTestId('crossing-member-clear').click();
    await expect(page.getByTestId('crossing-partition')).toHaveCount(6);
  });

  test('the crossing keeps to its group: only its members and its partitions', async ({ page }) => {
    await page.goto(crossingUrl('demo', 'billing', 'orders', 'flow'));
    const flow = page.getByTestId('crossing-flowchart');
    await expect(flow.getByTestId('flow-node-g:billing')).toBeVisible({ timeout: 30_000 });
    await expect(flow.locator('[data-testid^="flow-node-g:"]')).toHaveCount(1);
    await expect(page.getByTestId('crossing-open-flow')).toHaveAttribute('href', /\/c\/demo\/flow\?.*group=billing.*topic=orders.*members=1|\/c\/demo\/flow\?.*members=1/);
  });
});
