import { readFileSync } from 'node:fs';
import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { todo } from './frame-helpers';
import { redirected } from '../src/lib/redirects';
import { ecrans } from '../src/lib/tree';

// v34, lot E2: the page of the operations (cluster `maintenance`, answers written by the test).
const HOUR = 3600_000;
const list = (extra: object) => ({ operations: [], jobs: [], outside: [], seen: [], ...extra });

test.describe('the addresses of the operations', () => {
  const at = '/c/demo/operations';

  test('the line of the operations names its two panes', () => {
    expect(ecrans.find((e) => e.id === 'operations')?.volets).toEqual(['follow', 'history']);
  });

  test('block=follow is the address without block, the other conditions kept', () => {
    expect(redirected(at, 'block=follow')).toBe(at);
    expect(redirected(at, 'block=follow&win=24h&op=3')).toBe(`${at}?win=24h&op=3`);
  });

  test('a job or a restart seen without block lead to the history', () => {
    expect(redirected(at, 'job=7')).toBe(`${at}?job=7&block=history`);
    expect(redirected(at, 'seen=1700000000000&win=24h')).toBe(`${at}?seen=1700000000000&win=24h&block=history`);
    expect(redirected(at, 'block=versions&win=24h')).toBe('/c/demo/versions?win=24h');
  });

  test('an address with its block, or without job nor seen, stays; one step only', () => {
    for (const q of ['', 'block=history', 'block=history&job=7', 'declare=1', 'op=3']) expect(redirected(at, q), q).toBeNull();
    for (const q of ['block=follow', 'block=declared', 'job=7', 'seen=5']) {
      const to = new URL(redirected(at, q) as string, 'http://x');
      expect(redirected(to.pathname, to.search), q).toBeNull();
    }
  });

  test('an address with a job and no block arrives in the history with its report', async ({ page }) => {
    await login(page);
    const t1 = Date.now() - 2 * HOUR;
    const job = { id: 7, cluster: 'maintenance', kind: 'rebalance', target: '', actor: 'admin', state: 'done', rate: 50e6, brokers: [1, 2], created: t1 - 5 * HOUR, updated: t1, ended: t1, counts: { done: 12 }, bytes: { done: 1e9 } };
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: list({ jobs: [job] }) }));
    await page.route('**/api/v1/clusters/maintenance/moves/7*', (route) => route.fulfill({ json: { job, items: [], summary: { duration_ms: 5 * HOUR, running_ms: 5 * HOUR } } }));
    await page.route('**/api/v1/clusters/maintenance/operations/around*', (route) => route.fulfill({ json: { state: 'done' } }));
    await page.goto('/c/maintenance/operations?job=7&win=24h');
    await expect(page).toHaveURL(/block=history/);
    await expect(page.getByTestId('operations-block-history')).toHaveAttribute('aria-current', /.+/);
    await expect(page.getByTestId('move-summary')).toBeVisible();
  });
});

test.describe('the declared operations, as cards', () => {
  const t0 = Date.now();
  const base = { cluster: 'maintenance', scope: { brokers: [1, 2] }, parallel: 1, author: 'admin', created: t0 - 5 * HOUR };
  const active = { ...base, id: 31, kind: 'rolling_restart', unit: 'broker', start: t0 - HOUR, end: t0 + 3 * HOUR, started: t0 - HOUR, state: 'active', units: { checked: 1, pending: 3 } };
  const programmed = { ...base, id: 32, kind: 'system_patches', scope: { machine: 'kafka-b' }, unit: 'machine', start: t0 + 20 * HOUR, end: t0 + 24 * HOUR, author: 's.martin', state: 'programmed', units: { pending: 2 } };
  const ended = { ...base, id: 33, kind: 'version_upgrade', unit: 'broker', start: t0 - 9 * HOUR, end: t0 - 6 * HOUR, started: t0 - 9 * HOUR, ended: t0 - 7 * HOUR, ended_by: 'person', closer: 'admin', state: 'ended', units: { checked: 2 }, reported: true };

  // What In progress reads is its own answer: the one in front with its units, and those to come.
  async function firstLive(page: import('@playwright/test').Page, extra: object) {
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: list({ operations: [active, programmed, ended] }) }));
    await page.route(/\/api\/v1\/clusters\/maintenance\/operations\/\d+$/, (route) => {
      const operation = [active, programmed].find((o) => route.request().url().endsWith(`/${o.id}`)) ?? active;
      return route.fulfill({ json: { operation, state: operation.state, defs: [], units: [] } });
    });
    await page.route('**/api/v1/clusters/maintenance/operations/live*', (route) => route.fulfill({ json: { at: Date.now(), every_ms: 30_000, ended: 1, ...extra } }));
  }

  test('one line per unit of the operation in progress and per operation programmed, with its kind, scope, state, units on units and author; an ended one has none', async ({ page }) => {
    await login(page);
    const defs = [1, 2, 3, 4].map((b) => ({ id: `kafka-a${b}`, kind: 'broker', brokers: [b], rack: 'dc-a' }));
    const units = defs.map((d, i) => ({ operation: 31, unit: d.id, state: i ? 'pending' : 'checked' }));
    await firstLive(page, { operation: { operation: active, state: 'active', defs, units }, next: [programmed] });
    await page.goto('/c/maintenance/operations?block=declared&as=table');
    await expect(page).not.toHaveURL(/block=/);
    await expect(page.getByTestId('operations-live-done')).toContainText('1 sur 4');
    await expect(page.locator('[data-testid=operations-row][data-line^="unit:"]')).toHaveCount(4);
    const current = page.getByTestId('operation-current');
    await expect(current).toHaveAttribute('data-operation', '31');
    await expect(current).toHaveAttribute('data-state', 'active');
    await expect(current.getByTestId('operation-state')).toHaveText('En cours');
    await expect(current).toContainText('admin');
    const p = page.locator('[data-testid=operations-row][data-line="op:32"]');
    await expect(p).toContainText('Correctifs');
    await expect(p).toContainText('kafka-b');
    await expect(p).toContainText('s.martin');
    await expect(page.locator('[data-testid=operations-row][data-line="op:33"]')).toHaveCount(0);
    await p.click();
    await expect(page).toHaveURL(/op=32/);
    await expect(current).toHaveAttribute('data-operation', '32');
    await expect(current.getByTestId('operation-state')).toHaveText('Programmée');
    await expect(current).toContainText('s.martin');
  });

  test('without operation, the card area says so', async ({ page }) => {
    await login(page);
    await firstLive(page, {});
    await page.goto('/c/maintenance/operations?block=declared');
    await expect(page.getByTestId('operations-live-empty')).toContainText('Aucune opération en cours ni prévue');
    await expect(page.getByTestId('operations-live-recent')).toBeVisible();
  });
});

// v34 E2.21-E2.22: the gestures that write stay in place, closed, with their reason, on a cluster closed to actions (`banc`, operated by `admin`) and for a reader.
test.describe('the gestures of the operations, closed', () => {
  const away = { demotions: [{ job: 9001, state: 'done', away: [3], open: 3, ready: 3, not_ready: 0, held: 3, failed: 0, created: Date.now() - HOUR }], held: 3, away_leaders: 3, left: 0, leaders: { '3': 2 }, at: Date.now() };

  test('a cluster closed to actions: the election and « give back » are closed with their reason, and open nothing', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/clusters/banc/leadership-away*', (route) => route.fulfill({ json: away }));
    // « Give back » is in the detail of the line of the leaders moved away, among the works.
    await page.route('**/api/v1/clusters/banc/operations/live*', (route) => route.fulfill({ json: { at: Date.now(), every_ms: 30_000, ended: 0, work: [{ kind: 'placement.leaders', job: 9001, ready: 3, not_ready: 0, from: Date.now() - HOUR }] } }));
    await page.goto('/c/banc/operations?lu=job:9001');
    const elect = page.getByTestId('operation-launch-elect');
    await expect(elect).toHaveAttribute('aria-disabled', 'true');
    await elect.hover();
    await expect(page.locator('#tip-bubble')).toContainText('fermé aux actions');
    await elect.click({ force: true });
    await expect(elect).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    const back = page.getByTestId('leadership-away-back');
    await expect(back).toHaveAttribute('aria-disabled', 'true');
    await expect(page.getByTestId('leadership-away-back-closed')).toContainText('fermé aux actions');
    await back.click({ force: true });
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    // The rebalance is a link to the reassignments, which say their own closing.
    await expect(page.getByTestId('operation-launch-moves')).toHaveAttribute('href', /\/c\/banc\/moves/);
  });

  test('a reader: the declaration and the election are closed in place, not removed', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto('/c/maintenance/operations');
    for (const id of ['operation-declare', 'operation-launch-elect']) await expect(page.getByTestId(id)).toHaveAttribute('aria-disabled', 'true');
    await page.getByTestId('operation-launch-elect').click({ force: true });
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  });
});

// v34 E2.26-E2.27: the history (frieze or table, origin filter) and the report opened in the column on the right.
test.describe('the history and its report', () => {
  const t1 = Date.now() - 2 * HOUR;
  const job = { id: 7, cluster: 'maintenance', kind: 'rebalance', target: '', actor: 'admin', state: 'done', rate: 50e6, brokers: [1, 2], created: t1 - 5 * HOUR, updated: t1, ended: t1, counts: { done: 12 }, bytes: { done: 1e9 } };
  const seen = { from: t1 - 3 * HOUR, to: t1 - 2 * HOUR, restarts: [{ broker: 4, down: t1 - 3 * HOUR, back: t1 - 2.5 * HOUR, state: 'checked' }] };

  async function serve(page: import('@playwright/test').Page) {
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: list({ jobs: [job], seen: [seen], outside: [{ from: t1 - 8 * HOUR, to: t1 - 7 * HOUR, count: 4 }] }) }));
    await page.route('**/api/v1/clusters/maintenance/moves/7*', (route) => route.fulfill({ json: { job, items: [], summary: { duration_ms: 5 * HOUR, running_ms: 5 * HOUR } } }));
    await page.route('**/api/v1/clusters/maintenance/operations/around*', (route) => route.fulfill({ json: { state: 'done' } }));
  }

  test('the table is the last view, one line per history item, and the origin filter narrows it', async ({ page }) => {
    await login(page);
    await serve(page);
    await page.goto('/c/maintenance/operations?block=history&win=24h');
    await expect(page.getByTestId('lanes')).toBeVisible();
    await expect(page.getByTestId('operations-view-frieze')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.locator('button[data-testid^=operations-view-]').last()).toHaveAttribute('data-testid', 'operations-view-table');
    await page.getByTestId('operations-view-table').click();
    await expect(page).toHaveURL(/as=table/);
    await expect(page.getByTestId('operations-table')).toBeVisible();
    await expect(page.getByTestId('lanes')).toHaveCount(0);
    await expect(page.getByTestId('operations-row')).toHaveCount(3);
    await page.getByTestId('operations-view-frieze').click();
    await expect(page).not.toHaveURL(/as=/);
    await page.getByTestId('operations-view-table').click();
    await page.getByTestId('operations-origin-job').click();
    await expect(page.getByTestId('operations-row')).toHaveCount(1);
    await expect(page.getByTestId('operations-row')).toHaveAttribute('data-origin', 'job');
  });

  test('a line of the table opens the report of the job on the right, and it closes', async ({ page }) => {
    // A reader has a sentence in « Que faire ? » (the reading role): the section exists, so rule 20 can be read in it.
    await login(page, 'lecteur');
    await serve(page);
    await page.goto('/c/maintenance/operations?block=history&as=table&win=24h');
    await page.locator('[data-testid=operations-row][data-origin=job] [data-testid=operations-row-open]').click();
    await expect(page).toHaveURL(/job=7/);
    await expect(page.getByTestId('side-detail').getByTestId('operation-job-report')).toBeVisible();
    // « Que faire ? » stays at the head of the column, above the report and apart from it.
    await expect(page.getByTestId('side-todo').getByTestId('operation-job-report')).toHaveCount(0);
    await expect(page.getByTestId('side-todo').getByTestId('operation-reader')).toBeVisible();
    await page.getByTestId('operation-bilan-close').click();
    await expect(page).not.toHaveURL(/job=/);
    await expect(page.getByTestId('side-todo').getByTestId('operation-reader')).toBeVisible();
    await expect(page.getByTestId('operation-job-report')).toHaveCount(0);
  });

  test('the address with the job opens the report on the right, the frieze beside it', async ({ page }) => {
    await login(page);
    await serve(page);
    await page.goto('/c/maintenance/operations?block=history&job=7&win=24h');
    await expect(page.getByTestId('lanes')).toBeVisible();
    await expect(page.getByTestId('side-detail').getByTestId('operation-job-report')).toBeVisible();
  });

  test('a restart seen opens on the right from its address and from the frieze, and it closes', async ({ page }) => {
    await login(page);
    await serve(page);
    await page.goto(`/c/maintenance/operations?block=history&seen=${seen.from}&win=24h`);
    await expect(page.getByTestId('side-detail').getByTestId('operations-past-detail')).toHaveAttribute('data-id', `seen:${seen.from}`);
    await expect(page.getByTestId('lanes')).toBeVisible();
    await expect(page.getByTestId('side-detail').getByTestId('operation-seen-report')).toBeVisible();
    await page.getByTestId('operation-bilan-close').click();
    await expect(page).not.toHaveURL(/seen=/);
    await expect(page.getByTestId('operation-seen-report')).toHaveCount(0);
    // Its bar in the lane of the operations (the thin lane of the brokers names it too).
    await page.locator(`[data-testid=lane-mark][data-id="seen:${seen.from}"][aria-label^="Redémarrage"]`).click();
    await expect(page).toHaveURL(/seen=/);
    await expect(page.getByTestId('side-detail').getByTestId('operation-seen-restart')).toHaveAttribute('data-broker', '4');
    // A tap in the empty of the drawing lets the choice go.
    await page.getByTestId('operation-frieze').getByTestId('lane-row').first().locator('text').first().click();
    await expect(page).not.toHaveURL(/seen=/);
  });
});

// v34 E2.30: the state and « Que faire ? » of the operations (the sentences of v33 moved there), a reader, a past date, the criteria of the screen.
test.describe('state and « Que faire ? »', () => {
  test('a reader: the gestures are closed with their reason, and the advice says the reading role', async ({ page }) => {
    await login(page, 'lecteur');
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: list({}) }));
    await page.goto('/c/maintenance/operations');
    const box = await todo(page);
    await expect(box.getByTestId('operation-reader')).toContainText('Lecture seule');
    for (const id of ['operation-declare', 'operation-launch-elect']) await expect(page.getByTestId(id)).toHaveAttribute('aria-disabled', 'true');
    await page.getByTestId('operation-declare').hover();
    await expect(page.locator('#tip-bubble')).toContainText('rôle d’opérateur');
    await page.getByTestId('operation-declare').click({ force: true });
    await expect(page.getByTestId('operation-form')).toHaveCount(0);
  });

  test('an operation that is not found is told in « Que faire ? », and the sentence is the state of the page', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: list({}) }));
    await page.goto('/c/maintenance/operations?op=999&win=24h');
    const box = await todo(page);
    await expect(box.getByTestId('operation-unknown')).toContainText('999');
    await expect(box.getByTestId('operation-reader')).toHaveCount(0);
  });

  test('a past date: the gestures are closed with the reason of the date, and nothing is drawn of the present', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: list({}) }));
    await page.goto(`/c/maintenance/operations?at=${Date.now() - HOUR}`);
    await expect(page.getByTestId('operations-live-past')).toBeVisible();
    await expect(page.getByTestId('operation-declare')).toHaveAttribute('aria-disabled', 'true');
    await page.getByTestId('operation-declare').hover();
    await expect(page.locator('#tip-bubble')).toContainText('revenez à Maintenant');
    await expect(page.getByTestId('operation-expected')).toHaveCount(0);
    await expect(page.getByTestId('leadership-away-back')).toHaveCount(0);
  });

  test('a past date: « Élire » of the report of an ended operation is closed with its reason and opens no panel', async ({ page }) => {
    await login(page);
    const t0 = Date.now();
    const op = { id: 92, cluster: 'maintenance', kind: 'system_patches', scope: { brokers: [1, 2, 3, 4] }, unit: 'machine', parallel: 1, start: t0 - 3 * HOUR, end: t0 + HOUR, started: t0 - 3 * HOUR, ended: t0 - HOUR, ended_by: 'person', closer: 'admin', author: 'admin', created: t0 - 4 * HOUR, state: 'ended', units: { checked: 1 }, reported: true };
    const state = { brokers: 12, offline: 0, under_min_isr: 0, under_replicated: 0 };
    const report = { start: op.started, end: op.ended, duration: 2 * HOUR, ended_by: 'person', sequence: [{ at: t0 - 2 * HOUR, unit: 'kafka-a1', kind: 'down' }], restarts: 1, forgotten: [], unseen: [], risks: [], expected: [], silenced: [], sent: [], before: state, after: state, leaders_before: { '1': 8 }, leaders_after: { '1': 8 }, not_preferred: 0, units: [{ operation: 92, unit: 'kafka-a1', state: 'checked' }] };
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: list({ operations: [op] }) }));
    await page.route('**/api/v1/clusters/maintenance/operations/92*', (route) => route.fulfill({ json: { operation: op, state: 'ended', defs: [{ id: 'kafka-a1', kind: 'machine', brokers: [1, 2], rack: 'dc-a' }], units: report.units, report } }));
    await page.goto(`/c/maintenance/operations?block=history&op=92&at=${t0 - HOUR}`);
    // The column of History says the lines of the operation first; the report is unfolded on demand.
    await page.getByTestId('operations-past-full').click();
    const elect = page.getByTestId('operation-elect');
    await expect(elect).toBeVisible();
    await expect(elect).toBeDisabled();
    await expect(page.getByTestId('operation-elect-closed')).toBeVisible();
    await elect.click({ force: true });
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await expect(page.getByTestId('operation-launch-elect')).toHaveAttribute('aria-pressed', 'false');
  });
});

test.describe('critères de l’écran', () => {
  const open = async (page: import('@playwright/test').Page) => {
    await login(page);
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: list({}) }));
    await page.goto('/c/maintenance/operations');
    await expect(page.getByTestId('action-bar')).toBeVisible();
    await expect(page.getByTestId('operations-live-card')).toBeVisible();
  };

  test('two panes and the way to the versions, in the order of the table', async ({ page }) => {
    await open(page);
    const ids = await page.locator('[data-testid^="operations-block-"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')));
    expect(ids).toEqual(['operations-block-follow', 'operations-block-history', 'operations-block-versions']);
  });

  test('1440 x 900: the bar is wholly in the first screen, and the content starts in it', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page);
    const bar = (await page.getByTestId('action-bar').boundingBox())!;
    const content = (await page.getByTestId('operations-live-card').boundingBox())!;
    expect(bar.y + bar.height, 'bottom of the bar').toBeLessThanOrEqual(900);
    expect(content.y, 'top of the content').toBeLessThan(900);
  });

  test('1440 x 900: 35 commands at most in the first screen', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page);
    const n = await page.getByTestId('screen').locator('button:visible, a:visible, input:visible, select:visible').count();
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(n).toBeGreaterThan(0);
  });

  test('1280 px: the bar of actions is on one line', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await open(page);
    const spread = await page.getByTestId('action-bar').evaluate((bar) => {
      const c = [...bar.children].filter((x) => x.getClientRects().length).map((x) => { const r = x.getBoundingClientRect(); return r.top + r.height / 2; });
      return c.length ? Math.max(...c) - Math.min(...c) : 0;
    });
    expect(spread, 'vertical spread of the children of the bar').toBeLessThanOrEqual(4);
  });
});

// v34 P5a v6: « give the leaders back » has one place on the operations, the column of « In progress »; the entry of the versions is a shortcut.
test.describe('the leaders away, one place', () => {
  const away = { demotions: [{ job: 9001, state: 'done', away: [3], open: 3, ready: 3, not_ready: 0, held: 3, failed: 0, created: Date.now() - HOUR }], held: 3, away_leaders: 3, left: 0, leaders: { '3': 2 }, at: Date.now() };

  test('from « History », the tab leads to « In progress », where « give back » is offered; the shortcut leads to the versions', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: list({}) }));
    await page.route('**/api/v1/clusters/maintenance/leadership-away*', (route) => route.fulfill({ json: away }));
    // The leaders moved away are a work of In progress: its line, the only one here, is chosen and the column offers to give them back.
    const work = [{ kind: 'placement.leaders', job: 9001, brokers: [3], ready: 3, not_ready: 0 }];
    await page.route('**/api/v1/clusters/maintenance/operations/live', (route) => route.fulfill({ json: { at: Date.now(), every_ms: 30_000, work, ended: 0 } }));
    await page.goto('/c/maintenance/operations?block=history');
    await expect(page.getByTestId('operation-frieze')).toBeVisible();
    await expect(page.getByTestId('leadership-away-back')).toHaveCount(0);
    await page.getByTestId('operations-block-follow').click();
    await expect(page).not.toHaveURL(/block=/);
    await expect(page.getByTestId('leadership-away-back')).toHaveCount(1);
    await expect(page.getByTestId('operations-block-versions')).toHaveAttribute('href', /\/c\/maintenance\/versions/);
  });
});

test.describe('« Exporter l\'historique »', () => {
  const ended = { id: 33, cluster: 'maintenance', scope: { brokers: [1, 2] }, parallel: 1, author: 'admin', created: Date.now() - 9 * HOUR, kind: 'version_upgrade', unit: 'broker', start: Date.now() - 9 * HOUR, end: Date.now() - 6 * HOUR, started: Date.now() - 9 * HOUR, ended: Date.now() - 7 * HOUR, ended_by: 'person', closer: 'admin', state: 'ended', units: { checked: 2 }, reported: true };

  test('the history has the button once, and the file holds one row for each operation of the period, whole', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: list({ operations: [ended] }) }));
    await page.route(/\/api\/v1\/clusters\/maintenance\/operations\/\d+$/, (route) => route.fulfill({ json: { operation: ended, state: 'ended', defs: [], units: [] } }));
    await page.goto('/c/maintenance/operations?block=history&win=24h');
    // « Exporter » is once on the screen, at the foot of the column.
    const button = page.getByTestId('export-button');
    await expect(button).toHaveCount(1);
    await button.click();
    await page.getByTestId('export-format-json').click();
    const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
    expect(download.suggestedFilename()).toContain('operations');
    const got = JSON.parse(readFileSync(await download.path(), 'utf8'));
    expect(got.view).toBe('operations');
    expect(got.items).toHaveLength(1);
    expect(got.items[0]).toMatchObject({ id: 33, kind: 'version_upgrade', state: 'ended', author: 'admin', closer: 'admin', units: { checked: 2 } });
  });
});
