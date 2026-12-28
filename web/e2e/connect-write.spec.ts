import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { view } from './frame-helpers';
import { connectorUrl, expectConnectorUrl } from './conso-helpers';

// Kafka Connect, written: a connector is created from the page of the Connect cluster, its
// configuration changed and the connector deleted. `atelier` declares the simulated Connect
// (connect.spec.ts), which validates a configuration as a plugin does and keeps what it is given.
// The server is shared by every spec: what a test creates is named e2e-* and removed afterwards.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const mine = ['e2e-file-source', 'e2e-secret-sink'];

// Connect as the specs found it, whatever a test did before it failed.
test.afterEach(async ({ page }) => {
  for (const name of mine) {
    if ((await page.request.get(`/api/v1/clusters/atelier/connect/main/${name}`)).ok()) {
      await act(page, { kind: 'connector.delete', connect: 'main', connector: name });
    }
  }
});

const read = async (page: Page, name: string) => (await page.request.get(`/api/v1/clusters/atelier/connect/main/${name}`)).json();
const row = (page: Page, name: string) => page.locator(`[data-testid="connect-row"][data-connector="${name}"]`);
const plugin = (page: Page, cls: string) => page.getByTestId(`connector-create-plugin-${cls}`);
const field = (page: Page, name: string) => page.getByTestId(`connector-field-${name}`);

test('a connector is created from the plugin chosen in blocks, the error of a setting stands beside it', async ({ page }) => {
  await page.goto('/c/atelier/connect');
  await view(page, 'connect-view-table');
  await expect(row(page, 'orders-source')).toBeVisible();
  await page.getByTestId('connector-create').click();
  await expect(page.getByTestId('action-panel')).toContainText('Créer un connecteur sur main');

  // The plugins of this Connect, as blocks: the type narrows them.
  await expect(plugin(page, 'FileStreamSourceConnector')).toBeVisible();
  await expect(plugin(page, 'FileStreamSinkConnector')).toBeVisible();
  await page.getByTestId('connector-create-type-sink').click();
  await expect(plugin(page, 'FileStreamSourceConnector')).toHaveCount(0);
  await expect(plugin(page, 'JdbcSinkConnector')).toBeVisible();
  await page.getByTestId('connector-create-type-source').click();
  await expect(plugin(page, 'JdbcSinkConnector')).toHaveCount(0);
  await plugin(page, 'FileStreamSourceConnector').click();
  await expect(page.getByTestId('connector-create-class')).toHaveText('org.apache.kafka.connect.file.FileStreamSourceConnector');

  // The settings of the plugin, those it requires first, and what the plugin says of each.
  await expect(page.getByTestId('connector-create-fields')).toBeVisible();
  await expect(page.locator('[data-testid="connector-field"]').first()).toHaveAttribute('data-name', 'topic');
  await expect(page.getByTestId('connector-field').first()).toContainText('The topic to publish data to.');
  await expect(page.getByTestId('connector-create-more')).toContainText('autres réglages');

  // The preview is the validation by the plugin: topic is required, and the error is under its field.
  await page.getByTestId('connector-create-name').fill('e2e-file-source');
  await page.getByTestId('connector-create-json').fill('{ "tasks.max": 0, "file": "/tmp/e2e-in.txt" }');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'connector.create');
  await expect(page.getByTestId('connector-field-error-topic')).toContainText('Missing required configuration');
  // A setting that is not among the first ones opens the others to show its error.
  await expect(page.getByTestId('connector-field-error-tasks.max')).toContainText('at least 1');
  await expect(page.getByTestId('action-blocker-invalid_setting')).toHaveCount(2);
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
  await expect(page.getByTestId('action-hint')).toContainText('Bloqué');
  expect((await page.request.get('/api/v1/clusters/atelier/connect/main/e2e-file-source')).status()).toBe(404);
  await page.screenshot({ path: 'test-results/connect/create-invalid.png' });

  // Corrected: the preview gives the configuration as it will be sent, and nothing is written yet.
  await page.getByTestId('connector-create-json').fill('{ "tasks.max": 2, "file": "/tmp/e2e-in.txt" }');
  await field(page, 'topic').fill('orders');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('connector-field-error-topic')).toHaveCount(0);
  await expect(page.getByTestId('action-blocker-invalid_setting')).toHaveCount(0);
  await expect(page.getByTestId('plan-connector-plugin')).toContainText('FileStreamSourceConnector');
  await expect(page.locator('[data-testid="plan-connector-setting"][data-key="topic"]')).toContainText('orders');
  await expect(page.locator('[data-testid="plan-connector-setting"][data-key="tasks.max"]')).toContainText('2');
  await expect(page.locator('[data-testid="plan-connector-setting"][data-key="connector.class"]')).toContainText('FileStreamSourceConnector');
  expect((await page.request.get('/api/v1/clusters/atelier/connect/main/e2e-file-source')).status()).toBe(404);

  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(page.getByTestId('action-done')).toContainText('main/e2e-file-source');
  // The sheet of the connector opens (the list no longer holds it), in the state Connect holds it; it is in the list read again.
  await expect(page.getByTestId('connector-name')).toHaveText('e2e-file-source');
  await expectConnectorUrl(page, 'atelier', 'main', 'e2e-file-source');
  await expect(page.locator('[data-testid="connector-name"][data-state]')).toHaveAttribute('data-state', 'RUNNING');
  await page.goto('/c/atelier/connect');
  await view(page, 'connect-view-table');
  await expect(row(page, 'e2e-file-source')).toBeVisible();
  const made = await read(page, 'e2e-file-source');
  expect([made.type, made.class, made.config.topic, made.config['tasks.max'], made.config.file]).toEqual(['source', 'org.apache.kafka.connect.file.FileStreamSourceConnector', 'orders', '2', '/tmp/e2e-in.txt']);

  // A name that exists is refused by the preview.
  await page.getByTestId('connector-create').click();
  await plugin(page, 'FileStreamSourceConnector').click();
  await page.getByTestId('connector-create-name').fill('e2e-file-source');
  await field(page, 'topic').fill('orders');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-blocker-connector_exists')).toContainText('e2e-file-source');
  await expect(page.getByTestId('action-confirm')).toBeDisabled();

  // It is in the journal, the creation with the settings it had.
  await page.goto('/c/atelier/journal');
  await view(page, 'audit-view-table');
  const entry = page.locator('[data-testid="journal-entry"][data-action="action.connector.create"][data-target="main/e2e-file-source"]').first();
  await expect(entry).toContainText('Connecteur créé');
  await entry.click();
  await expect(page.getByTestId('plan-connector-create')).toContainText('/tmp/e2e-in.txt');
});

test('a secret typed in its field is masked and never leaves in the preview, the journal or the connector read', async ({ page }) => {
  const secret = 'e2e-typed-s3cret-do-not-leak';
  await page.goto('/c/atelier/connect');
  await page.getByTestId('connector-create').click();
  await plugin(page, 'JdbcSinkConnector').click();
  await page.getByTestId('connector-create-name').fill('e2e-secret-sink');
  await field(page, 'connection.url').fill('jdbc:postgresql://pg.e2e:5432/db');
  await page.getByTestId('connector-create-more').locator('summary').click();
  await field(page, 'connection.password').fill(secret);
  // The field is masked, and what it holds is not in the JSON that is edited.
  await expect(field(page, 'connection.password')).toHaveAttribute('type', 'password');
  await expect(page.getByTestId('connector-create-json')).not.toHaveValue(new RegExp(secret));
  await page.getByTestId('action-preview-button').click();
  await expect(page.locator('[data-testid="plan-connector-setting"][data-key="connection.password"]')).toContainText('********');
  await expect(page.getByTestId('action-preview')).not.toContainText(secret);
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(page.getByTestId('connector-name')).toHaveText('e2e-secret-sink');
  await page.goto(connectorUrl('atelier', 'main', 'e2e-secret-sink', 'config', { config: 'raw' }));
  await expect(page.getByTestId('connector-config-raw')).toContainText('"connection.password": "********"');
  await expect(page.locator('body')).not.toContainText(secret);
  expect(JSON.stringify(await read(page, 'e2e-secret-sink'))).not.toContain(secret);
  const journal = await (await page.request.get('/api/v1/audit?cluster=atelier&limit=100')).text();
  expect(journal).not.toContain(secret);
});

test('a field of type password with a neutral name is not shown in the equivalent API call', async ({ page }) => {
  const secret = 'e2e-pin-s3cret-do-not-leak';
  // The simulated plugins name their secrets after what they are; here one is called by a neutral name.
  await page.route('**/connect-plugins/**/fields', async (route) => {
    const response = await route.fetch();
    const json = await response.json();
    json.items = json.items.map((f: { name: string }) => (f.name === 'connection.password' ? { ...f, name: 'connection.pin' } : f));
    await route.fulfill({ response, json });
  });
  await page.goto('/c/atelier/connect');
  await page.getByTestId('connector-create').click();
  await plugin(page, 'JdbcSinkConnector').click();
  await page.getByTestId('connector-create-name').fill('e2e-secret-sink');
  await field(page, 'connection.url').fill('jdbc:postgresql://pg.e2e:5432/db');
  await page.getByTestId('connector-create-more').locator('summary').click();
  await expect(field(page, 'connection.pin')).toHaveAttribute('type', 'password');
  await field(page, 'connection.pin').fill(secret);
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-preview')).toBeVisible();

  await page.getByTestId('action-api-toggle').click();
  const body = page.getByTestId('action-api-body');
  await expect(body).toContainText('"connection.url": "jdbc:postgresql://pg.e2e:5432/db"');
  await expect(body).toContainText('"connection.pin": "<saisi à l’exécution>"');
  // The block only: the server masks its preview by the type that the real plugin declares, which does not know this renamed field.
  await expect(page.getByTestId('action-api')).not.toContainText(secret);
});

// A sink with a secret, made behind the interface: the page edits it from there.
async function sinkWithSecret(page: Page, secret: string) {
  await act(page, {
    kind: 'connector.create',
    connect: 'main',
    connector: 'e2e-secret-sink',
    plugin: 'io.confluent.connect.jdbc.JdbcSinkConnector',
    settings: { 'connection.url': 'jdbc:postgresql://pg.e2e:5432/db', 'connection.password': secret, topics: 'orders' },
  });
}

test('a configuration is changed without losing its secret, which is changed only by typing it again', async ({ page }) => {
  const secret = 'e2e-kept-s3cret-do-not-leak';
  const typed = 'e2e-typed-again-do-not-leak';
  await sinkWithSecret(page, secret);
  await page.goto(connectorUrl('atelier', 'main', 'e2e-secret-sink', 'config', { config: 'raw' }));
  await expect(page.getByTestId('connector-name')).toHaveText('e2e-secret-sink');
  await page.getByTestId('connector-action-edit').click();
  await expect(page.getByTestId('action-panel')).toContainText('Modifier la configuration de e2e-secret-sink');

  // The editor holds the configuration as it is read: the secret masked, and nothing else of it.
  const editor = page.getByTestId('connector-config-json');
  const start = JSON.parse(await editor.inputValue());
  expect(start['connection.password']).toBe('********');
  expect(start['insert.mode']).toBeUndefined();
  expect(start.topics).toBe('orders');
  expect(await editor.inputValue()).not.toContain(secret);
  await expect(page.getByTestId('connector-config-secret-help')).toContainText('garde sa valeur');

  // Sent back as it was: nothing to change.
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-blocker-no_change')).toBeVisible();
  await expect(page.getByTestId('action-confirm')).toBeDisabled();

  // Another setting changed, one added, one removed: the secret kept is no change.
  const next = { ...start, 'insert.mode': 'upsert', 'batch.size': '3000' } as Record<string, string>;
  delete next.topics;
  await editor.fill(JSON.stringify(next, null, 2));
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'connector.config');
  const change = (key: string) => page.locator(`[data-testid="plan-connector-change"][data-key="${key}"]`);
  await expect(change('insert.mode')).toHaveAttribute('data-kind', 'added');
  await expect(change('batch.size')).toHaveAttribute('data-kind', 'added');
  await expect(change('topics')).toHaveAttribute('data-kind', 'removed');
  await expect(change('connection.password')).toHaveCount(0);
  await expect(page.getByTestId('plan-connector-config')).not.toContainText('changée');
  await expect(page.getByTestId('plan-connector-config-count')).toContainText('3 clés touchées');
  await expect(page.getByTestId('action-preview')).not.toContainText(secret);
  expect((await read(page, 'e2e-secret-sink')).config['insert.mode']).toBeUndefined();
  await page.screenshot({ path: 'test-results/connect/config-diff.png' });

  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(page.getByTestId('action-done')).toContainText('main/e2e-secret-sink');
  // Read again: the change is there, and the secret still is one that Connect holds, as the mask says.
  const after = (await read(page, 'e2e-secret-sink')).config;
  expect([after['insert.mode'], after['batch.size'], after.topics, after['connection.password']]).toEqual(['upsert', '3000', undefined, '********']);
  await expect(page.getByTestId('connector-config-raw')).toContainText('"insert.mode": "upsert"');
  await expect(page.getByTestId('connector-config-raw')).toContainText('"connection.password": "********"');

  // A secret typed again is a change, whose value is not shown.
  await page.getByTestId('connector-action-edit').click();
  const again = JSON.parse(await page.getByTestId('connector-config-json').inputValue());
  expect(again['connection.password']).toBe('********');
  again['connection.password'] = typed;
  await page.getByTestId('connector-config-json').fill(JSON.stringify(again, null, 2));
  await page.getByTestId('action-preview-button').click();
  await expect(change('connection.password')).toHaveAttribute('data-kind', 'changed');
  await expect(change('connection.password')).toContainText('changée');
  await expect(change('connection.password')).toContainText('valeur non montrée');
  await expect(page.locator('[data-testid="plan-connector-change"]')).toHaveCount(1);
  await expect(page.getByTestId('action-preview')).not.toContainText(typed);
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(page.getByTestId('connector-config-raw')).toContainText('"connection.password": "********"');

  // A part of a masked value is refused, in words: the secret is typed whole.
  await page.getByTestId('connector-action-edit').click();
  const part = JSON.parse(await page.getByTestId('connector-config-json').inputValue());
  part['connection.password'] = '********x';
  await page.getByTestId('connector-config-json').fill(JSON.stringify(part, null, 2));
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-error')).toContainText('ressaisissez le secret en entier');
  await expect(page.getByTestId('action-preview')).toHaveCount(0);

  // Neither value went to the journal or to the trail.
  const trail = await (await page.request.get('/api/v1/audit?cluster=atelier&limit=100')).text();
  expect(trail).not.toContain(secret);
  expect(trail).not.toContain(typed);
  await page.goto('/c/atelier/journal');
  await view(page, 'audit-view-table');
  // The line of the change of insert.mode, which the later one of the secret holds in its settings and not in its changes:
  // what changed is read once it is chosen.
  const written = (JSON.parse(trail) as { id: number; action: string; target?: string; details?: unknown }[]).find((e) => e.action === 'action.connector.config' && e.target === 'atelier/main/e2e-secret-sink' && JSON.stringify(e.details).includes('"key":"insert.mode"'));
  const entry = page.locator(`[data-testid="journal-entry"][data-id="${written!.id}"]`);
  await expect(entry).toContainText('Configuration d’un connecteur modifiée');
  await entry.click();
  await expect(page.getByTestId('plan-connector-config')).toContainText('insert.mode');
});

// The equivalent call of the panel, read from the page, and the request that the click sends.
const executing = (page: Page) => page.waitForRequest((r) => r.url().endsWith('/actions/execute') && r.method() === 'POST');
const shownBody = async (page: Page) => {
  if (!(await page.getByTestId('action-api-body').isVisible())) await page.getByTestId('action-api-toggle').click();
  return JSON.parse(await page.getByTestId('action-api-body').innerText());
};

test('the equivalent call of a change that keeps its secret is what the button sends, the mask included', async ({ page }) => {
  const secret = 'e2e-call-s3cret-do-not-leak';
  await sinkWithSecret(page, secret);
  await page.goto(connectorUrl('atelier', 'main', 'e2e-secret-sink', 'config', { config: 'raw' }));
  await page.getByTestId('connector-action-edit').click();
  const editor = page.getByTestId('connector-config-json');
  const next = { ...JSON.parse(await editor.inputValue()), 'insert.mode': 'upsert' };
  expect(next['connection.password']).toBe('********');
  await editor.fill(JSON.stringify(next, null, 2));
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-preview')).toBeVisible();
  const shown = await shownBody(page);
  // The mask is no secret: it is shown as it is, and nothing asks for a value to be put back.
  expect(shown.settings['connection.password']).toBe('********');
  await expect(page.getByTestId('action-api-note')).not.toContainText('Remplacez');
  const sent = executing(page);
  await page.getByTestId('action-confirm').click();
  expect((await sent).postDataJSON()).toEqual(shown);
});

test('the equivalent call of a creation that types a secret differs from what is sent only where the secret is, and says to replace it', async ({ page }) => {
  const secret = 'e2e-call-typed-s3cret-do-not-leak';
  await page.goto('/c/atelier/connect');
  await page.getByTestId('connector-create').click();
  await plugin(page, 'JdbcSinkConnector').click();
  await page.getByTestId('connector-create-name').fill('e2e-secret-sink');
  await field(page, 'connection.url').fill('jdbc:postgresql://pg.e2e:5432/db');
  await page.getByTestId('connector-create-more').locator('summary').click();
  await field(page, 'connection.password').fill(secret);
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-preview')).toBeVisible();
  const shown = await shownBody(page);
  expect(shown.settings['connection.password']).toBe('<saisi à l’exécution>');
  await expect(page.getByTestId('action-api-note')).toContainText('Remplacez <saisi à l’exécution> par la valeur réelle (mot de passe ou secret) avant d’envoyer.');
  await expect(page.getByTestId('action-api')).not.toContainText(secret);
  const sent = executing(page);
  await page.getByTestId('action-confirm').click();
  const posted = (await sent).postDataJSON();
  expect(posted.settings['connection.password']).toBe(secret);
  expect({ ...posted, settings: { ...posted.settings, 'connection.password': shown.settings['connection.password'] } }).toEqual(shown);
});

// secret_settings of atelier names `topic.prefix` (a setting of the plugin of a source) and `dialect.salt` (one that no
// plugin defines): no name says they are secrets, the server does, and the page hides them as it does a password.
test('a setting named in secret_settings is hidden in its field and in the equivalent call of a creation, and a neutral one is not', async ({ page }) => {
  const prefix = 'e2e-prefix-s3cret-do-not-leak';
  const salt = 'e2e-salt-s3cret-do-not-leak';
  await page.goto('/c/atelier/connect');
  await page.getByTestId('connector-create').click();
  await plugin(page, 'JdbcSourceConnector').click();
  await page.getByTestId('connector-create-name').fill('e2e-secret-sink');
  await field(page, 'connection.url').fill('jdbc:postgresql://pg.e2e:5432/db');
  await page.getByTestId('connector-create-more').locator('summary').click();
  // Typed in a field of the plugin: the server says it is a secret, the field is masked (a neutral one is not).
  await expect(field(page, 'topic.prefix')).toHaveAttribute('type', 'password');
  await expect(field(page, 'mode')).toHaveAttribute('type', 'text');
  await field(page, 'topic.prefix').fill(prefix);
  await field(page, 'mode').fill('bulk');
  // Typed by hand, in the JSON: no field of the plugin, the plan says it.
  await page.getByTestId('connector-create-json').fill(JSON.stringify({ 'dialect.salt': salt, 'dialect.plain': 'visible-value' }));
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-preview')).toBeVisible();
  for (const key of ['topic.prefix', 'dialect.salt']) await expect(page.locator(`[data-testid="plan-connector-setting"][data-key="${key}"]`)).toContainText('********');
  await expect(page.locator('[data-testid="plan-connector-setting"][data-key="dialect.plain"]')).toContainText('visible-value');
  await expect(page.getByTestId('action-preview')).not.toContainText(prefix);
  await expect(page.getByTestId('action-preview')).not.toContainText(salt);

  const shown = await shownBody(page);
  expect(shown.settings['topic.prefix']).toBe('<saisi à l’exécution>');
  expect(shown.settings['dialect.salt']).toBe('<saisi à l’exécution>');
  expect(shown.settings['mode']).toBe('bulk');
  expect(shown.settings['dialect.plain']).toBe('visible-value');
  await expect(page.getByTestId('action-api')).not.toContainText(prefix);
  await expect(page.getByTestId('action-api')).not.toContainText(salt);
  await expect(page.getByTestId('action-api-note')).toContainText('Remplacez <saisi à l’exécution>');
});

test('a setting named in secret_settings is hidden in the equivalent call of a change that types it again, and a neutral one is not', async ({ page }) => {
  const first = 'e2e-salt-first-s3cret-do-not-leak';
  const again = 'e2e-salt-again-s3cret-do-not-leak';
  await act(page, {
    kind: 'connector.create',
    connect: 'main',
    connector: 'e2e-secret-sink',
    plugin: 'io.confluent.connect.jdbc.JdbcSinkConnector',
    settings: { 'connection.url': 'jdbc:postgresql://pg.e2e:5432/db', 'dialect.salt': first, 'dialect.plain': 'visible-value', topics: 'orders' },
  });
  const config = (await read(page, 'e2e-secret-sink')).config;
  expect(config['dialect.salt']).toBe('********');
  expect(config['dialect.plain']).toBe('visible-value');
  await page.goto(connectorUrl('atelier', 'main', 'e2e-secret-sink', 'config', { config: 'raw' }));
  await page.getByTestId('connector-action-edit').click();
  const editor = page.getByTestId('connector-config-json');
  const next = { ...JSON.parse(await editor.inputValue()), 'dialect.salt': again, 'dialect.plain': 'other-visible-value' };
  await editor.fill(JSON.stringify(next, null, 2));
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-preview')).toBeVisible();
  const change = (key: string) => page.locator(`[data-testid="plan-connector-change"][data-key="${key}"]`);
  await expect(change('dialect.salt')).toContainText('valeur non montrée');
  await expect(change('dialect.plain')).toContainText('other-visible-value');
  await expect(page.getByTestId('action-preview')).not.toContainText(again);

  const shown = await shownBody(page);
  expect(shown.settings['dialect.salt']).toBe('<saisi à l’exécution>');
  expect(shown.settings['dialect.plain']).toBe('other-visible-value');
  await expect(page.getByTestId('action-api')).not.toContainText(again);
  await expect(page.getByTestId('action-api')).not.toContainText(first);
});

test('a connector is deleted after its name is typed again, and what stays is said', async ({ page }) => {
  await act(page, { kind: 'connector.create', connect: 'main', connector: 'e2e-file-source', plugin: 'org.apache.kafka.connect.file.FileStreamSourceConnector', settings: { topic: 'orders', file: '/tmp/e2e-gone.txt' } });
  await page.goto(connectorUrl('atelier', 'main', 'e2e-file-source'));
  await expect(page.getByTestId('connector-name')).toHaveText('e2e-file-source');
  await page.getByTestId('connector-action-delete').click();
  await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'connector.delete');
  // What it is now, and what it will be; what stays is said before anything is asked.
  await expect(page.getByTestId('plan-connect-connector')).toContainText('En cours');
  await expect(page.getByTestId('plan-connect-connector')).toContainText('1 tâche sur main');
  await expect(page.getByTestId('plan-connect-connector')).toContainText('supprimé');
  await expect(page.getByTestId('action-help')).toContainText('Ne touche ni aux topics ni aux offsets');
  await expect(page.getByTestId('action-retype')).toContainText('e2e-file-source');
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
  await page.getByTestId('action-typed').fill('e2e-file');
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
  expect((await page.request.get('/api/v1/clusters/atelier/connect/main/e2e-file-source')).ok()).toBe(true);
  await page.screenshot({ path: 'test-results/connect/delete.png' });

  await page.getByTestId('action-typed').fill('e2e-file-source');
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(page.getByTestId('action-done')).toContainText('Connecteur supprimé');
  // Back to the list, where the connector is no more.
  await expect(page).toHaveURL((u) => u.pathname === '/c/atelier/connect');
  await view(page, 'connect-view-table');
  await expect(row(page, 'e2e-file-source')).toHaveCount(0);
  // There is no invitation to pick one any more: the column shows a connector of the list, or says the one of the address is gone.
  await view(page, 'connect-view-draw');
  await expect(page.getByTestId('connector-side-name').or(page.getByTestId('connector-gone'))).toBeVisible();
  await expect(row(page, 'e2e-file-source')).toHaveCount(0);
  expect((await page.request.get('/api/v1/clusters/atelier/connect/main/e2e-file-source')).status()).toBe(404);

  await page.goto('/c/atelier/journal');
  await view(page, 'audit-view-table');
  const entry = page.locator('[data-testid="journal-entry"][data-action="action.connector.delete"][data-target="main/e2e-file-source"]').first();
  await expect(entry).toContainText('Connecteur supprimé');
  await entry.click();
  await expect(page.getByTestId('plan-connect-delete')).toContainText('supprimé');
});

test('the topic that a source names in `topic` (singular) is one of the topics of its page', async ({ page }) => {
  await act(page, { kind: 'connector.create', connect: 'main', connector: 'e2e-file-source', plugin: 'org.apache.kafka.connect.file.FileStreamSourceConnector', settings: { topic: 'orders', file: '/tmp/e2e-topic.txt' } });
  await page.goto(connectorUrl('atelier', 'main', 'e2e-file-source', 'config', { config: 'raw' }));
  await expect(page.getByTestId('connector-config')).toContainText('/tmp/e2e-topic.txt');
  await expect.poll(async () => (await read(page, 'e2e-file-source')).config?.topic).toBe('orders');
  await page.goto(connectorUrl('atelier', 'main', 'e2e-file-source', 'flow', { flow: 'table' }));
  await expect(page.getByTestId('connector-no-topics')).toHaveCount(0);
  // One line per consumer group that reads it: every line is of `orders`.
  const lines = page.getByTestId('connector-flow-topic');
  await expect(lines.first()).toBeVisible();
  expect(new Set((await lines.allInnerTexts()).map((x) => x.replace('↗', '').trim()))).toEqual(new Set(['orders']));
});
