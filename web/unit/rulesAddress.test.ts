// The address of the rules of a cluster: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { addressParams, readAddress } from '../src/pages/alerts/rules/address.ts';

const read = (s: string) => readAddress(new URLSearchParams(s));

test('lu: a rule, a shipped one, a family; a name may hold a colon', () => {
  assert.deepEqual(read('lu=rule:a%3Ab&q=x'), { lu: { kind: 'rule', name: 'a:b' }, q: 'x' });
  assert.deepEqual(read('lu=shipped:disk_full').lu, { kind: 'shipped', name: 'disk_full' });
  assert.deepEqual(read('lu=family:disk').lu, { kind: 'family', name: 'disk' });
});

test('an unknown lu chooses nothing', () => {
  for (const q of ['', 'lu=disk', 'lu=rule:', 'lu=family:none', 'lu=family:toString', 'lu=other:x']) assert.equal(read(q).lu, null, q);
});

test('a change moves only the keys it gives', () => {
  assert.deepEqual(addressParams({ lu: { kind: 'family', name: 'disk' } }), { lu: 'family:disk' });
  assert.deepEqual(addressParams({ lu: null, q: '' }), { lu: null, q: null });
});
