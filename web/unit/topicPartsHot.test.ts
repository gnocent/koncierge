// Why a partition stands out, said in its detail. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { hotOf, type PartsFacts, type PartsPartition } from '../src/pages/topic/parts/facts.ts';

const p = { id: 0, weight: { size: 300, produced: 90, read: null, lag: 0 } } as unknown as PartsPartition;
const facts = (heavy: Partial<PartsFacts['heavy']>) => ({ heavy: { size: [], produced: [], read: [], lag: [], ...heavy }, median: { size: 100, produced: 10, read: null, lag: 0 } }) as unknown as PartsFacts;

test('the axis shown answers first, else the one on which it stands out', () => {
  assert.deepEqual(hotOf(facts({ size: [p], produced: [p] }), p, 'size'), { key: 'size', skew: 3 });
  assert.deepEqual(hotOf(facts({ produced: [p] }), p, 'size'), { key: 'produced', skew: 9 });
  assert.equal(hotOf(facts({}), p, 'size'), null);
});
