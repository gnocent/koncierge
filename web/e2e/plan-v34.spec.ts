import { test, expect, type Page } from '@playwright/test';
import { act, actionCall, login } from './helpers';
import { topicAct } from './donnees-helpers';
import { view } from './frame-helpers';
import { connectorUrl, crossingUrl } from './conso-helpers';
import { brokerAct } from './physique-helpers';

// v34, lot G: the preview of a gesture is a drawing at first, the table is the last view, and both say the same by the same identifiers.
// Everything here writes on `atelier`, the one cluster open to actions, under names used once; the connectors a test stops or pauses are its own, created and deleted by it.
const base = '/c/atelier';
const stamp = Date.now().toString(36);
let serial = 0;
const unique = (prefix: string) => `${prefix}-g-${stamp}-${serial++}`;

const confirm = (page: Page) => page.getByTestId('action-confirm');
const done = (page: Page) => page.getByTestId('action-done');

test.beforeEach(async ({ page }) => {
  await login(page);
});

async function newTopic(page: Page, partitions = 3, config?: Record<string, string>) {
  const topic = unique('topic');
  await act(page, { kind: 'topic.create', topic, partitions, replication: 3, config });
  return topic;
}

/** The entries of the journal of a target, the latest first. */
async function journal(page: Page, target: string) {
  await page.goto(`${base}/journal`);
  await view(page, 'audit-view-table');
  await expect(page.getByTestId('audit-table')).toBeVisible();
  return page.locator(`[data-testid="journal-entry"][data-target="${target}"]`);
}

/** The partitions of one topic of a group (the tab Lag kept to it), then its transfer, a gesture of the column. */
async function openTransfer(page: Page, group: string) {
  await page.goto(crossingUrl('atelier', group, 'orders', 'partitions'));
  await expect(page).toHaveURL(/[?&]q=orders(&|$)/);
  await expect(page.getByTestId('group-lag-row').first()).toBeVisible();
  await page.getByTestId('group-action-transfer').click();
}

test('topic.partitions: two bars first, the table last, the sentence above both, and the same in the journal', async ({ page }) => {
  const topic = await newTopic(page);
  await page.goto(`${base}/t/${topic}`);
  await topicAct(page, 'topic-partitions-action');
  await page.getByTestId('action-total-exact-open').click();
  await page.getByTestId('action-total-exact').fill('5');
  await page.getByTestId('action-preview-button').click();

  const preview = page.getByTestId('action-preview');
  await expect(preview.getByTestId('plan-view-drawing')).toHaveAttribute('aria-pressed', 'true');
  await expect(preview.getByTestId('plan-view-table')).toHaveAttribute('aria-pressed', 'false');
  await expect(preview.getByTestId('plan-partitions')).toHaveText(/3\s*→\s*5/);
  await expect(preview.getByTestId('plan-partitions-bars')).toHaveCount(1);
  await expect(preview.getByTestId('plan-partitions-row')).toContainText('3');
  await expect(preview.getByTestId('plan-partitions-row')).toContainText('5');
  await expect(preview.getByTestId('plan-partitions-table')).toHaveCount(0);

  await view(preview, 'plan-view-table');
  await expect(preview.getByTestId('plan-partitions')).toHaveText(/3\s*→\s*5/);
  await expect(preview.getByTestId('plan-partitions-table')).toContainText('3');
  await expect(preview.getByTestId('plan-partitions-table')).toContainText('5');
  await expect(preview.getByTestId('plan-partitions-bars')).toHaveCount(0);

  await confirm(page).click();
  await expect(done(page)).toBeVisible();

  const entry = await journal(page, topic);
  // The line opens the sheet of the gesture in the column: the preview is drawn there.
  await entry.first().click();
  const gesture = page.getByTestId('audit-sheet-entry');
  await expect(gesture.getByTestId('plan-partitions')).toHaveText(/3\s*→\s*5/);
  await expect(gesture.getByTestId('plan-partitions-bars')).toHaveCount(1);
  await view(gesture, 'plan-view-table');
  await expect(gesture.getByTestId('plan-partitions-table')).toHaveCount(1);
  await expect(gesture.getByTestId('plan-partitions-bars')).toHaveCount(0);
});

test('topic.config: bars for a number, the source under the key, the table last with the same texts', async ({ page }) => {
  const topic = await newTopic(page, 3, { 'retention.ms': '86400000', 'cleanup.policy': 'delete' });
  await page.goto(`${base}/t/${topic}?tab=config&form=table&lu=setting:retention.ms`);
  await page.getByTestId('config-pen-retention.ms').click();
  await page.getByTestId('config-value-0').fill('3600000');
  await page.getByTestId('action-preview-button').click();

  const preview = page.getByTestId('action-preview');
  await expect(preview.getByTestId('plan-view-drawing')).toHaveAttribute('aria-pressed', 'true');
  await expect(preview.getByTestId('plan-config')).toHaveCount(1);
  const line = preview.getByTestId('plan-config-retention.ms');
  await expect(line).toContainText('86400000');
  await expect(line).toContainText('3600000');
  await expect(line.locator('.bar')).toHaveCount(2);
  await expect(preview.locator('table')).toHaveCount(0);

  await view(preview, 'plan-view-table');
  await expect(preview.getByTestId('plan-config')).toHaveCount(1);
  await expect(preview.locator('table')).toHaveCount(1);
  await expect(preview.getByTestId('plan-config-retention.ms')).toContainText('86400000');
  await expect(preview.getByTestId('plan-config-retention.ms')).toContainText('3600000');
  await expect(preview.getByTestId('plan-config-after-retention.ms')).toContainText('3600000');
});

test('offsets.transfer: a pair of bars per partition, the table last, the same rows by the same identifiers', async ({ page }) => {
  const source = unique('source');
  const target = unique('target');
  await act(page, { kind: 'offsets.align', group: source, source: 'analytics' });
  await openTransfer(page, source);
  await page.getByTestId('transfer-target-filter').fill(target);
  await page.getByTestId('transfer-target-new').click();
  await page.getByTestId('action-preview-button').click();

  const preview = page.getByTestId('action-preview');
  await expect(preview.getByTestId('plan-view-drawing')).toHaveAttribute('aria-pressed', 'true');
  await expect(preview.getByTestId('plan-transfer-said')).toContainText(target);
  await expect(preview.getByTestId('plan-transfer')).toHaveCount(1);
  await expect(preview.locator('table')).toHaveCount(0);
  const rows = preview.getByTestId('plan-transfer-row');
  const drawn = await rows.evaluateAll((els) => els.map((e) => [e.getAttribute('data-partition'), e.getAttribute('data-source'), e.getAttribute('data-target'), e.getAttribute('data-after')]));
  expect(drawn.length).toBeGreaterThan(0);
  await expect(rows.first().locator('.bar')).toHaveCount(2);
  // The source group's position is a tick on the tracks, not only a line of the note.
  await expect(preview.getByTestId('plan-bar-marker').first()).toBeAttached();

  await view(preview, 'plan-view-table');
  await expect(preview.getByTestId('plan-transfer')).toHaveCount(1);
  await expect(preview.getByTestId('plan-transfer-said')).toContainText(target);
  const tabled = await preview.getByTestId('plan-transfer-row').evaluateAll((els) => els.map((e) => [e.getAttribute('data-partition'), e.getAttribute('data-source'), e.getAttribute('data-target'), e.getAttribute('data-after')]));
  expect(tabled).toEqual(drawn);
});

test('topic.replay: a bar per partition from its start to its end, the table last, the sentences above both', async ({ page }) => {
  const from = unique('rejeu');
  const to = unique('cible');
  await act(page, { kind: 'topic.create', topic: from, partitions: 3, replication: 3 });
  await act(page, { kind: 'topic.create', topic: to, partitions: 3, replication: 3 });
  for (let i = 0; i < 6; i++) await act(page, { kind: 'message.produce', topic: from, partition: i % 3, key: `k${i}`, value: `v${i}` });
  await page.goto(`${base}/t/${from}?tab=placement`);
  await topicAct(page, 'topic-replay-action');
  await page.getByTestId(`replay-target-${to}`).click();
  await page.getByTestId('action-preview-button').click();

  const preview = page.getByTestId('action-preview');
  await expect(preview.getByTestId('plan-view-drawing')).toHaveAttribute('aria-pressed', 'true');
  await expect(preview.getByTestId('plan-replay-total')).toContainText('6 messages à rejouer');
  await expect(preview.getByTestId('plan-replay')).toHaveCount(1);
  await expect(preview.locator('table')).toHaveCount(0);
  await expect(preview.getByTestId('plan-replay-row')).toHaveCount(3);
  await expect(preview.locator('[data-testid="plan-replay-row"][data-partition="1"]')).toHaveAttribute('data-messages', '2');
  // A stretch from its start to its end on one track, not two bars from 0.
  const first = preview.getByTestId('plan-replay-row').first();
  await expect(first.locator('.bar')).toHaveCount(1);
  await expect(first.getByTestId('plan-bar-range')).toBeAttached();

  await view(preview, 'plan-view-table');
  await expect(preview.getByTestId('plan-replay-total')).toContainText('6 messages à rejouer');
  await expect(preview.getByTestId('plan-replay')).toHaveCount(1);
  await expect(preview.getByTestId('plan-replay-row')).toHaveCount(3);
  await expect(preview.locator('[data-testid="plan-replay-row"][data-partition="1"]')).toHaveAttribute('data-messages', '2');
});

test('schema.compat: the levels as pills before and after, the table last, the same attributes', async ({ page }) => {
  await page.goto('/c/atelier/schemas?subject=orders-value&as=table');
  await page.getByTestId('schema-level-action').click();
  await page.getByTestId('compat-level-FULL').click();

  const preview = page.getByTestId('action-preview');
  await expect(preview.getByTestId('plan-view-drawing')).toHaveAttribute('aria-pressed', 'true');
  await expect(preview.getByTestId('plan-compat')).toHaveCount(1);
  await expect(preview.locator('table')).toHaveCount(0);
  await expect(preview.getByTestId('plan-compat-own')).toHaveAttribute('data-after', 'FULL');
  await expect(preview.getByTestId('plan-compat-own')).toContainText('suit le global');
  await expect(preview.getByTestId('plan-compat-effective')).toHaveAttribute('data-after', 'FULL');

  await view(preview, 'plan-view-table');
  await expect(preview.getByTestId('plan-compat')).toHaveCount(1);
  await expect(preview.getByTestId('plan-compat-own')).toHaveAttribute('data-after', 'FULL');
  await expect(preview.getByTestId('plan-compat-own')).toContainText('suit le global');
  await expect(preview.getByTestId('plan-compat-effective')).toHaveAttribute('data-after', 'FULL');
});

test('schema.register: the last version as pills, the id and the level under, the table last', async ({ page }) => {
  const subject = `e2e-write-plan-${stamp}-value`;
  await page.goto('/c/atelier/schemas?as=table');
  await page.getByTestId('schemas-new').click();
  await page.getByTestId('schema-register-name').fill(subject);
  await page.getByTestId('schema-register-text').fill('{"type":"record","name":"Evt","namespace":"e2e","fields":[{"name":"id","type":"string"}]}');
  await page.getByTestId('action-preview-button').click();

  const preview = page.getByTestId('action-preview');
  await expect(preview.getByTestId('plan-view-drawing')).toHaveAttribute('aria-pressed', 'true');
  await expect(preview.getByTestId('plan-register')).toHaveCount(1);
  await expect(preview.locator('table')).toHaveCount(0);
  await expect(preview.getByTestId('plan-register-version')).toContainText('aucune');
  await expect(preview.getByTestId('plan-register-version')).toContainText('v1');
  await expect(preview.getByTestId('plan-register-id')).toContainText('rendu par le registre après l’enregistrement');

  await view(preview, 'plan-view-table');
  await expect(preview.getByTestId('plan-register')).toHaveCount(1);
  await expect(preview.getByTestId('plan-register-version')).toContainText('aucune');
  await expect(preview.getByTestId('plan-register-version')).toContainText('v1');
  await expect(preview.getByTestId('plan-register-id')).toContainText('rendu par le registre après l’enregistrement');
});

test('schema.delete: the versions as pills before and after, the last readable version under, the table last', async ({ page }) => {
  const subject = `e2e-plan-del-${stamp}-value`;
  const schema = '{"type":"record","name":"Evt","namespace":"e2e","fields":[{"name":"id","type":"string"}]}';
  await act(page, { kind: 'schema.register', subject, schema, schema_type: 'AVRO' });
  await page.goto(`/c/atelier/schemas?subject=${subject}&as=table`);
  await page.getByTestId('schema-delete-open').click();
  const preview = page.getByTestId('action-preview');
  await expect(preview).toBeVisible();
  await expect(preview.getByTestId('plan-view-drawing')).toHaveAttribute('aria-pressed', 'true');
  await expect(preview.getByTestId('plan-schema-delete')).toHaveCount(1);
  await expect(preview.locator('table')).toHaveCount(0);
  await expect(preview.getByTestId('plan-schema-delete-last')).toContainText('aucune');
  const drawn = await preview.getByTestId('plan-schema-delete-version').evaluateAll((els) => els.map((e) => [e.getAttribute('data-version'), e.getAttribute('data-before'), e.getAttribute('data-after')]));
  expect(drawn.length).toBeGreaterThan(0);

  await view(preview, 'plan-view-table');
  await expect(preview.getByTestId('plan-schema-delete')).toHaveCount(1);
  await expect(preview.getByTestId('plan-schema-delete-last')).toContainText('aucune');
  const tabled = await preview.getByTestId('plan-schema-delete-version').evaluateAll((els) => els.map((e) => [e.getAttribute('data-version'), e.getAttribute('data-before'), e.getAttribute('data-after')]));
  expect(tabled).toEqual(drawn);
});

test('connector.pause: the states as pills before and after, a row per task, the table last', async ({ page }) => {
  // A connector of this test: no other spec stops, pauses or restarts it.
  const name = unique('e2e-plan-pause');
  await act(page, { kind: 'connector.create', connect: 'main', connector: name, plugin: 'org.apache.kafka.connect.file.FileStreamSourceConnector', settings: { topic: 'orders', file: '/tmp/e2e-plan-pause.txt' } });
  await page.goto(connectorUrl('atelier', 'main', name));
  await expect(page.getByTestId('connector-name')).toHaveAttribute('data-state', 'RUNNING');
  await page.getByTestId('connector-action-pause').click();
  const preview = page.getByTestId('action-preview');
  await expect(preview).toHaveAttribute('data-kind', 'connector.pause');
  await expect(preview.getByTestId('plan-view-drawing')).toHaveAttribute('aria-pressed', 'true');
  await expect(preview.getByTestId('plan-connect')).toHaveCount(1);
  await expect(preview.locator('table')).toHaveCount(0);
  await expect(preview.getByTestId('plan-connect-connector')).toHaveAttribute('data-before', 'RUNNING');
  await expect(preview.getByTestId('plan-connect-connector')).toHaveAttribute('data-after', 'PAUSED');
  expect(await preview.getByTestId('plan-connect-task').count()).toBeGreaterThan(0);
  await expect(preview.getByTestId('plan-connect-task').first()).toHaveAttribute('data-after', 'PAUSED');

  await view(preview, 'plan-view-table');
  await expect(preview.getByTestId('plan-connect')).toHaveCount(1);
  await expect(preview.getByTestId('plan-connect-connector')).toHaveAttribute('data-after', 'PAUSED');
  expect(await preview.getByTestId('plan-connect-task').count()).toBeGreaterThan(0);
  await expect(preview.getByTestId('plan-connect-task').first()).toHaveAttribute('data-after', 'PAUSED');
  await act(page, { kind: 'connector.delete', connect: 'main', connector: name });
});

test('connector.delete: the connector as two pills, what it was and deleted, the table last', async ({ page }) => {
  const name = unique('e2e-plan-del');
  await act(page, { kind: 'connector.create', connect: 'main', connector: name, plugin: 'org.apache.kafka.connect.file.FileStreamSourceConnector', settings: { topic: 'orders', file: '/tmp/e2e-plan-del.txt' } });
  try {
    await page.goto(connectorUrl('atelier', 'main', name));
    await page.getByTestId('connector-action-delete').click();
    const preview = page.getByTestId('action-preview');
    await expect(preview).toHaveAttribute('data-kind', 'connector.delete');
    await expect(preview.getByTestId('plan-connect-delete')).toHaveCount(1);
    await expect(preview.locator('table')).toHaveCount(0);
    await expect(preview.getByTestId('plan-connect-connector')).toContainText('En cours');
    await expect(preview.getByTestId('plan-connect-connector')).toContainText('supprimé');

    await view(preview, 'plan-view-table');
    await expect(preview.getByTestId('plan-connect-delete')).toHaveCount(1);
    await expect(preview.getByTestId('plan-connect-connector')).toContainText('En cours');
    await expect(preview.getByTestId('plan-connect-connector')).toContainText('supprimé');
  } finally {
    await act(page, { kind: 'connector.delete', connect: 'main', connector: name });
  }
});

test('connector.config: a row per setting, bars for a number, pills otherwise, the count under, the table last', async ({ page }) => {
  await page.goto(connectorUrl('atelier', 'main', 'orders-source', 'config', { config: 'raw' }));
  await page.getByTestId('connector-action-edit').click();
  const editor = page.getByTestId('connector-config-json');
  const start = JSON.parse(await editor.inputValue()) as Record<string, string>;
  const numberKey = Object.keys(start).find((k) => /^\d+$/.test(start[k]));
  expect(numberKey).toBeDefined();
  const next = { ...start, [numberKey!]: String(Number(start[numberKey!]) + 2), 'e2e.plan.added': 'yes' };
  await editor.fill(JSON.stringify(next, null, 2));
  await page.getByTestId('action-preview-button').click();

  const preview = page.getByTestId('action-preview');
  await expect(preview).toHaveAttribute('data-kind', 'connector.config');
  await expect(preview.getByTestId('plan-view-drawing')).toHaveAttribute('aria-pressed', 'true');
  await expect(preview.getByTestId('plan-connector-config')).toHaveCount(1);
  await expect(preview.locator('table')).toHaveCount(0);
  const change = (key: string) => preview.locator(`[data-testid="plan-connector-change"][data-key="${key}"]`);
  await expect(change(numberKey!)).toHaveAttribute('data-kind', 'changed');
  await expect(change(numberKey!).locator('.bar')).toHaveCount(2);
  await expect(change('e2e.plan.added')).toHaveAttribute('data-kind', 'added');
  await expect(change('e2e.plan.added').locator('.bar')).toHaveCount(0);
  await expect(preview.getByTestId('plan-connector-config-count')).toContainText('2 clés touchées');

  await view(preview, 'plan-view-table');
  await expect(preview.getByTestId('plan-connector-config')).toHaveCount(1);
  await expect(change(numberKey!)).toHaveAttribute('data-kind', 'changed');
  await expect(change('e2e.plan.added')).toHaveAttribute('data-kind', 'added');
  await expect(preview.getByTestId('plan-connector-config-count')).toContainText('2 clés touchées');
});

test('connector.log: the level of a logger as two pills, the sentences under, the table last', async ({ page }) => {
  await page.goto('/c/rebut/connect');
  await page.getByTestId('connect-health-open').first().click();
  await page.getByTestId('connect-log-open').click();
  await page.getByTestId('connect-log-logger-org.apache.kafka.connect.runtime.WorkerSinkTask').click();
  await page.getByTestId('connect-log-level-DEBUG').click();
  await page.getByTestId('connect-log-minutes-15').click();
  await page.getByTestId('action-preview-button').click();
  const preview = page.getByTestId('action-preview');
  await expect(preview).toHaveAttribute('data-kind', 'connector.log');
  await expect(preview.getByTestId('plan-view-drawing')).toHaveAttribute('aria-pressed', 'true');
  await expect(preview.getByTestId('plan-log')).toHaveCount(1);
  await expect(preview.locator('table')).toHaveCount(0);
  await expect(preview.getByTestId('plan-log-level')).toHaveAttribute('data-after', 'DEBUG');
  await expect(preview.getByTestId('plan-log-said')).toContainText('Koncierge remettra');

  await view(preview, 'plan-view-table');
  await expect(preview.getByTestId('plan-log')).toHaveCount(1);
  await expect(preview.getByTestId('plan-log-level')).toHaveAttribute('data-after', 'DEBUG');
  await expect(preview.getByTestId('plan-log-said')).toContainText('Koncierge remettra');
});

test('connector.bulk: what each connector becomes as pills, the skipped ones under, the table last', async ({ page }) => {
  await page.goto('/c/pilote/connect?connect=main&q=warehouse');
  await view(page, 'connect-view-table');
  await page.getByTestId('connect-pick-all').check();
  await page.getByTestId('bulk-op-pause').click();
  await page.getByTestId('bulk-preview').click();
  const preview = page.getByTestId('action-preview');
  await expect(preview.getByTestId('plan-view-drawing')).toHaveAttribute('aria-pressed', 'true');
  await expect(preview.getByTestId('plan-bulk-head')).toHaveAttribute('data-items', '1');
  await expect(preview.getByTestId('plan-bulk')).toHaveCount(1);
  await expect(preview.locator('table')).toHaveCount(0);
  await expect(preview.getByTestId('plan-bulk-item')).toContainText('En cours → En pause');

  await view(preview, 'plan-view-table');
  await expect(preview.getByTestId('plan-bulk-head')).toHaveAttribute('data-items', '1');
  await expect(preview.getByTestId('plan-bulk')).toHaveCount(1);
  await expect(preview.getByTestId('plan-bulk-item')).toContainText('En cours → En pause');

  // A pause on a connector that is paused: nothing to do, the reason said in both views.
  await page.goto('/c/pilote/connect?connect=main&q=clickstream');
  await view(page, 'connect-view-table');
  await page.getByTestId('connect-pick-all').check();
  await page.getByTestId('bulk-op-pause').click();
  await page.getByTestId('bulk-preview').click();
  const skipped = page.getByTestId('action-preview');
  await expect(skipped.getByTestId('plan-bulk-skipped')).toContainText('déjà en pause');
  await view(skipped, 'plan-view-table');
  await expect(skipped.getByTestId('plan-bulk-skipped')).toContainText('déjà en pause');
});

test('connector.offsets: a row per source partition as two pills, the table last', async ({ page }) => {
  // The simulator gives offsets to its seeded source only: the one of `rebut`, which no other spec stops (orders-source of pilote and atelier are). Stopped here, resumed in the end.
  const name = 'orders-source';
  await act(page, { kind: 'connector.stop', connect: 'main', connector: name }, 'rebut');
  try {
    await page.goto(connectorUrl('rebut', 'main', name));
    await expect(page.getByTestId('connector-name')).toHaveAttribute('data-state', 'STOPPED');
    await page.getByTestId('connector-action-offsets').click();
    await page.getByTestId('connect-offsets-way-edit').click();
    await page.getByTestId('offsets-edit-json').fill('{"incrementing": 50000}');
    await page.getByTestId('action-preview-button').click();
    const preview = page.getByTestId('action-preview');
    await expect(preview).toHaveAttribute('data-kind', 'connector.offsets');
    await expect(preview.getByTestId('plan-view-drawing')).toHaveAttribute('aria-pressed', 'true');
    await expect(preview.getByTestId('plan-offsets')).toHaveCount(1);
    await expect(preview.locator('table')).toHaveCount(0);
    await expect(preview.getByTestId('plan-offsets-row')).toHaveAttribute('data-same', 'false');
    await expect(preview.getByTestId('plan-offsets-row')).toContainText('incrementing = 50000');

    await view(preview, 'plan-view-table');
    await expect(preview.getByTestId('plan-offsets')).toHaveCount(1);
    await expect(preview.getByTestId('plan-offsets-row')).toHaveAttribute('data-same', 'false');
    await expect(preview.getByTestId('plan-offsets-row')).toContainText('incrementing = 50000');
  } finally {
    await act(page, { kind: 'connector.resume', connect: 'main', connector: name }, 'rebut');
  }
});

test('offsets.reset: the positions of a group as blocks first, the table last, the same lines in both', async ({ page }) => {
  const group = unique('groupe');
  await act(page, { kind: 'offsets.align', group, source: 'analytics' });
  await page.goto(`${base}/g/${group}?view=messages`);
  await page.getByTestId('group-action-reset').click();
  await page.getByTestId('action-preview-button').click();
  const preview = page.getByTestId('action-preview');
  await expect(preview.getByTestId('plan-view-drawing')).toHaveAttribute('aria-pressed', 'true');
  await expect(preview.getByTestId('move-new-0')).toBeVisible();
  await expect(preview.getByTestId('plan-changes')).toHaveCount(0);
  const blocks = await preview.locator('[data-testid^="move-new-"]').count();
  expect(blocks).toBeGreaterThan(0);

  await view(preview, 'plan-view-table');
  // Every line of the drawing is a line of the table.
  await expect(preview.getByTestId('plan-changes').locator('tbody tr')).toHaveCount(blocks);
  await expect(preview.getByTestId('move-new-0')).toHaveCount(0);
  await expect(preview.getByTestId('plan-changes')).toContainText('167 → 500');
  await expect(preview.getByTestId('plan-changes').locator('tr').first()).toContainText(group);

  // The group the table shows is the group the drawing showed.
  await view(preview, 'plan-view-drawing');
  await expect(preview.getByTestId('move-new-0')).toBeVisible();
});

test('topic.purge: a band by partition first, the table last, the total in both', async ({ page }) => {
  await page.goto('/c/split31/t/clics.web');
  await topicAct(page, 'topic-purge-action');
  await page.getByTestId('purge-keep-exact-open').click();
  await page.getByTestId('purge-keep-exact').fill('1000');
  await page.getByTestId('action-preview-button').click();
  const preview = page.getByTestId('action-preview');
  await expect(preview.getByTestId('plan-view-drawing')).toHaveAttribute('aria-pressed', 'true');
  await expect(preview.getByTestId('plan-purge-total')).toBeVisible();
  const bands = await preview.getByTestId('plan-purge-row').count();
  expect(bands).toBeGreaterThan(0);
  await expect(preview.getByTestId('plan-purge-table')).toHaveCount(0);

  await view(preview, 'plan-view-table');
  await expect(preview.getByTestId('plan-purge-total')).toBeVisible();
  await expect(preview.getByTestId('plan-purge-recomputed')).toBeVisible();
  await expect(preview.getByTestId('plan-purge-row')).toHaveCount(0);
  await expect(preview.getByTestId('plan-purge-table-row')).toHaveCount(bands);
  await expect(preview.getByTestId('plan-purge-table-row').first()).toHaveAttribute('data-removed', /\d+/);
});

test('placement.drain: the map first, the table last with a line by broker the plan touches', async ({ page }) => {
  await page.goto(`${base}/b/1`);
  await brokerAct(page, 'broker-drain-action');
  await page.getByTestId('action-preview-button').click();
  const preview = page.getByTestId('action-preview');
  await expect(preview.getByTestId('plan-view-drawing')).toHaveAttribute('aria-pressed', 'true');
  await expect(preview.getByTestId('preview-broker-1')).toBeVisible();
  await expect(preview.getByTestId('plan-placement-table')).toHaveCount(0);

  await view(preview, 'plan-view-table');
  await expect(preview.getByTestId('plan-placement-table')).toHaveCount(1);
  await expect(preview.getByTestId('plan-placement-row-1')).toContainText('→ 0');
  // The table says what the map says: what leaves and arrives, the emptied broker, the data, the objective and the limit of the disk.
  const row = preview.getByTestId('plan-placement-row-1');
  await expect(row.getByTestId('preview-out-1')).toBeVisible();
  await expect(row.getByTestId('preview-emptied-1')).toBeVisible();
  await expect(row).toContainText(/\d (o|Kio|Mio|Gio|Tio)\b/);
  await expect(preview.locator('[data-testid^="preview-in-"]').first()).toBeVisible();
  await expect(preview.getByTestId('plan-placement-table-key')).toContainText('%');
  await expect(preview.getByTestId('preview-broker-1')).toHaveCount(0);
  // What is above the map stays in both views.
  await expect(preview.getByTestId('placement-summary')).toBeVisible();
});

// G4: the right column only reminds of the preview; what decides stays in the content.
const reminder = (page: Page) => page.getByTestId('side-panel').getByTestId('side-preview-action');

test('the reminder follows the preview of a gesture in the content, and the button stays there', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 900 });
  const topic = await newTopic(page, 3, { 'retention.ms': '86400000' });
  await page.goto(`${base}/t/${topic}?tab=config&form=table&lu=setting:retention.ms`);
  await page.getByTestId('config-pen-retention.ms').click();
  await page.getByTestId('config-value-0').fill('3600000');
  await expect(reminder(page)).toHaveCount(0);
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-preview')).toBeVisible();
  await expect(reminder(page)).toBeVisible();
  await expect(reminder(page).getByTestId('side-preview-title')).toHaveText(await page.getByTestId('action-panel').getByRole('heading').first().innerText());
  await expect(reminder(page).getByTestId('side-preview-cluster')).toContainText(/atelier/i);
  // The column holds nothing that decides.
  await expect(page.getByTestId('side-panel').getByTestId('action-confirm')).toHaveCount(0);
  await expect(page.getByTestId('side-panel').getByTestId('action-preview')).toHaveCount(0);

  await page.getByTestId('side-preview-see').click();
  await expect(page.getByTestId('action-preview')).toBeFocused();

  // A change of the form takes the preview away, and the reminder with it.
  await page.getByTestId('config-value-0').fill('7200000');
  await expect(page.getByTestId('action-preview')).toHaveCount(0);
  await expect(reminder(page)).toHaveCount(0);
  await page.getByTestId('action-preview-button').click();
  await expect(reminder(page)).toBeVisible();

  // The assistant open does not fold the column: the preview is a title, and the button that decides is still in the content.
  await page.getByTestId('assistant-toggle').click();
  await expect(page.getByTestId('assistant-panel')).toBeVisible();
  await expect(page.getByTestId('side-panel')).not.toHaveClass(/folded/);
  await expect(page.getByTestId('side-preview').getByRole('button')).toBeVisible();
  await expect(reminder(page)).toHaveCount(0);
  await expect(confirm(page)).toBeVisible();
  await confirm(page).scrollIntoViewIfNeeded();
  // A preview that arrives while the assistant is open folds the assistant and opens the preview.
  await page.getByTestId('config-value-0').fill('10800000');
  await expect(page.getByTestId('action-preview')).toHaveCount(0);
  await expect(page.getByTestId('assistant-panel')).toBeVisible();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('assistant-panel')).toHaveCount(0);
  await expect(page.getByTestId('side-assistant-title')).toHaveAttribute('aria-expanded', 'false');
  await expect(reminder(page)).toBeVisible();

  // Closing the gesture removes the reminder.
  await page.getByTestId('action-cancel').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(reminder(page)).toHaveCount(0);
});

test('a detail open in the column does not fold the reminder: the gesture under way comes first (rule 20)', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 900 });
  const topic = await newTopic(page, 3);
  await page.goto(`${base}/t/${topic}?tab=partitions&partition=0`);
  const column = page.getByTestId('side-panel');
  await expect(column.getByTestId('side-detail')).toBeVisible();
  await topicAct(page, 'topic-partitions-action');
  await page.getByTestId('action-total-exact-open').click();
  await page.getByTestId('action-total-exact').fill('5');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-preview')).toBeVisible();
  // The reminder is open and stands first in the column, the detail under it; a click in the detail does not take it away.
  await expect(reminder(page)).toBeVisible();
  await expect(column.getByTestId('side-preview').getByRole('button').first()).toHaveAttribute('aria-expanded', 'true');
  const order = () => column.evaluate((c) => Boolean(c.querySelector('[data-testid="side-preview"]')!.compareDocumentPosition(c.querySelector('[data-testid="side-detail"]')!) & Node.DOCUMENT_POSITION_FOLLOWING));
  expect(await order()).toBe(true);
  await column.getByTestId('side-detail').click({ position: { x: 4, y: 4 } });
  await expect(reminder(page)).toBeVisible();
  await expect(column.getByTestId('side-preview').getByRole('button').first()).toHaveAttribute('aria-expanded', 'true');
});

test('the reminder of a replay to another cluster names that cluster', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 900 });
  const from = unique('rejeu-x');
  const to = unique('cible-x');
  await act(page, { kind: 'topic.create', topic: from, partitions: 1, replication: 3 });
  await act(page, { kind: 'topic.create', topic: to, partitions: 1, replication: 3 }, 'pilote');
  await act(page, { kind: 'message.produce', topic: from, partition: 0, key: 'k', value: 'v' });
  await page.goto(`${base}/t/${from}?tab=placement`);
  await topicAct(page, 'topic-replay-action');
  await page.getByTestId('replay-cluster-pilote').click();
  await page.getByTestId(`replay-target-${to}`).click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-preview')).toBeVisible();
  await expect(reminder(page)).toBeVisible();
  await expect(reminder(page).getByTestId('side-preview-cluster')).toContainText(/pilote/i);
  await expect(reminder(page).getByTestId('side-preview-cluster')).not.toContainText(/atelier/i);
});

// Changed with the 0.59: every form that writes stands in the page, that of a schema too; the column holds its reminder, as for the others.
test('the form of a schema stands in the page, its reminder in the column: it stays open with what was typed', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 900 });
  await page.goto(`${base}/schemas?subject=orders-value`);
  await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
  await page.getByTestId('schema-register-open').click();
  const form = page.getByTestId('action-panel');
  await expect(form).toBeVisible();
  await expect(page.getByTestId('side-panel').getByTestId('action-panel')).toHaveCount(0);
  const text = form.getByTestId('schema-register-text');
  await expect(text).not.toHaveValue('');
  const typed = `${await text.inputValue()} `;
  await text.fill(typed);
  await form.getByTestId('action-preview-button').click();
  await expect(form.getByTestId('action-preview')).toBeVisible();
  await expect(reminder(page)).toBeVisible();
  await expect(reminder(page).getByTestId('side-preview-title')).toHaveText(await form.getByRole('heading').first().innerText());
  await expect(form.getByTestId('action-confirm')).toBeAttached();
  await expect(text).toHaveValue(typed);
});

// G4.3: at 1280 px the column opened by the reminder does not push the page into a horizontal scroll, on four screens.
test.describe('1280 px: the reminder opens the column without a horizontal scroll', () => {
  const SCREENS: { name: string; open: (page: Page) => Promise<void> }[] = [
    {
      name: 'topic',
      open: async (page) => {
        const topic = await newTopic(page, 3, { 'retention.ms': '86400000' });
        await page.goto(`${base}/t/${topic}?tab=config&form=table&lu=setting:retention.ms`);
        await page.getByTestId('config-pen-retention.ms').click();
        await page.getByTestId('config-value-0').fill('3600000');
        await page.getByTestId('action-preview-button').click();
      },
    },
    {
      name: 'group',
      open: async (page) => {
        const group = unique('groupe');
        await act(page, { kind: 'offsets.align', group, source: 'analytics' });
        await page.goto(`${base}/g/${group}?view=messages`);
        await page.getByTestId('group-action-reset').click();
        await page.getByTestId('action-preview-button').click();
      },
    },
    {
      name: 'connect',
      open: async (page) => {
        await page.goto(connectorUrl('atelier', 'main', 'orders-source'));
        await page.getByTestId('connector-action-pause').click();
      },
    },
    {
      name: 'reassignments',
      open: async (page) => {
        await page.goto('/c/flotte/moves');
        // What moves outside Koncierge is chosen first: its gestures are in the panel it opens.
        await page.getByTestId('moves-outside-choose').or(page.getByTestId('moves-throttle-choose')).or(page.getByTestId('moves-beside-see')).first().click();
        await page.getByTestId('outside-unthrottle').click();
      },
    },
  ];
  for (const s of SCREENS) {
    test(s.name, async ({ page }) => {
      await page.setViewportSize({ width: 1280, height: 800 });
      await s.open(page);
      await expect(page.getByTestId('action-preview')).toBeVisible();
      await expect(reminder(page)).toBeVisible();
      await expect(page.getByTestId('side-panel')).not.toHaveClass(/folded/);
      const d = await page.evaluate(() => {
        const col = document.querySelector('[data-testid="side-panel"]')!.getBoundingClientRect();
        return { scroll: document.documentElement.scrollWidth, client: document.documentElement.clientWidth, colRight: col.right };
      });
      expect(d.scroll, JSON.stringify(d)).toBeLessThanOrEqual(d.client);
      expect(d.colRight, JSON.stringify(d)).toBeLessThanOrEqual(d.client + 0.5);
    });
  }
});

// G5.1: the preview of one gesture per family fits under its form at 1440 x 900 and at 1280 x 800, with no horizontal scroll;
// the long labels come from the simulator or from what is typed in the form.
const LONG_KEY = `e2e.plan.${'k'.repeat(51)}`;
const longTopic = () => `${unique('long')}-`.padEnd(249, 't');

const FAMILIES: { name: string; open: (page: Page) => Promise<void> }[] = [
  {
    name: 'configuration',
    open: async (page) => {
      const topic = await newTopic(page, 3, { 'retention.ms': '86400000' });
      await page.goto(`${base}/t/${topic}?tab=config&form=table&lu=setting:retention.ms`);
      await page.getByTestId('config-pen-retention.ms').click();
      await page.getByTestId('config-value-0').fill('3600000');
      await page.getByTestId('action-preview-button').click();
    },
  },
  {
    name: 'transfer',
    open: async (page) => {
      const source = unique('source');
      await act(page, { kind: 'offsets.align', group: source, source: 'analytics' });
      await openTransfer(page, source);
      await page.getByTestId('transfer-target-filter').fill(unique('target'));
      await page.getByTestId('transfer-target-new').click();
      await page.getByTestId('action-preview-button').click();
    },
  },
  {
    name: 'connector',
    open: async (page) => {
      await page.goto(connectorUrl('atelier', 'main', 'orders-source', 'config', { config: 'raw' }));
      await page.getByTestId('connector-action-edit').click();
      const editor = page.getByTestId('connector-config-json');
      const start = JSON.parse(await editor.inputValue()) as Record<string, string>;
      await editor.fill(JSON.stringify({ ...start, [LONG_KEY]: 'yes' }, null, 2));
      await page.getByTestId('action-preview-button').click();
    },
  },
  {
    name: 'purge',
    open: async (page) => {
      await page.goto('/c/split31/t/clics.web');
      await topicAct(page, 'topic-purge-action');
      await page.getByTestId('purge-keep-exact-open').click();
      await page.getByTestId('purge-keep-exact').fill('1000');
      await page.getByTestId('action-preview-button').click();
    },
  },
  {
    name: 'placement',
    open: async (page) => {
      await page.goto(`${base}/b/1`);
      await brokerAct(page, 'broker-drain-action');
      await page.getByTestId('action-preview-button').click();
    },
  },
  {
    name: 'configuration, topic name of 249 characters',
    open: async (page) => {
      const topic = longTopic();
      expect(topic.length).toBe(249);
      await act(page, { kind: 'topic.create', topic, partitions: 3, replication: 3, config: { 'retention.ms': '86400000' } });
      await page.goto(`${base}/t/${topic}?tab=config&form=table&lu=setting:retention.ms`);
      await page.getByTestId('config-pen-retention.ms').click();
      await page.getByTestId('config-value-0').fill('3600000');
      await page.getByTestId('action-preview-button').click();
    },
  },
];

test.describe('G5.1: the preview fits under its form, drawing and table', () => {
  for (const size of [{ width: 1440, height: 900 }, { width: 1280, height: 800 }]) {
    for (const f of FAMILIES) {
      test(`${f.name} at ${size.width} px`, async ({ page }) => {
        await page.setViewportSize(size);
        await f.open(page);
        const preview = page.getByTestId('action-preview');
        await expect(preview).toBeVisible();
        for (const v of ['plan-view-drawing', 'plan-view-table']) {
          await view(preview, v);
          const d = await page.evaluate(() => {
            const p = document.querySelector('[data-testid="action-preview"]')!.getBoundingClientRect();
            const form = document.querySelector('[data-testid="action-panel"]')?.getBoundingClientRect();
            const head = document.querySelector('[data-testid="action-panel"] > header')?.getBoundingClientRect();
            return { scroll: document.documentElement.scrollWidth, client: document.documentElement.clientWidth, height: window.innerHeight, left: p.left, right: p.right, top: p.top, formTop: form?.top ?? 0, headBottom: head?.bottom ?? 0 };
          });
          const msg = `${v} ${JSON.stringify(d)}`;
          expect(d.scroll, msg).toBeLessThanOrEqual(d.client);
          expect(d.left, msg).toBeGreaterThanOrEqual(-0.5);
          expect(d.right, msg).toBeLessThanOrEqual(d.client + 0.5);
          // Under the form's own header, not merely under the top of the panel.
          expect(d.top, msg).toBeGreaterThanOrEqual(d.headBottom - 0.5);
          // At 1440 x 900 the preview starts in view, with no scrolling to reach it.
          if (size.height === 900) expect(d.top, msg).toBeLessThan(d.height);
        }
      });
    }
  }
});

// G5.3: the table says all that the drawing says.
test('topic.purge up to a group: the table says the group followed, its position by partition, the bounds and the groups caught up', async ({ page }) => {
  await page.goto('/c/split31/t/clics.web');
  await topicAct(page, 'topic-purge-action');
  await page.getByTestId('purge-by-group').click();
  await page.getByTestId('purge-group-clics-agregation').click();
  await page.getByTestId('action-preview-button').click();
  const preview = page.getByTestId('action-preview');
  await expect(preview.getByTestId('plan-purge-follows')).toContainText('clics-agregation');
  const bands = await preview.getByTestId('plan-purge-row').count();
  const caught = await preview.locator('[data-testid="plan-purge-caught"] p').allInnerTexts();
  const clamped = await preview.locator('[data-testid="plan-purge-row"][data-clamped]').count();
  expect(bands).toBeGreaterThan(0);

  await view(preview, 'plan-view-table');
  await expect(preview.getByTestId('plan-purge-follows')).toContainText('clics-agregation');
  await expect(preview.getByTestId('plan-purge-table-row').first()).toHaveAttribute('data-position', /-?\d+/);
  await expect(preview.getByTestId('plan-purge-table-row')).toHaveCount(bands);
  await expect(preview.locator('[data-testid="plan-purge-table-row"][data-clamped]')).toHaveCount(clamped);
  await expect(preview.getByTestId('plan-purge-caught')).toHaveCount(1);
  expect(await preview.locator('[data-testid="plan-purge-caught"] p').allInnerTexts()).toEqual(caught);
});

test('offsets.reset: the table keeps the summary of the moves that the blocks give', async ({ page }) => {
  const group = unique('groupe');
  await act(page, { kind: 'offsets.align', group, source: 'analytics' });
  await page.goto(`${base}/g/${group}?view=messages`);
  await page.getByTestId('group-action-reset').click();
  await page.getByTestId('action-preview-button').click();
  const preview = page.getByTestId('action-preview');
  await expect(preview.getByTestId('move-new-0')).toBeVisible();
  const summary = await preview.getByTestId('move-summary').innerText();
  expect(summary).toMatch(/\d/);

  await view(preview, 'plan-view-table');
  await expect(preview.getByTestId('plan-changes')).toBeVisible();
  await expect(preview.getByTestId('move-summary')).toHaveText(summary);
});

test('the reminder goes when the gesture is submitted for approval: no link to a preview that is gone', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 900 });
  await page.context().clearCookies();
  await login(page, 'auteur');
  const topic = unique('appr');
  const body = { kind: 'topic.create', topic, partitions: 3, replication: 3 };
  const made = await (await actionCall(page, 'plan', body, 'approvals')).json();
  expect((await actionCall(page, 'execute', { ...body, fingerprint: made.fingerprint }, 'approvals')).status()).toBe(200);
  await page.goto(`/c/approvals/t/${topic}?tab=placement`);
  await topicAct(page, 'topic-delete-action');
  await expect(reminder(page)).toBeVisible();
  await page.getByTestId('action-typed').fill(topic);
  await confirm(page).click();
  await expect(page.getByTestId('approval-sent')).toBeVisible();
  await expect(reminder(page)).toHaveCount(0);
});

test('topic.config: -2 on a local retention is "as the retention", not an infinite bar; -1 stays infinite', async ({ page }) => {
  const topic = await newTopic(page, 3, { 'local.retention.ms': '86400000' });
  await page.goto(`${base}/t/${topic}?tab=config&form=table&lu=setting:local.retention.ms`);
  await page.getByTestId('config-pen-local.retention.ms').click();
  await page.getByTestId('config-value-0').fill('-2');
  await page.getByTestId('action-preview-button').click();
  const preview = page.getByTestId('action-preview');
  const line = preview.getByTestId('plan-config-local.retention.ms');
  await expect(line).toBeVisible();
  await expect(line).toContainText(/comme la rétention/i);
  await expect(line.locator('.fill.inf')).toHaveCount(0);
  await expect(line).not.toContainText('∞');

  await page.getByTestId('config-value-0').fill('-1');
  await page.getByTestId('action-preview-button').click();
  await expect(preview.getByTestId('plan-config-local.retention.ms').locator('.fill.inf')).toHaveCount(1);
  await expect(preview.getByTestId('plan-config-local.retention.ms')).toContainText('∞');
});

test('connector.create: the settings drawn first, the same keys in the table', async ({ page }) => {
  const name = unique('e2e-plan-create');
  await page.goto('/c/atelier/connect');
  await page.getByTestId('connector-create').click();
  await page.getByTestId('connector-create-plugin-FileStreamSourceConnector').click();
  await page.getByTestId('connector-create-name').fill(name);
  await page.getByTestId('connector-create-json').fill('{ "topic": "orders", "file": "/tmp/e2e-plan-create.txt" }');
  await page.getByTestId('action-preview-button').click();
  const preview = page.getByTestId('action-preview');
  await expect(preview).toHaveAttribute('data-kind', 'connector.create');
  await expect(preview.getByTestId('plan-view-drawing')).toHaveAttribute('aria-pressed', 'true');
  await expect(preview.getByTestId('plan-connector-create')).toHaveCount(1);
  await expect(preview.locator('table')).toHaveCount(0);
  const keys = () => preview.getByTestId('plan-connector-setting').evaluateAll((els) => els.map((e) => e.getAttribute('data-key')));
  const drawn = await keys();
  expect(drawn).toContain('topic');
  expect(drawn).toContain('file');

  await view(preview, 'plan-view-table');
  await expect(preview.locator('table')).toHaveCount(1);
  expect(await keys()).toEqual(drawn);
  await expect(preview.locator('[data-testid="plan-connector-setting"][data-key="topic"]')).toContainText('orders');
});

test('connector.config without a change: no switch between a drawing and a table that would both be empty', async ({ page }) => {
  await page.goto(connectorUrl('atelier', 'main', 'orders-source', 'config', { config: 'raw' }));
  await page.getByTestId('connector-action-edit').click();
  await expect(page.getByTestId('connector-config-json')).not.toHaveValue('');
  await page.getByTestId('action-preview-button').click();
  const preview = page.getByTestId('action-preview');
  await expect(preview).toHaveAttribute('data-kind', 'connector.config');
  await expect(preview.getByTestId('plan-view-drawing')).toHaveCount(0);
  await expect(preview.getByTestId('plan-view-table')).toHaveCount(0);
});
