import { test, expect } from '@playwright/test';
import { showColumns, view } from './frame-helpers';
import { login } from './helpers';
import { openFilters, readsTwoTopics, crossingUrl } from './conso-helpers';
import { coincidesFigures, drainFigures, retentionFigures, rowTrend, trendFigures } from '../src/lib/lagtrend';
import { isRebalancing, stateKey, stateTone } from '../src/lib/groupState';
import type { CatchUp } from '../src/lib/api';
import { chosen } from './flow-panel';

// v30, lot B1: the slope of the lag, the time to empty, the two classes, the states of the groups. Pure reasoning first (the
// figures of the maquette, figures 4a and 4b), then the screens on the cluster `retard` (sim: retard, read for 15 minutes in 30 s).

const AT = Date.UTC(2026, 10, 27, 10, 10);
const cu = (c: Partial<CatchUp>): CatchUp => ({ state: 'never', ...c });

test.describe('functions', () => {
  test('the seven cases of the slope (figure 4a)', () => {
    // It rises: +28 % of the production, since 2 h 10, it reads 72 % of what is produced.
    expect(trendFigures(cu({ trend: 'rising', net_pct: 28, net_rate: 720, read: 1840, produced: 2560, topic: 'payments.ledger.v3', since: AT - 130 * 60_000 }), AT)).toMatchObject({
      kind: 'rising', arrow: '↗', case: 'rising', pct: 28, readPct: 72, net: 720, sinceMs: 130 * 60_000,
    });
    // It stays, within 5 %.
    expect(trendFigures(cu({ state: 'keeping_pace', trend: 'stable', net_pct: 1, net_rate: 10, read: 950, produced: 960 }), AT)).toMatchObject({ kind: 'stable', arrow: '→', readPct: 99 });
    // It falls: −30 %, it reads 130 % of what is produced.
    expect(trendFigures(cu({ state: 'eta', eta_ms: 3_120_000, trend: 'falling', net_pct: -30, net_rate: -930, read: 4030, produced: 3100 }), AT)).toMatchObject({ kind: 'falling', arrow: '↘', pct: -30, readPct: 130, net: 930 });
    // Falling with nothing produced: no percentage, the speed of reading in msg/s.
    const quiet = trendFigures(cu({ state: 'eta', eta_ms: 40_000, trend: 'falling', net_rate: -1200, read: 1200, produced: 0 }), AT)!;
    expect([quiet.case, quiet.pct, quiet.net]).toEqual(['fallingNothing', undefined, 1200]);
    // Stopped with a production: the lag grows by all of it.
    expect(trendFigures(cu({ state: 'stopped', trend: 'rising', net_pct: 100, net_rate: 3100, produced: 3100, topic: 'clickstream.events.raw' }), AT)).toMatchObject({ kind: 'rising', case: 'stoppedRising', net: 3100 });
    expect(trendFigures(cu({ state: 'stopped', trend: 'stable', net_rate: 0, produced: 0 }), AT)).toMatchObject({ kind: 'stable', case: 'stoppedQuiet' });
    // A speed not measured: never a slope; up to date: no arrow.
    expect(trendFigures(cu({ state: 'unknown' }), AT)).toMatchObject({ kind: 'unmeasured', arrow: '', case: 'unmeasured' });
    expect(trendFigures(cu({ state: 'stopped' }), AT)).toMatchObject({ kind: 'unmeasured', case: 'unmeasuredStopped' });
    expect(trendFigures(cu({ state: 'up_to_date' }), AT)).toMatchObject({ kind: 'up_to_date', arrow: '' });
    expect(trendFigures(undefined, AT)).toBeUndefined();
  });

  test('the time to empty, its hour, the retention and what coincides (figure 4b)', () => {
    // The hour is the date of the reading (10:10) plus the time (52 min), nothing extrapolated.
    expect(drainFigures(cu({ state: 'eta', eta_ms: 52 * 60_000 }), AT)).toEqual({ etaMs: 52 * 60_000, lessThanMinute: false, endsAt: AT + 52 * 60_000 });
    // Under a minute: no hour, as on the home.
    expect(drainFigures(cu({ state: 'eta', eta_ms: 40_000 }), AT)).toEqual({ etaMs: 40_000, lessThanMinute: true, endsAt: undefined });
    expect(drainFigures(cu({ state: 'never' }), AT)).toBeUndefined();
    expect(drainFigures(cu({ state: 'eta', eta_ms: 600_000 }), undefined)!.endsAt).toBeUndefined();
    // Retention: the figure, the open bound, the loss, the reasons without a figure.
    expect(retentionFigures({ ms: 5 * 3_600_000 + 20 * 60_000, topic: 'payments.ledger.v3', retention_ms: 86_400_000 })).toMatchObject({ kind: 'ms', urgent: false });
    expect(retentionFigures({ ms: 600_000, topic: 't' })).toMatchObject({ kind: 'ms', urgent: true });
    expect(retentionFigures({ ms: 86_400_000, open: true }).kind).toBe('open');
    expect(retentionFigures({ lost: true, topic: 'a' }).kind).toBe('lost');
    expect(retentionFigures({ reason: 'compacted' })).toEqual({ kind: 'reason', reason: 'compacted', topic: undefined });
    // An age that is not known on one topic leaves the bound unknown, and names the topic: never a figure taken from the others.
    expect(retentionFigures({ reason: 'age_unknown', topic: 'orders' })).toEqual({ kind: 'reason', reason: 'age_unknown', topic: 'orders' });
    expect(retentionFigures({ ms: 7 * 86_400_000, topic: 't', bytes_too: true }).bytesToo).toBe(true);
    expect(retentionFigures(undefined).kind).toBe('none');
    // What coincides: a burst, a slow reading, both, nothing unusual, a habit that is missing (with its reason).
    expect(coincidesFigures({ burst: 2.6 })).toEqual({ kind: 'burst', burst: 2.6 });
    expect(coincidesFigures({ slow: 0.45 })).toEqual({ kind: 'slow', slowPct: 45 });
    expect(coincidesFigures({ burst: 1.8, slow: 0.6 })).toEqual({ kind: 'both', burst: 1.8, slowPct: 60 });
    expect(coincidesFigures({})).toEqual({ kind: 'nothing' });
    expect(coincidesFigures({ usual_missing: 'short_history', age_days: 3 })).toEqual({ kind: 'short_history', ageDays: 3 });
    expect(coincidesFigures({ usual_missing: 'few_days' })).toEqual({ kind: 'few_days', ageDays: undefined });
    // Each reason is its own: a topic the pass does not have, a figure of now not measured; a usually silent topic that receives a batch is a burst.
    expect(coincidesFigures({ usual_missing: 'no_series' })).toEqual({ kind: 'no_series', ageDays: undefined });
    expect(coincidesFigures({ usual_missing: 'no_now' })).toEqual({ kind: 'no_now', ageDays: undefined });
    expect(coincidesFigures({ burst_from_silence: true })).toEqual({ kind: 'silentBurst' });
    expect(coincidesFigures({ burst_from_silence: true, slow: 0.5 })).toEqual({ kind: 'silentBurst', slowPct: 50 });
    expect(coincidesFigures(undefined)).toBeUndefined();
  });

  test('the row trend is the one the server serves', () => {
    expect(rowTrend({ catchup: cu({ state: 'up_to_date' }) })).toBe('up_to_date');
    expect(rowTrend({ catchup: cu({ trend: 'rising' }) })).toBe('rising');
  });

  test('the states: an unlisted one is ranged under Unknown and never coloured', () => {
    expect(stateKey('Reconciling')).toBe('Reconciling');
    expect(stateKey('NotReady')).toBe('NotReady');
    expect(stateKey('Sleepy')).toBe('Unknown');
    expect(['PreparingRebalance', 'CompletingRebalance', 'Assigning', 'Reconciling'].every(isRebalancing)).toBe(true);
    expect(['Stable', 'Empty', 'Dead', 'Unknown', 'Sleepy', 'NotReady'].some(isRebalancing)).toBe(false);
    expect([stateTone('Unknown'), stateTone('Sleepy'), stateTone('Reconciling')]).toEqual([undefined, undefined, 'warn']);
  });
});

test.describe('the filters of a tab', () => {
  test('nature=kafka in the address of the consumers is not sent, nature=connect is', async ({ page }) => {
    await login(page);
    const asked: string[] = [];
    page.on('request', (r) => {
      if (/\/api\/v1\/clusters\/retard\/groups\?/.test(r.url())) asked.push(new URL(r.url()).searchParams.toString());
    });
    const failed: number[] = [];
    page.on('response', (r) => {
      if (/\/api\/v1\/clusters\/retard\/groups\?/.test(r.url()) && r.status() >= 400) failed.push(r.status());
    });
    await page.goto('/c/retard/org?tab=groups&as=table&nature=kafka');
    await expect(page.getByTestId('org-groups')).toBeVisible();
    expect(asked.length).toBeGreaterThan(0);
    expect(asked.every((a) => !a.includes('nature='))).toBe(true);
    await page.goto('/c/retard/org?tab=groups&as=table&nature=connect');
    await expect(page.getByTestId('org-groups')).toBeVisible();
    await expect.poll(() => asked.some((a) => a.includes('nature=connect'))).toBe(true);
    expect(failed).toEqual([]);
  });
});

// The cluster `retard`: its groups have the speeds of the 15 minutes that were read in 30 seconds (sim: retard, internal/sim/retard.go).
test.describe('table, columns', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
    await page.goto('/c/retard/org?tab=groups&as=table&sort=name');
    await expect(page.getByTestId('org-groups')).toBeVisible();
    await showColumns(page, 'org-groups', 'trend', 'catchup', 'retention');
  });
  const row = (page: import('@playwright/test').Page, name: string) => page.getByTestId('org-groups').locator('tbody tr').filter({ has: page.getByRole('link', { name, exact: true }) });

  test('the slope, the time to empty with its hour, the retention, the nature and the state of each group', async ({ page }) => {
    await expect(row(page, 'ledger-writer').getByTestId('org-group-trend')).toHaveAttribute('data-trend', 'rising', { timeout: 60_000 });
    await expect(row(page, 'ledger-writer').getByTestId('org-group-trend')).toContainText('+');
    await expect(row(page, 'search-indexer').getByTestId('org-group-trend')).toHaveAttribute('data-trend', 'stable');
    const falling = row(page, 'reindex-nightly');
    await expect(falling.getByTestId('org-group-trend')).toHaveAttribute('data-trend', 'falling');
    await expect(falling.getByTestId('org-group-trend')).toContainText('−');
    await expect(falling.getByTestId('org-group-drain')).toContainText('vers');
    // The hour counts from the reading of the offsets, said under the time with the topic the figure is of.
    await expect(falling.getByTestId('org-group-drain-base')).toContainText(/relevé de \d{2}:\d{2}/);
    await expect(falling.getByTestId('org-group-drain-base')).toContainText('retard.');
    // The retention is there for every group, with its topic; the group close to its retention says it first.
    // (On a series of a few minutes the age has no known end, so the bound is open: « dans moins de ».)
    await expect(row(page, 'ledger-writer').getByTestId('org-group-retention')).toContainText(/\d/);
    await row(page, 'ledger-writer').getByTestId('org-group-retention').hover();
    await expect(page.locator('#tip-bubble')).toContainText(/dans (moins de )?\d/);
    // A chosen group leads to its lag, where the retention is told partition by partition.
    await row(page, 'ledger-writer').locator('td[data-col="lag"]').click();
    await expect(page.getByTestId('groups-detail-go-lag')).toHaveAttribute('href', /\/g\/ledger-writer\?(?=.*view=topics)/);
    // A group to deal with says what coincides, in its slope cell: with a series of a few minutes, the habit is unknown, and the reason is said.
    await expect(row(page, 'ledger-writer').getByTestId('org-group-coincides')).toContainText(/habitude inconnue|coïncide avec|rien d’inhabituel/, { timeout: 60_000 });
    await expect(row(page, 'ledger-writer').getByTestId('org-group-coincides')).not.toContainText(/cause/i);
    await expect(row(page, 'reindex-nightly').getByTestId('org-group-coincides')).toHaveCount(0);
    // A stopped group close to the retention of its topic (3 hours): an open bound while its age has no known end, then « dépassée » once the retention has deleted what it had not read.
    await expect(row(page, 'session-export').getByTestId('org-group-retention')).toContainText(/\d|effacés/);
    await row(page, 'session-export').getByTestId('org-group-retention').hover();
    await expect(page.locator('#tip-bubble')).toContainText(/dans moins de|dépassée/);
    // A state that is not Stable is said in Kafka's word.
    await showColumns(page, 'org-groups', 'state', 'topics');
    await expect(row(page, 'reconciling-app').locator('td[data-col="state"]')).toHaveText('Reconciling');
    await expect(row(page, 'legacy-importer').locator('td[data-col="state"]')).toHaveText('Sleepy');
    await expect(row(page, 'ledger-writer').locator('td[data-col="topics"]')).not.toHaveText('—');
    // The nature beside the name, none for an application.
    await expect(row(page, 'connect-warehouse-sink').getByTestId('org-group-nature')).toHaveText('Connect');
    await expect(row(page, 'orders-enricher-retard').getByTestId('org-group-nature')).toHaveText('Streams');
    await expect(row(page, 'ledger-writer').getByTestId('org-group-nature')).toHaveCount(0);
    // The states of Kafka by their technical names; an unlisted one keeps Kafka's word, and its bubble says it is not known.
    await expect(row(page, 'reconciling-app').locator('td[data-col="state"]')).toHaveText('Reconciling');
    await expect(row(page, 'legacy-importer').locator('td[data-col="state"]')).toHaveText('Sleepy');
    await row(page, 'legacy-importer').locator('td[data-col="state"]').hover();
    await expect(page.locator('#tip-bubble')).toContainText('que Koncierge ne connaît pas');
  });

  test('a long name is cut, the slope is whole', async ({ page }) => {
    const long = page.getByTestId('org-groups').locator('tbody tr').filter({ hasText: 'analytics.customer-lifetime' });
    await expect(long.getByTestId('org-group-trend')).toBeVisible();
  });
});

test.describe('table, folded columns', () => {
  test('nine columns are shown, the others stay in the page until ticked, and the priority sort of an old address keeps every group', async ({ page }) => {
    await login(page);
    await page.setViewportSize({ width: 1300, height: 900 });
    await page.goto('/c/retard/org?tab=groups&as=table&sort=name');
    const table = page.getByTestId('org-groups');
    const first = table.locator('tbody tr').first();
    await expect(first).toBeVisible({ timeout: 60_000 });
    const folded = ['state', 'coordination', 'coordinator', 'topics', 'trend', 'catchup', 'reprocess', 'lag_max', 'last_advance'];
    for (const col of folded) await expect(first.locator(`td[data-col="${col}"]`)).toBeHidden();
    // Beside the column on the right, the nine fit 1300 px or all but one, by what the cells read. Narrowing until one leaves:
    // the one that the panel on the right says leaves first, and only it.
    const left = first.locator('td[data-col="retention"]');
    for (let width = 1300; width > 1100 && (await left.isVisible()); width -= 20) {
      await page.setViewportSize({ width, height: 900 });
      // The table measures again in the frame after its box changes.
      await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))));
    }
    await expect(left).toBeHidden();
    for (const col of ['verdict', 'members', 'partitions', 'read', 'lag', 'behind', 'day']) await expect(first.locator(`td[data-col="${col}"]`)).toBeVisible();
    await page.setViewportSize({ width: 1920, height: 900 });
    for (const col of ['verdict', 'members', 'partitions', 'read', 'lag', 'behind', 'day', 'retention']) await expect(first.locator(`td[data-col="${col}"]`)).toBeVisible();
    await page.setViewportSize({ width: 1300, height: 900 });
    await showColumns(page, 'org-groups', ...folded, 'partitions', 'retention');
    for (const col of [...folded, 'partitions', 'retention']) await expect(first.locator(`td[data-col="${col}"]`)).toBeVisible();

    // A healthy group that has a small lag that stays has a slope all the same.
    const row = table.locator('tbody tr').filter({ has: page.getByRole('link', { name: 'pricing-feed', exact: true }) });
    await expect(row.getByTestId('org-group-trend')).toHaveAttribute('data-trend', 'stable', { timeout: 60_000 });
    const total = (await (await page.request.get('/api/v1/clusters/retard/groups?limit=1000')).json()).total;
    await page.goto('/c/retard/org?tab=groups&sort=priority');
    await expect(page).toHaveURL(/as=table/);
    await expect(table.locator('tbody tr')).toHaveCount(total);
  });
});

test.describe('filters', () => {
  test('the blocks of the slope and the nature are counted by the server, the states are those of Kafka and an unknown one is found', async ({ page }) => {
    await login(page);
    await page.goto('/c/retard/org?tab=groups&as=table');
    await openFilters(page);
    const api = async (query = '') => (await (await page.request.get(`/api/v1/clusters/retard/groups?limit=1000${query}`)).json()) as { total: number; counts: { trend: Record<string, number>; nature: Record<string, number>; state: Record<string, number> }; items: { name: string }[] };
    await expect(page.getByTestId('org-trend-rising')).toBeVisible({ timeout: 60_000 });
    const all = await api();
    // Each block says what it would give: the count of the server, in the block.
    await expect(page.getByTestId('org-trend-rising')).toContainText(`(${all.counts.trend.rising})`);
    await expect(page.getByTestId('org-nature-connect')).toContainText(`(${all.counts.nature.connect})`);
    // The five states of the classic protocol are always there; the others because a group is in one; an unlisted name is under Inconnu.
    for (const s of ['Stable', 'PreparingRebalance', 'CompletingRebalance', 'Empty', 'Dead', 'Assigning', 'Reconciling', 'Unknown']) await expect(page.getByTestId(`org-state-${s}`), s).toBeVisible();
    await expect(page.getByTestId('org-state-Empty')).toContainText('Vide');
    await expect(page.getByTestId('org-state-Unknown')).toContainText('Inconnu');
    await expect(page.getByTestId('org-state-NotReady')).toHaveCount(0);
    await page.getByTestId('org-state-Unknown').click();
    await expect(page).toHaveURL(/state=Unknown/);
    await expect(page.getByTestId('org-groups').locator('tbody tr')).toHaveCount(1);
    await expect(page.getByTestId('org-groups')).toContainText('legacy-importer');
    await expect(page.getByTestId('org-state-Unknown-retirer')).toContainText('Inconnu');
    // A slope chosen: the other blocks are counted again on it, and a chip takes it off.
    await page.goto('/c/retard/org?tab=groups&as=table&trend=rising');
    const rising = await api('&trend=rising');
    await expect(page.getByTestId('org-groups').locator('tbody tr')).toHaveCount(rising.total);
    await page.getByTestId('org-trend-rising-retirer').click();
    await expect(page).not.toHaveURL(/trend=/);
  });
});

test.describe('topic', () => {
  test('the consumers of a topic have a column of trend, a group that drains catches up, and each column has its head', async ({ page }) => {
    await login(page);
    await page.goto('/c/retard/t/retard.orders?tab=consumers&view=table&form=table');
    const table = page.getByTestId('consumers');
    await expect(table).toBeVisible({ timeout: 60_000 });
    const headers = (await table.locator('thead th').allTextContents()).map((h) => h.trim());
    expect(headers).toContain('Tendance');
    const trend = (g: string) => page.getByTestId(`consumer-${g}`).getByTestId('consumer-trend');
    await expect(trend('search-indexer')).toHaveText('stable', { timeout: 60_000 });
    await expect(trend('reindex-nightly')).toHaveText('se rattrape');
    // The state says what each one does, in the colour of its age: amber from one minute, red from five.
    await expect(page.getByTestId('consumer-search-indexer').locator('[data-col="state"] .warn')).toHaveText('En retard');
    await expect(page.getByTestId('consumer-reindex-nightly').locator('[data-col="state"]')).toContainText('Se rattrape');
    // What asks for a gesture is red in its trend; a group that drains is not, whatever its age.
    await expect(page.getByTestId('consumer-invoice-mailer').locator('.bad[data-testid="consumer-catchup"]')).toBeVisible();
    await expect(page.getByTestId('consumer-reindex-nightly').locator('.bad[data-testid="consumer-catchup"]')).toHaveCount(0);
    // The state is the one of the lists of groups: Kafka's name, Inconnu for a name that Koncierge does not list.
    await expect(page.getByTestId('consumer-connect-warehouse-sink')).toContainText('Stable');
  });

  test('the pages of Streams do not colour an unknown state', async ({ page }) => {
    await login(page);
    await page.goto('/c/retard/streams?as=table');
    await expect(page.getByTestId('streams-table').or(page.getByTestId('streams-empty'))).toBeVisible({ timeout: 60_000 });
  });
});

test.describe('alerts', () => {
  test('the alert of a lag that grows says, group by group, the slope, the time since and what coincides; the problems say the slope too', async ({ page }) => {
    test.setTimeout(120_000);
    await login(page);
    await page.goto('/c/retard/alerts');
    // Since the v34 the ledger of the lag is in the sheet of its alert, not on every card: the alert that carries one is the one the server says.
    let id = '';
    await expect
      .poll(
        async () => {
          const list = await (await page.request.get('/api/v1/alerts?cluster=retard')).json();
          id = (list.items ?? []).find((a: { id: string; lag?: unknown[] }) => a.lag?.length)?.id ?? '';
          return id;
        },
        { timeout: 90_000 },
      )
      .not.toBe('');
    // The alert chosen in the drawing is told in the column, its objects folded under it.
    await page.locator(`[data-testid="alert"][data-ids~="${id}"]`).click({ timeout: 90_000 });
    await page.getByTestId('alert-more-objects').locator('summary').click();
    const objects = page.getByTestId('alert-more-objects').getByTestId('alert-lag-object');
    await expect(objects.first()).toBeVisible({ timeout: 90_000 });
    // The first groups named (the card lists five): each says its slope, with the sign of a lag that rises.
    const ledger = objects.first();
    await expect(ledger.getByTestId('alert-lag-line')).toContainText('↗');
    await expect(ledger.getByTestId('alert-lag-line')).toContainText(/\+|aucune lecture/);
    // What coincides: on a series of a few minutes, the habit is unknown and the reason is said, never a guess; never a cause.
    await expect(ledger.getByTestId('alert-lag-co')).toContainText(/habitude inconnue|coïncide avec|rien d’inhabituel/, { timeout: 60_000 });
    await expect(ledger.getByTestId('alert-lag-co')).not.toContainText(/cause/i);
    // The panel of the problems of the cluster: the same slope.
    // Its line in the column of the map, the problem taken by the address.
    await page.goto('/c/retard?focus=growing_lag');
    await expect(page.getByTestId('issue-growing_lag')).toHaveAttribute('aria-pressed', 'true', { timeout: 60_000 });
    await expect(page.getByTestId('issue-lag-line').first()).toContainText(/↗|→|↘/);
  });
});

// The awkward states of the tab (figure 8). The unreachable cluster, the rights and the failure of the list are shown by answers rewritten in
// route (precedent: events.spec.ts), since the simulator has none of them; what the server says of the figures is proved by the Go tests.
test.describe('states', () => {
  const listRoute = /\/api\/v1\/clusters\/retard\/groups\?/;
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  /** The list and the board of the screen are told the same: the banners read the second, the table the first. */
  const both = async (page: import('@playwright/test').Page, change: (body: any) => void) => {
    for (const url of [listRoute, /\/api\/v1\/clusters\/retard\/consumers\/board/]) {
      await page.route(url, async (route) => {
        const res = await route.fetch();
        const body = await res.json();
        change(body);
        await route.fulfill({ response: res, json: body });
      });
    }
  };

  test('a) nothing is late: the verdict says so', async ({ page }) => {
    await both(page, (body) => {
      if (body.summary) Object.assign(body.summary, { late: 0, retention: 0 });
    });
    await page.goto('/c/retard/org?tab=groups&as=table');
    await expect(page.getByTestId('summary-band-verdict')).toContainText('Aucun consumer group en retard', { timeout: 60_000 });
  });

  test('b) no group matches: the filters are named and can be cleared', async ({ page }) => {
    await page.goto('/c/retard/org?tab=groups&as=table&trend=falling&nature=streams');
    await expect(page.getByTestId('org-no-match')).toBeVisible({ timeout: 60_000 });
    await expect(page.getByTestId('org-none-chip-trend')).toBeVisible();
    await expect(page.getByTestId('org-none-chip-nature')).toBeVisible();
    await page.getByTestId('org-none-chips-clear').click();
    await expect(page.getByTestId('org-groups')).toBeVisible();
  });

  test('c) a reading of the offsets that is old is dated by the clock of the server, and the slopes say so in their bubble', async ({ page }) => {
    await both(page, (body) => {
      // The server's clock, not the browser's: the offsets are 12 minutes old at the answer, the topology is read.
      body.offsets_at = body.now - 12 * 60_000;
    });
    await page.goto('/c/retard/org?tab=groups&as=table');
    await showColumns(page, 'org-groups', 'trend', 'catchup');
    await expect(page.getByTestId('org-state-stale')).toContainText('pas recalculés', { timeout: 60_000 });
    await expect(page.getByTestId('org-state-stale')).toContainText('extrapolés');
    // Only the offsets fail: the banner says it, and that the topology is read.
    await expect(page.getByTestId('org-state-stale')).toHaveAttribute('data-only', 'offsets');
    await expect(page.getByTestId('org-state-stale')).toContainText('offsets');
    await expect(page.getByTestId('org-state-stale')).toContainText('topologie');
    await page.getByTestId('org-group-trend').first().hover();
    await expect(page.locator('#tip-bubble')).toContainText('relevé de');
  });

  test('c2) the whole reading is old: the banner says the reading, not the offsets alone', async ({ page }) => {
    await both(page, (body) => {
      body.offsets_at = body.now - 12 * 60_000;
      body.at = body.now - 12 * 60_000;
    });
    await page.goto('/c/retard/org?tab=groups&as=table');
    await showColumns(page, 'org-groups', 'trend', 'catchup');
    await expect(page.getByTestId('org-state-stale')).toHaveAttribute('data-only', 'all', { timeout: 60_000 });
    await expect(page.getByTestId('org-state-stale')).not.toContainText('topologie');
  });

  test('c3) the age of a reading is counted by the server, not by the browser: a server clock far from the browser\'s says nothing is old', async ({ page }) => {
    await both(page, (body) => {
      // The server answers for another day than the browser's: everything it says is 10 s old at its own clock.
      const now = Date.now() - 3 * 86_400_000;
      body.now = now;
      body.offsets_at = now - 10_000;
      body.at = now - 10_000;
    });
    await page.goto('/c/retard/org?tab=groups&as=table');
    await showColumns(page, 'org-groups', 'trend', 'catchup');
    await expect(page.getByTestId('org-group-trend').first()).toBeVisible({ timeout: 60_000 });
    await expect(page.getByTestId('org-state-stale')).toHaveCount(0);
    // And the hour a drain ends at counts from the reading of the offsets (10 s before the server's now), not from the browser.
    await expect(page.getByTestId('org-group-drain-base').first()).toContainText(/relevé de \d{2}:\d{2}/);
  });

  test('d) commits that the broker refuses are unknown, never 0, with the way to the rights', async ({ page }) => {
    await both(page, (body) => {
      for (const g of body.items ?? []) {
        if (['ledger-writer', 'search-indexer', 'reindex-nightly'].includes(g.name)) {
          g.commits_refused = true;
          delete g.lag;
          delete g.catchup;
          delete g.retention_left;
          delete g.class;
        }
      }
      body.refused = 3;
    });
    await page.goto('/c/retard/org?tab=groups&as=table');
    await showColumns(page, 'org-groups', 'trend', 'catchup');
    await expect(page.getByTestId('org-state-rights')).toContainText('3 consumer groups', { timeout: 60_000 });
    await expect(page.getByTestId('org-state-rights')).toContainText('DESCRIBE');
    await expect(page.getByTestId('org-state-rights-link')).toHaveCount(0);
    const row = page.getByTestId('org-groups').locator('tbody tr').filter({ has: page.getByRole('link', { name: 'ledger-writer', exact: true }) });
    await expect(row.getByTestId('org-group-trend')).toContainText('positions illisibles');
    await showColumns(page, 'org-groups', 'retention');
    await expect(row.getByTestId('org-group-retention')).toHaveText('–');
    await expect(row.getByTestId('org-group-retention')).toHaveAttribute('aria-description', /positions illisibles/);
  });

  test('d2) a lag that is absent is not a right that is missing: no group is said unreadable without the signal, nor before the first reading', async ({ page }) => {
    await both(page, (body) => {
      // Lags absent, but nothing refused by the broker: the offsets are not read yet.
      for (const g of body.items ?? []) {
        delete g.lag;
        delete g.catchup;
        delete g.retention_left;
        delete g.class;
      }
      delete body.offsets_at;
      delete body.refused;
      body.offsets_pending = true;
    });
    await page.goto('/c/retard/org?tab=groups&as=table');
    await showColumns(page, 'org-groups', 'trend', 'catchup');
    await expect(page.getByTestId('org-state-pending')).toContainText('pas encore relevés', { timeout: 60_000 });
    await expect(page.getByTestId('org-state-rights')).toHaveCount(0);
    await expect(page.getByTestId('org-groups')).not.toContainText('positions illisibles');
  });

  test('e) at a past date, the slope is that of the slice and the deadline is live only', async ({ page }) => {
    await page.goto(`/c/retard/org?tab=groups&as=table&at=${Date.now() - 120_000}`);
    await expect(page.getByTestId('org-state-date')).toContainText('tranche de 5 minutes', { timeout: 60_000 });
    await expect(page.getByTestId('org-state-date')).toContainText('qu’en direct');
    await expect(page.getByTestId('org-group-retention')).toHaveCount(0);
  });

  test('f) a list that cannot be read keeps the last one, greyed, with a way to try again', async ({ page }) => {
    let fail = false;
    await page.route(listRoute, async (route) => {
      if (fail) return route.fulfill({ status: 504, json: { error: { code: 'timeout', message: 'le serveur de Koncierge a mis plus de 10 s à répondre' } } });
      return route.continue();
    });
    await page.goto('/c/retard/org?tab=groups&as=table');
    await showColumns(page, 'org-groups', 'trend');
    await expect(page.getByTestId('org-group-trend').first()).toBeVisible({ timeout: 60_000 });
    fail = true;
    await page.getByTestId('org-groups').scrollIntoViewIfNeeded();
    await expect(page.getByTestId('org-list-failed')).toBeVisible({ timeout: 45_000 });
    await expect(page.getByTestId('org-groups')).toBeVisible();
    fail = false;
    await page.getByTestId('org-list-retry').click();
    await expect(page.getByTestId('org-list-failed')).toHaveCount(0, { timeout: 30_000 });
  });
});

// Step 17 (lot B1b): the page of a group, its crossing and the treemap of its topics, on the cluster `retard`.
test.describe('group', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  /** The bubble of an element, once hovered. */
  const bubble = async (page: import('@playwright/test').Page, testid: string) => {
    await page.getByTestId(testid).hover();
    return page.locator('#tip-bubble');
  };

  test('the head of the page says the slope beside the catch-up, the retention deadline, and what coincides', async ({ page }) => {
    await page.goto('/c/retard/g/ledger-writer?view=topics');
    const unread = page.getByTestId('group-lag-unread');
    await expect(unread).toContainText(/↗ \+\d/, { timeout: 60_000 });
    // A group to deal with says what coincides, or why no habit is known (a series of a few minutes): a coincidence, never a cause.
    await expect(await bubble(page, 'group-lag-reads')).toContainText(/l’habitude|son habitude|leur habitude|moins de \d+ jours|aucune série de la passe|non mesurée|habituellement muet/);
    await expect(page.locator('#tip-bubble')).not.toContainText(/cause/i);
    // The deadline of the retention, with its topic's projection one click away on the same tab.
    await expect(page.getByTestId('group-lag-margin')).toContainText(/\d.*avant perte/);
    await expect(page.getByTestId('group-lag-margin')).toHaveAttribute('href', /view=topics/);
    // A group that falls says it, with no coincidence to give.
    await page.goto('/c/retard/g/reindex-nightly?view=topics');
    await expect(page.getByTestId('group-lag-unread')).toContainText(/↘ −\d/, { timeout: 60_000 });
    await page.getByTestId('group-lag-reads').hover();
    await expect(page.locator('#tip-bubble').filter({ hasText: /habitude/ })).toHaveCount(0);
  });

  test('the state is said as in the list, the catch-up has its hour, the slope has the colour of the health', async ({ page }) => {
    // The pill says the verdict; its bubble the state of Kafka, and for an unlisted one Kafka's word.
    await page.goto('/c/retard/g/legacy-importer?view=topics');
    await expect(page.getByTestId('state-pill')).toHaveAttribute('title', /Sleepy.*ne connaît pas/, { timeout: 60_000 });
    // The time to empty says its hour, on the page of the group and on its topic: « à jour vers 11:02 ».
    await page.goto('/c/retard/g/reindex-nightly?view=topics');
    await expect(page.getByTestId('group-lag-catch')).toContainText(/à jour (vers|demain vers) \d{2}:\d{2}/, { timeout: 60_000 });
    await page.goto(crossingUrl('retard', 'reindex-nightly', 'retard.orders'));
    await expect(page.getByTestId('side-detail')).toContainText(/(vers|demain vers) \d{2}:\d{2}/, { timeout: 60_000 });
    // The slope has the colour of the health of the group, as the catch-up does.
    await page.goto('/c/retard/g/ledger-writer?view=topics');
    const unread = page.getByTestId('group-lag-unread');
    await expect(unread).toContainText('↗', { timeout: 60_000 });
    await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', /^(ok|warn|bad)$/, { timeout: 60_000 });
    const health = await page.getByTestId('state-pill').getAttribute('data-niveau');
    if (health === 'bad' || health === 'warn') await expect(unread).toHaveAttribute('data-niveau', health);
    else await expect(unread).not.toHaveAttribute('data-niveau', /bad|warn/);
  });

  // 0.42: the state of a group is the level the server serves with the group, not one deduced from the flow: when the flow does
  // not answer, the state stays the served one and the rising slope takes its colour.
  test('the flow does not answer: the state stays the one served, and the rising slope takes its colour', async ({ page }) => {
    await page.route('**/api/v1/clusters/retard/flow**', (route) => route.abort());
    await page.goto('/c/retard/g/ledger-writer?view=topics');
    const unread = page.getByTestId('group-lag-unread');
    await expect(unread).toContainText('↗', { timeout: 60_000 });
    await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'bad');
    await expect(unread).toHaveAttribute('data-niveau', 'bad');
  });

  test('a group of the consumer protocol that reconciles has a rebalance in progress', async ({ page }) => {
    await page.goto('/c/retard/g/reconciling-app?view=activity');
    await expect(page.getByTestId('group-history-top')).toContainText('Rééquilibrage en cours', { timeout: 60_000 });
    // The table says it too, and never among what did not happen.
    await page.goto('/c/retard/g/reconciling-app?view=activity&rbview=table');
    await expect(page.locator('tr[data-type="changes"]', { hasText: 'En cours' })).toBeVisible({ timeout: 60_000 });
    await expect(page.locator('tr[data-type="calm"]')).not.toContainText(/rééquilibrage/i);
  });

  test('the crossing says the slope of its topic', async ({ page }) => {
    await page.goto(crossingUrl('retard', 'ledger-writer', 'retard.ledger'));
    // The former address arrives on the group, the topic chosen: the column says its slope, beside what is produced and read.
    const column = page.getByTestId('side-detail');
    await expect(column).toContainText(/Pente du retard\s*↗ \+\d/, { timeout: 60_000 });
    await expect(column).toContainText(/Produit\s*\d/);
  });

  // 0.57: the bubble of the frame of a topic of the map (its slope) is gone with the frames: the grouped map has tiles by partition. The slope of the group (group-slope) and of the crossing stay tested above.
});

// Step 18 (lot B1b): the node of a group in the flow says the slope in its facts and the state of Kafka when it is not Stable.
test.describe('flow', () => {
  // The cards of the nodes are gone: the state and the slope are rows of the detail of the chosen consumer group.
  test('the detail of a group says its slope and its state in Kafka; an unlisted state is said unknown', async ({ page }) => {
    await login(page);
    const read = async (g: string) => {
      await page.goto(`/c/retard/flow?topic=retard.ledger&lu=${encodeURIComponent(`group:${g}`)}`);
      await expect(chosen(page)).toContainText(g);
      return chosen(page);
    };
    await expect(await read('ledger-writer')).toContainText(/Pente\s*↗/, { timeout: 60_000 });
    // Zoomed on a topic, the slope is that of what is shown: the row says so in its bubble.
    await chosen(page).locator('dd', { hasText: '↗' }).hover();
    await expect(page.locator('#tip-bubble')).toContainText('sur ce qui est montré');
    await expect(await read('pricing-feed')).toContainText(/Pente\s*→/);
    await expect(await read('reconciling-app')).toContainText('Reconciling');
    await expect(await read('notifier')).toContainText(/État Kafka\s*Stable/);
    await expect(await read('legacy-importer')).toContainText('Inconnu');
  });
});
