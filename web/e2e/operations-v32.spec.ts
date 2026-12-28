import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { domain, todo } from './frame-helpers';
import { problems } from './physique-helpers';

// v32, lot F2b: what the operations page shows besides the operations declared (cluster `maintenance`, answers written by the test).
const HOUR = 3600_000;

const list = (extra: object) => ({ operations: [], jobs: [], outside: [], seen: [], ...extra });

const state = { brokers: 12, offline: 0, under_min_isr: 0, under_replicated: 0 };
async function fakeReport(page: import('@playwright/test').Page, around: Record<string, unknown> | undefined) {
  const t0 = Date.now();
  const op = { id: 92, cluster: 'maintenance', kind: 'system_patches', scope: { brokers: [1, 2] }, unit: 'machine', parallel: 1, start: t0 - 3 * HOUR, end: t0 + HOUR, started: t0 - 3 * HOUR, ended: t0 - HOUR, ended_by: 'person', closer: 'admin', author: 'admin', created: t0 - 4 * HOUR, state: 'ended', units: { checked: 1 }, reported: true };
  const report = { start: op.started, end: op.ended, duration: 2 * HOUR, ended_by: 'person', sequence: [], restarts: 1, forgotten: [], unseen: [], risks: [], expected: [], silenced: [], sent: [], before: state, after: state, leaders_before: {}, leaders_after: {}, not_preferred: 0, units: [] };
  await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: list({ operations: [op] }) }));
  await page.route('**/api/v1/clusters/maintenance/operations/92', (route) => route.fulfill({ json: { operation: op, state: 'ended', defs: [], units: [], report, ...(around ? { around } : {}) } }));
  await firstReport(page, '/c/maintenance/operations?block=history&op=92');
}

// The report of an ended operation is read in the column of History, unfolded by « Bilan complet ».
async function firstReport(page: import('@playwright/test').Page, url: string) {
  await page.goto(url);
  await page.getByTestId('operations-past-full').click();
}

test.describe('pendant la fenêtre', () => {
  test('what was grouped and what was not, with a bar per count and the author said', async ({ page }) => {
    await login(page);
    await fakeReport(page, {
      state: 'done',
      grouped: [{ key: 'restarted', count: 6, brokers: [1, 2, 3, 4, 5, 6] }, { key: 'leader_changed', count: 4812 }],
      rest: [{ key: 'group_rebalanced', count: 5, groups: 2, names: ['facturation-sync', 'notif-mailer'] }, { key: 'acl_added', count: 1, by: ['s.martin'], unknown: 0 }, { key: 'topic_config_changed', count: 1, outside: 1 }],
      rest_more: 3,
    });
    await expect(page.getByTestId('operation-around-grouped')).toContainText('4');
    await expect(page.getByTestId('operation-around-grouped').locator('li')).toHaveCount(2);
    await expect(page.getByTestId('operation-around-apart')).toContainText('facturation-sync');
    await expect(page.getByTestId('operation-around-apart')).toContainText('par s.martin');
    await expect(page.getByTestId('operation-around-apart')).toContainText('hors de Koncierge');
    await expect(page.getByTestId('operation-around-more')).toContainText('3');
    await expect(page.getByTestId('operation-around-apart').locator('li[data-key=acl_added] a')).toHaveAttribute('href', /events\?at=\d+&win=6h&kind=acl$/);
    await expect(page.getByTestId('operation-around-more').locator('a')).toHaveAttribute('href', /\/events\?at=\d+&win=6h$/);
    await expect(page.getByTestId('operation-around-group')).toHaveCount(2);
    await expect(page.getByTestId('operation-around-group').first()).toHaveAttribute('href', /\/g\/facturation-sync/);
    await expect(page.getByTestId('operation-around-grouped').locator('li[data-key=restarted] [data-testid=operation-around-broker]')).toHaveCount(6);
  });

  test('states: waiting, not worked out, nothing nearby, collection stopped, history unreadable', async ({ page }) => {
    await login(page);
    await fakeReport(page, { state: 'pending', due_at: Date.now() + 600_000 });
    await expect(page.getByTestId('operation-around-pending')).toContainText('En attente');
    await page.unroute('**/api/v1/clusters/maintenance/operations/92');
    await fakeReport(page, { state: 'not_computed' });
    await expect(page.getByTestId('operation-around-notcomputed')).toBeVisible();
    await fakeReport(page, { state: 'done' });
    await expect(page.getByTestId('operation-around-nothing')).toBeVisible();
    await fakeReport(page, { state: 'done', gaps: [{ type: 'collection_gap', from: Date.now() - 2 * HOUR, to: Date.now() - HOUR }, { type: 'capture_failed', from: Date.now() - 5 * HOUR, to: Date.now() - 4 * HOUR }] });
    await expect(page.getByTestId('operation-around-gap').first()).toContainText('la collecte était arrêtée');
    await expect(page.getByTestId('operation-around-gap').nth(1)).toContainText('la lecture du cluster a échoué');
    await expect(page.getByTestId('operation-around-missing')).toHaveCount(0);
    await expect(page.getByTestId('operation-around-nothing')).toHaveCount(0);
    await fakeReport(page, { state: 'done', missing: true });
    await expect(page.getByTestId('operation-around-missing')).toBeVisible();
    await expect(page.getByTestId('operation-around-nothing')).toHaveCount(0);
  });

  test('the names are said once, via Koncierge, with a way to the events on every line', async ({ page }) => {
    await login(page);
    await fakeReport(page, {
      state: 'done',
      grouped: [{ key: 'restarted', count: 2, brokers: [1, 2] }, { key: 'log_dirs', count: 1 }],
      rest: [{ key: 'acl_added', count: 3, by: ['s.martin', 's.martin', 's.martin'], actors: ['s.martin', 'etl'] }, { key: 'outside_topic_config_changed', count: 1 }],
    });
    const apart = page.getByTestId('operation-around-apart');
    await expect(apart.locator('li[data-key=acl_added]')).toContainText('par s.martin via Koncierge · par etl');
    await expect(apart.locator('li[data-key=acl_added]')).not.toContainText('s.martin, s.martin');
    await expect(page.getByRole('heading', { name: 'Pendant la fenêtre, à proximité' })).toBeVisible();
    await expect(page.getByTestId('operation-around-grouped')).toContainText('Regroupé dans l’opération');
    await expect(page.getByTestId('operation-around-grouped').locator('li[data-key=restarted] [data-testid=operation-around-events]')).toHaveAttribute('href', /kind=brokers$/);
    await expect(page.getByTestId('operation-around-grouped').locator('li[data-key=log_dirs] [data-testid=operation-around-events]')).toHaveCount(1);
    await expect(apart.locator('li[data-key=outside_topic_config_changed] [data-testid=operation-around-events]')).toHaveAttribute('href', /kind=topics$/);
  });

  test('a report without around says nothing of it', async ({ page }) => {
    await login(page);
    await fakeReport(page, undefined);
    await expect(page.getByTestId('operation-report')).toBeVisible();
    await expect(page.getByTestId('operation-around')).toHaveCount(0);
  });
});

test.describe('frise', () => {
  test('a restart that nobody declared is a bar of its own line, carrying its brokers', async ({ page }) => {
    await login(page);
    const t0 = Date.now();
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) =>
      route.fulfill({ json: list({ seen: [{ from: t0 - 3 * HOUR, to: t0 - 2 * HOUR, restarts: [{ broker: 4, down: t0 - 3 * HOUR, back: t0 - 2.5 * HOUR, state: 'checked' }, { broker: 5, down: t0 - 2.8 * HOUR, back: t0 - 2 * HOUR, state: 'checked' }] }] }) }),
    );
    await page.goto('/c/maintenance/operations?block=history&win=24h');
    // The bar of the line of restarts; the card of the moment opened on it carries the same id.
    const bar = page.getByTestId('operation-frieze').getByRole('button', { name: /^Redémarrage, 2 brokers/ });
    await expect(bar).toHaveCount(1);
    await expect(bar).toHaveAttribute('data-id', /^seen:/);
    await expect(page.getByTestId('operations-past-detail')).toContainText('4, 5');
    await bar.click();
    await expect(page).toHaveURL(/operations.*seen=/);
    await expect(page.getByTestId('operations-empty')).toHaveCount(0);
  });

  test('the limits of what is listed are said: jobs, restarts, journal', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: list({ jobs_more: true, seen_more: 12, seen_journal_missing: true }) }));
    await page.goto('/c/maintenance/operations?block=history&win=24h');
    // With no line at all, the limits are said in the sentence of the empty screen.
    const empty = page.getByTestId('operations-empty');
    await expect(empty).toContainText('Les travaux les plus anciens de la période ne sont pas montrés');
    await expect(empty).toContainText('12 redémarrages plus anciens ne sont pas montrés');
    await expect(empty).toContainText('Journal illisible : des redémarrages peuvent manquer');
  });
});

test.describe('états : historique illisible', () => {
  test('an unreadable history is said, and zero bar does not read as nothing', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: list({ outside_missing: true }) }));
    await page.goto('/c/maintenance/operations?block=history&win=24h');
    await expect(page.getByTestId('operations-empty')).toContainText('Historique illisible');
    await expect(page.getByTestId('operations-empty')).toContainText('Aucune intervention lue');
  });

  test('a history that is read says nothing of the kind', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: list({}) }));
    await page.goto('/c/maintenance/operations?block=history&win=24h');
    await expect(page.getByTestId('operations-empty')).toContainText('Aucune intervention en');
    await expect(page.getByTestId('operations-empty')).not.toContainText('illisible');
  });
});

test.describe('lecteur', () => {
  test('a reader is shown no name drawn from the journal of audit', async ({ page }) => {
    await login(page, 'alice');
    const t0 = Date.now();
    const op = { id: 93, cluster: 'demo', kind: 'system_patches', scope: { brokers: [1] }, unit: 'machine', parallel: 1, start: t0 - 3 * HOUR, end: t0 + HOUR, started: t0 - 3 * HOUR, ended: t0 - HOUR, ended_by: 'person', author: 'admin', created: t0 - 4 * HOUR, state: 'ended', units: { checked: 1 }, reported: true };
    const report = { start: op.started, end: op.ended, duration: 2 * HOUR, ended_by: 'person', sequence: [], restarts: 1, forgotten: [], unseen: [], risks: [], expected: [], silenced: [], sent: [], before: state, after: state, leaders_before: {}, leaders_after: {}, not_preferred: 0, units: [] };
    const around = { state: 'done', rest: [{ key: 'acl_added', count: 1, by: ['s.martin'], audit_ids: [41], unknown: 0 }] };
    await page.route('**/api/v1/clusters/demo/operations?*', (route) => route.fulfill({ json: list({ operations: [op] }) }));
    await page.route('**/api/v1/clusters/demo/operations/93', (route) => route.fulfill({ json: { operation: op, state: 'ended', defs: [], units: [], report, around } }));
    await firstReport(page, '/c/demo/operations?block=history&op=93');
    const apart = page.getByTestId('operation-around-apart');
    await expect(apart.locator('li[data-key=acl_added]')).toBeVisible();
    await expect(apart).not.toContainText('s.martin');
    await expect(apart).not.toContainText('41');
    await expect(page.getByTestId('operation-around')).not.toContainText(/audit|journal d.audit/i);
  });
});

test.describe('bilan d’une réassignation', () => {
  const t1 = Date.now() - 2 * HOUR;
  const job = (extra: object) => ({ id: 7, cluster: 'maintenance', kind: 'rebalance', target: '', actor: 'admin', state: 'done', rate: 50e6, brokers: [1, 2], created: t1 - 5 * HOUR, updated: t1, ended: t1, counts: { done: 12 }, bytes: { done: 1e9 }, ...extra });
  async function open(page: import('@playwright/test').Page, j: object, summary: object | undefined, around: object | undefined) {
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: list({ jobs: [j] }) }));
    await page.route('**/api/v1/clusters/maintenance/moves/7*', (route) => route.fulfill({ json: { job: j, items: [], ...(summary ? { summary } : {}) } }));
    await page.route('**/api/v1/clusters/maintenance/operations/around*', (route) => (around ? route.fulfill({ json: around }) : route.fulfill({ status: 500, json: { error: 'x' } })));
    await page.goto('/c/maintenance/operations?block=history&job=7&win=24h');
  }
  const summary = { duration_ms: 5 * HOUR, running_ms: 5 * HOUR };

  test('the report of the moves, the throttle removed, what was nearby, and the way to the reassignments', async ({ page }) => {
    await login(page);
    await open(page, job({}), summary, { state: 'done', rest: [{ key: 'group_rebalanced', count: 2, groups: 1, names: ['ledger-writer'] }] });
    await expect(page.getByTestId('move-summary')).toBeVisible();
    await expect(page.getByTestId('operation-job-throttle')).toHaveAttribute('data-left', 'false');
    await expect(page.getByTestId('operation-around-apart')).toContainText('ledger-writer');
    await expect(page.getByTestId('operation-job-moves')).toHaveAttribute('href', /\/moves\?.*job=7/);
    await expect(page.getByTestId('move-next')).toHaveCount(0);
  });

  test('the window of a job is grouped « in this reassignment »', async ({ page }) => {
    await login(page);
    await open(page, job({}), summary, { state: 'done', grouped: [{ key: 'leader_changed', count: 3 }] });
    await expect(page.getByTestId('operation-around-grouped')).toContainText('Regroupé dans cette réassignation');
  });

  test('a job that cannot be read is said, a job that runs is read again until it is over', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: list({ jobs: [] }) }));
    await page.route('**/api/v1/clusters/maintenance/moves/7*', (route) => route.fulfill({ status: 404, json: { error: 'no such job' } }));
    await page.goto('/c/maintenance/operations?block=history&job=7&win=24h');
    await expect(page.getByTestId('operation-job-failed')).toContainText('7');
    await page.unroute('**/api/v1/clusters/maintenance/moves/7*');
    let reads = 0;
    await page.route('**/api/v1/clusters/maintenance/moves/7*', (route) => {
      reads++;
      const j = reads < 2 ? job({ state: 'running', ended: undefined }) : job({});
      return route.fulfill({ json: { job: j, items: [], ...(reads < 2 ? {} : { summary }) } });
    });
    await page.route('**/api/v1/clusters/maintenance/operations/around*', (route) => route.fulfill({ json: { state: 'done' } }));
    await page.reload();
    await expect(page.getByTestId('operation-job-running')).toBeVisible();
    await expect(page.getByTestId('move-summary')).toBeVisible({ timeout: 15_000 });
  });

  test('a job that set no throttle does not say it took one off', async ({ page }) => {
    await login(page);
    await open(page, job({ rate: 0 }), summary, { state: 'done' });
    await expect(page.getByTestId('move-summary')).toBeVisible();
    await expect(page.getByTestId('operation-job-throttle')).toHaveCount(0);
  });

  test('a throttle left on the topics is said, a job without report is said, an around unread is said', async ({ page }) => {
    await login(page);
    await open(page, job({ reason: 'throttle_left: topic a' }), summary, undefined);
    await expect(page.getByTestId('operation-job-throttle')).toHaveAttribute('data-left', 'true');
    await expect(page.getByTestId('operation-job-throttle')).toContainText('topic a');
    await expect(page.getByTestId('operation-job-around-unread')).toBeVisible();
    await page.unroute('**/api/v1/clusters/maintenance/moves/7*');
    await page.route('**/api/v1/clusters/maintenance/moves/7*', (route) => route.fulfill({ json: { job: job({ state: 'cancelled' }), items: [] } }));
    await page.reload();
    await expect(page.getByTestId('operation-job-nosummary')).toContainText('annulé');
    await expect(page.getByTestId('move-summary')).toHaveCount(0);
  });

  test('the bar of a job keeps its link to the reassignments, a button opens its report here', async ({ page }) => {
    await login(page);
    await open(page, job({}), summary, { state: 'done' });
    await page.goto('/c/maintenance/operations?block=history&win=24h');
    const bar = page.locator('[data-testid=lane-mark][data-id="job:7"]');
    await expect(bar).toBeVisible();
    await expect(page.getByTestId('operation-job-report')).toHaveCount(0);
    await bar.click();
    const detail = page.getByTestId('operations-past-detail');
    await expect(detail).toHaveAttribute('data-id', 'job:7');
    await expect(detail.getByTestId('object-detail').getByRole('link', { name: 'Réassignations' })).toHaveAttribute('href', /\/moves\?.*job=7/);
    await expect(page.getByTestId('operation-job-report')).toBeVisible();
  });
});

test.describe('redémarrage vu', () => {
  const t0 = Date.now() - 3 * HOUR;
  const pt = (name: string, verdict: string, extra: object = {}) => ({ name, verdict, ...extra });
  const checks = { at: t0 + 40 * 60_000, verdict: 'worse', points: [pt('isr', 'same', { before: 3903, now: 3903 }), pt('leaders', 'worse', { before: 1302, now: 0 }), pt('config', 'same')] };
  const group = (r: object) => ({ from: t0, to: t0 + 10 * 60_000, restarts: [{ broker: 207, down: t0, back: t0 + 2 * 60_000, synced: t0 + 7 * 60_000, deduced: true, ...r }] });
  async function open(page: import('@playwright/test').Page, cluster: string, g: object, around: object | null = { state: 'done', grouped: [{ key: 'restarted', count: 1, brokers: [207] }] }) {
    await page.route(`**/api/v1/clusters/${cluster}/operations?*`, (route) => route.fulfill({ json: list({ seen: [g] }) }));
    await page.route(`**/api/v1/clusters/${cluster}/operations/around*`, (route) => (around ? route.fulfill({ json: around }) : route.fulfill({ status: 500, json: { error: 'x' } })));
    await page.goto(`/c/${cluster}/operations?block=history&seen=${(g as { from: number }).from}&win=24h`);
  }

  test('a restart nobody declared: undeclared, how it left, the check, the election and what was nearby', async ({ page }) => {
    await login(page);
    await open(page, 'maintenance', group({ state: 'worse', checks, how: 'abrupt', how_by: 'ops.martin' }));
    const r = page.getByTestId('operation-seen-restart');
    await expect(r).toHaveAttribute('data-broker', '207');
    await expect(page.getByTestId('operation-seen-deduced')).toBeVisible();
    await expect(page.getByTestId('operation-seen-times')).toContainText('pas d’opération déclarée');
    await expect(page.getByTestId('operation-seen-how')).toContainText('ops.martin');
    await expect(page.locator('[data-testid=operation-check] li[data-point=leaders]')).toHaveAttribute('data-verdict', 'worse');
    await expect(page.getByTestId('operation-seen-elect')).toBeEnabled();
    await expect(page.getByTestId('operation-around-grouped')).toBeVisible();
    await page.getByTestId('operation-seen-elect').click();
    await expect(page.getByTestId('operation-launch-elect')).toHaveAttribute('aria-pressed', 'true');
  });

  test('the leaders of a restart seen are awaited 15 minutes; a check that has not come yet is said', async ({ page }) => {
    await login(page);
    const late = { ...checks, points: [pt('leaders', 'worse', { before: 1302, now: 0, detail: 'not_back' })] };
    await open(page, 'maintenance', group({ state: 'worse', checks: late }));
    await expect(page.locator('[data-testid=operation-check] li[data-point=leaders]')).toContainText('15 min après l’ISR complet');
    await expect(page.getByTestId('operation-check')).not.toContainText('rééquilibrage automatique');
    await page.unroute('**/api/v1/clusters/maintenance/operations?*');
    await open(page, 'maintenance', group({ state: 'catching_up' }));
    await expect(page.getByTestId('operation-seen-waiting')).toBeVisible();
    await expect(page.getByTestId('operation-check')).toHaveCount(0);
  });

  test('without state before, without check, not concluded: said, no verdict, no election', async ({ page }) => {
    await login(page);
    for (const [state, text] of [['no_before', 'Pas d’état d’avant'], ['journal', 'journal seulement'], ['unsettled', 'pas conclu']] as const) {
      await page.unroute('**/api/v1/clusters/maintenance/operations?*').catch(() => {});
      await open(page, 'maintenance', group({ state }), null);
      await expect(page.getByTestId('operation-seen-lacking')).toHaveAttribute('data-why', state);
      await expect(page.getByTestId('operation-seen-lacking')).toContainText(new RegExp(text, 'i'));
      await expect(page.getByTestId('operation-check')).toHaveCount(0);
      await expect(page.getByTestId('operation-seen-elect')).toHaveCount(0);
      await expect(page.getByTestId('operation-seen-around-unread')).toBeVisible();
    }
  });

  test('a reader sees the card without the way to act on it', async ({ page }) => {
    await login(page, 'alice');
    await open(page, 'demo', group({ state: 'worse', checks }));
    await expect(page.getByTestId('operation-seen-restart')).toBeVisible();
    await expect(page.getByTestId('operation-seen-elect')).toBeDisabled();
  });

  test('a group still open is not asked for what happened nearby: it is said to wait', async ({ page }) => {
    await login(page);
    let asked = 0;
    await page.route('**/api/v1/clusters/maintenance/operations/around*', (route) => (asked++, route.fulfill({ status: 409, json: { error: 'x' } })));
    const g = { from: t0, restarts: [{ broker: 207, down: t0, state: 'down' }] };
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: list({ seen: [g] }) }));
    await page.goto(`/c/maintenance/operations?block=history&seen=${t0}&win=24h`);
    await expect(page.getByTestId('operation-seen-around-open')).toBeVisible();
    await expect(page.getByTestId('operation-seen-around-unread')).toHaveCount(0);
    expect(asked).toBe(0);
  });

  test('a cluster closed to actions, with an operator: the election is greyed with its reason', async ({ page }) => {
    await login(page);
    await open(page, 'demo', group({ state: 'worse', checks }));
    await expect(page.getByTestId('operation-seen-elect')).toBeDisabled();
    await expect(page.getByTestId('operation-seen-restart').getByText(/fermé aux actions/)).toBeVisible();
  });

  // The real scenario of the simulator (preset rolling of `maintenance`: a machine every 150 s from the 30th second): the first
  // restart seen is read as the server serves it, whether the group is still open or not.
  test('the real scenario: a restart seen of the preset rolling opens on its card', async ({ page }) => {
    test.setTimeout(6 * 60_000);
    await login(page);
    let from = 0;
    await expect
      .poll(
        async () => {
          const r = await page.request.get(`/api/v1/clusters/maintenance/operations?from=${Date.now() - 2 * HOUR}&to=${Date.now() + HOUR}&outside=0`);
          const l = (await r.json()) as { seen?: { from: number }[] | null };
          from = l.seen?.[0]?.from ?? 0;
          return from;
        },
        { timeout: 5 * 60_000, intervals: [5_000] },
      )
      .toBeGreaterThan(0);
    await page.goto(`/c/maintenance/operations?block=history&seen=${from}&win=24h`);
    await expect(page.getByTestId('operation-seen-restart').first()).toBeVisible();
    await expect(page.getByTestId('operation-seen-times').first()).toContainText('pas d’opération déclarée');
    await expect(page.getByTestId('operation-seen-around-unread')).toHaveCount(0);
  });
});

test.describe('en tête et accueil : l’opération déclarée', () => {
  const declared = { kind: 'declared', operation: 91, op: 'system_patches', done: 4, of: 6, advice: 'wait_isr', advice_unit: 'kafka-c1', expected: 1 };
  const current = (page: import('@playwright/test').Page, c: object | null) => page.route('**/api/v1/clusters/maintenance/operations/current', (route) => route.fulfill({ json: { current: c } }));

  test('the line at the top: on the pages of the cluster, not on its own tab, not on a past date, not without an operation', async ({ page }) => {
    await login(page);
    await current(page, declared);
    for (const path of ['', 'alerts', 'events', 'b/1', 't/orders']) {
      await page.goto(`/c/maintenance/${path}`);
      // The sentence is an advice of « Que faire ? », folded where the column on the right carries a detail (rule 20: the list of the
      // problems of the home, v34 P1): one click opens it.
      await todo(page);
      // The name of the operation stands in the pill, or before the sentence on a screen that has its own state.
      await expect(page.getByTestId('screen')).toContainText('Correctifs du système en cours');
      await expect(page.getByTestId('operation-strip-line')).toContainText('4 unités faites sur 6 · attendez : kafka-c1 n’est pas revenue dans l’ISR · 1 problème attendu par l’opération');
      await expect(page.getByTestId('operation-strip-link')).toHaveAttribute('href', /\/c\/maintenance\/operations/);
    }
    await page.goto('/c/maintenance/operations');
    await expect(page.getByTestId('operation-strip')).toHaveCount(0);
    await page.goto(`/c/maintenance/events?at=${Date.now() - HOUR}`);
    await domain(page, 'exploitation');
    await expect(page.getByTestId('tab-operations')).toBeVisible();
    await expect(page.getByTestId('operation-strip')).toHaveCount(0);
    await page.unroute('**/api/v1/clusters/maintenance/operations/current');
    await current(page, null);
    await page.goto('/c/maintenance/events');
    await domain(page, 'exploitation');
    await expect(page.getByTestId('tab-operations')).toBeVisible();
    await expect(page.getByTestId('operation-strip')).toHaveCount(0);
  });

  test('the line says each advice in its own words, and « commencer » while no unit is done', async ({ page }) => {
    await login(page);
    await current(page, { ...declared, advice: 'wait_leaders' });
    await page.goto('/c/maintenance/events');
    await expect(page.getByTestId('operation-strip-line')).toContainText('attendez : les leaders de kafka-c1 reviennent');
    await page.unroute('**/api/v1/clusters/maintenance/operations/current');
    await current(page, { ...declared, advice: 'go', done: 0 });
    await page.goto('/c/maintenance/events');
    await expect(page.getByTestId('operation-strip-line')).toContainText('Commencer : kafka-c1');
  });

  test('the home and the panel say it first, without any « sinon throttle »', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/fleet/blocks*', async (route) => {
      const r = await route.fetch();
      const j = await r.json();
      for (const b of j.blocks ?? []) if (b.id === 'maintenance') b.operations = [declared, { kind: 'throttle', rate: 1_000_000, brokers: [1, 2] }, ...(b.operations ?? [])];
      await route.fulfill({ response: r, json: j });
    });
    await page.goto('/?cluster=maintenance');
    const b = page.getByTestId('fleet-detail-maintenance');
    // The first one said: another spec may have an operation of its own open on this cluster.
    await expect(b.getByTestId('fleet-op-declared-maintenance').first()).toContainText('Correctifs du système : 4 unités faites sur 6');
    await expect(b.getByTestId('fleet-op-throttle-maintenance')).toHaveCount(1);
    await expect(b.getByTestId('fleet-op-declared-link-maintenance').first()).toHaveAttribute('href', /\/c\/maintenance\/operations/);
    await page.route('**/api/v1/clusters/maintenance/issues*', async (route) => {
      const r = await route.fetch();
      const j = await r.json();
      j.operations = [declared];
      await route.fulfill({ response: r, json: j });
    });
    await page.goto('/c/maintenance');
    await problems(page);
    await expect(page.getByTestId('issue-op-declared')).toContainText('Correctifs du système : 4 unités faites sur 6');
    await expect(page.getByTestId('issue-op-throttle')).toHaveCount(0);
  });
});

// The time view of the physical map draws each moment of work once per column: the links are counted once each, in their order.
async function secondMoments(page: import('@playwright/test').Page) {
  const all = await page.getByTestId('board-time').getByTestId('board-time-moment').evaluateAll((els) => els.map((e) => `${e.getAttribute('href')}\n${e.getAttribute('aria-label')}`));
  return [...new Set(all)].map((m) => ({ href: m.split('\n')[0], label: m.split('\n')[1] }));
}

test.describe('bandes des opérations', () => {
  const t0 = () => Date.now();
  const ops = (n: number) => {
    const now = t0();
    return {
      operations: [{ id: 92, cluster: 'maintenance', kind: 'system_patches', scope: { brokers: [1, 2] }, unit: 'machine', parallel: 1, start: now - 5 * HOUR, end: now - HOUR, started: now - 5 * HOUR, ended: now - HOUR, state: 'ended', author: 'admin', created: now - 6 * HOUR, units: {} }],
      jobs: Array.from({ length: n }, (_, i) => ({ id: 300 + i, created: now - (10 - (i % 8)) * 60_000 * 20 - i * 1000, ended: now - (9 - (i % 8)) * 60_000 * 20 + (i % 3) * 60_000 })),
      outside: [],
      seen: [{ from: now - 3 * HOUR, to: now - 2 * HOUR, restarts: [{ broker: 3 }] }],
    };
  };
  const route = (page: import('@playwright/test').Page, body: object | number) =>
    page.route('**/api/v1/clusters/maintenance/operations?*', (r) => {
      const u = new URL(r.request().url());
      expect(u.searchParams.get('outside')).toBe('0');
      return typeof body === 'number' ? r.fulfill({ status: body, json: { error: { code: 'failed', message: 'down' } } }) : r.fulfill({ json: body });
    });

  test('bands: the grid of Évolution carries one pill per operation, restart seen and job, each leading to its screen', async ({ page }) => {
    await login(page);
    await route(page, ops(1));
    await page.goto('/c/maintenance?map=evolution&measure=replicas');
    await expect.poll(async () => (await secondMoments(page)).length).toBe(3);
    const moments = await secondMoments(page);
    expect(moments[0].href).toMatch(/operations\?op=92(&at=\d+)?&win=\w+$/);
    expect(moments[1].href).toMatch(/moves\?job=300$/);
    expect(moments[2].href).toMatch(/operations\?seen=\d+(&at=\d+)?&win=\w+$/);
    expect(moments[0].label).toMatch(/Correctifs du système, terminée/i);
    await expect(page.getByTestId('work-bands-note')).toHaveCount(0);
  });

  test('bands, curves: the broker page marks the work on its curves and on its grid', async ({ page }) => {
    await login(page);
    await route(page, ops(0));
    await page.goto('/c/maintenance/b/1?tab=health&view=curves&win=7d');
    await expect(page.getByTestId('broker-curves-grid').getByTestId('band-pill').first()).toBeVisible();
    expect(await page.getByTestId('broker-curves-grid').getByTestId('band-pill').count()).toBeGreaterThanOrEqual(2);
  });

  test('broker page: the curves read their own window, the grid its 72 hours, each with its own note', async ({ page }) => {
    await login(page);
    const spans: number[] = [];
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => {
      const q = new URL(route.request().url()).searchParams;
      spans.push(Math.round((Number(q.get('to')) - Number(q.get('from'))) / 3600_000));
      return route.fulfill({ json: { operations: [], jobs: [], seen: [] } });
    });
    await page.goto('/c/maintenance/b/1?tab=health&view=curves&win=1h');
    await expect(page.getByTestId('broker-curves-grid')).toBeVisible();
    await expect.poll(() => [...new Set(spans)].sort((a, b) => a - b)).toEqual([1, 72]);
  });

  test('more than 12: the ones left out are counted, and the 50 jobs limit is said', async ({ page }) => {
    await login(page);
    await route(page, { ...ops(20), jobs_more: true });
    await page.goto('/c/maintenance?map=evolution&measure=replicas');
    await expect.poll(async () => (await secondMoments(page)).length).toBe(12);
    await expect(page.locator('[data-testid=work-bands-note][data-kind=omitted]')).toContainText('10 de plus');
    await expect(page.locator('[data-testid=work-bands-note][data-kind=jobs]')).toContainText('50 derniers travaux');
  });

  test('failure: the grid and the curves stay, without bands, and a line says it', async ({ page }) => {
    await login(page);
    await route(page, 500);
    await page.goto('/c/maintenance?map=evolution&measure=replicas');
    await expect(page.getByTestId('board-time')).toBeVisible();
    await expect(page.locator('[data-testid=work-bands-note][data-kind=failed]')).toContainText('bandes');
    await expect(page.getByTestId('board-time-moment')).toHaveCount(0);
  });
});

test.describe('correctifs de relecture (web)', () => {
  test('two gaps that start together are both said', async ({ page }) => {
    await login(page);
    const from = Date.now() - 2 * HOUR;
    await fakeReport(page, { state: 'done', gaps: [{ type: 'collection_gap', from, to: from + HOUR / 2 }, { type: 'capture_failed', from, to: from + HOUR / 4 }] });
    await expect(page.getByTestId('operation-around-gap')).toHaveCount(2);
  });

  test('a reassignment of Koncierge alone in the window is a line, not « nothing nearby »', async ({ page }) => {
    await login(page);
    await fakeReport(page, { state: 'done', jobs: [17] });
    await expect(page.getByTestId('operation-around-nothing')).toHaveCount(0);
    await expect(page.getByTestId('operation-around-apart').locator('li[data-job="17"]')).toContainText('17');
    await expect(page.getByTestId('operation-around-job')).toHaveAttribute('href', /\/moves\?job=17/);
  });

  test('the bands open the page on a window that holds their object, and what is not found is said as such', async ({ page }) => {
    await login(page);
    const t0 = Date.now();
    const seen = { from: t0 - 30 * HOUR, to: t0 - 29 * HOUR, restarts: [{ broker: 4, down: t0 - 30 * HOUR, back: t0 - 29.5 * HOUR, state: 'checked' }] };
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: list({ seen: [seen] }) }));
    await page.goto('/c/maintenance/operations?win=15d');
    await page.goto('/c/maintenance/operations?op=999&win=24h');
    await todo(page);
    await expect(page.getByTestId('operation-unknown')).toContainText('introuvable sur cette période');
    await page.goto(`/c/maintenance/operations?block=history&seen=${t0 - 31 * HOUR}&win=24h`);
    await todo(page);
    await expect(page.getByTestId('operation-seen-unknown')).toBeVisible();
    await page.goto(`/c/maintenance/operations?block=history&seen=${seen.restarts[0].down}&win=15d`);
    await expect(page.getByTestId('operations-past-detail')).toHaveAttribute('data-id', `seen:${seen.from}`);
    await expect(page.getByTestId('operation-seen-unknown')).toHaveCount(0);
  });
});
