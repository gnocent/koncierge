import { test } from 'node:test';
import assert from 'node:assert/strict';
import { partitionAsked, partLines } from '../src/pages/topic/past/parts.ts';
import type { Change } from '../src/pages/topic/past/facts.ts';

const timeline = (n: number) => ({ at: 0, from: 1_000_000, to: 1_200_000, step: 100, items: Array.from({ length: n }, (_, id) => ({ partition: id, produced: [id * 100, -1] })) });
const partitions = (n: number) => Array.from({ length: n }, (_, id) => ({ id, leader: (id % 3) + 1 }));

test('12 partitions: all of them, in their order, a rate a second, an unread cell unknown', () => {
  const r = partLines(timeline(12), partitions(12), [], 20);
  assert.deepEqual(r.lines.map((l) => l.id), [...Array(12).keys()]);
  assert.deepEqual(r.lines[2], { id: 2, leader: 3, cells: [2, null] });
  assert.equal(r.rest, null);
  assert.equal(r.end, 1_200_000);
});

test('500 partitions: the changed first, then the heaviest, the rest as one', () => {
  const changes = [{ kind: 'leaders', moved: [{ id: 3, from: 1, to: 2 }], shrunk: [7] }] as unknown as Change[];
  const r = partLines(timeline(500), partitions(500), changes, 10);
  assert.deepEqual(r.lines.map((l) => l.id), [7, 3, 499, 498, 497, 496, 495, 494, 493]);
  assert.equal(r.rest?.n, 491);
  assert.equal(r.rest?.cells[1], null);
});

test('a partition is reached by its number, among those of the topic', () => {
  const ids = [{ id: 0 }, { id: 1199 }];
  assert.equal(partitionAsked('1199', ids), 1199);
  assert.equal(partitionAsked(' p0 ', ids), 0);
  assert.equal(partitionAsked('1200', ids), null);
  assert.equal(partitionAsked('', ids), null);
  assert.equal(partitionAsked('1.5', ids), null);
});
