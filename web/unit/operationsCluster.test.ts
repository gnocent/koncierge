// What makes the screen forget what it read: another cluster, and only that. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { clusterChanges } from '../src/pages/operations/address.ts';

test('the first reading of the cluster is no change: the form asked for by the address stays open', () => {
  const changed = clusterChanges('a');
  assert.equal(changed('a'), false);
  assert.equal(changed('b'), true);
  assert.equal(changed('b'), false);
  assert.equal(changed('a'), true);
});
