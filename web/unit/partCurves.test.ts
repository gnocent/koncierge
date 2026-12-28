// The two small curves of a partition chosen in the History: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { lastGain } from '../src/pages/topic/past/partCurves.ts';

test('the last measure and the gain since the first, holes skipped', () => {
  assert.deepEqual(lastGain([null, 10, null, 14, 15.5, null]), { last: 15.5, gain: 5.5 });
});
test('a loss is a negative gain, one measure has none, nothing measured is null', () => {
  assert.deepEqual(lastGain([9, 4]), { last: 4, gain: -5 });
  assert.deepEqual(lastGain([null, 3, null]), { last: 3, gain: null });
  assert.equal(lastGain([null, null]), null);
});
