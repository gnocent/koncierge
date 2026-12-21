// Unit tests of the scale of one row of a heatmap: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { rowClassifier } from '../src/lib/heatRow.ts';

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
