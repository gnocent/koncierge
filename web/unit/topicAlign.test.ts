// Unit tests of what the form to align the consumer groups of a topic leaves open: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { alignOff } from '../src/lib/topicAlign.ts';

test('aligning: a minute apart at least', () => {
  assert.equal(alignOff(2, 57 * 60_000, undefined), null);
  assert.equal(alignOff(3, 57 * 60_000, 1), null);
  assert.equal(alignOff(2, 20_000, undefined), 'close');
  assert.equal(alignOff(2, 20_000, 1), 'unknown');
  assert.equal(alignOff(2, undefined, undefined), 'unknown');
  assert.equal(alignOff(1, undefined, undefined), 'alone');
  assert.equal(alignOff(0, undefined, undefined), 'alone');
});
