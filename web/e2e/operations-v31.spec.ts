import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { domain, screen, todo } from './frame-helpers';

// v31, lot F2a: the operations declared on a cluster (cluster `maintenance`, scenario rolling, open to actions).
test.describe('onglet', () => {
  test('a reader sees the page without the commands', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto('/c/maintenance/operations');
    await todo(page);
    await expect(page.getByTestId('operation-reader')).toBeVisible();
    // v34 E2.21: the gestures stay in the bar, closed, with their reason; they open nothing.
    await expect(page.getByTestId('operation-declare')).toHaveAttribute('aria-disabled', 'true');
    await expect(page.getByTestId('operation-launch-elect')).toHaveAttribute('aria-disabled', 'true');
    await page.getByTestId('operation-declare').click({ force: true });
    await expect(page.getByTestId('operation-form')).toHaveCount(0);
  });
});

const HOUR = 3600_000;
const now = () => Date.now();

test.describe('frise', () => {
  test('a job, an operation and a stretch outside Koncierge are bars of the frieze, each to its line', async ({ page }) => {
    await login(page);
    const t0 = now();
    await page.route('**/api/v1/clusters/maintenance/operations?*', async (route) => {
      await route.fulfill({
        json: {
          operations: [
            { id: 7, cluster: 'maintenance', kind: 'system_patches', scope: { brokers: [1, 2, 3] }, unit: 'machine', parallel: 1, start: t0 - 6 * HOUR, end: t0 - 2 * HOUR, started: t0 - 6 * HOUR, ended: t0 - 3 * HOUR, ended_by: 'person', closer: 'admin', author: 'admin', created: t0 - 7 * HOUR, state: 'ended', units: { checked: 6 }, reported: true },
          ],
          jobs: [{ id: 3, cluster: 'maintenance', kind: 'placement.rebalance', target: 'cluster', actor: 'admin', state: 'done', rate: 0, brokers: [], created: t0 - 10 * HOUR, updated: t0 - 9 * HOUR, ended: t0 - 9 * HOUR, counts: {}, bytes: {} }],
          outside: [{ from: t0 - 5 * HOUR, to: t0 - 4 * HOUR, count: 64 }],
        },
      });
    });
    await page.goto('/c/maintenance/operations?block=history&win=24h');
    await expect(page.getByTestId('operation-gantt')).toBeVisible();
    const bar = page.getByTestId('operation-bar');
    await expect(bar).toHaveCount(1);
    await expect(bar).toHaveAttribute('data-state', 'ended');
    await expect(page.getByTestId('operation-job')).toHaveAttribute('href', /\/c\/maintenance\/moves.*job=3/);
    await expect(page.getByTestId('operation-outside')).toContainText('64');
    await bar.click();
    await expect(page).toHaveURL(/op=7/);
  });
});

test.describe('états : vide', () => {
  test('without any operation the page says so, and the frieze still has its lines', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: { operations: null, jobs: null, outside: null } }));
    await page.goto('/c/maintenance/operations?block=history');
    await expect(page.getByTestId('operations-empty')).toBeVisible();
    await expect(page.getByTestId('operation-gantt')).toBeVisible();
    await expect(page.getByTestId('operation-gantt-empty')).toBeVisible();
  });
});

const inDays = (n: number) => {
  const d = new Date(Date.now() + n * 24 * HOUR);
  const p = (x: number) => String(x).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T10:00`;
};

test.describe('déclarer', () => {
  test('a declaration for later is a programmed operation, opened on the page', async ({ page }) => {
    await login(page);
    await page.goto('/c/maintenance/operations');
    await page.getByTestId('operation-declare').click();
    await expect(page.getByTestId('operation-form')).toBeVisible();
    await page.getByTestId('operation-kind-system_patches').click();
    await expect(page.getByTestId('operation-kind-system_patches')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('operation-unit-machine').click();
    await page.getByTestId('operation-start-later').click();
    await page.getByTestId('operation-when').fill(inDays(20));
    await page.getByTestId('operation-hours-2').click();
    await page.getByTestId('operation-note').fill('CHG-48213');
    await expect(page.getByTestId('operation-window')).toContainText('de ');
    await page.getByTestId('operation-submit').click();
    await expect(page).toHaveURL(/op=\d+/);
    await expect(page.getByTestId('operation-form')).toHaveCount(0);
    await expect(page).toHaveURL(/block=declared/);
    await expect(page.getByTestId('operations-block-declared')).toHaveAttribute('aria-current', 'page');
    await expect(page.getByTestId('operation-current')).toHaveAttribute('data-state', 'programmed');
    await expect(page.getByTestId('operation-current')).toContainText('Correctifs du système');
  });

  test('the link of the assistant fills the form', async ({ page }) => {
    await login(page);
    await page.goto('/c/maintenance/operations?declare=1&kind=version_upgrade&unit=broker&parallel=2&hours=8&brokers=1,2');
    await expect(page.getByTestId('operation-kind-version_upgrade')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('operation-unit-broker')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('operation-parallel-2')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('operation-hours-8')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('operation-scope')).toContainText('2 brokers');
  });
});

test.describe('états : refus', () => {
  test('an operation that overlaps another is refused in words, nothing is declared', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/clusters/maintenance/operations', async (route) => {
      if (route.request().method() !== 'POST') return route.fallback();
      await route.fulfill({ status: 409, json: { code: 'operation_overlap', error: 'overlaps operation 4' } });
    });
    await page.goto('/c/maintenance/operations?declare=1');
    await page.getByTestId('operation-submit').click();
    await expect(page.getByTestId('operation-failure')).toContainText('Une autre opération couvre déjà cette période');
    await expect(page.getByTestId('operation-form')).toBeVisible();
  });
});

test.describe('aperçu', () => {
  test('the loss of a machine that holds a topic whose minimum equals its factor is said to go out, unit by unit', async ({ page }) => {
    await login(page);
    await page.goto('/c/maintenance/operations?declare=1&unit=machine&hours=2');
    const preview = page.getByTestId('operation-preview');
    await expect(preview.getByTestId('operation-preview-sum')).toContainText('6 machines');
    await expect(preview.getByTestId('operation-preview-units').locator('li')).toHaveCount(6);
    await expect(preview.getByTestId('operation-preview-goes').first()).toContainText('« machine perdue » partira');
    await expect(preview.getByTestId('operation-preview-structural')).toContainText('ledger');
    await expect(preview.getByTestId('operation-preview-expected')).toContainText('Attendu, donc non envoyé');
    await expect(preview.getByTestId('operation-preview-sent')).toContainText('Envoyé comme toujours');
    // The preview follows the choices: by broker, there are twelve units.
    await page.getByTestId('operation-unit-broker').click();
    await expect(preview.getByTestId('operation-preview-units').locator('li')).toHaveCount(12);
  });
});

// One operation in progress as the server would give it, for the states that the scenario does not reach.
function fake(page: import('@playwright/test').Page, advice: Record<string, unknown> | undefined, extra: Record<string, unknown> = {}) {
  const t0 = Date.now();
  const op = { id: 91, cluster: 'maintenance', kind: 'system_patches', scope: { brokers: [1, 2, 3, 4] }, unit: 'machine', parallel: 1, start: t0 - HOUR, end: t0 + 3 * HOUR, started: t0 - HOUR, author: 'admin', created: t0 - HOUR, state: 'active', units: { down: 1, pending: 1 } };
  const detail = {
    operation: op,
    state: 'active',
    defs: [
      { id: 'kafka-a1', kind: 'machine', brokers: [1, 2], rack: 'dc-a', machine: 'kafka-a1' },
      { id: 'kafka-a2', kind: 'machine', brokers: [3, 4], rack: 'dc-a', machine: 'kafka-a2' },
    ],
    units: [
      { operation: 91, unit: 'kafka-a1', state: 'down', down: t0 - 60_000 },
      { operation: 91, unit: 'kafka-a2', state: 'pending' },
    ],
    ...(advice ? { advice } : {}),
    ...extra,
  };
  return Promise.all([
    page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: { operations: [op], jobs: null, outside: null } })),
    page.route('**/api/v1/clusters/maintenance/operations/91', (route) => route.fulfill({ json: detail })),
  ]);
}

test.describe('suivre', () => {
  test('in direct: attends while the replicas of the stopped machine catch up, then the next one can go', async ({ page }) => {
    test.setTimeout(300_000);
    await login(page);
    await page.goto('/c/maintenance/operations?declare=1&kind=system_patches&unit=machine&hours=1');
    await page.getByTestId('operation-submit').click();
    const current = page.getByTestId('operation-current');
    await expect(current).toHaveAttribute('data-state', 'active');
    await todo(page);
    const advice = page.getByTestId('operation-advice');
    await expect(page.getByTestId('operation-unit')).toHaveCount(6);
    // The machines stop on a script: the first stops 30 s after the start of the server.
    await expect(advice).toHaveAttribute('data-kind', 'wait_isr', { timeout: 200_000 });
    await expect(page.getByTestId('operation-advice-head')).toContainText('Attendez');
    await expect(page.locator('[data-testid=operation-unit][data-touch=true]').first()).toBeVisible();
    await expect(advice).toHaveAttribute('data-kind', 'go', { timeout: 200_000 });
    await expect(page.getByTestId('operation-advice-head')).toContainText('Tu peux passer au suivant');
    await expect(page.locator('[data-testid=operation-unit][data-next=true]').first()).toBeVisible();
  });
});

test.describe('états : injoignable, dépassement', () => {
  test('a cluster that is no longer read says that the advice is old', async ({ page }) => {
    await login(page);
    await fake(page, { kind: 'stale', touch: ['kafka-a1'] });
    await page.goto('/c/maintenance/operations?op=91');
    await todo(page);
    await expect(page.getByTestId('operation-advice')).toHaveAttribute('data-kind', 'stale');
    await expect(page.getByTestId('operation-advice-head')).toContainText('Plus de capture');
  });

  test('a unit stopped beyond what is declared is named (the alerts held for it are tested in Go, clusters/ops_alerts_test.go)', async ({ page }) => {
    await login(page);
    await fake(page, { kind: 'over', touch: ['kafka-a1', 'kafka-a2'], beyond: ['kafka-a2'] }, { beyond: ['kafka-a2'] });
    await page.goto('/c/maintenance/operations?op=91');
    await todo(page);
    await expect(page.getByTestId('operation-advice')).toHaveAttribute('data-kind', 'over');
    await expect(page.getByTestId('operation-beyond')).toContainText('kafka-a2');
  });
});

const unitsOf = (state: string) => [
  { operation: 91, unit: 'kafka-a1', state, down: Date.now() - 600_000, back: Date.now() - 500_000, synced: Date.now() - 400_000, checks: { at: Date.now() - 390_000, verdict: 'worse', points: [
    { name: 'isr', verdict: 'same', before: 0, now: 0 },
    { name: 'leaders', verdict: 'wait', before: 5, now: 0, detail: 'not_expected' },
    { name: 'config', verdict: 'worse', detail: 'num.io.threads' },
  ] } },
  { operation: 91, unit: 'kafka-a2', state: 'pending' },
];

test.describe('contrôle', () => {
  test('a unit checked says each point face to its state before, in words', async ({ page }) => {
    await login(page);
    await fake(page, { kind: 'go', go: ['kafka-a2'] }, { units: unitsOf('worse') });
    await page.goto('/c/maintenance/operations?op=91');
    await page.locator('[data-testid=operation-unit][data-unit=kafka-a1]').click();
    const check = page.getByTestId('operation-check');
    await expect(check).toBeVisible();
    await expect(check.locator('[data-point=isr]')).toContainText('comme avant');
    await expect(check.locator('[data-point=leaders]')).toContainText('pas encore');
    await expect(check.locator('[data-point=leaders]')).toContainText('rééquilibrage automatique');
    await expect(check.locator('[data-point=config]')).toContainText('pire');
    await expect(check.locator('[data-point=config]')).toContainText('num.io.threads');
  });
});

test.describe('fin', () => {
  test('a unit said done, then the operation ended: it is ended, and a second end is refused in words', async ({ page }) => {
    test.setTimeout(120_000);
    await login(page);
    await page.goto('/c/maintenance/operations');
    const listed = await page.evaluate(async () => (await (await fetch('/api/v1/clusters/maintenance/operations?from=0')).json()) as { operations: { id: number; state: string }[] | null });
    const active = listed.operations?.find((o) => o.state === 'active');
    if (!active) {
      await page.goto('/c/maintenance/operations?declare=1&kind=system_patches&unit=machine&hours=1');
      await page.getByTestId('operation-submit').click();
    } else {
      await page.goto(`/c/maintenance/operations?op=${active.id}`);
    }
    await expect(page.getByTestId('operation-current')).toHaveAttribute('data-state', 'active');
    // A unit that nobody stopped yet is said done by a person.
    await page.locator('[data-testid=operation-unit][data-unit=kafka-c2]').click();
    await page.getByTestId('operation-unit-mark').click();
    await expect(page.locator('[data-testid=operation-unit][data-unit=kafka-c2]')).toHaveAttribute('data-state', 'marked', { timeout: 20_000 });
    await page.getByTestId('operation-end').click();
    await expect(page.getByTestId('operation-end-ask')).toBeVisible();
    await page.getByTestId('operation-end-no').click();
    await expect(page.getByTestId('operation-end-ask')).toHaveCount(0);
    await page.getByTestId('operation-end').click();
    await page.getByTestId('operation-end-yes').click();
    await expect(page.getByTestId('operation-current')).toHaveAttribute('data-state', 'ended', { timeout: 20_000 });
    await expect(page.getByTestId('operation-end')).toHaveCount(0);
  });

  test('a programmed operation is cancelled with a click, and it does not start', async ({ page }) => {
    await login(page);
    await page.goto('/c/maintenance/operations');
    const listed = await page.evaluate(async () => (await (await fetch('/api/v1/clusters/maintenance/operations?from=0')).json()) as { operations: { id: number; state: string }[] | null });
    const programmed = listed.operations?.find((o) => o.state === 'programmed');
    expect(programmed).toBeTruthy();
    await page.goto(`/c/maintenance/operations?op=${programmed?.id}`);
    await page.getByTestId('operation-cancel').click();
    await page.getByTestId('operation-cancel-yes').click();
    await expect(page.getByTestId('operation-current')).toHaveAttribute('data-state', 'ended', { timeout: 20_000 });
    await expect(page.getByTestId('operation-cancel')).toHaveCount(0);
  });
});

test.describe('attendue', () => {
  test('the alert that an operation expects says which one, with a link, and that nothing is sent', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/alerts?*', (route) =>
      route.fulfill({
        json: { items: [{ cluster: 'maintenance', id: 'replicas_out_of_isr:kafka-a1', kind: 'replicas_out_of_isr', severity: 'warn', total: 6, since: Date.now() - 120_000, expected: { operation: 91 } }], silences: null, channels: ['webhook'], min_duration_ms: 0, channel_settings: null, public_url: '' },
      }),
    );
    await page.goto('/c/maintenance/alerts');
    const mark = page.getByTestId('alert-expected');
    await expect(mark).toContainText('attendue : opération n° 91');
    await expect(mark).toHaveAttribute('href', /\/c\/maintenance\/operations\?op=91/);
  });
});

test.describe('états : lecteur', () => {
  test('a reader follows an operation without a command to end it, to mark a unit or to cancel', async ({ page }) => {
    await login(page, 'lecteur');
    await fake(page, { kind: 'wait_isr', touch: ['kafka-a1'], out_of_isr: 6 }, { units: unitsOf('catching_up') });
    await page.goto('/c/maintenance/operations?op=91');
    await todo(page);
    await expect(page.getByTestId('operation-advice')).toBeVisible();
    await expect(page.getByTestId('operation-end')).toHaveCount(0);
    await page.locator('[data-testid=operation-unit][data-unit=kafka-a1]').click();
    await expect(page.getByTestId('operation-unit-panel')).toBeVisible();
    await expect(page.getByTestId('operation-unit-mark')).toHaveCount(0);
  });
});

function fakeEnded(page: import('@playwright/test').Page, report: Record<string, unknown>, cluster = 'maintenance') {
  const t0 = Date.now();
  const op = { id: 92, cluster, kind: 'system_patches', scope: { brokers: [1, 2, 3, 4] }, unit: 'machine', parallel: 1, start: t0 - 3 * HOUR, end: t0 + HOUR, started: t0 - 3 * HOUR, ended: t0 - HOUR, ended_by: 'person', closer: 'admin', author: 'admin', created: t0 - 4 * HOUR, state: 'ended', units: { checked: 1 }, reported: true };
  const state = { brokers: 12, offline: 0, under_min_isr: 0, under_replicated: 0 };
  const full = { start: op.started, end: op.ended, duration: 2 * HOUR, ended_by: 'person', sequence: [], restarts: 1, forgotten: [], unseen: [], risks: [], expected: [], silenced: [], sent: [], before: state, after: state, leaders_before: {}, leaders_after: {}, not_preferred: 0, units: [{ operation: 92, unit: 'kafka-a1', state: 'checked' }], ...report };
  return Promise.all([
    page.route(`**/api/v1/clusters/${cluster}/operations?*`, (route) => route.fulfill({ json: { operations: [op], jobs: null, outside: null } })),
    page.route(`**/api/v1/clusters/${cluster}/operations/92`, (route) => route.fulfill({ json: { operation: op, state: 'ended', defs: [{ id: 'kafka-a1', kind: 'machine', brokers: [1, 2], rack: 'dc-a' }], units: full.units, report: full } })),
  ]);
}

test.describe('bilan', () => {
  test('the report of the operation that ended is on the page, with its figures, its alerts and its final state', async ({ page }) => {
    await login(page);
    await page.goto('/c/maintenance/operations');
    const listed = await page.evaluate(async () => (await (await fetch('/api/v1/clusters/maintenance/operations?from=0')).json()) as { operations: { id: number; state: string; reported?: boolean }[] | null });
    const ended = listed.operations?.find((o) => o.state === 'ended' && o.reported);
    expect(ended).toBeTruthy();
    await page.goto(`/c/maintenance/operations?op=${ended?.id}`);
    await expect(page.getByTestId('operation-report')).toBeVisible();
    await expect(page.getByTestId('operation-figures')).toContainText('Durée');
    await expect(page.getByTestId('operation-final').locator('li')).toHaveCount(4);
    await expect(page.getByTestId('operation-alerts-expected')).toBeVisible();
    await expect(page.getByTestId('operation-alerts-sent')).toBeVisible();
  });

  test('a unit that was never seen stopped is said forgotten, and a loss that went out with partitions under their minimum is a moment at risk', async ({ page }) => {
    await login(page);
    const t0 = Date.now();
    await fakeEnded(page, {
      forgotten: ['kafka-c2'],
      risks: [{ kind: 'loss_sent', unit: 'kafka-a1', alert: 'machine_lost:kafka-a1', from: t0 - 2 * HOUR, to: t0 - 2 * HOUR + 60_000 }],
      sent: [{ id: 5, alert: 'machine_lost:kafka-a1', kind: 'machine_lost', subject: 'kafka-a1', from: t0 - 2 * HOUR, to: t0 - 2 * HOUR + 60_000 }],
      expected: [{ id: 6, alert: 'replicas_out_of_isr:kafka-a1', kind: 'replicas_out_of_isr', subject: 'kafka-a1', from: t0 - 2 * HOUR }],
      silenced: [{ id: 7, alert: 'broker_mute:3', kind: 'broker_mute', subject: '3', from: t0 - 2 * HOUR }],
    });
    await page.goto('/c/maintenance/operations?op=92');
    await expect(page.getByTestId('operation-forgotten')).toContainText('kafka-c2');
    await expect(page.locator('li[data-risk=loss_sent]')).toContainText('Alerte de perte envoyée');
    await expect(page.getByTestId('operation-alerts-sent')).toHaveAttribute('data-count', '1');
    await expect(page.getByTestId('operation-alerts-expected')).toHaveAttribute('data-count', '1');
    await expect(page.getByTestId('operation-alerts-silenced')).toHaveAttribute('data-count', '1');
  });
});

const SEQ = (t0: number) => [
  { at: t0 - 2 * HOUR, unit: 'kafka-a1', kind: 'down' },
  { at: t0 - 2 * HOUR + 45_000, unit: 'kafka-a1', kind: 'back' },
  { at: t0 - 2 * HOUR + 400_000, unit: 'kafka-a1', kind: 'synced' },
  { at: t0 - 2 * HOUR + 410_000, unit: 'kafka-a1', kind: 'checked', verdict: 'same' },
];

test.describe('bilan, suites', () => {
  test('the sequence, the moments at risk and the leaders before and after; the election and the new declaration start from here', async ({ page }) => {
    await login(page);
    const t0 = Date.now();
    await fakeEnded(page, {
      sequence: SEQ(t0),
      risks: [{ kind: 'under_min_isr', from: t0 - 2 * HOUR, to: t0 - 2 * HOUR + 60_000 }],
      leaders_before: { '1': 8, '2': 8 },
      leaders_after: { '1': 0, '2': 16 },
      not_preferred: 8,
    });
    await page.goto('/c/maintenance/operations?op=92');
    await expect(page.getByTestId('operation-sequence')).toBeVisible();
    await expect(page.getByTestId('operation-risk-bar')).toHaveAttribute('data-risk', 'under_min_isr');
    await expect(page.locator('[data-testid=operation-leaders] li')).toHaveCount(2);
    await expect(page.getByTestId('operation-not-preferred')).toContainText('8 partitions');
    await page.getByTestId('operation-elect').click();
    await expect(page.getByTestId('operation-launch-elect')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('operation-redo').click();
    await expect(page).toHaveURL(/declare=1/);
    await expect(page.getByTestId('operation-kind-system_patches')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('operation-unit-machine')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('operation-scope')).toContainText('4 brokers');
  });
});

test.describe('états : cluster fermé', () => {
  test('on a cluster closed to actions the election is greyed out, the declaration is still allowed', async ({ page }) => {
    await login(page);
    const t0 = Date.now();
    await fakeEnded(page, { sequence: SEQ(t0), leaders_before: { '1': 8 }, leaders_after: { '1': 8 } }, 'demo');
    await page.goto('/c/demo/operations?op=92');
    await expect(page.getByTestId('operation-report')).toBeVisible();
    await expect(page.getByTestId('operation-elect')).toBeDisabled();
    await expect(page.getByTestId('operation-elect-closed')).toBeVisible();
    await expect(page.getByTestId('operation-launch-elect')).toHaveAttribute('aria-disabled', 'true');
    await expect(page.getByTestId('operation-declare')).toBeEnabled();
  });
});

// Review 2 (F3a): a unit read at a date does not answer « ready? »: the answer is about now.
test.describe('prêt ? : à une date', () => {
  test('the unit of an operation read at a date has no question', async ({ page }) => {
    await login(page);
    await fake(page, { kind: 'wait_isr', touch: ['kafka-a1'], out_of_isr: 6 });
    await page.goto('/c/maintenance/operations?op=91');
    await page.locator('[data-testid=operation-unit][data-unit=kafka-a1]').click();
    await expect(page.getByTestId('operation-unit-ready')).toBeVisible();
    await page.goto(`/c/maintenance/operations?op=91&at=${Date.now() - 600_000}`);
    await page.locator('[data-testid=operation-unit][data-unit=kafka-a1]').click();
    await expect(page.getByTestId('operation-unit-panel')).toBeVisible();
    await expect(page.getByTestId('operation-unit-ready')).toHaveCount(0);
  });
});

// Review 1: the answer « ready? » follows the unit chosen on the card, never the one it was opened on.
test.describe('prêt ? : l’unité choisie', () => {
  test('another unit of the card asks its own question', async ({ page }) => {
    await login(page);
    await fake(page, { kind: 'wait_isr', touch: ['kafka-a1'], out_of_isr: 6 });
    const asked: string[] = [];
    page.on('request', (req) => {
      const m = /restart-ready\?machine=([^&]+)/.exec(req.url());
      if (m) asked.push(decodeURIComponent(m[1]!));
    });
    await page.goto('/c/maintenance/operations?op=91');
    await page.locator('[data-testid=operation-unit][data-unit=kafka-a1]').click();
    await page.getByTestId('operation-unit-ready').click();
    await expect.poll(() => asked).toContain('kafka-a1');
    await page.locator('[data-testid=operation-unit][data-unit=kafka-a2]').click();
    await expect(page.getByTestId('operation-unit-panel')).toHaveAttribute('data-unit', 'kafka-a2');
    await expect.poll(() => asked).toContain('kafka-a2');
  });
});

// The v34 frame: the entry sits in the domain Exploitation, between the events and the replays.
test.describe('onglet', () => {

  test('the entry sits after the events in its domain, and the page offers what to start from here', async ({ page }) => {
    await login(page);
    await page.goto('/c/maintenance/alerts');
    await domain(page, 'exploitation');
    const ids = await page.locator('[data-testid="menu-band"] a').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')));
    const at = ids.indexOf('tab-operations');
    expect(at).toBeGreaterThan(0);
    expect(ids[at - 1]).toBe('tab-events');
    expect(ids[at + 1]).toBe('tab-replays');
    await screen(page, 'tab-operations');
    await expect(page).toHaveURL(/\/c\/maintenance\/operations/);
    await expect(page.getByTestId('tab-operations')).toHaveAttribute('aria-current', 'page');
    await expect(page.getByTestId('operation-launch-elect')).toBeVisible();
    await expect(page.getByTestId('operation-declare')).toBeEnabled();
    await expect(page.getByTestId('operation-launch-elect')).toBeEnabled();
    await expect(page.getByTestId('operation-launch-moves')).toHaveAttribute('href', /\/c\/maintenance\/moves/);
  });
});
