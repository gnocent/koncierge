// The rail of a setting apart: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { BrokerSetting } from '../src/lib/api/home';
import { changeOf, stopsOf } from '../src/pages/broker/settings/rail.ts';

const x: BrokerSetting = { key: 'k', domain: 'replication', state: 'apart', default: '64', held: [{ value: '1024', brokers: [1, 2] }, { value: '128', brokers: [3] }] };

test('stops in the order of the numbers, the default that nobody holds among them', () => {
  assert.deepEqual(stopsOf(x, 3).map((s) => [s.value, s.isDefault, s.mine, s.brokers.length]), [
    ['64', true, false, 0],
    ['128', false, true, 1],
    ['1024', false, false, 2],
  ]);
  assert.equal(stopsOf({ ...x, default: undefined, held: [{ value: 'b', brokers: [1] }, { value: '', absent: true, brokers: [3] }] }, 3)[0].value, null);
});

test('a restart is awaited only when the server says so', () => {
  assert.equal(changeOf({ ...x, state: 'waiting', hot: false }), 'waiting');
  assert.equal(changeOf({ ...x, hot: false }), 'restart');
  assert.equal(changeOf({ ...x, hot: true }), 'hot');
  assert.equal(changeOf(x), 'unsaid');
});
