import { readFileSync } from 'node:fs';
import { test, expect, type Page, type Route } from '@playwright/test';
import { act, login } from './helpers';
import { choosePartitions, openReading } from './messages-ask';

// The export of a reading of messages (criterion 5 of the v18 framing): the button next to "Read" asks the server for the
// whole window in one request, and the file is the pages of `/messages` put end to end. The oracle reads the API itself
// (page.request, which the routes below do not touch). The cap is told by an answer whose `stopped` is changed on the way:
// 10,000 real messages would take too long here. The audit entry is read from the audit API.

const API = '/api/v1/clusters';
const MESSAGES = `${API}/banc/topics/clickstream/messages`;

interface Shown {
  text: string;
  format?: string;
  size?: number;
  truncated?: boolean;
  undecoded?: string;
}
interface Item {
  offset: number;
  timestamp: number;
  key: Shown;
  value: Shown;
  headers?: Record<string, string> | null;
}
interface Answer {
  items: Item[] | null;
  next: number;
  stopped: string;
}
interface Envelope {
  cluster: string;
  view: string;
  at: number;
  filters: Record<string, unknown>;
  items: Item[];
  stopped: string;
  next: number;
}

/** RFC 4180: quoted cells, doubled quotes, commas and line breaks in a quoted cell. */
function parseCSV(text: string): string[][] {
  const rows: string[][] = [];
  let row: string[] = [];
  let cell = '';
  let quoted = false;
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (quoted) {
      if (c !== '"') cell += c;
      else if (text[i + 1] === '"') (cell += '"'), i++;
      else quoted = false;
    } else if (c === '"') quoted = true;
    else if (c === ',') (row.push(cell), (cell = ''));
    else if (c === '\n') (row.push(cell), rows.push(row), (row = []), (cell = ''));
    else if (c !== '\r') cell += c;
  }
  return rows;
}

/** The columns of the CSV: the five of the screen, then what the text does not say of the key and of the value. */
const HEADER = 'offset,date,key,value,headers,key_size,key_format,key_truncated,key_undecoded,value_size,value_format,value_truncated,value_undecoded';

/** The lines of a CSV that come after its comment lines (`# ...`). */
const csvLines = (text: string) =>
  text
    .split('\r\n')
    .filter((l) => !l.startsWith('# '))
    .join('\r\n');

const isExport = (u: URL) => u.pathname.endsWith('/messages/export');

async function read(page: Page, path: string): Promise<Answer> {
  const r = await page.request.get(path);
  expect(r.ok(), await r.text()).toBe(true);
  return (await r.json()) as Answer;
}

/** A window of the first messages of `banc/clickstream` p0 that three pages of 50 do not exceed, read as the API gives it. */
async function span(page: Page) {
  const first = (await read(page, `${MESSAGES}?partition=0&offset=0&limit=1`)).items?.[0];
  expect(first).toBeTruthy();
  const from = first!.timestamp;
  // The bound is the date of the message after the 150th: ties of dates make the window a little shorter, never longer.
  const probe = await read(page, `${MESSAGES}?partition=0&from=${from}&limit=150`);
  const until = (await read(page, `${MESSAGES}?partition=0&offset=${probe.next}&limit=1`)).items![0].timestamp;
  const pages: Answer[] = [];
  let path = `${MESSAGES}?partition=0&from=${from}&until=${until}&limit=50`;
  for (;;) {
    const p = await read(page, path);
    pages.push(p);
    if (p.stopped !== 'limit') break;
    path = `${MESSAGES}?partition=0&offset=${p.next}&until=${until}&limit=50`;
  }
  return { from, until, pages, offsets: pages.flatMap((p) => (p.items ?? []).map((m) => m.offset)), last: pages[pages.length - 1] };
}

async function openWindow(page: Page, w: { from: number; until: number }) {
  // An address with dates fills the form: « Lire » first, then the same export.
  await openReading(page, `/c/banc/t/clickstream?tab=messages&partition=0&from=${w.from}&until=${w.until}`);
  await expect(page.getByTestId('messages-status')).toBeVisible();
}

/** « Exporter » at the foot of the column, then the box of the whole reading. */
async function openExport(page: Page) {
  const menu = page.getByTestId('messages-export');
  if ((await menu.getAttribute('open')) === null) await menu.locator('summary').click();
  await page.getByTestId('export-button').click();
}

/** Opens the box, takes a format and starts: the file the browser saves, if it does. */
async function exportAs(page: Page, format: 'csv' | 'json') {
  await openExport(page);
  await page.getByTestId(`export-format-${format}`).click();
  const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
  return { name: download.suggestedFilename(), text: readFileSync(await download.path(), 'utf8') };
}

test.describe('the window of banc/clickstream', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('the JSON holds the offsets of the pages of the API, in order, and the CSV one line each', async ({ page }) => {
    test.setTimeout(90_000);
    const w = await span(page);
    expect(w.pages.length).toBeGreaterThanOrEqual(2);
    expect(w.pages.length).toBeLessThanOrEqual(4);
    expect(w.last.stopped).toBe('until');
    await openWindow(page, w);

    // The box says what leaves: the window, the cap, the file.
    await openExport(page);
    await expect(page.getByTestId('export-pop')).toContainText('10 000');
    await expect(page.getByTestId('export-scope')).toContainText('partition 0');
    await expect(page.getByTestId('export-file')).toContainText('clickstream-p0');
    await page.getByTestId('export-close').click();

    const json = await exportAs(page, 'json');
    expect(json.name).toMatch(/^koncierge-banc-clickstream-p0-\d{4}-\d{2}-\d{2}\.json$/);
    const e = JSON.parse(json.text) as Envelope;
    expect(e.items.map((m) => m.offset)).toEqual(w.offsets);
    expect(e.cluster).toBe('banc');
    expect(e.view).toBe('clickstream-p0');
    expect(e.filters).toMatchObject({ partition: 0, from: w.from, until: w.until });
    expect(e.stopped).toBe('until');
    expect(e.next).toBe(w.last.next);
    // The file holds what the pages show, message by message.
    expect(e.items.map((m) => m.value.text)).toEqual(w.pages.flatMap((p) => (p.items ?? []).map((m) => m.value.text)));

    const done = page.getByTestId('export-done');
    await expect(done).toContainText(json.name);
    // The thousands are separated by a narrow no-break space: the text is compared without any space.
    expect(((await done.textContent()) ?? '').replace(/\s/g, '')).toContain(`${w.offsets.length}messagesexportés`);
    await expect(done).toContainText('journal d’audit');
    await expect(done).not.toContainText('masquage appliqué');
    await page.getByTestId('export-done-close').click();

    const csv = await exportAs(page, 'csv');
    const lines = csv.text.split('\r\n');
    expect(lines[0]).toMatch(/^# at=/);
    expect(lines[1]).toBe(`# filters=${JSON.stringify(e.filters)}`);
    // No cap: no further comment line, the header comes next.
    expect(lines[2]).toBe(HEADER);
    const rows = parseCSV(lines.slice(2).join('\r\n'));
    expect(rows.length - 1).toBe(w.offsets.length);
    expect(rows.slice(1).map((r) => Number(r[0]))).toEqual(w.offsets);
    expect(rows[1][1]).toBe(new Date(e.items[0].timestamp).toISOString());
  });

  test('the cap is told on the screen and in the comment lines of the CSV', async ({ page }) => {
    test.setTimeout(90_000);
    const w = await span(page);
    await openWindow(page, w);
    // The server answers whole; only the reason it stopped is changed, as if the window held more than 10,000 messages.
    await page.route(isExport, async (route: Route) => {
      const real = await route.fetch();
      const body = (await real.json()) as Answer;
      body.stopped = 'cap';
      await route.fulfill({ response: real, json: body });
    });

    const csv = await exportAs(page, 'csv');
    const n = w.offsets.length;
    const lines = csv.text.split('\r\n');
    expect(lines[2]).toBe(`# stopped=cap next=${w.last.next}`);
    expect(lines[3]).toBe(HEADER);
    expect(parseCSV(lines.slice(3).join('\r\n')).length - 1).toBe(n);

    const said = ((await page.getByTestId('export-done').textContent()) ?? '').replace(/\s/g, '');
    expect(said).toContain(`${n}messagesexportés`);
    expect(said).toContain(`l’offset${w.last.next}`);
    expect(said).toContain(csv.name);
    expect(said).toContain('estenregistré');
    await expect(page.getByTestId('export-cut')).toBeVisible();

    const json = JSON.parse((await exportAs(page, 'json')).text) as Envelope;
    expect(json.stopped).toBe('cap');
    expect(json.next).toBe(w.last.next);
  });

  test('a value that is cut or left in hexadecimal says so in its line of the CSV, and the JSON keeps it', async ({ page }) => {
    test.setTimeout(90_000);
    const w = await span(page);
    await openWindow(page, w);
    // The server answers whole; the first message is given as a value cut at 64 KiB of 900,000 bytes, the second as a binary
    // that the registry could not decode: the server's own answer for them is a shape, which a topic of the bench does not hold.
    await page.route(isExport, async (route: Route) => {
      const real = await route.fetch();
      const body = (await real.json()) as Answer;
      body.items![0].value = { text: 'x'.repeat(100), format: 'text', size: 900_000, truncated: true };
      body.items![1].value = { text: '00000000  00 01 02  |...|', format: 'binary', size: 3, undecoded: 'schema 42 unknown' };
      await route.fulfill({ response: real, json: body });
    });

    const csv = parseCSV(csvLines((await exportAs(page, 'csv')).text));
    const [head, cut, hex, whole] = csv;
    expect(head.join(',')).toBe(HEADER);
    const col = (row: string[], name: string) => row[head.indexOf(name)];
    expect(col(cut, 'value_size')).toBe('900000');
    expect(col(cut, 'value_format')).toBe('text');
    expect(col(cut, 'value_truncated')).toBe('true');
    expect(col(cut, 'value_undecoded')).toBe('');
    expect(col(hex, 'value_size')).toBe('3');
    expect(col(hex, 'value_format')).toBe('binary');
    expect(col(hex, 'value_truncated')).toBe('');
    expect(col(hex, 'value_undecoded')).toBe('schema 42 unknown');
    // A whole message is not marked: its size and its format are there, the two marks are empty.
    expect(Number(col(whole, 'value_size'))).toBeGreaterThan(0);
    expect(col(whole, 'value_format')).not.toBe('');
    expect(col(whole, 'value_truncated')).toBe('');
    expect(col(whole, 'value_undecoded')).toBe('');
    expect(col(whole, 'key_size')).toMatch(/^\d+$/);

    const json = JSON.parse((await exportAs(page, 'json')).text) as Envelope;
    expect(json.items[0].value).toMatchObject({ size: 900_000, truncated: true });
    expect(json.items[1].value).toMatchObject({ format: 'binary', undecoded: 'schema 42 unknown' });
  });

  test('a failure saves nothing and offers to try again, which then makes the file', async ({ page }) => {
    test.setTimeout(90_000);
    const w = await span(page);
    await openWindow(page, w);
    let fail = true;
    await page.route(isExport, async (route: Route) => {
      if (!fail) return route.continue();
      await route.fulfill({ status: 502, contentType: 'application/json', body: JSON.stringify({ code: 'cluster_unreachable', error: 'le cluster ne répond plus' }) });
    });

    await openExport(page);
    await page.getByTestId('export-format-csv').click();
    const none = page.waitForEvent('download', { timeout: 2_000 }).then(
      () => true,
      () => false,
    );
    await page.getByTestId('export-go').click();
    const failed = page.getByTestId('export-failed');
    await expect(failed).toBeVisible();
    await expect(failed).toContainText('502');
    await expect(failed).toContainText('le cluster ne répond plus');
    await expect(failed).toContainText('Aucun fichier');
    await expect(page.getByTestId('export-retry')).toHaveText('Réessayer');
    expect(await none).toBe(false);

    fail = false;
    const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-retry').click()]);
    const rows = parseCSV(readFileSync(await download.path(), 'utf8').split('\r\n').slice(2).join('\r\n'));
    expect(rows.slice(1).map((r) => Number(r[0]))).toEqual(w.offsets);
    await expect(page.getByTestId('export-done')).toContainText(download.suggestedFilename());
  });

  test('an export in progress is cancelled, and nothing is saved', async ({ page }) => {
    const w = await span(page);
    await openWindow(page, w);
    let release!: () => void;
    const held = new Promise<void>((r) => (release = r));
    await page.route(isExport, async (route: Route) => {
      await held;
      await route.abort().catch(() => {});
    });
    let saved = false;
    page.on('download', () => (saved = true));

    await openExport(page);
    await page.getByTestId('export-go').click();
    await expect(page.getByTestId('export-running')).toContainText('Export en cours');
    // No counter: the server answers once.
    await expect(page.getByTestId('export-progress')).toHaveCount(0);
    await page.getByTestId('export-cancel').click();
    await expect(page.getByTestId('export-running')).toHaveCount(0);
    release();
    await page.waitForTimeout(300);
    expect(saved).toBe(false);
    await expect(page.getByTestId('export-failed')).toHaveCount(0);
  });

  test('the button is off until a partition is chosen', async ({ page }) => {
    await page.goto('/c/banc/t/clickstream?tab=messages');
    // Nothing read: nothing to export.
    await expect(page.getByTestId('messages-read')).toBeEnabled();
    await expect(page.getByTestId('export-button')).toHaveCount(0);
    // Every partition read: the button is off.
    await page.getByTestId('messages-read').click();
    await expect(page.getByTestId('messages-status')).toContainText('messages lus');
    await page.getByTestId('messages-export').locator('summary').click();
    await expect(page.getByTestId('export-button')).toBeDisabled();
    await choosePartitions(page, 0);
    await page.getByTestId('messages-read').click();
    await openExport(page);
    await expect(page.getByTestId('export-pop')).toBeVisible();
  });
});

// A topic of the rules of masking (serve.sh: `masked.*`, `dpo` exempted), made here on `atelier` so that no other spec sees it.
const stamp = Date.now().toString(36);
const topic = `masked.exp${stamp}`;
const PAN = '4242424242424242';
const EMAIL = 'jane.doe@example.com';
const card = (pan: string, email: string) => JSON.stringify({ authId: 'a-1', card: { pan, expiry: '11/28' }, customer: { email, name: 'Jane Doe' }, merchant: { id: 'm-1042' } });

test.describe('a topic with rules of masking', () => {
  let seeded: Promise<void> | undefined;
  async function seed(page: Page) {
    await act(page, { kind: 'topic.create', topic, partitions: 1, replication: 3 });
    const headers = { 'x-user-id': '48214821', 'x-trace-id': '5e1d-0b9c' };
    await act(page, { kind: 'message.produce', topic, partition: 0, key: 'auth-7f3c9e21', value: card(PAN, EMAIL), headers });
    await act(page, { kind: 'message.produce', topic, partition: 0, key: 'auth-2b90d417', value: card('4111111111111881', 'm.smith@example.org'), headers });
    await act(page, { kind: 'message.produce', topic, partition: 0, key: 'plain-key', value: `not json: ${EMAIL}` });
  }

  test.beforeEach(async ({ page }) => {
    await login(page, test.info().title.startsWith('an exempted') ? 'dpo' : 'admin');
    seeded ??= seed(page);
    await seeded;
    await page.goto(`/c/atelier/t/${topic}?tab=messages&partition=0&offset=0`);
    await expect(page.getByTestId('message-row-0-2')).toBeVisible();
  });

  test('a reader who is not exempted gets the masked values, is told so, and one entry goes to the audit trail', async ({ page }) => {
    const json = await exportAs(page, 'json');
    for (const clear of [PAN, EMAIL, 'auth-7f3c9e21', '48214821']) expect(json.text, clear).not.toContain(clear);
    const e = JSON.parse(json.text) as Envelope;
    expect(e.items).toHaveLength(3);
    expect(e.stopped).toBe('end');
    // What the page shows is what the file holds.
    const asked = await read(page, `${API}/atelier/topics/${topic}/messages?partition=0&offset=0&limit=10`);
    expect(e.items.map((m) => m.value.text)).toEqual(asked.items!.map((m) => m.value.text));
    expect(e.items.map((m) => m.key.text)).toEqual(asked.items!.map((m) => m.key.text));

    const done = page.getByTestId('export-done');
    await expect(done).toContainText('masquage appliqué');
    await expect(done).toContainText('une entrée au journal d’audit');

    const csv = await exportAs(page, 'csv');
    for (const clear of [PAN, EMAIL, 'auth-7f3c9e21', '48214821']) expect(csv.text, clear).not.toContain(clear);
    expect(csv.text.split('\r\n')[2]).toBe(HEADER);

    // Two exports, two entries: one each, with the account and what was given.
    const log = (await (await page.request.get('/api/v1/audit?cluster=atelier&limit=50')).json()) as { action: string; actor: string; target?: string; details: Record<string, unknown> }[];
    const mine = log.filter((x) => x.action === 'messages.export' && x.actor === 'admin' && x.target === `atelier/${topic}/0`);
    expect(mine).toHaveLength(2);
    for (const x of mine) {
      expect(x.details).toMatchObject({ read: 3, stopped: 'end', masked: true });
    }
  });

  test('an exempted reader gets the clear values, and the box does not speak of masking', async ({ page }) => {
    const json = await exportAs(page, 'json');
    expect(json.text).toContain(PAN);
    expect(json.text).toContain('auth-7f3c9e21');
    await expect(page.getByTestId('export-done')).toContainText('une entrée au journal d’audit');
    await expect(page.getByTestId('export-done')).not.toContainText('masquage appliqué');
  });
});
