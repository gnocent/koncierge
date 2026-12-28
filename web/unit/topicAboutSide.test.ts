import assert from 'node:assert/strict';
import test from 'node:test';
import { chosenOf } from '../src/pages/topic/about/choice.ts';

const facts = { partitions: [0, 1, 2], brokers: [1, 2], racks: ['a'], away: [2], readers: [{ group: 'ok' }, { group: 'late', fault: 'late' as const, age: 10 }, { group: 'older', fault: 'late' as const, age: 90 }, { group: 'dead', fault: 'stopped' as const }] };

test('the address wins when what it names exists', () => {
  assert.deepEqual(chosenOf({ kind: 'partition', key: '1' }, facts), { kind: 'partition', key: '1' });
  assert.deepEqual(chosenOf({ kind: 'broker', key: '2' }, facts), { kind: 'broker', key: '2' });
  assert.deepEqual(chosenOf({ kind: 'group', key: 'ok' }, facts), { kind: 'group', key: 'ok' });
  assert.deepEqual(chosenOf({ kind: 'topic' }, facts), { kind: 'topic' });
});

test('else the reader at fault, the stopped one first, then the oldest; then the moved leader; then the topic', () => {
  assert.deepEqual(chosenOf(null, facts), { kind: 'group', key: 'dead' });
  assert.deepEqual(chosenOf({ kind: 'partition', key: '9' }, facts), { kind: 'group', key: 'dead' });
  assert.deepEqual(chosenOf(null, { ...facts, readers: facts.readers.slice(0, 3) }), { kind: 'group', key: 'older' });
  assert.deepEqual(chosenOf(null, { ...facts, readers: [{ group: 'ok' }] }), { kind: 'partition', key: '2' });
  assert.deepEqual(chosenOf(null, { ...facts, readers: [], away: [] }), { kind: 'topic' });
});
