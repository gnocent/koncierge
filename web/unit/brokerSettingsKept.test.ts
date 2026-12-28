// What « Set, the same everywhere » and « nothing apart » list: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { BrokerSetting, MapRack } from '../src/lib/api/home';
import { keptOf } from '../src/pages/broker/settings/kept.ts';
import { alikeRacks } from '../src/pages/broker/settings/rail.ts';

const s = (key: string, state: BrokerSetting['state'], more: Partial<BrokerSetting> = {}): BrokerSetting => ({ key, domain: 'broker', state, source: 'STATIC_BROKER_CONFIG', ...more });

test('far from the default first, then as the default, the secrets, what is each one\'s own; nothing left at its default', () => {
  const rows = keptOf([
    s('broker.rack', 'own', { value: 'a' }),
    s('ssl.key.password', 'masked'),
    s('b.plain', 'same', { value: '1', default: '1' }),
    s('a.far', 'same', { value: '2', default: '1' }),
    s('default.one', 'default'),
    s('other.password', 'masked', { source: 'DEFAULT_CONFIG' }),
    s('apart.one', 'apart'),
  ]);
  assert.deepEqual(rows.map((r) => [r.setting.key, r.kind]), [['a.far', 'far'], ['b.plain', 'plain'], ['ssl.key.password', 'veiled'], ['broker.rack', 'own']]);
});

test('a key that cannot be compared is not said the same', () => {
  assert.deepEqual(keptOf([s('k', 'same', { value: '1' })], ['k']), []);
});

test('a broker that was not compared has no tick, one the map does not place is kept', () => {
  const rack = { name: 'r1', lost: false, machines: [{ name: 'm', lost: false, brokers: [{ id: 2 }, { id: 1 }] }] } as unknown as MapRack;
  assert.deepEqual(alikeRacks([rack], [1, 3]), [
    { name: 'r1', brokers: [{ id: 1, compared: true }, { id: 2, compared: false }] },
    { name: '', brokers: [{ id: 3, compared: true }] },
  ]);
});
