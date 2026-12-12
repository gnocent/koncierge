import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { openFilters, connectorUrl, connectorPane, expectConnectorUrl } from './conso-helpers';
import { timeline, view } from './frame-helpers';

// The history of a connector of Kafka Connect (v30, lot E1). `histoire` declares the simulated Connect (connect: [{name: main, sim: true}]) and
// web/e2e/seed (-connect histoire) wrote fifteen days of its history before the server started, by playing internal/connect/fake/scenario.go
// with the code of the journal: the sink audit-sink fails on Monday mornings (restarted by anne, which holds six minutes, then by bob), a
// configuration of warehouse-sink is changed through Connect itself, tmp-export is made by anne and deleted by bob, a worker changes, a gesture of bob
// is refused, a change is made while the audit trail cannot be read. It ends in the state of the simulated Connect, which the server finds
// as it is: orders-source, warehouse-sink (group connect-warehouse-sink), clickstream-archive (paused) and audit-sink (a task that fails).
// What the seed does not produce (Connect that does not answer, a period too busy, the history of before the v30, a disk that is full) is put on
// the screen with page.route; what the server says of them is proved by the tests of the package clusters.

const sheet = (name: string, journal = false) => connectorUrl('histoire', 'main', name, 'history', { win: '15d', ...(journal ? { activity: 'journal' } : {}) });
const HISTORY = (name: string) => sheet(name);
const JOURNAL = (name: string) => sheet(name, true);

test.beforeEach(async ({ page }, info) => {
  if (!info.title.startsWith('a reader')) await login(page);
});

const rows = (page: Page) => page.getByTestId('connector-row');
const row = (page: Page, name: string) => page.locator(`[data-testid="connector-row"][data-connector="${name}"]`);
const lines = (page: Page) => page.getByTestId('journal-line');
const line = (page: Page, text: string) => lines(page).filter({ hasText: text });

test.describe('liste', () => {
  test('the list gives the group, the lag and the failures of 7 days, and is filtered by type, class and sort', async ({ page }) => {
    await page.goto('/c/histoire/connect');
    await view(page, 'connect-view-table');
    await expect(rows(page)).toHaveCount(4);
    await expect(page.getByTestId('connect-now')).toContainText('tâche de fond');
    // A sink has the group of its consumers (a link) and its lag; a source has neither.
    const sink = row(page, 'warehouse-sink');
    await expect(sink.getByTestId('connector-group-link')).toHaveText(/connect-warehouse-sink/);
    await expect(sink.getByTestId('connector-group-link')).toHaveAttribute('href', /\/g\/connect-warehouse-sink$/);
    await expect(sink.getByTestId('connector-lag')).not.toHaveAttribute('data-lag', '');
    await expect(row(page, 'orders-source').getByTestId('connector-lag')).toHaveAttribute('data-lag', '');
    await expect(row(page, 'orders-source').getByTestId('connector-group-cell')).toContainText('–');
    // The failures of the 7 last days come from the journal: the sink that fails every Monday has some, the others none.
    const failures = async (name: string) => Number(await row(page, name).getByTestId('connector-failures').getAttribute('data-n'));
    expect(await failures('audit-sink')).toBeGreaterThanOrEqual(2);
    expect(await failures('orders-source')).toBe(0);

    await openFilters(page);
    // The type is a block, with how many each holds in its title; no choice « Tout »: no type token.
    await expect(page.getByTestId('connect-type-sink-retirer')).toHaveCount(0);
    await expect(page.getByTestId('connect-type-sink')).toContainText('3');
    await page.getByTestId('connect-type-sink').click();
    await expect(page).toHaveURL(/type=sink/);
    await expect(rows(page)).toHaveCount(3);
    await expect(page.getByTestId('connect-type-source')).toContainText('1');
    await page.getByTestId('connect-type-sink-retirer').click();
    await expect(rows(page)).toHaveCount(4);

    // The class is a bar to click: the most frequent ones, then the others as a count.
    const bars = page.getByTestId('connect-class-bar');
    await expect(bars).toHaveCount(4);
    await page.locator('[data-testid="connect-class-bar"][data-class$="JdbcSourceConnector"]').click();
    await expect(page).toHaveURL(/class=/);
    await expect(rows(page)).toHaveCount(1);
    await expect(row(page, 'orders-source')).toBeVisible();
    await page.locator('[data-testid="connect-class-bar"][data-class$="JdbcSourceConnector"]').click();
    await expect(rows(page)).toHaveCount(4);

    // The sort: by the failures of 7 days the sink that fails comes first; by name, the alphabet.
    await page.getByTestId('connect-sort-failures').click();
    await expect(page).toHaveURL(/sort=failures/);
    await expect(rows(page).first()).toHaveAttribute('data-connector', 'audit-sink');
    await page.getByTestId('connect-sort-name').click();
    await expect(rows(page).nth(1)).toHaveAttribute('data-connector', 'clickstream-archive');
    await page.reload();
    await expect(page.getByTestId('connect-sort-name')).toHaveAttribute('aria-pressed', 'true');
    await page.screenshot({ path: 'test-results/connect-history/list.png' });
  });

  test('a list that keeps nothing says so, and a first reading under way is told', async ({ page }) => {
    await page.goto('/c/histoire/connect?state=OTHER');
    await expect(page.getByTestId('connect-empty')).toContainText('Aucun connecteur ne correspond');
    // The first reading of Connect (the answer is a 200 with `reading`, not an error).
    await page.route('**/api/v1/clusters/histoire/connect?*', async (route) => {
      await route.fulfill({ json: { reading: true, clusters: [{ name: 'main', reachable: false, connectors: 0, failed: 0, at: 0, reading: true }], counts: { ALL: 0 }, types: {}, classes: [], other_classes: 0, total: 0, offset: 0, items: [] } });
    });
    await page.goto('/c/histoire/connect');
    await expect(page.getByTestId('connect-reading')).toContainText('première lecture');
  });
});

test.describe('détail', () => {
  test('a connector has a sentence that sums it up, and two views: now and history', async ({ page }) => {
    await page.goto('/c/histoire/connect');
    await view(page, 'connect-view-table');
    await row(page, 'audit-sink').getByTestId('connector-open').click();
    await page.getByTestId('connector-side-open').click();
    await expect(page.getByTestId('connector-name')).toContainText('audit-sink');
    const sum = page.getByTestId('connector-summary');
    await expect(sum).toBeVisible();
    await expect(page.getByTestId('summary-failures')).toContainText('échecs sur 7 jours');
    expect(Number(await page.getByTestId('summary-failures').getAttribute('data-n'))).toBeGreaterThanOrEqual(2);
    await expect(page.getByTestId('summary-last')).toContainText('dernier :');
    await expect(page.getByTestId('summary-last')).toContainText('tâche 1');
    await expect(page.getByTestId('summary-since')).toContainText('historique complet depuis le');
    // The view "now" is the screen of before: the tasks, their trace, the topics, the configuration.
    await connectorPane(page, 'summary');
    await expect(page.getByTestId('connector-sheet-tasks')).toBeVisible();
    await expect(page.getByTestId('connector-history')).toHaveCount(0);
    await connectorPane(page, 'history');
    await expectConnectorUrl(page, 'histoire', 'main', 'audit-sink', 'history');
    await expect(page.getByTestId('connector-history')).toBeVisible();
    await expect(page.getByTestId('connector-sheet-tasks')).toHaveCount(0);
    // The sentence stays in both views.
    await expect(sum).toBeVisible();
    await connectorPane(page, 'summary');
    await expect(page.getByTestId('connector-sheet-tasks')).toBeVisible();
    await page.screenshot({ path: 'test-results/connect-history/detail.png' });
  });

  test('the topics of a connector are listed with a link, and fold past twelve', async ({ page }) => {
    await page.goto(connectorUrl('histoire', 'main', 'warehouse-sink', 'flow', { flow: 'table' }));
    await expect(page.getByTestId('connector-topic').first()).toBeVisible();
    await expect(page.getByTestId('connector-topics-more')).toHaveCount(0);
    const topics = Array.from({ length: 30 }, (_, i) => `orders.v${String(i).padStart(2, '0')}`);
    await page.route('**/api/v1/clusters/histoire/connect/main/warehouse-sink', async (route) => {
      const r = await route.fetch();
      const body = await r.json();
      await route.fulfill({ response: r, json: { ...body, all_topics: topics, topics: topics.slice(0, 5), topics_total: 30 } });
    });
    await page.reload();
    await expect(page.getByTestId('connector-topic')).toHaveCount(12);
    await expect(page.getByTestId('connector-topics-more')).toContainText('18');
    await page.getByTestId('connector-topics-more').click();
    await expect(page.getByTestId('connector-topic')).toHaveCount(30);
    await page.getByTestId('connector-topics-filter').fill('v07');
    await expect(page.getByTestId('connector-topic')).toHaveCount(1);
    await expect(page.getByTestId('connector-topics-count')).toContainText('1 sur 30');
  });
});

test.describe('frise', () => {
  test('the frise has a line for the connector and one for each task, coloured by state, with the gestures above', async ({ page }) => {
    await page.goto(HISTORY('audit-sink'));
    const tl = page.getByTestId('connector-timeline');
    await expect(tl).toBeVisible();
    const lanes = page.getByTestId('timeline-lane');
    await expect(lanes).toHaveCount(3);
    await expect(lanes.nth(0)).toContainText('Connecteur');
    await expect(lanes.nth(1)).toContainText('Tâche 0');
    await expect(lanes.nth(2)).toContainText('Tâche 1');
    // The task that fails every Monday: red stretches between the stretches that run.
    const failed = lanes.nth(2).locator('[data-cls="FAILED"]');
    expect(await failed.count()).toBeGreaterThanOrEqual(3);
    await expect(lanes.nth(2).locator('[data-cls="RUNNING"]').first()).toBeVisible();
    // The connector line is failed when one of its tasks is.
    expect(await lanes.nth(0).locator('[data-cls="FAILED"]').count()).toBeGreaterThanOrEqual(3);
    // A worker is written on each line, that of the last stretch.
    await expect(lanes.nth(1).locator('.w')).toContainText('connect-');
    // The gestures of anne and bob, made through Koncierge, are marks above the lines, and the legend names what is drawn.
    const marks = page.getByTestId('timeline-mark');
    expect(await marks.count()).toBeGreaterThanOrEqual(2);
    await expect(marks.filter({ has: page.locator('[data-icon="claim"]') }).first()).toBeVisible();
    await expect(page.getByTestId('timeline-legend')).toContainText('En échec');
    await expect(page.getByTestId('timeline-legend')).toContainText('geste via Koncierge');
    // The curve of the lag of the sink comes under the lines, on the same stretch of time.
    await expect(page.getByTestId('timeline-curve')).toBeVisible();
    await page.screenshot({ path: 'test-results/connect-history/timeline.png' });
  });

  test('a stopped connector, a restart caught half-way, a worker that changed and a paused one have their colour and their mark', async ({ page }) => {
    await page.goto(HISTORY('clickstream-archive'));
    const lane = page.getByTestId('timeline-lane').first();
    await expect(lane.locator('[data-cls="STOPPED"]').first()).toBeVisible();
    await expect(lane.locator('[data-cls="PAUSED"]').first()).toBeVisible();
    await page.goto(HISTORY('orders-source'));
    await expect(page.getByTestId('timeline-mark').filter({ has: page.locator('[data-icon="reassign"]') }).first()).toBeVisible();
    await page.goto(HISTORY('warehouse-sink'));
    await expect(page.getByTestId('timeline-mark').filter({ has: page.locator('[data-icon="gear"]') }).first()).toBeVisible();
    await expect(page.getByTestId('timeline-lane').first().locator('[data-cls="RESTARTING"]').first()).toBeVisible();
  });

  test('a source has the rate of its topic under the frise, a sink the lag of its group', async ({ page }) => {
    await page.goto(HISTORY('warehouse-sink'));
    await expect(page.getByTestId('timeline-curve')).toContainText('Retard du consumer group du sink');
    await page.goto(HISTORY('orders-source'));
    await expect(page.getByTestId('timeline-curve')).toContainText(/Débit écrit dans le topic|pas de courbe/);
  });
});

test.describe('journal', () => {
  test('each failure has its trace, each gesture its author and its result', async ({ page }) => {
    await page.goto(JOURNAL('audit-sink'));
    await expect(lines(page).first()).toBeVisible();
    // The failures, with a trace to unfold.
    await page.getByTestId('journal-filter-fail').click();
    expect(await lines(page).count()).toBeGreaterThanOrEqual(3);
    const trace = lines(page).first().getByTestId('journal-trace');
    await expect(trace).toBeVisible();
    await trace.locator('summary').click();
    await expect(trace.locator('pre')).not.toBeEmpty();
    // The same trace each Monday is said so; the one that follows a recovery is a relapse.
    await expect(page.getByTestId('journal-sub').filter({ hasText: 'rechute' }).first()).toBeVisible();
    await expect(page.getByTestId('journal-sub').filter({ hasText: 'même trace que l’échec précédent' }).first()).toBeVisible();
    // The gestures and the recoveries, with who and how it ended.
    await page.getByTestId('journal-filter-gest').click();
    const anne = line(page, 'Redémarrage de la tâche 1');
    await expect(anne.first()).toBeVisible();
    await expect(anne.first().getByTestId('journal-author')).toHaveText('par anne via Koncierge');
    await expect(anne.first().getByTestId('journal-result')).toHaveAttribute('data-result', 'relapse');
    await expect(anne.first().getByTestId('journal-result')).toContainText('rechute après 6 min');
    const bob = line(page, 'Redémarrage du connecteur');
    await expect(bob.first().getByTestId('journal-author')).toContainText('par bob via Koncierge');
    await expect(bob.first().getByTestId('journal-result')).toHaveAttribute('data-result', 'held');
    // A recovery with no gesture of Koncierge names nobody.
    const alone = lines(page).filter({ hasText: 'repartie sans geste de Koncierge' });
    await expect(alone.first()).toBeVisible();
    await expect(alone.first()).not.toContainText(/ par \S+ via Koncierge/);
    await expect(alone.first().getByTestId('journal-author')).toHaveText(/sans geste de Koncierge, sur (le même|un autre) worker/);
    // The gesture that Connect refused is a line of its own.
    await page.goto(JOURNAL('orders-source'));
    await expect(line(page, 'échec du geste').first()).toBeVisible();
    await expect(line(page, 'échec du geste').first().getByTestId('journal-author')).toContainText('bob');
  });

  test('a change of configuration shows its keys before and after, and a secret is told masked', async ({ page }) => {
    await page.goto(JOURNAL('warehouse-sink'));
    await page.getByTestId('journal-filter-chg').click();
    // The two changes that name batch.size: the one made through Connect (the older) and anne's, which put the configuration back.
    const change = lines(page).filter({ hasText: 'batch.size' }).filter({ hasText: 'hors de Koncierge' }).first();
    await expect(change).toBeVisible();
    await expect(change.getByTestId('journal-author')).toHaveText('hors de Koncierge');
    await change.getByTestId('journal-config').locator('summary').click();
    await expect(change.getByTestId('journal-config')).toContainText('batch.size');
    await expect(change.getByTestId('journal-config')).toContainText('ajoutée');
    // The password put where a reference stood: masked on one side, not compared, its value written nowhere.
    await expect(change.getByTestId('journal-masked').first()).toHaveText('masquée, non comparée');
    expect(await page.content()).not.toContain('typed-in-the-clear-by-someone');
    // Put back by anne: a gesture of Koncierge, with its author.
    await page.getByTestId('journal-filter-gest').click();
    await expect(line(page, 'Configuration changée').first().getByTestId('journal-author')).toHaveText('par anne via Koncierge');
  });

  test('an operator has the link to the entry of the audit trail, and a reader does not', async ({ page }) => {
    await page.goto(JOURNAL('audit-sink'));
    await page.getByTestId('journal-filter-gest').click();
    const links = page.getByTestId('journal-audit');
    expect(await links.count()).toBeGreaterThanOrEqual(2);
    await expect(links.first()).toHaveAttribute('href', /\/c\/histoire\/journal\?entry=\d+/);
    const api = await (await page.request.get('/api/v1/clusters/histoire/connect/main/audit-sink/history?from=0&to=99999999999999')).status();
    expect(api).toBe(400);
  });

  test('a reader has the author of each change and not the entry of the audit trail', async ({ page }) => {
    await login(page, 'lecteur');
    const r = await page.request.get('/api/v1/clusters/histoire/connect');
    expect(r.status()).toBe(200);
    await page.goto(JOURNAL('audit-sink'));
    await page.getByTestId('journal-filter-gest').click();
    await expect(line(page, 'Redémarrage de la tâche 1').first().getByTestId('journal-author')).toHaveText('par anne via Koncierge');
    await expect(page.getByTestId('journal-audit')).toHaveCount(0);
    const history = await (await page.request.get('/api/v1/clusters/histoire/connect/main/audit-sink/history?from=' + (Date.now() - 14 * 86400000) + '&to=' + Date.now())).json();
    expect(JSON.stringify(history)).not.toContain('audit_id');
    // No button of gesture: they are for the operators of a cluster open to actions.
    await expect(page.getByTestId('connector-pause')).toHaveCount(0);
    await expect(page.getByTestId('connector-restart')).toHaveCount(0);
    const events = await (await page.request.get('/api/v1/clusters/histoire/events?types=connector.recovered&limit=50&from=' + (Date.now() - 14 * 86400000) + '&to=' + Date.now())).text();
    expect(events).not.toContain('audit_id');
  });

  test('a mark of the frise leads to its line of the journal', async ({ page }) => {
    await page.goto(HISTORY('warehouse-sink'));
    await page.getByTestId('timeline-mark').filter({ has: page.locator('[data-icon="gear"]') }).first().click();
    // The v34 sheet shows the event in the right column (charter, rule 20: a click on an object of a drawing opens its detail on the right).
    const sheetOfEvent = page.getByTestId('connector-event-sheet');
    await expect(sheetOfEvent).toHaveCount(1);
    const key = await sheetOfEvent.getAttribute('data-event');
    // The same event is the line that the journal marks as picked.
    await page.goto(JOURNAL('warehouse-sink') + '&event=' + encodeURIComponent(key!));
    await expect(page.locator('.jl.focus')).toHaveCount(1);
    await expect(page.locator('.jl.focus')).toHaveAttribute('id', `jl-${key}`);
  });
});

test.describe('bandeau', () => {
  test('the band of dates is not greyed on Connect: its period is the one of the history, and the list says it stays at the present', async ({ page }) => {
    await page.goto(connectorUrl('histoire', 'main', 'audit-sink', 'history'));
    await expect(page.getByTestId('time-band')).toHaveAttribute('data-off', 'false');
    await expect(page.getByTestId('time-band-off')).toHaveCount(0);
    await expect(page.getByTestId('history-window')).toContainText('maintenant');
    const span = async () => Number(await page.getByTestId('connector-timeline').getAttribute('data-to')) - Number(await page.getByTestId('connector-timeline').getAttribute('data-from'));
    await expect(page.getByTestId('connector-timeline')).toBeVisible();
    expect(Math.round((await span()) / 3_600_000)).toBe(24);
    await timeline(page);
    await page.getByRole('group', { name: 'Fenêtre du bandeau' }).getByRole('button', { name: '7 j' }).click();
    await expect(page).toHaveURL(/win=7d/);
    await expect.poll(async () => Math.round((await span()) / 86_400_000)).toBe(7);
    await page.getByRole('group', { name: 'Fenêtre du bandeau' }).getByRole('button', { name: '1 h' }).click();
    await expect.poll(async () => Math.round((await span()) / 3_600_000)).toBe(1);
    // The list is at the present, and says it under the band.
    await page.goto('/c/histoire/connect');
    await view(page, 'connect-view-table');
    await expect(page.getByTestId('connect-now')).toContainText('la liste montre les connecteurs tels qu’ils sont');
    await expect(rows(page)).toHaveCount(4);
  });
});

/** The answer of the route of history as a connector of before the v30 would have it. */
const answer = (over: Record<string, unknown>) => {
  const now = Date.now();
  return {
    connect: 'main',
    connector: 'audit-sink',
    from: now - 15 * 86400000,
    to: now,
    audit_readable: true,
    items: [],
    gaps: [],
    journal_from: 0,
    complete_from: 0,
    observed_since: 0,
    created_seen: false,
    truncated: false,
    segments: [],
    ...over,
  };
};
const mockHistory = (page: Page, body: Record<string, unknown>) => page.route('**/api/v1/clusters/histoire/connect/main/audit-sink/history*', (route) => route.fulfill({ json: body }));

test.describe('avant', () => {
  const DAY = 86400000;
  test('before the whole history only the failures are known, and the page says since when', async ({ page }) => {
    const now = Date.now();
    const [oldest, whole] = [now - 12 * DAY, now - 3 * DAY];
    await mockHistory(
      page,
      answer({
        journal_from: oldest,
        complete_from: whole,
        segments: [
          { from: now - 15 * DAY, to: oldest, kind: 'unknown' },
          { from: oldest, to: now - 9 * DAY, kind: 'partial' },
          { from: now - 9 * DAY, to: now - 9 * DAY + 3_600_000, kind: 'partial', state: 'FAILED' },
          { from: now - 9 * DAY + 3_600_000, to: whole, kind: 'partial' },
          { from: whole, to: now, kind: 'state', state: 'RUNNING', worker: 'connect-1:8083', tasks: [{ id: 0, state: 'RUNNING', worker: 'connect-1:8083' }] },
        ],
      }),
    );
    await page.goto(HISTORY('audit-sink'));
    await expect(page.getByTestId('history-earlier')).toHaveAttribute('data-kind', 'partial');
    await expect(page.getByTestId('history-earlier')).toContainText('seuls les échecs et leur fin étaient écrits');
    const lane = page.getByTestId('timeline-lane').first();
    await expect(lane.locator('[data-cls="unknown"]')).toHaveCount(1);
    await expect(lane.locator('[data-cls="partial-ok"]')).toHaveCount(2);
    await expect(lane.locator('[data-cls="partial-bad"]')).toHaveCount(1);
    await expect(page.getByTestId('timeline-observed').first()).toBeAttached();
    await expect(page.getByTestId('summary-since')).toContainText('historique complet depuis le');
    await expect(page.getByTestId('timeline-legend')).toContainText('aucun échec enregistré');
    await page.screenshot({ path: 'test-results/connect-history/before.png' });
  });

  test('a Connect declared today has nothing before its first reading, and a connector made by Koncierge starts at its creation', async ({ page }) => {
    const now = Date.now();
    const first = now - 9 * 60_000;
    await mockHistory(
      page,
      answer({
        complete_from: first,
        journal_from: first,
        segments: [
          { from: now - 15 * DAY, to: first, kind: 'unknown' },
          { from: first, to: now, kind: 'state', state: 'RUNNING', tasks: [{ id: 0, state: 'RUNNING', worker: 'connect-1:8083' }] },
        ],
      }),
    );
    await page.goto(HISTORY('audit-sink'));
    await expect(page.getByTestId('history-earlier')).toHaveAttribute('data-kind', 'first');
    await expect(page.getByTestId('history-earlier')).toContainText('pas même les échecs');
    await page.unroute('**/api/v1/clusters/histoire/connect/main/audit-sink/history*');
    const created = now - 2 * DAY;
    await mockHistory(
      page,
      answer({
        complete_from: now - 14 * DAY,
        journal_from: now - 14 * DAY,
        created_seen: true,
        observed_since: created,
        items: [{ kind: 'event', type: 'connector.created', severity: 'info', at: created, by: 'koncierge', actor: 'a.martin', details: { type: 'sink' } }],
        segments: [
          { from: now - 15 * DAY, to: created, kind: 'absent' },
          { from: created, to: now, kind: 'state', state: 'RUNNING', tasks: [{ id: 0, state: 'RUNNING', worker: 'connect-2:8083' }] },
        ],
      }),
    );
    await page.reload();
    await expect(page.getByTestId('history-earlier')).toHaveAttribute('data-kind', 'created');
    await expect(page.getByTestId('history-earlier')).toContainText('avant, ce connecteur n’existait pas');
    // Before the creation there is nothing to hatch: the connector was not there.
    await expect(page.getByTestId('timeline-lane').first().locator('[data-cls="unknown"]')).toHaveCount(0);
    await page.goto(JOURNAL('audit-sink'));
    await expect(line(page, 'Connecteur créé').getByTestId('journal-author')).toHaveText('par a.martin via Koncierge');
  });
});

test.describe('états', () => {
  test('a Connect that does not answer is told by its class, never by the raw error, and the frise hatches what was not read', async ({ page }) => {
    const now = Date.now();
    const gone = now - 20 * 60_000;
    await page.route('**/api/v1/clusters/histoire/connect?*', async (route) => {
      const r = await route.fetch();
      const body = await r.json();
      body.clusters = body.clusters.map((c: object) => ({ ...c, reachable: false, reason: 'unreachable', err: 'dial tcp 10.0.0.9:8083: i/o timeout', at: gone }));
      await route.fulfill({ response: r, json: body });
    });
    await mockHistory(
      page,
      answer({
        complete_from: now - 14 * 86400000,
        gaps: [{ from: gone, to: now, duration_ms: now - gone, reason: 'unreachable' }],
        segments: [
          { from: now - 15 * 86400000, to: gone, kind: 'state', state: 'RUNNING', tasks: [{ id: 2, state: 'RUNNING', worker: 'connect-2:8083' }] },
          { from: gone, to: now, kind: 'gap', reason: 'unreachable' },
        ],
      }),
    );
    // The class of the failure is on the list of the connectors; the sheet says it with its own banner.
    await page.goto('/c/histoire/connect');
    await expect(page.getByTestId('connect-cluster-error')).toHaveAttribute('data-reason', 'unreachable');
    await expect(page.getByTestId('connect-cluster-error')).toContainText('ne répond pas');
    await page.goto(HISTORY('audit-sink'));
    await expect(page.getByTestId('history-unreachable')).toContainText('dernier état connu');
    expect(await page.content()).not.toContain('i/o timeout');
    await expect(page.getByTestId('timeline-lane').first().locator('[data-cls="gap"]')).toHaveCount(1);
    await page.goto(JOURNAL('audit-sink'));
    await expect(lines(page).first()).toContainText('Connect n’a pas répondu pendant');
  });

  test('a connector that is gone keeps its history, with the date of its removal', async ({ page }) => {
    await page.goto(sheet('tmp-export', true));
    await expect(page.getByTestId('connector-gone')).toContainText('supprimé le');
    await expect(page.getByTestId('history-deleted')).toContainText('n’existe plus');
    await expect(page.getByTestId('connector-history')).toBeVisible();
    await expect(line(page, 'Connecteur créé').getByTestId('journal-author')).toContainText('anne');
    await expect(line(page, 'Connecteur supprimé').getByTestId('journal-author')).toContainText('bob');
    await page.screenshot({ path: 'test-results/connect-history/deleted.png' });
  });

  test('a very long name is cut in the middle and said whole in a bubble', async ({ page }) => {
    const long = 'com.acme.finance.reconciliation.eu-central.ledger-entries-to-bigquery-sink-v3';
    await page.goto(connectorUrl('histoire', 'main', long));
    const title = page.getByTestId('connector-name');
    await expect(title).toContainText('…');
    await expect(title).toContainText('com.acme.finance');
    await expect(title).toContainText('bigquery-sink-v3');
    await title.hover();
    await expect(page.locator('.tip-bubble')).toContainText(long);
  });

  test('a period too busy is told, and the frise says "not loaded" before the oldest event, never "unknown"', async ({ page }) => {
    const now = Date.now();
    const loaded = now - 4 * 86400000;
    await mockHistory(
      page,
      answer({
        complete_from: now - 14 * 86400000,
        truncated: true,
        loaded_from: loaded,
        segments: [
          { from: now - 15 * 86400000, to: loaded, kind: 'not_loaded' },
          { from: loaded, to: now, kind: 'state', state: 'RUNNING', tasks: [{ id: 0, state: 'FAILED', worker: 'connect-1:8083' }] },
        ],
      }),
    );
    await page.goto(HISTORY('audit-sink'));
    await expect(page.getByTestId('history-truncated')).toContainText('Période trop chargée');
    await expect(page.getByTestId('connector-history')).toHaveAttribute('data-truncated', 'true');
    await expect(page.getByTestId('timeline-lane').first().locator('[data-cls="notloaded"]')).toHaveCount(1);
    await expect(page.getByTestId('timeline-lane').first().locator('[data-cls="unknown"]')).toHaveCount(0);
    await expect(page.getByTestId('timeline-legend')).toContainText('non chargé');
  });

  test('Koncierge that no longer records is told, and so is an audit trail that could not be read', async ({ page }) => {
    await page.route('**/api/v1/clusters/histoire/issues*', async (route) => {
      const r = await route.fetch();
      const body = await r.json();
      body.items = [...(body.items ?? []), { id: 'storage_failed', kind: 'storage_failed', severity: 'high', focus: {}, counts: {}, total: 1, since: Date.now() - 600_000, cause: 'disk_full' }];
      await route.fulfill({ response: r, json: body });
    });
    await page.goto(HISTORY('audit-sink'));
    await expect(page.getByTestId('history-not-written')).toContainText('n’est plus enregistré');
    await expect(page.getByTestId('history-not-written-link')).toHaveAttribute('href', '/koncierge/health');
    await page.unroute('**/api/v1/clusters/histoire/issues*');
    await mockHistory(page, answer({ audit_readable: false, complete_from: Date.now() - 14 * 86400000 }));
    await page.reload();
    await expect(page.getByTestId('history-audit-unreadable')).toContainText('journal d’audit n’a pas pu être lu');
  });

  test('a stretch where Koncierge did not read is told so, never as a Connect that did not answer', async ({ page }) => {
    const now = Date.now();
    const gone = now - 3 * 3_600_000;
    await mockHistory(
      page,
      answer({
        complete_from: now - 14 * 86400000,
        gaps: [{ from: gone - 2 * 3_600_000, to: gone, duration_ms: 2 * 3_600_000, reason: 'not_read' }],
        segments: [
          { from: now - 15 * 86400000, to: gone - 2 * 3_600_000, kind: 'state', state: 'RUNNING', tasks: [{ id: 0, state: 'RUNNING' }] },
          { from: gone - 2 * 3_600_000, to: gone, kind: 'gap', reason: 'not_read' },
          { from: gone, to: now, kind: 'state', state: 'RUNNING', tasks: [{ id: 0, state: 'RUNNING' }] },
        ],
      }),
    );
    await page.goto(JOURNAL('audit-sink'));
    await expect(lines(page).first()).toContainText('Koncierge ne lisait pas pendant');
    await expect(lines(page).first()).not.toContainText('Connect n’a pas répondu');
    await page.goto(HISTORY('audit-sink'));
    await expect(page.getByTestId('timeline-legend')).toContainText('Koncierge ne lisait pas');
    await expect(page.getByTestId('timeline-legend')).not.toContainText('Connect injoignable');
  });

  test('a trace that is cut says so, with the size it had', async ({ page }) => {
    const now = Date.now();
    await mockHistory(
      page,
      answer({
        complete_from: now - 14 * 86400000,
        items: [{ kind: 'event', type: 'connector.failed', severity: 'warn', at: now - 3_600_000, details: { tasks: [{ id: 1 }], trace: 'boom', trace_full: 'x'.repeat(4096), trace_size: 11468 } }],
        segments: [{ from: now - 15 * 86400000, to: now, kind: 'state', state: 'RUNNING', tasks: [{ id: 0, state: 'RUNNING' }] }],
      }),
    );
    await page.goto(JOURNAL('audit-sink'));
    await line(page, 'Tâche 1 en échec').getByTestId('journal-trace').locator('summary').click();
    await expect(page.getByTestId('journal-trace-cut')).toContainText('trace coupée');
    await expect(page.getByTestId('journal-trace-cut')).toContainText('sur 11');
  });

  test('a write whose answer was lost is told "Koncierge (résultat inconnu)", never outside', async ({ page }) => {
    const now = Date.now();
    await mockHistory(
      page,
      answer({
        complete_from: now - 14 * 86400000,
        items: [
          { kind: 'event', type: 'connector.state_changed', severity: 'info', at: now - 600_000, by: 'koncierge_unsure', actor: 'anne', action: 'connector.pause', result: { kind: 'gesture_lost' },
            details: { moved: [{ from: 'RUNNING', to: 'PAUSED' }] } },
        ],
        segments: [{ from: now - 15 * 86400000, to: now, kind: 'state', state: 'PAUSED', tasks: [{ id: 0, state: 'PAUSED' }] }],
      }),
    );
    await page.goto(JOURNAL('audit-sink'));
    await expect(lines(page).first().getByTestId('journal-author')).toHaveText('Koncierge (résultat inconnu)');
    await expect(lines(page).first().getByTestId('journal-result')).toContainText('sans réponse de Connect');
    await expect(lines(page).first()).not.toContainText('hors de Koncierge');
  });

  test('a connector deleted long before the period has its band, with who removed it and until when its history is readable', async ({ page }) => {
    const now = Date.now();
    const gone = now - 20 * 86400000;
    await mockHistory(
      page,
      answer({
        complete_from: now - 14 * 86400000,
        deleted: { at: gone, first_ms: gone - 9 * 86400000, type: 'sink', group: 'connect-legacy-orders-sink', by: 'outside', readable_until: gone + 180 * 86400000 },
        segments: [{ from: now - 15 * 86400000, to: now, kind: 'absent' }],
      }),
    );
    await page.goto(HISTORY('audit-sink'));
    await expect(page.getByTestId('history-deleted')).toContainText('n’existe plus');
    await expect(page.getByTestId('history-deleted')).toContainText('hors de Koncierge');
    await expect(page.getByTestId('history-deleted')).toContainText('reste lisible jusqu’au');
    await expect(page.getByTestId('history-deleted-group')).toContainText('connect-legacy-orders-sink');
  });

  test('"it was running" is said of an empty period only when it ran all through it', async ({ page }) => {
    const now = Date.now();
    const running = [{ from: now - 16 * 86400000, to: now + 3_600_000, kind: 'state', state: 'RUNNING', tasks: [{ id: 0, state: 'RUNNING' }] }];
    await mockHistory(page, answer({ complete_from: now - 14 * 86400000, segments: running }));
    await page.goto(JOURNAL('audit-sink'));
    await expect(page.getByTestId('journal-empty')).toContainText('le connecteur était en marche');
    await page.unroute('**/api/v1/clusters/histoire/connect/main/audit-sink/history*');
    await mockHistory(
      page,
      answer({
        complete_from: now - 14 * 86400000,
        segments: [
          { from: now - 16 * 86400000, to: now - 4 * 86400000, kind: 'state', state: 'RUNNING', tasks: [{ id: 0, state: 'RUNNING' }] },
          { from: now - 4 * 86400000, to: now + 3_600_000, kind: 'state', state: 'PAUSED', tasks: [{ id: 0, state: 'PAUSED' }] },
        ],
      }),
    );
    await page.reload();
    await expect(page.getByTestId('journal-empty')).toContainText('Rien d’enregistré');
    await expect(page.getByTestId('journal-empty')).not.toContainText('en marche');
  });
});
