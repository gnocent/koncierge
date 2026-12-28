// The two speeds of the time of the alerts going on: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { scale } from '../src/pages/alerts/now/scale.ts';

const MIN = 60_000, NOW = 10_000 * MIN;
const of = (starts: number[], causes: number[] = []) => scale({ starts, causes, now: NOW, x0: 100, x1: 500 });

test('the night runs from a little before the cause to now; what is older holds in the stub', () => {
  const s = of([NOW - 5_000 * MIN, NOW - 36 * MIN], [NOW - 36 * MIN]);
  assert.deepEqual([s.from, s.split], [NOW - 40 * MIN, 158]);
  assert.deepEqual([s.x(NOW - 5_000 * MIN), s.x(s.from), s.x(NOW - 20 * MIN), s.x(NOW)], [100, 158, 329, 500]);
});

test('nothing older: no stub', () => {
  const s = of([NOW - 16 * MIN]);
  assert.deepEqual([s.from, s.split, s.x(s.from), s.x(NOW)], [NOW - 20 * MIN, undefined, 100, 500]);
});

test('only old alerts, or one just opened: the scale still has a length', () => {
  assert.equal(of([NOW - 3_000 * MIN]).from, NOW - 60 * MIN);
  assert.equal(of([NOW]).from, NOW - 5 * MIN);
});
