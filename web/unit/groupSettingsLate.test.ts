import assert from 'node:assert/strict';
import { test } from 'node:test';
import { lateWhy } from '../src/pages/group/settings/watch.ts';

const why = (more: object) => lateWhy({ watching: [], covered: [], idle: [], off: [], created: [], ...more });

test('a late group that nothing rings for says why', () => {
  assert.equal(why({}), 'lagNoRule');
  assert.equal(why({ off: [{ kind: 'growing_lag' }] }), 'lagOff');
  assert.equal(why({ watching: [{ kind: 'growing_lag' }] }), 'lagBelow');
});
