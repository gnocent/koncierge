// Unit tests of the reading of a small curve under the pointer: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { measureWord, nearest } from '../src/lib/dashboardRead.ts';

const points = [{ t: 100, v: 1 }, { t: 200, v: 2 }, { t: 400, v: 4 }];

test('the nearest point follows the fraction of the span in time, not the rank', () => {
  assert.deepEqual(nearest(points, 0), { t: 100, v: 1, i: 0 });
  assert.deepEqual(nearest(points, 0.3), { t: 200, v: 2, i: 1 });
  assert.deepEqual(nearest(points, 0.7), { t: 400, v: 4, i: 2 });
  assert.deepEqual(nearest(points, 1), { t: 400, v: 4, i: 2 });
});

test('a fraction out of range is clamped, one point is always read, no point reads nothing', () => {
  assert.equal(nearest(points, -3)?.i, 0);
  assert.equal(nearest(points, 9)?.i, 2);
  assert.equal(nearest(points, Number.NaN)?.i, 2);
  assert.deepEqual(nearest([{ t: 5, v: 7 }], 0.2), { t: 5, v: 7, i: 0 });
  assert.equal(nearest([], 0.5), undefined);
  assert.equal(nearest(undefined, 0.5), undefined);
});

test('the word of a measure loses its unit in brackets and its capital, not its acronyms', () => {
  assert.equal(measureWord('Entrée (octets/s)'), 'entrée');
  assert.equal(measureWord('Réplicas hors ISR'), 'réplicas hors ISR');
  assert.equal(measureWord('Partitions menées'), 'partitions menées');
});
