import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { filterBlock } from './messages-ask';

// Messages written in the wire format of the Schema Registry, read decoded. `atelier`
// declares the simulated registry (schema_registry: {sim: true}), which also has its
// orders (Avro, one message in four in the first version of the schema), payments
// (Protobuf) and clickstream (JSON Schema) written that way (e2e/serve.sh).
// What cannot be decoded is made on a topic of its own: the shared ones keep their messages.
const url = '/api/v1/clusters/atelier';
const stamp = Date.now().toString(36);

test.beforeEach(async ({ page }) => {
  await login(page);
});

interface Item {
  offset: number;
  key: { text: string; schema?: unknown };
  value: { text: string; format?: string; schema?: { type: string; subject?: string; version?: number; id: number }; undecoded?: string };
}

async function read(page: Page, topic: string, query: string): Promise<{ items: Item[]; scanned: number }> {
  const r = await page.request.get(`${url}/topics/${topic}/messages?${query}`);
  expect(r.ok(), await r.text()).toBe(true);
  return r.json();
}

/** Unfolds a message. */
const open = (page: Page, offset: number) => page.getByTestId(`message-${offset}`).getByRole('button').first().click();
const badge = (page: Page, offset: number) => page.getByTestId(`message-${offset}`).getByTestId('message-schema');

test('an Avro message is unfolded as JSON, with the badge of its schema', async ({ page }) => {
  const { items } = await read(page, 'orders', 'partition=2&offset=100&limit=20');
  const v2 = items.find((m) => m.value.schema?.version === 2);
  const v1 = items.find((m) => m.value.schema?.version === 1);
  expect(v1 && v2, 'both versions of the schema are among the first 20 messages').toBeTruthy();
  // The identifier is the registry's own.
  for (const [m, version] of [[v2!, 2], [v1!, 1]] as const) {
    const sub = await (await page.request.get(`${url}/schemas/orders-value/versions/${version}`)).json();
    expect(m.value.schema).toEqual({ subject: 'orders-value', version, id: sub.id, type: 'AVRO' });
  }

  await page.goto('/c/atelier/t/orders?tab=messages&partition=2&offset=100');
  await expect(page.getByTestId('message-100')).toBeVisible();
  await open(page, v2!.offset);
  await expect(badge(page, v2!.offset)).toHaveText(`Avro · orders-value v2 · id ${v2!.value.schema!.id}`);
  const json = page.getByTestId(`message-${v2!.offset}`).getByTestId('message-json');
  // Monospaced JSON as any other, indented, in the order of the schema, with the field the second version adds.
  expect(await json.textContent()).toMatch(/^\{\n {2}"id": "O\d+",\n {2}"customer": "C\d+",\n {2}"amount": [\d.]+,\n {2}"currency": "EUR",\n {2}"channel": "(web|app|store)"\n\}$/);
  await expect(json.locator('.key').first()).toBeVisible();
  // The key is the plain string it is, without any badge; the message has the one.
  await expect(page.getByTestId(`message-${v2!.offset}`).getByTestId('message-schema')).toHaveCount(1);
  await expect(page.getByTestId('message-undecoded')).toHaveCount(0);
  await page.screenshot({ path: 'test-results/messages-decoded/avro.png' });

  await open(page, v1!.offset);
  await expect(badge(page, v1!.offset)).toHaveText(`Avro · orders-value v1 · id ${v1!.value.schema!.id}`);
  expect(await page.getByTestId(`message-${v1!.offset}`).getByTestId('message-json').textContent()).not.toContain('channel');
});

test('Protobuf and JSON Schema messages are decoded too', async ({ page }) => {
  for (const [topic, subject, label, text] of [
    ['payments', 'payments-value', 'Protobuf', '"order_id": "O'],
    ['clickstream', 'clickstream-value', 'JSON Schema', '"session": "s-'],
  ] as const) {
    const sub = await (await page.request.get(`${url}/schemas/${subject}`)).json();
    await page.goto(`/c/atelier/t/${topic}?tab=messages&partition=0&offset=0`);
    await expect(page.getByTestId('message-0')).toBeVisible();
    await open(page, 0);
    await expect(badge(page, 0)).toHaveText(`${label} · ${subject} v1 · id ${sub.id}`);
    await expect(page.getByTestId('message-0').getByTestId('message-json')).toContainText(text);
    await page.screenshot({ path: `test-results/messages-decoded/${topic}.png` });
  }
});

test('a search by a field of the decoded value finds the message', async ({ page }) => {
  // The bytes of an Avro message hold no field name: only the decoded text has "channel".
  const found = await read(page, 'orders', `partition=2&offset=0&limit=100&value=${encodeURIComponent('"channel": "app"')}`);
  expect(found.items.length).toBe(100);
  expect(found.scanned).toBeGreaterThan(found.items.length);
  expect(found.items.every((m) => m.value.text.includes('"channel": "app"'))).toBe(true);

  await page.goto('/c/atelier/t/orders?tab=messages&partition=2&offset=0');
  await expect(page.getByTestId('message-0')).toBeVisible();
  await filterBlock(page, 'value', '"channel": "app"');
  await page.getByTestId('messages-read').click();
  await expect(page).toHaveURL(/value=/);
  await expect(page.getByTestId('messages-status')).toContainText('trouvés sur');
  await expect(page.locator('li.message')).toHaveCount(found.items.length);
  await expect(page.getByTestId(`message-${found.items[0].offset}`)).toBeVisible();
  await open(page, found.items[0].offset);
  await expect(page.getByTestId(`message-${found.items[0].offset}`).getByTestId('message-json')).toContainText('"channel": "app"');
  await page.screenshot({ path: 'test-results/messages-decoded/search.png' });
});

test('bytes that cannot be decoded say why, above the hexadecimal', async ({ page }) => {
  const topic = `decoded-${stamp}`;
  await act(page, { kind: 'topic.create', topic, partitions: 1, replication: 3 });
  // The header of the registry (0, then the identifier 99, which the registry does not have) before "zebra".
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'unknown', value: '\u0000\u0000\u0000\u0000czebra' });
  // Identifier 7 is an Avro record: "x" is not one.
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'corrupt', value: '\u0000\u0000\u0000\u0000\u0007x' });
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'plain', value: '{"plain": true}' });

  await page.goto(`/c/atelier/t/${topic}?tab=messages&partition=0&offset=0`);
  await expect(page.getByTestId('message-2')).toBeVisible();
  await open(page, 0);
  const first = page.getByTestId('message-0');
  // The reason is said in French (the message and its schema do not go together); the sentence of the server is the bubble.
  await expect(first.getByTestId('message-undecoded')).toContainText('Non décodé : le message et son schéma ne vont pas ensemble');
  await expect(first.getByTestId('message-undecoded')).toHaveAttribute('aria-description', 'schema 99 is not in the Schema Registry');
  await expect(first.getByTestId('message-schema')).toHaveCount(0);
  // The hexadecimal is still there, under the reason.
  const value = first.locator('section.part').first();
  await expect(value.locator('pre.body')).toContainText('00 00 00 00 63 7a 65 62');
  expect(await value.locator('p.note, pre.body').evaluateAll((els) => els.map((e) => e.tagName))).toEqual(['P', 'PRE']);
  await page.screenshot({ path: 'test-results/messages-decoded/undecoded.png' });

  await open(page, 1);
  await expect(page.getByTestId('message-1').getByTestId('message-undecoded')).toContainText('Non décodé : le message et son schéma ne vont pas ensemble');
  await expect(page.getByTestId('message-1').getByTestId('message-undecoded')).toHaveAttribute('aria-description', /do not fit schema 7 \(Avro\)/);
  // What has no header is shown as it always was.
  await open(page, 2);
  await expect(page.getByTestId('message-2').getByTestId('message-json')).toContainText('"plain": true');
  await expect(page.getByTestId('message-2').getByTestId('message-undecoded')).toHaveCount(0);

  // The search looks at the bytes where nothing was decoded.
  await filterBlock(page, 'value', 'zebra');
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('messages-status')).toContainText('1 trouvé sur 3 parcourus');
  await expect(page.locator('li.message')).toHaveCount(1);
});

test('the live tail shows the same badge', async ({ page }) => {
  const sub = await (await page.request.get(`${url}/schemas/clickstream-value`)).json();
  await page.goto('/c/atelier/t/clickstream?tab=messages');
  await page.getByTestId('tail-toggle').click();
  await expect(page.getByTestId('tail').locator('li').first()).toBeVisible({ timeout: 10_000 });
  // Stopped, the list stays as it is: a new message would otherwise push the one that is opened down.
  await page.getByTestId('tail-toggle').click();
  await expect(page.getByTestId('tail-toggle')).toContainText('En continu');
  const first = page.getByTestId('tail').locator('li').first();
  await first.getByRole('button').first().click();
  await expect(first.getByTestId('message-schema')).toHaveText(`JSON Schema · clickstream-value v1 · id ${sub.id}`);
});

test('a cluster without a registry shows the same bytes as before', async ({ page }) => {
  // banc has none: its orders are JSON, and nothing in them is a schema.
  const r = await page.request.get('/api/v1/clusters/banc/topics/orders/messages?partition=2&offset=100&limit=3');
  const { items } = (await r.json()) as { items: Item[] };
  expect(items.length).toBe(3);
  for (const m of items) {
    expect(m.value.schema).toBeUndefined();
    expect(m.value.undecoded).toBeUndefined();
    expect(m.value.format).toBe('json');
  }
});

// « Lire comme > Interne à Kafka » (v34, R34c, figure 7): the records of __consumer_offsets, read in Kafka's own format.
// `rebut` is the preset cycle, whose groups write them. serve.sh has one rule of the masking on the key of __consumer_offsets, so the exempted account
// (`dpo`) reads the decoding and the others are refused.
const OFFSETS = '/api/v1/clusters/rebut/topics/__consumer_offsets';
const status = (page: Page) => page.getByTestId('messages-status');

test('the records of __consumer_offsets are decoded for the account the masking does not aim at, and the decoding is read on internal topics only', async ({ page }) => {
  await page.context().clearCookies();
  await login(page, 'dpo');
  // The groups of the cycle commit every few seconds: wait for the first records.
  await expect
    .poll(async () => ((await (await page.request.get(`${OFFSETS}/messages?from=0&value_as=kafka`)).json()) as { items: unknown[] }).items.length, { timeout: 60_000 })
    .toBeGreaterThan(0);
  const { items } = (await (await page.request.get(`${OFFSETS}/messages?from=0&value_as=kafka`)).json()) as { items: Item[] };
  expect(items.some((m) => m.key.text.includes('"group"'))).toBe(true);
  // An ordinary topic is not read as such, for the exempted account either.
  const other = await page.request.get('/api/v1/clusters/rebut/topics/dlq.shop/messages?from=0&value_as=kafka');
  expect(other.status()).toBe(400);
});

test('« Lire comme > Interne à Kafka » is on __consumer_offsets only, and its choice waits for « Lire »', async ({ page }) => {
  await page.context().clearCookies();
  await login(page, 'dpo');
  const asked: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/messages?') || r.url().includes('/messages/')) asked.push(r.url());
  });
  await page.goto('/c/rebut/messages?topic=dlq.shop');
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText(/\d+ messages/);
  await expect(page.getByTestId('messages-readas')).toHaveCount(0);

  await page.goto('/c/rebut/messages?topic=__consumer_offsets');
  await expect
    .poll(async () => {
      await page.getByTestId('messages-read').click();
      return page.getByTestId('messages-readas').count();
    }, { timeout: 60_000 })
    .toBe(1);
  await expect(page.getByTestId('messages-readas-json')).toHaveAttribute('aria-pressed', 'false');
  asked.length = 0;
  await page.getByTestId('messages-readas-kafka').click();
  // The choice is a parameter of the next reading: it says so, and nothing is asked before « Lire ».
  await expect(page.getByTestId('messages-readas-kafka')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('messages-reread-as')).toBeVisible();
  await page.waitForTimeout(500);
  expect(asked.filter((u) => u.includes('value_as=kafka'))).toEqual([]);
  await page.screenshot({ path: 'test-results/messages-decoded/internal-choice.png' });
  await page.getByTestId('messages-reread-as-go').click();
  await expect(page.getByTestId('messages-reread-as')).toHaveCount(0);
  await expect(page.locator('li.message').first()).toContainText('"group"');
  expect(asked.some((u) => u.includes('value_as=kafka'))).toBe(true);
  await page.screenshot({ path: 'test-results/messages-decoded/internal-decoded.png' });
});

test('a rule of the masking on the key refuses the decoding to the masked account, on the route and on the page', async ({ page }) => {
  const refused = await page.request.get(`${OFFSETS}/messages?from=0&value_as=kafka`);
  expect(refused.status()).toBe(403);
  expect(await refused.text()).toContain('value_as_masked');
  await page.goto('/c/rebut/messages?topic=__consumer_offsets');
  await expect
    .poll(async () => {
      await page.getByTestId('messages-read').click();
      return page.getByTestId('messages-readas').count();
    }, { timeout: 60_000 })
    .toBe(1);
  await expect(page.getByTestId('messages-readas-kafka')).toBeDisabled();
  await expect(page.getByTestId('messages-readas-text')).toBeEnabled();
  await page.screenshot({ path: 'test-results/messages-decoded/internal-masked.png' });
});
