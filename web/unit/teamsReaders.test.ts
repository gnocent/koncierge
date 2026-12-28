// Who reads a topic and what a consumer group reads, with the rate of each read: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Teams } from '../src/lib/api/flow.ts';
import { readers } from '../src/pages/teams/readers.ts';

const data = {
  topics: [{ name: 'pay', team: 'Pay' }, { name: 'log' }],
  groups: [
    { name: 'a', team: 'Pay', reads: [{ topic: 'pay', rate: 120 }, { topic: 'log' }] },
    { name: 'b', reads: [{ topic: 'pay', rate: 0 }] },
  ],
} as unknown as Teams;

test('the readers of a topic carry the rate of their read, absent when not measured', () => {
  assert.deepEqual(readers(data, 'topic', 'pay'), [{ name: 'a', team: 'Pay', rate: 120 }, { name: 'b', team: undefined, rate: 0 }]);
  assert.deepEqual(readers(data, 'topic', 'log'), [{ name: 'a', team: 'Pay', rate: undefined }]);
});

test('what a group reads carries the rate of each read', () => {
  assert.deepEqual(readers(data, 'group', 'a'), [{ name: 'pay', team: 'Pay', rate: 120 }, { name: 'log', team: undefined, rate: undefined }]);
});
