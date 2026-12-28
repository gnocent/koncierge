import assert from 'node:assert/strict';
import { test } from 'node:test';
import { steady } from '../src/pages/group/lag/table.ts';

test('under 1 % of what is produced, a lag is stable', () => {
  assert.equal(steady(0.2, 40), true);
  assert.equal(steady(-0.5, 40), false);
  assert.equal(steady(0.2, null), false);
});
