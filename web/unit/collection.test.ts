// When a cluster is silent: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { clusterSilent, silentSources } from '../src/lib/collection.ts';

test('the state of the two main sources says a cluster silent, nothing else', () => {
  for (const state of ['lost', 'late', 'failing', 'never']) for (const source of ['metadata', 'offsets']) assert.equal(clusterSilent([{ source, state }]), true);
  for (const state of ['ok', 'partial', 'denied', 'off', 'sim']) assert.equal(clusterSilent([{ source: 'offsets', state }]), false);
  assert.deepEqual(silentSources([{ source: 'agents', state: 'lost' }, { source: 'offsets', state: 'late' }]), [{ source: 'offsets', state: 'late' }]);
});
