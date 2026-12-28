import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { view } from './frame-helpers';
import { problems } from './physique-helpers';
import { connectorUrl, expectConnectorUrl } from './conso-helpers';

// Kafka Connect, piloted from Koncierge (v31, lot E3a). `pilote` and `pilote-depot` declare the simulated Connect (connect.spec.ts):
// orders-source (2 tasks) and warehouse-sink run, clickstream-archive is paused and audit-sink has a task that failed. `pilote` does not
// say who drives its connectors, `pilote-depot` says a repository does (managed: repository). The server is shared by every spec: a test
// leaves Connect as it found it.

test.beforeEach(async ({ page }, info) => {
  if (!info.title.startsWith('a reader')) await login(page);
});

const read = async (page: Page, cluster: string, name: string) => (await page.request.get(`/api/v1/clusters/${cluster}/connect/main/${name}`)).json();
const open = (page: Page, cluster: string, name: string, pane?: string) => page.goto(connectorUrl(cluster, 'main', name, pane));

test.describe('arrêter', () => {
  test('a connector is stopped after a preview that says what it frees, and resumed', async ({ page }) => {
    await open(page, 'pilote', 'orders-source');
    await expect(page.getByTestId('connector-name')).toHaveAttribute('data-state', 'RUNNING');
    await expect(page.getByTestId('connector-action-stop')).toBeEnabled();

    await page.getByTestId('connector-action-stop').click();
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'connector.stop');
    await expect(page.getByTestId('plan-connect-connector')).toHaveAttribute('data-before', 'RUNNING');
    await expect(page.getByTestId('plan-connect-connector')).toHaveAttribute('data-after', 'STOPPED');
    // Its tasks are freed, said once; none is drawn as running after.
    await expect(page.getByTestId('plan-connect-released')).toContainText('libérées');
    await expect(page.getByTestId('plan-connect-released')).toContainText('en cours ×2');
    await expect(page.getByTestId('plan-connect-task')).toHaveCount(0);
    await expect(page.getByTestId('action-warning-stop_source')).toContainText('orders');
    await expect(page.getByTestId('action-help')).toContainText('Libère les tâches');
    // No word of the server shows, and Connect does not say who drives it: the discreet line.
    const managedLine = page.getByTestId('connector-summary-managed');
    await expect(managedLine.getByTestId('connect-managed-line')).toContainText('piloté par un dépôt');
    await expect(managedLine.getByTestId('connect-managed-link')).toHaveAttribute('href', /\/settings\?section=clusters/);
    // A preview writes nothing.
    expect((await read(page, 'pilote', 'orders-source')).state).toBe('RUNNING');
    await page.screenshot({ path: 'test-results/connect-pilot/stop-preview.png' });

    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('action-done')).toContainText('main/orders-source');
    await expect(page.getByTestId('connector-name')).toHaveAttribute('data-state', 'STOPPED');
    // A stopped connector is resumed, not stopped again.
    await expect(page.getByTestId('connector-action-stop')).toHaveCount(0);
    await expect(page.getByTestId('connector-action-resume')).toBeVisible();
    expect((await read(page, 'pilote', 'orders-source')).tasks).toHaveLength(0);

    await page.getByTestId('connector-action-resume').click();
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('connector-name')).toHaveAttribute('data-state', 'RUNNING');
    await expect(page.getByTestId('connector-action-stop')).toBeVisible();
  });

  test('a Connect cluster that a repository drives warns of an overwrite, and says it once', async ({ page }) => {
    await open(page, 'pilote-depot', 'clickstream-archive');
    await page.getByTestId('connector-action-stop').click();
    await expect(page.getByTestId('action-warning-managed_elsewhere')).toContainText('piloté par un dépôt');
    await expect(page.getByTestId('action-warning-stop_sink')).toContainText('clickstream');
    // The server says it: the line of the unknown is not drawn.
    await expect(page.getByTestId('connect-managed-line')).toHaveCount(0);
    expect((await read(page, 'pilote-depot', 'clickstream-archive')).state).toBe('PAUSED');
  });

  test('a Connect too old for it greys the button, and says why', async ({ page }) => {
    await page.route((url) => url.pathname === '/api/v1/clusters/pilote/connect', async (route) => {
      const body = await (await route.fetch()).json();
      body.clusters = body.clusters.map((c: Record<string, unknown>) => ({ ...c, version: '3.4.1', version_gates: { stop: false, offsets_read: false, offsets_write: false } }));
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
    });
    await open(page, 'pilote', 'warehouse-sink');
    await expect(page.getByTestId('connector-action-stop')).toHaveAttribute('aria-disabled', 'true');
    await page.getByTestId('connector-action-stop').hover({ force: true });
    await expect(page.getByTestId('connector-action-restart')).not.toHaveAttribute('aria-disabled', 'true');
  });
});

test.describe('copier', () => {
  test('the configuration is copied as the page shows it, secrets masked', async ({ page, context }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write']);
    await page.goto(connectorUrl('pilote', 'main', 'orders-source', 'config', { config: 'raw' }));
    await page.getByTestId('connector-config-copy').click();
    await expect(page.getByTestId('connector-config-copy')).toContainText('Copié');
    const copied = JSON.parse(await page.evaluate(() => navigator.clipboard.readText()));
    expect(copied.name).toBe('orders-source');
    expect(copied.config['connector.class']).toBeTruthy();
    expect(JSON.stringify(copied)).toContain('********');
  });
});

const box = (page: Page, name: string) => page.getByTestId(`connect-pick-main/${name}`);
// Nothing is ticked by itself: the gesture in bulk starts by ticking the lines.
const tickAll = (page: Page) => page.getByTestId('connect-pick-all').check();

test.describe('offsets', () => {
  test('the offsets of a source are shown, those of a sink are its group, and a running source says to stop it first', async ({ page }) => {
    await open(page, 'pilote', 'orders-source', 'summary');
    await expect(page.getByTestId('connector-offsets-source')).toBeVisible();
    await expect(page.getByTestId('connector-offsets-source-partition')).toHaveCount(1);
    await expect(page.getByTestId('connector-offsets-source-partition')).toContainText('table orders');
    await expect(page.getByTestId('connector-offsets-source-offset')).toContainText('incrementing 48120');
    await expect(page.getByTestId('connector-offsets-at')).toContainText('gardée par Connect');
    // Not stopped: the gesture of the positions is closed (no form), and the stop is the gesture of the bar, which opens its preview.
    await expect(page.getByTestId('connector-action-offsets')).toHaveAttribute('aria-disabled', 'true');
    await expect(page.getByTestId('offsets-edit')).toHaveCount(0);
    await page.getByTestId('connector-action-stop').click();
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'connector.stop');
    await page.screenshot({ path: 'test-results/connect-pilot/offsets-running.png' });

    await open(page, 'pilote', 'warehouse-sink', 'summary');
    await expect(page.getByTestId('connector-offsets-source')).toHaveCount(0);
    await expect(page.getByTestId('connector-action-offsets')).toHaveCount(0);
    await expect(page.getByTestId('connector-side-group')).toHaveAttribute('href', /\/g\/connect-warehouse-sink$/);
  });

  test('the offsets of a stopped source are changed, then reset (the name typed again), each after a preview', async ({ page }) => {
    await act(page, { kind: 'connector.stop', connect: 'main', connector: 'orders-source' }, 'pilote');
    try {
      await open(page, 'pilote', 'orders-source');
      await expect(page.getByTestId('connector-name')).toHaveAttribute('data-state', 'STOPPED');
      await expect(page.getByTestId('connector-action-offsets')).not.toHaveAttribute('aria-disabled', 'true');
      await page.getByTestId('connector-action-offsets').click();

      // Change one position: the JSON of its offset.
      await page.getByTestId('connect-offsets-way-edit').click();
      await page.getByTestId('offsets-edit-json').fill('{"incrementing": ');
      await expect(page.getByTestId('offsets-edit-error')).toBeVisible();
      await expect(page.getByTestId('action-preview-button')).toBeDisabled();
      await page.getByTestId('offsets-edit-json').fill('{"incrementing": 50000}');
      await page.getByTestId('action-preview-button').click();
      await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'connector.offsets');
      await expect(page.getByTestId('plan-offsets-row')).toHaveAttribute('data-same', 'false');
      await expect(page.getByTestId('plan-offsets-row')).toContainText('incrementing = 48120');
      await expect(page.getByTestId('plan-offsets-row')).toContainText('incrementing = 50000');
      await page.getByTestId('action-confirm').click();
      await page.goto(connectorUrl('pilote', 'main', 'orders-source', 'summary'));
      await expect(page.getByTestId('connector-offsets-source-offset')).toContainText('incrementing 50000');

      // Reset: destructive, the name is typed again.
      await page.getByTestId('connector-action-offsets').click();
      await page.getByTestId('connect-offsets-way-reset').click();
      await expect(page.getByTestId('action-warning-offsets_reset')).toBeVisible();
      await expect(page.getByTestId('plan-offsets-row')).toContainText('aucune position');
      await expect(page.getByTestId('action-confirm')).toBeDisabled();
      await page.getByTestId('action-typed').fill('orders-source');
      await page.screenshot({ path: 'test-results/connect-pilot/offsets-reset.png' });
      await page.getByTestId('action-confirm').click();
      await expect(page.getByTestId('connector-offsets-none')).toBeVisible();
      // The connector stays stopped: resuming is a gesture of its own.
      await expect(page.getByTestId('connector-name')).toHaveAttribute('data-state', 'STOPPED');
    } finally {
      await act(page, { kind: 'connector.resume', connect: 'main', connector: 'orders-source' }, 'pilote');
    }
  });
});

test.describe('masse', () => {
  test('the filter makes the selection, a box takes one out, and the preview says what each would become and who is skipped', async ({ page }) => {
    await page.goto('/c/pilote/connect?connect=main');
    await view(page, 'connect-view-table');
    await expect(page.getByTestId('bulk-bar')).toHaveAttribute('data-n', '0');
    await tickAll(page);
    await expect(page.getByTestId('bulk-count')).toContainText('4 connecteurs');
    await expect(page.getByTestId('bulk-bar')).toHaveAttribute('data-n', '4');
    await box(page, 'orders-source').uncheck();
    await expect(page.getByTestId('bulk-bar')).toHaveAttribute('data-n', '3');
    await expect(page.getByTestId('bulk-count')).toContainText('3 connecteurs');
    await page.getByTestId('bulk-restore').click();
    await expect(page.getByTestId('bulk-bar')).toHaveAttribute('data-n', '4');

    // A pause on the paused one alone: nothing to do, said with its reason.
    await page.goto('/c/pilote/connect?connect=main&q=clickstream');
    await view(page, 'connect-view-table');
    await tickAll(page);
    await expect(page.getByTestId('bulk-bar')).toHaveAttribute('data-n', '1');
    await page.getByTestId('bulk-op-pause').click();
    await page.getByTestId('bulk-preview').click();
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'connector.bulk');
    await expect(page.getByTestId('action-blocker-no_change')).toBeVisible();
    await expect(page.getByTestId('plan-bulk-skipped')).toContainText('déjà en pause');
    await page.screenshot({ path: 'test-results/connect-pilot/bulk-skipped.png' });
  });

  test('a bulk pause, then a bulk resume, each with its balance', async ({ page }) => {
    await page.goto('/c/pilote/connect?connect=main&q=warehouse');
    await view(page, 'connect-view-table');
    await tickAll(page);
    await expect(page.getByTestId('bulk-bar')).toHaveAttribute('data-n', '1');
    await page.getByTestId('bulk-op-pause').click();
    await page.getByTestId('bulk-preview').click();
    await expect(page.getByTestId('plan-bulk-head')).toHaveAttribute('data-items', '1');
    await expect(page.getByTestId('plan-bulk-item')).toContainText('En cours → En pause');
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('bulk-result-head')).toContainText('1 connecteur mis en pause');
    await expect(page.getByTestId('connect-row')).toHaveAttribute('data-state', 'PAUSED');

    await page.getByTestId('bulk-op-resume').click();
    await page.getByTestId('bulk-preview').click();
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('bulk-result-head')).toContainText('1 connecteur repris');
    await expect(page.getByTestId('connect-row')).toHaveAttribute('data-state', 'RUNNING');
  });

  test('a refusal is said line by line, and the refused ones are prepared again in one gesture, never alone', async ({ page }) => {
    await page.route('**/api/v1/clusters/pilote/actions/execute', async (route) => {
      const sent = route.request().postDataJSON();
      if (sent.kind !== 'connector.bulk') return route.continue();
      const result = { connect: 'main', op: 'pause', items: [{ connector: 'warehouse-sink', outcome: 'refused', reason: 'rebalancing', status: 409 }], done: 0, refused: 1, unknown: 0, skipped: 0 };
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ result }) });
    });
    await page.goto('/c/pilote/connect?connect=main&q=warehouse');
    await view(page, 'connect-view-table');
    await tickAll(page);
    await page.getByTestId('bulk-op-pause').click();
    await page.getByTestId('bulk-preview').click();
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('bulk-result-line')).toContainText('refusé : Connect se rééquilibre (409)');
    await page.getByTestId('bulk-retry').click();
    // A new preview of the gesture on the refused one, to confirm.
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'connector.bulk');
    await expect(page.getByTestId('plan-bulk-item')).toHaveAttribute('data-connector', 'warehouse-sink');
    await expect(page.getByTestId('connect-row')).toHaveAttribute('data-state', 'RUNNING');
  });

  test('a reader sees no box and no bar', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto('/c/pilote/connect?connect=main');
    await view(page, 'connect-view-table');
    await expect(page.getByTestId('connect-row')).toHaveCount(4);
    await expect(page.getByTestId('bulk-bar')).toHaveCount(0);
    await expect(page.locator('[data-testid^="connect-pick"]')).toHaveCount(0);
  });
});

test.describe('causes', () => {
  test('a failed task shows its probable cause with its proof and gestures, and the group of the sink', async ({ page }) => {
    await open(page, 'pilote', 'audit-sink');
    const causes = page.getByTestId('connector-causes');
    await expect(causes).toContainText('Causes probables');
    await expect(causes.getByTestId('cause-target')).toHaveAttribute('data-task', '1');
    const first = causes.locator('[data-testid="cause"][data-rank="1"]');
    await expect(first).toHaveCount(1);
    await expect(first.getByTestId('cause-title')).toBeVisible();
    // The proof is the line that was recognised, a lead and not a certainty.
    await expect(first.getByTestId('cause-proof')).toContainText('La trace contient');
    await page.screenshot({ path: 'test-results/connect-pilot/causes.png' });
    await page.getByTestId('cause-restart').click();
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'task.restart');

    // The group of the sink: its name, and no link since the simulated cluster has no such group; the format expected, with the settings.
    // With a failed task, the name is in the identity of the connector, folded under its own name.
    await page.getByTestId('connector-side-group-name').locator('xpath=ancestor::details[1]/summary').click();
    await expect(page.getByTestId('connector-side-group-name')).toBeVisible();
    await expect(page.getByTestId('connector-side-group-name')).toHaveText('connect-audit-sink');
    await expect(page.getByTestId('connector-side-group')).toHaveCount(0);
    await open(page, 'pilote', 'audit-sink', 'config');
    await expect(page.getByTestId('sink-converter')).toContainText('Format attendu');
  });

  test('a connector that runs shows no cause, and a source no group', async ({ page }) => {
    await open(page, 'pilote', 'warehouse-sink');
    await expect(page.getByTestId('connector-name')).toHaveAttribute('data-state', 'RUNNING');
    await expect(page.getByTestId('connector-side-trace')).toHaveCount(0);
    await expect(page.getByTestId('connector-side-todo')).toHaveText('Rien.');
    await expect(page.getByTestId('connector-side-group')).toBeVisible();
    await open(page, 'pilote', 'orders-source');
    await expect(page.getByTestId('connector-name')).toContainText('orders-source');
    await expect(page.getByTestId('connector-side-group')).toHaveCount(0);
  });

  test('a trace that no pattern recognises says so, and keeps the usual gestures', async ({ page }) => {
    await page.route((url) => /\/api\/v1\/clusters\/pilote\/connect\/main\/audit-sink$/.test(url.pathname), async (route) => {
      const body = await (await route.fetch()).json();
      body.causes = [];
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
    });
    await open(page, 'pilote', 'audit-sink', 'summary');
    await expect(page.locator('[data-testid="connector-task"][data-task="1"]')).toContainText('La trace ne donne pas de cause connue.');
    await expect(page.getByTestId('connector-task-restart')).toBeVisible();
  });
});

const restartEntry = (page: Page) => page.locator('[data-testid="remedy-entry"][data-code="connector_failed.restart"]');

test.describe('depuis l’alerte', () => {
  test('the problem says its probable cause, and prepares the restart of the failed tasks with its preview', async ({ page }) => {
    await page.goto('/c/pilote');
    await problems(page, 'connector_failed');
    const issue = page.getByTestId('issue-connector_failed');
    await expect(issue).toContainText('Connecteur en échec : main/audit-sink');
    await issue.click();
    await expect(page.getByTestId('issues-panel')).toContainText('Cause probable');
    // The preparation is a gesture of « Que faire ? » of the problem.
    await page.getByTestId('issue-ask').click();
    await restartEntry(page).getByTestId('remedy-link').click();
    await expectConnectorUrl(page, 'pilote', 'main', 'audit-sink');
    // The mode « tâches en échec » is taken and the preview is there; nothing was run, and the address forgets the gesture.
    await expect(page.getByTestId('connect-mode-failed')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'connector.restart');
    await expect(page).not.toHaveURL(/gesture=/);
    await page.screenshot({ path: 'test-results/connect-pilot/from-alert.png' });
  });

  test('a reader is not offered the preparation', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto('/c/pilote');
    await problems(page, 'connector_failed');
    await page.getByTestId('issue-connector_failed').click();
    await page.getByTestId('issue-ask').click();
    // The way to Connect stays; the preparation of the restart is said but not offered.
    await expect(page.locator('[data-testid="remedy-entry"][data-code="connector_failed.trace"]').getByTestId('remedy-link')).toBeVisible();
    await expect(restartEntry(page)).toBeVisible();
    await expect(restartEntry(page).getByTestId('remedy-link')).toHaveCount(0);
    await expect(restartEntry(page).getByTestId('remedy-prepare')).toHaveCount(0);
  });
});

test.describe('états', () => {
  test('a Connect that does not answer says it, and every preview of a gesture says why none is possible', async ({ page }) => {
    await page.route((url) => url.pathname === '/api/v1/clusters/pilote/connect', async (route) => {
      const body = await (await route.fetch()).json();
      body.clusters = body.clusters.map((c: Record<string, unknown>) => ({ ...c, reachable: false, reason: 'unreachable', err: 'timeout' }));
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
    });
    await page.route('**/api/v1/clusters/pilote/actions/plan', async (route) => {
      await route.fulfill({ status: 502, contentType: 'application/json', body: JSON.stringify({ code: 'connect_unreachable', error: 'Kafka Connect not started: timeout' }) });
    });
    await open(page, 'pilote', 'warehouse-sink');
    await expect(page.getByTestId('connect-down')).toContainText('aucun geste n’est possible');
    await page.getByTestId('connector-action-pause').click();
    await expect(page.getByTestId('action-error')).toContainText('Rien n’a été envoyé');
    await expect(page.getByTestId('action-error')).not.toContainText('not started');
  });

  test('a Connect too old for the offsets says so in place of the table', async ({ page }) => {
    await page.route((url) => url.pathname === '/api/v1/clusters/pilote/connect', async (route) => {
      const body = await (await route.fetch()).json();
      body.clusters = body.clusters.map((c: Record<string, unknown>) => ({ ...c, version: '3.4.1', version_gates: { stop: false, offsets_read: false, offsets_write: false } }));
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
    });
    await open(page, 'pilote', 'orders-source', 'summary');
    await expect(page.getByTestId('offsets-unsupported')).toContainText('non disponibles sur ce Connect (version 3.4.1)');
    await expect(page.getByTestId('connector-offsets-source')).toHaveCount(0);
  });

  test('the last reading of the offsets that failed is said, and the offsets of before are kept', async ({ page }) => {
    await page.route((url) => /\/api\/v1\/clusters\/pilote\/connect\/main\/orders-source$/.test(url.pathname), async (route) => {
      const body = await (await route.fetch()).json();
      const at = Date.now() - 20 * 60_000;
      body.offsets = { kind: 'source', at, items: [{ partition: { table: 'orders' }, offset: { incrementing: 48120 } }], error: 'error', error_status: 500, error_at: Date.now() - 5 * 60_000 };
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
    });
    await open(page, 'pilote', 'orders-source', 'summary');
    await expect(page.getByTestId('connector-offsets-at')).toContainText('a échoué');
    await expect(page.getByTestId('connector-offsets-at')).toContainText('(500)');
    await expect(page.getByTestId('connector-offsets-source')).toHaveCount(1);
  });

  test('more than 200 connectors under the filter: the gesture in bulk says it takes 200 at most', async ({ page }) => {
    await page.route((url) => url.pathname === '/api/v1/clusters/pilote/connect', async (route) => {
      const body = await (await route.fetch()).json();
      if (new URL(route.request().url()).searchParams.get('limit') === '200') body.total = 340;
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
    });
    await page.goto('/c/pilote/connect?connect=main');
    await view(page, 'connect-view-table');
    await expect(page.getByTestId('bulk-too-many')).toContainText('340 connecteurs : un geste en masse en prend 200 au plus');
    await expect(page.getByTestId('bulk-preview')).toHaveCount(0);
  });

});
