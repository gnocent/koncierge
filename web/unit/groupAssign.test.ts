// Unit tests of the cells of the assignment of a group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { assignGrid } from '../src/lib/groupAssign.ts';

const m = (parts: number[], topic = 't') => ({ assigned: { [topic]: parts } });

test('one cell per partition, the owner is the member that holds it', () => {
  const g = assignGrid([m([0, 2]), m([1, 3])], 't', 4);
  assert.equal(g.per, 1);
  assert.deepEqual(g.cells.map((c) => c.owner), [0, 1, 0, 1]);
  assert.equal(g.unassigned, 0);
});

test('a partition no member holds is free', () => {
  const g = assignGrid([m([0]), m([2])], 't', 4);
  assert.deepEqual(g.cells.map((c) => c.owner), [0, null, 1, null]);
  assert.equal(g.unassigned, 2);
});

test('another topic is not read', () => {
  const g = assignGrid([m([0, 1], 'other')], 't', 2);
  assert.deepEqual(g.cells.map((c) => c.owner), [null, null]);
});

test('past the maximum a cell covers several partitions and takes the majority', () => {
  // 10 partitions, 5 cells of 2: member 1 holds 1,2,3 ; member 0 holds the rest but 9.
  const g = assignGrid([m([0, 4, 5, 6, 7, 8]), m([1, 2, 3])], 't', 10, 5);
  assert.equal(g.per, 2);
  assert.equal(g.cells.length, 5);
  assert.deepEqual(g.cells.map((c) => c.owner), [0, 1, 0, 0, 0]);
  assert.deepEqual([g.cells[0].from, g.cells[0].to], [0, 1]);
  assert.equal(g.cells[4].free, 1);
  assert.equal(g.unassigned, 1);
});

test('a tie goes to the first member of the list', () => {
  const g = assignGrid([m([1]), m([0])], 't', 2, 1);
  assert.deepEqual(g.cells.map((c) => c.owner), [0]);
});

test('a block held by nobody has no owner; a last block may be short', () => {
  const g = assignGrid([m([0, 1, 2])], 't', 5, 3);
  assert.equal(g.per, 2);
  assert.deepEqual(g.cells.map((c) => [c.from, c.to, c.owner]), [[0, 1, 0], [2, 3, 0], [4, 4, null]]);
});

test('no member: every cell is free', () => {
  const g = assignGrid([], 't', 3);
  assert.equal(g.unassigned, 3);
});
