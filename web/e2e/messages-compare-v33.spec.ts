import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { openReading } from './messages-ask';
import { differences, pair, scalarText, sizeRatio } from '../src/lib/messages/compare';
import type { Message, ShapeGenre, Structure, TableCell } from '../src/lib/api/messages';

// v33, lot C4a: the comparison of two messages of a page. The pairing is pure: it reads only the page already there.
const sv = { text: '', format: 'text' as const, size: 0 };
function msg(offset: number, shape: number | undefined, cells: Record<string, TableCell> = {}, extra: Partial<Message> = {}): Message {
  return { partition: 7, offset, timestamp: 0, key: sv, value: sv, shape, cells, ...extra } as Message;
}
function structure(shapes: [string[], ShapeGenre][][], cut: number[] = []): Structure {
  const fields: Structure['fields'] = [];
  const idx = new Map<string, number>();
  const list = shapes.map((fs) =>
    fs.map(([path, genre]) => {
      const k = JSON.stringify([path, genre]);
      if (!idx.has(k)) {
        idx.set(k, fields.length);
        fields.push({ path, genre });
      }
      return idx.get(k)!;
    }),
  );
  return { fields, shapes: list, cut_shapes: cut, changes: [], odd: { messages: 2, median: 1 } };
}
const s = (text: string): TableCell => ({ kind: 'string', text });
const n = (text: string): TableCell => ({ kind: 'number', text });

test('appariement: a retyped field, one that appears, one that disappears, children told by their parent', () => {
  const st = structure([
    [[['date'], 'text'], [['amount'], 'number'], [['currency'], 'text']],
    [[['date'], 'object'], [['date', 'year'], 'number'], [['amount'], 'text'], [['fees'], 'list']],
  ]);
  const p = pair(st, msg(1, 0, { date: s('2026-11-30'), amount: n('1840.50'), currency: s('EUR') }), msg(2, 1, { 'date.year': n('2026'), amount: s('1840.50') }));
  expect(p.why).toBe('ok');
  const by = Object.fromEntries(differences(p).map((r) => [r.path.join('.'), r.verdict]));
  expect(by).toEqual({ date: 'retyped', amount: 'retyped', currency: 'disappears', fees: 'appears' });
  expect(p.rows.find((r) => r.path.join('.') === 'date.year')?.nested).toBe(true);
});

test('appariement: same JSON writing is « same », another writing of a number is told, a text is not a number', () => {
  const st = structure([[[['a'], 'text'], [['b'], 'number'], [['c'], 'number'], [['d'], 'number'], [['e'], 'boolean']]]);
  const a = msg(1, 0, { a: s('x'), b: n('1.0'), c: n('12345678901234567890'), d: n('3'), e: { kind: 'bool', text: 'true' } });
  const b = msg(2, 0, { a: s('x'), b: n('1'), c: n('12345678901234567891'), d: n('4'), e: { kind: 'bool', text: 'true' } });
  const v = Object.fromEntries(pair(st, a, b).rows.map((r) => [r.path[0], r.verdict]));
  expect(v).toEqual({ a: 'same', b: 'otherWriting', c: 'otherValue', d: 'otherValue', e: 'same' });
  expect(scalarText(s('x'))).toBe('"x"');
  expect(scalarText({ kind: 'string', text: 'x', truncated: true })).toBeUndefined();
});

test('appariement: a list, a cut cell, a missing cell and a name with a dot are « not compared », never « same »', () => {
  const st = structure([[[['l'], 'list'], [['t'], 'text'], [['m'], 'text'], [['x.y'], 'text']]]);
  const a = msg(1, 0, { t: { kind: 'string', text: 'aaa', truncated: true }, 'x.y': s('1') });
  const b = msg(2, 0, { t: { kind: 'string', text: 'aaa', truncated: true }, 'x.y': s('1') });
  const v = Object.fromEntries(pair(st, a, b).rows.map((r) => [r.path[0], r.verdict]));
  expect(v).toEqual({ l: 'notCompared', t: 'notCompared', m: 'notCompared', 'x.y': 'notCompared' });
});

test('appariement: a masked field, a masked value and a cut shape are neither equal nor different', () => {
  const st = structure([[[['iban'], 'masked'], [['s'], 'text']], [[['iban'], 'masked'], [['s'], 'text']], [[['s'], 'text']]], [2]);
  const a = msg(1, 0, { s: s('x') });
  const b = msg(2, 1, { s: s('x') });
  const p = pair(st, a, b);
  expect(p.rows.find((r) => r.path[0] === 'iban')?.verdict).toBe('masked');
  expect(differences(p).map((r) => r.verdict)).toEqual(['masked']);
  expect(pair(st, a, msg(3, 1, {}, { shape_masked: ['value'] })).why).toBe('maskedValue');
  expect(pair(st, a, msg(3, 1, {}, { shape_masked: ['key'] })).maskedSides).toEqual(['key']);
  expect(pair(st, a, msg(4, 2, { s: s('x') })).why).toBe('cutShape');
  expect(pair(st, a, msg(5, undefined)).why).toBe('noShape');
  expect(pair(undefined, a, b).why).toBe('noStructure');
});

test('appariement: a root that changes type is told, a masked root is not', () => {
  const st = structure([[[[], 'object']], [[[], 'list']], [[[], 'masked']]]);
  expect(pair(st, msg(0, 0), msg(1, 1)).root).toEqual({ a: 'object', b: 'list' });
  expect(pair(st, msg(0, 0), msg(1, 0)).root).toBeUndefined();
  expect(pair(st, msg(0, 0), msg(1, 2)).root).toBeUndefined();
});

test('appariement: the size says how many times bigger, from twice', () => {
  expect(sizeRatio(msg(1, 0, {}, { size: 1200 }), msg(2, 0, {}, { size: 9600 }))).toEqual({ times: 8, bigger: 'b' });
  expect(sizeRatio(msg(1, 0, {}, { size: 1200 }), msg(2, 0, {}, { size: 1500 }))).toBeNull();
  expect(sizeRatio(msg(1, 0), msg(2, 0, {}, { size: 1500 }))).toBeNull();
});

test('appariement: a field masked on one side only is not compared either, whatever the other side holds', () => {
  const st = structure([[[['iban'], 'masked']], [[['iban'], 'text']]]);
  const p = pair(st, msg(1, 0), msg(2, 1, { iban: s('FR76') }));
  expect(p.rows[0].verdict).toBe('masked');
  expect(p.rows[0].bText).toBeUndefined();
});

// The screen: two lines of a real reading, on a topic made here (the shapes come from the server, the cells are its answer).
const stamp = Date.now().toString(36);
const topic = `cmpv33${stamp}`;
const A = '{"settlementDate":"2026-11-30","amount":1840.50,"currency":"EUR","status":"pending","id":7}';
const B = '{"settlementDate":{"year":2026,"month":11},"amount":"1840.50","feeDetails":[1,2,3],"status":"rejected","id":7,"padding":"' + 'x'.repeat(4000) + '"}';
const OPEN = `/c/atelier/t/${topic}?tab=messages&partition=0&offset=0`;
let seeded: Promise<void> | undefined;
async function seed(page: Page) {
  await act(page, { kind: 'topic.create', topic, partitions: 1, replication: 3 });
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'k-1', value: A });
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'k-2', value: B });
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'k-3', value: '[1,2]' });
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'k-4', value: '{"a":1}' });
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'k-5', value: 'not json at all' });
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'k-6', value: A, headers: { 'x-trace': 'alpha', 'x-only-first': '1', 'x-same': 'ok' } });
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'k-7', value: A, headers: { 'x-trace': 'beta', 'x-same': 'ok', 'x-only-second': '2' } });
}
const line = (page: Page, offset: number) => page.getByTestId(`message-row-0-${offset}`);
const pick = (page: Page, offset: number) => page.getByTestId(`message-pick-0-${offset}`).check();
const compareBtn = (page: Page) => page.getByTestId('messages-compare');
// « Au dernier traité » and « au précédent gardé » are in the menu of « Comparer ».
async function compareWith(page: Page, which: 'selection-compare-last' | 'shape-previous') {
  await page.getByTestId('messages-compare-more').click();
  await page.getByTestId(which).click();
}
// A line of the comparison: a field, a header (its name), or the key, the size and the producer (their word).
const row = (page: Page, name: string) => page.locator(`[data-testid="compare-row"][data-name="${name}"]`);
const names = (page: Page) => page.getByTestId('compare-row').evaluateAll((els) => els.map((e) => e.getAttribute('data-name')));
// `koncierge-produced` is the header that the product adds to what it writes: it differs from one message to the next.
const ABOUT = ['clé', 'taille', 'producteur', 'koncierge-produced'];
// The head of a side: « p0 offset 3 » then the time, with nothing between the two in the text.
const at = (offset: number) => new RegExp(`p0 offset ${offset}\\d{2}:\\d{2}:\\d{2},\\d{3}$`);
const head = (page: Page, side: 'a' | 'b') => page.getByTestId(`compare-head-${side}`);

test('appariement: the key and the headers are set side by side, a masked header is told by its name only', () => {
  const st = structure([[[['a'], 'text']]]);
  const withKey = (offset: number, key: string, headers: Record<string, string>, extra: Partial<Message> = {}) => msg(offset, 0, {}, { key: { ...sv, text: key }, headers, ...extra });
  const p = pair(st, withKey(1, 'k-1', { t: 'x', s: 'ok', gone: '1' }), withKey(2, 'k-2', { t: 'y', s: 'ok', fresh: '2' }));
  expect(p.meta.map((r) => [r.side, r.name, r.verdict])).toEqual([['key', undefined, 'otherValue'], ['header', 'fresh', 'appears'], ['header', 'gone', 'disappears'], ['header', 's', 'same'], ['header', 't', 'otherValue']]);
  expect(pair(st, withKey(1, 'k', {}), withKey(2, 'k', {})).meta[0].verdict).toBe('same');
  expect(pair(st, withKey(1, 'k', {}, { key_null: true }), withKey(2, 'k', {})).meta[0].verdict).toBe('appears');
  // A key that the masking aimed at is not read; a header of the same name is told masked, whatever the text the page carries.
  const m = pair(st, withKey(1, '••••', { 'x-user-id': 'AAA' }, { shape_masked: ['key', 'headers.x-user-id'] }), withKey(2, '••••', { 'x-user-id': 'BBB' }, { shape_masked: ['key', 'headers.x-user-id'] }));
  expect(m.maskedSides).toEqual(['key']);
  expect(m.meta).toEqual([{ side: 'header', name: 'x-user-id', verdict: 'masked' }]);
  expect(JSON.stringify(m.meta)).not.toMatch(/AAA|BBB|••/);
});

test.describe('écran', () => {
  test.beforeEach(async ({ page }) => {
    await login(page, 'admin');
    seeded ??= seed(page);
    await seeded;
  });

  test('dessin: a line per field that differs, what each side holds, the same in one line, at 1280 and 1500 px', async ({ page }) => {
    let cells: Record<string, { kind: string; text?: string }> | undefined;
    page.on('response', async (r) => {
      if (r.url().includes(`/topics/${topic}/messages`) && r.request().method() === 'GET') {
        const body = await r.json().catch(() => null);
        cells ??= body?.items?.find((x: Message) => x.offset === 0)?.cells;
      }
    });
    await openReading(page, OPEN);
    await expect(line(page, 0)).toBeVisible();
    await pick(page, 0);
    await pick(page, 1);
    await compareBtn(page).click();
    expect(cells?.status).toEqual({ kind: 'string', text: 'pending' });
    await expect(page.getByTestId('compare')).toBeVisible();
    expect((await names(page)).filter((n) => !ABOUT.includes(n!)).sort()).toEqual(['amount', 'currency', 'feeDetails', 'padding', 'settlementDate', 'status']);
    await expect(row(page, 'status').locator('td')).toHaveText(['pending', 'rejected']);
    await expect(row(page, 'currency').locator('td')).toHaveText(['EUR', 'absent']);
    await expect(row(page, 'feeDetails').locator('td').nth(0)).toHaveText('absent');
    await expect(row(page, 'padding').locator('td').nth(0)).toHaveText('absent');
    await expect(page.getByTestId('compare-same')).toContainText('1 pareil');
    await expect(page.getByTestId('compare-same')).toContainText('id 7');
    const sizes = await row(page, 'taille').locator('td').allTextContents();
    expect(sizes[0]).not.toBe(sizes[1]);
    for (const cell of await row(page, 'taille').locator('td').all()) await expect(cell).toHaveAttribute('title', /la taille est (multipliée|divisée) par \d+/);
    // A number that became a text: the two sides of a line that differs must not read the same.
    const amount = await row(page, 'amount').locator('td').allTextContents();
    expect.soft(amount[0], 'a retyped field reads the same on both sides').not.toBe(amount[1]);
    for (const w of [1280, 1500]) {
      await page.setViewportSize({ width: w, height: 900 });
      const table = await page.getByTestId('compare').locator('table').boundingBox();
      expect(table!.width).toBeGreaterThan(w * 0.4);
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    }
  });

  test('sélection: one line asks for a second, two draw, invert swaps, nothing is read again', async ({ page }) => {
    await openReading(page, OPEN);
    await expect(line(page, 0)).toBeVisible();
    await expect(compareBtn(page)).toBeDisabled();
    await pick(page, 0);
    // One line only: the button stays off and says why.
    await expect(compareBtn(page)).toBeDisabled();
    await expect(compareBtn(page)).toHaveText('Comparer 1');
    await expect(compareBtn(page)).toHaveAttribute('title', 'Cochez deux messages');
    const calls: string[] = [];
    page.on('request', (r) => {
      // The cost of the form (`/messages/estimate`) may answer late, after the page: it reads nothing.
      // Nor is the health of Koncierge itself, asked at its own pace.
      if (r.url().includes('/api/') && !r.url().includes('/messages/estimate') && !r.url().includes('/koncierge/health')) calls.push(r.url());
    });
    await pick(page, 1);
    await compareBtn(page).click();
    await expect.soft(head(page, 'a')).toHaveText(at(0));
    await page.getByTestId('compare-invert').click();
    await expect.soft(head(page, 'a')).toHaveText(at(1));
    // Nothing of the two is left out: the lines that differ, and the rest named in one line.
    expect((await names(page)).length).toBeGreaterThan(6);
    await expect(page.getByTestId('compare-same')).toContainText('id 7');
    expect(calls).toEqual([]);
    await page.getByTestId('compare-close').click();
    await expect(page.getByTestId('compare')).toHaveCount(0);
    await compareBtn(page).click();
    await expect(page.getByTestId('compare')).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(page.getByTestId('compare')).toHaveCount(0);
  });
  test('dernier traité: around a group, the pivot and the last offset below it are ticked and named, nothing is read again', async ({ page }, testInfo) => {
    const group = `cmpg${stamp}`;
    await act(page, { kind: 'offsets.reset', group, to: '1', topics: [topic], only: [0], force: true });
    await openReading(page, `/c/atelier/t/${topic}?tab=messages&partition=0&around=1&group=${group}`);
    await expect(line(page, 1)).toBeVisible();
    await expect(line(page, 0)).toBeVisible();
    const calls: string[] = [];
    page.on('request', (r) => {
      // The cost of the form (`/messages/estimate`) may answer late, after the page: it reads nothing.
      if (r.url().includes(`/topics/${topic}/messages`) && !r.url().includes('/messages/estimate')) calls.push(r.url());
    });
    await compareWith(page, 'selection-compare-last');
    await expect(compareBtn(page)).toHaveText('Comparer 2');
    await expect(head(page, 'a')).toHaveText(new RegExp(`Dernier traité\\s*·\\s*${at(0).source}`));
    await expect(head(page, 'b')).toHaveText(new RegExp(`Bloquant\\s*·\\s*${at(1).source}`));
    await expect(page.getByTestId('compare-note-filtered')).toHaveCount(0);
    await page.getByTestId('compare-invert').click();
    await expect(head(page, 'a')).toHaveText(new RegExp(`Bloquant\\s*·\\s*${at(1).source}`));
    await expect(page.getByTestId('compare-head-b')).toContainText('Dernier traité');
    await page.keyboard.press('Escape');
    await expect(page.getByTestId('compare')).toHaveCount(0);
    expect(calls).toEqual([]);
    for (const w of [1280, 1500]) {
      await page.setViewportSize({ width: w, height: 900 });
      await compareWith(page, 'selection-compare-last');
      await expect(page.getByTestId('compare')).toBeVisible();
      await page.getByTestId('compare').screenshot({ path: testInfo.outputPath(`c4a-last-${w}.png`) });
      await page.getByTestId('compare-close').click();
    }
  });
  test('états: a root that changes type, a shape not known, a side the masking hid whole (said, never measured), at 1280 and 1500 px', async ({ page }, testInfo) => {
    await openReading(page, `/c/atelier/t/${topic}?tab=messages&partition=0&offset=0`);
    await expect(line(page, 4)).toBeVisible();
    await pick(page, 2);
    await pick(page, 3);
    await compareBtn(page).click();
    await expect.soft(page.getByTestId('compare-root')).toHaveText('Le document entier change de type : liste devient objet.');
    await page.getByTestId('compare-invert').click();
    await expect.soft(page.getByTestId('compare-root')).toHaveText('Le document entier change de type : objet devient liste.');
    // The comparison lies over the list: it is closed to change the pair.
    await page.getByTestId('compare-close').click();
    await page.getByTestId('message-pick-0-3').uncheck();
    await pick(page, 4);
    await compareBtn(page).click();
    await expect(page.getByTestId('compare-missing')).toContainText('rien à comparer champ par champ');
    expect(await names(page)).toEqual(ABOUT);
    for (const w of [1280, 1500]) {
      await page.setViewportSize({ width: w, height: 900 });
      await page.getByTestId('compare').screenshot({ path: testInfo.outputPath(`c4a-state-unknown-${w}.png`) });
    }
  });

  test('états: a key and a value hidden whole are told « masqué : non comparé », with no size and no drawing of the value', async ({ page }, testInfo) => {
    // The real answer of the server, with the sides that a rule would hide: the comparison must only say it.
    await page.route(new RegExp(`/topics/${topic}/messages\\?`), async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      for (const m of body.items ?? []) {
        m.shape_masked = ['key', 'value'];
        delete m.shape;
      }
      await route.fulfill({ response: res, json: body });
    });
    await openReading(page, OPEN);
    await expect(line(page, 1)).toBeVisible();
    await pick(page, 0);
    await pick(page, 1);
    await compareBtn(page).click();
    await expect(page.getByTestId('compare-side')).toHaveCount(2);
    await expect(page.locator('[data-testid="compare-side"][data-side="key"]')).toContainText('masqué : non comparé');
    await expect(page.locator('[data-testid="compare-side"][data-side="value"]')).toContainText('masqué : non comparé');
    // No field is drawn, and neither the key nor a size has its line.
    expect((await names(page)).filter((n) => !ABOUT.includes(n!))).toEqual([]);
    await expect(row(page, 'clé')).toHaveCount(0);
    await expect(row(page, 'taille')).toHaveCount(0);
    await expect(page.getByTestId('compare')).not.toContainText(/\d\s*(?:Kio|Mio|KiB|MiB|o|B)\b/);
    for (const w of [1280, 1500]) {
      await page.setViewportSize({ width: w, height: 900 });
      await page.getByTestId('compare').screenshot({ path: testInfo.outputPath(`c4a-state-masked-${w}.png`) });
    }
  });

  test('états: the key and the headers are compared in the panel, a header aimed by a rule is told by its name and never read', async ({ page }, testInfo) => {
    await openReading(page, OPEN);
    await expect(line(page, 6)).toBeVisible();
    await pick(page, 5);
    await pick(page, 6);
    await compareBtn(page).click();
    await expect.soft(row(page, 'clé').locator('td')).toHaveText(['k-6', 'k-7']);
    await expect.soft(row(page, 'x-trace').locator('td')).toHaveText(['alpha', 'beta']);
    await expect.soft(row(page, 'x-only-first').locator('td')).toHaveText(['1', 'absent']);
    await expect.soft(row(page, 'x-only-second').locator('td')).toHaveText(['absent', '2']);
    // A header that both hold alike is told as such.
    await expect.soft(page.getByTestId('compare-same'), 'an identical header is nowhere').toContainText('x-same');
    for (const w of [1280, 1500]) {
      await page.setViewportSize({ width: w, height: 900 });
      await page.getByTestId('compare').screenshot({ path: testInfo.outputPath(`c4a-meta-${w}.png`) });
    }
  });

  test('états: a header aimed by a rule is told « masqué : non comparé » with its name, its text is never drawn', async ({ page }) => {
    await page.route(new RegExp(`/topics/${topic}/messages\\?`), async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      for (const m of body.items ?? []) {
        m.shape_masked = ['headers.x-trace'];
        if (m.headers?.['x-trace']) m.headers['x-trace'] = '••••';
      }
      await route.fulfill({ response: res, json: body });
    });
    await openReading(page, OPEN);
    await expect(line(page, 6)).toBeVisible();
    await pick(page, 5);
    await pick(page, 6);
    await compareBtn(page).click();
    const masked = row(page, 'x-trace');
    await expect(masked.locator('td')).toHaveText(['•••', '•••']);
    // The padlock, beside the name (the second mark of the line is the header's own).
    await expect(masked.locator('th svg').first()).toBeVisible();
    await expect(page.getByTestId('compare').locator('td').filter({ hasText: '••••' })).toHaveCount(0);
    await expect(page.getByTestId('compare')).not.toContainText(/alpha|beta/);
    await expect.soft(page.getByTestId('compare-same'), 'an identical header is nowhere').toContainText('x-same');
  });

  test('états: no size is told, nor measured, when only the key is hidden (the whole size would give it away)', async ({ page }) => {
    await page.route(new RegExp(`/topics/${topic}/messages\\?`), async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      for (const m of body.items ?? []) m.shape_masked = ['key'];
      await route.fulfill({ response: res, json: body });
    });
    await openReading(page, OPEN);
    await expect(line(page, 1)).toBeVisible();
    await pick(page, 0);
    await pick(page, 1);
    await compareBtn(page).click();
    await expect(page.locator('[data-testid="compare-side"][data-side="key"]')).toContainText('masqué : non comparé');
    await expect(row(page, 'status')).toBeVisible();
    await expect(row(page, 'taille')).toHaveCount(0);
    await expect(page.getByTestId('compare-head-b')).toBeVisible();
    await expect(page.getByTestId('compare')).not.toContainText(/\d\s?(B|o|Ko|KiB|Kio)\b/);
    await expect(row(page, 'clé')).toHaveCount(0);
  });

  test('états: a lecture filtrée says that « le précédent » is the one before among the kept messages', async ({ page }) => {
    const group = `cmpf${stamp}`;
    await act(page, { kind: 'offsets.reset', group, to: '3', topics: [topic], only: [0], force: true });
    await openReading(page, `/c/atelier/t/${topic}?tab=messages&partition=0&around=3&group=${group}&value=a`);
    await expect(line(page, 3)).toBeVisible();
    await expect(line(page, 2)).toHaveCount(0);
    await compareWith(page, 'selection-compare-last');
    await expect(head(page, 'a')).toHaveText(new RegExp(`Précédent gardé\\s*·\\s*${at(1).source}`));
    await expect(page.getByTestId('compare-note-filtered')).toHaveText(/2 offsets plus tôt/);
  });

  test('forme: « Comparer au précédent gardé » names the two messages, with no note where nothing filtered', async ({ page }) => {
    await openReading(page, OPEN);
    await expect(line(page, 6)).toBeVisible();
    await compareWith(page, 'shape-previous');
    await expect(compareBtn(page)).toHaveText('Comparer 2');
    await expect(head(page, 'a')).toHaveText(at(0));
    await expect(head(page, 'b')).toHaveText(at(1));
    await expect(page.getByTestId('compare-note-filtered')).toHaveCount(0);
  });

  test('forme: the shapes withdrawn by the server (too many) still say so, without a count and without « même forme »', async ({ page }) => {
    await page.route(new RegExp(`/topics/${topic}/messages\\?`), async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      // what the server answers past 1 MiB of shapes: none kept, and the flag
      for (const m of body.items) delete m.shape;
      body.structure = { ...body.structure, shapes: [], changes: [], too_many: true };
      await route.fulfill({ response: res, json: body });
    });
    await openReading(page, OPEN);
    await expect(line(page, 6)).toBeVisible();
    await expect(page.getByTestId('messages-top-shapes')).not.toContainText(/\d+ formes?|même forme/);
    await expect(page.getByTestId('messages-top-shapes')).toContainText(/trop de formes/i);
  });

  test('forme: with a filter, « le précédent » is said not to be the neighbour', async ({ page }) => {
    await openReading(page, `${OPEN}&value=a`);
    await expect(line(page, 6)).toBeVisible();
    await compareWith(page, 'shape-previous');
    await expect(page.getByTestId('compare-note-filtered')).toContainText('parmi les messages gardés');
  });
});

test.describe('relecture web', () => {
  test.beforeEach(async ({ page }) => {
    await login(page, 'admin');
    seeded ??= seed(page);
    await seeded;
  });

  test('dernier traité, relecture 6: only the offset the group reads next is « Bloquant », not the offset asked around', async ({ page }) => {
    const group = `cmpn${stamp}`;
    await act(page, { kind: 'offsets.reset', group, to: '3', topics: [topic], only: [0], force: true });
    await openReading(page, `/c/atelier/t/${topic}?tab=messages&partition=0&around=1&group=${group}`);
    await expect(line(page, 3)).toBeVisible();
    await compareWith(page, 'selection-compare-last');
    await expect(head(page, 'b')).toHaveText(new RegExp(`Bloquant\\s*·\\s*${at(3).source}`));
    await expect(head(page, 'a')).toHaveText(new RegExp(`Dernier traité\\s*·\\s*${at(2).source}`));
  });

  test('états, relecture 8: « Forme seule » leaves neither the key nor the headers in clear', async ({ page }) => {
    await openReading(page, OPEN);
    await expect(line(page, 6)).toBeVisible();
    await pick(page, 5);
    await pick(page, 6);
    await compareBtn(page).click();
    await expect.soft(row(page, 'clé').locator('td')).toHaveText(['k-6', 'k-7']);
    await expect.soft(row(page, 'x-trace').locator('td')).toHaveText(['alpha', 'beta']);
    // « Forme seule »: what each message is made of, with no value of it.
    await page.getByTestId('compare-show-shape').click({ timeout: 3000 });
    await expect(row(page, 'clé')).not.toContainText('k-6');
    await expect(row(page, 'x-trace')).not.toContainText('alpha');
    await page.getByTestId('compare-show-values').click();
    await expect.soft(row(page, 'clé').locator('td')).toHaveText(['k-6', 'k-7']);
  });

  test('états, relecture 7: with no drawing, the two messages are named (partition, offset) and measured', async ({ page }) => {
    await openReading(page, `/c/atelier/t/${topic}?tab=messages&partition=0&offset=0`);
    await expect(line(page, 4)).toBeVisible();
    await pick(page, 2);
    await pick(page, 4);
    await compareBtn(page).click();
    await expect(page.getByTestId('compare-missing')).toBeVisible();
    await expect.soft(head(page, 'a')).toHaveText(at(2));
    await expect.soft(head(page, 'b')).toHaveText(at(4));
    await expect(page.getByTestId('compare-head-a')).not.toContainText('—');
    await expect(page.getByTestId('compare-head-b')).not.toContainText('—');
  });
});
