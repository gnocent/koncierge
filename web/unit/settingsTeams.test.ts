import assert from 'node:assert/strict';
import { test } from 'node:test';
import { owned, radius, type Reach } from '../src/pages/settings/teamsFacts.ts';

const reach: Reach = {
  teams: [{ name: 'Pay', clusters: [{ id: 'a', topics: 3, groups: 1 }] }],
  none: { clusters: [{ id: 'a', topics: 2, groups: 0 }], spread: [], spread_total: 0 },
  unread: ['c'],
  groups_incomplete: ['b'],
};

test('a team sums what it owns; a cluster not read is not a zero', () => {
  const o = owned(reach, 'Pay', ['a', 'b', 'c'])!;
  assert.deepEqual([o.topics, o.groups], [3, 1]);
  assert.deepEqual(o.cells.map((c) => [c.id, c.n, c.why]), [['a', 4, undefined], ['b', 0, 'groups'], ['c', undefined, 'unread']]);
});

test('a team the server has not counted yet has no figure', () => {
  assert.equal(owned(reach, 'New', ['a']), undefined);
  assert.equal(owned(undefined, 'Pay', ['a']), undefined);
  assert.equal(owned(reach, null, ['a'])!.topics, 2);
});

test('nothing read on any cluster gives no total', () => {
  assert.equal(owned({ ...reach, unread: ['a'] }, 'Pay', ['a'])!.topics, undefined);
});

test('a disc grows with the objects', () => {
  assert.deepEqual([1, 10, 100].map(radius), [5, 8, 11]);
});
