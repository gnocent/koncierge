// Unit tests of the rows of time of the dashboard: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { cellKind, current, grouped, lastKnown, medianOf, rowColumns, twice, usualGap, usualShift, weigh, widestFirst } from '../src/lib/dashboardTimeRows.ts';

test('columns: name, time and value never overlap, the addition to the value goes first', () => {
  const wide = rowColumns(900, 180, 60, 70, false);
  assert.ok(wide.x0 > wide.nameW && wide.x1 < 900 - wide.valueW && wide.showMore);
  const narrow = rowColumns(360, 400, 60, 70, false);
  assert.equal(narrow.nameW, 108);
  assert.equal(narrow.showMore, false);
  assert.ok(narrow.showValue && narrow.x1 > narrow.x0);
  assert.equal(rowColumns(200, 100, 60, 0, true).showValue, false);
});

test('median and last measure ignore what was not measured', () => {
  assert.equal(medianOf([null, 3, 1, undefined, 2]), 2);
  assert.equal(medianOf([null]), undefined);
  assert.deepEqual(lastKnown([1, 2, null]), { i: 1, v: 2 });
  assert.equal(lastKnown([null]), undefined);
});

test('a measure behind more than two empty columns is not today’s', () => {
  assert.deepEqual(current([1, 2, null, null]), { i: 1, v: 2 });
  assert.equal(current([1, 2, null, null, null]), undefined);
});

test('amber: twice the reference, never against a zero', () => {
  assert.equal(twice(20, 10), true);
  assert.equal(twice(19, 10), false);
  assert.equal(twice(5, 0), false);
});

test('gap to the usual: nothing within the range, far at twice or half', () => {
  assert.deepEqual(usualGap({ v: 10, lo: 8, hi: 12, s: 'in' }), { side: 0, share: 0, far: false });
  assert.deepEqual(usualGap({ v: null, lo: 8, hi: 12, s: 'none' }), { side: 0, share: 0, far: false });
  assert.deepEqual(usualGap({ v: 20, lo: 8, hi: 12, s: 'above' }), { side: 1, share: 1, far: true });
  assert.deepEqual(usualGap({ v: 5, lo: 8, hi: 12, s: 'below' }), { side: -1, share: 0.5, far: true });
  assert.equal(usualGap({ v: 14, lo: 8, hi: 12, s: 'above' }).far, false);
  assert.deepEqual(usualGap({ v: 1e6, lo: 0, hi: 0, s: 'above' }), { side: 1, share: 1, far: true });
});

test('a cell of the deviation: no measure is not an unknown habit', () => {
  assert.equal(cellKind({ v: null, lo: 1, hi: 2 }), 'unmeasured');
  assert.equal(cellKind({ v: 3, lo: null, hi: null }), 'nousual');
  assert.equal(cellKind({ v: 3, lo: 1, hi: 2 }), 'known');
});

test('ranges of partitions: said as ranges, the shorter last one does not make the minimum', () => {
  const r = [{ first: 0, last: 9 }, { first: 10, last: 19 }, { first: 20, last: 22 }];
  assert.deepEqual(grouped(r, [300, 310, 90]), { k: 10, min: 300, max: 310 });
  assert.deepEqual(grouped(r, [300, 310, 90], [2]), { k: 10, min: 90, max: 90 });
  assert.equal(grouped([{ first: 0, last: 0 }, { first: 1, last: 1 }], [1, 2]), undefined);
});

test('the rows of the deviation that are cut leave the narrowest gaps out', () => {
  const g = (share: number) => ({ side: share ? (1 as const) : (0 as const), share, far: false });
  assert.deepEqual(widestFirst([[g(0)], [g(0.2), g(0.1)], [g(0), g(3)], [g(0)]]), [2, 1, 0, 3]);
});

test('weights: the heavy one is named only from twice the median', () => {
  assert.equal(weigh([10, 11, 12])?.heavy, undefined);
  assert.deepEqual(weigh([10, undefined, 40, 10, 22])?.heavy, { i: 2, times: 2.5, others: 0 });
  assert.equal(weigh([undefined]), undefined);
});

test('a value against its usual: within 10 %, above, below, «n times» from twice', () => {
  assert.deepEqual(usualShift(109, 100), { kind: 'same' });
  assert.deepEqual(usualShift(91, 100), { kind: 'same' });
  assert.deepEqual(usualShift(138, 100), { kind: 'above', n: 38 });
  assert.deepEqual(usualShift(62, 100), { kind: 'below', n: 38 });
  assert.deepEqual(usualShift(240, 100), { kind: 'times', n: 2.4 });
  assert.deepEqual(usualShift(0, 0), { kind: 'same' });
  assert.equal(usualShift(5, 0), undefined);
  assert.equal(usualShift(5, undefined), undefined);
});
