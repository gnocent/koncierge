// What the reader draws before « Lire »: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { byRack, choiceOf, groupFacts, partFacts, partitionNarrow, positionNarrow, readersOf, sliceOf } from '../src/pages/messages/read/before.ts';

const day = { from: 0, step: 1000, total: Array(100).fill(1), produced: 100 };

test('the slice chosen stands at the end of the day, or at its date; an offset has no place in time', () => {
  assert.deepEqual(sliceOf('last', day, 4000, undefined, 1000), [960, 1000]);
  assert.deepEqual(sliceOf('date', day, 4000, 50_000, 1000), [500, 540]);
  assert.deepEqual(sliceOf('tail', day, null, undefined, 1000), [1000, 1000]);
  assert.equal(sliceOf('offset', day, 4000, undefined, 1000), null);
  // A duration that is not known keeps the mark, without a width.
  assert.deepEqual(sliceOf('last', day, null, undefined, 1000), [1000, 1000]);
});

test('partitions by the rack of their leader, a rack not known last', () => {
  const racks = new Map([[1, 'b'], [2, 'a']]);
  const out = byRack([{ id: 0, leader: 1 }, { id: 1, leader: 2 }, { id: 2, leader: -1 }], racks);
  assert.deepEqual(out.map((r) => [r.rack, r.partitions.map((p) => p.id)]), [['a', [1]], ['b', [0]], [null, [2]]]);
});

test('a consumer group with no lag said is not up to date', () => {
  const out = readersOf([
    { partition: 0, groups: [{ group: 'x', offset: 1, lag: 0, active: true }, { group: 'y', offset: 1, lag: 5, active: true }, { group: 'z', offset: 1, active: true }] },
    { partition: 1, groups: [{ group: 'x', offset: 1, lag: 0, active: true }] },
  ]);
  assert.deepEqual(out.map((g) => [g.group, g.unread]), [['y', 5], ['x', 0], ['z', null]]);
});

test('the choice of a box is read from `lu`, anything else is not ours', () => {
  assert.deepEqual(choiceOf('partition:3'), { kind: 'partition', id: 3 });
  assert.deepEqual(choiceOf('group:a:b'), { kind: 'group', name: 'a:b' });
  assert.equal(choiceOf('broker:3'), null);
  assert.equal(choiceOf('partition:x'), null);
  assert.equal(choiceOf(null), null);
});

test('a partition says its leader, its copies out of the ISR and its extent, only what is known', () => {
  const f = partFacts(2, [{ partition: 2, start: 10, end: 40, groups: null }], [{ id: 2, leader: 5, replicas: [5, 6, 7], isr: [5, 7] }], null);
  assert.deepEqual(f, { partition: 2, leader: 5, replicas: [5, 6, 7], outOfSync: [6], start: 10, end: 40, kept: 30, produced: null });
  assert.equal(partFacts(9, [], null, null), null);
  assert.equal(partFacts(0, [], [{ id: 0, leader: -1, replicas: [], isr: [] }], null)!.leader, null);
  // The topic not read yet: nothing is said of its leader.
  assert.equal(partFacts(0, [{ partition: 0, start: 1, end: 2, groups: null }], null, null)!.leader, undefined);
});

test('a consumer group says what is ahead of it and where it is the most behind', () => {
  const g = (lag: number, behind: number | null) => ({ group: 'x', offset: 5, lag, active: true, behind });
  const log = [
    { partition: 0, groups: [g(4, 1000)] },
    { partition: 1, groups: [g(9, 90_000)] },
    { partition: 2, groups: [g(0, 0)] },
  ];
  const f = groupFacts(log, 'x', 100_000);
  assert.equal(f.unread, 13);
  assert.deepEqual(f.worst.map((w) => w.partition), [1, 0]);
  assert.deepEqual(f.at, { partition: 1, offset: 5 });
  assert.equal(groupFacts(log, 'nobody', 1).at, null);
});

test('a second click narrows the sentence, nothing is read, and a group with no position has no second click', () => {
  const q = new URLSearchParams('topic=t&lu=partition:3&offset=5&around=7');
  assert.deepEqual([...new URLSearchParams(partitionNarrow(q, 'partition:3', 3)!)], [['topic', 't'], ['lu', 'partition:3'], ['partition', '3'], ['wait', '1']]);
  const done = new URLSearchParams('topic=t&partition=3&wait=1&lu=partition:3');
  assert.equal(partitionNarrow(done, 'partition:3', 3), null);
  const from = new URLSearchParams(positionNarrow(new URLSearchParams('lu=group:g&around=9'), 'group:g', { partition: 1, offset: 20 })!);
  assert.equal(from.get('partition'), '1');
  assert.equal(from.get('offset'), '20');
  assert.equal(from.get('around'), null);
  assert.equal(positionNarrow(new URLSearchParams('lu=group:g'), 'group:g', null), null);
});
