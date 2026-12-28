import { test, expect, type Page } from '@playwright/test';
import { act, actionCall, login } from './helpers';
import { view } from './frame-helpers';
import { connectorUrl } from './conso-helpers';

// Kafka Connect, acted on. `atelier` declares the simulated Connect (connect.spec.ts):
// orders-source (2 tasks) and warehouse-sink run, clickstream-archive is paused and
// audit-sink has a task that failed, whose cause stays: restarted, it runs for a few
// seconds and fails again. The server is shared by every spec, so each test leaves
// Connect as it found it: what it pauses it resumes, and the task that it restarts is
// waited for until it has failed again.

test.beforeEach(async ({ page }, info) => {
  if (!info.title.startsWith('a reader')) await login(page);
});

// Connect as the specs found it, whatever a test did before it failed.
test.afterEach(async ({ page }, info) => {
  if (info.title.startsWith('a reader')) return;
  for (const name of ['orders-source', 'warehouse-sink']) {
    if ((await read(page, name)).state === 'PAUSED') await act(page, body('connector.resume', name));
  }
});

const body = (kind: string, connector: string, extra: Record<string, unknown> = {}) => ({ kind, connect: 'main', connector, ...extra });
const read = async (page: Page, name: string) => (await page.request.get(`/api/v1/clusters/atelier/connect/main/${name}`)).json();
const states = (d: { state: string; tasks: { state: string }[] }) => `${d.state} ${d.tasks.map((t) => t.state).join(',')}`;
const open = (page: Page, name: string, view?: string, extra: Record<string, string> = {}) => page.goto(connectorUrl('atelier', 'main', name, view, extra));
const row = (page: Page, name: string) => page.locator(`[data-testid="connect-row"][data-connector="${name}"]`);
// The list of connectors, read again (the sheet has neither the row nor the counts).
const list = async (page: Page) => {
  await page.goto('/c/atelier/connect?connect=main');
  await view(page, 'connect-view-table');
};
const issuesOf = async (page: Page) => ((await (await page.request.get('/api/v1/clusters/atelier/issues')).json()).items as { kind: string; subject: string }[]).filter((i) => i.kind === 'connector_failed');

test('a connector is paused, then resumed, from its page, each time after a preview', async ({ page }) => {
  await open(page, 'orders-source');
  await expect(page.getByTestId('connector-name')).toHaveAttribute('data-state', 'RUNNING');
  // A connector that runs is paused, not resumed.
  await expect(page.getByTestId('connector-action-pause')).toBeVisible();
  await expect(page.getByTestId('connector-action-resume')).toHaveCount(0);
  await expect(page.getByTestId('connector-action-restart')).toBeVisible();

  await page.getByTestId('connector-action-pause').click();
  await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'connector.pause');
  // The preview says what the connector is and what it would be, tasks included, and what a pause stops.
  await expect(page.getByTestId('plan-connect-connector')).toHaveAttribute('data-before', 'RUNNING');
  await expect(page.getByTestId('plan-connect-connector')).toHaveAttribute('data-after', 'PAUSED');
  await expect(page.getByTestId('plan-connect-task')).toHaveCount(2);
  await expect(page.getByTestId('plan-connect-task').first()).toHaveAttribute('data-after', 'PAUSED');
  await expect(page.getByTestId('action-warning-pause_source')).toContainText('orders');
  await expect(page.getByTestId('action-help')).toContainText('Ne touche ni à la configuration');
  await expect(page.getByTestId('action-hint')).toContainText('Réversible');
  // A preview writes nothing.
  expect(states(await read(page, 'orders-source'))).toBe('RUNNING RUNNING,RUNNING');
  await page.screenshot({ path: 'test-results/connect/action-pause.png' });

  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(page.getByTestId('action-done')).toContainText('main/orders-source');
  // Read again at Connect: the sheet and the button that is offered, then the list and its counts.
  await expect(page.getByTestId('connector-name')).toHaveAttribute('data-state', 'PAUSED');
  await expect(page.getByTestId('connector-action-resume')).toBeVisible();
  await expect(page.getByTestId('connector-action-pause')).toHaveCount(0);
  expect(states(await read(page, 'orders-source'))).toBe('PAUSED PAUSED,PAUSED');
  await list(page);
  await expect(row(page, 'orders-source')).toHaveAttribute('data-state', 'PAUSED');
  await expect(page.locator('[data-testid="connect-row"][data-state="PAUSED"]')).toHaveCount(2);
  await open(page, 'orders-source');

  await page.getByTestId('connector-action-resume').click();
  await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'connector.resume');
  await expect(page.getByTestId('plan-connect-connector')).toHaveAttribute('data-before', 'PAUSED');
  await expect(page.getByTestId('plan-connect-connector')).toHaveAttribute('data-after', 'RUNNING');
  await expect(page.getByTestId('action-warning-pause_source')).toHaveCount(0);
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(page.getByTestId('connector-name')).toHaveAttribute('data-state', 'RUNNING');
  expect(states(await read(page, 'orders-source'))).toBe('RUNNING RUNNING,RUNNING');
  await list(page);
  await expect(row(page, 'orders-source')).toHaveAttribute('data-state', 'RUNNING');

  // Both are in the journal, with the same before and after.
  await page.goto('/c/atelier/journal');
  await view(page, 'audit-view-table');
  const paused = page.locator('[data-testid="journal-entry"][data-action="action.connector.pause"][data-target="main/orders-source"]').first();
  await expect(paused).toContainText('Connecteur mis en pause');
  await paused.locator(':scope > *').first().click();
  await expect(paused).toHaveAttribute('aria-selected', 'true');
  await expect(page.getByTestId('audit-sheet-entry').getByTestId('plan-connect-connector')).toHaveAttribute('data-after', 'PAUSED');
  const resumed = page.locator('[data-testid="journal-entry"][data-action="action.connector.resume"][data-target="main/orders-source"]').first();
  await expect(resumed).toContainText('Connecteur repris');
  await resumed.locator(':scope > *').first().click();
  await expect(resumed).toHaveAttribute('aria-selected', 'true');
  await expect(page.getByTestId('audit-sheet-entry').getByTestId('plan-connect-connector')).toHaveAttribute('data-before', 'PAUSED');
});

test('a change with nothing to do is refused, and a click on a preview that went stale shows the preview as it is', async ({ page }) => {
  // The API says it for a connector paused already.
  const plan = await (await actionCall(page, 'plan', body('connector.pause', 'clickstream-archive'))).json();
  expect(plan.blockers).toEqual([{ code: 'no_change' }]);
  expect((await actionCall(page, 'execute', { ...body('connector.pause', 'clickstream-archive'), fingerprint: plan.fingerprint })).status()).toBe(409);
  const resume = await (await actionCall(page, 'plan', body('connector.resume', 'orders-source'))).json();
  expect(resume.blockers).toEqual([{ code: 'no_change' }]);

  // On the screen: someone pauses the connector while the preview is open.
  await open(page, 'orders-source');
  await page.getByTestId('connector-action-pause').click();
  await expect(page.getByTestId('plan-connect-connector')).toHaveAttribute('data-after', 'PAUSED');
  await act(page, body('connector.pause', 'orders-source'));
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-stale')).toBeVisible();
  await expect(page.getByTestId('action-blocker-no_change')).toContainText('Rien à changer');
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
  await page.screenshot({ path: 'test-results/connect/action-no-change.png' });
});

test('a restart is chosen among three, and the preview says what each would restart', async ({ page }) => {
  await open(page, 'orders-source');
  await page.getByTestId('connector-action-restart').click();
  // Nothing is chosen for the person, so there is no preview yet.
  await expect(page.getByTestId('connect-mode-alone')).toBeVisible();
  await expect(page.getByTestId('connect-mode-tasks')).toBeVisible();
  await expect(page.getByTestId('connect-mode-failed')).toBeVisible();
  await expect(page.getByTestId('connect-mode-alone')).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByTestId('action-preview')).toHaveCount(0);

  // Nothing failed there: the connector alone is warned of, the tasks that failed are refused.
  await page.getByTestId('connect-mode-alone').click();
  await expect(page.getByTestId('connect-mode-words')).toContainText('Seule l’instance');
  await expect(page.getByTestId('action-warning-restart_healthy')).toBeVisible();
  await expect(page.getByTestId('plan-connect-task')).toHaveCount(0);
  await page.getByTestId('connect-mode-tasks').click();
  await expect(page.getByTestId('plan-connect-task')).toHaveCount(2);
  await expect(page.getByTestId('action-warning-restart_healthy')).toBeVisible();
  await page.getByTestId('connect-mode-failed').click();
  await expect(page.getByTestId('action-blocker-nothing_failed')).toBeVisible();
  await expect(page.getByTestId('action-confirm')).toBeDisabled();

  // Where a task failed: the connector alone leaves it and says so, the tasks that failed are the only ones in the preview.
  await open(page, 'audit-sink');
  await page.getByTestId('connector-action-restart').click();
  await page.getByTestId('connect-mode-alone').click();
  await expect(page.getByTestId('action-warning-restart_tasks_stay')).toContainText('1 tâche(s) en échec');
  await page.getByTestId('connect-mode-failed').click();
  await expect(page.getByTestId('action-blocker-nothing_failed')).toHaveCount(0);
  await expect(page.getByTestId('action-warning-restart_healthy')).toHaveCount(0);
  await expect(page.getByTestId('plan-connect-task')).toHaveCount(1);
  await expect(page.getByTestId('plan-connect-task')).toHaveAttribute('data-task', '1');
  await expect(page.getByTestId('plan-connect-task')).toHaveAttribute('data-before', 'FAILED');
  await expect(page.getByTestId('plan-connect-task')).toHaveAttribute('data-after', 'RUNNING');
  await expect(page.getByTestId('action-confirm')).toBeEnabled();
  await expect(page.getByTestId('action-hint')).toContainText('Cela ne s’annule pas');
  await page.screenshot({ path: 'test-results/connect/action-restart.png' });
  // The preview only: nothing was restarted.
  expect(states(await read(page, 'audit-sink'))).toBe('RUNNING RUNNING,FAILED');
});

test('the task that failed is restarted from its row, and fails again since its cause is still there', async ({ page }) => {
  test.setTimeout(90_000);
  await open(page, 'audit-sink', 'summary');
  const task = page.locator('[data-testid="connector-task"][data-task="1"]');
  await expect(task).toHaveAttribute('data-state', 'FAILED');
  // The trace is shown on demand, in the column on the right.
  await page.getByTestId('connector-side-trace').click();
  await expect(page.locator('[data-testid="connector-sheet-trace"][data-trace="task-1"]')).toHaveCount(1);
  expect((await issuesOf(page)).map((i) => i.subject)).toEqual(['main/audit-sink']);

  await task.getByTestId('connector-task-restart').click();
  await expect(page.getByTestId('action-panel')).toContainText('Redémarrer la tâche 1 de audit-sink');
  await expect(page.getByTestId('plan-connect-task')).toHaveCount(1);
  await expect(page.getByTestId('plan-connect-task')).toHaveAttribute('data-before', 'FAILED');
  await expect(page.getByTestId('plan-connect-task')).toHaveAttribute('data-after', 'RUNNING');
  await expect(page.getByTestId('action-warning-restart_healthy')).toHaveCount(0);
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-done')).toContainText('Tâche redémarrée');

  // It runs, its trace is gone, and the problem ends at once - the screens read Connect again, they do not wait 30 s.
  await expect(task).toHaveAttribute('data-state', 'RUNNING');
  await expect(page.locator('[data-testid="connector-sheet-trace"][data-trace="task-1"]')).toHaveCount(0);
  await expect(page.getByTestId('connector-name')).toHaveAttribute('data-state', 'RUNNING');
  expect(await issuesOf(page)).toEqual([]);
  await page.screenshot({ path: 'test-results/connect/action-task-restarted.png' });

  // The cause is still there: a few seconds on, the task has failed again, and so has the problem.
  await expect.poll(async () => (await read(page, 'audit-sink')).tasks[1].state, { timeout: 45_000, intervals: [1000] }).toBe('FAILED');
  expect((await issuesOf(page)).map((i) => i.subject)).toEqual(['main/audit-sink']);
  const trail = await (await page.request.get('/api/v1/audit?cluster=atelier&limit=50')).text();
  expect(trail).toContain('action.task.restart');
  expect(trail).toContain('atelier/main/audit-sink/1');
});

test('the restart asked from the column of the list opens in the page, and another choice closes it', async ({ page }) => {
  await page.goto('/c/atelier/connect?connect=main&peek=audit-sink');
  await page.getByTestId('connector-side-restart').click();
  const form = page.getByTestId('action-panel');
  await expect(form).toHaveAttribute('aria-label', /audit-sink/);
  await expect(page.getByTestId('side-panel').getByTestId('action-panel')).toHaveCount(0);
  const [top, drawing] = await Promise.all([form.boundingBox(), page.getByTestId('connect-cards').boundingBox()]);
  expect(top!.y + top!.height).toBeLessThanOrEqual(drawing!.y);
  // Another connector chosen in the drawing: the form of the first one goes, nothing is written.
  await row(page, 'orders-source').click();
  await expect(page.getByTestId('connector-side-name')).toHaveText('orders-source');
  await expect(form).toHaveCount(0);
});

test('the page reads the connector every second while Connect carries the change out, then stops', async ({ page }) => {
  let acted = false;
  let calls = 0;
  page.on('request', (r) => {
    if (r.method() === 'POST' && r.url().endsWith('/actions/execute')) acted = true;
  });
  // Connect takes its time: for the first two readings after the click, the connector is in transit.
  // The follow-up reads the connector from Connect itself (`?settle=1`, v30: the page no longer reads Connect, but an operator who acted does).
  await page.route('**/api/v1/clusters/atelier/connect/main/orders-source*', async (route) => {
    const response = await route.fetch();
    const d = await response.json();
    if (acted && ++calls <= 2) {
      d.state = 'RESTARTING';
      d.health = 'OTHER';
      d.tasks = d.tasks.map((t: object) => ({ ...t, state: 'RESTARTING' }));
    }
    await route.fulfill({ response, json: d });
  });

  await open(page, 'orders-source');
  await page.getByTestId('connector-action-pause').click();
  await expect(page.getByTestId('plan-connect-connector')).toHaveAttribute('data-after', 'PAUSED');
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('connector-name')).toHaveAttribute('data-state', 'RESTARTING');
  await expect(page.getByTestId('connector-following')).toBeVisible();
  // It is where the preview said, the follow-up ends, and nothing reads the connector any more.
  await expect(page.getByTestId('connector-name')).toHaveAttribute('data-state', 'PAUSED', { timeout: 10_000 });
  await expect(page.getByTestId('connector-following')).toHaveCount(0);
  const done = calls;
  expect(done).toBeGreaterThanOrEqual(3);
  expect(done).toBeLessThanOrEqual(5);
  await page.waitForTimeout(3500);
  expect(calls).toBe(done);
  await list(page);
  await expect(row(page, 'orders-source')).toHaveAttribute('data-state', 'PAUSED');
});

test('a reader sees the connectors with no button to act, and the API refuses her', async ({ page }) => {
  await login(page, 'lecteur');
  await open(page, 'audit-sink', 'summary');
  await expect(page.getByTestId('connector-task')).toHaveCount(2);
  await expect(page.locator('[data-testid^="connector-action-"]')).toHaveCount(0);
  for (const id of ['connector-action-pause', 'connector-action-resume', 'connector-action-restart', 'connector-task-restart']) {
    await expect(page.getByTestId(id)).toHaveCount(0);
  }
  const plan = await actionCall(page, 'plan', body('connector.pause', 'orders-source'));
  expect([plan.status(), (await plan.json()).code]).toEqual([403, 'forbidden']);
  const run = await actionCall(page, 'execute', body('task.restart', 'audit-sink', { task: 1, fingerprint: 'x' }));
  expect(run.status()).toBe(403);
  expect(states(await read(page, 'orders-source'))).toBe('RUNNING RUNNING,RUNNING');
});

test('a dated view offers no action, and says why', async ({ page }) => {
  await page.goto(connectorUrl('atelier', 'main', 'orders-source', 'summary', { at: String(Date.now() - 120_000) }));
  await expect(page.getByTestId('connector-name')).toHaveText('orders-source');
  await expect(page.getByTestId('actions-past')).toBeVisible();
  for (const id of ['connector-action-pause', 'connector-action-resume', 'connector-action-restart', 'connector-task-restart']) {
    await expect(page.getByTestId(id)).toHaveCount(0);
  }
});

test('the API takes the kinds with their fields, and refuses what Connect cannot do', async ({ page }) => {
  const plan = async (b: object) => actionCall(page, 'plan', b);
  expect((await plan(body('connector.restart', 'orders-source', { only_failed: true }))).status()).toBe(400);
  expect((await plan(body('connector.pause', 'orders-source', { include_tasks: true }))).status()).toBe(400);
  expect((await plan(body('task.restart', 'audit-sink'))).status()).toBe(400);
  expect((await plan({ kind: 'connector.pause', connector: 'orders-source' })).status()).toBe(400);
  expect((await plan(body('connector.pause', 'nobody'))).status()).toBe(404);
  expect((await plan(body('task.restart', 'audit-sink', { task: 9 }))).status()).toBe(404);
  expect((await plan({ kind: 'connector.pause', connect: 'other', connector: 'orders-source' })).status()).toBe(404);
  // A cluster that is not open to actions says so, whatever it declares.
  const banc = await actionCall(page, 'plan', body('connector.pause', 'orders-source'), 'banc');
  expect([banc.status(), (await banc.json()).code]).toEqual([403, 'actions_disabled']);
});
