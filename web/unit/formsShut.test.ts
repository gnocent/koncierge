import assert from 'node:assert/strict';
import { test } from 'node:test';
import { closedBy } from '../src/lib/writeRule.ts';

test('a reader, a closed cluster or a past date shuts a screen, in that order', () => {
  assert.equal(closedBy(true, true, undefined), null);
  assert.equal(closedBy(false, false, 1), 'reader');
  assert.equal(closedBy(true, false, 1), 'readonly');
  assert.equal(closedBy(true, true, 1), 'past');
  assert.equal(closedBy(true, true, 0), 'past');
});
