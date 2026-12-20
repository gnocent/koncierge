// Unit tests of the labels at the end of the curves: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { cut, labelWidth, spreadLabels } from '../src/lib/lineLabels.ts';

test('spreadLabels: far apart labels stay where they are', () => {
  assert.deepEqual(spreadLabels([20, 60, 100], 12, 0, 200), [20, 60, 100]);
});

test('spreadLabels: close labels are 12 px apart, order of the series kept', () => {
  const r = spreadLabels([50, 52, 51], 12, 0, 200);
  const sorted = [...r].sort((a, b) => a - b);
  for (let i = 1; i < sorted.length; i++) assert.ok(sorted[i] - sorted[i - 1] >= 12);
  assert.ok(r[0] < r[2] && r[2] < r[1]);
});

test('spreadLabels: stays inside the bounds', () => {
  const r = spreadLabels([98, 99, 100], 12, 10, 100);
  assert.ok(Math.min(...r) >= 10 && Math.max(...r) <= 100);
  assert.equal(Math.max(...r), 100);
  assert.equal(spreadLabels([], 12, 0, 10).length, 0);
});

test('cut and labelWidth', () => {
  assert.equal(cut('abc', 5), 'abc');
  assert.equal(cut('abcdefgh', 5), 'abcd…');
  assert.ok(labelWidth(10, 11) > labelWidth(5, 11));
});
