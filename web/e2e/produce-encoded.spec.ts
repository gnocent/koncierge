import { test, expect, type Locator, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { msgSide } from './donnees-helpers';

// A message produced with a schema of the registry (v14, lot 1, point 3): the value and
// the key are picked as blocks, the JSON typed is encoded, the preview says the id and the
// encoded size. `atelier` is the cluster open to actions that declares the simulated registry;
// its subjects (orders-key/-value, payments-value, clickstream-value) are shared with the other
// specs, so nothing is registered here. What is written goes to topics of its own.
const base = '/c/atelier';
const url = '/api/v1/clusters/atelier';
const stamp = Date.now().toString(36);
let serial = 0;

const order = '{"id":"O-1","customer":"C-1","amount":12.5,"currency":"EUR","channel":"web"}';
const payment = '{"id":"P-1","order_id":"O-1","amount":{"currency":"EUR","units":12,"nanos":0},"method":"card"}';

test.beforeEach(async ({ page }) => {
  await login(page);
});

async function newTopic(page: Page) {
  const topic = `encoded-${stamp}-${serial++}`;
  await act(page, { kind: 'topic.create', topic, partitions: 1, replication: 3 });
  return topic;
}

async function openForm(page: Page, topic: string) {
  await page.goto(`${base}/t/${topic}?tab=messages`);
  await msgSide(page, 'produce');
  await expect(page.getByTestId('messages-say-format')).toBeVisible();
}

/** Opens or closes the panel of « comme » in the sentence: the formats and the schemas of the value and of the key. */
async function formatPanel(page: Page, open = true) {
  const panel = page.getByTestId('messages-panel-format');
  if ((await panel.isVisible()) !== open) await page.getByTestId('messages-say-format').click();
  await expect(panel).toHaveCount(open ? 1 : 0);
}

/** Types a value as JSON: the form of a schema takes it pasted, an untouched message gives its place. */
async function pasteValue(page: Page, json: string) {
  await page.getByTestId('produce-paste').click();
  await page.getByTestId('produce-paste-text').fill(json);
  await page.getByTestId('produce-paste-add').click();
}

/** The preview asked to the server, then its table: subject, id, format and bytes. */
async function previewTable(page: Page) {
  await preview(page);
  await page.getByTestId('produce-table-toggle').click();
}

/** From the preview, what the write does, then the write. */
async function write(page: Page) {
  await page.getByTestId('produce-continue').click();
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('produce-written')).toContainText('message écrit');
}

const block = (page: Page, id: string) => page.getByTestId(id);
const pressed = (page: Page, id: string) => expect(block(page, id)).toHaveAttribute('aria-pressed', 'true');
const preview = (page: Page) => page.getByTestId('action-preview-button').click();
const version = async (page: Page, subject: string, v: number | 'latest') => (await (await page.request.get(`${url}/schemas/${subject}/versions/${v}`)).json()) as { id: number; type: string; messages?: string[] };

/** Takes a subject of the registry that is not the topic's: its format, then the subject in the list. */
async function subject(page: Page, role: 'value' | 'key', format: 'avro' | 'jsonschema' | 'protobuf', name: string) {
  await formatPanel(page);
  await block(page, `produce-${role}-format-${format}`).click();
  // No subject is named after this topic: the list of the registry comes straight.
  await expect(block(page, `produce-${role}-subjects`)).toBeVisible();
  await block(page, `produce-${role}-subjects-${name}`).click();
}

test('the subject of the topic is proposed, with its versions as blocks, and the preview says the id', async ({ page }) => {
  // `orders` has orders-key and orders-value (two versions): nothing is written, only previewed.
  await page.goto(`${base}/t/orders?tab=messages`);
  await msgSide(page, 'produce');
  // A topic whose value and key have a schema is written by them, without a click.
  await expect(page.getByTestId('messages-say-format')).toContainText('Avro');
  await expect(page.getByTestId('messages-say-format')).toContainText('schéma v2');
  await formatPanel(page);
  await pressed(page, 'produce-value-format-avro');
  await pressed(page, 'produce-value-subject-proposed');
  await expect(block(page, 'produce-value-subject-proposed')).toHaveText('orders-value');
  await pressed(page, 'produce-value-version-latest');
  await expect(block(page, 'produce-value-version-latest')).toHaveText('2, la dernière');
  await expect(block(page, 'produce-value-version-1')).toBeVisible();
  // The same for the key, which is facultative: the preview waits for the value.
  await pressed(page, 'produce-key-subject-proposed');
  await expect(block(page, 'produce-key-subject-proposed')).toHaveText('orders-key');
  await block(page, 'produce-value-version-1').click();
  await pressed(page, 'produce-value-version-1');
  await block(page, 'produce-value-version-latest').click();
  await pressed(page, 'produce-value-version-latest');
  await formatPanel(page, false);
  // The value is typed on the lines of its schema; the key is JSON text.
  await expect(page.getByTestId('produce-field-customer')).toBeVisible();
  await expect(page.getByTestId('produce-line-key')).toContainText('JSON');

  await pasteValue(page, order);
  await expect(page.getByTestId('produce-field-customer')).toHaveValue('C-1');
  await page.getByTestId('produce-key').fill('"K-1"');
  await previewTable(page);
  const ids = { value: (await version(page, 'orders-value', 2)).id, key: (await version(page, 'orders-key', 'latest')).id };
  await expect(page.getByTestId('produce-preview-value-schema')).toHaveText(`orders-value v2 · id ${ids.value} · Avro`);
  await expect(page.getByTestId('produce-preview-key-schema')).toHaveText(`orders-key v1 · id ${ids.key} · Avro`);
  await expect(page.getByTestId('produce-preview-bytes-0')).toContainText(/\d+ o/);
});

test('the encoded size is aligned in the column of its side, like the cells above it', async ({ page }) => {
  await page.goto(`${base}/t/orders?tab=messages`);
  await msgSide(page, 'produce');
  await expect(page.getByTestId('produce-field-customer')).toBeVisible();
  // No key is typed: the message goes without one, and nothing refuses it for the schema of the keys.
  await pasteValue(page, order);
  await previewTable(page);
  const align = (cell: Locator) => cell.evaluate((e) => getComputedStyle(e).textAlign);
  const header = page.getByTestId('produce-preview-table').getByRole('columnheader', { name: 'Octets' });
  expect(await align(page.getByTestId('produce-preview-bytes-0'))).toBe(await align(header));
});

test('an Avro value by a subject picked in the registry is written, and read back decoded', async ({ page }) => {
  const topic = await newTopic(page);
  await openForm(page, topic);
  await subject(page, 'value', 'avro', 'orders-value');
  await pressed(page, 'produce-value-version-latest');
  await subject(page, 'key', 'avro', 'orders-key');
  await pressed(page, 'produce-key-version-latest');
  await formatPanel(page, false);
  await expect(page.getByTestId('produce-field-customer')).toBeVisible();
  await pasteValue(page, order);
  await page.getByTestId('produce-key').fill('"K-1"');
  await previewTable(page);

  const id = (await version(page, 'orders-value', 'latest')).id;
  await expect(page.getByTestId('produce-preview-value-schema')).toHaveText(`orders-value v2 · id ${id} · Avro`);
  await expect(page.getByTestId('produce-preview-conformity-0')).toContainText('conforme');
  // What goes in the journal and the preview is the size of the bytes written, not of the text typed.
  await expect(page.getByTestId('produce-preview-bytes-0')).not.toContainText(`${order.length} o`);
  await write(page);

  await page.getByTestId('produce-result-read-0').click();
  await page.getByTestId('message-row-0-0').click();
  const detail = page.getByTestId('message-detail');
  await expect(detail.getByTestId('message-schema')).toHaveText(`Avro · orders-value v2 · id ${id}`);
  const json = detail.getByTestId('message-json');
  await expect(json).toContainText('O-1');
  await expect(json).toContainText('channel');
  await expect(json).toContainText('web');
  await page.screenshot({ path: 'test-results/produce-encoded/read-back.png' });

  const r = await page.request.get(`${url}/topics/${topic}/messages?partition=0&offset=0&limit=1`);
  const m = (await r.json()).items[0] as { key: { text: string; schema?: { id: number; type: string } }; value: { schema?: { id: number; subject: string } } };
  expect(m.value.schema).toMatchObject({ id, subject: 'orders-value' });
  expect(m.key.schema).toMatchObject({ id: (await version(page, 'orders-key', 'latest')).id, type: 'AVRO' });
  expect(m.key.text).toContain('K-1');
});

test('a JSON the schema refuses names the field, and nothing can be written', async ({ page }) => {
  const topic = await newTopic(page);
  await openForm(page, topic);
  await subject(page, 'value', 'avro', 'orders-value');
  await formatPanel(page, false);
  const end = async () => (await (await page.request.get(`${url}/topics/${topic}/log`)).json()).partitions[0].end;
  const cause = page.getByTestId('produce-cause-value');
  const go = page.getByTestId('action-preview-button');

  // A field the schema does not have: the lines cannot hold it, the value stays a text, and the cause names the field.
  await expect(page.getByTestId('produce-field-customer')).toBeVisible();
  await pasteValue(page, order.replace('"channel":"web"', '"channel":"web","colour":"red"'));
  await expect(cause).toContainText('colour');
  await expect(go).toBeDisabled();
  await expect(page.getByTestId('action-confirm')).toHaveCount(0);

  // A field of the wrong type: the amount is a number.
  await page.getByTestId('produce-value').fill(order.replace('12.5', '"12,5"'));
  await expect(cause).toContainText('amount');
  await expect(go).toBeDisabled();
  await page.screenshot({ path: 'test-results/produce-encoded/refused.png' });

  // Text that is not JSON, and an empty value.
  await page.getByTestId('produce-value').fill('{"id":');
  await expect(cause).toContainText('JSON');
  await expect(go).toBeDisabled();
  await page.getByTestId('produce-value').fill('');
  await expect(go).toBeDisabled();
  await expect(page.getByTestId('action-confirm')).toHaveCount(0);
  expect(await end()).toBe(0);
});

test('a Protobuf subject offers its messages, the one picked is the one encoded', async ({ page }) => {
  const topic = await newTopic(page);
  await openForm(page, topic);
  await subject(page, 'value', 'protobuf', 'payments-value');
  const msg = (await version(page, 'payments-value', 'latest')).messages ?? [];
  expect(msg).toEqual(['shop.payments.Payment']);
  await pressed(page, 'produce-value-format-protobuf');
  await pressed(page, `produce-value-message-${msg[0]}`);
  await formatPanel(page, false);
  await page.getByTestId('produce-value').fill(payment);
  await previewTable(page);
  await expect(page.getByTestId('produce-preview-value-schema')).toContainText('payments-value v1');
  await expect(page.getByTestId('produce-preview-value-schema')).toContainText('Protobuf · shop.payments.Payment');
  await write(page);

  const r = await page.request.get(`${url}/topics/${topic}/messages?partition=0&offset=0&limit=1`);
  const m = (await r.json()).items[0] as { value: { text: string; schema?: { type: string } } };
  expect(m.value.schema?.type).toBe('PROTOBUF');
  expect(m.value.text).toContain('"order_id": "O-1"');
  await page.screenshot({ path: 'test-results/produce-encoded/protobuf.png' });
});

test('a JSON Schema subject checks the JSON: one that does not conform is refused with its field, one that does is written', async ({ page }) => {
  const topic = await newTopic(page);
  await openForm(page, topic);
  await subject(page, 'value', 'jsonschema', 'clickstream-value');
  await pressed(page, 'produce-value-format-jsonschema');
  await formatPanel(page, false);
  const end = async () => (await (await page.request.get(`${url}/topics/${topic}/log`)).json()).partitions[0].end;

  const cause = page.getByTestId('produce-cause-value');
  const go = page.getByTestId('action-preview-button');
  // `page` is a string in the schema, and `session` is required.
  await expect(page.getByTestId('produce-field-session')).toBeVisible();
  await pasteValue(page, '{"session":"s-1","page":123}');
  await expect(cause).toContainText('page');
  await expect(go).toBeDisabled();
  await page.getByTestId('produce-value').fill('{"page":"/home"}');
  await expect(cause).toContainText('session');
  await expect(go).toBeDisabled();
  expect(await end()).toBe(0);

  // One that conforms: no warning of an unchecked JSON, any more, and the write goes through.
  await page.getByTestId('produce-value').fill('{"session":"s-1","page":"/home"}');
  await previewTable(page);
  await expect(cause).toHaveCount(0);
  await expect(page.locator('[data-testid^="produce-warning-"]')).toHaveCount(0);
  await expect(page.getByTestId('produce-preview-value-schema')).toContainText('JSON Schema');
  await write(page);
  expect(await end()).toBe(1);
});

test('a cluster without a registry has no choice of encoding', async ({ page }) => {
  // `relais` is open to the writing of messages and declares no registry (`wide` is open to actions alone: its button is off).
  const r = await page.request.get('/api/v1/clusters/relais/topics?limit=1');
  const name = (await r.json()).items[0].name as string;
  await page.goto(`/c/relais/t/${name}?tab=messages`);
  await msgSide(page, 'produce');
  await expect(page.getByTestId('produce-value')).toBeVisible();
  await formatPanel(page);
  for (const role of ['value', 'key']) {
    await expect(block(page, `produce-${role}-format-text`)).toBeVisible();
    for (const f of ['avro', 'jsonschema', 'protobuf']) await expect(block(page, `produce-${role}-format-${f}`)).toHaveCount(0);
  }
});
