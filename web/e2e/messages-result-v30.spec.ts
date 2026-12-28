import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { readFileSync } from 'node:fs';
import { openReading } from './messages-ask';
import { openPiece } from './messages-ask';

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

// A line is mounted only where it shows whole: what every line says is gathered by scrolling the list to its end.
const row = (page: Page, partition: number, offset: number) => page.getByTestId(`message-row-${partition}-${offset}`);
const status = (page: Page) => page.getByTestId('messages-status');
async function allRows(page: Page) {
  const seen = new Map<string, string[]>();
  const list = page.locator('.list .scroller');
  for (;;) {
    const shown = await list.locator('[data-testid^="message-row-"]').evaluateAll((l) =>
      l.map((e) => [e.getAttribute('data-testid')!, [...e.querySelectorAll('[data-testid^="message-mark-"]')].map((m) => `${m.getAttribute('data-testid')}=${m.textContent}`)] as const),
    );
    for (const [id, marks] of shown) seen.set(id, [...marks]);
    const moved = await list.evaluate(async (e) => {
      const from = e.scrollTop;
      e.scrollTop += e.clientHeight / 2;
      await new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)));
      return e.scrollTop > from;
    });
    if (!moved) return seen;
  }
}

test('the lines say their size and their schema, and the columns are kept in this browser', async ({ page }) => {
  await page.goto(OPEN);
  await expect(status(page)).toHaveText('100 messages lus');
  // The size is on the line and in the column at the right; the schema and the age of the chosen message are there too.
  await expect(page.locator('[data-testid^="message-row-"]').first()).toContainText(/\d\s?(o|Kio)/);
  const detail = page.getByTestId('message-detail');
  await expect(detail.getByTestId('message-size')).toHaveText(/^\d/);
  await expect(detail.getByTestId('message-schema')).toContainText(/(#|id )\d+/);
  await expect(detail.getByTestId('message-age')).toHaveText(/^\d+ (s|min|h|j)/);

  // A column taken off is kept in this browser.
  const columns = page.getByTestId('messages-columns');
  const said = await columns.innerText();
  await columns.click();
  const first = page.locator('input[data-testid^="messages-column-"]:checked').first();
  const id = (await first.getAttribute('data-testid'))!;
  await first.click();
  await expect(page.getByTestId(id)).not.toBeChecked();
  await expect(columns).not.toHaveText(said);
  const less = await columns.innerText();
  await page.reload();
  await expect(status(page)).toHaveText('100 messages lus');
  await expect(columns).toHaveText(less);
  await columns.click();
  await expect(page.getByTestId(id)).not.toBeChecked();
  // Put back, for the specs that follow in this browser.
  await page.getByTestId(id).click();
  await expect(columns).toHaveText(said);
});

test('a value that the masking hides says no schema: the column is empty, the size stays', async ({ page }) => {
  await page.goto(`/c/atelier/t/${mask}?tab=messages&partition=0&offset=0`);
  await expect(row(page, 0, 0)).toBeVisible();
  const detail = page.getByTestId('message-detail');
  await expect(detail.getByTestId('message-size')).toHaveText(/^\d/);
  await expect(detail.getByTestId('message-schema')).toHaveCount(0);
  const body = await (await page.request.get(`/api/v1/clusters/atelier/topics/${mask}/messages?partition=0&offset=0`)).text();
  expect(body).not.toContain('schema_id');
});

test('an exempted account reads the schema of the same message', async ({ page }) => {
  await page.goto(`/c/atelier/t/${mask}?tab=messages&partition=0&offset=0`);
  await expect(page.getByTestId('message-detail').getByTestId('message-schema')).toContainText(/(#|id )7\b/);
});

test('a null key, a key of 216 characters and a value that is no JSON are told in the line', async ({ page }) => {
  await page.goto(`/c/atelier/t/${odd}?tab=messages&partition=0&offset=0`);
  await expect(status(page)).toHaveText('3 messages lus');
  const detail = page.getByTestId('message-detail');
  // A null key: a dash on the line and in the column.
  await expect(row(page, 0, 0).locator('.key')).toHaveText('—');
  await row(page, 0, 0).click();
  await expect(detail.getByTestId('message-key-null')).toHaveText('—');
  // 6f: cut on the line, with its length; the whole is in its bubble and in the column.
  await expect(row(page, 0, 1).getByTestId('message-key-cut')).toContainText('216 car.');
  const key = row(page, 0, 1).locator('.key');
  await expect(key).toHaveAttribute('title', LONG);
  await expect(key).toContainText('client-004812|panier|');
  await expect(key).toContainText('variante=B');
  expect(await key.locator('.cut').evaluate((e) => e.scrollWidth > e.clientWidth)).toBe(true);
  await row(page, 0, 1).click();
  await expect(detail.getByTitle(LONG)).toBeVisible();
  // 6c: the value begins like JSON and is not.
  await row(page, 0, 2).click();
  await expect(row(page, 0, 2)).toHaveClass(/warn/);
  await expect(row(page, 0, 0)).not.toHaveClass(/warn/);
  await expect(page.locator('.list .foot')).toContainText('JSON cassé 1');
});

test('the mark « masquée » is in the line of a value that a rule hides, and « ancien schéma » on the version that a later one replaces', async ({ page }) => {
  await page.goto(`/c/atelier/t/${mask}?tab=messages&partition=0&offset=0`);
  await expect(row(page, 0, 0).getByTestId('message-mark-masked')).toHaveText('masquée');
  // orders is written in two versions of its schema: the first one is old as soon as the second is in the reading.
  await page.goto('/c/atelier/t/orders?tab=messages&partition=2&offset=100');
  await expect(status(page)).toHaveText('100 messages lus');
  const versions = await page.request.get('/api/v1/clusters/atelier/topics/orders/messages?partition=2&offset=100&limit=100');
  const items = (await versions.json()).items as { offset: number; value: { schema?: { version: number } } }[];
  const flagged = items.filter((m) => m.value.schema?.version === 1).map((m) => `message-row-2-${m.offset}`);
  expect(flagged.length).toBeGreaterThan(0);
  const seen = await allRows(page);
  expect(seen.size).toBe(100);
  const marked = [...seen].filter(([, marks]) => marks.includes('message-mark-old=ancien schéma')).map(([id]) => id);
  expect(marked.sort()).toEqual(flagged.sort());
  expect([...seen.values()].flat().filter((m) => m.startsWith('message-mark-masked'))).toEqual([]);
});

test('the format of the key is chosen at the result, kept for the topic, and asks to read again; an address with it still reads on opening', async ({ page }) => {
  const asked: string[] = [];
  page.on('request', (r) => /\/messages\?/.test(r.url()) && asked.push(r.url()));
  const key = (offset: number) => row(page, 0, offset).locator('.key');
  await page.goto(`/c/atelier/t/${fmt}?tab=messages&partition=0&offset=0`);
  await expect(status(page)).toHaveText('2 messages lus');
  await expect(key(0)).toContainText('ABCDEFGH');
  const before = asked.length;
  await openPiece(page, 'what');
  await page.getByTestId('messages-keyas-long').click();
  await expect(page).toHaveURL(/key_as=long/);
  // Nothing is read: the result says that it is to be read again.
  await expect(page.getByTestId('messages-reread')).toBeVisible();
  await page.waitForTimeout(300);
  expect(asked.length).toBe(before);
  await expect(key(0)).toContainText('ABCDEFGH');
  await page.getByTestId('messages-read').click();
  await expect(key(0)).toContainText('4702394921427289928');
  await expect(page.getByTestId('messages-reread')).toHaveCount(0);
  expect(asked.at(-1)).toContain('key_as=long');
  // A key that is not 8 bytes is shown as it is.
  await expect(key(1)).toContainText('k-1');

  // Kept for the topic: an address with no format has it.
  await page.goto(`/c/atelier/t/${fmt}?tab=messages&partition=0&offset=0`);
  await expect(key(0)).toContainText('4702394921427289928');
  await openPiece(page, 'what');
  await expect(page.getByTestId('messages-keyas-long')).toHaveAttribute('aria-pressed', 'true');
  // Not a filter: the address with the format reads by itself.
  await page.goto(`/c/atelier/t/${fmt}?tab=messages&partition=0&offset=0&key_as=uuid`);
  await expect(status(page)).toHaveText('2 messages lus');
  await openPiece(page, 'what');
  await page.getByTestId('messages-keyas-auto').click();
  await page.getByTestId('messages-read').click();
  await expect(key(0)).toContainText('ABCDEFGH');
});

test('the blocks of the key format are off where a rule hides the key, and the server ignores the format', async ({ page }) => {
  await page.goto(`/c/atelier/t/${mask}?tab=messages&partition=0&offset=0`);
  await expect(status(page)).toHaveText('1 message lu');
  await openPiece(page, 'what');
  await expect(page.getByTestId('messages-keyas-long')).toBeDisabled();
  const r = await page.request.get(`/api/v1/clusters/atelier/topics/${mask}/messages?partition=0&offset=0&key_as=hex`);
  expect(JSON.stringify((await r.json()).items[0].key)).not.toContain('6b2d30');
});

test('the sizes and the schemas of everything the reading went through are counted, and a click proposes the block', async ({ page }) => {
  await page.goto('/c/atelier/t/orders?tab=messages&partition=2&offset=100');
  await expect(status(page)).toHaveText('100 messages lus');
  // The server counts what the reading went through: the slices add up to the messages judged.
  const stats = (await (await page.request.get('/api/v1/clusters/atelier/topics/orders/messages?partition=2&offset=100&limit=100')).json()).stats;
  expect(stats.sizes.count).toBe(100);
  expect(stats.sizes.buckets.reduce((a: number, b: number) => a + b, 0)).toBe(100);
  await page.getByTestId('messages-top-size').click();
  await expect(page.getByTestId('size-histogram')).toBeVisible();
  await expect(page.getByTestId('size-line')).toContainText('Médiane ≈');
  await expect(page.getByTestId('size-line')).toContainText('99e centile ≈');
  // Two versions of the schema of orders: both identifiers, with their subject and version, and the old one said.
  const ids = stats.schemas.ids as { id: number; count: number }[];
  expect(ids.length).toBe(2);
  await page.getByTestId('messages-top-shapes').click();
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
  await expect(status(page)).toHaveText('100 messages lus');
  const edges = (await (await page.request.get('/api/v1/clusters/atelier/topics/clickstream/messages?partition=3&offset=500&limit=100')).json()).stats.sizes;
  const i = edges.buckets.findIndex((n: number, k: number) => k > 0 && n > 0);
  await page.getByTestId('messages-top-size').click();
  await expect(page.getByTestId('size-bucket-0')).toBeDisabled();
  if (i > 0) {
    await page.getByTestId(`size-bucket-${i}`).click();
    await expect(page).toHaveURL(/where=/);
    expect(decodeURIComponent(page.url())).toContain('"op":"size_ge"');
    expect(decodeURIComponent(page.url())).toContain(`"value":"${edges.edges[i - 1] / 1024}"`);
  }
});

test('the count of the schemas is not given where a rule hides the value, and the sizes are', async ({ page }) => {
  await page.goto(`/c/atelier/t/${mask}?tab=messages&partition=0&offset=0`);
  await expect(status(page)).toHaveText('1 message lu');
  await expect(page.getByTestId('messages-top-shapes')).toContainText('schémas masqués');
  await expect(page.getByTestId('schema-count-7')).toHaveCount(0);
  await page.getByTestId('messages-top-size').click();
  await expect(page.getByTestId('size-histogram')).toBeVisible();
  const body = await (await page.request.get(`/api/v1/clusters/atelier/topics/${mask}/messages?partition=0&offset=0`)).json();
  expect(body.stats.schemas).toBeUndefined();
  expect(body.stats.schemas_masked).toBe(true);
});

test('« les derniers » and a filter that finds nothing say the stretch of time they cover', async ({ page }) => {
  const covered = page.getByTestId('messages-top-covered');
  const judged = page.getByTestId('messages-top-judged');
  // One partition: the recent seconds that were gone through, up to when.
  await openReading(page, '/c/atelier/t/clickstream?tab=messages&partition=3&last=50');
  await expect(status(page)).toHaveText('50 messages lus');
  await expect(covered).toContainText(/\d.*lues, jusqu’à \d/);
  // Every partition: the same, over what was gone through.
  await openReading(page, '/c/atelier/t/clickstream?tab=messages&partition=all&last=100');
  await expect(status(page)).toHaveText('100 messages lus');
  await expect(covered).toContainText(/\d.*lues, jusqu’à \d/);
  // State 6a: nothing found, and the period that was judged.
  await openReading(page, '/c/atelier/t/clickstream?tab=messages&partition=3&last=50&value=zzzz-no-such-text');
  await expect(page.getByTestId('messages-empty')).toBeVisible();
  await expect(judged).toContainText(/\d.* à .*\d/);
  // From an offset, stopped by its budget: it says from where to where.
  await openReading(page, '/c/atelier/t/clickstream?tab=messages&partition=3&offset=0&value=zzzz');
  // It goes through its whole budget of 200 000 messages: about 5 s alone, more on a busy machine.
  await expect(page.getByTestId('messages-empty')).toBeVisible({ timeout: 30_000 });
  await expect(judged).toContainText(/\d.* à .*\d/);
  // A reading that finds something says nothing of a judged period.
  await page.goto('/c/atelier/t/clickstream?tab=messages&partition=3&offset=500');
  await expect(status(page)).toHaveText('100 messages lus');
  await expect(judged).toHaveCount(0);
});

test('the search in the page looks in the text on the screen, jumps from one message to the next, and reads nothing', async ({ page }) => {
  const asked: string[] = [];
  page.on('request', (r) => /\/messages\?/.test(r.url()) && asked.push(r.url()));
  await page.goto(`/c/atelier/t/${srch}?tab=messages&partition=0&offset=0`);
  await expect(status(page)).toHaveText('3 messages lus');
  const before = asked.length;
  const find = page.getByTestId('messages-find');
  const count = page.getByTestId('messages-find-count');
  await expect(find).toHaveAttribute('placeholder', /3/);
  // The newest first.
  await find.fill('"id"');
  await expect(count).toHaveText('1 sur 3');
  await expect(row(page, 0, 2)).toHaveAttribute('aria-pressed', 'true');
  await find.press('Enter');
  await expect(row(page, 0, 1)).toHaveAttribute('aria-pressed', 'true');
  await expect(count).toHaveText('2 sur 3');
  await find.fill('b2');
  await expect(count).toHaveText('1 sur 1');
  await expect(row(page, 0, 1)).toHaveAttribute('aria-pressed', 'true');
  await expect(row(page, 0, 0)).toHaveAttribute('aria-pressed', 'false');
  await find.fill('');
  await expect(count).toHaveCount(0);
  expect(asked.length).toBe(before);
});

// The new screen: the lines are buttons, the partition is a piece of the sentence.
import { choosePartitions as sayPartitions, openPiece as sayPiece } from './messages-ask';

const lineRows = (page: Page) => page.locator('[data-testid^="message-row-"]');
/** The reading on screen is the one of this partition. */
async function onPartition(page: Page, p: number) {
  await expect(page.locator(`[data-testid^="message-row-${p}-"]`).first()).toBeVisible();
}
async function readPartition(page: Page, p: number) {
  await sayPartitions(page, p);
  await page.getByTestId('messages-read').click();
  await onPartition(page, p);
}

test('the search finds the masked text, never the clear one', async ({ page }) => {
  await page.goto(`/c/atelier/t/${srch}?tab=messages&partition=0&offset=0`);
  await expect(lineRows(page)).toHaveCount(3);
  await page.getByTestId('messages-find').fill('j•••@example.com');
  await expect(page.getByTestId('messages-find-count')).toHaveText('1 sur 1');
  await page.getByTestId('messages-find').fill('jane.doe');
  await expect(page.getByTestId('messages-find-count')).toHaveText('0 sur 0');
});

test('an exempted account searches the clear text', async ({ page }) => {
  await page.goto(`/c/atelier/t/${srch}?tab=messages&partition=0&offset=0`);
  await expect(lineRows(page)).toHaveCount(3);
  await page.getByTestId('messages-find').fill('jane.doe');
  await expect(page.getByTestId('messages-find-count')).toHaveText('1 sur 1');
});

/** Opens « Exporter », at the foot of the column, unless it is open. */
async function openExport(page: Page) {
  const box = page.getByTestId('messages-export');
  if ((await box.getAttribute('open')) === null) await box.locator('summary').click();
  return box;
}

/** Exports what is ticked, or the page when nothing is, and gives the file that the browser saves. */
async function exported(page: Page, format: 'csv' | 'json', what: 'selection' | 'page' = 'selection') {
  const box = await openExport(page);
  await box.getByRole('button', { name: format.toUpperCase(), exact: true }).click();
  const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId(`messages-export-${what}`).click()]);
  return { name: download.suggestedFilename(), text: readFileSync(await download.path(), 'utf8') };
}
const auditOf = async (page: Page, target: string) => {
  const log = (await (await page.request.get('/api/v1/audit?cluster=atelier&limit=100')).json()) as { action: string; actor: string; target?: string; details: Record<string, unknown> }[];
  return log.filter((x) => x.action === 'messages.export' && x.target === target);
};

test('lines are selected, counted and cleared, and « Exporter » makes the file of the selection after the server wrote the audit entry', async ({ page }) => {
  await page.goto('/c/atelier/t/clickstream?tab=messages&partition=3&offset=500');
  await expect(page.getByTestId('messages-status')).toHaveText('100 messages lus');
  const picked = page.getByTestId('messages-export-selection');
  await openExport(page);
  await expect(picked).toHaveText('La sélection (0)');
  await expect(picked).toBeDisabled();
  await expect(page.getByTestId('messages-export-page')).toBeEnabled();
  await openExport(page);
  // The newest comes first: these three are at the top of the list.
  const tickThree = async () => {
    for (const o of [599, 595, 590]) await page.getByTestId(`message-pick-3-${o}`).check();
  };
  await tickThree();
  await expect(picked).toHaveText('La sélection (3)');
  await openExport(page);
  await page.getByTestId('selection-clear').click();
  await expect(picked).toHaveText('La sélection (0)');
  await expect(page.getByTestId('message-pick-3-599')).not.toBeChecked();
  await page.getByTestId('messages-export').locator('summary').click();
  await tickThree();

  const before = (await auditOf(page, 'atelier/clickstream/selection')).length;
  const json = await exported(page, 'json');
  const doc = JSON.parse(json.text);
  expect(doc.filters.selection).toBe(true);
  expect(doc.items.map((m: { offset: number }) => m.offset)).toEqual([599, 595, 590]);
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
  expect(lines[1]).toMatch(/^3,599,/);
  expect(lines[0]).toMatch(/^partition,offset,date,key,value,headers,.*,size,.*schema_id,.*compression,timestamp_type$/);
  // One entry of the audit trail for each, the same as the export of the server, saying it is a selection and where.
  const mine = await auditOf(page, 'atelier/clickstream/selection');
  expect(mine.length).toBe(before + 2);
  expect(mine[0].details).toMatchObject({ selection: true, format: 'csv', read: 3, masked: false });
  expect(JSON.stringify(mine[0].details)).not.toContain('"value"');
});

test('without a selection « Exporter » takes the reading on screen', async ({ page }) => {
  await page.goto(`/c/atelier/t/${fmt}?tab=messages&partition=0&offset=0`);
  await expect(lineRows(page)).toHaveCount(2);
  const doc = JSON.parse((await exported(page, 'json', 'page')).text);
  // The file holds the page in the order of the screen: the newest first.
  expect(doc.items.map((m: { offset: number; key: { text: string } }) => [m.offset, m.key.text])).toEqual([[1, 'k-1'], [0, 'ABCDEFGH']]);
});

test('a refusal of the server writes no file: the server is asked first', async ({ page }) => {
  await page.route('**/messages/export/selection', (route) => route.fulfill({ status: 503, json: { error: 'the masking rules are not in force', code: 'masking_unavailable' } }));
  await page.goto(`/c/atelier/t/${fmt}?tab=messages&partition=0&offset=0`);
  await expect(lineRows(page)).toHaveCount(2);
  let saved = false;
  page.on('download', () => (saved = true));
  await openExport(page);
  await page.getByTestId('messages-export-page').click();
  await expect(page.getByTestId('selection-error')).toBeVisible();
  await page.waitForTimeout(400);
  expect(saved).toBe(false);
});

test('a journal that cannot take the entry of the export writes no file, and says so in French', async ({ page }) => {
  await page.route('**/messages/export/selection', (route) => route.fulfill({ status: 503, json: { error: 'the journal does not take the entry of this export: nothing is given, try again', code: 'audit_unavailable' } }));
  await page.goto(`/c/atelier/t/${fmt}?tab=messages&partition=0&offset=0`);
  await expect(lineRows(page)).toHaveCount(2);
  let saved = false;
  page.on('download', () => (saved = true));
  await openExport(page);
  await page.getByTestId('messages-export-page').click();
  await expect(page.getByTestId('selection-error')).toContainText('Le journal n’a pas pris l’entrée de cet export');
  await expect(page.getByTestId('selection-error')).not.toContainText('does not take');
  await page.waitForTimeout(400);
  expect(saved).toBe(false);
});

test('the file of a selection carries the masked text, not the clear one', async ({ page }) => {
  await page.goto(`/c/atelier/t/${srch}?tab=messages&partition=0&offset=0`);
  await expect(lineRows(page)).toHaveCount(3);
  await page.getByTestId('message-pick-0-0').check();
  const json = await exported(page, 'json');
  expect(json.text).toContain('j•••@example.com');
  expect(json.text).not.toContain('jane.doe');
  expect(json.text).not.toContain('k-a');
  const mine = await auditOf(page, `atelier/${srch}/selection`);
  expect(mine[0].details).toMatchObject({ selection: true, masked: true, read: 1 });
});

test('an exempted account exports the clear text', async ({ page }) => {
  await page.goto(`/c/atelier/t/${srch}?tab=messages&partition=0&offset=0`);
  await expect(lineRows(page)).toHaveCount(3);
  await page.getByTestId('message-pick-0-0').check();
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
  await expect(page.getByTestId('messages-status')).toHaveText('100 messages lus');
  for (const p of [5, 7]) await readPartition(page, p);
  const reads = page.locator('[data-testid^="last-read-"]');
  await sayPiece(page, 'what');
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
  await onPartition(page, 3);
  await expect(page).toHaveURL(/partition=3/);
  await expect(page.getByTestId('messages-status')).toHaveText('100 messages lus');
  await sayPiece(page, 'what');
  await expect(reads.nth(2)).toHaveAttribute('aria-pressed', 'true');
  expect(asked.length).toBe(before);
  // A fourth reading pushes out the oldest.
  await readPartition(page, 9);
  await sayPiece(page, 'what');
  await expect(reads).toHaveCount(3);
  await expect(reads.nth(2)).toContainText('partition 5');
  await expect(page.getByTestId('last-reads')).not.toContainText('partition 3');
});

test('a reading is not brought back under other masking rules: it is withdrawn', async ({ page }) => {
  await page.goto('/c/atelier/t/clickstream?tab=messages&partition=3&offset=500');
  await expect(page.getByTestId('messages-status')).toHaveText('100 messages lus');
  await readPartition(page, 5);
  await sayPiece(page, 'what');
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
  await onPartition(page, 5);
});

test('the readings of the tab are also under the saved ones, and one picked there comes back without reading', async ({ page }) => {
  const asked = readsOf(page);
  await page.goto('/c/atelier/t/clickstream?tab=messages&partition=3&offset=500');
  await expect(page.getByTestId('messages-status')).toHaveText('100 messages lus');
  await readPartition(page, 5);
  const before = asked.length;
  await page.getByTestId('messages-mode-saved').click();
  const reads = page.getByTestId('messages-saved').locator('[data-testid^="last-read-"]');
  await expect(reads).toHaveCount(2);
  await reads.nth(1).click();
  await expect(page.getByTestId('messages-status')).toHaveText('100 messages lus');
  await onPartition(page, 3);
  await expect(page).toHaveURL(/partition=3/);
  expect(asked.length).toBe(before);
});

test('the tab keeps three readings in all, whatever their topic: the fourth, on another topic, pushes out the oldest', async ({ page }) => {
  await page.goto('/c/atelier/messages');
  const choose = async (search: string, topic: string) => {
    const box = page.getByTestId('messages-topic-search');
    await expect(box.or(page.getByTestId('messages-say-topic')).first()).toBeVisible();
    if (!(await box.isVisible())) await page.getByTestId('messages-say-topic').click();
    await box.fill(search);
    await page.getByTestId(`messages-topic-${topic}`).click();
    await expect(page).toHaveURL(new RegExp(`topic=${topic}`));
  };
  // How many readings of the topic on screen are offered, in the menu of « what to read ».
  const offered = async (n: number) => {
    await sayPiece(page, 'what');
    await expect(page.locator('[data-testid^="last-read-"]')).toHaveCount(n);
  };
  const readPart = (p: number) => readPartition(page, p);
  await choose('click', 'clickstream');
  await readPart(0);
  await readPart(1);
  await offered(2);
  await choose('orders', 'orders');
  await readPart(0);
  await offered(1);
  await readPart(1);
  await offered(2);
  // Three in all: the oldest of clickstream (partition 0) was pushed out by the second reading of orders.
  await choose('click', 'clickstream');
  const left = page.locator('[data-testid^="last-read-"]');
  await offered(1);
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
  await expect(page.getByTestId('messages-status')).toHaveText('100 messages lus');
  await readPartition(page, 5);
  await sayPiece(page, 'what');
  await expect(page.locator('[data-testid^="last-read-"]')).toHaveCount(2);
  await page.getByTestId('last-read-1').click();
  await onPartition(page, 3);
  await sayPiece(page, 'what');
  await expect(page.getByTestId('last-reads-gone')).toHaveCount(0);
  await expect(page.locator('[data-testid^="last-read-"]')).toHaveCount(2);
});

test('« Exporter pour traiter à froid » reads with the format of the key and the decoding of the address', async ({ page }) => {
  const exports: string[] = [];
  page.on('request', (r) => /\/messages\/export\?/.test(r.url()) && exports.push(r.url()));
  await openReading(page, `/c/atelier/t/${fmt}?tab=messages&partition=0&offset=0&key_as=long&value_as=text`);
  await expect(page.getByTestId('message-row-0-0').locator('.key')).toContainText('4702394921427289928');
  await openExport(page);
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

test('under the result, the export of the whole reading is at the foot of the column, and says why it cannot when it is off', async ({ page }) => {
  await page.goto('/c/atelier/t/clickstream?tab=messages&partition=3&offset=500');
  await expect(page.getByTestId('messages-status')).toHaveText('100 messages lus');
  await openExport(page);
  await page.getByTestId('export-button').click();
  await expect(page.getByTestId('messages-export')).toContainText('jusqu’à 10 000');
  await expect(page.getByTestId('export-format-csv')).toBeVisible();
  await expect(page.getByTestId('export-format-json')).toBeVisible();
  // On « Toutes » the export reads one partition: the button is off, and says why.
  await openReading(page, '/c/atelier/t/clickstream?tab=messages&partition=all&last=50');
  await expect(page.getByTestId('messages-status')).toHaveText('50 messages lus');
  await openExport(page);
  await expect(page.getByTestId('export-button')).toBeDisabled();
  await expect(page.getByTestId('export-button')).toHaveAttribute('title', /une seule partition/);
});
