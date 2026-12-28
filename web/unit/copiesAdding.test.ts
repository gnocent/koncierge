import assert from 'node:assert/strict';
import test from 'node:test';
import { copies, underReplicated } from '../src/lib/copies.ts';

// A replica being added is not a missing copy, in the ISR or not; an old one missing during a move is.
test('a replica being added is not a missing copy', () => {
  assert.equal(underReplicated({ replicas: [4, 1, 2], isr: [1, 2], adding: [4] }), false);
  assert.equal(underReplicated({ replicas: [4, 1, 2], isr: [4, 1], adding: [4] }), true);
  assert.deepEqual(copies({ replicas: [4, 1, 2], isr: [4, 1], adding: [4] }), { isr: 1, of: 2 });
  assert.equal(underReplicated({ replicas: [1, 2], isr: [1] }), true);
});
