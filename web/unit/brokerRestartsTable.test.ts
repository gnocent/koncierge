// The lines of the Table of the tab Restarts: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { lines } from '../src/pages/broker/restarts/table.ts';

test('most leaders first, one line per group, a topic nobody reads keeps its line', () => {
  const got = lines([
    { topic: 'quiet', here: 1, leaders: 0, under_min: 0 },
    { topic: 'read', here: 6, leaders: 2, under_min: 0, groups: [{ id: 'a', unread: 3 }, { id: 'b' }] },
  ]);
  assert.deepEqual(got.map((l) => [l.topic.topic, l.first, l.group?.id]), [['read', true, 'a'], ['read', false, 'b'], ['quiet', true, undefined]]);
});
