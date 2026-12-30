// The lines of the Table of the tab Restarts: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { lines, toElect } from '../src/pages/broker/restarts/table.ts';

test('most leaders first, one line per group, a topic nobody reads keeps its line', () => {
  const got = lines([
    { topic: 'quiet', here: 1, leaders: 0, under_min: 0 },
    { topic: 'read', here: 6, leaders: 2, under_min: 0, groups: [{ id: 'a', unread: 3 }, { id: 'b' }] },
  ]);
  assert.deepEqual(got.map((l) => [l.topic.topic, l.first, l.group?.id]), [['read', true, 'a'], ['read', false, 'b'], ['quiet', true, undefined]]);
});

test('the leaders nobody can take over do not count as to elect', () => {
  const got = lines([
    { topic: 'stuck', here: 4, leaders: 3, leaders_stuck: 3, under_min: 0 },
    { topic: 'free', here: 2, leaders: 2, under_min: 0 },
  ]);
  assert.deepEqual(got.map((l) => l.topic.topic), ['free', 'stuck']);
  assert.equal(toElect(got[1].topic), 0);
});
