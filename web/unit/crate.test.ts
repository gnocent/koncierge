import assert from 'node:assert/strict';
import test from 'node:test';
import { crateShape } from '../src/lib/writes/crate.ts';

test('a crate holds six by six squares at most, the lit ones from the bottom left', () => {
  const c = crateShape(40, 3, 100);
  assert.equal(c.cells.length, 36);
  assert.equal(c.per, 3);
  assert.equal(c.cells.filter((x) => x.on).length, 1);
  assert.ok(c.cells[0].on && c.cells[0].y > c.cells[6].y);
});
test('a small crate has one square a message, and always one lit', () => {
  const c = crateShape(40, 0.2, 7);
  assert.equal(c.cells.length, 7);
  assert.equal(c.per, 1);
  assert.equal(c.cells.filter((x) => x.on).length, 1);
});
