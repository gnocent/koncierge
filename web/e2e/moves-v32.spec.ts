import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { topicAct } from './donnees-helpers';
import { tableView, jobView, problems } from './physique-helpers';
import { view } from './frame-helpers';

// v32, lot F1c: the reassignments to the end. One block per part; the answers that the simulator cannot give are set by the page.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const url = '/api/v1/clusters/atelier';

const job = (state: string, reason: string, counts: Record<string, number>) => ({
  id: 7,
  cluster: 'atelier',
  kind: 'placement.move',
  target: 'orders',
  actor: 'admin',
  state,
  reason,
  rate: 1048576,
  brokers: [],
  created: Date.now(),
  updated: Date.now(),
  counts,
  bytes: { done: 1024 },
});
const item = (partition: number, error?: string) => ({ topic: 'orders', partition, before: [1, 2, 3], after: [4, 2, 3], bytes: 1024, state: error ? 'failed' : 'done', ...(error ? { error } : {}) });

async function serve(page: Page, shown: ReturnType<typeof job>, failures: { error: string; n: number }[], items: ReturnType<typeof item>[]) {
  const asked: string[] = [];
  await page.route(new RegExp(`${url}/moves(\\?|$)`), (r) => r.fulfill({ json: { items: [shown] } }));
  await page.route(`**${url}/moves/7*`, (r) => {
    const u = new URL(r.request().url());
    asked.push(u.search);
    const only = u.searchParams.get('error');
    r.fulfill({ json: { job: shown, failures, items: only ? items.filter((i) => i.error === only) : items } });
  });
  return asked;
}

/** What others left is chosen in a panel, opened from the column of the screen. */
async function firstChoose(page: Page) {
  // Another button when a job runs on the cluster, which the server of the specs may hold at any time.
  await secondChoose(page);
  await expect(page.getByTestId('moves-outside')).toBeVisible();
}

test('refus: a job that ended with failures says them by reason, the original text folded, a click filters the list', async ({ page }) => {
  const long = 'kafka:INVALID_REPLICA_ASSIGNMENT: The manual partition assignment includes broker 12, but no such broker is registered.';
  const items = [item(0, long), item(1, long), item(2, 'replicas_differ'), item(3, 'topic_gone'), item(4)];
  const asked = await serve(
    page,
    job('done', '', { done: 1, failed: 4 }),
    [
      { error: long, n: 2 },
      { error: 'replicas_differ', n: 1 },
      { error: 'topic_gone', n: 1 },
    ],
    items,
  );
  await page.goto('/c/atelier/moves?job=7&view=table');
  await jobView(page, 'items');
  const groups = page.getByTestId('move-failure');
  await expect(page.getByTestId('move-failures')).toContainText('4 partitions en échec');
  await expect(groups).toHaveCount(3);
  await expect(groups.first()).toContainText('Kafka a refusé les réplicas demandées');
  await expect(groups.first().locator('details pre')).toHaveText('INVALID_REPLICA_ASSIGNMENT: The manual partition assignment includes broker 12, but no such broker is registered.');
  await expect(groups.first().locator('details')).not.toHaveAttribute('open', '');
  await expect(groups.nth(1)).toContainText('Les réplicas ne sont pas ceux du plan');
  await expect(groups.nth(1).locator('details')).toHaveCount(0);

  // A click keeps the partitions of that reason; a second one lets them all back.
  await groups.first().getByTestId('move-failure-pick').click();
  await expect(page).toHaveURL(/state=failed/);
  await expect(page).toHaveURL(/error=kafka/);
  await jobView(page, 'items');
  await expect(page.getByTestId('move-item')).toHaveCount(2);
  expect(asked.some((q) => q.includes('error=kafka'))).toBe(true);
  await groups.first().getByTestId('move-failure-pick').click();
  await expect(page.getByTestId('move-item')).toHaveCount(5);
  await expect(page).not.toHaveURL(/error=/);

  // A partition says its error in words, with the text of the broker folded in the same element.
  const first = page.getByTestId('move-item-error').first();
  await expect(first).toContainText('Kafka a refusé les réplicas demandées');
  await expect(first.locator('details pre')).toContainText('no such broker is registered');
});

test('refus: the last error of a running job, known code, unknown code, and a text without a code kept as it is', async ({ page }) => {
  let shown = job('running', 'kafka:NOT_CONTROLLER: This is not the correct controller for this cluster.', { pending: 3 });
  await page.route(new RegExp(`${url}/moves(\\?|$)`), (r) => r.fulfill({ json: { items: [shown] } }));
  await page.route(`**${url}/moves/7*`, (r) => r.fulfill({ json: { job: shown, items: [] } }));
  await page.goto('/c/atelier/moves');
  const why = page.getByTestId('move-reason');
  await expect(why).toContainText('Dernière erreur, réessayée à chaque tour : le contrôleur vient de changer');
  await expect(why.locator('details pre')).toHaveText('NOT_CONTROLLER: This is not the correct controller for this cluster.');

  shown = job('running', 'kafka:SOMETHING_NEW: odd', { pending: 3 });
  await page.reload();
  await expect(why).toContainText('Kafka a refusé pour une raison que Koncierge ne sait pas traduire.');
  await expect(why.locator('details pre')).toHaveText('SOMETHING_NEW: odd');

  shown = job('running', 'dial tcp 10.0.0.1:9092: connection refused', { pending: 3 });
  await page.reload();
  await expect(why).toContainText('dial tcp 10.0.0.1:9092: connection refused');
  await expect(why.locator('details')).toHaveCount(0);

  // A pause for a refusal of the older form, `CODE: text`.
  shown = job('paused', 'INVALID_REPLICA_ASSIGNMENT: old row', { pending: 3 });
  await page.reload();
  await expect(why).toContainText('En pause : Kafka a refusé les réplicas demandées');
});

const named = (topic: string, from: number, n: number) => Array.from({ length: n }, (_, i) => ({ topic, partition: from + i }));

test('refus groupés: a refused plan lists every reason with its count and names, one export, the change of factor in words', async ({ page }) => {
  const plan = {
    kind: 'placement.move',
    target: 'orders',
    destructive: false,
    reversible: false,
    blockers: [
      { code: 'plan_refused', detail: '47: payments.ledger/12 no_broker_keeps_the_rule' },
      { code: 'rf_change', detail: '2' },
    ],
    warnings: [],
    after: {
      partitions: 0,
      bytes: 0,
      brokers: [],
      moves: [],
      refused: [
        { reason: 'no_broker_keeps_the_rule', n: 41, partitions: named('payments.ledger', 12, 20) },
        { reason: 'fewer_brokers_than_replicas', n: 6, partitions: named('audit.trail', 0, 6) },
      ],
    },
    fingerprint: 'x',
  };
  await page.route(`**${url}/actions/plan`, (r) => r.fulfill({ json: plan }));
  await page.goto('/c/atelier/t/orders?tab=placement');
  await topicAct(page, 'topic-reassign-action');
  // Every holder leaves but the first, which is the only one that may receive.
  await expect(page.getByTestId('source-picker')).toBeVisible();
  const holders = await page.locator('[data-testid^="from-broker-"]:not([disabled])').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid') ?? ''));
  for (const id of holders.slice(1)) await page.getByTestId(id).click();
  await page.getByTestId('pick-none').click();
  await page.getByTestId(`pick-broker-${holders[0].replace('from-broker-', '')}`).click();
  await page.getByTestId('action-preview-button').click();

  const groups = page.getByTestId('plan-refusal');
  await expect(groups).toHaveCount(2);
  await expect(groups.first()).toContainText('Les copies d’une partition restent aussi réparties entre racks et machines');
  await expect(groups.first()).toContainText('41');
  await expect(groups.first().getByTestId('plan-refusal-names')).toHaveText('payments.ledger/12, payments.ledger/13, payments.ledger/14 et 38 autres');
  await expect(groups.nth(1)).toContainText('Il y a moins de brokers que de copies à placer');
  await expect(groups.nth(1).getByTestId('plan-refusal-names')).toHaveText('audit.trail/0, audit.trail/1, audit.trail/2 et 3 autres');
  await page.getByTestId('plan-refusals-export').getByRole('button').first().click();
  await expect(page.getByTestId('plan-refusals-export')).toContainText('Exporter les 47 refus (CSV, JSON)');
  await expect(page.getByTestId('plan-refusals-export')).toContainText('26 sur 47');
  // The line of the blocker stays above, and the change of factor says how many partitions.
  await expect(page.getByTestId('action-blocker-plan_refused')).toContainText('Plan refusé : 47 partitions n’ont pas de place');
  await expect(page.getByTestId('action-blocker-rf_change')).toContainText('changerait le nombre de copies de 2 partitions');
});

test('refus: a lot that Kafka refused part of reads in words in the journal, one sentence per code', async ({ page }) => {
  const entry = {
    id: 501,
    ts: Date.now(),
    actor: 'admin',
    action: 'move.lot',
    target: '7',
    details: {
      sent: ['orders/0', 'orders/1', 'orders/2'],
      refusals: [
        { code: 'INVALID_REPLICA_ASSIGNMENT', text: 'broker 12 is not registered', n: 2 },
        { code: 'NOT_CONTROLLER', text: 'not the controller', n: 1 },
      ],
    },
  };
  await page.route('**/api/v1/audit*', (r) => r.fulfill({ json: [entry] }));
  await page.goto('/c/atelier/journal');
  await view(page, 'audit-view-table');
  const line = page.locator('[data-id="501"]');
  await expect(line).toContainText('3 partitions');
  await expect(line).toContainText('2 refusées : Kafka a refusé les réplicas demandées');
  await expect(line).toContainText('1 refusée : le contrôleur vient de changer');
});

test('aperçu validé: accepted in a line, refused by the cluster, not validated, the right missing', async ({ page }) => {
  const base = { kind: 'placement.move', target: 'orders', destructive: false, reversible: false, warnings: [] as unknown[], after: { partitions: 1, bytes: 0, brokers: [], moves: [] }, fingerprint: 'x' };
  let plan: Record<string, unknown> = { ...base, blockers: [], validated: { at: new Date(2026, 10, 29, 14, 21).toISOString(), throttle: { brokers: 6, topics: 46 }, alter: true, not: ['move'] } };
  await page.route(`**${url}/actions/plan`, (r) => r.fulfill({ json: plan }));
  await page.goto('/c/atelier/t/orders?tab=placement');
  await topicAct(page, 'topic-reassign-action');
  await expect(page.getByTestId('source-picker')).toBeVisible();
  const holders = await page.locator('[data-testid^="from-broker-"]:not([disabled])').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid') ?? ''));
  for (const id of holders.slice(1)) await page.getByTestId(id).click();
  await page.getByTestId('pick-none').click();
  await page.getByTestId(`pick-broker-${holders[0].replace('from-broker-', '')}`).click();
  const preview = page.getByTestId('action-preview-button');

  await preview.click();
  const ok = page.getByTestId('plan-validated');
  await expect(ok).toContainText('Validé par le cluster, sans rien écrire');
  await expect(ok).toContainText('14:21');
  await expect(page.getByTestId('plan-validated-throttle')).toHaveText('throttle du premier lot : 6 brokers et 46 topics, acceptés');
  await expect(page.getByTestId('plan-validated-alter')).toContainText('droit présent (Alter sur le cluster)');

  plan = { ...base, blockers: [{ code: 'cluster_would_refuse', reason: 'throttle_topics', detail: 'POLICY_VIOLATION: rate of at least 20971520', names: ['payments.ledger', 'payments.refunds', 'payments.fx'] }] };
  await preview.click();
  await expect(page.getByTestId('action-blocker-cluster_would_refuse')).toContainText('sa politique refuse le throttle de 3 topics');
  await expect(page.getByTestId('plan-would-names')).toContainText('payments.ledger, payments.refunds, payments.fx');
  await expect(page.getByTestId('plan-would-refuse').locator('details pre')).toHaveText('POLICY_VIOLATION: rate of at least 20971520');
  await expect(page.getByTestId('plan-validated')).toHaveCount(0);

  plan = { ...base, blockers: [], warnings: [{ code: 'not_validated', detail: 'broker 7: context deadline exceeded' }] };
  await preview.click();
  await expect(page.getByTestId('action-warning-not_validated')).toContainText('Ce plan n’a pas pu être validé par le cluster');
  await expect(page.getByTestId('action-warning-not_validated')).not.toContainText('deadline');
  await expect(page.getByTestId('plan-validated')).toHaveCount(0);

  // Judged in part: no green light, the title says what the cluster could not judge.
  plan = { ...base, blockers: [], warnings: [{ code: 'not_validated', detail: 'x' }], validated: { at: new Date(2026, 10, 29, 14, 21).toISOString(), alter: true, not: ['move'], unjudged: ['throttle'] } };
  await preview.click();
  await expect(page.getByTestId('plan-validated')).toHaveAttribute('data-partial', 'true');
  await expect(page.getByTestId('plan-validated')).toContainText('Validé en partie seulement');
  await expect(page.getByTestId('plan-validated')).not.toContainText('Validé par le cluster');

  plan = { ...base, blockers: [{ code: 'cluster_would_refuse', reason: 'alter' }] };
  await preview.click();
  await expect(page.getByTestId('action-blocker-cluster_would_refuse')).toContainText('n’a pas le droit Alter sur le cluster');
  await expect(page.getByTestId('plan-would-rights')).toHaveCount(0);
});

const outside = (extra: Record<string, unknown> = {}) => ({
  moves_at: Date.now(),
  move_partitions: 3,
  move_topics: 2,
  moves: [
    { topic: 'orders', partitions: 2, parts: [{ partition: 0, adding: [4], removing: [3], to: [1, 2, 4] }, { partition: 1, adding: [4], to: [1, 2, 4] }] },
    { topic: 'payments.events', partitions: 1, parts: [{ partition: 5, adding: [5], to: [1, 2, 5] }] },
  ],
  throttle_at: Date.now(),
  throttle_topics: 2,
  throttle_replicas: 7,
  topics: [
    { topic: 'orders', leader: '0:1,1:2', follower: '0:1', replicas: 6 },
    { topic: 'billing', star: true, leader: '*', replicas: 120, job: 4 },
  ],
  brokers: [{ id: 1, leader: 10485760, follower: 10485760 }, { id: 2, leader: 10485760 }],
  ...extra,
});

test('hors de Koncierge: moves and throttles with their dates, boxes ticked, the star said, the job that left a throttle linked', async ({ page }) => {
  await page.route(`**${url}/moves/outside*`, (r) => r.fulfill({ json: outside() }));
  await page.goto('/c/atelier/moves');
  await firstChoose(page);
  const panel = page.getByTestId('moves-outside');
  await expect(panel).toContainText('Hors de Koncierge');
  await expect(page.getByTestId('outside-summary')).toContainText('3 partitions bougent');
  await expect(page.getByTestId('outside-summary')).toContainText('2 brokers et 2 topics bridés');
  await expect(page.getByTestId('outside-move')).toHaveCount(2);
  await expect(page.getByTestId('outside-broker')).toHaveCount(2);
  await expect(panel.locator('input[type=checkbox]')).toHaveCount(6);
  await expect(page.getByTestId('outside-chosen-moves')).toContainText('3 partitions choisies sur 3');
  await expect(page.getByTestId('outside-topic').nth(1)).toContainText('toutes (valeur *) : 120 réplicas');
  await expect(page.getByTestId('outside-left')).toContainText('Travail n° 4');
  await page.getByTestId('outside-move').first().locator('input').uncheck();
  await expect(page.getByTestId('outside-chosen-moves')).toContainText('1 partition choisie sur 3');
});

test('hors de Koncierge: nothing outside shows no panel, an old reading is said', async ({ page }) => {
  await page.route(`**${url}/moves/outside*`, (r) => r.fulfill({ json: outside({ move_partitions: 0, move_topics: 0, moves: [], throttle_topics: 0, topics: [], brokers: [] }) }));
  await page.goto('/c/atelier/moves');
  await expect(page.getByTestId('moves-empty').or(page.getByTestId('moves-indicators')).first()).toBeVisible();
  await expect(page.getByTestId('moves-outside')).toHaveCount(0);
  await expect(page.getByTestId('moves-outside-choose')).toHaveCount(0);
  await page.unroute(`**${url}/moves/outside*`);
  await page.route(`**${url}/moves/outside*`, (r) => r.fulfill({ json: outside({ moves_at: Date.now() - 20 * 60_000 }) }));
  await page.goto('/c/atelier/moves');
  await expect(page.getByTestId('moves-outside-stale').first()).toContainText('dernière lecture à');
  await firstChoose(page);
  await expect(page.getByTestId('outside-silent')).toContainText('Plus de lecture du cluster depuis');
});

test('annuler: the reassignment of the fleet is previewed on the cluster, the button waits for the cluster typed, nothing is launched', async ({ page }) => {
  const writes: string[] = [];
  page.on('request', (r) => {
    if (r.method() === 'POST' && r.url().includes('/clusters/flotte/')) writes.push(r.url());
  });
  await page.goto('/c/flotte/moves');
  await firstChoose(page);
  await page.getByTestId('outside-cancel').click();
  const form = page.getByTestId('outside-cancel-form');
  await expect(form).toContainText('Annuler des réassignations hors de Koncierge');
  await expect(page.getByTestId('plan-cancel-sum')).toContainText('reviennent à leurs réplicas d’avant');
  await expect(page.getByTestId('plan-cancel-topic').first()).toBeVisible();
  await expect(page.getByTestId('plan-cancel-example')).toContainText('partition');
  // Each topic shows its bar of bytes, or says the size is unknown: never a bar made up.
  await expect(page.getByTestId('plan-cancel-bar').or(page.getByTestId('plan-cancel-nosize')).first()).toBeVisible();
  await expect(form.getByRole('button', { name: 'Annuler les réassignations' })).toBeDisabled();
  expect(writes.every((u) => u.includes('/actions/plan'))).toBe(true);
});

// What the server gives back of a cancel is said as it is: partial, unknown, and a missing status is never read as a success.
for (const [name, result, status, text] of [
  ['partial', { status: 'partial', cancelled: 1, skipped: 0, refused: [{ code: 'NO_REASSIGNMENT_IN_PROGRESS', n: 1, objects: ['orders/0'] }], unknown: 0, not_sent: 0 }, 'partial', 'refusées par Kafka'],
  ['unknown', { status: 'unknown', cancelled: 0, skipped: 0, refused: [], unknown: 1, not_sent: 0, error: 'cut' }, 'unknown', 'sans réponse'],
  ['no status', { cancelled: 1 }, 'unknown', 'sans réponse'],
] as const) {
  test(`annuler: the result "${name}" is said in words`, async ({ page }) => {
    await page.route('**/api/v1/clusters/flotte/actions/execute', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ result }) }));
    await page.goto('/c/flotte/moves');
    await firstChoose(page);
    await page.getByTestId('outside-cancel').click();
    await expect(page.getByTestId('plan-cancel-sum')).toBeVisible();
    await page.getByTestId('action-typed').fill('flotte');
    await page.getByTestId('action-confirm').click();
    const res = page.getByTestId('outside-cancel-result');
    await expect(res).toHaveAttribute('data-status', status);
    await expect(res).toContainText(text);
    await expect(res).not.toContainText('réassignations annulées.');
  });
}

// A refusal is said for the gesture and its object: no replicas asked by a cancel, AlterConfigs and not Alter for a throttle.
test('annuler: the refusals are worded for the gesture', async ({ page }) => {
  const route = (result: unknown) => page.route('**/api/v1/clusters/flotte/actions/execute', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ result }) }));
  await route({ status: 'partial', cancelled: 1, skipped: 0, refused: [{ code: 'INVALID_REPLICA_ASSIGNMENT', n: 1, objects: ['orders/0'] }], unknown: 0, not_sent: 0 });
  await page.goto('/c/flotte/moves');
  await firstChoose(page);
  await page.getByTestId('outside-cancel').click();
  await expect(page.getByTestId('plan-cancel-sum')).toBeVisible();
  await page.getByTestId('action-typed').fill('flotte');
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('outside-cancel-refused')).toContainText('annulation');
  await expect(page.getByTestId('outside-cancel-refused')).not.toContainText('réplicas demandées');
});

// What others left is told by the drawing and the column: the gestures are in the panel that the button opens, whichever of the three it is
// (nothing of Koncierge runs: moves, or throttles kept; a job runs: the line beside it).
const secondChoose = (page: Page, timeout?: number) =>
  page.getByTestId('moves-outside-choose').or(page.getByTestId('moves-throttle-choose')).or(page.getByTestId('moves-beside-see')).first().click({ timeout });

// A launch that Kafka was not asked for is said in French at the panel and in the journal, with nothing made up: the reassignments are
// cancelled behind the form (the same body, by the API), so that the launch finds nothing left to cancel. It runs on `annule`, a cluster of its
// own: the reassignments it cancels for real are those of no other spec (`flotte` keeps its).
test('annuler: a launch with nothing left to cancel is refused, said in words at the panel, nothing sent', async ({ page }) => {
  test.setTimeout(180_000);
  let body: Record<string, unknown> | undefined;
  await page.route('**/api/v1/clusters/annule/actions/plan', (r) => {
    body = r.request().postDataJSON();
    return r.continue();
  });
  await page.goto('/c/annule/moves');
  await secondChoose(page);
  await page.getByTestId('outside-cancel').click();
  await expect(page.getByTestId('plan-cancel-sum')).toBeVisible();
  expect(body?.kind).toBe('placement.cancel');
  await act(page, body!, 'annule');
  await page.getByTestId('action-typed').fill('annule');
  await page.getByTestId('action-confirm').click();
  const stale = page.getByTestId('action-stale');
  await expect(stale).toHaveAttribute('data-kind', 'blocked');
  await expect(stale).toContainText('Rien n’a été envoyé à Kafka');
  await expect(page.getByTestId('action-preview')).toContainText('rien à annuler');
  await expect(page.getByTestId('action-error')).toHaveCount(0);
  // Nothing was sent, so nothing is written down as a failed cancel by this launch.
  // The journal is read from its API: the cancel of the API is there before zero is counted (an empty list proves nothing), and none of the
  // entries of this cluster is a failed cancel.
  const entries = async () => (await (await page.request.get('/api/v1/audit?cluster=annule&limit=200')).json()) as { action: string; failed?: boolean; details?: { state?: string } }[] | null;
  await expect.poll(async () => ((await entries()) ?? []).filter((e) => e.action === 'action.placement.cancel').length, { timeout: 30_000 }).toBeGreaterThan(0);
  expect(((await entries()) ?? []).filter((e) => e.action === 'action.placement.cancel' && (e.failed || e.details?.state === 'failed'))).toHaveLength(0);
});

test('retirer: a refusal of the rights speaks of AlterConfigs, not of Alter', async ({ page }) => {
  await page.route('**/api/v1/clusters/flotte/actions/execute', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ result: { status: 'partial', removed: 0, skipped: 0, refused: [{ code: 'CLUSTER_AUTHORIZATION_FAILED', n: 1, objects: ['broker 1'] }], unknown: 0, not_sent: 0 } }) }));
  await page.goto('/c/flotte/moves');
  await secondChoose(page);
  await page.getByTestId('outside-unthrottle').click();
  await expect(page.getByTestId('plan-unthrottle')).toBeVisible();
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('outside-unthrottle-refused')).toContainText('AlterConfigs');
});

// retirer: the removal of throttles is previewed on the cluster (nothing is written); on the atelier it is run for real.
test('retirer: the throttles of the fleet are previewed on the cluster, nothing is written, the copies still under way are said', async ({ page }) => {
  const writes: string[] = [];
  page.on('request', (r) => {
    if (r.method() === 'POST' && r.url().includes('/clusters/flotte/')) writes.push(r.url());
  });
  await page.goto('/c/flotte/moves');
  await secondChoose(page);
  await expect(page.getByTestId('outside-throttles')).toBeVisible();
  await page.getByTestId('outside-unthrottle').click();
  const form = page.getByTestId('outside-unthrottle-form');
  await expect(form.getByTestId('plan-unthrottle')).toContainText('ne seront plus bridés');
  await expect(form.getByTestId('plan-unthrottle-broker').first()).toContainText('aucun');
  await expect(form.getByTestId('action-warning-unthrottle_moving')).toContainText('encore en copie');
  await expect(form.getByRole('button', { name: 'Retirer les throttles' })).toBeEnabled();
  expect(writes.every((u) => u.includes('/actions/plan'))).toBe(true);
});

test('retirer: a list of throttled replicas of the preset topics30 is previewed, nothing is written', async ({ page }) => {
  const writes: string[] = [];
  page.on('request', (r) => {
    if (r.method() === 'POST' && r.url().includes('/clusters/topics30/')) writes.push(r.url());
  });
  await page.goto('/c/topics30/moves');
  await secondChoose(page, 15_000).catch(() => {});
  const open = page.getByTestId('outside-unthrottle');
  if (!(await open.isVisible({ timeout: 15_000 }).catch(() => false))) test.skip(true, 'no throttle outside on topics30');
  await open.click();
  await expect(page.getByTestId('outside-unthrottle-form').getByTestId('plan-unthrottle')).toBeVisible();
  expect(writes.every((u) => u.includes('/actions/plan'))).toBe(true);
});

test('retirer: a throttle set by the API on the atelier is removed by the gesture and read back as gone', async ({ page }) => {
  await act(page, { kind: 'topic.config', topic: 'orders', config: { 'leader.replication.throttled.replicas': '*' } });
  await expect(async () => {
    await page.goto('/c/atelier/moves');
    await secondChoose(page, 4_000);
    await expect(page.getByTestId('outside-topic').filter({ hasText: 'orders' }).first()).toBeVisible({ timeout: 4_000 });
  }).toPass({ timeout: 90_000 });
  // Only the topic stays ticked.
  for (const box of await page.getByTestId('outside-broker').locator('input').all()) await box.uncheck();
  await page.getByTestId('outside-unthrottle').click();
  const form = page.getByTestId('outside-unthrottle-form');
  await expect(form.getByTestId('plan-unthrottle-topic').first()).toContainText('orders');
  await form.getByRole('button', { name: 'Retirer les throttles' }).click();
  const res = page.getByTestId('outside-unthrottle-result');
  await expect(res).toHaveAttribute('data-status', 'done');
  await expect(res).toContainText('throttles retirés');
});

test('relancer: a job that ended with failures offers the retry, its plan asks the job number, the throttle of the job is the default', async ({ page }) => {
  const shown = job('done', '', { done: 1, failed: 2 });
  await serve(page, shown, [{ error: 'replicas_differ', n: 2 }], [item(0, 'replicas_differ'), item(1, 'replicas_differ'), item(2)]);
  const plans: Record<string, unknown>[] = [];
  const plan = {
    kind: 'placement.retry',
    target: 'job:7',
    destructive: true,
    confirm: '7',
    reversible: true,
    blockers: [],
    warnings: [{ code: 'retry_already', detail: '1' }, { code: 'retry_changed', detail: '1' }],
    after: { partitions: 1, bytes: 1024, brokers: [], moves: [] },
    fingerprint: 'x',
  };
  await page.route(`**${url}/actions/plan`, (r) => {
    plans.push(r.request().postDataJSON());
    r.fulfill({ json: plan });
  });
  await page.goto('/c/atelier/moves?job=7');
  await page.getByTestId('move-retry').click();
  await expect(page.getByTestId('placement-help')).toContainText('seulement les partitions');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-preview')).toContainText('déjà à la place voulue');
  await expect(page.getByTestId('action-preview')).toContainText('ont changé depuis ce travail');
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
  await page.getByTestId('action-typed').fill('7');
  await expect(page.getByTestId('action-confirm')).toBeEnabled();
  expect(plans).toHaveLength(1);
  expect(plans[0]).toMatchObject({ kind: 'placement.retry', job: 7, rate: 1048576 });
});

test('relancer: no button on a job without failure, on a running job, nor on an election of leaders', async ({ page }) => {
  for (const shown of [job('done', '', { done: 3 }), job('running', '', { moving: 1, failed: 1 }), { ...job('done', '', { done: 1, failed: 1 }), kind: 'placement.leaders' }]) {
    await serve(page, shown, [], []);
    await page.goto('/c/atelier/moves?job=7');
    await expect(page.getByTestId('move-job')).toBeVisible();
    await expect(page.getByTestId('move-retry')).toHaveCount(0);
    await page.unrouteAll({ behavior: 'ignoreErrors' });
  }
});

test('raccourcis: the two lines of the home carry a link to the reassignments', async ({ page }) => {
  await page.route(`**${url}/issues*`, async (r) => {
    const res = await r.fetch();
    const body = await res.json();
    body.operations = [{ kind: 'reassignment', partitions: 14 }, { kind: 'throttle', rate: 10485760, brokers: [3, 7] }];
    await r.fulfill({ response: res, json: body });
  });
  await page.goto('/c/atelier');
  await problems(page);
  const links = page.getByTestId('issue-op-link');
  await expect(links).toHaveCount(2);
  await expect(links.first()).toHaveAttribute('href', /\/c\/atelier\/moves/);
  await links.first().click();
  await expect(page).toHaveURL(/\/c\/atelier\/moves/);
});

test('raccourcis: a plan of the assistant opens the form of the cancel and of the removal, filled', async ({ page }) => {
  await page.route(`**${url}/moves/outside*`, (r) => r.fulfill({ json: outside() }));
  const plans: Record<string, unknown> = {
    c1: { cluster: 'atelier', kind: 'placement.cancel', body: { kind: 'placement.cancel', reassigned: [{ topic: 'orders', parts: [{ partition: 0, to: [1, 2, 3] }] }] } },
    u1: { cluster: 'atelier', kind: 'placement.unthrottle', body: { kind: 'placement.unthrottle', topics: ['orders'], brokers: [1] } },
  };
  await page.route('**/assistant/plans/*', (r) => r.fulfill({ json: plans[r.request().url().split('/').pop() ?? ''] }));
  await page.goto('/c/atelier/moves?plan=c1');
  await expect(page.getByTestId('outside-cancel-form')).toBeVisible();
  await expect(page).not.toHaveURL(/plan=/);
  await page.goto('/c/atelier/moves?plan=u1');
  await expect(page.getByTestId('outside-unthrottle-form')).toBeVisible();
});

// Only what the panel shows and ticks is written: 300 topics outside, 20 shown, 19 unticked: one topic goes to the plan.
test('annuler: only the topics shown and ticked are sent, not the 300 of the full reading', async ({ page }) => {
  const mk = (n: number) => Array.from({ length: n }, (_, i) => ({ topic: `bulk-${String(i).padStart(3, '0')}`, partitions: 1, parts: [{ partition: 0, adding: [4], to: [1, 2, 4] }] }));
  await page.route(`**${url}/moves/outside*`, (r) => {
    const all = new URL(r.request().url()).searchParams.get('all') === '1';
    r.fulfill({ json: outside({ move_partitions: 300, move_topics: 300, moves: mk(all ? 300 : 20), throttle_topics: 0, topics: [], brokers: [] }) });
  });
  const sent: string[] = [];
  await page.route(`**${url}/actions/plan`, (r) => {
    sent.push(r.request().postData() ?? '');
    r.fulfill({ status: 400, contentType: 'application/json', body: JSON.stringify({ error: 'stop' }) });
  });
  await page.goto('/c/atelier/moves');
  await secondChoose(page);
  const rows = page.getByTestId('outside-move');
  await expect(rows).toHaveCount(20);
  for (let i = 1; i < 20; i++) await rows.nth(i).locator('input').uncheck();
  await page.getByTestId('outside-cancel').click();
  await expect.poll(() => sent.length).toBe(1);
  const body = JSON.parse(sent[0]);
  expect(body.reassigned.map((m: { topic: string }) => m.topic)).toEqual(['bulk-000']);
});

test('hors de Koncierge: a failed reading is said, not read as nothing outside; a ?plan= opens the panel even with nothing outside', async ({ page }) => {
  await page.route(`**${url}/moves/outside*`, (r) => r.fulfill({ status: 500, contentType: 'application/json', body: JSON.stringify({ error: 'lecture impossible' }) }));
  await page.goto('/c/atelier/moves');
  await expect(page.getByTestId('outside-failed')).toContainText('La lecture de ce qui reste hors de Koncierge a échoué');
  await expect(page.getByTestId('outside-failed')).toContainText('lecture impossible');
  await page.unroute(`**${url}/moves/outside*`);
  await page.route(`**${url}/moves/outside*`, (r) => r.fulfill({ json: outside({ move_partitions: 0, move_topics: 0, moves: [], throttle_topics: 0, topics: [], brokers: [] }) }));
  await page.route('**/assistant/plans/*', (r) =>
    r.fulfill({ json: { cluster: 'atelier', kind: 'placement.cancel', body: { kind: 'placement.cancel', reassigned: [{ topic: 'orders', parts: [{ partition: 0, to: [1, 2, 3] }] }] } } }),
  );
  await page.goto('/c/atelier/moves?plan=c1');
  await expect(page.getByTestId('moves-outside')).toBeVisible();
  await expect(page.getByTestId('outside-cancel-form')).toBeVisible();
});

// A job of elections that succeeded is counted with them in the list (its `counts` only hold the failed ones), and the line says one in the singular.
test('élections: the list counts the elections done, the line of the job says « 1 échouée » in the singular', async ({ page }) => {
  const shown = { ...job('done', '', { failed: 1 }), kind: 'placement.leaders', elections: { done: 2, failed: 1 } };
  await serve(page, shown, [], []);
  await page.goto('/c/atelier/moves?by=past');
  await tableView(page, 'moves');
  const row = page.getByTestId('move-row-7');
  await expect(row).toContainText('2 sur 3');
  await expect(row).not.toContainText('0 sur 0');
  await expect(page.getByTestId('move-elections')).toHaveText('Élections seules : 2 faites, 1 échouée.');
  await expect(page.getByTestId('move-elections')).not.toContainText('échouées');
});
