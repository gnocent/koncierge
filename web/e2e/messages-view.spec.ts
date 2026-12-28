import { readFileSync } from 'node:fs';
import { test, expect, type Page } from '@playwright/test';
import { baseURL } from './ports';
import { act, login } from './helpers';
import { chooseHow, choosePartitions, filterBlock, openPiece, openReading } from './messages-ask';
import { piece } from './messages-say';
import { screen } from './frame-helpers';
import { crossingUrl } from './conso-helpers';

// The tab Messages of a cluster (v26, step 26-5): the topic chosen there, the reading of the topic page (TopicMessages)
// without its strip, the views RAW / JSON / Table of one reading, the caps, the search, the stop by the 8 MiB, "read around".
// Everything runs on the simulator (atelier is open to actions: the topics a test needs are written there, under a name of
// their own so that no other spec sees them).
const status = (page: Page) => page.getByTestId('messages-status');
const stamp = Date.now().toString(36);
const SHOP = `view.${stamp}`;
const BIG = `big.${stamp}`;
const WIDE = `wide.${stamp}`;
const MASKED = `masked.view.${stamp}`;
const LOST = `lost.${stamp}`;
const on = (topic: string, query = 'partition=0&offset=0') => `/c/atelier/messages?topic=${topic}&${query}`;

/** The messages of the topic `view.*`: nested JSON where one has no country, one has an item list, and one is no JSON. */
const shop = (n: number, extra: Record<string, unknown> = {}) => ({
  order_id: `o-${n}`,
  customer: { id: `c-${n}`, email: `jane${n}@example.com`, country: n === 2 ? undefined : 'FR' },
  amount: 10 + n / 2,
  status: n % 2 ? 'PAID' : 'NEW',
  items: Array.from({ length: n }, (_, i) => ({ sku: `SKU-${i}` })),
  ...extra,
});

let seeded: Promise<void> | undefined;

/** Written once, behind the interface, on the open cluster: a few messages of each kind, and ten that weigh 900 kB. */
async function seed(page: Page) {
  await act(page, { kind: 'topic.create', topic: SHOP, partitions: 1, replication: 3 });
  for (let n = 1; n <= 5; n++) await act(page, { kind: 'message.produce', topic: SHOP, partition: 0, key: `k-${n}`, value: JSON.stringify(shop(n)), headers: { 'trace-id': `t-${n}` } });
  await act(page, { kind: 'message.produce', topic: SHOP, partition: 0, key: 'plain', value: 'not json at all' });
  // Two objects of 25 fields: 50 columns, past the 40 where every group starts folded.
  const fields = (p: string) => Object.fromEntries(Array.from({ length: 25 }, (_, i) => [`${p}${String(i + 1).padStart(2, '0')}`, i]));
  await act(page, { kind: 'topic.create', topic: WIDE, partitions: 1, replication: 3 });
  await act(page, { kind: 'message.produce', topic: WIDE, partition: 0, key: 'w', value: JSON.stringify({ a: fields('x'), b: fields('y') }) });
  // The rules of serve.sh hide the email and the card of any topic `masked.*`.
  await act(page, { kind: 'topic.create', topic: MASKED, partitions: 1, replication: 3 });
  await act(page, { kind: 'message.produce', topic: MASKED, partition: 0, key: 'auth-1', value: JSON.stringify({ customer: { email: 'jane.doe@example.com', name: 'Jane' }, amount: 5 }) });
  // The header of the registry, then an identifier the registry does not have: nothing there can be decoded.
  await act(page, { kind: 'topic.create', topic: LOST, partitions: 1, replication: 3 });
  for (const k of ['u1', 'u2']) await act(page, { kind: 'message.produce', topic: LOST, partition: 0, key: k, value: '\u0000\u0000\u0000\u0000czebra' });
  await act(page, { kind: 'topic.create', topic: BIG, partitions: 1, replication: 3 });
  for (let n = 0; n < 10; n++) await act(page, { kind: 'message.produce', topic: BIG, partition: 0, key: `big-${n}`, value: `${n}`.repeat(900_000) });
}

test.beforeEach(async ({ page }) => {
  await login(page);
  seeded ??= seed(page);
  await seeded;
});

test('the tab Messages of the cluster opens on nothing read, with Read as its mode', async ({ page }) => {
  const reads: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/api/') && r.url().includes('/messages?')) reads.push(r.url());
  });
  await page.goto('/c/atelier');
  await screen(page, 'tab-messages');
  await expect(page).toHaveURL(/\/c\/atelier\/messages$/);
  await expect(page.getByTestId('tab-messages')).toHaveAttribute('aria-current', 'page');
  await expect(page.getByTestId('messages-mode-read')).toHaveAttribute('aria-current', 'page');
  await expect(page.getByTestId('messages-mode-read')).toHaveText('Lire');
  // The writing is the second tab (produce-batch.spec.ts), not the one in view.
  await expect(page.getByTestId('messages-mode-produce')).toHaveText('Produire');
  await expect(page.getByTestId('messages-mode-produce')).not.toHaveAttribute('aria-current');
  await expect(page.getByTestId('messages-pick')).toBeVisible();
  await page.waitForTimeout(500);
  expect(reads).toEqual([]);
  // The band of dates says it does not apply here.
  await expect(page.getByTestId('time-band-off')).toBeVisible();
});

test('a topic is found by its name, chosen, read by partition, and remembered among the last ones', async ({ page }) => {
  await page.goto('/c/atelier/messages');
  await page.getByTestId('messages-topic-search').fill('click');
  const found = page.getByTestId('messages-topic-found');
  await expect(found.getByRole('option', { name: /clickstream/ })).toBeVisible();
  await found.getByTestId('messages-topic-clickstream').click();
  await expect(page).toHaveURL(/topic=clickstream/);
  // Nothing is read until a partition is picked, then the button.
  await expect(page.getByTestId('messages-top')).toContainText('Rien n’est lu');
  await expect(page.getByTestId('messages-read')).toBeEnabled();
  await expect((await openPiece(page, 'partitions')).getByTestId('messages-parts-all')).toHaveAttribute('aria-pressed', 'true');
  await choosePartitions(page, 0);
  await expect(page).toHaveURL(/partition=0/);
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText(/\d+ messages lus/);
  // The partitions are said by the sentence, without the readers of the page of a topic.
  await expect(piece(page, 'partitions')).toBeVisible();
  await expect(page.getByTestId('messages-say-readers')).toHaveCount(0);

  // A visit later, the topic is one of the blocks, with no search.
  await page.goto('/c/atelier/messages');
  await expect(page.getByTestId('messages-topic').getByRole('button', { name: 'clickstream' })).toBeVisible();
  // Another topic leaves the position of the first.
  await page.getByTestId('messages-topic-search').fill('orders');
  await page.getByTestId('messages-topic-found').getByTestId('messages-topic-orders').click();
  await expect(page).toHaveURL(/topic=orders/);
  await expect(page).not.toHaveURL(/partition=/);
  // The topic chosen leaves one line, and the field brings the choice back.
  await expect(piece(page, 'topic')).toContainText('orders');
  await openPiece(page, 'topic');
  await page.getByTestId('messages-topic-search').fill('zzz-no-such-topic');
  await expect(page.getByTestId('messages-topic-none')).toBeVisible();
});

test('a reader sees the page and a clear word, never a message', async ({ browser }) => {
  const context = await browser.newContext({ baseURL, locale: 'fr-FR' });
  const page = await context.newPage();
  const reads: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/api/') && r.url().includes('/messages?')) reads.push(r.url());
  });
  await login(page, 'lecteur');
  await page.goto('/c/atelier/messages?topic=orders&partition=0');
  await expect(page.getByTestId('messages-check-role')).toContainText('il faut opérateur');
  await expect(page.getByTestId('messages-check-role')).toHaveAttribute('data-ok', 'false');
  await expect(page.getByTestId('messages-read')).toBeDisabled();
  await expect(page.locator('[data-testid^="message-row-"]')).toHaveCount(0);
  expect(reads).toEqual([]);
  await context.close();
});

test('the cap is chosen by blocks, 100 by default, and « Lire » reads with it', async ({ page }) => {
  const asked: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/api/') && r.url().includes('/messages?')) asked.push(r.url());
  });
  await page.goto(on('clickstream', 'partition=0&offset=0'));
  await expect(status(page)).toContainText('100 messages lus');
  const caps = await openPiece(page, 'what');
  await expect(caps.locator('[data-testid^="messages-count-"]')).toHaveCount(3);
  await expect(page.getByTestId('messages-count-100')).toHaveAttribute('aria-pressed', 'true');
  // The newest first: the reading of 100 from the offset 0 ends at 99.
  await expect(page.getByTestId('message-row-0-99')).toBeVisible();
  expect(asked.at(-1)).toContain('limit=100');

  // Choosing a cap reads nothing: it is in the address, and what is shown is still the reading before it.
  const before = asked.length;
  await page.getByTestId('messages-count-500').click();
  await expect(page).toHaveURL(/limit=500/);
  await expect(page.getByTestId('messages-count-500')).toHaveAttribute('aria-pressed', 'true');
  await expect(status(page)).toContainText('100 messages lus');
  expect(asked.length).toBe(before);
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('500 messages lus');
  await expect(page.getByTestId('message-row-0-499')).toBeVisible();
  await openPiece(page, 'what');
  await page.getByTestId('messages-count-1000').click();
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('1 000 messages lus');
  await expect(page.getByTestId('message-row-0-999')).toBeVisible();
  expect(asked.at(-1)).toContain('limit=1000');
  // Back to the default: the address says nothing of it.
  await openPiece(page, 'what');
  await page.getByTestId('messages-count-100').click();
  await expect(page).not.toHaveURL(/limit=/);
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('100 messages lus');
  await expect(page.getByTestId('message-row-0-99')).toBeVisible();
});

test('the search "contains" looks at the values of the decoded fields, never at their names', async ({ page }) => {
  await page.goto(on(SHOP));
  await expect(status(page)).toContainText('6 messages lus');
  // A value of a field, in the nested object and in the array of an item: the messages that hold it.
  await filterBlock(page, 'decoded', 'jane3@');
  await page.getByTestId('messages-read').click();
  await expect(page).toHaveURL(/decoded=jane3%40/);
  await expect(status(page)).toContainText('1 trouvé sur 6 parcourus');
  await expect(page.getByTestId('message-row-0-2')).toBeVisible();
  // A name of a field is found by "La valeur contient" (the text as shown) and not by this search.
  await filterBlock(page, 'decoded', 'customer');
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('messages-top')).toContainText('Rien trouvé');
  await expect(page.getByTestId('messages-top')).toContainText('6 jugés');
  await filterBlock(page, 'decoded', '');
  await filterBlock(page, 'value', 'customer');
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('5 trouvés sur 6 parcourus');
  // The text that is no JSON is counted, as for a filter on a field.
  await filterBlock(page, 'value', '');
  await filterBlock(page, 'decoded', 'PAID');
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('3 trouvés sur 6 parcourus');
  await expect(page.getByTestId('messages-top')).toContainText('1 message jugé n’était pas du JSON');
});

test('a reading stopped by its 8 MiB says it, with what it kept, and goes on from where it stopped', async ({ page }) => {
  const rows = page.locator('[data-testid^="message-row-"]');
  const top = page.getByTestId('messages-top');
  await page.goto(on(BIG));
  // Nine messages of 900,000 bytes fit (8.1 MB), the tenth would cross: the cap of 100 is far.
  await expect(top).toContainText('9 trouvés, lecture incomplète');
  await expect(top).toContainText('8 Mio atteints');
  await expect(page.getByTestId('messages-budget')).toContainText('un plafond plus haut n’y change rien');
  await expect(rows).toHaveCount(9);
  await expect(page.getByTestId('message-row-0-8')).toBeVisible();
  await expect(page.getByTestId('message-row-0-0')).toBeVisible();
  // One partition is read: nothing advises to narrow to it.
  await expect(page.getByTestId('side-todo')).toContainText('Continuer, ou resserrer la lecture.');
  await page.getByTestId('messages-next').click();
  await expect(page).toHaveURL(/offset=9/);
  await expect(rows).toHaveCount(1);
  // The end of the log: nothing left to go on with.
  await expect(top).not.toContainText('incomplète');
  await expect(page.getByTestId('messages-next')).toHaveCount(0);
  // A higher cap does not change it.
  await openReading(page, on(BIG, 'partition=0&offset=0&limit=1000'));
  await expect(top).toContainText('8 Mio atteints');
  await expect(rows).toHaveCount(9);
});

const rows = (page: Page) => page.getByTestId('messages-table').locator('tbody tr');
const heads = (page: Page) => page.getByTestId('messages-table').locator('thead tr').nth(1).locator('th').allTextContents().then((l) => l.map((x) => x.trim()));
const cell = (page: Page, offset: number, col: string) => page.getByTestId(`trow-${offset}`).locator(`td[data-col="${col}"]`);

test('the columns are chosen without reading again, and an address of the former views shows the list', async ({ page }) => {
  const asked: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/api/') && r.url().includes('/messages?')) asked.push(r.url());
  });
  const lines = page.locator('[data-testid^="message-row-"]');
  await page.goto(on(SHOP));
  await expect(status(page)).toContainText('6 messages lus');
  await expect(lines).toHaveCount(6);
  const before = asked.length;
  await page.getByTestId('messages-columns').click();
  await expect(page.getByTestId('messages-column-status')).toBeChecked();
  await page.getByTestId('messages-column-status').uncheck();
  await expect(page.getByTestId('message-row-0-0')).not.toContainText('PAID');
  await page.getByTestId('messages-column-status').check();
  await expect(page.getByTestId('message-row-0-0')).toContainText('PAID');
  await expect(lines).toHaveCount(6);
  expect(asked.length).toBe(before);
  // A link of the former table view opens on the list, and the address forgets the view.
  await page.goto(on(SHOP, 'partition=0&offset=0&view=table'));
  await expect(lines).toHaveCount(6);
  await expect(page).not.toHaveURL(/view=/);
});

test('the list draws the fields of the decoded values: arrays, absent fields, text that is no JSON', async ({ page }) => {
  await page.goto(on(SHOP));
  await expect(page.locator('[data-testid^="message-row-"]')).toHaveCount(6);
  // Every field of the decoded values is offered as a column.
  const columns = page.getByTestId('messages-columns');
  await columns.click();
  const fields = await page.locator('[data-testid^="messages-column-"]').evaluateAll((l) => l.map((e) => e.getAttribute('data-testid')!.slice('messages-column-'.length)));
  expect([...fields].sort()).toEqual(['amount', 'customer.country', 'customer.email', 'customer.id', 'items', 'order_id', 'status']);
  // The most frequent first: the field that one message lacks comes after those that all have.
  expect(fields[0]).toBe('order_id');
  expect(fields.at(-1)).toBe('customer.country');
  // The width holds some of them: room is made for the field that one message lacks.
  for (const name of ['customer.id', 'customer.email']) await page.getByTestId(`messages-column-${name}`).uncheck();
  await page.getByTestId('messages-column-customer.country').check();
  await columns.click();
  const line = (offset: number) => page.getByTestId(`message-row-0-${offset}`);
  for (const text of ['o-3', 'FR', '[3]', '11.5', 'k-3']) await expect(line(2)).toContainText(text);
  await expect(line(0)).toContainText('[1]');
  await expect(line(0)).toContainText('k-1');
  await expect(line(1)).toContainText('absent');
  // A value that is no JSON has no field: its text is in the column once chosen.
  await expect(line(5)).toContainText('plain');
  await line(5).click();
  await expect(page.getByTestId('message-text')).toHaveText('not json at all');
});

const list = (page: Page) => page.getByTestId('messages-list');
const lines = (page: Page) => page.locator('[data-testid^="message-row-"]');
const line = (page: Page, offset: number) => page.getByTestId(`message-row-0-${offset}`);

/** The list mounts only the lines that show: the two ends of a reading, newest first, are read at the two ends of its scroll. */
async function ends(page: Page, oldest: number, newest: number) {
  for (const [offset, top] of [[newest, 0], [oldest, 1e7]] as const) {
    await expect(async () => {
      await list(page).locator('.scroller').evaluate((e, y) => e.scrollTo({ top: y }), top);
      await expect(line(page, offset)).toBeVisible({ timeout: 500 });
    }).toPass();
  }
}

test('a field that the masking hides is marked in the table, and its clear text is nowhere', async ({ page }) => {
  await openReading(page, on(MASKED));
  await expect(lines(page)).toHaveCount(1);
  await expect(line(page, 0).getByTestId('masked-field').first()).toBeVisible();
  await expect(list(page)).not.toContainText('jane.doe');
  await expect(line(page, 0)).toContainText('Jane');
  const fields = page.getByTestId('message-detail').getByTestId('message-json');
  await expect(fields.getByRole('listitem').filter({ hasText: 'customer.email' }).getByTestId('masked-field')).toBeVisible();
  await expect(fields.getByRole('listitem').filter({ hasText: 'customer.name' })).toContainText('Jane');
  await expect(page.locator('body')).not.toContainText('jane.doe@example.com');
});

test('bytes that nothing can decode are one word for all, and an empty reading says what it scanned and where the log starts', async ({ page }) => {
  await openReading(page, on(LOST));
  await expect(page.getByTestId('messages-top-verdict')).toContainText('2 messages lus');
  await expect(page.getByTestId('messages-top-verdict')).toContainText('aucun n’est lisible');
  // The reason is said in French on each line; the English sentence of the server is the bubble of the detail.
  for (const offset of [0, 1]) await expect(line(page, offset)).toContainText('le message et son schéma ne vont pas ensemble');
  await line(page, 0).click();
  await page.getByTestId('message-undecoded').hover();
  await expect(page.getByRole('tooltip')).toContainText('is not in the Schema Registry');
  // No message matches: the scan is said, and so is the start of the log.
  await openReading(page, on(SHOP, 'partition=0&offset=0&decoded=zzz-nothing'));
  await expect(page.getByTestId('messages-empty')).toBeVisible();
  await expect(page.getByTestId('messages-top-verdict')).toContainText('Rien trouvé');
  await expect(page.getByTestId('messages-top-verdict')).toContainText('6 jugés');
  await expect(page.getByTestId('messages-log-start')).toContainText('commence à l’offset 0');
  await expect(lines(page)).toHaveCount(0);
});

// « Octets » at the foot of the column shows the bytes of the chosen message; `view=raw` in the address opens it.
const octets = (page: Page) => page.getByTestId('message-detail').getByRole('button', { name: 'Octets', exact: true });

test('RAW shows the bytes of the key, the value and the headers, and marks the header of the registry; the switch reads nothing', async ({ page }) => {
  const asked: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/api/') && r.url().includes('/messages?')) asked.push(r.url());
  });
  await openReading(page, on(SHOP, 'partition=0&offset=0&m=0-0'));
  await expect(status(page)).toContainText('6 messages lus');
  const before = asked.length;
  await octets(page).click();
  await expect(page.getByTestId('messages-raw')).toHaveCount(1);
  // `{"order_id"` as bytes and as text, then the key `k-1` and the header `trace-id=t-1`.
  const first = page.getByTestId('raw-0');
  await expect(first.getByTestId('raw-value')).toContainText('0000  7b 22 6f 72 64 65 72 5f  {"order_');
  await expect(first.getByTestId('raw-key')).toContainText('6b 2d 31 · k-1');
  await expect(first.getByTestId('raw-headers')).toContainText('trace-id = 74 2d 31 · t-1');
  await expect(first.getByTestId('raw-registry')).toHaveCount(0);
  await expect(first).toContainText('Clé : 3 o · valeur : ');
  expect(asked.length).toBe(before);
  await octets(page).click();
  await expect(page.getByTestId('messages-raw')).toHaveCount(0);
  await octets(page).click();
  await expect(first.getByTestId('raw-key')).toContainText('6b 2d 31 · k-1');
  // Another message chosen: its own bytes, still without a reading.
  await page.getByTestId('message-row-0-1').click();
  await octets(page).click();
  await expect(page.getByTestId('raw-1').getByTestId('raw-key')).toContainText('6b 2d 32 · k-2');
  expect(asked.length).toBe(before);

  // A value that begins with the wire format of the registry: the magic byte and the identifier are named.
  await openReading(page, on(LOST, 'partition=0&offset=0&m=0-0&view=raw'));
  const lost = page.getByTestId('raw-0');
  await expect(lost.getByTestId('raw-value')).toContainText('0000  00 00 00 00 63 7a 65 62');
  await expect(lost.getByTestId('raw-registry')).toContainText('octet magique 0x00');
  await expect(lost.getByTestId('raw-registry')).toContainText('id de schéma 99');
  await expect(lost.getByTestId('raw-registry')).toContainText('en-tête du registre : 5 octets');
  await expect(lost.getByTestId('raw-value').locator('.mg')).toHaveText('00');
  await expect(lost.getByTestId('raw-value').locator('.id')).toHaveText('00 00 00 63');
});

test('a long value is drawn by its first bytes, whole on a click, and says where the server cut it', async ({ page }) => {
  await openReading(page, on(BIG, 'partition=0&offset=0&m=0-0&view=raw'));
  await expect(status(page)).toContainText('9 messages lus');
  const first = page.getByTestId('raw-0');
  // 128 bytes at first; the server keeps 64 KiB of the 900,000.
  await expect(first.getByTestId('raw-value')).toContainText('0070  ');
  await expect(first.getByTestId('raw-value')).not.toContainText('0080  ');
  await expect(first).toContainText('… 65 408 octets de plus.');
  await expect(first.getByTestId('raw-cut')).toContainText('le message complet fait');
  await page.getByTestId('raw-all-0').click();
  await expect(first.getByTestId('raw-value')).toContainText('fff8  ');
  await expect(first).not.toContainText('octets de plus');
  expect(await page.evaluate(() => { const m = document.querySelector('main')!; return m.scrollWidth <= m.clientWidth; })).toBe(true);
});

test('RAW is off, with its reason, where a masking rule aims at the topic: the server sends no byte', async ({ page }) => {
  const r = await page.request.get(`/api/v1/clusters/atelier/topics/${MASKED}/messages?partition=0&offset=0&limit=10`);
  const body = await r.json();
  expect(body.raw_masked).toBe(true);
  expect(body.items.every((m: { raw?: unknown }) => m.raw === undefined)).toBe(true);

  await openReading(page, on(MASKED));
  await expect(lines(page)).toHaveCount(1);
  const bytesOf = page.getByTestId('message-detail').getByRole('button', { name: 'Octets', exact: true });
  await expect(bytesOf).toBeDisabled();
  await bytesOf.hover({ force: true });
  await expect(page.getByRole('tooltip')).toContainText('une règle de masquage vise ce topic');
  // An address that asks for RAW gets the masked message, not the bytes.
  await openReading(page, on(MASKED, 'partition=0&offset=0&view=raw'));
  await expect(lines(page)).toHaveCount(1);
  await expect(bytesOf).toBeDisabled();
  await expect(page.locator('[data-testid^="raw-download"], a[href*="/messages/raw"]')).toHaveCount(0);
});

test('an account exempted from the masking has the RAW of the same topic', async ({ browser }) => {
  const context = await browser.newContext({ baseURL, locale: 'fr-FR' });
  const page = await context.newPage();
  await login(page, 'dpo');
  await openReading(page, on(MASKED));
  await expect(lines(page)).toHaveCount(1);
  await page.getByTestId('message-detail').getByRole('button', { name: 'Octets', exact: true }).click();
  const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('raw-download').click()]);
  expect(readFileSync(await download.path(), 'utf8')).toContain('{"customer":{"email":"jane.doe@example.com"');
  await context.close();
});

test('a reading around an offset takes the messages before, the offset and the messages after, and flags the offset', async ({ page }) => {
  const asked: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/api/') && r.url().includes('/messages?')) asked.push(r.url());
  });
  await page.goto(on('clickstream', 'partition=0'));
  const how = await chooseHow(page, 'offset');
  await how.getByTestId('messages-around').fill('1000');
  await how.getByTestId('messages-around').press('Tab');
  await page.getByTestId('messages-read').click();
  // 10 before and 40 after are the defaults: the address keeps them to itself.
  await expect(page).toHaveURL(/around=1000/);
  await expect(page).not.toHaveURL(/before=|after=|offset=/);
  await expect(status(page)).toContainText('51 messages lus');
  await ends(page, 990, 1040);
  // Only its own window is asked for: an offset or a date with it would be refused by the server.
  expect(asked.at(-1)).toContain('around=1000');
  expect(asked.at(-1)).not.toMatch(/[?&](offset|from|until)=/);
  // The window is whole: nothing to go on with, and no « Précédents » of a window.
  await expect(page.getByTestId('messages-next')).toHaveCount(0);
  await expect(page.getByTestId('messages-prev')).toHaveCount(0);

  const again = await openPiece(page, 'what');
  for (const [field, value] of [['before', '5'], ['after', '3']]) {
    await again.getByTestId(`messages-${field}`).fill(value);
    await again.getByTestId(`messages-${field}`).press('Tab');
  }
  await page.getByTestId('messages-read').click();
  await expect(page).toHaveURL(/before=5&after=3/);
  await expect(status(page)).toContainText('9 messages lus');
  await ends(page, 995, 1003);
  // The offset asked is the chosen line, said at the head of the column.
  await openReading(page, on('clickstream', 'partition=0&around=1000&before=5&after=3'));
  await expect(line(page, 1000)).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('message-partition')).toHaveText('offset 1 000');
  // The start of the log bounds the window: around 3 holds the 3 messages before it, not ten.
  await openReading(page, on('clickstream', 'partition=0&around=3'));
  await expect(status(page)).toContainText('44 messages lus');
  await ends(page, 0, 43);
});

test('a window larger than the cap goes on to its end, not to the end of the log', async ({ page }) => {
  await openReading(page, on('clickstream', 'partition=0&around=500&before=120&after=100'));
  await expect(status(page)).toContainText('100 messages lus');
  await ends(page, 380, 479);
  await expect(page.getByTestId('messages-prev')).toHaveCount(0);
  await page.getByTestId('messages-next').click();
  await expect(page).toHaveURL(/offset=480&until_offset=601/);
  await ends(page, 480, 579);
  await page.getByTestId('messages-next').click();
  await expect(status(page)).toContainText('21 messages lus');
  await ends(page, 580, 600);
  await expect(page.getByTestId('messages-next')).toHaveCount(0);
  await expect(page.getByTestId('messages-prev')).toHaveCount(0);
});

test('the export of a reading around an offset is that window, with its own scope', async ({ page }) => {
  await openReading(page, on('clickstream', 'partition=0&around=1000'));
  await expect(status(page)).toContainText('51 messages lus');
  await page.getByTestId('messages-export').locator('summary').click();
  await page.getByTestId('export-button').click();
  await expect(page.getByTestId('export-scope')).toContainText('autour de l’offset 1 000 (−10 / +40)');
  await page.getByTestId('export-format-json').click();
  const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
  const e = JSON.parse(readFileSync(await download.path(), 'utf8')) as { items: { offset: number }[]; filters: Record<string, unknown>; stopped: string };
  expect(e.items.map((m) => m.offset)).toEqual(Array.from({ length: 51 }, (_, i) => 990 + i));
  expect(e.filters).toMatchObject({ partition: 0, around: 1000, before: 10, after: 40 });
  expect(e.stopped).toBe('until');
});

test('the positions of a group lead to the messages around where it stands, and the page of a group to the partition where it is furthest behind', async ({ page }) => {
  // The positions of a group on a topic are the lines of its lag: the chosen one says where to read its messages.
  await page.goto(crossingUrl('banc', 'analytics', 'orders'));
  await page.locator('[data-testid="group-lag-line"][data-topic="orders"]').first().click();
  const sheet = page.getByTestId('group-part-sheet');
  const p = await sheet.getAttribute('data-partition');
  await sheet.getByRole('link', { name: 'Messages autour' }).click();
  await expect(page).toHaveURL(new RegExp(`/c/banc/messages\\?.*topic=orders.*partition=${p}.*group=analytics.*around=\\d+`));
  const commit = new URL(page.url()).searchParams.get('around')!;
  await page.getByTestId('messages-read').click();
  const next = page.getByTestId(`message-row-${p}-${commit}`).getByTestId('message-next');
  await expect(next).toHaveText('suivant');
  await next.hover();
  await expect(page.getByRole('tooltip')).toContainText('prochain message de analytics');
  const what = await openPiece(page, 'what');
  await expect(what.getByTestId('messages-around')).toHaveValue(commit);

  // The page of the group: its column opens on a partition that is behind, read around its position.
  await page.goto('/c/banc/g/analytics?view=messages');
  await page.getByRole('link', { name: 'Messages autour' }).click();
  await expect(page).toHaveURL(/\/c\/banc\/messages\?.*topic=orders/);
  await expect(page).toHaveURL(/partition=\d+/);
  await expect(page).toHaveURL(/around=\d+/);
  await expect(page).toHaveURL(/group=analytics/);
  await expect(page).not.toHaveURL(/[?&]offset=/);
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('messages-why')).toContainText('analytics');
  await expect(page.getByTestId('message-next')).toHaveText('suivant');
});

test('on a narrow screen the page does not scroll sideways, whatever the view', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 800 });
  // The screen is what is under the header of the application (which has its own narrow-screen behaviour): its box must hold all
  // of its content, the tables and the dumps scrolling inside theirs.
  const fits = () => page.evaluate(() => { const m = document.querySelector('main')!; return m.scrollWidth <= m.clientWidth; });
  for (const [topic, offset] of [
    [SHOP, 0],
    [WIDE, 0],
    [BIG, 0],
  ] as const) {
    await openReading(page, on(topic));
    await expect(lines(page).first()).toBeVisible();
    expect(await fits(), `${topic} ${offset}`).toBe(true);
  }
  // The form itself, with the topics and the caps.
  await page.goto('/c/atelier/messages');
  await expect(page.getByTestId('messages-pick')).toBeVisible();
  expect(await fits(), 'the page with no topic').toBe(true);
});
