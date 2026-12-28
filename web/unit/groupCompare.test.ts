// Unit tests of the comparison of a whole consumer group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { bandColumns, onColumns, sumCells } from '../src/lib/groupCompare.ts';

const win = { from: 1000 * 900, step: 900, cols: 3 };

test('a column takes the mean of the points of its slice; without one it is unknown', () => {
  const points = [0, 300, 600].map((s, i) => ({ t: win.from + s, v: 10 * (i + 1) }));
  assert.deepEqual(onColumns(points, win), [20, null, null]);
});

test('the usual of a column is that of the hour of its middle', () => {
  const hours = [{ from: win.from, to: win.from + 1800, v: 7, lo: 0, hi: 0 }];
  assert.deepEqual(bandColumns(hours, win), [7, 7, null]);
});

test('a sum is unknown as soon as one series is, never 0', () => {
  assert.deepEqual(sumCells([[1, null, 3], [2, 2, null]], 3), [3, null, null]);
  assert.deepEqual(sumCells([], 3), [null, null, null]);
});
