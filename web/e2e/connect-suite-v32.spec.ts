import { test, expect, type Page } from '@playwright/test';
import { act, issue, login, putLang } from './helpers';
import { connectorUrl, connectorHref, expectConnectorUrl } from './conso-helpers';

// Kafka Connect, the sequel (v32, lot E3b). `rebut` is the preset cycle, whose topic dlq.shop takes 1 message a second, replayed over 30
// minutes, with the simulated Connect; the sinks are made by the test through the action, the entries are those of the simulator and the
// counts those of the server (nothing is written by hand).

test.beforeEach(async ({ page }) => {
  await login(page);
});

const SINK = 'org.apache.kafka.connect.file.FileStreamSinkConnector';
const make = (page: Page, name: string, queue: string | null) =>
  act(page, { kind: 'connector.create', connect: 'main', plugin: SINK, connector: name, settings: { topics: 'orders', file: '/tmp/e2e-out.txt', ...(queue ? { 'errors.deadletterqueue.topic.name': queue } : {}) } }, 'rebut');
const open = (page: Page, name: string) => page.goto(connectorUrl('rebut', 'main', name));

test.describe('rebut', () => {
  test('the queue of a sink is counted from the series of its topic, shared and named, and the rejections open Messages', async ({ page }) => {
    test.setTimeout(150_000);
    await make(page, 'e2e-dlq-a', 'dlq.shop');
    await make(page, 'e2e-dlq-b', 'dlq.shop');
    await open(page, 'e2e-dlq-a');
    const zone = page.getByTestId('connector-dlq');
    await expect(zone).toBeVisible();
    // The background reads Connect every 30 s: the first reading counts the entries, which come at 1 a second.
    await expect(page.getByTestId('dlq-counts')).toHaveAttribute('data-in24h', /^[1-9]\d*$/, { timeout: 90_000 });
    await expect(page.getByTestId('dlq-topic')).toContainText('dlq.shop');
    await expect(page.getByTestId('dlq-absent')).toHaveCount(0);
    await expect(page.getByTestId('dlq-hours').locator('i')).toHaveCount(24);
    // Less than 24 hours are known, and the last entry is known to the end of its step only.
    await expect(page.getByTestId('dlq-since')).toBeVisible();
    await expect(page.getByTestId('dlq-last')).toContainText('au plus tard');
    await expect(page.getByTestId('dlq-shared')).toContainText('main/e2e-dlq-b');
    await expect(page.getByTestId('dlq-read')).toHaveAttribute('href', /\/messages\?.*topic=dlq\.shop/);
    await page.screenshot({ path: 'test-results/connect-suite/dlq.png' });
  });

  test('a queue whose topic is absent counts nothing: no "none", no series', async ({ page }) => {
    test.setTimeout(150_000);
    await make(page, 'e2e-dlq-missing2', 'dlq.never-made-2');
    await open(page, 'e2e-dlq-missing2');
    await expect(page.getByTestId('dlq-absent')).toContainText('n’existe pas dans ce cluster', { timeout: 90_000 });
    await expect(page.getByTestId('dlq-counts')).toHaveCount(0);
    await expect(page.getByTestId('dlq-hours')).toHaveCount(0);
    await expect(page.getByTestId('connector-dlq')).not.toContainText('Aucun message entré');
  });

  test('a topic that is not in the cluster is said so, a sink without a queue says it has none, a source has no zone', async ({ page }) => {
    test.setTimeout(150_000);
    await make(page, 'e2e-dlq-missing', 'dlq.never-made');
    await make(page, 'e2e-dlq-none', null);
    await open(page, 'e2e-dlq-missing');
    await expect(page.getByTestId('dlq-absent')).toContainText('n’existe pas dans ce cluster', { timeout: 90_000 });
    await expect(page.getByTestId('dlq-topology-unknown')).toHaveCount(0);
    await open(page, 'e2e-dlq-none');
    await expect(page.getByTestId('dlq-none')).toContainText('pas de file de rebut');
    await expect(page.getByTestId('dlq-read')).toHaveCount(0);
    await open(page, 'orders-source');
    await expect(page.getByTestId('connector-name')).toHaveAttribute('data-state', /\w/);
    await expect(page.getByTestId('connector-dlq')).toHaveCount(0);
  });
});

// The simulator has no group of workers: the route is answered by the test, in the shape of the server (leader, suspect, unassigned).
test.describe('workers', () => {
  const answer = (over: Record<string, unknown>) => ({
    clusters: [
      {
        name: 'main', reachable: true, unassigned_tasks: 0, delay_ms: 300_000, blocked: false,
        workers: [
          { id: 'connect-1:8083', tasks: { RUNNING: 23, FAILED: 2 }, connectors: 9, leader: true, health: 'healthy', held: [{ name: 'orders-source', tasks: { RUNNING: 3 } }, { name: 'audit-sink' }], held_more: 7 },
          { id: 'connect-3:8083', tasks: { FAILED: 6 }, connectors: 4, health: 'before_3_9', suspect: { reason: 'all_failed', cause: 'plugin_missing', tasks: 6, since: Date.now() - 3_600_000 } },
        ],
        addresses: [{ url: 'http://connect-1:8083', state: 'healthy', at: Date.now() }],
        group: { name: 'connect-main', leader: 'connect-1:8083' },
        rebalances: { read: false, n_24h: 0 },
        ...over,
      },
    ],
  });
  const serve = (page: Page, body: unknown) => page.route('**/api/**/connect-health', (r) => r.fulfill({ json: body }));

  test('the panel says the leader, the unusable worker with its reason, the tasks waiting and the rebalances not read', async ({ page }) => {
    await serve(page, answer({ unassigned_tasks: 3, unassigned_since: Date.now() - 120_000 }));
    await page.goto('/c/rebut/connect');
    await page.getByTestId('connect-health-open').first().click();
    await expect(page.getByTestId('connect-worker')).toHaveCount(2);
    await expect(page.getByTestId('connect-worker-leader')).toHaveCount(1);
    await expect(page.getByTestId('connect-worker-suspect')).toHaveCount(1);
    await expect(page.getByTestId('connect-worker-reason')).toContainText('Plugin absent');
    await expect(page.getByTestId('connect-worker-health').nth(1)).toHaveText('pas de contrôle de santé (avant 3.9)');
    await expect(page.getByTestId('connect-health-unassigned')).toContainText('Attente normale');
    await expect(page.getByTestId('connect-health-rebalances')).toContainText('non lus');
    await page.screenshot({ path: 'test-results/connect-suite/workers.png' });
    await page.getByTestId('connect-health-close').click();
    await expect(page.getByTestId('connect-health')).toHaveCount(0);
  });

  test('the link of a problem (?health=) opens the panel of its Connect, and the button writes it in the address', async ({ page }) => {
    await serve(page, answer({}));
    await page.goto('/c/rebut/connect?connect=main&health=main');
    await expect(page.getByTestId('connect-health')).toBeVisible();
    await page.getByTestId('connect-health-close').click();
    await expect(page.getByTestId('connect-health')).toHaveCount(0);
    expect(page.url()).not.toContain('health=');
    await page.getByTestId('connect-health-open').first().click();
    expect(page.url()).toContain('health=main');
  });

  test('another Connect shows its own workers, an unknown one is said, and another cluster closes the panel', async ({ page }) => {
    const other = { name: 'batch', reachable: true, unassigned_tasks: 0, delay_ms: 300_000, blocked: false, addresses: [], group: null, workers: [{ id: 'batch-1:8083', tasks: { RUNNING: 1 }, connectors: 1, health: 'healthy' }] };
    const base = answer({});
    await serve(page, { clusters: [...base.clusters, other] });
    await page.goto('/c/rebut/connect?connect=main&health=main');
    await expect(page.locator('[data-worker="connect-1:8083"]')).toBeVisible();
    const go = (url: string) => page.evaluate((u) => { history.pushState(null, '', u); dispatchEvent(new PopStateEvent('popstate')); }, url);
    await go('/c/rebut/connect?connect=main&health=batch');
    await expect(page.locator('[data-worker="batch-1:8083"]')).toBeVisible();
    await expect(page.locator('[data-worker="connect-1:8083"]')).toHaveCount(0);
    await go('/c/rebut/connect?connect=main&health=nowhere');
    await expect(page.getByTestId('connect-health-unknown')).toContainText('nowhere');
    await go('/c/histoire/connect?connect=main&health=main');
    await expect(page.getByTestId('connect-health')).toHaveCount(0);
  });

  test('the panel reads again every 30 s and keeps the last reading when one fails', async ({ page }) => {
    let n = 0;
    await page.route('**/api/**/connect-health', (r) => (++n === 1 ? r.fulfill({ json: answer({}) }) : r.fulfill({ status: 500, json: { error: 'boom' } })));
    await page.clock.install();
    await page.goto('/c/rebut/connect?connect=main&health=main');
    await expect(page.locator('[data-worker="connect-1:8083"]')).toBeVisible();
    await page.clock.fastForward(35_000);
    await expect.poll(() => n).toBeGreaterThan(1);
    await expect(page.locator('[data-worker="connect-1:8083"]')).toBeVisible();
    await expect(page.getByTestId('connect-health-error')).toHaveCount(0);
  });

  test('the click on a bar opens the connectors of the worker, each with a link to its page, the rest counted', async ({ page }) => {
    await serve(page, answer({}));
    await page.goto('/c/rebut/connect');
    await page.getByTestId('connect-health-open').first().click();
    await page.getByTestId('connect-worker-bar').first().click();
    await expect(page.getByTestId('connect-worker-held-link')).toHaveCount(2);
    await expect(page.getByTestId('connect-worker-held-link').first()).toHaveAttribute('href', connectorHref('rebut', 'main', 'orders-source'));
    await expect(page.getByTestId('connect-worker-held-more')).toContainText('7');
    await page.getByTestId('connect-worker-bar').nth(1).click();
    await expect(page.getByTestId('connect-worker-held-none')).toBeVisible();
  });

  test('a worker that only runs tasks of a connector lists it, one with no task is a visible bar that says so', async ({ page }) => {
    const w = answer({}).clusters[0].workers.map((x, i) => (i === 0 ? { ...x, held: [{ name: 'orders-source', tasks: { RUNNING: 3 }, instance: true }, { name: 'audit-sink', tasks: { RUNNING: 1 } }] } : { ...x, tasks: {}, connectors: 0 }));
    await serve(page, answer({ workers: w }));
    await page.goto('/c/rebut/connect');
    await page.getByTestId('connect-health-open').first().click();
    await page.getByTestId('connect-worker-bar').first().click();
    const kinds = page.getByTestId('connect-worker-held-kind');
    await expect(kinds.first()).toHaveAttribute('data-instance', 'true');
    await expect(kinds.nth(1)).toHaveAttribute('data-instance', 'false');
    await expect(page.getByTestId('connect-worker-bar').nth(1)).toBeVisible();
    await expect(page.getByTestId('connect-worker').nth(1)).toContainText('aucune tâche');
  });

  test('a bar is named for its worker, a long connector name is cut and kept in a tooltip, the internal topics say "recognised by name" and offer the replication', async ({ page }) => {
    const long = 'a-very-long-connector-name-from-the-sales-department-that-goes-on-and-on-v2';
    const w = answer({}).clusters[0].workers.map((x, i) => (i === 0 ? { ...x, held: [{ name: long, tasks: { RUNNING: 1 } }] } : x));
    await serve(page, answer({ workers: w, internal_topics: { found: true, items: [{ role: 'offsets', topic: 'connect-main-offsets', defects: [{ code: 'replication', value: 1 }] }] } }));
    await page.goto('/c/rebut/connect');
    await page.getByTestId('connect-health-open').first().click();
    await expect(page.getByTestId('connect-worker-bar').first()).toHaveAttribute('aria-label', 'Tâches du worker connect-1:8083');
    await page.getByTestId('connect-worker-bar').first().click();
    const link = page.getByTestId('connect-worker-held-link').first();
    await expect(link).toHaveAttribute('title', long);
    await expect(link).toContainText('…');
    await expect(link).not.toContainText(long);
    await page.getByTestId('connect-worker-bar').nth(1).click();
    await expect(page.getByTestId('connect-worker-held-none')).toContainText('Aucun connecteur n’a de tâche');
    await page.getByTestId('connect-inventory-internal-toggle').click();
    await expect(page.getByTestId('connect-inventory-byname')).toContainText('reconnus par leur nom');
    await expect(page.getByTestId('connect-inventory-raise')).toContainText('Augmenter la réplication');
    await expect(page.getByTestId('connect-inventory-raise')).toHaveAttribute('href', '/c/rebut/t/connect-main-offsets');
  });

  test('a group not tied, a Connect that is silent and no worker are phrases, never an empty panel', async ({ page }) => {
    await serve(page, answer({ reachable: false, workers: [], group: null, rebalances: undefined, addresses: [] }));
    await page.goto('/c/rebut/connect');
    await page.getByTestId('connect-health-open').first().click();
    await expect(page.getByTestId('connect-health-silent')).toBeVisible();
    await expect(page.getByTestId('connect-health-empty')).toBeVisible();
    await expect(page.getByTestId('connect-health-nogroup')).toBeVisible();
    await expect(page.getByTestId('connect-health-noaddress')).toBeVisible();
  });

  test('a Connect that went mute says the date of its last reading and greys the level form; a Connect never read says so, not "does not answer"', async ({ page }) => {
    const at = Date.now() - 7_200_000;
    await serve(page, answer({ reachable: false, state: 'mute', at }));
    await page.goto('/c/rebut/connect');
    await page.getByTestId('connect-health-open').first().click();
    await expect(page.getByTestId('connect-health-silent')).toContainText('dernière lecture réussie');
    await expect(page.getByTestId('connect-log-open')).toBeDisabled();
    await expect(page.getByTestId('connect-worker').first()).toBeVisible();

    await page.unroute('**/api/**/connect-health');
    await serve(page, answer({ reachable: false, state: 'never_read', workers: [], group: null, rebalances: undefined, addresses: [] }));
    await page.goto('/c/rebut/connect?health=main');
    await expect(page.getByTestId('connect-health-neverread')).toContainText('aucune fois');
    await expect(page.getByTestId('connect-health-silent')).toHaveCount(0);
    await expect(page.getByTestId('connect-log-open')).toBeDisabled();

    await page.unroute('**/api/**/connect-health');
    await serve(page, answer({ reachable: false, state: 'reading', workers: [], group: null, rebalances: undefined, addresses: [] }));
    await page.goto('/c/rebut/connect?health=main');
    await expect(page.getByTestId('connect-health-reading')).toContainText('Première lecture');
  });
});

test.describe('niveaux', () => {
  const LOGGER = 'org.apache.kafka.connect.runtime.WorkerSinkTask';
  const logs = async (page: Page) => (await (await page.request.get('/api/v1/clusters/rebut/connect-health')).json()).clusters[0].levels as { logger: string; level: string; before: string; state: string }[];

  test('a level is changed for a while on the real gesture, then put back now by the same gesture towards the level of origin', async ({ page }) => {
    await page.goto('/c/rebut/connect');
    await page.getByTestId('connect-health-open').first().click();
    await expect(page.getByTestId('connect-log-none')).toBeVisible();
    await page.getByTestId('connect-log-open').click();
    await page.getByTestId(`connect-log-logger-${LOGGER}`).click();
    await page.getByTestId('connect-log-level-DEBUG').click();
    await page.getByTestId('connect-log-minutes-15').click();
    await expect(page.getByTestId('connect-log-minutes-words')).toContainText('retour au niveau d’origine');
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'connector.log');
    await expect(page.getByTestId('plan-log-said')).toContainText(/Koncierge remettra \w+ vers \d{2}:\d{2} au plus tôt/);
    await page.screenshot({ path: 'test-results/connect-suite/levels-preview.png' });
    await page.getByTestId('action-confirm').click();
    const line = page.getByTestId('connect-log-line');
    await expect(line).toHaveCount(1);
    await expect(line).toHaveAttribute('data-logger', LOGGER);
    await expect(line).toContainText('DEBUG');
    expect((await logs(page)).map((l) => l.level)).toEqual(['DEBUG']);
    await page.screenshot({ path: 'test-results/connect-suite/levels-running.png' });

    await page.getByTestId('connect-log-revert').click();
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'connector.log');
    await expect(page.getByTestId('plan-log-said')).toContainText('Clôt le niveau temporaire');
    await expect(page.getByTestId('plan-log-said')).not.toContainText('échéance');
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('connect-log-none')).toBeVisible();
    expect(await logs(page)).toEqual([]);
  });

  // The panel answered by the test, in the shape of the server: lines of every state, for an operator or a reader.
  const line = (over: Record<string, unknown>) => ({ id: 1, logger: LOGGER, level: 'DEBUG', before: 'INFO', due_ms: Date.now() + 600_000, state: 'running', ...over });
  const serveLevels = (page: Page, levels: unknown[], over: Record<string, unknown> = {}) =>
    page.route('**/api/**/connect-health', (r) => r.fulfill({ json: { clusters: [{ name: 'main', reachable: true, unassigned_tasks: 0, delay_ms: 300_000, blocked: false, workers: [], addresses: [], group: null, levels, levels_read: true, ...over }], risks: [] } }));

  test('a line says its deadline, its author when the answer has one, and the waits journal and partial', async ({ page }) => {
    await serveLevels(page, [
      line({ id: 1, author: 'ada' }),
      line({ id: 2, logger: 'a.b.Past', due_ms: Date.now() - 600_000, author: 'ada', wait: 'journal' }),
      line({ id: 3, logger: 'a.b.Partial', due_ms: Date.now() - 600_000, wait: 'partial' }),
    ]);
    await page.goto('/c/rebut/connect');
    await page.getByTestId('connect-health-open').first().click();
    const lines = page.getByTestId('connect-log-line');
    await expect(lines).toHaveCount(3);
    await expect(lines.nth(0)).toContainText(/jusqu’à \d{2}:\d{2}, par ada/);
    await expect(lines.nth(1)).toContainText('échéance passée');
    await expect(lines.nth(1)).not.toContainText('jusqu’à');
    await expect(lines.nth(1).getByTestId('connect-log-wait')).toContainText('journal d’audit');
    await expect(lines.nth(2)).not.toContainText(', par');
    await expect(lines.nth(2)).not.toContainText('par ');
    await expect(lines.nth(2).getByTestId('connect-log-wait')).toContainText('refusée ou perdue');
  });

  test('a failed return and an abandoned line are phrases, with the reason of the failure and without "24 h"', async ({ page }) => {
    await serveLevels(page, [
      line({ id: 1, state: 'failed', error: 'worker connect-2 refused the change' }),
      line({ id: 2, logger: 'a.b.Gone', state: 'abandoned', due_ms: Date.now() - 3_600_000 }),
    ]);
    await page.goto('/c/rebut/connect');
    await page.getByTestId('connect-health-open').first().click();
    await expect(page.getByTestId('connect-log-failed')).toContainText('Le retour a échoué : worker connect-2 refused the change');
    await expect(page.getByTestId('connect-log-failed')).not.toContainText('24 h');
    await expect(page.getByTestId('connect-log-abandoned')).toContainText('n’est plus configuré');
    await expect(page.getByTestId('connect-log-abandoned')).toContainText('DEBUG');
  });

  test('the failure of a return is said from its code, in French, without the English text of the server', async ({ page }) => {
    await serveLevels(page, [
      line({ id: 1, state: 'failed', failure_code: 'time_over', error: 'time over, more than 24h' }),
      line({ id: 2, logger: 'a.b.Late', state: 'abandoned', failure_code: 'time_over', due_ms: Date.now() - 90_000_000 }),
    ]);
    await page.goto('/c/rebut/connect');
    await page.getByTestId('connect-health-open').first().click();
    await expect(page.getByTestId('connect-log-failed')).toContainText('Le retour a échoué : plus de 24 h après l’échéance');
    await expect(page.getByTestId('connect-log-failed')).not.toContainText('time over');
    await expect(page.getByTestId('connect-log-abandoned')).toContainText('Abandonné : plus de 24 h après l’échéance');
  });

  test('levels not read are not "none"', async ({ page }) => {
    await serveLevels(page, [], { levels_read: false });
    await page.goto('/c/rebut/connect');
    await page.getByTestId('connect-health-open').first().click();
    await expect(page.getByTestId('connect-log-unread')).toContainText('non lus');
    await expect(page.getByTestId('connect-log-none')).toHaveCount(0);
  });

  test('a reader sees the lines without an author and without a button', async ({ page }) => {
    await serveLevels(page, [line({ id: 1 })]);
    // The person is a reader of the cluster: the list of the clusters says so, and the answer of the server then has no author.
    await page.route(/\/api\/v1\/clusters$/, async (r) => {
      const res = await r.fetch();
      const j = await res.json();
      const list = (Array.isArray(j) ? j : j.items ?? j.clusters).map((c: Record<string, unknown>) => ({ ...c, role: 'reader' }));
      await r.fulfill({ response: res, json: Array.isArray(j) ? list : { ...j, ...(j.items ? { items: list } : { clusters: list }) } });
    });
    await page.goto('/c/rebut/connect');
    await page.getByTestId('connect-health-open').first().click();
    await expect(page.getByTestId('connect-log-line')).toHaveCount(1);
    await expect(page.getByTestId('connect-log-line')).not.toContainText(', par');
    await expect(page.getByTestId('connect-log-revert')).toHaveCount(0);
    await expect(page.getByTestId('connect-log-open')).toHaveCount(0);
  });
});

test.describe('inventaire', () => {
  const body = (over: Record<string, unknown>) => ({
    clusters: [
      {
        name: 'main', reachable: true, unassigned_tasks: 0, delay_ms: 300_000, blocked: false, workers: [], addresses: [], group: null, levels: [],
        internal_topics: { found: true, items: [
          { role: 'config', topic: 'connect-main-config', defects: [] },
          { role: 'offsets', topic: 'connect-main-offsets', defects: [{ code: 'replication', value: 1 }] },
          { role: 'status', topic: 'connect-main-status', defects: [{ code: 'not_compacted' }, { code: 'no_leader', value: 2 }] },
        ] },
        ...over,
      },
    ],
    risks_judged: true,
    risks: [
      { connect: 'main', connector: 'clicks-s3-sink', code: 'silent_loss' },
      { connect: 'main', connector: 'orders-sink', code: 'tasks_over_partitions', values: { tasks_max: 12, partitions: 6 } },
      { connect: 'other', connector: 'not-mine', code: 'silent_loss' },
    ],
  });
  const serve = (page: Page, b: unknown) => page.route('**/api/**/connect-health', (r) => r.fulfill({ json: b }));

  test('the two zones are folded with their counts, open on phrases and links, and the risks of another Connect are not shown', async ({ page }) => {
    await serve(page, body({}));
    await page.goto('/c/rebut/connect');
    await page.getByTestId('connect-health-open').first().click();
    await expect(page.getByTestId('connect-inventory-internal')).toContainText('3 défauts');
    await expect(page.getByTestId('connect-inventory-risks')).toContainText('2 connecteurs');
    await expect(page.getByTestId('connect-inventory-topic')).toHaveCount(0);
    await page.getByTestId('connect-inventory-internal-toggle').click();
    await expect(page.getByTestId('connect-inventory-topic')).toHaveCount(3);
    await expect(page.getByTestId('connect-inventory-defect')).toHaveCount(3);
    await expect(page.locator('[data-role=offsets] a')).toHaveAttribute('href', '/c/rebut/t/connect-main-offsets');
    await page.getByTestId('connect-inventory-risks-toggle').click();
    await expect(page.getByTestId('connect-inventory-risk')).toHaveCount(2);
    await expect(page.locator('[data-code=silent_loss]')).toContainText('perdus sans trace');
    await expect(page.locator('[data-code=tasks_over_partitions]')).toContainText('12');
  });

  test('a sink made by the real gesture that drops what it cannot read without a queue nor a log is a risk of the last readings, said as a phrase with its link', async ({ page }) => {
    await act(page, { kind: 'connector.create', connect: 'main', plugin: SINK, connector: 'e2e-silent-loss', settings: { topics: 'orders', file: '/tmp/e2e-out.txt', 'errors.tolerance': 'all' } }, 'rebut');
    await page.goto('/c/rebut/connect?health=main');
    // The collection reads the new connector on its next turn: the panel keeps reading until the risk is there.
    await expect(async () => {
      await page.reload();
      await page.getByTestId('connect-inventory-risks-toggle').click();
      await expect(page.locator('[data-testid=connect-inventory-risk][data-code=silent_loss]').filter({ hasText: 'perdus sans trace' }).first()).toBeVisible({ timeout: 3000 });
    }).toPass({ timeout: 120_000 });
    await expect(page.getByTestId('connect-inventory-risks')).toHaveAttribute('data-risks', /[1-9]/);
    await expect(page.getByTestId('connect-inventory-risks').getByRole('link', { name: /e2e-silent-loss/ })).toHaveAttribute('href', connectorHref('rebut', 'main', 'e2e-silent-loss'));
    await page.screenshot({ path: 'test-results/connect-suite/inventory.png' });
  });

  test('a configuration not read is "not verified" and counted apart, a silent list of risks says the topology is not read, the absent queue risk is the phrase of the sheet', async ({ page }) => {
    const items = [
      { role: 'config', topic: 'connect-main-config', defects: [{ code: 'config_unread' }] },
      { role: 'offsets', topic: 'connect-main-offsets', defects: [{ code: 'replication', value: 1 }] },
      { role: 'status', topic: 'connect-main-status', defects: [{ code: 'config_unread' }] },
    ];
    await serve(page, { ...body({ internal_topics: { found: true, items } }), risks: [{ connect: 'main', connector: 'sink-a', code: 'dlq_absent', values: { topic: 'dlq.never' } }] });
    await page.goto('/c/rebut/connect');
    await page.getByTestId('connect-health-open').first().click();
    const zone = page.getByTestId('connect-inventory-internal');
    await expect(zone).toHaveAttribute('data-defects', '1');
    await expect(zone).toContainText('1 défaut · 2 non vérifiés');
    await page.getByTestId('connect-inventory-risks-toggle').click();
    await expect(page.locator('[data-code=dlq_absent]')).toContainText('Koncierge ne peut pas choisir entre les deux');
    await expect(page.locator('[data-code=dlq_absent]')).not.toContainText('perdus');
    await serve(page, { ...body({ internal_topics: null }), risks: [], risks_judged: false });
    await page.goto('/c/rebut/connect');
    await page.getByTestId('connect-health-open').first().click();
    await expect(page.getByTestId('connect-inventory-risks')).toContainText('la topologie n’est pas lue');
  });

  test('a topology not read says "none known, not everything is judged", a topic not attached says why: no bare "none"', async ({ page }) => {
    await serve(page, { ...body({ internal_topics: null }), risks: [], risks_judged: false });
    await page.goto('/c/rebut/connect');
    await page.getByTestId('connect-health-open').first().click();
    await expect(page.getByTestId('connect-inventory-internal')).toContainText('pas encore lus');
    await expect(page.getByTestId('connect-inventory-risks')).toContainText('aucune connue : la topologie n’est pas lue');
    await expect(page.getByTestId('connect-inventory-risks')).not.toContainText('perdus');
    await page.getByTestId('connect-inventory-risks-toggle').click();
    await expect(page.getByTestId('connect-inventory-risks-none')).toContainText('jamais jugé');
    await serve(page, body({ internal_topics: { found: false, reason: 'ambiguous', items: [] } }));
    await page.goto('/c/rebut/connect');
    await page.getByTestId('connect-health-open').first().click();
    await expect(page.getByTestId('connect-inventory-internal')).toContainText('plusieurs triplets');
  });
});

test.describe('suite v32, parcours', () => {
  const connectHealth = (extra: Record<string, unknown> = {}, risks: unknown[] = []) => ({
    clusters: [
      {
        name: 'main', reachable: true, state: 'ok', at: Date.now(), unassigned_tasks: 0, delay_ms: 300_000, blocked: false, levels: [], levels_read: true,
        workers: [
          { id: 'connect-1:8083', tasks: { RUNNING: 4 }, connectors: 2, leader: true, health: 'healthy', held: [{ name: 'orders-source', tasks: { RUNNING: 4 }, instance: true }] },
          { id: 'connect-3:8083', tasks: { FAILED: 6 }, connectors: 1, health: 'healthy', suspect: { reason: 'all_failed', cause: 'plugin_missing', tasks: 6, since: Date.now() - 3_600_000 } },
        ],
        addresses: [{ url: 'http://connect-1:8083', state: 'healthy', at: Date.now() }], group: { name: 'connect-main', leader: 'connect-1:8083' },
        ...extra,
      },
    ],
    risks_judged: true,
    risks,
  });

  test('a problem of the panel (unusable worker) leads by "Voir les workers" to the workers of its Connect, the suspect one first said', async ({ page }) => {
    const item = { id: 'connect_worker_unusable:main/connect-3:8083', kind: 'connect_worker_unusable', severity: 'warn', subject: 'main/connect-3:8083', detail: 'all_failed:plugin_missing', counts: { failed_tasks: 6 }, focus: {}, items: [], total: 1 };
    await page.route('**/api/v1/clusters/rebut/issues*', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      await route.fulfill({ response: res, json: { ...body, items: [{ ...item, since: body.at - 3_600_000 }] } });
    });
    await page.route('**/api/**/connect-health', (r) => r.fulfill({ json: connectHealth() }));
    await page.goto(`/c/rebut?focus=${encodeURIComponent(item.id)}`);
    await expect(issue(page, 'connect_worker_unusable')).toHaveAttribute('aria-expanded', 'true');
    await page.getByTestId('issue-connect-link').click();
    await expect(page).toHaveURL(/health=main/);
    await expect(page.getByTestId('connect-health')).toBeVisible();
    await expect(page.getByTestId('connect-worker-suspect')).toBeVisible();
    await expect(page.getByTestId('connect-worker-reason')).toContainText('Plugin absent');
  });

  test('a cluster closed to actions shows the levels and the workers without a form nor a button', async ({ page }) => {
    await page.route('**/api/**/connect-health', (r) => r.fulfill({ json: connectHealth({ levels: [{ id: 1, logger: 'a.b.C', level: 'DEBUG', before: 'INFO', due_ms: Date.now() + 600_000, state: 'running', wait: 'closed' }] }) }));
    await page.route(/\/api\/v1\/clusters$/, async (r) => {
      const res = await r.fetch();
      const j = await res.json();
      const list = (Array.isArray(j) ? j : j.items ?? j.clusters).map((c: Record<string, unknown>) => ({ ...c, actions: false }));
      await r.fulfill({ response: res, json: Array.isArray(j) ? list : { ...j, ...(j.items ? { items: list } : { clusters: list }) } });
    });
    await page.goto('/c/rebut/connect?health=main');
    await expect(page.getByTestId('connect-log-line')).toHaveCount(1);
    await expect(page.getByTestId('connect-log-wait')).toContainText('fermé aux actions');
    await expect(page.getByTestId('connect-log-open')).toHaveCount(0);
    await expect(page.getByTestId('connect-log-revert')).toHaveCount(0);
    await expect(page.getByTestId('connect-worker')).toHaveCount(2);
  });

  test('in English: a mute Connect, a failed return and a risk not judged are phrases of the language', async ({ page }) => {
    await page.route('**/api/**/connect-health', (r) =>
      r.fulfill({ json: { ...connectHealth({ reachable: false, state: 'mute', at: Date.now() - 3_600_000, internal_topics: null, levels: [{ id: 1, logger: 'a.b.C', level: 'DEBUG', before: 'INFO', due_ms: Date.now() - 90_000_000, state: 'failed', failure_code: 'time_over', error: 'time over' }] }), risks_judged: false } }),
    );
    await page.goto('/c/rebut');
    // The language of the account, which the page applies over the localStorage; put back whatever the test ends on.
    await putLang(page, 'en');
    try {
      await page.goto('/c/rebut/connect?health=main');
      await expect(page.getByTestId('connect-health-silent')).toContainText('last successful reading');
      await expect(page.getByTestId('connect-log-failed')).toContainText('The return failed: more than 24 h after the due date');
      await expect(page.getByTestId('connect-inventory-risks')).toContainText('none known');
      await expect(page.getByTestId('connect-log-open')).toBeDisabled();
    } finally {
      await putLang(page, 'fr');
    }
  });
});

// The map of recurrences, on the history seeded by the simulator (`histoire`: fifteen days of the journal, so a short retention).
test.describe('récurrences', () => {
  const HISTORY = (connector: string, extra: Record<string, string> = {}) => connectorUrl('histoire', 'main', connector, 'history', { win: '15d', ...extra });

  test('the map reads the journal: cells with dates, a short retention said, a date opens the journal at that day', async ({ page }) => {
    await page.goto(HISTORY('audit-sink'));
    const block = page.getByTestId('connector-recurrence');
    await expect(block).toBeVisible();
    await expect(page.getByTestId('recurrence-map')).toBeVisible();
    await expect(page.getByTestId('recurrence-calendar')).toBeVisible();
    await expect(page.getByTestId('recurrence-short')).toContainText('jours');
    const cells = page.getByTestId('recurrence-cell');
    expect(await cells.count()).toBeGreaterThan(0);
    await cells.first().click();
    const dates = page.getByTestId('recurrence-dates');
    await expect(dates).toBeVisible();
    const n = Number(await dates.getAttribute('data-n'));
    expect(n).toBeGreaterThan(0);
    expect(await page.getByTestId('recurrence-date').count()).toBeLessThanOrEqual(20);
    await page.screenshot({ path: 'test-results/connect-suite/recurrence.png' });
    // A date over 12 h old opens the journal at its day (`at=`); a more recent one opens it at the present (no `at=`): the hour of the pass
    // must not decide, so the cells are walked until a date over 12 h old is found, and a recent one, when seen, is checked too.
    const pick = async (c: number) => {
      if ((await cells.nth(c).getAttribute('aria-pressed')) !== 'true') await cells.nth(c).click(); // a second click would unpick it
      await expect(cells.nth(c)).toHaveAttribute('aria-pressed', 'true');
      await expect(dates).toBeVisible();
    };
    const dateOf = async (i: number) => Number(await page.getByTestId('recurrence-date').nth(i).getAttribute('data-at'));
    let old: { cell: number; date: number } | null = null;
    let recent: { cell: number; date: number } | null = null;
    const cellCount = await cells.count();
    for (let c = 0; c < cellCount && !(old && recent); c++) {
      await pick(c);
      const k = await page.getByTestId('recurrence-date').count();
      for (let i = 0; i < k; i++) {
        const age = Date.now() - (await dateOf(i));
        if (age > 13 * 3_600_000 && !old) old = { cell: c, date: i };
        if (age < 11 * 3_600_000 && !recent) recent = { cell: c, date: i };
      }
    }
    expect(old, 'a date over 12 h old on the map').not.toBeNull();
    if (!recent) test.info().annotations.push({ type: 'not proved', description: 'no date under 11 h on the map: the branch "at the present" was not exercised' });
    for (const [found, atPresent] of [[old!, false], ...(recent ? [[recent, true] as const] : [])] as const) {
      await pick(found.cell);
      await page.getByTestId('recurrence-date').nth(found.date).click();
      await expectConnectorUrl(page, 'histoire', 'main', 'audit-sink', 'history');
      if (atPresent) await expect(page).not.toHaveURL(/at=\d+/);
      else await expect(page).toHaveURL(/at=\d+/);
      await expect(page.getByTestId('connector-recurrence')).toBeVisible();
    }
  });

  test('the days before the journal are hatched "outside the journal", never counted as "no failure"', async ({ page }) => {
    await page.goto(HISTORY('audit-sink'));
    await expect(page.getByTestId('recurrence-calendar')).toBeVisible();
    const off = page.locator('[data-testid=recurrence-day][data-off=true]');
    expect(await off.count()).toBeGreaterThan(0);
    await expect(off.first()).toHaveAttribute('title', /hors journal/);
    expect(await page.locator('[data-testid=recurrence-day][data-off=false]').count()).toBeGreaterThan(0);
  });

  test('a zone the browser does not know ("Local") does not break the history: the map is drawn in the zone of the browser', async ({ page }) => {
    await page.route('**/recurrence', async (r) => {
      const res = await r.fetch();
      await r.fulfill({ response: res, json: { ...(await res.json()), zone: 'Local' } });
    });
    await page.goto(HISTORY('warehouse-sink'));
    await expect(page.getByTestId('recurrence-map')).toBeVisible();
    await expect(page.getByTestId('recurrence-calendar')).toBeVisible();
    await expect(page.getByTestId('connector-history')).toBeVisible();
  });

  // The answer of the server, with one cell added (the map of this history has none) and the habit it gives.
  const withCell = (page: Page, habit: boolean) =>
    page.route('**/recurrence', async (r) => {
      const res = await r.fetch();
      const j = await res.json();
      const at = Date.now() - 20 * 86_400_000;
      await r.fulfill({ response: res, json: { ...j, zone: 'UTC', cells: [{ day: 1, hour: 9, n: 3, weeks: 3, at: [at, at - 7 * 86_400_000, at - 14 * 86_400_000], more: 0 }], strongest: habit ? { day: 1, hour: 9 } : null } });
    });

  test('a date opens the journal at its day: the card stays, the cell stays picked, the filter of the journal is "all"', async ({ page }) => {
    await withCell(page, true);
    await page.goto(HISTORY('warehouse-sink', { activity: 'journal' }));
    await page.getByTestId('journal-filter-fail').click();
    await expect(page.getByTestId('journal-filter-fail')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('recurrence-cell').first().click();
    await page.getByTestId('recurrence-date').first().click();
    await expect(page).toHaveURL(/at=\d+/);
    await expect(page.getByTestId('recurrence-dates')).toBeVisible();
    await expect(page.getByTestId('recurrence-cell').first()).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('journal-filter-all')).toHaveAttribute('aria-pressed', 'true');
  });

  test('"not yet a habit" is said only when the map has no strongest cell', async ({ page }) => {
    await withCell(page, true);
    await page.goto(HISTORY('warehouse-sink'));
    await expect(page.getByTestId('recurrence-sentence')).toContainText('lundi');
    await expect(page.getByTestId('recurrence-short')).toHaveCount(0);
  });

  test('a failed read of the map is said', async ({ page }) => {
    await page.route('**/recurrence', (r) => r.fulfill({ status: 500, json: { error: 'boom' } }));
    await page.goto(HISTORY('warehouse-sink'));
    await expect(page.getByTestId('recurrence-error')).toBeVisible();
  });
});
