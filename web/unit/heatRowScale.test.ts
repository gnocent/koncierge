// Unit tests of the scale of one row of a heatmap: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { delaySaid, presentOf, rowClassifier } from '../src/lib/heatRow.ts';

const level = (cells: (number | null)[]) => {
  const cls = rowClassifier(cells);
  assert.ok(cls);
  return cells.map((v) => (v === null ? null : cls(v)));
};

test('a constant row is neutral, never one saturated colour', () => {
  assert.deepEqual(level([5, 5, 5, 5]), ['bn', 'bn', 'bn', 'bn']);
  assert.deepEqual(level([0, 0, 0]), ['bn', 'bn', 'bn']);
});

test('a rising row goes from blue through the neutral to red', () => {
  const l = level([0, 25, 50, 75, 100]);
  assert.match(l[0] as string, /^bd/);
  assert.equal(l[2], 'bn');
  assert.match(l[4] as string, /^bu/);
  assert.equal(l[4], 'bu23');
  assert.equal(l[0], 'bd23');
});

test('the holes are ignored by the scale', () => {
  assert.deepEqual(level([null, 10, null, 10, 20]), [null, 'bn', null, 'bn', 'bu23']);
});

test('a row with no measure has no scale, a row of one measure is neutral', () => {
  assert.equal(rowClassifier([null, null]), undefined);
  assert.equal(rowClassifier(null), undefined);
  assert.equal(rowClassifier([]), undefined);
  assert.deepEqual(level([null, 7, null]), [null, 'bn', null]);
});

test('presentOf keeps the value of the moment, drops an object that is gone and an object with no value', () => {
  const now = presentOf([{ name: 'a', value: 34 }, { name: 'b', value: 5, gone: true }, { name: 'c' }]);
  assert.deepEqual([...now], [['a', 34]]);
});

test('delaySaid writes the measured delay, and a dash when there is none', () => {
  const span = (ms: number) => `${ms} ms`;
  assert.equal(delaySaid(1200, span), '1200000 ms');
  assert.equal(delaySaid(0, span), '< 1 s');
  assert.equal(delaySaid(null, span), '—');
  assert.equal(delaySaid(undefined, span), '—');
});

test('a row that hardly moves is neutral, one that drifts by a tenth stays pale', () => {
  const cls = rowClassifier([100, 101, 99, 104, 96]);
  assert.deepEqual([100, 104, 96].map((v) => cls!(v)), ['bn', 'bn', 'bn']);
  assert.notEqual(rowClassifier([100, 150, 60])!(150), 'bn');
  // The palette stands for half of the median at least: no row turns to full colours as it passes a threshold.
  assert.deepEqual(level([90, 95, 100, 105, 110]), ['bd2', 'bn', 'bn', 'bn', 'bu2']);
  assert.equal(rowClassifier([100, 100, 150])!(150), 'bu23');
});
