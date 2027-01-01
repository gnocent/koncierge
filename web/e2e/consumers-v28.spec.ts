import { test, expect, type Page } from '@playwright/test';
import { showColumns, view } from './frame-helpers';
/** The verdict and its figures: one line at 1280 px, nothing pushed out. */
async function oneLine(page: Page) {
  await page.setViewportSize({ width: 1280, height: 900 });
  const boxes = await page.getByTestId('summary-band').locator(':scope > *').evaluateAll((els) => els.map((e) => e.getBoundingClientRect()).map((r) => ({ top: Math.round(r.top), right: r.right })));
  expect(boxes).toHaveLength(5);
  expect(new Set(boxes.map((b) => b.top)).size, 'one line').toBe(1);
  expect(Math.max(...boxes.map((b) => b.right))).toBeLessThanOrEqual(1280);
}
import { login, scenario } from './helpers';
import { openFilters, readsTwoTopics, crossingUrl, expectCrossingView } from './conso-helpers';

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

    // 0.59: the heatmap is the strip of each row of the table of the Lag tab; it asks one grid of the lag over the columns of the period.
    const table = page.getByTestId('group-lag-table');
    const strips = page.getByTestId('group-lag-row').first().locator('td svg');
    const hour = await gridOf(page, `/c/${REPLAY}/g/clickstream-agg?view=topics&form=table&win=1h`);
    expect(hour.hours).toBe(12);
    expect(hour.rows[0].cells).toHaveLength(12);
    // The table writes the speeds of each row too: they ride with the rows (rates=1).
    expect(hour.rows[0].produced).toHaveLength(12);
    expect(hour.rows[0].read).toHaveLength(12);
    expect(hour.read_rate ?? 0).toBeGreaterThan(0);
    await expect(table.locator('thead')).toContainText('1 h');
    // The small bar of the lag, then the strip of the period.
    await expect(strips).toHaveCount(2, { timeout: 30_000 });

    const day = await gridOf(page, `/c/${REPLAY}/g/clickstream-agg?view=topics&form=table`);
    expect(day.hours).toBe(96);
    expect(day.rows[0].cells).toHaveLength(96);
    await expect(table.locator('thead')).toContainText('24 h');
    await expect(strips).toHaveCount(2, { timeout: 30_000 });
  });

  test('a period longer than the history still draws the heatmap of the trajectory', async ({ page }) => {
    await replayed(page);
    // clickstream-agg reads, and the cluster keeps 72 h: a week has columns before the history.
    await page.goto(`/c/${REPLAY}/g/clickstream-agg?view=topics&form=table&win=7d`);
    await expect(page.getByTestId('group-lag-table').locator('thead')).toContainText('7 j', { timeout: 30_000 });
    await expect(page.getByTestId('group-lag-row').first().locator('td svg')).toHaveCount(2, { timeout: 30_000 });
  });
});

test.describe('step 2b: the map of the topics read', () => {
  test('a group that reads thousands of topics draws the 200 partitions most behind and counts the others', async ({ page }) => {
    // `archive` of `wide` reads 2,000 topics and is stopped.
    await page.goto('/c/wide/g/archive?view=topics&by=topic');
    // 0.59: no more tiles nor a cap of 200: the drawing is by family, no line a partition, and the whole is counted.
    await expect(page.getByTestId('group-lag-crowd')).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId('group-lag-line')).toHaveCount(0);
    await expect(page.getByTestId('group-lag-top-verdict')).toContainText(/5\s000 partitions sur 6\s000/);
    // The table writes a bounded number of rows and counts the others; a click on a row opens its sheet on the right.
    await page.getByTestId('group-form-table').click();
    const rows = page.getByTestId('group-lag-row');
    await expect(rows.first()).toBeVisible({ timeout: 30_000 });
    expect(await rows.count()).toBeLessThanOrEqual(200);
    await expect(page.getByTestId('lag-table-more').first()).toContainText(/\d/);
    const topic = (await rows.first().getAttribute('data-topic')) ?? '';
    expect(topic).not.toBe('');
    await rows.first().locator('td').nth(1).click();
    await expect(page.getByTestId('group-part-sheet')).toHaveAttribute('data-topic', topic);
  });

  test('the sub-views of the lag are blocks kept in the address: the map and the trajectory', async ({ page }) => {
    // 0.59: the Lag tab has two forms, the drawing and the table; the older `sub=trajectory` opens the drawing.
    await page.goto('/c/banc/g/analytics?view=topics&by=topic');
    const line = page.locator('[data-testid="group-lag-line"][data-topic="orders"]').first();
    await expect(line).toBeVisible({ timeout: 30_000 });
    await page.getByTestId('group-form-table').click();
    await expect(page).toHaveURL(/form=table/);
    await page.reload();
    await expect(page.getByTestId('group-lag-table')).toBeVisible({ timeout: 30_000 });
    await page.getByTestId('group-form-map').click();
    await expect(page).not.toHaveURL(/form=table/);
    await expect(line).toBeVisible();
    await page.goto('/c/banc/g/analytics?view=topics&sub=trajectory');
    await expect(line).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId('group-form-map')).toHaveAttribute('aria-pressed', 'true');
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
    for (const title of ['Partition', 'Non lus', 'Âge']) await expect(table.locator('thead')).toContainText(title);
    // Nobody holds them: the answer says it, and the sheet of a partition too, which leads to the topic.
    await expect(page.getByTestId('group-lag-top-verdict')).toContainText('aucun lecteur');
    await orders.first().locator('td').nth(1).click();
    await expect(page.getByTestId('group-part-sheet-holder')).toContainText('personne');
    await expect(page.getByTestId('group-part-sheet-topic-link')).toHaveAttribute('href', /\/c\/banc\/t\/orders/);

    await page.goto('/c/banc/g/billing?view=topics&sub=messages'); // the old address folds into the table form
    await expect(page.getByTestId('group-lag-table')).toContainText('billing-', { timeout: 30_000 });
    await expect(page.getByTestId('group-form-table')).toHaveAttribute('aria-pressed', 'true');
    await page.goto('/c/banc/g/billing?view=time'); // view=time of before the tabs opens the lag, on the drawing
    await expect(page.getByTestId('group-view-topics')).toHaveAttribute('aria-current', 'page');
    await expect(page.getByTestId('group-form-map')).toHaveAttribute('aria-pressed', 'true');
  });

  test('the lag in time: the tiles of a topic open the sheet of their partition, with the two shortcuts', async ({ page }) => {
    // 0.59: the former « Temps » rows are the lines of the drawing; the sheet of a partition leads to the topic and to its curves (the crossing is gone).
    await page.goto('/c/banc/g/analytics?view=time');
    const lines = page.locator('[data-testid="group-lag-line"][data-topic="orders"]');
    await expect(lines.first()).toBeVisible({ timeout: 30_000 });
    await expect(lines).toHaveCount(6);
    await lines.nth(1).click();
    await expect(page.getByTestId('group-part-sheet')).toHaveAttribute('data-topic', 'orders');
    await expect(page.getByTestId('group-part-sheet-topic-link')).toHaveAttribute('href', /\/c\/banc\/t\/orders/);
    await expect(page.getByTestId('group-part-sheet-curves')).toHaveAttribute('href', /\/c\/banc\/t\/orders\?(?=.*view=curves)(?=.*partition=\d)/);
  });

  test('the positions of the group are exported as the page holds them', async ({ page }) => {
    await page.goto('/c/banc/g/analytics?view=messages');
    await expect(page.getByTestId('group-chain')).toBeVisible({ timeout: 30_000 });
    await page.getByTestId('export-button').click();
    await expect(page.getByTestId('export-file')).toContainText('group-positions');
    const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
    const text = await (await import('node:fs/promises')).readFile((await download.path()) ?? '', 'utf8');
    expect(text).toContain('topic,partition,member,commit,end,lag');
    expect(text.split('\r\n').filter((l) => l.startsWith('orders,'))).toHaveLength(6);
  });

  test('a group past the end of its log does not say "up to date" in its legend, nor "0 message" beside a distance', async ({ page }) => {
    test.setTimeout(150_000);
    await page.goto('/c/rewind/g/audit-archivage?view=topics&by=topic');
    const line = page.getByTestId('group-lag-line').first();
    await expect(line).toHaveAttribute('data-state', 'past', { timeout: 100_000 });
    await expect(line).not.toContainText('à jour');
    await expect(page.getByTestId('group-lag-card')).toContainText('position après la fin du log');
    // The answer and the figure of the unread say it too, never "0 message" nor "up to date".
    await expect(page.getByTestId('group-lag-top-verdict')).toContainText('après la fin du log');
    await expect(page.getByTestId('group-lag')).toContainText('après la fin du log');
    await expect(page.getByTestId('group-lag')).not.toContainText(/^0\b|à jour/);
  });
});

test.describe('step 3a: the members', () => {
  test('a block for each member, one block for each machine; one machine says so', async ({ page }) => {
    // billing of `banc` has two members, which the simulator puts on one address.
    // 0.59: the former treemap and machines of the members are the drawing of the lag by member and by machine; the balance is the table of the members.
    await page.goto('/c/banc/g/billing?view=members&sub=treemap');
    await expect(page.getByTestId('group-lag-member')).toHaveCount(2, { timeout: 30_000 });
    await expect(page).toHaveURL(/view=topics/);
    await expect(page.getByTestId('group-by-member')).toHaveAttribute('aria-pressed', 'true');
    await page.goto('/c/banc/g/billing?view=members&sub=machines');
    const machine = page.getByTestId('group-by-host');
    await expect(machine).toBeDisabled({ timeout: 30_000 });
    await expect(machine).toHaveAccessibleName(/Machine, 1, Une seule valeur/);
    await page.goto('/c/banc/g/billing?view=members&sub=time');
    await expect(page.getByTestId('group-sub-balance')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('balance-member')).toHaveCount(2);

    // Two machines, forced on a real answer: two values.
    await page.route(/\/api\/v1\/clusters\/banc\/groups\/billing(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.group.members.forEach((m: { client_host: string }, i: number) => (m.client_host = `/10.160.62.${11 + i}`));
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/banc/g/billing?view=members&sub=machines');
    await expect(machine).toHaveAttribute('aria-pressed', 'true', { timeout: 30_000 });
    await expect(page.getByTestId('group-lag-value')).toHaveCount(2);
    await expect(page.getByTestId('group-lag-value').first()).toHaveAttribute('data-key', /10\.160\.62\.1[12]/);
  });

  test('the address of before the tabs, view=messages, opens the members by member; a manual group has no sub-view', async ({ page }) => {
    await page.goto('/c/banc/g/billing?view=messages');
    await expect(page.getByTestId('group-view-members')).toHaveAttribute('aria-current', 'page');
    await expect(page.getByTestId('group-sub-balance')).toHaveAttribute('aria-pressed', 'true');
    // 0.59: a manual group has no tab of members: the address opens its Activity.
    await page.goto('/c/manual/g/ledger-sink?view=members');
    await expect(page.getByTestId('group-view-flow')).toHaveAttribute('aria-current', 'page', { timeout: 30_000 });
    await expect(page).not.toHaveURL(/view=members/);
    await expect(page.getByTestId('group-view-members')).toHaveCount(0);
    await expect(page.locator('[data-testid^="group-sub-"]:not([data-testid$="-icon"])')).toHaveCount(0);
  });
});

test.describe('step 4: the history with the bands of the rebalances', () => {
  test('the rebalances of a group are lines of its history, each leading to its detail, beside the episodes of the chronicle', async ({ page }) => {
    test.setTimeout(150_000);
    // stock-reservations of `storm` loses a member and gets it back every two minutes, read in __consumer_offsets at their exact time.
    await expect
      .poll(async () => (await (await page.request.get('/api/v1/clusters/storm/groups/stock-reservations')).json()).summary?.rebalances?.count ?? 0, { timeout: 90_000, intervals: [1000] })
      .toBeGreaterThanOrEqual(5);
    await page.goto('/c/storm/g/stock-reservations?view=activity&rbview=table');
    const changes = page.locator('[data-testid="group-rebalance"][data-type="group_rebalanced"]');
    await expect(changes.first()).toBeVisible({ timeout: 30_000 });
    // Past 24 rebalances, the older ones are folded in one line.
    const others = page.locator('[data-testid="group-change"][data-type="others"]');
    if (await others.count()) await others.click();
    expect(await changes.count()).toBeGreaterThanOrEqual(5);
    // A light list: the time, what happened in a few words, and the line leads to its detail on the right.
    const first = changes.first();
    await expect(first).toContainText(/\d{2}:\d{2}:\d{2}/);
    await expect(first).toContainText(/part|arriv|revien/i);
    await first.click();
    await expect(page).toHaveURL(/^(?=.*view=activity)(?=.*[?&]rb=\d+)/);
    await expect(page.getByTestId('group-rebalance-body')).toContainText(/un membre est (parti|arrivé)/);
    // 0.59: the Trajectoire is gone: the episodes of the chronicle are lines of the History tab, all of them, beside the rebalances.
    // The chronicle is written: three episodes.
    const now = Date.now();
    const obj = { kind: 'group', name: 'stock-reservations' };
    await page.route('**/chronicle?*', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.items = [
        { source: 'episode', type: 'growing_lag', ts_lo: now - 40 * 60_000, ts: now - 30 * 60_000, object: obj, relation: 'self' },
        { source: 'episode', type: 'retention_risk', ts_lo: now - 20 * 60_000, ts: now, ongoing: true, object: obj, relation: 'self' },
        { source: 'episode', type: 'group_stalled', ts_lo: now - 50 * 60_000, ts: now - 45 * 60_000, object: obj, relation: 'self' },
      ];
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/storm/g/stock-reservations?view=activity&rbview=table');
    for (const type of ['growing_lag', 'retention_risk', 'group_stalled']) {
      await expect(page.locator(`[data-testid="group-change"][data-type="${type}"]`)).toHaveCount(1, { timeout: 30_000 });
    }
    await expect(changes.first()).toBeVisible();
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
    // What the event of that very line says (a newer one may have come since the page was read, so the line names its own event).
    const id0 = await first.getAttribute('data-id');
    const now = Date.now();
    const events = (await (await page.request.get(`/api/v1/clusters/storm/events`, { params: { from: now - 86_400_000, to: now, subject: group, types: 'group_rebalanced', limit: 200 } })).json()).items as { id: number; ts_hi: number; details: { duration_ms?: number } }[];
    // A line bears the number of its event and its date: the numbers start again each week.
    const latest = events.find((e) => `${e.id}-${e.ts_hi}` === id0);
    expect(latest, 'the event of the first line').toBeTruthy();
    const took = latest?.details.duration_ms ? `${Math.round(latest.details.duration_ms / 1000)} s` : 'durée inconnue';
    await expect(first.getByTestId('group-rebalance-took')).toContainText(took);
    await expect(first.getByTestId('group-rebalance-generation')).toContainText(/\d+ → \d+/);
    await expect(first.getByTestId('group-rebalance-counts')).toHaveText(/^\d+$/);
    await expect(first).toContainText(/part|arriv|revien/i);
    // The order: the most recent on top.
    const ids = await lines.evaluateAll((els) => els.map((e) => e.getAttribute('data-id') ?? ''));
    const dates = ids.map((id) => Number(id.split('-')[1]));
    expect(dates.every((d) => d > 0)).toBe(true);
    expect(dates).toEqual([...dates].sort((a, b) => b - a));
    // Chosen: the members before and after and the two shortcuts, on the right. A line is read once the group has settled 30 s after its end.
    await page.locator(`[data-testid="group-rebalance"][data-id="${id0}"]`).click();
    const body = page.getByTestId('group-rebalance-body');
    const age = Date.now() - (latest?.ts_hi ?? Date.now());
    const settled = age > 100_000; // 30 s, a reading of 30 s and a re-read of 60 s at the latest: the capture of before no longer stands for it
    if (settled) await expect(body.getByTestId('group-rebalance-moved-count')).toContainText('partition', { timeout: 30_000 });
    else if (age < 20_000) await expect(body.getByTestId('group-rebalance-moved-count')).toHaveText('Pas encore lu.');
    await expect(body.getByTestId('group-rebalance-before')).toContainText('Membres avant');
    await expect(body.getByTestId('group-rebalance-after')).toContainText('Membres après');
    // The column writes the short name of the drawing (0.59); the whole client id is in its bubble.
    if (settled) await expect(body.getByTestId('group-rebalance-member').first()).toHaveAttribute('aria-description', new RegExp(`^${group}`), { timeout: 30_000 });
    await expect(body.getByTestId('group-rebalance-history')).toHaveAttribute('href', /^(?=.*view=activity)(?=.*[?&]at=\d+)/);
    await expect(body.getByTestId('group-rebalance-flow')).toHaveAttribute('href', /\/c\/storm\/flow\?at=\d+&group=stock-reservations/);
    // A second click leaves the detail open; Escape lets go of the choice.
    await page.locator(`[data-testid="group-rebalance"][data-id="${id0}"]`).click();
    await expect(page).toHaveURL(new RegExp(`[?&]rb=${id0}(&|$)`));
    await page.keyboard.press('Escape');
    await expect(page).not.toHaveURL(/[?&]rb=/);
    // The address of a rebalance chooses it, from a badge or the list of the history.
    const id = ids[1];
    await page.goto(`/c/storm/g/${group}?view=rebalances&rb=${id}&rbview=table`);
    await expect(page.locator(`[data-testid="group-rebalance"][data-id="${id}"]`)).toHaveClass(/chosen/, { timeout: 30_000 });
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
    await expect(first.getByTestId('group-rebalance-took')).toHaveText('durée inconnue', { timeout: 30_000 });
    await expect(first).toContainText(/arriv/i);
    await first.click();
    await expect(page.getByTestId('group-rebalance-unseen')).toContainText('vu entre deux captures');
  });
});

test.describe('step 6a: the tabs of the crossing', () => {
  test('flow first, then partitions, members, history, rebalances, retention, access', async ({ page }) => {
    test.setTimeout(120_000);
    // 0.59: the screen of the crossing is gone: each of its addresses opens the page of the group, filtered on the topic.
    const open = async (view: string, at: RegExp) => {
      await page.goto(crossingUrl('banc', 'billing', 'orders', view));
      await expect(page).toHaveURL(/\/g\/billing\?/, { timeout: 30_000 });
      await expect(page).toHaveURL(/[?&]q=orders/);
      await expect(page).toHaveURL(at);
    };
    await open('flow', /view=description/);
    for (const v of ['flow', 'description', 'topics', 'members', 'access', 'activity']) await expect(page.getByTestId(`group-view-${v}`)).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId('crossing-views')).toHaveCount(0);
    await expect(page.getByTestId('group-description')).toBeVisible({ timeout: 30_000 });

    await open('partitions', /(?=.*view=topics)(?=.*form=table)/);
    await expect(page.locator('[data-testid="group-lag-row"][data-topic="orders"]').first()).toBeVisible({ timeout: 30_000 });
    // Members: the two that hold a partition of the topic.
    await open('members', /view=members/);
    await page.getByTestId('group-sub-balance').click();
    await expect(page.getByTestId('balance-member')).toHaveCount(2);
    // The curves and the grid of the partitions: the Activity of the group, on the topic.
    for (const v of ['history', 'heatmap']) {
      await open(v, /lu=topic(%3A|:)orders/);
      await expect(page.getByTestId('group-view-flow')).toHaveAttribute('aria-current', 'page');
    }
    await open('rebalances', /view=activity/);
    await expect(page.getByTestId('group-history')).toBeVisible({ timeout: 30_000 });
    // Retention: the Lag tab, a partition of the topic chosen.
    await open('retention', /(?=.*view=topics)(?=.*sub=retention)/);
    await expect(page.getByTestId('group-part-sheet')).toHaveAttribute('data-topic', 'orders', { timeout: 30_000 });
    // Access: the one of the group, not of the topic.
    await open('access', /view=access/);
    await page.getByTestId('group-settings-axis-access').click();
    await expect(page.getByTestId('access-acls')).toHaveAttribute('href', /type=group&name=billing/);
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

// 0.59: the crossing is the tab « Retard » of the group, filtered on the topic (the former address leads there). The day of a partition is one
// strip of ages; the sheet of a partition holds its two shortcuts and its gestures.
const secondRows = (page: Page) => page.getByTestId('group-lag-row');
const secondDay = (page: Page) => page.locator('[data-testid="group-lag-row"] td[data-col="day"]');

test.describe('step 6b: the partitions of the crossing', () => {
  test('titled columns, the day of each partition over the period of the band, the two shortcuts, the export', async ({ page }) => {
    test.setTimeout(240_000);
    await replayed(page);
    await page.goto(crossingUrl(REPLAY, 'clickstream-agg', 'clickstream', 'partitions'));
    const rows = secondRows(page);
    await expect(rows).toHaveCount(12, { timeout: 30_000 });
    await expect(page).toHaveURL((u) => u.searchParams.get('q') === 'clickstream' && u.searchParams.get('form') === 'table');
    await showColumns(page, 'group-lag-table', 'commit', 'end');
    await expect(page.getByTestId('group-lag-table').locator('thead th')).toContainText(['Partition', 'Membre', 'Position lue', 'Fin du log', 'Non lus', '24 h']);
    // One strip a partition, over the period of the band.
    await expect(secondDay(page).locator('svg')).toHaveCount(12, { timeout: 30_000 });
    // The sheet of a partition: the two shortcuts, each with the pictogram of the page it leads to.
    const first = rows.first();
    const p = await first.getAttribute('data-partition');
    await first.locator('td').nth(1).click();
    const sheet = page.getByTestId('group-part-sheet');
    await expect(sheet).toHaveAttribute('data-partition', p!);
    const around = sheet.getByRole('link', { name: 'Messages autour' });
    await expect(around.locator('svg')).toHaveCount(1);
    await expect(around).toHaveAttribute('href', new RegExp(`/c/kafka4-replay/messages\\?.*partition=${p}.*around=\\d+`));
    const placement = sheet.getByTestId('group-part-sheet-placement');
    await expect(placement).toContainText('Partitions celle-ci');
    await expect(placement.locator('svg')).toHaveCount(1);
    await expect(placement).toHaveAttribute('href', /\/c\/kafka4-replay\/t\/clickstream\?.*tab=partitions&partition=\d+/);
    // The replay cluster is closed to actions: the gestures on the partition are off.
    await expect(sheet.getByTestId('group-part-sheet-skip')).toHaveAttribute('aria-disabled', 'true');
    await expect(sheet.getByTestId('group-part-sheet-reset')).toHaveAttribute('aria-disabled', 'true');
    // The export: the partitions as the page shows them.
    await page.getByTestId('export-button').click();
    await expect(page.getByTestId('export-file')).toContainText('group-positions');
    const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
    const text = await (await import('node:fs/promises')).readFile((await download.path()) ?? '', 'utf8');
    expect(text).toContain('partition,member,commit,end,lag');
  });

  test('a row beyond the partitions that the grid draws has no strip of its day', async ({ page }) => {
    await page.route(/\/groups\/billing\/lag-grid\?/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.rows = (body.rows ?? []).slice(0, 1);
      await route.fulfill({ response: res, json: body });
    });
    await page.goto(crossingUrl('banc', 'billing', 'orders', 'partitions'));
    await expect(secondRows(page)).toHaveCount(6, { timeout: 30_000 });
    await expect(secondDay(page).locator('svg')).toHaveCount(1, { timeout: 30_000 });
    await expect(secondDay(page).filter({ hasText: '–' })).toHaveCount(5);
  });
});

test.describe('step 7: the retention and the words', () => {
  test('a group of many topics: the former address leads to the lag, every value is a line that opens on its partitions, and every partition can be asked for', async ({ page }) => {
    test.setTimeout(180_000);
    await page.goto('/c/wide/g/archive?view=retention');
    await expect(page).toHaveURL((u) => u.searchParams.get('view') === 'topics' && u.searchParams.get('sub') === 'retention', { timeout: 60_000 });
    // 2,000 topics of a group without member: the lag is read by broker, one line each.
    await page.goto('/c/wide/g/archive?view=topics&form=table');
    const heads = page.getByTestId('lag-table-subtotal');
    await expect(heads.first()).toBeVisible({ timeout: 60_000 });
    expect(await heads.count()).toBeGreaterThanOrEqual(11);
    // The first line is open on its first 20 partitions; the others are asked for.
    const rows = secondRows(page);
    await expect(rows).toHaveCount(20);
    const all = Number((await heads.first().innerText()).match(/(\d[\d\s]*)\spartitions/)![1].replace(/\s/g, ''));
    expect(all).toBeGreaterThan(20);
    await page.getByTestId('lag-table-more').click();
    await expect(rows).toHaveCount(all, { timeout: 90_000 });
    // Any topic is found by the filter, with its partitions.
    const topic = (await rows.last().getAttribute('data-topic'))!;
    await page.goto(`/c/wide/g/archive?view=topics&form=table&q=${topic}`);
    await expect.poll(() => rows.evaluateAll((els) => [...new Set(els.map((e) => e.getAttribute('data-topic')))]), { timeout: 60_000 }).toEqual([topic]);
    // The time left before a loss is a column, and the lines sort by it: the closest to a loss first.
    await expect(page.getByTestId('group-lag-sort-margin')).toBeVisible();
  });

  test('the state Empty of Kafka is said in French in the filters and in the list of the streams', async ({ page }) => {
    await page.goto('/c/demo/org?tab=groups');
    await openFilters(page);
    await expect(page.getByTestId('org-state-Empty')).toContainText('Vide', { timeout: 30_000 });
    await page.goto('/c/streams/streams?lu=app:legacy-billing-sync');
    await expect(page.getByTestId('stream-detail')).toContainText('Vide', { timeout: 30_000 });
  });
});

test.describe('the findings of the review', () => {
  test('the day of a partition is coloured by the age of its oldest unread message, column by column', async ({ page }) => {
    test.setTimeout(240_000);
    await replayed(page);
    // The grid of the route, written: the last four columns of each partition are 30 s, 90 s, 600 s and 1,800 s behind.
    await page.route(/\/groups\/clickstream-agg\/lag-grid\?/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      for (const row of body.rows ?? []) {
        const n = row.cells.length;
        row.behind = Array.from({ length: n }, (_, i) => (i >= n - 4 ? [30, 90, 600, 1800][i - (n - 4)] : null));
      }
      await route.fulfill({ response: res, json: body });
    });
    await page.goto(`/c/${REPLAY}/g/clickstream-agg?view=topics&form=table`);
    const day = secondDay(page).first();
    await expect(day).toBeVisible({ timeout: 30_000 });
    // The steps of 1, 5, 15 minutes and 2 hours.
    for (const tier of ['a0', 'a19', 'a26', 'a33']) await expect(day.locator(`rect[fill="var(--hm-${tier})"]`).first()).toBeAttached();
  });

  test('the lag in time of a partition is told in the table, as an age or as up to date', async ({ page }) => {
    test.setTimeout(240_000);
    await replayed(page);
    await page.goto(`/c/${REPLAY}/g/clickstream-agg?view=topics&sub=map&form=table`);
    await expect(secondRows(page).first().locator('td[data-col="time"]')).toContainText(/^\s*(à jour|(plus de )?\d[\d,]* ?(s|min|h|j)\b.*)\s*$/, { timeout: 30_000 });
  });

  test('the former address of the rebalances of the crossing leads to the history, which lists each rebalance with what it moved', async ({ page }) => {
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
      body.items = [{ id: 9001, ts_lo: T, ts_hi: T, type: 'group_rebalanced', severity: 'info', subject: group, details: { generation: 5, previous_generation: 4, joined: [], left: ['x'], members: 3, duration_ms: 20_000, counted: true } }];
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
    // 0.59: the former address of the crossing leads to the history of the group, which lists every rebalance, whatever it moved.
    const open = async () => {
      await page.goto(crossingUrl('storm', group, topic, 'rebalances'));
      await expect(page).toHaveURL((u) => u.searchParams.get('view') === 'activity' && u.searchParams.get('q') === topic);
      await view(page, 'group-rebalances-view-table');
      // A rebalance chosen reads its members, on the right.
      await page.getByTestId('group-rebalance').first().click({ timeout: 60_000 });
    };
    const moved = page.getByTestId('group-rebalance-body').getByTestId('group-rebalance-moved-count');
    await open();
    await expect(moved).toContainText('1 partition déplacée', { timeout: 60_000 });
    // The partition that moved is one of the topic asked.
    moves = 'topic';
    await open();
    await expect(moved).toContainText('1 partition déplacée', { timeout: 60_000 });
    await expect(page.getByTestId('group-history-top')).toContainText('1 rééquilibrage en');
    // Its hour is exact (__consumer_offsets): nothing says it was only seen by its effects.
    await expect(page.getByTestId('group-rebalance-unseen')).toHaveCount(0);
  });
});

test.describe('step 8a: the band of the groups', () => {
  test('the verdict and the four figures above the line of choice, at 1280 px', async ({ page }) => {
    test.setTimeout(120_000);
    await page.goto('/c/banc/org?tab=groups');
    await expect(page.getByTestId('summary-band')).toBeVisible({ timeout: 30_000 });
    for (const key of ['lag', 'read', 'nomember', 'restless']) await expect(page.getByTestId(`groups-top-${key}`)).toBeVisible();
    await oneLine(page);
    const { summary } = (await (await page.request.get('/api/v1/clusters/banc/consumers/board')).json()) as { summary: { total: number; trouble: number } };
    // analytics is stopped with a lag: in trouble, and among the stopped.
    expect(summary.trouble).toBeGreaterThanOrEqual(1);
    // Where the line lacks room, the groups in trouble are said in the bubble of the verdict.
    await page.getByTestId('summary-band-verdict').hover();
    await expect(page.locator('#tip-bubble')).toContainText(`${summary.trouble} en difficulté`);
    // Where the line lacks room, the stopped are said in the bubble of the figure of the groups without member.
    await page.getByTestId('groups-top-nomember').hover();
    await expect(page.locator('#tip-bubble')).toContainText(/\d+ arrêtés?/);
    await expect(page.getByTestId('summary-band-verdict')).toContainText(new RegExp(`(sur ${summary.total} |\\b${summary.total} consumer groups?)`));
  });

  test('a long name of a group does not push the figures off their line at 1280 px', async ({ page }) => {
    const name = 'logistics-parcels-sync-warehouse-eu-west-replica-consumer-v2';
    await page.route(/\/api\/v1\/clusters\/banc\/consumers\/board/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      // The same route serves the cells of the drawing, which have no summary.
      if (body.summary) Object.assign(body.summary, { lag: 1000, most: { name, lag: 900 } });
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/banc/org?tab=groups');
    await expect(page.getByTestId('groups-top-lag')).toContainText(name.split('-')[0], { timeout: 30_000 });
    await oneLine(page);
  });

  test('a cluster without any group says why the rates and the lag are not told', async ({ page }) => {
    await page.route(/\/api\/v1\/clusters\/banc\/consumers\/board/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      if (!body.summary) return route.fulfill({ response: res, json: body });
      body.rows = [];
      body.total = 0;
      body.summary = { total: 0, late: 0, retention: 0, level: 'ok', no_member: { count: 0, waiting: false }, restless: 0 };
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/banc/org?tab=groups');
    await expect(page.getByTestId('summary-band-verdict')).toContainText('Aucun consumer group', { timeout: 30_000 });
    for (const key of ['read', 'lag']) await expect(page.getByTestId(`groups-top-${key}`)).toContainText('—');
    await oneLine(page);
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
    await showColumns(page, 'org-groups', 'last_advance');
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
    await showColumns(page, 'org-groups', 'last_advance');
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
    await showColumns(page, 'org-groups', 'last_advance');
    const cell = page.locator('[data-testid="org-groups"] td[data-col="last_advance"]').first();
    await expect(cell).toBeVisible({ timeout: 30_000 });
    await cell.hover();
    await expect(page.locator('#tip-bubble')).toContainText('D’après les relevés');
  });
});

// 0.59: the log timeline of the crossing is gone with its screen. Where a group stands on each partition is read on « Retard », and the log
// timeline is one link away (the page of the messages), and in the panel of a reset.
test.describe('step 8c: the log timeline of the crossing', () => {
  test('where the group stands on each partition, a click reads there, and the timeline of the log is one link away', async ({ page }) => {
    test.setTimeout(240_000);
    await scenario(page); // the replay of `demo` is over
    await page.goto('/c/demo/g/clickstream-agg?view=topics&form=table&q=clickstream');
    const row = page.locator('[data-testid="group-lag-row"][data-partition="3"]');
    await expect(row.locator('td[data-col="time"]')).toContainText(/à jour|\d/, { timeout: 60_000 });
    await row.locator('td').nth(1).click();
    const sheet = page.getByTestId('group-part-sheet');
    await expect(sheet).toHaveAttribute('data-partition', '3');
    const around = sheet.getByRole('link', { name: 'Messages autour' });
    await expect(around.locator('svg')).toHaveCount(1);
    await expect(around).toHaveAttribute('href', /\/c\/demo\/messages\?.*partition=3.*around=\d+/);
    await sheet.getByTestId('group-part-sheet-timeline').click();
    // The page of the messages draws the log of the partition in time, where a click picks a date.
    await expect(page.getByText('un clic choisit la date')).toBeVisible({ timeout: 60_000 });
  });

  test('a failed reading of the axis is said where it is drawn, and a past date reads nothing at the position of the group', async ({ page }) => {
    test.setTimeout(240_000);
    await scenario(page);
    await page.route(/\/topics\/orders\/timeline\?/, (route) => route.fulfill({ status: 500, json: { error: 'no axis' } }));
    await page.goto('/c/atelier/g/analytics');
    await page.getByTestId('group-action-reset').click();
    await page.getByTestId('offsets-to-date').click();
    await page.getByTestId('offsets-range-1h').click();
    await expect(page.getByTestId('offsets-axis-error')).toContainText('no axis', { timeout: 60_000 });
    // A group is dated by the marks of the present only: at a date, the sheet of a partition reads nothing at its position.
    await page.goto(`/c/demo/g/clickstream-agg?view=topics&form=table&q=clickstream&at=${Date.now() - 120_000}`);
    await page.locator('[data-testid="group-lag-row"][data-partition="3"] td').nth(1).click({ timeout: 60_000 });
    const sheet = page.getByTestId('group-part-sheet');
    await expect(sheet).toBeVisible();
    await expect(sheet.getByRole('link', { name: /^Messages / })).toHaveCount(0);
    await expect(sheet.getByTestId('group-part-sheet-timeline')).toHaveCount(0);
  });
});

test.describe('step 9: the flow of the group and of the crossing', () => {
  test('« Ouvrir dans Flux » keeps the detail of the consumers, and the member opens on its partitions filtered', async ({ page }) => {
    test.setTimeout(120_000);
    await page.goto('/c/demo/g/billing?view=description');
    await expect(page.getByTestId('group-flow-physical')).toHaveAttribute('href', /\/c\/demo\/flow\?.*group=billing/);
    // 0.59: a member chosen in the drawing says its partitions on the right and leads to the members with it chosen.
    const member = page.getByTestId('group-desc-member').first();
    await expect(member).toBeVisible({ timeout: 30_000 });
    const id = (await member.getAttribute('data-member'))!;
    await member.click();
    const detail = page.getByTestId('object-detail');
    await expect(detail).toContainText(id);
    await expect(detail.locator('dt', { hasText: /^Partitions$/ })).toBeVisible();
    await detail.getByRole('link', { name: 'Membres', exact: true }).click();
    await expect(page).toHaveURL((u) => u.pathname === '/c/demo/g/billing' && u.searchParams.get('view') === 'members' && u.searchParams.get('lu') === `member:${id}`);
  });

  test('the crossing keeps to its group: only its members and its partitions', async ({ page }) => {
    // 0.59: the former flow of the crossing is the description of the group, filtered on the topic: the drawing is of this group alone.
    await page.goto(crossingUrl('demo', 'billing', 'orders', 'flow'));
    await expect(page).toHaveURL((u) => u.pathname === '/c/demo/g/billing' && u.searchParams.get('view') === 'description' && u.searchParams.get('q') === 'orders');
    await expect(page.getByTestId('group-desc-member').first()).toBeVisible({ timeout: 30_000 });
    const { group } = (await (await page.request.get('/api/v1/clusters/demo/groups/billing')).json()) as { group: { members: { id: string }[] } };
    const drawn = await page.getByTestId('group-desc-member').evaluateAll((els) => els.map((e) => e.getAttribute('data-member')!));
    expect(drawn.sort()).toEqual(group.members.map((m) => m.id).sort());
    // The topic asked is the one chosen: its detail leads to its partitions, the box of the column to the flow of this group.
    await expect(page.getByTestId('object-detail').getByRole('link', { name: 'Partitions', exact: true })).toHaveAttribute('href', /\/c\/demo\/t\/orders\?.*tab=partitions/);
    await expect(page.getByTestId('group-flow-physical')).toHaveAttribute('href', /\/c\/demo\/flow\?.*group=billing/);
  });
});
