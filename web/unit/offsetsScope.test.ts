// The partitions an offsets gesture asks: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { namedPartitions, partitionLimit, targetState } from '../src/lib/offsetsScope.ts';

test('partitions asked and the topic not read: a refusal, never the whole topic', () => {
  assert.deepEqual(partitionLimit([3], null, null), { refusal: 'unread' });
});

test('a partition asked that the topic no longer has: a named refusal, nothing taken in its place', () => {
  assert.deepEqual(partitionLimit([3], [0, 1, 2], []), { refusal: 'gone', missing: [3] });
  assert.deepEqual(partitionLimit([1, 3, 4], [0, 1, 2], [1]), { refusal: 'gone', missing: [3, 4] });
});

test('partitions read: the body keeps to those taken', () => {
  assert.deepEqual(partitionLimit([3], [0, 1, 2, 3], [3]), { only: [3] });
  assert.deepEqual(partitionLimit([3], [0, 1, 2, 3], null), { only: [3] });
  assert.deepEqual(partitionLimit([3], [0, 1, 2, 3], [0, 1, 2, 3]), {});
  assert.deepEqual(partitionLimit(undefined, null, null), {});
  assert.deepEqual(partitionLimit(undefined, [0, 1], [1]), { only: [1] });
});

test('the title names the partitions, unless the whole topic was taken since', () => {
  assert.deepEqual(namedPartitions([3], null, null), [3]);
  assert.deepEqual(namedPartitions([3], [0, 1], []), [3]);
  assert.deepEqual(namedPartitions([0], [0], [0]), [0]);
  assert.deepEqual(namedPartitions([1], [0, 1], [1]), [1]);
  assert.deepEqual(namedPartitions([1], [0, 1], [0, 1]), []);
  assert.deepEqual(namedPartitions(undefined, [0, 1], [1]), []);
});

test('a consumer group whose members are not read is neither active nor stopped', () => {
  assert.equal(targetState({}), 'unknown');
  assert.equal(targetState({ members: 0, active: 'unknown' }), 'unknown');
  assert.equal(targetState({ members: 0 }), 'stopped');
  assert.equal(targetState({ active: 'inactive' }), 'stopped');
  assert.equal(targetState({ members: 2 }), 'active');
  assert.equal(targetState({ active: 'active' }), 'active');
});

test('a plan that names a partition gone says it, even when the counts match', async () => {
  const { goneParts } = await import('../src/lib/offsetsScope.ts');
  assert.deepEqual(goneParts([{ name: 'orders', picked: [0, 1, 7], ids: [0, 1, 2] }]), [{ name: 'orders', missing: [7] }]);
  assert.deepEqual(goneParts([{ name: 'orders', picked: [0, 1], ids: [0, 1, 2] }, { name: 'unread', picked: [3], ids: [] }]), []);
});
