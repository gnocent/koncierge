// The partitions an offsets gesture asks: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { namedPartitions, partitionLimit } from '../src/lib/offsetsScope.ts';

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
