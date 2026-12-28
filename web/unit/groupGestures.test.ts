// The jump an address asks for on the page of a consumer group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Position } from '../src/lib/api/groups.ts';
import { readSkip } from '../src/lib/groupGestures.ts';

const positions = [
  { topic: 'orders', partition: 41, commit: 10 },
  { topic: 'orders', partition: 133, commit: 0 },
  { topic: 'orders', partition: 7 },
  { topic: 'clicks', partition: 1, commit: 3 },
] as unknown as Position[];

test('the partitions of one topic that have a position, once each, in order', () => {
  assert.deepEqual(readSkip('orders/41', positions), { topic: 'orders', partitions: [41] });
  assert.deepEqual(readSkip('orders/133,orders/41,orders/133,orders/7', positions), { topic: 'orders', partitions: [41, 133] });
});

test('a jump is made on one topic: the first one that has a position to jump from', () => {
  assert.deepEqual(readSkip('orders/7,clicks/1,orders/41', positions), { topic: 'clicks', partitions: [1] });
});

test('nothing to jump: no position, another group’s partition, a bare number', () => {
  for (const value of ['orders/7', 'orders/99', '41', '', 'orders/']) assert.equal(readSkip(value, positions), null);
});
