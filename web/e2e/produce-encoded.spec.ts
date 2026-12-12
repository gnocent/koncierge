import { test, expect, type Page } from '@playwright/test';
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
  await expect(page.getByTestId('produce-value-mode')).toBeVisible();
}

const block = (page: Page, id: string) => page.getByTestId(id);
const pressed = (page: Page, id: string) => expect(block(page, id)).toHaveAttribute('aria-pressed', 'true');
const preview = (page: Page) => page.getByTestId('action-preview-button').click();
const version = async (page: Page, subject: string, v: number | 'latest') => (await (await page.request.get(`${url}/schemas/${subject}/versions/${v}`)).json()) as { id: number; type: string; messages?: string[] };

/** Takes a subject of the registry that is not the topic's: it is picked in the list, not typed. */
async function subject(page: Page, role: 'value' | 'key', name: string) {
  await block(page, `produce-${role}-mode-schema`).click();
  // No subject is named after this topic: the list of the registry comes straight.
  await expect(block(page, `produce-${role}-subjects`)).toBeVisible();
  await block(page, `produce-${role}-subjects-${name}`).click();
}

test('the subject of the topic is proposed, with its versions as blocks, and the preview says the id', async ({ page }) => {
  // `orders` has orders-key and orders-value (two versions): nothing is written, only previewed.
  await page.goto(`${base}/t/orders?tab=messages`);
  await msgSide(page, 'produce');
  await pressed(page, 'produce-value-mode-raw');
  await expect(block(page, 'produce-value-subject')).toHaveCount(0);

  await block(page, 'produce-value-mode-schema').click();
  await pressed(page, 'produce-value-subject-proposed');
  await expect(block(page, 'produce-value-subject-proposed')).toContainText('orders-value');
  await expect(block(page, 'produce-value-subject-proposed')).toContainText('proposé');
  await pressed(page, 'produce-value-version-latest');
  await expect(block(page, 'produce-value-version-latest')).toContainText('v2');
  await expect(block(page, 'produce-value-version-2')).toBeVisible();
  await expect(block(page, 'produce-value-version-1')).toBeVisible();
  await expect(block(page, 'produce-value-version-words')).toHaveText('Avro');
  // The text typed is JSON now.
  await expect(page.getByText('Valeur (JSON)')).toBeVisible();

  // The same for the key, which is facultative: the preview waits for the value.
  await block(page, 'produce-key-mode-schema').click();
  await pressed(page, 'produce-key-subject-proposed');
  await expect(block(page, 'produce-key-subject-proposed')).toContainText('orders-key');

  await page.getByTestId('produce-key').fill('"K-1"');
  await page.getByTestId('produce-value').fill(order);
  await block(page, 'produce-value-version-1').click();
  await block(page, 'produce-value-version-latest').click();
  await preview(page);
  const ids = { value: (await version(page, 'orders-value', 2)).id, key: (await version(page, 'orders-key', 'latest')).id };
  await expect(page.getByTestId('plan-schema-subject-value')).toHaveText('orders-value · v2');
  await expect(page.getByTestId('plan-schema-subject-key')).toHaveText('orders-key · v1');
  await expect(page.getByTestId('plan-schema-id-value')).toHaveText(String(ids.value));
  await expect(page.getByTestId('plan-schema-id-key')).toHaveText(String(ids.key));
  await expect(page.getByTestId('plan-schema-format-value')).toHaveText('Avro');
  await expect(page.getByTestId('plan-schema-size-value')).toContainText(/\d+ B \(dont 5 d’en-tête\)/);
  await page.screenshot({ path: 'test-results/produce-encoded/preview.png' });
});

test('the encoded size is aligned in the column of its side, like the cells above it', async ({ page }) => {
  await page.goto(`${base}/t/orders?tab=messages`);
  await msgSide(page, 'produce');
  await block(page, 'produce-value-mode-schema').click();
  await page.getByTestId('produce-value').fill(order);
  await preview(page);
  const align = (id: string) => page.getByTestId(id).evaluate((td) => getComputedStyle(td).textAlign);
  const size = await align('plan-schema-size-value');
  expect(size).toBe(await align('plan-schema-id-value'));
  expect(size).toBe(await align('plan-schema-subject-value'));
});

test('an Avro value by a subject picked in the registry is written, and read back decoded', async ({ page }) => {
  const topic = await newTopic(page);
  await openForm(page, topic);
  await subject(page, 'value', 'orders-value');
  await pressed(page, 'produce-value-version-latest');
  await subject(page, 'key', 'orders-key');
  await page.getByTestId('produce-key').fill('"K-1"');
  await page.getByTestId('produce-value').fill(order);
  await preview(page);

  const id = (await version(page, 'orders-value', 'latest')).id;
  await expect(page.getByTestId('plan-schema-id-value')).toHaveText(String(id));
  await expect(page.getByTestId('plan-schema-subject-value')).toHaveText('orders-value · v2');
  await expect(page.getByTestId('action-blocker-encode_failed')).toHaveCount(0);
  // What goes in the journal and the preview is the size of the bytes written, not of the text typed.
  await expect(page.getByTestId('plan-schema-size-value')).not.toContainText(`${order.length} B`);
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-done')).toContainText('Message écrit');

  await page.getByTestId('action-done').getByRole('link').click();
  await expect(page.getByTestId('message-0')).toBeVisible();
  await page.getByTestId('message-0').getByRole('button').first().click();
  await expect(page.getByTestId('message-0').getByTestId('message-schema').first()).toHaveText(`Avro · orders-value v2 · id ${id}`);
  const json = page.getByTestId('message-0').getByTestId('message-json').first();
  await expect(json).toContainText('"id": "O-1"');
  await expect(json).toContainText('"channel": "web"');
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
  await subject(page, 'value', 'orders-value');
  const end = async () => (await (await page.request.get(`${url}/topics/${topic}/log`)).json()).partitions[0].end;

  // A field the schema does not have.
  await page.getByTestId('produce-value').fill(order.replace('"channel":"web"', '"channel":"web","colour":"red"'));
  await preview(page);
  await expect(page.getByTestId('action-blocker-encode_failed')).toContainText('Valeur refusée par le schéma');
  await expect(page.getByTestId('action-blocker-encode_failed')).toContainText('colour');
  await expect(page.getByTestId('action-confirm')).toBeDisabled();

  // A field of the wrong type: the amount is a number.
  await page.getByTestId('produce-value').fill(order.replace('12.5', '"12,5"'));
  await preview(page);
  await expect(page.getByTestId('action-blocker-encode_failed')).toContainText('amount');
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
  await page.screenshot({ path: 'test-results/produce-encoded/refused.png' });

  // Text that is not JSON, and an empty value.
  await page.getByTestId('produce-value').fill('{"id":');
  await preview(page);
  await expect(page.getByTestId('action-blocker-encode_failed')).toContainText('JSON');
  await page.getByTestId('produce-value').fill('');
  await preview(page);
  await expect(page.getByTestId('action-blocker-encode_failed')).toBeVisible();
  expect(await end()).toBe(0);
});

test('a Protobuf subject offers its messages, the one picked is the one encoded', async ({ page }) => {
  const topic = await newTopic(page);
  await openForm(page, topic);
  await subject(page, 'value', 'payments-value');
  const msg = (await version(page, 'payments-value', 'latest')).messages ?? [];
  expect(msg).toEqual(['shop.payments.Payment']);
  await expect(block(page, 'produce-value-version-words')).toHaveText('Protobuf');
  await pressed(page, `produce-value-message-${msg[0]}`);
  await page.getByTestId('produce-value').fill(payment);
  await preview(page);
  await expect(page.getByTestId('plan-schema-format-value')).toHaveText('Protobuf · shop.payments.Payment');
  await expect(page.getByTestId('plan-schema-subject-value')).toHaveText('payments-value · v1');
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-done')).toContainText('Message écrit');

  const r = await page.request.get(`${url}/topics/${topic}/messages?partition=0&offset=0&limit=1`);
  const m = (await r.json()).items[0] as { value: { text: string; schema?: { type: string } } };
  expect(m.value.schema?.type).toBe('PROTOBUF');
  expect(m.value.text).toContain('"order_id": "O-1"');
  await page.screenshot({ path: 'test-results/produce-encoded/protobuf.png' });
});

test('a JSON Schema subject checks the JSON: one that does not conform is refused with its field, one that does is written', async ({ page }) => {
  const topic = await newTopic(page);
  await openForm(page, topic);
  await subject(page, 'value', 'clickstream-value');
  await expect(block(page, 'produce-value-version-words')).toHaveText('JSON Schema');
  const end = async () => (await (await page.request.get(`${url}/topics/${topic}/log`)).json()).partitions[0].end;

  // `page` is a string in the schema, and `session` is required.
  await page.getByTestId('produce-value').fill('{"session":"s-1","page":123}');
  await preview(page);
  await expect(page.getByTestId('action-blocker-encode_failed')).toContainText('Valeur refusée par le schéma');
  await expect(page.getByTestId('action-blocker-encode_failed')).toContainText('page');
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
  await page.getByTestId('produce-value').fill('{"page":"/home"}');
  await preview(page);
  await expect(page.getByTestId('action-blocker-encode_failed')).toContainText('session');
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
  expect(await end()).toBe(0);

  // One that conforms: no warning of an unchecked JSON, any more, and the write goes through.
  await page.getByTestId('produce-value').fill('{"session":"s-1","page":"/home"}');
  await preview(page);
  await expect(page.getByTestId('action-blocker-encode_failed')).toHaveCount(0);
  await expect(page.locator('[data-testid^="action-warning-"]')).toHaveCount(0);
  await expect(page.getByTestId('plan-schema-format-value')).toHaveText('JSON Schema');
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-done')).toContainText('Message écrit');
  expect(await end()).toBe(1);
});

test('a cluster without a registry has no choice of encoding', async ({ page }) => {
  // `relais` is open to the writing of messages and declares no registry (`wide` is open to actions alone: its button is off).
  const r = await page.request.get('/api/v1/clusters/relais/topics?limit=1');
  const name = (await r.json()).items[0].name as string;
  await page.goto(`/c/relais/t/${name}?tab=messages`);
  await msgSide(page, 'produce');
  await expect(page.getByTestId('produce-value')).toBeVisible();
  await expect(page.getByTestId('produce-value-mode')).toHaveCount(0);
  await expect(page.getByTestId('produce-key-mode')).toHaveCount(0);
});
