import assert from 'node:assert/strict';
import { test } from 'node:test';
import { atTime, marked, type Picture } from '../src/pages/moves/time.ts';

const picture = { from: 0, now: 10, to: 40, past: [0, 10], next: [10, 30], layers: [{ past: [0, 8], next: [8, 20] }] } as unknown as Picture;

test('atTime: read off the line as drawn, estimated after the last reading, nothing outside', () => {
  assert.deepEqual(atTime(picture, 5), { values: [4], estimated: false });
  assert.deepEqual(atTime(picture, 20), { values: [14], estimated: true });
  assert.deepEqual(atTime(picture, 35), { values: [20], estimated: true });
  assert.equal(atTime(picture, 41), null);
  assert.equal(atTime({ ...picture, next: [] }, 20), null);
});

test('marked: a minimum is never said exact, what is estimated says so', () => {
  assert.equal(marked('264 Mio', false, false), '264 Mio');
  assert.equal(marked('264 Mio', true, false), '≥ 264 Mio');
  assert.equal(marked('264 Mio', true, true), '≈ 264 Mio');
});
