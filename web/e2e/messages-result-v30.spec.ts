import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { readFileSync } from 'node:fs';
import { openReading } from './messages-ask';

// The result of a reading: the columns of
// the lines, the format of the key, the sizes and the schemas, the search in the page, the selection and its export, the last readings.
// The shared topics keep their messages: what needs a message of its own is written on a topic made here, on `atelier`, under a dated name.
const stamp = Date.now().toString(36);
const mask = `masked.c1b${stamp}`; // the rules of serve.sh hide its key, its card and its e-mail for `admin`, not for `dpo`
const rows = (page: Page) => page.locator('li.message');
const head = (page: Page) => page.locator('div.head[aria-hidden="true"] > span');
const OPEN = '/c/atelier/t/clickstream?tab=messages&partition=3&offset=500';

const odd = `c1b${stamp}`; // a null key, a very long key, a value that is not JSON
const LONG = 'client-004812|panier|7f3a91c2-5d0b-4e1a-9c7e-0b2f6d83a4c1|2026-11-26T14:02:11.482+01:00|canal=web|session=ae09c1d4-77b2-4f3e-8a15-3c9d02e6b7f0|relance=2|origine=campagne-black-friday-2026|agent=web-fr-0471|variante=B';

const srch = `masked.c1bsrch${stamp}`; // three messages, the e-mail of the first is hidden for `admin`
const fmt = `c1bfmt${stamp}`; // a key of 8 characters, which is 8 bytes: a Long when read as one

let seeded: Promise<void> | undefined;
async function seed(page: Page) {
  await act(page, { kind: 'topic.create', topic: mask, partitions: 1, replication: 3 });
  // A value in the wire format of the registry (the identifier 7) that the masking hides whole: it has a schema, and says none.
  await act(page, { kind: 'topic.create', topic: srch, partitions: 1, replication: 3 });
  await act(page, { kind: 'message.produce', topic: srch, partition: 0, key: 'k-a', value: '{"id":"A1","customer":{"email":"jane.doe@example.com"}}' });
  await act(page, { kind: 'message.produce', topic: srch, partition: 0, key: 'k-b', value: '{"id":"B2"}' });
  await act(page, { kind: 'message.produce', topic: srch, partition: 0, key: 'k-c', value: '{"id":"A3"}' });
  await act(page, { kind: 'topic.create', topic: fmt, partitions: 1, replication: 3 });
  await act(page, { kind: 'message.produce', topic: fmt, partition: 0, key: 'ABCDEFGH', value: '{"a":1}' });
  await act(page, { kind: 'message.produce', topic: fmt, partition: 0, key: 'k-1', value: '{"a":2}' });
  await act(page, { kind: 'topic.create', topic: odd, partitions: 1, replication: 3 });
  await act(page, { kind: 'message.produce', topic: odd, partition: 0, value: '{"a":1}' });
  await act(page, { kind: 'message.produce', topic: odd, partition: 0, key: LONG, value: '{"a":2}' });
  await act(page, { kind: 'message.produce', topic: odd, partition: 0, key: 'k-2', value: '{"order_id":"o-1",\n"x": 1,,\n}' });
  await act(page, { kind: 'message.produce', topic: mask, partition: 0, key: 'k-0', value: '\u0000\u0000\u0000\u0000\u0007{"customer":{"email":"jane@example.com"}}' });
}

test.beforeEach(async ({ page }) => {
  await login(page, test.info().title.startsWith('an exempted') ? 'dpo' : 'admin');
  seeded ??= seed(page);
  await seeded;
});

test('the lines say their size and their schema, and the columns are kept in this browser', async ({ page }) => {
  await page.goto(OPEN);
  await expect(rows(page)).toHaveCount(100);
  const first = rows(page).first();
  await expect(first.getByTestId('message-size')).toHaveText(/^\d/);
  await expect(first.getByTestId('message-schema-id')).toHaveText(/^#\d+$/);
  await expect(first.getByTestId('message-age')).toHaveCount(0);

  // The age is counted from the time of the reading, and is kept.
  await page.getByTestId('result-columns-age').click();
  await expect(first.getByTestId('message-age')).toHaveText(/^\d+ (s|min|h|j)/);
  await page.reload();
  await expect(rows(page)).toHaveCount(100);
  await expect(rows(page).first().getByTestId('message-age')).toBeVisible();
  await page.getByTestId('result-columns-size').click();
  await page.getByTestId('result-columns-schema').click();
  await expect(page.getByTestId('message-size')).toHaveCount(0);
  await expect(page.getByTestId('message-schema-id')).toHaveCount(0);
  // The head follows the lines.
  await expect(head(page)).toHaveCount(6);
  // Put back, for the specs that follow in this browser.
  await page.getByTestId('result-columns-size').click();
  await page.getByTestId('result-columns-schema').click();
  await page.getByTestId('result-columns-age').click();
  await expect(head(page)).toHaveCount(7);
});

test('a value that the masking hides says no schema: the column is empty, the size stays', async ({ page }) => {
  await page.goto(`/c/atelier/t/${mask}?tab=messages&partition=0&offset=0`);
  const line = page.getByTestId('message-0');
  await expect(line).toBeVisible();
  await expect(line.getByTestId('message-size')).not.toHaveText('—');
  await expect(line.getByTestId('message-schema-id')).toHaveText('');
  const body = await (await page.request.get(`/api/v1/clusters/atelier/topics/${mask}/messages?partition=0&offset=0`)).text();
  expect(body).not.toContain('schema_id');
});

test('an exempted account reads the schema of the same message', async ({ page }) => {
  await page.goto(`/c/atelier/t/${mask}?tab=messages&partition=0&offset=0`);
  await expect(page.getByTestId('message-0').getByTestId('message-schema-id')).toHaveText('#7');
});

test('a null key, a key of 216 characters and a value that is no JSON are told in the line', async ({ page }) => {
  await page.goto(`/c/atelier/t/${odd}?tab=messages&partition=0&offset=0`);
  await expect(rows(page)).toHaveCount(3);
  // 6f: cut in the middle, with its length; the unfolded message has the whole.
  await expect(page.getByTestId('message-0').getByTestId('message-key-null')).toHaveText('∅ clé nulle');
  const cut = page.getByTestId('message-1');
  await expect(cut.getByTestId('message-key-cut')).toContainText('216 car.');
  const keyText = await cut.locator('.key').innerText();
  expect(keyText).toContain('…');
  expect(keyText).toContain('client-004812|panier|');
  expect(keyText).toContain('variante=B');
  expect(keyText.length).toBeLessThan(80);
  await cut.getByRole('button').first().click();
  await expect(cut.locator('pre.body').nth(1)).toHaveText(LONG);
  // 6c: the value begins like JSON and is not.
  await expect(page.getByTestId('message-2').getByTestId('message-mark-unreadable')).toHaveText('indécodable');
  await expect(page.getByTestId('message-0').getByTestId('message-mark-unreadable')).toHaveCount(0);
});

test('the mark « masquée » is in the line of a value that a rule hides, and « ancien schéma » on the version that a later one replaces', async ({ page }) => {
  await page.goto(`/c/atelier/t/${mask}?tab=messages&partition=0&offset=0`);
  await expect(page.getByTestId('message-0').getByTestId('message-mark-masked')).toHaveText('masquée');
  // orders is written in two versions of its schema: the first one is old as soon as the second is in the reading.
  await page.goto('/c/atelier/t/orders?tab=messages&partition=2&offset=100');
  await expect(rows(page)).toHaveCount(100);
  const old = page.getByTestId('message-mark-old');
  expect(await old.count()).toBeGreaterThan(0);
  const versions = await page.request.get('/api/v1/clusters/atelier/topics/orders/messages?partition=2&offset=100&limit=100');
  const items = (await versions.json()).items as { offset: number; value: { schema?: { version: number } } }[];
  const flagged = items.filter((m) => m.value.schema?.version === 1).map((m) => m.offset);
  expect(await old.count()).toBe(flagged.length);
  await expect(page.getByTestId(`message-${flagged[0]}`).getByTestId('message-mark-old')).toHaveText('ancien schéma');
  await expect(page.getByTestId('message-mark-masked')).toHaveCount(0);
});

test('the format of the key is chosen at the result, kept for the topic, and asks to read again; an address with it still reads on opening', async ({ page }) => {
  const asked: string[] = [];
  page.on('request', (r) => /\/messages\?/.test(r.url()) && asked.push(r.url()));
  await page.goto(`/c/atelier/t/${fmt}?tab=messages&partition=0&offset=0`);
  await expect(rows(page)).toHaveCount(2);
  await expect(rows(page).first().locator('.key')).toContainText('ABCDEFGH');
  const before = asked.length;
  await page.getByTestId('messages-keyas-long').click();
  await expect(page).toHaveURL(/key_as=long/);
  // Nothing is read: the result says that it is to be read again.
  await expect(page.getByTestId('messages-reread')).toBeVisible();
  await page.waitForTimeout(300);
  expect(asked.length).toBe(before);
  await expect(rows(page).first().locator('.key')).toContainText('ABCDEFGH');
  await page.getByTestId('messages-reread-go').click();
  await expect(rows(page).first().locator('.key')).toContainText('4702394921427289928');
  await expect(page.getByTestId('messages-reread')).toHaveCount(0);
  expect(asked.at(-1)).toContain('key_as=long');
  // A key that is not 8 bytes is shown as it is.
  await expect(rows(page).nth(1).locator('.key')).toContainText('k-1');

  // Kept for the topic: an address with no format has it.
  await page.goto(`/c/atelier/t/${fmt}?tab=messages&partition=0&offset=0`);
  await expect(rows(page).first().locator('.key')).toContainText('4702394921427289928');
  await expect(page.getByTestId('messages-keyas-long')).toHaveAttribute('aria-pressed', 'true');
  // Not a filter: the address with the format reads by itself.
  await page.goto(`/c/atelier/t/${fmt}?tab=messages&partition=0&offset=0&key_as=uuid`);
  await expect(rows(page)).toHaveCount(2);
  await page.getByTestId('messages-keyas-auto').click();
  await page.getByTestId('messages-reread-go').click();
  await expect(rows(page).first().locator('.key')).toContainText('ABCDEFGH');
});

test('the blocks of the key format are off where a rule hides the key, and the server ignores the format', async ({ page }) => {
  await page.goto(`/c/atelier/t/${mask}?tab=messages&partition=0&offset=0`);
  await expect(rows(page)).toHaveCount(1);
  await expect(page.getByTestId('messages-keyas-long')).toBeDisabled();
  const r = await page.request.get(`/api/v1/clusters/atelier/topics/${mask}/messages?partition=0&offset=0&key_as=hex`);
  expect(JSON.stringify((await r.json()).items[0].key)).not.toContain('6b2d30');
});

test('the sizes and the schemas of everything the reading went through are counted, and a click proposes the block', async ({ page }) => {
  await page.goto('/c/atelier/t/orders?tab=messages&partition=2&offset=100');
  await expect(rows(page)).toHaveCount(100);
  await expect(page.getByTestId('size-histogram')).toBeVisible();
  // The server counts what the reading went through: the slices add up to the messages judged.
  const stats = (await (await page.request.get('/api/v1/clusters/atelier/topics/orders/messages?partition=2&offset=100&limit=100')).json()).stats;
  expect(stats.sizes.count).toBe(100);
  expect(stats.sizes.buckets.reduce((a: number, b: number) => a + b, 0)).toBe(100);
  await expect(page.getByTestId('size-line')).toContainText('Médiane ≈');
  await expect(page.getByTestId('size-line')).toContainText('99e centile ≈');
  // Two versions of the schema of orders: both identifiers, with their subject and version, and the old one said.
  const ids = stats.schemas.ids as { id: number; count: number }[];
  expect(ids.length).toBe(2);
  for (const { id, count } of ids) await expect(page.getByTestId(`schema-count-${id}`)).toContainText(`${count}`);
  await expect(page.getByTestId('schema-counts')).toContainText('sujet orders-value');
  await expect(page.getByTestId('schema-counts')).toContainText('ancien schéma');

  // A click on an identifier proposes « schéma = N » in the filter of the reading, and reads nothing.
  const asked: string[] = [];
  page.on('request', (r) => /\/messages\?/.test(r.url()) && asked.push(r.url()));
  await page.getByTestId(`schema-pick-${ids[0].id}`).click();
  await expect(page).toHaveURL(/where=/);
  expect(decodeURIComponent(page.url())).toContain('"op":"schema_id"');
  expect(decodeURIComponent(page.url())).toContain(`"value":"${ids[0].id}"`);
  await page.waitForTimeout(300);
  expect(asked.length).toBe(0);
  // The size too: the first slice that holds messages from 1 KiB on.
  await page.goto('/c/atelier/t/clickstream?tab=messages&partition=3&offset=500');
  await expect(rows(page)).toHaveCount(100);
  const edges = (await (await page.request.get('/api/v1/clusters/atelier/topics/clickstream/messages?partition=3&offset=500&limit=100')).json()).stats.sizes;
  const i = edges.buckets.findIndex((n: number, k: number) => k > 0 && n > 0);
  if (i > 0) {
    await page.getByTestId(`size-bucket-${i}`).click();
    expect(decodeURIComponent(page.url())).toContain('"op":"size_ge"');
    expect(decodeURIComponent(page.url())).toContain(`"value":"${edges.edges[i - 1]}"`);
  }
  await expect(page.getByTestId('size-bucket-0')).toBeDisabled();
});

test('the count of the schemas is not given where a rule hides the value, and the sizes are', async ({ page }) => {
  await page.goto(`/c/atelier/t/${mask}?tab=messages&partition=0&offset=0`);
  await expect(rows(page)).toHaveCount(1);
  await expect(page.getByTestId('schema-counts-masked')).toContainText('une règle de masquage vise la valeur');
  await expect(page.getByTestId('schema-count-7')).toHaveCount(0);
  await expect(page.getByTestId('size-histogram')).toBeVisible();
  const body = await (await page.request.get(`/api/v1/clusters/atelier/topics/${mask}/messages?partition=0&offset=0`)).json();
  expect(body.stats.schemas).toBeUndefined();
  expect(body.stats.schemas_masked).toBe(true);
});

test('« les derniers » and a filter that finds nothing say the stretch of time they cover', async ({ page }) => {
  // One partition: the recent seconds that were gone through.
  await openReading(page, '/c/atelier/t/clickstream?tab=messages&partition=3&last=50');
  await expect(rows(page)).toHaveCount(50);
  await expect(page.getByTestId('messages-cover')).toContainText(/ne couvrent que les .* s? les plus récentes de la partition/);
  // Every partition: from the oldest to the newest of what was gone through.
  await openReading(page, '/c/atelier/t/clickstream?tab=messages&partition=all&last=100');
  await expect(rows(page)).toHaveCount(100);
  await expect(page.getByTestId('messages-cover')).toContainText('du plus ancien au plus récent : de');
  // State 6a: nothing found, and what was gone through does not reach further back.
  await openReading(page, '/c/atelier/t/clickstream?tab=messages&partition=3&last=50&value=zzzz-no-such-text');
  await expect(page.getByTestId('messages-empty')).toBeVisible();
  await expect(page.getByTestId('messages-cover')).toContainText('les plus récentes de la partition');
  // From an offset, stopped by its budget: it did not begin at the end, so it says from where to where, never « les plus récentes ».
  await openReading(page, '/c/atelier/t/clickstream?tab=messages&partition=3&offset=0&value=zzzz');
  // It goes through its whole budget of 200 000 messages: about 5 s alone, more on a busy machine.
  await expect(page.getByTestId('messages-empty')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('messages-cover')).toContainText('du plus ancien au plus récent : de');
  await expect(page.getByTestId('messages-cover')).not.toContainText('les plus récentes');
  // A reading that is not the last N and finds something says nothing of it.
  await page.goto('/c/atelier/t/clickstream?tab=messages&partition=3&offset=500');
  await expect(rows(page)).toHaveCount(100);
  await expect(page.getByTestId('messages-cover')).toHaveCount(0);
});

test('the search in the page looks in the text on the screen, jumps from one message to the next, and reads nothing', async ({ page }) => {
  const asked: string[] = [];
  page.on('request', (r) => /\/messages\?/.test(r.url()) && asked.push(r.url()));
  await page.goto(`/c/atelier/t/${srch}?tab=messages&partition=0&offset=0`);
  await expect(rows(page)).toHaveCount(3);
  const before = asked.length;
  await page.getByTestId('page-search').fill('"id"');
  await expect(page.getByTestId('page-search-count')).toContainText('3 messages sur 3 · 1/3');
  await expect(page.getByTestId('message-0')).toHaveClass(/current/);
  await page.getByTestId('page-search-next').click();
  await expect(page.getByTestId('message-1')).toHaveClass(/current/);
  await expect(page.getByTestId('page-search-count')).toContainText('2/3');
  await page.getByTestId('page-search').fill('b2');
  await expect(page.getByTestId('page-search-count')).toContainText('1 message sur 3');
  await expect(page.getByTestId('message-1')).toHaveClass(/hit/);
  await expect(page.getByTestId('message-0')).not.toHaveClass(/hit/);
  await page.getByTestId('page-search-clear').click();
  await expect(page.getByTestId('page-search-count')).toHaveCount(0);
  expect(asked.length).toBe(before);
});

test('the search finds the masked text, never the clear one', async ({ page }) => {
  await page.goto(`/c/atelier/t/${srch}?tab=messages&partition=0&offset=0`);
  await expect(rows(page)).toHaveCount(3);
  await page.getByTestId('page-search').fill('j•••@example.com');
  await expect(page.getByTestId('page-search-count')).toContainText('1 message sur 3');
  await page.getByTestId('page-search').fill('jane.doe');
  await expect(page.getByTestId('page-search-count')).toContainText('Aucun message de la page');
});

test('an exempted account searches the clear text', async ({ page }) => {
  await page.goto(`/c/atelier/t/${srch}?tab=messages&partition=0&offset=0`);
  await expect(rows(page)).toHaveCount(3);
  await page.getByTestId('page-search').fill('jane.doe');
  await expect(page.getByTestId('page-search-count')).toContainText('1 message sur 3');
});

/** Clicks « Exporter » and gives the file that the browser saves. */
async function exported(page: Page, format: 'csv' | 'json') {
  await page.getByTestId(`selection-format-${format}`).click();
  const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('selection-export').click()]);
  return { name: download.suggestedFilename(), text: readFileSync(await download.path(), 'utf8') };
}
const auditOf = async (page: Page, target: string) => {
  const log = (await (await page.request.get('/api/v1/audit?cluster=atelier&limit=100')).json()) as { action: string; actor: string; target?: string; details: Record<string, unknown> }[];
  return log.filter((x) => x.action === 'messages.export' && x.target === target);
};

test('lines are selected, counted and cleared, and « Exporter » makes the file of the selection after the server wrote the audit entry', async ({ page }) => {
  await page.goto('/c/atelier/t/clickstream?tab=messages&partition=3&offset=500');
  await expect(rows(page)).toHaveCount(100);
  await expect(page.getByTestId('selection-count')).toHaveText('Aucun message sélectionné sur 100');
  await expect(page.getByTestId('selection-export')).toHaveText('Exporter la lecture affichée');
  const picks = page.getByTestId('message-select');
  for (const i of [0, 4, 9]) await picks.nth(i).check();
  await expect(page.getByTestId('selection-count')).toHaveText('3 messages sélectionnés sur 100');
  await page.getByTestId('selection-clear').click();
  await expect(page.getByTestId('selection-count')).toHaveText('Aucun message sélectionné sur 100');
  for (const i of [0, 4, 9]) await picks.nth(i).check();

  const before = (await auditOf(page, 'atelier/clickstream/selection')).length;
  const json = await exported(page, 'json');
  const doc = JSON.parse(json.text);
  expect(doc.filters.selection).toBe(true);
  expect(doc.items.map((m: { offset: number }) => m.offset)).toEqual([500, 504, 509]);
  // The fields of the table are in the file.
  expect(doc.items[0]).toHaveProperty('size');
  expect(doc.items[0]).toHaveProperty('schema_id');
  expect(doc.items[0].meta).toHaveProperty('compression');
  // The partition is in it, and nothing that the screen keeps for its views: the fields are those of the export of the server.
  expect(doc.items.map((m: { partition: number }) => m.partition)).toEqual([3, 3, 3]);
  for (const m of doc.items) {
    expect(m).not.toHaveProperty('raw');
    expect(m).not.toHaveProperty('cells');
  }
  await expect(page.getByTestId('selection-done')).toHaveText('3 messages exportés');
  const csv = await exported(page, 'csv');
  const lines = csv.text.split('\r\n').filter((l) => l && !l.startsWith('#'));
  expect(lines).toHaveLength(4);
  expect(lines[1]).toMatch(/^3,500,/);
  expect(lines[0]).toMatch(/^partition,offset,date,key,value,headers,.*,size,.*schema_id,.*compression,timestamp_type$/);
  // One entry of the audit trail for each, the same as the export of the server, saying it is a selection and where.
  const mine = await auditOf(page, 'atelier/clickstream/selection');
  expect(mine.length).toBe(before + 2);
  expect(mine[0].details).toMatchObject({ selection: true, format: 'csv', read: 3, masked: false });
  expect(JSON.stringify(mine[0].details)).not.toContain('"value"');
});

test('without a selection « Exporter » takes the reading on screen', async ({ page }) => {
  await page.goto(`/c/atelier/t/${fmt}?tab=messages&partition=0&offset=0`);
  await expect(rows(page)).toHaveCount(2);
  const doc = JSON.parse((await exported(page, 'json')).text);
  expect(doc.items).toHaveLength(2);
  expect(doc.items[0].key.text).toBe('ABCDEFGH');
});

test('a refusal of the server writes no file: the server is asked first', async ({ page }) => {
  await page.route('**/messages/export/selection', (route) => route.fulfill({ status: 503, json: { error: 'the masking rules are not in force', code: 'masking_unavailable' } }));
  await page.goto(`/c/atelier/t/${fmt}?tab=messages&partition=0&offset=0`);
  await expect(rows(page)).toHaveCount(2);
  let saved = false;
  page.on('download', () => (saved = true));
  await page.getByTestId('selection-export').click();
  await expect(page.getByTestId('selection-error')).toBeVisible();
  await page.waitForTimeout(400);
  expect(saved).toBe(false);
});

test('a journal that cannot take the entry of the export writes no file, and says so in French', async ({ page }) => {
  await page.route('**/messages/export/selection', (route) => route.fulfill({ status: 503, json: { error: 'the journal does not take the entry of this export: nothing is given, try again', code: 'audit_unavailable' } }));
  await page.goto(`/c/atelier/t/${fmt}?tab=messages&partition=0&offset=0`);
  await expect(rows(page)).toHaveCount(2);
  let saved = false;
  page.on('download', () => (saved = true));
  await page.getByTestId('selection-export').click();
  await expect(page.getByTestId('selection-error')).toContainText('Le journal n’a pas pris l’entrée de cet export');
  await expect(page.getByTestId('selection-error')).not.toContainText('does not take');
  await page.waitForTimeout(400);
  expect(saved).toBe(false);
});

test('the file of a selection carries the masked text, not the clear one', async ({ page }) => {
  await page.goto(`/c/atelier/t/${srch}?tab=messages&partition=0&offset=0`);
  await expect(rows(page)).toHaveCount(3);
  await page.getByTestId('message-select').first().check();
  const json = await exported(page, 'json');
  expect(json.text).toContain('j•••@example.com');
  expect(json.text).not.toContain('jane.doe');
  expect(json.text).not.toContain('k-a');
  const mine = await auditOf(page, `atelier/${srch}/selection`);
  expect(mine[0].details).toMatchObject({ selection: true, masked: true, read: 1 });
});

test('an exempted account exports the clear text', async ({ page }) => {
  await page.goto(`/c/atelier/t/${srch}?tab=messages&partition=0&offset=0`);
  await expect(rows(page)).toHaveCount(3);
  await page.getByTestId('message-select').first().check();
  expect((await exported(page, 'json')).text).toContain('jane.doe@example.com');
});

/** The requests that read messages (not the estimate, not the progress). */
function readsOf(page: Page) {
  const asked: string[] = [];
  page.on('request', (r) => /\/messages\?/.test(r.url()) && asked.push(r.url()));
  return asked;
}

test('the last three readings come back as buttons, without reading the messages again, and the fourth pushes out the oldest', async ({ page }) => {
  const asked = readsOf(page);
  await page.goto('/c/atelier/t/clickstream?tab=messages&partition=3&offset=500');
  await expect(rows(page)).toHaveCount(100);
  for (const p of [5, 7]) {
    await page.getByTestId(`messages-partition-${p}`).click();
    await page.getByTestId('messages-read').click();
    await expect(page.getByTestId('messages-summary')).toContainText(`partition ${p}`);
  }
  const reads = page.locator('[data-testid^="last-read-"]');
  await expect(reads).toHaveCount(3);
  await expect(reads.nth(0)).toContainText('partition 7');
  await expect(reads.nth(2)).toContainText('partition 3');
  await expect(reads.nth(2)).toContainText('sans filtre');
  await expect(reads.nth(2)).toContainText('100 trouvés');
  // Back to the oldest: its page, its address, and not one request that reads messages.
  const before = asked.length;
  const masking = page.waitForRequest((r) => /\/masking$/.test(r.url()));
  await reads.nth(2).click();
  await masking;
  await expect(page.getByTestId('messages-summary')).toContainText('partition 3');
  await expect(page).toHaveURL(/partition=3/);
  await expect(rows(page)).toHaveCount(100);
  await expect(reads.nth(2)).toHaveAttribute('aria-pressed', 'true');
  expect(asked.length).toBe(before);
  // A fourth reading pushes out the oldest.
  await page.getByTestId('messages-partition-9').click();
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('messages-summary')).toContainText('partition 9');
  await expect(reads).toHaveCount(3);
  await expect(reads.nth(2)).toContainText('partition 5');
  await expect(page.getByTestId('last-reads')).not.toContainText('partition 3');
});

test('a reading is not brought back under other masking rules: it is withdrawn', async ({ page }) => {
  await page.goto('/c/atelier/t/clickstream?tab=messages&partition=3&offset=500');
  await expect(rows(page)).toHaveCount(100);
  await page.getByTestId('messages-partition-5').click();
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('messages-summary')).toContainText('partition 5');
  await expect(page.locator('[data-testid^="last-read-"]')).toHaveCount(2);
  // A rule has been added between the two clicks.
  await page.route(/\/topics\/clickstream\/masking$/, async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    await route.fulfill({ response: r, json: { ...body, rules: [...(body.rules ?? []), { name: 'added', field: 'value.customer.email', method: 'email', category: 'PII' }] } });
  });
  await page.getByTestId('last-read-1').click();
  await expect(page.getByTestId('last-reads-gone')).toContainText('règles de masquage');
  await expect(page.locator('[data-testid^="last-read-"]')).toHaveCount(1);
  await expect(page.getByTestId('messages-summary')).toContainText('partition 5');
});

test('the tab keeps three readings in all, whatever their topic: the fourth, on another topic, pushes out the oldest', async ({ page }) => {
  await page.goto('/c/atelier/messages');
  const choose = async (search: string, topic: string) => {
    await page.getByTestId('messages-topic-search').fill(search);
    await page.getByTestId(`messages-topic-found-${topic}`).click();
    await expect(page).toHaveURL(new RegExp(`topic=${topic}`));
  };
  const readPart = async (p: number) => {
    await page.getByTestId(`messages-partition-${p}`).click();
    await page.getByTestId('messages-read').click();
    await expect(page.getByTestId('messages-summary')).toContainText(`partition ${p}`);
  };
  await choose('click', 'clickstream');
  await readPart(0);
  await readPart(1);
  await expect(page.locator('[data-testid^="last-read-"]')).toHaveCount(2);
  await choose('orders', 'orders');
  await readPart(0);
  await expect(page.locator('[data-testid^="last-read-"]')).toHaveCount(1);
  await readPart(1);
  await expect(page.locator('[data-testid^="last-read-"]')).toHaveCount(2);
  // Three in all: the oldest of clickstream (partition 0) was pushed out by the second reading of orders.
  await choose('click', 'clickstream');
  const left = page.locator('[data-testid^="last-read-"]');
  await expect(left).toHaveCount(1);
  await expect(left.first()).toContainText('partition 1');
});

test('a reading that came back before the masking of the topic was known is not withdrawn when it is brought back', async ({ page }) => {
  // The masking of the page answers late: the first reading is kept while the topic's masking is still unknown to the page.
  let first = true;
  await page.route(/\/topics\/clickstream\/masking$/, async (route) => {
    if (first) {
      first = false;
      await new Promise((resolve) => setTimeout(resolve, 1500));
    }
    await route.continue();
  });
  await page.goto('/c/atelier/messages?topic=clickstream&partition=3&offset=500');
  await expect(rows(page)).toHaveCount(100);
  await page.getByTestId('messages-partition-5').click();
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('messages-summary')).toContainText('partition 5');
  await expect(page.locator('[data-testid^="last-read-"]')).toHaveCount(2);
  await page.getByTestId('last-read-1').click();
  await expect(page.getByTestId('messages-summary')).toContainText('partition 3');
  await expect(page.getByTestId('last-reads-gone')).toHaveCount(0);
  await expect(page.locator('[data-testid^="last-read-"]')).toHaveCount(2);
});

test('« Exporter pour traiter à froid » reads with the format of the key and the decoding of the address', async ({ page }) => {
  const exports: string[] = [];
  page.on('request', (r) => /\/messages\/export\?/.test(r.url()) && exports.push(r.url()));
  await openReading(page, `/c/atelier/t/${fmt}?tab=messages&partition=0&offset=0&key_as=long&value_as=text`);
  await expect(rows(page).first().locator('.key')).toContainText('4702394921427289928');
  await page.getByTestId('export-button').click();
  await page.getByTestId('export-format-json').click();
  const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
  const doc = JSON.parse(readFileSync(await download.path(), 'utf8'));
  expect(exports.at(-1)).toContain('key_as=long');
  expect(exports.at(-1)).toContain('value_as=text');
  // The key of 8 characters is the Long that the screen shows, and the file says how it was read.
  expect(doc.items[0].key.text).toBe('4702394921427289928');
  expect(doc.filters).toMatchObject({ key_as: 'long', value_as: 'text' });
});

test('under the result, « Exporter la lecture entière pour traiter à froid » takes the focus to the Export button, and says why it cannot when it is off', async ({ page }) => {
  await page.goto('/c/atelier/t/clickstream?tab=messages&partition=3&offset=500');
  await expect(rows(page)).toHaveCount(100);
  const cold = page.getByTestId('messages-cold');
  await expect(cold).toContainText('Exporter la lecture entière pour traiter à froid');
  await expect(cold).toContainText('jusqu’à 10 000 messages, en CSV ou en JSON');
  await cold.getByTestId('messages-cold-go').click();
  await expect(page.getByTestId('export-button')).toBeFocused();
  // On « Toutes » the export reads one partition: the button is off, and the link says why instead of doing nothing.
  await openReading(page, '/c/atelier/t/clickstream?tab=messages&partition=all&last=50');
  await expect(rows(page)).toHaveCount(50);
  await page.getByTestId('messages-cold-go').click();
  await expect(page.getByTestId('messages-cold-off')).toContainText('Sur « Toutes », l’export lit une seule partition');
});
