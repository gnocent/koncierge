// The detail of one setting: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { BrokerSetting } from '../src/lib/api/home';
import { chainOf, chosenOf } from '../src/pages/broker/settings/detail.ts';
import { todoOf } from '../src/pages/broker/settings/detail.ts';
import { elsewhereOf } from '../src/pages/broker/settings/all.ts';
import { othersOf, releaseOf } from '../src/pages/broker/settings/peers.ts';

const x: BrokerSetting = {
  key: 'log.retention.ms', domain: 'storage', state: 'same', value: '3600000',
  synonyms: [{ source: 'DYNAMIC_BROKER_CONFIG', value: '3600000' }, { source: 'STATIC_BROKER_CONFIG', name: 'log.retention.hours', value: '' }, { source: 'DEFAULT_CONFIG', value: '604800000' }],
};

test('the chain keeps the order of Kafka, the name of another key, and an empty value', () => {
  assert.deepEqual(chainOf(x).map((l) => [l.origin, l.name, l.value]), [
    ['broker', 'log.retention.ms', '3600000'],
    ['file', 'log.retention.hours', ''],
    ['default', 'log.retention.ms', '604800000'],
  ]);
  assert.deepEqual(chainOf({ ...x, synonyms: undefined }), []);
});

test('a secret says its origins and no value', () => {
  const secret: BrokerSetting = { ...x, state: 'masked', value: undefined, synonyms: [{ source: 'STATIC_BROKER_CONFIG', value: 'leak' }, { source: 'DEFAULT_CONFIG' }] };
  assert.deepEqual(chainOf(secret).map((l) => l.value), [null, null]);
});

test('the setting of the address, else the one that waits, else one apart, else none', () => {
  const apart = { ...x, key: 'a', state: 'apart' as const };
  const waiting = { ...x, key: 'b', state: 'waiting' as const };
  assert.equal(chosenOf([x, apart, waiting], null)?.key, 'b');
  assert.equal(chosenOf([x, apart], null)?.key, 'a');
  assert.equal(chosenOf([x], null), undefined);
  assert.equal(chosenOf([x, apart], 'log.retention.ms')?.key, 'log.retention.ms');
  assert.equal(chosenOf([x], 'gone'), undefined);
});

test('what to do: nothing for a secret, a restart for a setting not taken, the majority for one apart', () => {
  const held = [{ value: 'a', brokers: [1, 2] }, { value: 'b', brokers: [3] }];
  const x = (more: object) => ({ key: 'k', domain: 'broker', state: 'apart', held, ...more }) as never;
  assert.deepEqual(todoOf(x({ state: 'masked' }), 3, true), { kind: 'secret' });
  assert.deepEqual(todoOf(x({ state: 'waiting' }), 3, true), { kind: 'restart' });
  assert.deepEqual(todoOf(x({ hot: true }), 3, true), { kind: 'align', value: 'a', hot: true });
  // No majority, a broker on the side of the majority, or a comparison that was not made: nothing is advised.
  assert.equal(todoOf(x({ held: [{ value: 'a', brokers: [1] }, { value: 'b', brokers: [3] }] }), 3, true), null);
  assert.equal(todoOf(x({}), 1, true), null);
  assert.deepEqual(todoOf(x({ state: 'same' }), 3, true), { kind: 'none' });
  assert.equal(todoOf(x({ state: 'same' }), 3, false), null);
});

// An upgrade under way: broker 3 is at the default of its release, broker 9 has set a value.
const upgrade = { at: 9, live: true, tracked: 30, brokers: 4, compared: [1, 2, 3, 9], gaps: [{ key: 'k', majority: '1', differ: [{ broker: 9, value: '8' }], at_default: [{ broker: 3, value: '2' }] }] };

test('at the default of its release: not said to be with the majority', () => {
  const own = { key: 'k', domain: 'broker', state: 'default', value: '2' } as BrokerSetting;
  const differ = othersOf(upgrade, 3).get('k');
  assert.equal(differ, undefined);
  assert.deepEqual(releaseOf(upgrade, 3).get('k'), [9]);
  assert.deepEqual(todoOf(own, 3, true, differ), { kind: 'release' });
  assert.deepEqual(elsewhereOf(own, 3, true, [], differ), { kind: 'release' });
  // The broker with the majority still hears who differs.
  assert.deepEqual(othersOf(upgrade, 1).get('k'), [9]);
});

test('a past date is read, never acted on', () => {
  const apart = { key: 'k', domain: 'broker', state: 'apart', held: [{ value: 'a', brokers: [1, 2] }, { value: 'b', brokers: [3] }] } as BrokerSetting;
  assert.equal(todoOf(apart, 3, true, [], true), null);
  assert.equal(todoOf({ ...apart, state: 'waiting' }, 3, true, [], true), null);
});
