// What « All » shows and what leaves in the file: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { BrokerSetting } from '../src/lib/api/home';
import { domainOf, domainsOf, elsewhereOf, exportRows, originOf, rowsOf } from '../src/pages/broker/settings/all.ts';
import { othersHold } from '../src/pages/broker/settings/peers.ts';

const s = (key: string, more: Partial<BrokerSetting> = {}): BrokerSetting => ({ key, domain: 'security', state: 'same', source: 'STATIC_BROKER_CONFIG', ...more });
const secret = s('ssl.key.password', { state: 'masked', value: 'witness-secret', default: 'witness-default' });
const path = s('ssl.keystore.location', { state: 'own', path: true, value: '/witness/keystore.jks' });

test('neither a secret nor the path of a key store leaves in the file', () => {
  const out = exportRows([secret, path, s('super.users', { value: 'User:a' })]);
  assert.doesNotMatch(JSON.stringify(out), /witness/);
  assert.deepEqual(out.map((r) => [r.key, r.value, r.state]), [
    ['ssl.key.password', null, 'masked'],
    ['ssl.keystore.location', null, 'masked'],
    ['super.users', 'User:a', 'same'],
  ]);
});

test('a word never finds a secret by its value', () => {
  assert.deepEqual(rowsOf([secret, s('super.users', { value: 'x' })], { word: 'witness', unticked: [] }, 'security'), []);
});

test('the domain shown, the origins ticked, a word across the domains', () => {
  const all = [s('a', { domain: 'network', source: 'DEFAULT_CONFIG', state: 'default' }), s('num.io', { domain: 'network', state: 'apart' }), s('num.log', { domain: 'storage' })];
  assert.equal(domainOf(all, null), 'network');
  assert.equal(domainOf(all, 'storage'), 'storage');
  assert.deepEqual(rowsOf(all, { word: '', unticked: ['default'] }, 'network').map((x) => x.key), ['num.io']);
  assert.deepEqual(rowsOf(all, { word: 'num', unticked: [] }, 'network').map((x) => x.key), ['num.io', 'num.log']);
  assert.deepEqual(domainsOf(all, { word: 'log', unticked: [] }).map((d) => [d.domain, d.hits, d.total]), [['network', 0, 2], ['storage', 1, 1]]);
});

test('nothing is said the same without a comparison', () => {
  assert.equal(elsewhereOf(s('k'), 1, false).kind, 'unknown');
  assert.equal(elsewhereOf(s('k'), 1, true, ['k']).kind, 'unknown');
  assert.equal(elsewhereOf(s('k'), 1, true).kind, 'same');
  assert.deepEqual(elsewhereOf(s('k', { state: 'apart', held: [{ value: '2', brokers: [2] }, { value: '1', brokers: [1] }] }), 1, false), { kind: 'values', values: ['2'] });
  assert.equal(originOf(undefined), 'unsaid');
});

test('elsewhere is « the same » only when nobody else differs and no release default hides a value', () => {
  assert.deepEqual(elsewhereOf(s('k'), 3, true, [], [5]), { kind: 'majority', brokers: [5] });
  assert.equal(elsewhereOf(s('k', { state: 'default' }), 3, true).kind, 'release');
});

test('a tie is not « the others: none »', () => {
  const g = { at: 1, live: true, tracked: 1, brokers: 2, compared: [1, 2], gaps: [{ key: 'num.io.threads', tie: true, differ: [{ broker: 1, value: '8' }, { broker: 2, value: '16' }] }] };
  assert.deepEqual(othersHold(g, 1, ['num.io.threads']), { tie: true, values: ['16'] });
});
