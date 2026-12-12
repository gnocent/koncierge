import { readFileSync } from 'node:fs';
import { test, expect, type Page } from '@playwright/test';
import { baseURL } from './ports';
import { act, login } from './helpers';
import { filterBlock, openReading } from './messages-ask';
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
  const mode = page.getByTestId('messages-mode');
  await expect(mode.getByRole('button', { name: 'Lire' })).toHaveAttribute('aria-pressed', 'true');
  // The writing is the second block (produce-batch.spec.ts), not pressed.
  await expect(mode.getByRole('button')).toHaveCount(2);
  await expect(mode.getByRole('button', { name: 'Produire' })).toHaveAttribute('aria-pressed', 'false');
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
  await found.getByRole('option', { name: /clickstream/ }).click();
  await expect(page).toHaveURL(/topic=clickstream/);
  // Nothing is read until a partition is picked, then the button.
  await expect(page.getByTestId('messages-hint')).toContainText('Rien n’est lu');
  await expect(page.getByTestId('messages-read')).toBeEnabled();
  await expect(page.getByTestId('messages-partition-every')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('messages-partition-0').click();
  await expect(page).toHaveURL(/partition=0/);
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText(/\d+ messages, offsets 0 à \d+/);
  // The block of the log is drawn here (strip and partition filter), without the readers of the page of a topic.
  await expect(page.getByTestId('log')).toHaveCount(1);
  await expect(page.getByTestId('log-groups')).toHaveCount(0);

  // A visit later, the topic is one of the blocks, with no search.
  await page.goto('/c/atelier/messages');
  await expect(page.getByTestId('messages-topic').getByRole('button', { name: 'clickstream' })).toBeVisible();
  // Another topic leaves the position of the first.
  await page.getByTestId('messages-topic-search').fill('orders');
  await page.getByTestId('messages-topic-found-orders').click();
  await expect(page).toHaveURL(/topic=orders/);
  await expect(page).not.toHaveURL(/partition=/);
  // The topic chosen leaves one line, and the field brings the choice back.
  await expect(page.getByTestId('messages-topic-chosen')).toHaveText('orders');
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
  await expect(page.getByTestId('messages-denied')).toContainText('rôle opérateur');
  await expect(page.getByTestId('messages-form')).toHaveCount(0);
  expect(reads).toEqual([]);
  await context.close();
});

test('the cap is chosen by blocks, 100 by default, and « Lire » reads with it', async ({ page }) => {
  const asked: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/api/') && r.url().includes('/messages?')) asked.push(r.url());
  });
  await page.goto(on('clickstream', 'partition=0&offset=0'));
  const caps = page.getByTestId('messages-cap');
  await expect(caps.getByRole('button')).toHaveCount(3);
  await expect(page.getByTestId('messages-cap-100')).toHaveAttribute('aria-pressed', 'true');
  await expect(caps).toContainText('8 Mio');
  await expect(status(page)).toContainText('100 messages, offsets 0 à 99');
  expect(asked.at(-1)).toContain('limit=100');

  // Choosing a cap reads nothing: it is in the address, and what is shown is still the reading before it.
  const before = asked.length;
  await page.getByTestId('messages-cap-500').click();
  await expect(page).toHaveURL(/limit=500/);
  await expect(page.getByTestId('messages-cap-500')).toHaveAttribute('aria-pressed', 'true');
  await expect(status(page)).toContainText('100 messages, offsets 0 à 99');
  expect(asked.length).toBe(before);
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('500 messages, offsets 0 à 499');
  await page.getByTestId('messages-cap-1000').click();
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('1 000 messages, offsets 0 à 999');
  expect(asked.at(-1)).toContain('limit=1000');
  // Back to the default: the address says nothing of it.
  await page.getByTestId('messages-cap-100').click();
  await expect(page).not.toHaveURL(/limit=/);
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('100 messages, offsets 0 à 99');
});

test('the search "contains" looks at the values of the decoded fields, never at their names', async ({ page }) => {
  await page.goto(on(SHOP));
  await expect(status(page)).toContainText('6 messages, offsets 0 à 5');
  // A value of a field, in the nested object and in the array of an item: the messages that hold it.
  await filterBlock(page, 'decoded', 'jane3@');
  await page.getByTestId('messages-read').click();
  await expect(page).toHaveURL(/decoded=jane3%40/);
  await expect(status(page)).toContainText('1 trouvé sur 6 parcourus');
  await expect(page.getByTestId('message-2')).toBeVisible();
  // A name of a field is found by "La valeur contient" (the text as shown) and not by this search.
  await filterBlock(page, 'decoded', 'customer');
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('0 trouvé sur 6 parcourus');
  await filterBlock(page, 'decoded', '');
  await filterBlock(page, 'value', 'customer');
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('5 trouvés sur 6 parcourus');
  // The text that is no JSON is counted, as for a filter on a field.
  await filterBlock(page, 'value', '');
  await filterBlock(page, 'decoded', 'PAID');
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('3 trouvés sur 6 parcourus');
  await expect(status(page)).toContainText('1 n’est pas du JSON');
});

test('a reading stopped by its 8 MiB says it, with what it kept, and goes on from where it stopped', async ({ page }) => {
  await page.goto(on(BIG));
  await expect(status(page)).toHaveAttribute('data-stopped', 'bytes');
  // Nine messages of 900,000 bytes fit (8.1 MB), the tenth would cross: the cap of 100 is far.
  await expect(status(page)).toContainText('8 Mio atteints après 9 messages (offsets 0 à 8)');
  await expect(status(page)).toContainText('un plafond plus haut n’y change rien');
  await expect(page.locator('li.message')).toHaveCount(9);
  await page.getByTestId('messages-next').click();
  await expect(page).toHaveURL(/offset=9/);
  await expect(page.locator('li.message')).toHaveCount(1);
  await expect(page.getByTestId('messages-end')).toBeVisible();
  // A higher cap does not change it.
  await page.goto(on(BIG, 'partition=0&offset=0&limit=1000'));
  await expect(status(page)).toHaveAttribute('data-stopped', 'bytes');
  await expect(page.locator('li.message')).toHaveCount(9);
});

const rows = (page: Page) => page.getByTestId('messages-table').locator('tbody tr');
const heads = (page: Page) => page.getByTestId('messages-table').locator('thead tr').nth(1).locator('th').allTextContents().then((l) => l.map((x) => x.trim()));
const cell = (page: Page, offset: number, col: string) => page.getByTestId(`trow-${offset}`).locator(`td[data-col="${col}"]`);

test('the view is switched without reading again, and is in the address', async ({ page }) => {
  const asked: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/api/') && r.url().includes('/messages?')) asked.push(r.url());
  });
  await page.goto(on(SHOP));
  await expect(status(page)).toContainText('6 messages, offsets 0 à 5');
  const views = page.getByTestId('messages-view');
  await expect(views.getByRole('button')).toHaveCount(3);
  await expect(page.getByTestId('messages-view-json')).toHaveAttribute('aria-pressed', 'true');
  const before = asked.length;
  await page.getByTestId('messages-view-table').click();
  await expect(page.getByTestId('messages-table')).toBeVisible();
  await expect(rows(page)).toHaveCount(6);
  await expect(page.locator('li.message')).toHaveCount(0);
  await expect(page).toHaveURL(/view=table/);
  await page.getByTestId('messages-view-json').click();
  await expect(page.locator('li.message')).toHaveCount(6);
  await expect(page).not.toHaveURL(/view=/);
  expect(asked.length).toBe(before);
  // The address opens on the view.
  await page.goto(on(SHOP, 'partition=0&offset=0&view=table'));
  await expect(rows(page)).toHaveCount(6);
});

test('the table draws the fields of the decoded values: groups, arrays, absent fields, text that is no JSON', async ({ page }) => {
  await page.goto(on(SHOP, 'partition=0&offset=0&view=table'));
  await expect(rows(page)).toHaveCount(6);
  // The most frequent fields first, the fields of one object together: the country is lacking in one message.
  expect(await heads(page)).toEqual(['Partition', 'Offset', 'Date', 'Clé', 'order_id', 'customer.id', 'customer.email', 'customer.country', 'amount', 'status', 'items']);
  await expect(page.getByTestId('table-columns-count')).toHaveText('Colonnes 11 sur 11');
  await expect(cell(page, 2, 'order_id')).toHaveText('o-3');
  await expect(cell(page, 2, 'customer.country')).toHaveText('FR');
  await expect(cell(page, 1, 'customer.country')).toHaveText('—');
  await expect(cell(page, 2, 'items')).toHaveText('3 éléments');
  await expect(cell(page, 0, 'items')).toHaveText('1 élément');
  await expect(cell(page, 2, 'amount')).toHaveText('11.5');
  await expect(page.getByTestId('trow-0')).toContainText('k-1');
  // A value that is no JSON has no field: one cell says it.
  await expect(page.getByTestId('trow-5').getByTestId('table-text')).toHaveText('not json at all');
  await expect(page.getByTestId('trow-5')).toContainText('plain');
});

test('a group folds into one column that counts its fields, and a column is hidden and shown again', async ({ page }) => {
  await page.goto(on(SHOP, 'partition=0&offset=0&view=table'));
  await expect(rows(page)).toHaveCount(6);
  await page.getByTestId('table-fold-customer.').click();
  expect(await heads(page)).toEqual(['Partition', 'Offset', 'Date', 'Clé', 'order_id', 'customer.*', 'amount', 'status', 'items']);
  await expect(page.getByTestId('table-columns-count')).toHaveText('Colonnes 9 sur 11');
  await expect(cell(page, 2, 'customer.')).toContainText('3 champs');
  await expect(cell(page, 1, 'customer.')).toContainText('2 champs');
  await page.getByTestId('table-unfold-customer.').click();
  await expect(page.getByTestId('table-columns-count')).toHaveText('Colonnes 11 sur 11');

  // A column hidden is said below the table, and counted.
  await page.getByTestId('table-toggle-status').click();
  await expect(page.getByTestId('table-columns-count')).toHaveText('Colonnes 10 sur 11');
  await expect(page.getByTestId('table-hidden')).toContainText('status');
  expect(await heads(page)).not.toContain('status');
  await page.getByTestId('table-show-all').click();
  await expect(page.getByTestId('table-columns-count')).toHaveText('Colonnes 11 sur 11');
  await expect(page.getByTestId('table-hidden')).toHaveCount(0);
  // The same reading throughout: nothing was asked again, the line of the text is there still.
  await expect(rows(page)).toHaveCount(6);
});

test('past 40 columns every group opens folded, and showing them all asks first', async ({ page }) => {
  await page.goto(on(WIDE, 'partition=0&offset=0&view=table'));
  await expect(rows(page)).toHaveCount(1);
  expect(await heads(page)).toEqual(['Partition', 'Offset', 'Date', 'Clé', 'a.*', 'b.*']);
  await expect(page.getByTestId('table-columns-count')).toHaveText('Colonnes 6 sur 54');
  await expect(cell(page, 0, 'a.')).toContainText('25 champs');
  await page.getByTestId('table-show-all').click();
  await expect(page.getByTestId('table-show-all-ask')).toContainText('50 colonnes');
  // Not now: the table stays as it was.
  await page.getByRole('button', { name: 'Annuler' }).click();
  await expect(page.getByTestId('table-columns-count')).toHaveText('Colonnes 6 sur 54');
  await page.getByTestId('table-show-all').click();
  await page.getByTestId('table-show-all-yes').click();
  await expect(page.getByTestId('table-columns-count')).toHaveText('Colonnes 54 sur 54');
  await expect(cell(page, 0, 'b.y25')).toHaveText('24');
  // The table scrolls in its box, the page does not.
  expect(await page.evaluate(() => { const m = document.querySelector('main')!; return m.scrollWidth <= m.clientWidth; })).toBe(true);
});

test('a field that the masking hides is marked in the table, and its clear text is nowhere', async ({ page }) => {
  await page.goto(on(MASKED, 'partition=0&offset=0&view=table'));
  await expect(rows(page)).toHaveCount(1);
  const email = cell(page, 0, 'customer.email');
  await expect(email.getByTestId('masked-field')).toBeVisible();
  await expect(email).not.toContainText('jane.doe@example.com');
  await expect(page.getByTestId('messages-table')).not.toContainText('jane.doe');
  await expect(cell(page, 0, 'customer.name')).toHaveText('Jane');
});

test('bytes that nothing can decode are one word for all, and an empty reading says what it scanned and where the log starts', async ({ page }) => {
  await page.goto(on(LOST, 'partition=0&offset=0&view=table'));
  await expect(page.getByTestId('messages-undecoded-all')).toContainText('2 messages sur 2 ne sont pas décodables');
  // The reason is said in French; the English sentence of the server is the bubble of the banner.
  await expect(page.getByTestId('messages-undecoded-all')).toContainText('le message et son schéma ne vont pas ensemble');
  await page.getByTestId('messages-undecoded-all').hover();
  await expect(page.getByRole('tooltip')).toContainText('is not in the Schema Registry');
  await expect(page.getByTestId('trow-0').getByTestId('table-text')).toContainText('Non décodé');
  // No message matches: the scan is said, and so is the start of the log.
  await openReading(page, on(SHOP, 'partition=0&offset=0&decoded=zzz-nothing'));
  await expect(page.getByTestId('messages-empty')).toContainText('Aucun message ne correspond. 6 parcourus.');
  await expect(page.getByTestId('messages-log-start-empty')).toContainText('commence à l’offset 0');
  await expect(page.getByTestId('messages-view')).toHaveCount(0);
});

const raws = (page: Page) => page.getByTestId('messages-raw').locator('li.raw');

test('RAW shows the bytes of the key, the value and the headers, and marks the header of the registry; the switch reads nothing', async ({ page }) => {
  const asked: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/api/') && r.url().includes('/messages?')) asked.push(r.url());
  });
  await page.goto(on(SHOP));
  await expect(status(page)).toContainText('6 messages, offsets 0 à 5');
  const before = asked.length;
  await page.getByTestId('messages-view-raw').click();
  await expect(page).toHaveURL(/view=raw/);
  await expect(raws(page)).toHaveCount(6);
  // `{"order_id"` as bytes and as text, then the key `k-1` and the header `trace-id=t-1`.
  const first = page.getByTestId('raw-0');
  await expect(first.getByTestId('raw-value')).toContainText('0000  7b 22 6f 72 64 65 72 5f  {"order_');
  await expect(first.getByTestId('raw-key')).toContainText('6b 2d 31 · k-1');
  await expect(first.getByTestId('raw-headers')).toContainText('trace-id = 74 2d 31 · t-1');
  await expect(first.getByTestId('raw-registry')).toHaveCount(0);
  await expect(first).toContainText('Clé : 3 B · valeur : ');
  expect(asked.length).toBe(before);
  await page.getByTestId('messages-view-table').click();
  await page.getByTestId('messages-view-raw').click();
  await expect(raws(page)).toHaveCount(6);
  expect(asked.length).toBe(before);

  // A value that begins with the wire format of the registry: the magic byte and the identifier are named.
  await page.goto(on(LOST, 'partition=0&offset=0&view=raw'));
  const lost = page.getByTestId('raw-0');
  await expect(lost.getByTestId('raw-value')).toContainText('0000  00 00 00 00 63 7a 65 62');
  await expect(lost.getByTestId('raw-registry')).toContainText('octet magique 0x00');
  await expect(lost.getByTestId('raw-registry')).toContainText('id de schéma 99');
  await expect(lost.getByTestId('raw-registry')).toContainText('en-tête du registre : 5 octets');
  await expect(lost.getByTestId('raw-value').locator('.mg')).toHaveText('00');
  await expect(lost.getByTestId('raw-value').locator('.id')).toHaveText('00 00 00 63');
});

test('a long value is drawn by its first bytes, whole on a click, and says where the server cut it', async ({ page }) => {
  await page.goto(on(BIG, 'partition=0&offset=0&view=raw'));
  await expect(raws(page)).toHaveCount(9);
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

  await page.goto(on(MASKED, 'partition=0&offset=0'));
  await expect(page.getByTestId('trow-0')).toHaveCount(0);
  await expect(page.locator('li.message')).toHaveCount(1);
  await expect(page.getByTestId('messages-view-raw')).toBeDisabled();
  await expect(page.getByTestId('messages-view-note')).toHaveCount(0);
  await page.getByTestId('messages-view-raw').locator('..').hover();
  await expect(page.getByRole('tooltip')).toContainText('une règle de masquage vise ce topic');
  // An address that asks for RAW gets the JSON, not the bytes.
  await page.goto(on(MASKED, 'partition=0&offset=0&view=raw'));
  await expect(page.locator('li.message')).toHaveCount(1);
  await expect(page.getByTestId('messages-raw')).toHaveCount(0);
  await expect(page.getByTestId('messages-view-raw')).toBeDisabled();
});

test('an account exempted from the masking has the RAW of the same topic', async ({ browser }) => {
  const context = await browser.newContext({ baseURL, locale: 'fr-FR' });
  const page = await context.newPage();
  await login(page, 'dpo');
  await page.goto(on(MASKED, 'partition=0&offset=0&view=raw'));
  await expect(raws(page)).toHaveCount(1);
  await expect(page.getByTestId('raw-0').getByTestId('raw-value')).toContainText('0000  7b 22 63 75 73 74 6f 6d  {"custom');
  await expect(page.getByTestId('messages-view-raw')).toBeEnabled();
  await context.close();
});

const offsetsOf = (page: Page) => page.locator('li.message .offset').allTextContents().then((l) => l.map((x) => Number(x)));

test('a reading around an offset takes the messages before, the offset and the messages after, and flags the offset', async ({ page }) => {
  const asked: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/api/') && r.url().includes('/messages?')) asked.push(r.url());
  });
  await page.goto(on('clickstream', 'partition=0'));
  await page.getByTestId('messages-around').fill('1000');
  await page.getByTestId('messages-read').click();
  // 10 before and 40 after are the defaults: the address keeps them to itself.
  await expect(page).toHaveURL(/around=1000/);
  await expect(page).not.toHaveURL(/before=|after=|offset=/);
  await expect(status(page)).toContainText('51 messages, offsets 990 à 1 040');
  await expect(status(page)).toHaveAttribute('data-stopped', 'until');
  await expect(status(page)).toContainText('jusqu’à l’offset 1 040 inclus');
  // Only its own window is asked for: an offset or a date with it would be refused by the server.
  expect(asked.at(-1)).toContain('around=1000');
  expect(asked.at(-1)).not.toMatch(/[?&](offset|from|until)=/);
  await expect(page.getByTestId('message-1000').getByTestId('message-next')).toHaveText('offset demandé');
  await expect(page.getByTestId('messages-next')).toHaveCount(0);
  await expect(page.getByTestId('messages-prev')).toHaveCount(0);

  await page.getByTestId('messages-before').fill('5');
  await page.getByTestId('messages-after').fill('3');
  await page.getByTestId('messages-read').click();
  await expect(page).toHaveURL(/before=5&after=3/);
  await expect(status(page)).toContainText('9 messages, offsets 995 à 1 003');
  // The line of the offset is marked in the table too, and in RAW.
  await page.getByTestId('messages-view-table').click();
  await expect(page.getByTestId('trow-1000')).toHaveClass(/pivot/);
  await page.getByTestId('messages-view-raw').click();
  await expect(page.getByTestId('raw-1000')).toHaveClass(/pivot/);
  // The start of the log bounds the window: around 3 holds the 3 messages before it, not ten.
  await page.goto(on('clickstream', 'partition=0&around=3'));
  await expect(status(page)).toContainText('44 messages, offsets 0 à 43');
});

test('a window larger than the cap goes on to its end, not to the end of the log', async ({ page }) => {
  await page.goto(on('clickstream', 'partition=0&around=500&before=120&after=100'));
  await expect(status(page)).toContainText('100 messages, offsets 380 à 479');
  await expect(status(page)).toHaveAttribute('data-stopped', 'limit');
  await expect(status(page)).toContainText('la fenêtre se poursuit');
  await expect(page.getByTestId('messages-prev')).toHaveCount(0);
  await page.getByTestId('messages-next').click();
  await expect(page).toHaveURL(/offset=480&until_offset=601/);
  await expect(status(page)).toContainText('100 messages, offsets 480 à 579');
  await page.getByTestId('messages-next').click();
  await expect(status(page)).toContainText('21 messages, offsets 580 à 600');
  await expect(status(page)).toHaveAttribute('data-stopped', 'until');
  await expect(page.getByTestId('messages-next')).toHaveCount(0);
  await expect(page.getByTestId('messages-prev')).toHaveCount(0);
});

test('the export of a reading around an offset is that window, with its own scope', async ({ page }) => {
  await page.goto(on('clickstream', 'partition=0&around=1000'));
  await expect(status(page)).toContainText('51 messages');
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
  // The positions of a group on a topic: one link a partition that has a commit.
  await page.goto(crossingUrl('banc', 'analytics', 'orders', 'partitions'));
  const row = page.getByTestId('crossing-partition').first();
  await expect(row).toBeVisible();
  const [p, commit] = [await row.getAttribute('data-partition'), await row.getAttribute('data-commit')];
  expect(commit, 'the stopped group has a position').toBeTruthy();
  await page.getByTestId(`crossing-around-${p}`).click();
  await expect(page).toHaveURL(new RegExp(`/c/banc/messages\\?.*topic=orders.*partition=${p}.*around=${commit}.*group=analytics`));
  await expect(page.getByTestId('messages-around-from')).toContainText(`analytics est à l’offset ${Number(commit).toLocaleString('fr-FR')}`);
  await expect(page.getByTestId(`message-${commit}`).getByTestId('message-next')).toHaveText('prochain message de analytics');
  await expect(page.getByTestId('messages-around')).toHaveValue(commit!);

  // The page of the group: its topic, and the partition where it is the most behind, read around its position.
  await page.goto('/c/banc/g/analytics?view=messages');
  await page.getByTestId('group-around-orders').click();
  await expect(page).toHaveURL(/\/c\/banc\/messages\?.*topic=orders/);
  await expect(page).toHaveURL(/partition=\d+/);
  await expect(page).toHaveURL(/around=\d+/);
  await expect(page).not.toHaveURL(/[?&]offset=/);
  await expect(page.getByTestId('messages-why')).toContainText('analytics');
  await expect(page.getByTestId('message-next')).toHaveText('prochain message de analytics');
});

test('on a narrow screen the page does not scroll sideways, whatever the view', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 800 });
  // The screen is what is under the header of the application (which has its own narrow-screen behaviour): its box must hold all
  // of its content, the tables and the dumps scrolling inside theirs.
  const fits = () => page.evaluate(() => { const m = document.querySelector('main')!; return m.scrollWidth <= m.clientWidth; });
  for (const [topic, view] of [
    [SHOP, 'json'],
    [SHOP, 'table'],
    [WIDE, 'table'],
    [BIG, 'raw'],
    [SHOP, 'raw'],
  ] as const) {
    await page.goto(on(topic, `partition=0&offset=0&view=${view}`));
    await expect(status(page)).toBeVisible();
    await expect(page.getByTestId('messages-view')).toBeVisible();
    expect(await fits(), `${topic} ${view}`).toBe(true);
  }
  // The form itself, with the topics and the caps.
  await page.goto('/c/atelier/messages');
  await expect(page.getByTestId('messages-pick')).toBeVisible();
  expect(await fits(), 'the page with no topic').toBe(true);
});
