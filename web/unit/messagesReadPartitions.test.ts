// The panel of the partitions of the reader of messages: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { paramOf, rangesOf, typedParts } from '../src/pages/messages/read/partitions.ts';

const parts = (n: number) => Array.from({ length: n }, (_, id) => ({ id, leader: 10 + (id % 3) }));
const ids = (n: number) => parts(n).map((p) => p.id);

test('1, 60, 61 and 500 partitions: all of them is « all », a choice is ranges', () => {
  for (const n of [1, 60, 61, 500]) assert.equal(paramOf(new Set(ids(n)), ids(n)), 'all');
  assert.equal(paramOf(new Set([5, 9, 8, 10]), ids(61)), '5,8-10');
  assert.equal(paramOf(new Set([499]), ids(500)), '499');
  assert.deepEqual(rangesOf('5,8-10', ids(61)), [5, 8, 9, 10]);
});

test('nothing ticked says nothing to read', () => assert.equal(paramOf(new Set(), ids(3)), null));

test('« 5, 8-15, broker 11 »: a broker is the partitions it leads, an unknown one is said', () => {
  assert.deepEqual(typedParts('5, 8-9, broker 11', parts(12)), { chosen: [1, 4, 5, 7, 8, 9, 10] });
  assert.deepEqual(typedParts('1, broker 99', parts(12)), { unknown: 'broker 99' });
  assert.deepEqual(typedParts('99', parts(12)), { unknown: '99' });
});
