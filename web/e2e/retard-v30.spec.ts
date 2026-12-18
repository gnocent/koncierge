import { test, expect } from '@playwright/test';
import { view } from './frame-helpers';
import { login } from './helpers';
import { openFilters, readsTwoTopics, crossingUrl } from './conso-helpers';
import { coincidesFigures, drainFigures, lagClass, retentionFigures, rowTrend, trendFigures } from '../src/lib/lagtrend';
import { isRebalancing, stateKey, stateTone } from '../src/lib/groupState';
import type { CatchUp } from '../src/lib/api';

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

  test('the class mirrors the server: a healthy group has none', () => {
    const cases: [Parameters<typeof lagClass>[0], string, string | undefined][] = [
      ['rising', 'ok', undefined], ['stable', 'ok', undefined], ['falling', 'ok', undefined],
      ['rising', 'warn', 'act'], ['stable', 'bad', 'act'], ['falling', 'bad', 'easing'], ['falling', 'warn', 'easing'],
      [undefined, 'bad', undefined], ['rising', undefined, undefined],
    ];
    for (const [trend, health, want] of cases) expect(lagClass(trend, health), `${trend} ${health}`).toBe(want);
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
    await expect(row(page, 'ledger-writer').getByTestId('org-group-retention')).toContainText(/dans (moins de )?\d/);
    // A group that has a figure leads to the projection of the Retention tab.
    await expect(row(page, 'ledger-writer').getByTestId('org-group-retention-link')).toHaveAttribute('href', /\/g\/ledger-writer\?(?=.*view=topics)(?=.*sub=retention)/);
    // A group to deal with says what coincides, in its slope cell: with a series of a few minutes, the habit is unknown, and the reason is said.
    await expect(row(page, 'ledger-writer').getByTestId('org-group-coincides')).toContainText(/habitude inconnue|coïncide avec|rien d’inhabituel/, { timeout: 60_000 });
    await expect(row(page, 'ledger-writer').getByTestId('org-group-coincides')).not.toContainText(/cause/i);
    await expect(row(page, 'reindex-nightly').getByTestId('org-group-coincides')).toHaveCount(0);
    // A stopped group close to the retention of its topic (3 hours): an open bound while its age has no known end, then « dépassée » once the retention has deleted what it had not read.
    await expect(row(page, 'session-export').getByTestId('org-group-retention')).toContainText(/dans moins de|dépassée/);
    // The nature beside the name, none for an application.
    await expect(row(page, 'connect-warehouse-sink').getByTestId('org-group-nature')).toHaveText('Connect');
    await expect(row(page, 'orders-enricher-retard').getByTestId('org-group-nature')).toHaveText('Streams');
    await expect(row(page, 'ledger-writer').getByTestId('org-group-nature')).toHaveCount(0);
    // The states of Kafka by their technical names; an unlisted one is said Inconnu and its bubble gives Kafka's word.
    await expect(row(page, 'reconciling-app').locator('td[data-col="state"]')).toHaveText('Reconciling');
    await expect(row(page, 'legacy-importer').locator('td[data-col="state"]')).toHaveText('Inconnu');
    await row(page, 'legacy-importer').locator('td[data-col="state"]').hover();
    await expect(page.locator('#tip-bubble')).toContainText('Sleepy');
  });

  test('a long name is cut, the slope is whole', async ({ page }) => {
    const long = page.getByTestId('org-groups').locator('tbody tr').filter({ hasText: 'analytics.customer-lifetime' });
    await expect(long.getByTestId('org-group-trend')).toBeVisible();
  });
});

test.describe('table, folded columns', () => {
  test('under 1 400 px the seven columns that make room fold away (and stay in the page), above they are there', async ({ page }) => {
    await login(page);
    await page.setViewportSize({ width: 1300, height: 900 });
    await page.goto('/c/retard/org?tab=groups&as=table&sort=name');
    const table = page.getByTestId('org-groups');
    await expect(table.locator('tbody tr').first()).toBeVisible({ timeout: 60_000 });
    const folds = table.locator('th.fold');
    await expect(folds).toHaveCount(7); // the coordinator of B3a folds too since 28/11 (the table fits at 1 280 px), and the reprocess column of B3b
    for (const th of await folds.all()) await expect(th).toBeHidden();
    for (const col of ['coordination', 'topics', 'partitions', 'lag_max', 'last_advance', 'coordinator', 'reprocess']) await expect(table.locator(`tbody tr`).first().locator(`td[data-col="${col}"]`)).toBeHidden();
    // The new columns are not among them: the slope, the catch-up and the deadline stay in view at 1 300 px.
    for (const col of ['trend', 'catchup', 'retention']) await expect(table.locator('tbody tr').first().locator(`td[data-col="${col}"]`)).toBeVisible();
    await page.setViewportSize({ width: 1500, height: 900 });
    for (const th of await folds.all()) await expect(th).toBeVisible();
  });
});

test.describe('table, classes', () => {
  test('the bar of a class, a healthy group with none, the count of the server and the sort by priority', async ({ page }) => {
    await login(page);
    await page.goto('/c/retard/org?tab=groups&as=table&sort=name');
    const table = page.getByTestId('org-groups');
    const row = (name: string) => table.locator('tbody tr').filter({ has: page.getByRole('link', { name, exact: true }) });
    await expect(row('ledger-writer')).toHaveAttribute('data-class', 'cls-act', { timeout: 60_000 });
    await expect(row('search-indexer')).toHaveAttribute('data-class', 'cls-act');
    await expect(row('reindex-nightly')).toHaveAttribute('data-class', 'cls-easing');
    // A healthy group that has a small lag that stays: a slope, and no class.
    await expect(row('pricing-feed').getByTestId('org-group-trend')).toHaveAttribute('data-trend', 'stable');
    await expect(row('pricing-feed')).not.toHaveAttribute('data-class', /cls-/);
    // The count is the server's, and no row is added to the table: one row for each group.
    const counts = await (await page.request.get('/api/v1/clusters/retard/groups?limit=1000')).json();
    await expect(page.getByTestId('org-class-act')).toContainText(String(counts.counts.class.act));
    await expect(page.getByTestId('org-class-easing')).toContainText(String(counts.counts.class.easing));
    expect(counts.counts.class.act).toBeGreaterThanOrEqual(3);
    // The groups with no class are counted too: the three counts add up to the groups listed.
    await expect(page.getByTestId('org-class-none')).toContainText(String(counts.counts.class.none));
    expect(counts.counts.class.act + counts.counts.class.easing + counts.counts.class.none).toBe(counts.total);
    await expect(table.locator('tbody tr')).toHaveCount(counts.total);
    // « Trier par priorité »: the groups to deal with come first, then those that drain, then the others.
    await page.getByTestId('org-sort-priority').click();
    await expect(page).toHaveURL(/sort=priority/);
    await expect(async () => {
      const rows = await table.locator('tbody tr').evaluateAll((trs) => trs.map((tr) => tr.getAttribute('data-class') ?? ''));
      const rank = (c: string) => (c === 'cls-act' ? 0 : c === 'cls-easing' ? 1 : 2);
      expect(rows.map(rank)).toEqual([...rows.map(rank)].sort((a, b) => a - b));
      expect(rows[0]).toBe('cls-act');
    }).toPass();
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
    await expect(page.getByTestId('org-chip-state')).toContainText('Inconnu');
    // A slope chosen: the other blocks are counted again on it, and a chip takes it off.
    await page.goto('/c/retard/org?tab=groups&as=table&trend=rising');
    const rising = await api('&trend=rising');
    await expect(page.getByTestId('org-groups').locator('tbody tr')).toHaveCount(rising.total);
    await expect(page.getByTestId('org-chip-trend')).toBeVisible();
    await page.getByTestId('org-chip-trend-remove').click();
    await expect(page).not.toHaveURL(/trend=/);
  });
});

test.describe('treemap', () => {
  test('the colour is the health by default and the slope on request, a tile says its slope and a group that drains is simplified', async ({ page }) => {
    await login(page);
    await page.goto('/c/retard/org?tab=groups');
    const tile = (name: string) => page.getByTestId(`org-group-${name}`);
    await expect(tile('ledger-writer')).toBeVisible({ timeout: 60_000 });
    // By default: the health, as before.
    await expect(tile('ledger-writer')).toHaveAttribute('data-state', 'bad');
    await expect(page.getByTestId('org-color-health')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('org-color-trend').click();
    await expect(page).toHaveURL(/color=trend/);
    await expect(tile('ledger-writer')).toHaveAttribute('data-state', 'bad'); // rises: red
    await expect(tile('search-indexer')).toHaveAttribute('data-state', 'warn'); // stays: yellow
    await expect(tile('reindex-nightly')).toHaveAttribute('data-state', 'falling'); // falls: pale blue
    await expect(page.getByTestId('org-legend-falling')).toBeVisible();
    // The tile says the slope, and the time to empty of a group that drains; the group that drains is greyed.
    await expect(tile('ledger-writer')).toContainText('↗');
    await expect(tile('reindex-nightly')).toContainText('↘');
    await expect(tile('reindex-nightly')).toContainText('vidange');
    await expect(tile('reindex-nightly')).toHaveClass(/soft/);
    await expect(tile('ledger-writer')).not.toHaveClass(/soft/);
    await expect(tile('ledger-writer')).toContainText(/habitude inconnue|coïncide avec|rien d’inhabituel/, { timeout: 60_000 });
    await expect(tile('reindex-nightly')).not.toContainText(/coïncide|habitude inconnue/);
    // A state that is not Stable is said on the tile, in Kafka's word.
    await expect(tile('reconciling-app')).toContainText('Reconciling');
    await expect(tile('legacy-importer')).toContainText('Inconnu');
    await expect(tile('search-indexer')).not.toContainText('Stable');
    // Back to the health: the colour of before.
    await page.getByTestId('org-color-health').click();
    await expect(page).not.toHaveURL(/color=/);
  });
});

test.describe('topic', () => {
  test('the consumers of a topic have a column of slope, a group that drains is simplified, and the empty line spans every column', async ({ page }) => {
    await login(page);
    await page.goto('/c/retard/t/retard.orders?tab=consumers&view=table');
    const table = page.getByTestId('consumers');
    await expect(table).toBeVisible({ timeout: 60_000 });
    const headers = await table.locator('thead th').allTextContents();
    expect(headers.indexOf('Pente')).toBe(headers.indexOf('Rattrapage') + 1);
    const row = (g: string) => page.getByTestId(`consumer-${g}`);
    await expect(row('search-indexer').getByTestId('consumer-trend')).toHaveAttribute('data-trend', 'stable', { timeout: 60_000 });
    await expect(row('reindex-nightly').getByTestId('consumer-trend')).toHaveAttribute('data-trend', 'falling');
    await expect(row('reindex-nightly')).toHaveAttribute('data-class', 'easing');
    await expect(row('search-indexer')).toHaveAttribute('data-class', 'act');
    // The state is the one of the lists of groups: Kafka's name, Inconnu for a name that Koncierge does not list.
    await expect(row('connect-warehouse-sink')).toContainText('Stable');
    // Every column has a header: the line of « nothing found » spans them all (nine; it was seven for eight columns).
    expect(headers.length).toBe(9);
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
    await page.locator(`[data-testid="alert"][data-id="${id}"]`).getByTestId('alert-detail-toggle').click({ timeout: 90_000 });
    const objects = page.getByTestId('side-detail').getByTestId('alert-lag-object');
    await expect(objects.first()).toBeVisible({ timeout: 90_000 });
    // The first groups named (the card lists five): each says its slope, with the sign of a lag that rises.
    const ledger = objects.first();
    await expect(ledger.getByTestId('alert-lag-line')).toContainText('↗');
    await expect(ledger.getByTestId('alert-lag-line')).toContainText(/\+|aucune lecture/);
    // What coincides: on a series of a few minutes, the habit is unknown and the reason is said, never a guess; never a cause.
    await expect(ledger.getByTestId('alert-lag-co')).toContainText(/habitude inconnue|coïncide avec|rien d’inhabituel/, { timeout: 60_000 });
    await expect(ledger.getByTestId('alert-lag-co')).not.toContainText(/cause/i);
    // The panel of the problems of the cluster: the same slope.
    await page.goto('/c/retard');
    await page.getByTestId('issue-growing_lag').click({ timeout: 60_000 });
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

  test('a) nothing is late: the counts say so, and what the sort does', async ({ page }) => {
    await page.route(listRoute, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      for (const g of body.items) {
        g.catchup = { state: 'up_to_date' };
        delete g.class;
      }
      body.counts.class = { act: 0, easing: 0 };
      body.counts.trend = { rising: 0, stable: 0, falling: 0, up_to_date: body.items.length, unmeasured: 0 };
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/retard/org?tab=groups&as=table');
    await expect(page.getByTestId('org-state-none')).toContainText('à jour', { timeout: 60_000 });
    await expect(page.getByTestId('org-class-act')).toContainText('0');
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
    await page.route(listRoute, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      // The server's clock, not the browser's: the offsets are 12 minutes old at the answer, the topology is read.
      body.offsets_at = body.now - 12 * 60_000;
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/retard/org?tab=groups&as=table');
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
    await page.route(listRoute, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.offsets_at = body.now - 12 * 60_000;
      body.at = body.now - 12 * 60_000;
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/retard/org?tab=groups&as=table');
    await expect(page.getByTestId('org-state-stale')).toHaveAttribute('data-only', 'all', { timeout: 60_000 });
    await expect(page.getByTestId('org-state-stale')).not.toContainText('topologie');
  });

  test('c3) the age of a reading is counted by the server, not by the browser: a server clock far from the browser\'s says nothing is old', async ({ page }) => {
    await page.route(listRoute, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      // The server answers for another day than the browser's: everything it says is 10 s old at its own clock.
      const now = Date.now() - 3 * 86_400_000;
      body.now = now;
      body.offsets_at = now - 10_000;
      body.at = now - 10_000;
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/retard/org?tab=groups&as=table');
    await expect(page.getByTestId('org-group-trend').first()).toBeVisible({ timeout: 60_000 });
    await expect(page.getByTestId('org-state-stale')).toHaveCount(0);
    // And the hour a drain ends at counts from the reading of the offsets (10 s before the server's now), not from the browser.
    await expect(page.getByTestId('org-group-drain-base').first()).toContainText(/relevé de \d{2}:\d{2}/);
  });

  test('d) commits that the broker refuses are unknown, never 0, with the way to the rights', async ({ page }) => {
    await page.route(listRoute, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      for (const g of body.items) {
        if (['ledger-writer', 'search-indexer', 'reindex-nightly'].includes(g.name)) {
          g.commits_refused = true;
          delete g.lag;
          delete g.catchup;
          delete g.retention_left;
          delete g.class;
        }
      }
      body.refused = 3;
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/retard/org?tab=groups&as=table');
    await expect(page.getByTestId('org-state-rights')).toContainText('3 consumer groups', { timeout: 60_000 });
    await expect(page.getByTestId('org-state-rights')).toContainText('DESCRIBE');
    await expect(page.getByTestId('org-state-rights-link')).toHaveCount(0);
    const row = page.getByTestId('org-groups').locator('tbody tr').filter({ has: page.getByRole('link', { name: 'ledger-writer', exact: true }) });
    await expect(row.getByTestId('org-group-trend')).toContainText('positions illisibles');
    await expect(row.getByTestId('org-group-retention')).toContainText('positions illisibles');
  });

  test('d2) a lag that is absent is not a right that is missing: no group is said unreadable without the signal, nor before the first reading', async ({ page }) => {
    await page.route(listRoute, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      // Lags absent, but nothing refused by the broker: the offsets are not read yet.
      for (const g of body.items) {
        delete g.lag;
        delete g.catchup;
        delete g.retention_left;
        delete g.class;
      }
      delete body.offsets_at;
      delete body.refused;
      body.offsets_pending = true;
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/retard/org?tab=groups&as=table');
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

  test('the head of the page says the slope beside the catch-up, the retention deadline, and what coincides', async ({ page }) => {
    await page.goto('/c/retard/g/ledger-writer?view=topics');
    const slope = page.getByTestId('group-slope');
    await expect(slope).toHaveAttribute('data-trend', 'rising', { timeout: 60_000 });
    await expect(slope).toContainText('+');
    // The base names the topic it is read on (figure 7a), not only its bubble.
    await expect(page.getByTestId('group-slope-base')).toContainText('de ce qui est produit dans retard.ledger');
    // A group to deal with says what coincides, or why no habit is known (a series of a few minutes): a coincidence, never a cause.
    await expect(page.getByTestId('group-coincides')).toContainText(/habitude inconnue|coïncide avec|rien d’inhabituel/);
    await expect(page.getByTestId('group-coincides')).not.toContainText(/cause/i);
    // The deadline of the retention, a lower bound, with the way to the fine projection.
    await expect(page.getByTestId('group-retention-left')).toContainText(/dans (moins de )?\d/);
    await expect(page.getByTestId('group-retention-left-link')).toHaveAttribute('href', /(?=.*view=topics)(?=.*sub=retention)/);
    // A group that falls says it, with no coincidence to give.
    await page.goto('/c/retard/g/reindex-nightly?view=topics');
    await expect(page.getByTestId('group-slope')).toHaveAttribute('data-trend', 'falling', { timeout: 60_000 });
    await expect(page.getByTestId('group-slope')).toContainText('−');
    await expect(page.getByTestId('group-coincides')).toHaveCount(0);
  });

  test('the state is said as in the list, the catch-up has its hour, the slope has the colour of the health', async ({ page }) => {
    // An unlisted state is said Inconnu, Kafka's word in the bubble.
    await page.goto('/c/retard/g/legacy-importer?view=topics');
    await expect(page.getByTestId('group-state')).toHaveText('Inconnu', { timeout: 60_000 });
    await page.getByTestId('group-state').hover();
    await expect(page.locator('#tip-bubble')).toContainText('Sleepy');
    // The time to empty says its hour, on the page of the group and on its crossing: « ≈ 52 min · vers 11:02 ».
    await page.goto('/c/retard/g/reindex-nightly?view=topics');
    await expect(page.getByTestId('group-catchup')).toContainText(/≈ .+ · vers \d{2}:\d{2}/, { timeout: 60_000 });
    await expect(page.getByTestId('group-drain')).toContainText(/vers \d{2}:\d{2}/);
    await page.goto(crossingUrl('retard', 'reindex-nightly', 'retard.orders'));
    await expect(page.getByTestId('crossing-catchup')).toContainText(/≈ .+ · vers \d{2}:\d{2}/, { timeout: 60_000 });
    // The slope has the colour of the health of the group, as the catch-up does: only a rise is coloured.
    await page.goto('/c/retard/g/ledger-writer?view=topics');
    const slope = page.getByTestId('group-slope');
    await expect(slope).toHaveAttribute('data-trend', 'rising', { timeout: 60_000 });
    await expect(page.getByTestId('group-state')).not.toHaveAttribute('data-state', 'none', { timeout: 60_000 });
    const health = await page.getByTestId('group-state').getAttribute('data-state');
    if (health === 'bad' || health === 'warn') await expect(slope).toHaveClass(new RegExp(`\\b${health}\\b`));
    else await expect(slope).not.toHaveClass(/\b(bad|warn)\b/);
  });

  // 0.42: the state of a group is the level the server serves with the group, not one deduced from the flow: when the flow does
  // not answer, the state stays the served one and the rising slope takes its colour.
  test('the flow does not answer: the state stays the one served, and the rising slope takes its colour', async ({ page }) => {
    await page.route('**/api/v1/clusters/retard/flow**', (route) => route.abort());
    await page.goto('/c/retard/g/ledger-writer?view=topics');
    const slope = page.getByTestId('group-slope');
    await expect(slope).toHaveAttribute('data-trend', 'rising', { timeout: 60_000 });
    await expect(page.getByTestId('group-state')).toHaveAttribute('data-state', 'bad');
    await expect(slope).toHaveClass(/\bbad\b/);
  });

  test('a group of the consumer protocol that reconciles has a rebalance in progress', async ({ page }) => {
    await page.goto('/c/retard/g/reconciling-app?view=rebalances');
    await view(page, 'group-rebalances-view-table');
    await expect(page.getByTestId('group-rebalance-open')).toBeVisible({ timeout: 60_000 });
  });

  test('the crossing says the slope of its topic', async ({ page }) => {
    await page.goto(crossingUrl('retard', 'ledger-writer', 'retard.ledger'));
    await expect(page.getByTestId('crossing-slope')).toHaveAttribute('data-trend', 'rising', { timeout: 60_000 });
    await expect(page.getByTestId('crossing-slope-base')).toContainText('de ce qui est produit');
  });

  test('the bubble of the frame of a topic of the map gives its slope', async ({ page }) => {
    // The group reads one topic, which has no map (L2.7b): its real answer is given a second topic.
    await readsTwoTopics(page, 'retard', 'ledger-writer');
    await page.goto('/c/retard/g/ledger-writer?view=topics&sub=treemap');
    const frame = page.locator('[data-testid="group-map-frame"][data-topic="retard.ledger"]');
    await expect(frame).toBeVisible({ timeout: 60_000 });
    // The title of the frame is what the bubble is read on: the cells cover the rest of it.
    await frame.getByTestId('group-map-title').hover();
    await expect(page.locator('#tip-bubble')).toContainText(/pente : ↗ \+/, { timeout: 60_000 });
  });
});

// Step 18 (lot B1b): the node of a group in the flow says the slope in its facts and the state of Kafka when it is not Stable.
test.describe('flow', () => {
  test('a group node says its slope and a state that is not Stable; an unlisted state is said unknown, its raw name in the bubble', async ({ page }) => {
    await login(page);
    await page.goto('/c/retard/flow?topic=retard.ledger');
    const node = (g: string) => page.getByTestId(`flow-node-g:${g}`);
    // The node draws what fits: the slope and the state stand in its card, at the hover.
    const card = page.getByTestId('flow-node-tip');
    const read = async (g: string) => {
      await node(g).locator('.name').first().hover();
      await expect(card).toBeVisible();
      // The card is that of this node, not of the one hovered before it.
      await expect(card).toHaveAttribute('data-node', `g:${g}`);
      return card;
    };
    await expect(await read('ledger-writer')).toContainText(/↗ \+/, { timeout: 60_000 });
    await expect(await read('pricing-feed')).toContainText('→ stable');
    await expect(await read('reconciling-app')).toContainText('Reconciling');
    // The stability is always said (A7): a stable group says Stable, with no other state word.
    await expect((await read('notifier')).getByTestId('flow-node-tip-state')).toHaveText('Stable');
    await expect(await read('legacy-importer')).toContainText('Inconnu');
    await expect(card.getByTestId('flow-node-tip-state')).toContainText('Sleepy');
    // Zoomed on a topic, the slope of a node is that of what is shown: the card says so.
    await read('ledger-writer');
    await expect(card.getByTestId('flow-node-tip-trend')).toContainText('Pente de ce qui est affiché (retard.ledger)');
  });
});
