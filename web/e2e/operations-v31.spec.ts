import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { domain, prefs, screen, todo, wholeInColumn } from './frame-helpers';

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

// The reading of « En cours » (`/operations/live`) for the states that the scenario does not reach: `fake` gives the list and the detail.
async function firstFake(page: import('@playwright/test').Page, advice: Record<string, unknown>, extra: Record<string, unknown> = {}, stale = false) {
  await fake(page, advice, extra);
  await page.route('**/api/v1/clusters/maintenance/operations/live*', async (route) => {
    const t0 = Date.now();
    const operation = await page.evaluate(async () => (await (await fetch('/api/v1/clusters/maintenance/operations/91')).json()) as unknown);
    await route.fulfill({ json: { at: stale ? t0 - 600_000 : t0, every_ms: 30_000, stale, operation, ended: 0 } });
  });
}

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
    await expect(page.getByTestId('operation-frieze')).toBeVisible();
    const bar = page.locator('[data-testid=lane-mark][data-id^="op:"]');
    await expect(bar).toHaveCount(1);
    // The bar says its state in words.
    await expect(bar).toHaveAccessibleName(/finie|sans bilan/);
    await expect(page.locator('[data-testid=lane-mark][data-id^="outside:"]')).toContainText('64');
    // On the bar itself: the words written beside it leave a hole at the centre of the mark.
    await page.locator('[data-testid=lane-mark][data-id="job:3"] path.body').click();
    await expect(page.getByTestId('operations-past-detail').getByRole('link', { name: /Réassignations/ })).toHaveAttribute('href', /\/c\/maintenance\/moves.*job=3/);
    await bar.locator('path.body').click();
    await expect(page).toHaveURL(/op=7/);
  });
});

test.describe('états : vide', () => {
  test('without any operation the page says so, and no bar is drawn', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: { operations: null, jobs: null, outside: null } }));
    await page.goto('/c/maintenance/operations?block=history');
    await expect(page.getByTestId('operations-empty')).toBeVisible();
    await expect(page.getByTestId('operations-empty')).toContainText('Aucune intervention');
    await expect(page.getByTestId('lane-mark')).toHaveCount(0);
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
    await expect(page).not.toHaveURL(/block=/);
    await expect(page.getByTestId('operations-block-follow')).toHaveAttribute('aria-current', 'page');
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
    const advice = page.getByTestId('operations-live-todo');
    await expect(page.locator('[data-testid=operations-live-unit]:not([data-unit^="seen:"])')).toHaveCount(6);
    // The machines stop on a script: the first stops 30 s after the start of the server. The advice names the unit waited for.
    await expect(advice).toContainText(/Attendre\s: .+ n’a pas retrouvé tous ses réplicas/, { timeout: 200_000 });
    await expect(advice.locator('b').first()).toBeVisible();
    await expect(advice).toContainText(/Le suivant peut s’arrêter\s: \S+/, { timeout: 200_000 });
    await expect(advice.locator('b').first()).toBeVisible();
  });
});

test.describe('états : injoignable, dépassement', () => {
  test('a cluster that is no longer read says that the advice is old', async ({ page }) => {
    await login(page);
    await firstFake(page, { kind: 'stale', touch: ['kafka-a1'] }, {}, true);
    await page.goto('/c/maintenance/operations?op=91');
    await todo(page);
    await expect(page.getByTestId('operations-live-todo')).toContainText('plus de capture depuis');
    await expect(page.getByTestId('operations-live-top')).toContainText('Mesure figée');
  });

  test('a unit stopped beyond what is declared is named (the alerts held for it are tested in Go, clusters/ops_alerts_test.go)', async ({ page }) => {
    await login(page);
    await firstFake(page, { kind: 'over', touch: ['kafka-a1', 'kafka-a2'], beyond: ['kafka-a2'] }, { beyond: ['kafka-a2'] });
    await page.goto('/c/maintenance/operations?op=91');
    await todo(page);
    await expect(page.getByTestId('operations-live-todo')).toContainText(/plus d’arrêts que prévu à la fois \([^)]*kafka-a2[^)]*\)/);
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
    await firstFake(page, { kind: 'go', go: ['kafka-a2'] }, { units: unitsOf('worse') });
    await page.goto('/c/maintenance/operations?op=91');
    await page.locator('[data-testid=operations-live-unit][data-unit=kafka-a1]').click();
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
    await page.locator('[data-testid=operations-live-unit][data-unit=kafka-c2]').click();
    await page.getByTestId('operation-unit-mark').click();
    await expect(page.locator('[data-testid=operation-unit-panel][data-unit=kafka-c2]')).toHaveAttribute('data-state', 'marked', { timeout: 20_000 });
    await page.getByTestId('operation-end').click();
    await wholeInColumn(page.getByTestId('operation-end-ask'));
    await page.getByTestId('operation-end-no').click();
    await expect(page.getByTestId('operation-end-ask')).toHaveCount(0);
    const id = await page.getByTestId('operation-current').getAttribute('data-operation');
    await page.getByTestId('operation-end').click();
    await page.getByTestId('operation-end-yes').click();
    // It leaves « En cours », and is read in the history.
    await expect(page.locator(`[data-testid=operation-current][data-operation="${id}"]`)).toHaveCount(0, { timeout: 20_000 });
    await page.goto(`/c/maintenance/operations?op=${id}`);
    await expect(page).toHaveURL(/block=history/);
    await expect(page.locator(`[data-testid=operations-past-detail][data-id="op:${id}"]`)).toContainText(/terminée par/i);
    await expect(page.getByTestId('operation-end')).toHaveCount(0);
  });

  // Second half: In progress reads the one route of the live work, History reads the list; a fake answers both.
  async function secondCancelled(page: import('@playwright/test').Page, id: number) {
    await expect(page).toHaveURL(/block=history/, { timeout: 20_000 });
    await expect.poll(() => page.evaluate(async (i) => (await (await fetch(`/api/v1/clusters/maintenance/operations/${i}`)).json()) as { state: string; operation: { ended_by?: string; started?: number } }, id)).toMatchObject({ state: 'ended', operation: { ended_by: 'cancelled' } });
  }

  test('a programmed operation is cancelled with a click, and it does not start', async ({ page }) => {
    await login(page);
    await page.goto('/c/maintenance/operations');
    const listed = await page.evaluate(async () => (await (await fetch('/api/v1/clusters/maintenance/operations?from=0')).json()) as { operations: { id: number; state: string }[] | null });
    const programmed = listed.operations?.find((o) => o.state === 'programmed');
    expect(programmed).toBeTruthy();
    // With another one in progress, the cancelled one is not the one in front: it has to be read again after the gesture.
    if (!listed.operations?.some((o) => o.state === 'active')) {
      await page.goto('/c/maintenance/operations?declare=1&kind=system_patches&unit=machine&hours=1');
      await page.getByTestId('operation-submit').click();
      await expect(page.getByTestId('operation-current')).toHaveAttribute('data-state', 'active');
    }
    await page.goto(`/c/maintenance/operations?op=${programmed?.id}`);
    await page.getByTestId('operation-cancel').click();
    await page.getByTestId('operation-cancel-yes').click();
    await secondCancelled(page, programmed!.id);
    const state = await page.evaluate(async (i) => (await (await fetch(`/api/v1/clusters/maintenance/operations/${i}`)).json()) as { operation: { started?: number } }, programmed!.id);
    expect(state.operation.started ?? 0).toBe(0);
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

const secondFake = async (page: import('@playwright/test').Page, advice: Record<string, unknown>, extra: Record<string, unknown> = {}) => {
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
    advice,
    ...extra,
  };
  await page.route('**/api/v1/clusters/maintenance/operations/live', (route) => route.fulfill({ json: { at: Date.now(), every_ms: 30_000, operation: detail, ended: 0 } }));
  await page.route('**/api/v1/clusters/maintenance/operations?*', (route) => route.fulfill({ json: { operations: [op], jobs: null, outside: null } }));
  await page.route('**/api/v1/clusters/maintenance/operations/91', (route) => route.fulfill({ json: detail }));
};
const secondUnit = (page: import('@playwright/test').Page, unit: string) => page.locator(`[data-testid=operations-live-unit][data-unit=${unit}]`);

test.describe('états : lecteur', () => {
  test('a reader follows an operation without a command to end it, to mark a unit or to cancel', async ({ page }) => {
    await login(page, 'lecteur');
    await secondFake(page, { kind: 'wait_isr', touch: ['kafka-a1'], out_of_isr: 6 }, { units: unitsOf('catching_up') });
    await page.goto('/c/maintenance/operations?op=91');
    await todo(page);
    await expect(page.getByTestId('operations-live-todo')).toContainText('kafka-a1');
    await expect(page.getByTestId('operation-current')).toHaveAttribute('data-state', 'active');
    await expect(page.getByTestId('operation-end')).toHaveCount(0);
    await expect(page.getByTestId('operation-cancel')).toHaveCount(0);
    await secondUnit(page, 'kafka-a1').click();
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
    await page.getByTestId('operations-past-full').click();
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
    await page.getByTestId('operations-past-full').click();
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
    await page.getByTestId('operations-past-full').click();
    await expect(page.getByTestId('operation-sequence')).toBeVisible();
    await expect(page.getByTestId('operation-risk-bar')).toHaveAttribute('data-risk', 'under_min_isr');
    await expect(page.locator('[data-testid=operation-leaders] li')).toHaveCount(2);
    await expect(page.getByTestId('operation-not-preferred')).toContainText('8 partitions');
    await page.getByTestId('operation-elect').click();
    await expect(page.getByTestId('operation-launch-elect')).toHaveAttribute('aria-pressed', 'true');
    // Its form heads the page, above the drawing of the operations.
    const [form, drawing] = await Promise.all([page.getByTestId('action-panel').boundingBox(), page.getByTestId('operations-past-line').boundingBox()]);
    expect(form!.y + form!.height).toBeLessThanOrEqual(drawing!.y);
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
    await page.getByTestId('operations-past-full').click();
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
    await secondFake(page, { kind: 'wait_isr', touch: ['kafka-a1'], out_of_isr: 6 });
    await page.goto('/c/maintenance/operations?op=91');
    await secondUnit(page, 'kafka-a1').click();
    await expect(page.getByTestId('operation-unit-ready')).toBeVisible();
    await page.goto(`/c/maintenance/operations?op=91&at=${Date.now() - 600_000}`);
    // In progress is read at the present only: no unit, so no question about one.
    await expect(page.getByTestId('operations-live-past')).toBeVisible();
    await expect(page.getByTestId('operations-live-unit')).toHaveCount(0);
    await expect(page.getByTestId('operation-unit-panel')).toHaveCount(0);
    await expect(page.getByTestId('operation-unit-ready')).toHaveCount(0);
  });
});

// Review 1: the answer « ready? » follows the unit chosen on the card, never the one it was opened on.
test.describe('prêt ? : l’unité choisie', () => {
  test('another unit of the card asks its own question', async ({ page }) => {
    await login(page);
    await secondFake(page, { kind: 'wait_isr', touch: ['kafka-a1'], out_of_isr: 6 });
    const asked: string[] = [];
    page.on('request', (req) => {
      const m = /restart-ready\?machine=([^&]+)/.exec(req.url());
      if (m) asked.push(decodeURIComponent(m[1]!));
    });
    await page.goto('/c/maintenance/operations?op=91');
    await secondUnit(page, 'kafka-a1').click();
    await page.getByTestId('operation-unit-ready').click();
    await expect.poll(() => asked).toContain('kafka-a1');
    await secondUnit(page, 'kafka-a2').click();
    await expect(page.getByTestId('operation-unit-panel')).toHaveAttribute('data-unit', 'kafka-a2');
    // The answer of the unit left is not shown under this one: its question is asked from here.
    await expect(page.getByTestId('restart-ready')).toHaveCount(0);
    await page.getByTestId('operation-unit-ready').click();
    await expect.poll(() => asked).toContain('kafka-a2');
    await expect(page.getByTestId('restart-ready')).toHaveCount(1);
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

// « Déclarer une opération » reads the hour typed on the clock chosen (UTC or the browser's, here Paris), and sends its instant.
test.describe('heure de début par fuseau', () => {
  test.use({ timezoneId: 'Europe/Paris' });

  async function declared(page: import('@playwright/test').Page) {
    const sent: { start?: number }[] = [];
    await page.route('**/api/v1/clusters/maintenance/operations', async (route) => {
      if (route.request().method() !== 'POST') return route.fallback();
      sent.push(route.request().postDataJSON() as { start?: number });
      await route.fulfill({ status: 409, json: { code: 'operation_overlap', error: 'stop here' } });
    });
    return sent;
  }
  async function later(page: import('@playwright/test').Page, hour: string) {
    await page.goto('/c/maintenance/operations?declare=1');
    await page.getByTestId('operation-start-later').click();
    await page.getByTestId('operation-when').fill(hour);
  }

  test('in UTC the hour typed is the start sent, and the offset shown is UTC+00:00', async ({ page }) => {
    await login(page);
    const sent = await declared(page);
    await later(page, '2026-07-01T10:00');
    await prefs(page).openZone();
    await prefs(page).zone('utc');
    await expect(page.getByTestId('operation-when')).toHaveValue('2026-07-01T08:00');
    await page.getByTestId('operation-when').fill('2026-07-01T10:00');
    await expect(page.getByTestId('operation-offset')).toHaveText('UTC+00:00');
    await page.getByTestId('operation-submit').click();
    await expect.poll(() => sent.length).toBe(1);
    expect(sent[0].start).toBe(Date.UTC(2026, 6, 1, 10));
  });

  test('switching the clock while typing keeps the same instant', async ({ page }) => {
    await login(page);
    const sent = await declared(page);
    await later(page, '2026-07-01T10:00'); // 10:00 in Paris, UTC+02:00 in July
    await expect(page.getByTestId('operation-offset')).toHaveText('UTC+02:00');
    await prefs(page).openZone();
    await prefs(page).zone('utc');
    await expect(page.getByTestId('operation-when')).toHaveValue('2026-07-01T08:00');
    await page.getByTestId('operation-submit').click();
    await expect.poll(() => sent.length).toBe(1);
    expect(sent[0].start).toBe(Date.UTC(2026, 6, 1, 8));
  });

  test('an hour that does not exist on the clock of the browser is said, and the button is off', async ({ page }) => {
    await login(page);
    const sent = await declared(page);
    await later(page, '2026-03-29T02:30');
    await expect(page.getByTestId('operation-gap')).toBeVisible();
    // No window is told for an hour that does not exist.
    await expect(page.getByTestId('operation-window')).toHaveCount(0);
    await expect(page.getByTestId('operation-submit')).toBeDisabled();
    expect(sent).toHaveLength(0);
  });
});
