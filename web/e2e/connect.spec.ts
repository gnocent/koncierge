import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { domain, screen, view } from './frame-helpers';
import { openFilters } from './donnees-helpers';
import { openFilters as openFiltersIfAny, connectorUrl, expectConnectorUrl } from './conso-helpers';

// Kafka Connect of a cluster, read. `atelier` declares the simulated one
// (connect: [{name: main, sim: true}]): four connectors on the topics of the small
// preset. orders-source (source, 2 tasks) reads a database and holds a password in
// its configuration; warehouse-sink (sink, 2 tasks) has the consumer group
// connect-warehouse-sink, which the simulated cluster has, and a password that is
// only a reference to a secret; clickstream-archive (sink) is paused and holds a
// secret key; audit-sink (sink, 2 tasks) has a task that failed, with its trace.
// That task is a problem of `atelier` for good. `banc` declares no Connect. (e2e/serve.sh)

const SECRET = 'pg-p4ssw0rd-do-not-leak';

test.beforeEach(async ({ page }, info) => {
  if (!info.title.startsWith('a reader')) await login(page);
});

const rows = (page: Page) => page.getByTestId('connector-row');
const row = (page: Page, name: string) => page.locator(`[data-testid="connector-row"][data-connector="${name}"]`);

test('the tab is there when the cluster declares Kafka Connect, and only then', async ({ page }) => {
  const list = await (await page.request.get('/api/v1/clusters')).json();
  const by = Object.fromEntries(list.items.map((c: { id: string; connect?: boolean }) => [c.id, c.connect]));
  expect([by.atelier, by.banc, by.demo]).toEqual([true, undefined, undefined]);

  await page.goto('/c/banc');
  await expect(page.getByTestId('tab-overview')).toBeVisible();
  await domain(page, 'consommation');
  await expect(page.getByTestId('tab-connect')).toHaveCount(0);
  // The address of a cluster that has none says so, and so does the API.
  await page.goto('/c/banc/connect');
  await expect(page.getByTestId('connect-none')).toContainText('ne déclare pas de Kafka Connect');
  const r = await page.request.get('/api/v1/clusters/banc/connect');
  expect([r.status(), (await r.json()).code]).toEqual([404, 'no_connect']);

  await page.goto('/c/atelier');
  await screen(page, 'tab-connect');
  await expect(page).toHaveURL(/\/c\/atelier\/connect$/);
  await expect(page.getByTestId('tab-connect')).toHaveAttribute('aria-current', 'page');
  // The band of dates applies to the history of the connector chosen (v30): it is no longer greyed on this screen.
  await expect(page.getByTestId('time-band')).toHaveAttribute('data-off', 'false');
  await expect(page.getByTestId('time-band-off')).toHaveCount(0);
  await expect(page.getByTestId('connect-now')).toContainText('Lu à');
});

test('the connectors are listed, what failed first, with their type, their state and their tasks', async ({ page }) => {
  await page.goto('/c/atelier/connect');
  await view(page, 'connect-view-table');
  await expect(rows(page)).toHaveCount(4);
  await expect(page.getByTestId('connect-range')).toContainText('1–4 sur 4');
  // The Connect cluster, answering, with its version and what failed in it.
  const cluster = page.getByTestId('connect-cluster');
  await expect(cluster).toHaveCount(1);
  await expect(cluster).toHaveAttribute('data-reachable', 'true');
  await expect(cluster).toContainText('main');
  await expect(cluster).toContainText('version 3.9.0');
  await expect(cluster).toContainText('4 connecteurs');
  await expect(page.getByTestId('connect-cluster-failed')).toHaveText('1 en échec');

  // What failed comes first.
  await expect(rows(page).first()).toHaveAttribute('data-connector', 'audit-sink');
  await expect(row(page, 'audit-sink')).toHaveAttribute('data-health', 'FAILED');
  await expect(row(page, 'audit-sink').getByTestId('connector-state')).toHaveAttribute('data-state', 'RUNNING');
  await expect(row(page, 'audit-sink').getByTestId('connector-tasks')).toContainText('1 En échec');
  await expect(row(page, 'audit-sink').getByTestId('connector-tasks')).toContainText('1 En cours');
  await expect(row(page, 'audit-sink').getByTestId('connector-type')).toHaveText('Sink');
  await expect(row(page, 'orders-source').getByTestId('connector-type')).toHaveText('Source');
  await expect(row(page, 'orders-source').getByTestId('connector-tasks')).toContainText('2 En cours');
  await expect(row(page, 'orders-source')).toContainText('JdbcSourceConnector');
  await expect(row(page, 'clickstream-archive').getByTestId('connector-state')).toHaveAttribute('data-state', 'PAUSED');
  await expect(row(page, 'clickstream-archive').getByTestId('connector-state')).toContainText('En pause');
  await page.screenshot({ path: 'test-results/connect/list.png' });

  // The API says what the screen shows.
  const api = await (await page.request.get('/api/v1/clusters/atelier/connect')).json();
  expect(api.items.map((c: { name: string }) => c.name)).toEqual(['audit-sink', 'clickstream-archive', 'orders-source', 'warehouse-sink']);
  expect(api.counts).toEqual({ ALL: 4, FAILED: 1, PAUSED: 1, RUNNING: 2, OTHER: 0 });
});

test('the filters are blocks and a text, and the address keeps them', async ({ page }) => {
  await page.goto('/c/atelier/connect');
  await view(page, 'connect-view-table');
  await expect(rows(page)).toHaveCount(4);
  await openFiltersIfAny(page);
  // The state is a block among four, with how many each holds in its title; no choice « Tout »: no state token, and the total is in the strip.
  await expect(page.getByTestId('connect-state-FAILED-retirer')).toHaveCount(0);
  await expect(page.getByTestId('connect-ind-total')).toContainText('4');
  await expect(page.getByTestId('connect-state-FAILED')).toContainText('1');
  await expect(page.getByTestId('connect-state-RUNNING')).toContainText('2');
  await expect(page.getByTestId('connect-state-OTHER')).toContainText('0');

  await page.getByTestId('connect-state-FAILED').click();
  await expect(page).toHaveURL(/state=FAILED/);
  await expect(rows(page)).toHaveCount(1);
  await expect(row(page, 'audit-sink')).toBeVisible();
  await expect(page.getByTestId('connect-state-FAILED')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('connect-state-FAILED-retirer')).toBeVisible();
  // The numbers on the blocks do not follow the choice.
  await expect(page.getByTestId('connect-state-RUNNING')).toContainText('2');

  await page.getByTestId('connect-state-PAUSED').click();
  await expect(rows(page)).toHaveCount(1);
  await expect(row(page, 'clickstream-archive')).toBeVisible();
  await page.getByTestId('connect-state-RUNNING').click();
  await expect(rows(page)).toHaveCount(2);
  await page.getByTestId('connect-state-OTHER').click();
  await expect(page.getByTestId('connect-empty')).toContainText('Aucun connecteur ne correspond');

  // A text, in the name or in the class; with a block, both apply.
  await page.getByTestId('connect-state-OTHER-retirer').click();
  await expect(rows(page)).toHaveCount(4);
  await page.getByTestId('connect-filter').fill('JDBC');
  await expect(page).toHaveURL(/q=JDBC/);
  await expect(rows(page)).toHaveCount(2);
  await page.getByTestId('connect-state-RUNNING').click();
  await expect(rows(page)).toHaveCount(2);
  await page.getByTestId('connect-state-PAUSED').click();
  await expect(page.getByTestId('connect-empty')).toBeVisible();
  await page.reload();
  await view(page, 'connect-view-table');
  await expect(page.getByTestId('connect-filter')).toHaveValue('JDBC');
  await openFiltersIfAny(page);
  await expect(page.getByTestId('connect-state-PAUSED')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('connect-state-PAUSED-retirer').click();
  await page.getByTestId('connect-filter').fill('');
  await expect(rows(page)).toHaveCount(4);
  // One Connect cluster: no block to choose among them.
  await expect(page.getByTestId('connect-in')).toHaveCount(0);
});

test('a connector shows its tasks with their trace in fixed-width, its topics and its group', async ({ page }) => {
  await page.goto('/c/atelier/connect');
  await view(page, 'connect-view-table');
  // A click on a line shows its summary on the right and keeps the list; the page of the connector is one link further.
  await row(page, 'audit-sink').getByTestId('connector-open').click();
  await expect(page).toHaveURL((u) => u.pathname === '/c/atelier/connect' && u.searchParams.get('peek') === 'audit-sink');
  await expect(page.getByTestId('connector-side-name')).toHaveText('audit-sink');
  await expect(row(page, 'audit-sink')).toBeVisible();
  await page.getByTestId('connector-side-open').click();
  await expectConnectorUrl(page, 'atelier', 'main', 'audit-sink');
  await expect(page.getByTestId('connector-name')).toHaveText('audit-sink');
  await expect(page.getByTestId('connector-name')).toHaveAttribute('data-state', 'RUNNING');
  await expect(page.getByTestId('connector-summary-class')).toHaveText('io.confluent.connect.elasticsearch.ElasticsearchSinkConnector');

  // The tasks as the table of the sheet (`tasks=table`; the bars are its first drawing).
  await page.goto(connectorUrl('atelier', 'main', 'audit-sink', undefined, { tasks: 'table' }));
  const tasks = page.getByTestId('connector-task');
  await expect(tasks).toHaveCount(2);
  await expect(tasks.nth(0)).toHaveAttribute('data-state', 'RUNNING');
  await expect(tasks.nth(1)).toHaveAttribute('data-state', 'FAILED');
  await expect(tasks.nth(1)).toContainText('connect-');
  // The trace is folded, with its first line in view, and opens on the whole stack in fixed-width.
  const trace = page.getByTestId('connector-sheet-trace').and(page.locator('[data-trace="task-1"]'));
  await expect(trace).toHaveCount(1);
  await expect(trace).not.toHaveAttribute('open', '');
  await expect(trace).toContainText('Tolerance exceeded in error handler');
  await trace.locator('summary').click();
  await expect(trace).toHaveAttribute('open', '');
  const stack = trace.locator('pre');
  await expect(stack).toContainText('Caused by: io.confluent.kafka.schemaregistry.client.rest.exceptions.RestClientException: Schema 7 not found');
  await expect(stack).toContainText('at org.apache.kafka.connect.runtime.WorkerSinkTask.poll');
  expect(await stack.evaluate((e) => getComputedStyle(e).fontFamily)).toMatch(/mono/i);
  await page.screenshot({ path: 'test-results/connect/detail.png' });

  // The topics it works on lead to them.
  await page.goto(connectorUrl('atelier', 'main', 'audit-sink', 'flow', { flow: 'table' }));
  await expect(page.getByTestId('connector-topic')).toHaveText([/^\s*audit-log\b/]);
  await page.getByTestId('connector-topic').click();
  await expect(page).toHaveURL(/\/c\/atelier\/t\/audit-log$/);
  // A sink whose group the cluster has leads to it, and the group leads back.
  await page.goto(connectorUrl('atelier', 'main', 'warehouse-sink', 'flow', { flow: 'table' }));
  await expect(page.getByTestId('connector-topic')).toHaveText([/^\s*payments\b/]);
  await page.goto(connectorUrl('atelier', 'main', 'warehouse-sink'));
  await expect(page.getByTestId('sink-group')).toContainText('connect-warehouse-sink');
  await page.getByTestId('sink-group').click();
  await expect(page).toHaveURL(/\/c\/atelier\/g\/connect-warehouse-sink$/);
  await page.getByTestId('group-view-description').click();
  await expect(page.getByTestId('connector-mention')).toHaveText(['warehouse-sink']);
  await page.getByTestId('connector-mention').click();
  await expect(page.getByTestId('connector-name')).toHaveText('warehouse-sink');
  // One whose group the cluster does not have has no link to one.
  await page.goto(connectorUrl('atelier', 'main', 'clickstream-archive'));
  await expect(page.getByTestId('connector-name')).toHaveAttribute('data-state', 'PAUSED');
  await expect(page.getByTestId('sink-group')).toHaveCount(0);
  // A connector that is not in Connect says so.
  await page.goto(connectorUrl('atelier', 'main', 'nobody'));
  await expect(page.getByTestId('connector-gone')).toContainText('n’est plus dans Connect');
});

test('the secrets of a configuration are masked, a reference to a secret is not, and the secret is nowhere', async ({ page }) => {
  const bodies: string[] = [];
  page.on('response', async (r) => {
    if (r.url().includes('/api/v1/') && r.request().method() === 'GET') bodies.push(await r.text().catch(() => ''));
  });
  const cfg = (name: string) => connectorUrl('atelier', 'main', name, 'config', { config: 'raw' });
  const value = (key: string) => page.locator(`[data-testid="connector-config"] tr[data-key="${key}"] [data-testid="connector-config-value"]`);

  await page.goto(cfg('orders-source'));
  await expect(page.getByTestId('connector-name')).toHaveText('orders-source');
  await expect(value('connection.password')).toHaveText('********');
  await expect(value('connection.password')).toHaveClass(/masked/);
  await expect(value('connection.user')).toHaveText('connect');
  await expect(value('connection.url')).toHaveText('jdbc:postgresql://db.shop.internal:5432/shop');

  await page.goto(cfg('warehouse-sink'));
  await expect(value('connection.password')).toHaveText('${file:/etc/connect/secrets/warehouse.properties:password}');
  await expect(value('connection.password')).toHaveClass(/reference/);

  await page.goto(cfg('clickstream-archive'));
  await expect(value('aws.secret.access.key')).toHaveText('********');
  await expect(value('s3.bucket.name')).toHaveText('shop-clickstream');

  await expect(page.locator('body')).not.toContainText(SECRET);
  await expect(page.locator('body')).not.toContainText('AKIA-demo-secret-access-key');
  expect(bodies.length).toBeGreaterThan(3);
  for (const b of bodies) {
    expect(b).not.toContain(SECRET);
    expect(b).not.toContain('AKIA-demo-secret-access-key');
  }
  // The same through the API, for every connector.
  for (const name of ['orders-source', 'warehouse-sink', 'clickstream-archive', 'audit-sink']) {
    const text = await (await page.request.get(`/api/v1/clusters/atelier/connect/main/${name}`)).text();
    expect(text).not.toContain(SECRET);
    expect(text).not.toContain('AKIA-demo-secret-access-key');
  }
});

test('a topic and a group name the connectors that work on them, with a link', async ({ page }) => {
  await page.goto('/c/atelier/t/orders?tab=description');
  await expect(page.getByTestId('connector-mention')).toHaveText(['orders-source']);
  await expect(page.getByTestId('connector-mentions')).toContainText('Connecteurs de Kafka Connect sur ce topic');
  await page.goto('/c/atelier/t/payments?tab=description');
  const mention = page.getByTestId('connector-mention');
  await expect(mention).toHaveText(['warehouse-sink']);
  await mention.click();
  await expectConnectorUrl(page, 'atelier', 'main', 'warehouse-sink', undefined, {}, true);
  await expect(page.getByTestId('connector-name')).toHaveText('warehouse-sink');

  await page.goto('/c/atelier/t/clickstream?tab=description');
  await expect(page.getByTestId('connector-mention')).toHaveText(['clickstream-archive']);
  await page.goto('/c/atelier/t/audit-log?tab=description');
  await expect(page.getByTestId('connector-mention')).toHaveText(['audit-sink']);
  await expect(page.getByTestId('connector-mention')).toHaveAttribute('data-health', 'FAILED');
  // A topic no connector works on, and a cluster without Connect, say nothing.
  await page.goto('/c/atelier/t/legacy-events?tab=placement');
  await expect(page.getByTestId('topic-tab-placement')).toBeVisible();
  await expect(page.getByTestId('connector-mentions')).toHaveCount(0);
  await page.goto('/c/banc/t/orders?tab=placement');
  await expect(page.getByTestId('topic-tab-placement')).toBeVisible();
  await expect(page.getByTestId('connector-mentions')).toHaveCount(0);

  // A group: the connector it is the group of.
  await page.goto('/c/atelier/g/connect-warehouse-sink?view=description');
  await expect(page.getByTestId('connector-mention')).toHaveText(['warehouse-sink']);
  await expect(page.getByTestId('connector-mentions')).toContainText('de ce consumer group');
  await page.goto('/c/atelier/g/billing?view=description');
  await expect(page.getByTestId('group-state')).toBeVisible();
  await expect(page.getByTestId('connector-mentions')).toHaveCount(0);
});

test('a connector that failed is in what is wrong, with the start of its trace and a link to it', async ({ page }) => {
  await page.goto('/c/atelier');
  const issue = page.getByTestId('issue-connector_failed');
  await expect(issue).toHaveCount(1);
  await expect(issue).toHaveAttribute('data-issue', 'connector_failed:main/audit-sink');
  await expect(issue).toContainText('Connecteur en échec : main/audit-sink');
  await expect(issue).toContainText('1 tâche en échec');
  await issue.click();
  await expect(page.getByTestId('issue-detail')).toContainText('Tolerance exceeded in error handler');
  await expect(page.getByTestId('issue-detail')).toContainText('Schema 7 not found');
  await page.getByTestId('issue-connect-link').click();
  await expectConnectorUrl(page, 'atelier', 'main', 'audit-sink');
  await expect(page.getByTestId('connector-name')).toHaveText('audit-sink');

  // It comes after what is more severe, by the API as well.
  const issues = await (await page.request.get('/api/v1/clusters/atelier/issues')).json();
  const order = ['severe', 'warn', 'info'];
  const ranks = issues.items.map((i: { severity: string }) => order.indexOf(i.severity));
  expect(ranks).toEqual([...ranks].sort((a, b) => a - b));
  const mine = issues.items.find((i: { kind: string }) => i.kind === 'connector_failed');
  expect(mine).toMatchObject({ severity: 'warn', subject: 'main/audit-sink', counts: { failed_tasks: 1 } });
  // A cluster without Connect has no such problem.
  const banc = await (await page.request.get('/api/v1/clusters/banc/issues')).json();
  expect(banc.items.filter((i: { kind: string }) => i.kind.startsWith('connect')).length).toBe(0);
});

test('the journal has its block for the connectors on a cluster that declares Connect, and only there', async ({ page }) => {
  await page.goto('/c/atelier/events');
  await openFilters(page);
  await expect(page.getByTestId('events-kind-connect')).toHaveText('Connect');
  await page.getByTestId('events-kind-connect').click();
  await expect(page).toHaveURL(/kind=connect/);
  await expect(page.getByTestId('events-kind-connect')).toHaveAttribute('aria-pressed', 'true');
  await page.goto('/c/banc/events');
  await openFilters(page);
  await expect(page.getByTestId('events-kind-brokers')).toBeVisible();
  await expect(page.getByTestId('events-kind-connect')).toHaveCount(0);
});

test('the failed connector is followed as an alert', async ({ page }) => {
  test.setTimeout(100_000);
  await page.goto('/c/atelier/alerts');
  // The follow-up runs every 30 s: the alert comes within that, the minimal duration being nothing here.
  const alert = page.locator('[data-testid="alert"][data-id="connector_failed:main/audit-sink"]');
  await expect(alert).toBeVisible({ timeout: 80_000 });
  await expect(alert).toContainText('Connecteur en échec');
  await expect(alert).toContainText('main/audit-sink');
  const list = await (await page.request.get('/api/v1/alerts?cluster=atelier')).json();
  const mine = list.items.find((a: { id: string }) => a.id === 'connector_failed:main/audit-sink');
  expect(mine).toMatchObject({ kind: 'connector_failed', severity: 'warn', subject: 'main/audit-sink' });
});

test('a reader reads Kafka Connect', async ({ page }) => {
  await login(page, 'lecteur');
  const r = await page.request.get('/api/v1/clusters/atelier/connect');
  expect(r.status()).toBe(200);
  await page.goto('/c/atelier/connect');
  await view(page, 'connect-view-table');
  await expect(rows(page)).toHaveCount(4);
});
