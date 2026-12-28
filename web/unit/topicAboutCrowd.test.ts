import assert from 'node:assert/strict';
import test from 'node:test';
import { loads } from '../src/pages/topic/about/facts.ts';

test('what a broker holds and writes, from the partitions', () => {
  const l = loads([{ id: 0, leader: 1, replicas: [1, 2], rate: 3 }, { id: 1, leader: 1, replicas: [1, 2], rate: 2 }], [1, 2, 3]);
  assert.deepEqual(l.get(1), { leads: 2, copies: 0, rate: 5 });
  assert.deepEqual(l.get(2), { leads: 0, copies: 2, rate: 0 });
  assert.deepEqual(l.get(3), { leads: 0, copies: 0, rate: 0 });
});

test('a rate that is not read is unknown, never 0', () => {
  const past = loads([{ id: 0, leader: 1, replicas: [1, 2] }], [1, 2]);
  assert.equal(past.get(1)!.rate, null);
  assert.equal(past.get(2)!.rate, null);
  const hole = loads([{ id: 0, leader: 1, replicas: [1], rate: 3 }, { id: 1, leader: 2, replicas: [2] }], [1, 2]);
  assert.equal(hole.get(1)!.rate, 3);
  assert.equal(hole.get(2)!.rate, null);
});
