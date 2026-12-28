import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readLine, readTarget } from '../src/lib/auditRead.ts';

test('a reading of several partitions says which, not offsets', () => {
  assert.deepEqual(readLine({ read: 3, partitions: '5,8-9' }), { key: 'journal.readPartitions', list: '5,8-9' });
  assert.deepEqual(readLine({ read: 3, partitions: 'all' }), { key: 'journal.readAll' });
  assert.deepEqual(readLine({ read: 3, from: 4, next: 7 }), { key: 'journal.read' });
});

test('the target of a reading of some partitions does not say all', () => {
  assert.equal(readTarget('orders/all', { partitions: '5,8-9' }), 'orders/5,8-9');
  assert.equal(readTarget('orders/all', { partitions: 'all' }), 'orders/all');
  assert.equal(readTarget('orders/2', {}), 'orders/2');
});
