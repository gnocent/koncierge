// Unit tests of the arrangement of the rows of gestures: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { arrange, bins, needed, panelHeight } from '../src/components/lanes/gestures.ts';
import type { GestureRow, Mark } from '../src/components/lanes/types.ts';

const mark = (id: string, o: Partial<Mark> = {}): Mark => ({ id, at: 1000, tone: 'person', text: id, title: id, ...o });
const row = (key: string, total: number, bad = 0, o: Partial<GestureRow> = {}): GestureRow => ({ key, icon: 'gesture', name: key, total, bad, items: [mark(`g:${key}`)], ...o });
const keys = (a: ReturnType<typeof arrange>) => a.rows.map((r) => r.row.key);

test('refusals first, then what has no answer, what was done out of hours, and the busiest; what was done outside last', () => {
  const rows = [row('few', 2), row('outside', 90, 9, { blind: true }), row('night', 1, 0, { items: [mark('n', { tone: 'off' })] }), row('unsure', 2, 0, { unsure: 1 }), row('busy', 30), row('refused', 3, 1), row('worse', 3, 2)];
  assert.deepEqual(keys(arrange({ rows, y: 100, h: 500 })), ['worse', 'refused', 'unsure', 'night', 'busy', 'few', 'outside']);
});

test('the opened row is taller, and the gesture it made possible stands just above it', () => {
  const rows = [row('a', 9), row('b', 5), row('c', 1, 0, { items: [mark('then', { from: 'g:b' })] })];
  const a = arrange({ rows, opened: { id: 'g:b' }, y: 100, h: 400 });
  assert.deepEqual(keys(a), ['c', 'b', 'a']);
  const [first, opened] = a.rows;
  assert.equal(first.y, 132);
  assert.equal(opened.opened, true);
  // 26 of head, 46 of box, 8 of air, and at most 16 more on a lane this low.
  assert.deepEqual([first.h, opened.h], [20 + 16, 80 + 16]);
  assert.equal(a.rest, undefined);
});

test('the panel makes the opened row as tall as it is', () => {
  assert.equal(panelHeight(undefined), 0);
  assert.equal(panelHeight({ kind: 'cols', head: ['broker', 'avant', 'après'], cols: [] }), 61);
  assert.equal(panelHeight({ kind: 'rows', rows: Array.from({ length: 6 }, () => ({ name: 'x', before: '1', state: 'same' as const })), rest: 'et 3 autres' }), 128);
});

test('rows that do not fit are added to the others, never the opened one nor the one that leads from it', () => {
  const rows = Array.from({ length: 30 }, (_, i) => row(`r${i}`, 100 - i));
  rows[29] = row('r29', 1, 0, { items: [mark('then', { from: 'g:r28' })] });
  const a = arrange({ rows, rest: { n: 4, total: 40, bad: 2 }, opened: { id: 'g:r28' }, y: 0, h: 300 });
  assert.deepEqual(keys(a).slice(0, 2), ['r29', 'r28']);
  const kept = a.rows.length;
  assert.equal(a.rest!.n, 4 + 30 - kept);
  assert.equal(a.rest!.rows.length, 30 - kept);
  assert.equal(a.rest!.total, 40 + a.rest!.rows.reduce((s, r) => s + r.total, 0));
  assert.equal(a.rest!.bad, 2);
  const last = a.rows[kept - 1];
  assert.equal(a.rest!.y, last.y + last.h);
  assert.ok(a.rest!.h >= 27 && a.rest!.y + a.rest!.h === 295);
});

test('a lane too low for the protected rows keeps them all the same', () => {
  const a = arrange({ rows: [row('a', 1), row('b', 2)], opened: { id: 'g:a' }, y: 0, h: 60 });
  assert.deepEqual(keys(a), ['a']);
  assert.equal(a.rest!.n, 1);
});

test('too many gestures are counted by columns, the refused apart, those out of hours and without an answer in amber', () => {
  const items = [mark('a', { at: 0 }), mark('b', { at: 3, tone: 'refused' }), mark('c', { at: 20, tone: 'off', count: 4 }), mark('d', { at: 20, tone: 'warn' })];
  assert.deepEqual(bins(items, (ms) => 100 + ms, 100), [{ x: 100, n: 2, bad: 1, off: 0 }, { x: 114, n: 5, bad: 0, off: 5 }]);
});

test('the lane asks for the height of its rows, and at that height keeps them all', () => {
  const rows = [row('cli', 1), row('ops', 1), row('system', 1)];
  // 32 of head, three rows of 20 with 10 of air each, 6 at the foot.
  assert.equal(needed({ rows }), 128);
  const a = arrange({ rows, y: 0, h: 128 });
  assert.equal(a.rest, undefined);
  assert.equal(a.rows.at(-1)!.y + a.rows.at(-1)!.h, 122);
  assert.equal(needed({ rows: rows.slice(0, 1), rest: { n: 4, total: 9, bad: 0 } }), 100);
  // An opened gesture: 26 of head, 46 of box, 8 of air, and 16 more a row.
  assert.equal(needed({ rows: rows.slice(0, 1), opened: { id: 'g:cli' } }), 134);
});

test('the row of the sign chosen is never left to the others', () => {
  const rows = Array.from({ length: 12 }, (_, i) => ({ key: `a${i}`, icon: 'person' as const, name: `a${i}`, total: 20 - i, items: [{ id: `gesture:${i}`, at: i, tone: 'person' as const, text: '', title: '' }] }));
  const kept = (chosen?: string) => arrange({ rows, chosen, y: 0, h: 150 }).rows.map((r) => r.row.key);
  assert.ok(!kept().includes('a11'));
  assert.ok(kept('gesture:11').includes('a11'));
});
