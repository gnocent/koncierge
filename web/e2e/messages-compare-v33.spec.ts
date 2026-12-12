import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { openReading } from './messages-ask';
import { differences, pair, scalarText, sizeRatio } from '../src/lib/messages/compare';
import { barHeight, fieldLines, kindOf, ranks, strip } from '../src/lib/messages/shapeStrip';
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
const pick = (page: Page, offset: number) => page.getByTestId(`message-${offset}`).getByTestId('message-select').check();
const verdicts = async (page: Page) => Object.fromEntries(await page.getByTestId('compare-row').evaluateAll((els) => els.map((e) => [e.getAttribute('data-path'), e.getAttribute('data-verdict')])));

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

test('frise: one band per partition up to 6 partitions and 120 messages, then groups in the order of the dates; the most frequent shape is rank 0', () => {
  const m = (partition: number, offset: number, shape: number | undefined, extra: Partial<Message> = {}) => msg(offset, shape, {}, { partition, timestamp: offset * 1000, size: 100 * (offset + 1), ...extra });
  const few = [m(3, 2, 0), m(3, 1, 0), m(5, 1, 1), m(3, 3, 0, { invalid_json: { line: 1, column: 2 } }), m(5, 2, undefined, { value_null: true })];
  expect(ranks(few).get(0)).toBe(0);
  expect(ranks(few).get(1)).toBe(1);
  expect(kindOf(few[3])).toBe('invalid');
  expect(kindOf(few[4])).toBe('noValue');
  const lanes = strip(few);
  expect(lanes.mode).toBe('lanes');
  if (lanes.mode === 'lanes') expect(lanes.lanes.map((l) => [l.partition, l.bars.map((b) => b.offset)])).toEqual([[3, [1, 2, 3]], [5, [1, 2]]]);
  const seven = Array.from({ length: 7 }, (_, p) => m(p, 1, 0));
  expect(strip(seven).mode).toBe('grouped');
  const many = Array.from({ length: 121 }, (_, i) => m(0, i, i % 3));
  const g = strip(many);
  expect(g.mode).toBe('grouped');
  if (g.mode === 'grouped') {
    expect(g.groups.reduce((a, x) => a + x.n, 0)).toBe(121);
    expect(g.size).toBe(4);
  }
  // Seven shapes: only the six first are coloured.
  const seven2 = Array.from({ length: 14 }, (_, i) => m(0, i, i % 7));
  expect([...ranks(seven2).values()].sort()).toEqual([0, 1, 2, 3, 4, 5]);
  expect(barHeight(1000, 1000, 6, 32)).toBe(32);
  expect(barHeight(10, 1000, 6, 32)).toBeLessThan(barHeight(100, 1000, 6, 32));
  expect(barHeight(0, 1000, 6, 32)).toBe(6);
});

test('champs: the fields in default come first, with their types by frequency; a field everywhere with one type is not in default', () => {
  const fields = [{ path: ['id'], genre: 'number' }, { path: ['d'], genre: 'text' }, { path: ['d'], genre: 'object' }, { path: ['x'], genre: 'text' }];
  const items = [msg(1, 0), msg(2, 0), msg(3, 1), msg(4, 2)];
  const lines = fieldLines(items, fields, [[0, 1], [0, 2], [0, 1, 3]]);
  expect(lines.map((l) => [l.path.join('.'), l.odd, l.have])).toEqual([['d', true, 4], ['x', true, 1], ['id', false, 4]]);
  expect(lines[0].types).toEqual([{ genre: 'text', n: 3 }, { genre: 'object', n: 1 }]);
  expect(lines.find((l) => l.path[0] === 'id')?.types).toEqual([{ genre: 'number', n: 4 }]);
});

test.describe('écran', () => {
  test.beforeEach(async ({ page }) => {
    await login(page, 'admin');
    seeded ??= seed(page);
    await seeded;
  });

  test('dessin: the field in the middle, a pill of its type on each side, the JSON writing of a string, at 1280 and 1500 px', async ({ page }) => {
    let cells: Record<string, { kind: string; text?: string }> | undefined;
    page.on('response', async (r) => {
      if (r.url().includes(`/topics/${topic}/messages`) && r.request().method() === 'GET') {
        const body = await r.json().catch(() => null);
        cells ??= body?.items?.[0]?.cells;
      }
    });
    await openReading(page, OPEN);
    await expect(page.getByTestId('message-0')).toBeVisible();
    await pick(page, 0);
    await pick(page, 1);
    await page.getByTestId('selection-compare').click();
    // The cell of a string is its raw text: the writing JSON of it is built by the screen.
    expect(cells?.status).toEqual({ kind: 'string', text: 'pending' });
    await expect(page.getByTestId('compare-tree')).toBeVisible();
    expect(await verdicts(page)).toEqual({ settlementDate: 'retyped', amount: 'retyped', currency: 'disappears', feeDetails: 'appears', status: 'otherValue', padding: 'appears' });
    const status = page.locator('[data-testid="compare-row"][data-path="status"]');
    await expect(status.getByTestId('compare-pill').nth(0)).toContainText('"pending"');
    await expect(status.getByTestId('compare-pill').nth(1)).toContainText('"rejected"');
    await expect(page.locator('[data-testid="compare-row"][data-path="currency"] [data-testid="compare-absent"]')).toHaveCount(1);
    await expect(page.getByTestId('compare-folded')).toContainText('1');
    await expect(page.getByTestId('compare-ratio')).toContainText('multipliée');
    for (const w of [1280, 1500]) {
      await page.setViewportSize({ width: w, height: 900 });
      const tree = await page.getByTestId('compare-tree').boundingBox();
      expect(tree!.width).toBeGreaterThan(w * 0.5);
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    }
  });

  test('sélection: one line asks for a second, two draw, invert swaps, nothing is read again', async ({ page }) => {
    await openReading(page, OPEN);
    await expect(page.getByTestId('message-0')).toBeVisible();
    await expect(page.getByTestId('selection-compare')).toBeDisabled();
    await pick(page, 0);
    await page.getByTestId('selection-compare').click();
    await expect(page.getByTestId('compare-one')).toHaveText('Cochez un second message pour comparer.');
    const calls: string[] = [];
    page.on('request', (r) => {
      // The cost of the form (`/messages/estimate`) may answer late, after the page: it reads nothing.
      if (r.url().includes('/api/') && !r.url().includes('/messages/estimate')) calls.push(r.url());
    });
    await pick(page, 1);
    await expect(page.getByTestId('compare-tree')).toBeVisible();
    await expect(page.getByTestId('compare-title-a')).toContainText('offset 0');
    await page.getByTestId('compare-invert').click();
    await expect(page.getByTestId('compare-title-a')).toContainText('offset 1');
    await page.getByTestId('compare-view-all').click();
    expect(await page.getByTestId('compare-row').count()).toBeGreaterThan(6);
    await page.getByTestId('compare-show-shape').click();
    await expect(page.locator('[data-testid="compare-row"][data-path="status"] [data-testid="compare-pill"]').nth(0)).toContainText('texte');
    expect(calls).toEqual([]);
    await page.getByTestId('compare-close').click();
    await expect(page.getByTestId('compare')).toHaveCount(0);
    await page.getByTestId('selection-compare').click();
    await expect(page.getByTestId('compare-tree')).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(page.getByTestId('compare')).toHaveCount(0);
  });
  test('dernier traité: around a group, the pivot and the last offset below it are ticked and named, nothing is read again', async ({ page }, testInfo) => {
    const group = `cmpg${stamp}`;
    await act(page, { kind: 'offsets.reset', group, to: '1', topics: [topic], only: [0], force: true });
    await openReading(page, `/c/atelier/t/${topic}?tab=messages&partition=0&around=1&group=${group}`);
    await expect(page.getByTestId('message-1')).toBeVisible();
    await expect(page.getByTestId('message-0')).toBeVisible();
    const calls: string[] = [];
    page.on('request', (r) => {
      // The cost of the form (`/messages/estimate`) may answer late, after the page: it reads nothing.
      if (r.url().includes(`/topics/${topic}/messages`) && !r.url().includes('/messages/estimate')) calls.push(r.url());
    });
    await page.getByTestId('selection-compare-last').click();
    await expect(page.getByTestId('selection-count')).toContainText('2');
    await expect(page.getByTestId('compare-title-a')).toContainText('Dernier traité · p0 · offset 0');
    await expect(page.getByTestId('compare-title-b')).toContainText('Bloquant · p0 · offset 1');
    await expect(page.getByTestId('compare-note-filtered')).toHaveCount(0);
    await page.getByTestId('compare-invert').click();
    await expect(page.getByTestId('compare-title-a')).toContainText('Bloquant · p0 · offset 1');
    await expect(page.getByTestId('compare-title-b')).toContainText('Dernier traité');
    await page.keyboard.press('Escape');
    await expect(page.getByTestId('compare')).toHaveCount(0);
    expect(calls).toEqual([]);
    for (const w of [1280, 1500]) {
      await page.setViewportSize({ width: w, height: 900 });
      await page.getByTestId('selection-compare-last').click();
      await expect(page.getByTestId('compare-tree')).toBeVisible();
      await page.getByTestId('compare').screenshot({ path: testInfo.outputPath(`c4a-last-${w}.png`) });
      await page.getByTestId('compare-close').click();
    }
  });
  test('états: a root that changes type, a shape not known, a side the masking hid whole (said, never measured), at 1280 and 1500 px', async ({ page }, testInfo) => {
    await openReading(page, `/c/atelier/t/${topic}?tab=messages&partition=0&offset=0`);
    await expect(page.getByTestId('message-4')).toBeVisible();
    await pick(page, 2);
    await pick(page, 3);
    await page.getByTestId('selection-compare').click();
    await expect(page.getByTestId('compare-root')).toHaveText('Le document entier change de type : liste devient objet.');
    await page.getByTestId('compare-invert').click();
    await expect(page.getByTestId('compare-root')).toHaveText('Le document entier change de type : objet devient liste.');
    await page.getByTestId('message-3').getByTestId('message-select').uncheck();
    await pick(page, 4);
    await expect(page.getByTestId('compare-missing')).toContainText('rien à comparer champ par champ');
    await expect(page.getByTestId('compare-tree')).toHaveCount(0);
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
    await expect(page.getByTestId('message-1')).toBeVisible();
    await pick(page, 0);
    await pick(page, 1);
    await page.getByTestId('selection-compare').click();
    await expect(page.getByTestId('compare-side')).toHaveCount(2);
    await expect(page.locator('[data-testid="compare-side"][data-side="key"]')).toContainText('masqué : non comparé');
    await expect(page.locator('[data-testid="compare-side"][data-side="value"]')).toContainText('masqué : non comparé');
    await expect(page.getByTestId('compare-tree')).toHaveCount(0);
    await expect(page.getByTestId('compare-ratio')).toHaveCount(0);
    await expect(page.getByTestId('compare')).not.toContainText(/\d\s*(?:Kio|Mio|KiB|MiB|o|B)\b/);
    for (const w of [1280, 1500]) {
      await page.setViewportSize({ width: w, height: 900 });
      await page.getByTestId('compare').screenshot({ path: testInfo.outputPath(`c4a-state-masked-${w}.png`) });
    }
  });

  test('états: the key and the headers are compared in the panel, a header aimed by a rule is told by its name and never read', async ({ page }, testInfo) => {
    await openReading(page, OPEN);
    await expect(page.getByTestId('message-6')).toBeVisible();
    await pick(page, 5);
    await pick(page, 6);
    await page.getByTestId('selection-compare').click();
    const row = (side: string, name = '') => page.locator(`[data-testid="compare-meta-row"][data-side="${side}"][data-name="${name}"]`);
    await expect(row('key')).toHaveAttribute('data-verdict', 'otherValue');
    await expect(row('key')).toContainText('k-6 → k-7');
    await expect(row('key')).toContainText('valeurs différentes');
    await expect(row('key')).not.toContainText('même type');
    await expect(row('header', 'x-trace')).toContainText('valeurs différentes');
    await expect(row('header', 'x-trace')).toHaveAttribute('data-verdict', 'otherValue');
    await expect(row('header', 'x-same')).toHaveAttribute('data-verdict', 'same');
    await expect(row('header', 'x-only-first')).toHaveAttribute('data-verdict', 'disappears');
    await expect(row('header', 'x-only-second')).toHaveAttribute('data-verdict', 'appears');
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
    await expect(page.getByTestId('message-6')).toBeVisible();
    await pick(page, 5);
    await pick(page, 6);
    await page.getByTestId('selection-compare').click();
    const masked = page.locator('[data-testid="compare-meta-row"][data-name="x-trace"]');
    await expect(masked).toHaveAttribute('data-verdict', 'masked');
    await expect(masked).toContainText('masqué : non comparé');
    await expect(page.getByTestId('compare-meta')).not.toContainText('••••');
    await expect(page.locator('[data-testid="compare-meta-row"][data-name="x-same"]')).toHaveAttribute('data-verdict', 'same');
  });

  test('états: no size is told, nor measured, when only the key is hidden (the whole size would give it away)', async ({ page }) => {
    await page.route(new RegExp(`/topics/${topic}/messages\\?`), async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      for (const m of body.items ?? []) m.shape_masked = ['key'];
      await route.fulfill({ response: res, json: body });
    });
    await openReading(page, OPEN);
    await expect(page.getByTestId('message-1')).toBeVisible();
    await pick(page, 0);
    await pick(page, 1);
    await page.getByTestId('selection-compare').click();
    await expect(page.locator('[data-testid="compare-side"][data-side="key"]')).toContainText('masqué : non comparé');
    await expect(page.getByTestId('compare-tree')).toBeVisible();
    await expect(page.getByTestId('compare-ratio')).toHaveCount(0);
    await expect(page.getByTestId('compare-title-b')).toBeVisible();
    await expect(page.getByTestId('compare')).not.toContainText(/\d\s?(B|o|Ko|KiB|Kio)\b/);
    await expect(page.locator('[data-testid="compare-meta-row"][data-side="key"]')).toHaveCount(0);
  });

  test('états: a lecture filtrée says that « le précédent » is the one before among the kept messages', async ({ page }) => {
    const group = `cmpf${stamp}`;
    await act(page, { kind: 'offsets.reset', group, to: '3', topics: [topic], only: [0], force: true });
    await openReading(page, `/c/atelier/t/${topic}?tab=messages&partition=0&around=3&group=${group}&value=a`);
    await expect(page.getByTestId('message-3')).toBeVisible();
    await expect(page.getByTestId('message-2')).toHaveCount(0);
    await page.getByTestId('selection-compare-last').click();
    await expect(page.getByTestId('compare-title-a')).toContainText('Précédent gardé · p0 · offset 1');
    await expect(page.getByTestId('compare-note-filtered')).toHaveText(/2 offsets plus tôt/);
  });

  test('forme: the sentence is folded, the strip and the fields open, « Comparer au précédent gardé » and « trop de formes », at 1280 and 1500 px', async ({ page }, testInfo) => {
    await openReading(page, OPEN);
    await expect(page.getByTestId('message-6')).toBeVisible();
    await expect(page.getByTestId('shape-summary')).toContainText('ont une autre forme');
    await expect(page.getByTestId('shape-strip')).toHaveCount(0);
    await expect(page.getByTestId('shape-toomany')).toHaveCount(0);
    await page.getByTestId('shape-summary').click();
    await expect(page.getByTestId('shape-strip')).toHaveAttribute('data-mode', 'lanes');
    await expect(page.getByTestId('strip-bar')).toHaveCount(7);
    await expect(page.locator('[data-testid="strip-bar"][data-offset="4"]')).toHaveAttribute('data-kind', 'noShape');
    await expect(page.locator('[data-testid="strip-bar"][data-offset="0"]')).toHaveAttribute('data-rank', '0');
    await expect(page.getByTestId('shape-legend')).toContainText('échelle logarithmique');
    await expect(page.getByTestId('shape-strip')).toHaveAttribute('role', 'group');
    await page.getByTestId('shape-fields-toggle').click();
    await expect(page.getByTestId('type-legend')).toContainText('vrai ou faux');
    await expect(page.locator('[data-testid="field-row"][data-path="settlementDate"]')).toHaveAttribute('data-types', 'text,object');
    for (const w of [1280, 1500]) {
      await page.setViewportSize({ width: w, height: 900 });
      await page.getByTestId('shape').screenshot({ path: testInfo.outputPath(`c4a-shape-${w}.png`) });
    }
    await page.locator('[data-testid="strip-bar"][data-offset="2"]').click();
    await expect(page.getByTestId('message-2')).toBeInViewport();
    await page.getByTestId('shape-previous').click();
    await expect(page.getByTestId('selection-count')).toContainText('2');
    await expect(page.getByTestId('compare-title-a')).toContainText('offset 0');
    await expect(page.getByTestId('compare-title-b')).toContainText('offset 1');
    await expect(page.getByTestId('compare-note-filtered')).toHaveCount(0);
  });

  for (const view of ['table', 'raw'] as const) {
    test(`relecture 12: a bar of the strip reaches its message in the ${view} view`, async ({ page }) => {
      await openReading(page, OPEN);
      await page.getByTestId('messages-view-' + view).click();
      await page.getByTestId('shape-summary').click();
      await expect(page.getByTestId('shape-strip')).toHaveAttribute('role', 'group');
      const line = page.locator(view === 'table' ? '[data-testid="trow-6"]' : '[data-testid="raw-6"]');
      await expect(line).toHaveCount(1);
      await page.evaluate(() => window.scrollTo(0, 0));
      await expect(line).not.toBeInViewport();
      await page.locator('[data-testid="strip-bar"][data-offset="6"]').click();
      await expect(line).toBeInViewport();
    });
  }

  test('relecture 15: a message of a cut shape is not counted among the other shapes, it has its own count', async ({ page }) => {
    await openReading(page, OPEN);
    const count = async () => Number(((await page.getByTestId('shape-summary').textContent()) ?? '').match(/\d+/)?.[0]);
    const before = await count();
    await expect(page.getByTestId('shape-cut')).toHaveCount(0);
    await page.route(new RegExp(`/topics/${topic}/messages\\?`), async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      const m = body.items.find((x: Message) => x.offset === 3);
      body.structure = { ...body.structure, cut_shapes: [m.shape] };
      await route.fulfill({ response: res, json: body });
    });
    await openReading(page, OPEN);
    await expect(page.getByTestId('shape-cut')).toContainText('1');
    expect(await count()).toBe(before - 1);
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
    await expect(page.getByTestId('shape-toomany')).toContainText('Trop de formes différentes');
    await expect(page.getByTestId('shape')).not.toContainText('même forme');
    await expect(page.getByTestId('shape')).not.toContainText('Les 0');
  });

  test('forme: too many shapes is said, and a filter says that the previous one is not the neighbour', async ({ page }) => {
    await page.route(new RegExp(`/topics/${topic}/messages\\?`), async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      if (body.structure) body.structure.too_many = true;
      await route.fulfill({ response: res, json: body });
    });
    await openReading(page, `${OPEN}&value=a`);
    await expect(page.getByTestId('message-6')).toBeVisible();
    await expect(page.getByTestId('shape-toomany')).toContainText('formes différentes');
    await expect(page.getByTestId('shape-kept')).toBeVisible();
    await page.getByTestId('shape-previous').click();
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
    await expect(page.getByTestId('message-3')).toBeVisible();
    await page.getByTestId('selection-compare-last').click();
    await expect(page.getByTestId('compare-title-b')).toContainText('Bloquant · p0 · offset 3');
    await expect(page.getByTestId('compare-title-a')).toContainText('Dernier traité · p0 · offset 2');
  });

  test('états, relecture 8: « Forme seule » leaves neither the key nor the headers in clear', async ({ page }) => {
    await openReading(page, OPEN);
    await expect(page.getByTestId('message-6')).toBeVisible();
    await pick(page, 5);
    await pick(page, 6);
    await page.getByTestId('selection-compare').click();
    const row = (side: string, name = '') => page.locator(`[data-testid="compare-meta-row"][data-side="${side}"][data-name="${name}"]`);
    await expect(row('key')).toContainText('k-6 → k-7');
    await expect(row('header', 'x-trace')).toContainText('→');
    await page.getByTestId('compare-show-shape').click();
    await expect(row('key')).toContainText('valeurs différentes');
    await expect(row('key')).not.toContainText('k-6');
    await expect(row('key')).not.toContainText('→');
    await expect(row('header', 'x-trace')).not.toContainText('→');
    await expect(row('header', 'x-same')).toHaveAttribute('data-verdict', 'same');
    await page.getByTestId('compare-show-values').click();
    await expect(row('key')).toContainText('k-6 → k-7');
  });

  test('états, relecture 7: with no drawing, the two messages are named (partition, offset) and measured', async ({ page }) => {
    await openReading(page, `/c/atelier/t/${topic}?tab=messages&partition=0&offset=0`);
    await expect(page.getByTestId('message-4')).toBeVisible();
    await pick(page, 2);
    await pick(page, 4);
    await page.getByTestId('selection-compare').click();
    await expect(page.getByTestId('compare-missing')).toBeVisible();
    await expect(page.getByTestId('compare-head-a')).toContainText('p0 · offset 2');
    await expect(page.getByTestId('compare-head-b')).toContainText('p0 · offset 4');
    await expect(page.getByTestId('compare-head-a')).not.toContainText('—');
    await expect(page.getByTestId('compare-head-b')).not.toContainText('—');
  });
});
