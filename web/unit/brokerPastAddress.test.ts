// The types shown by the History of a broker, and how a pill turns one over: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { TYPES, toggled } from '../src/pages/broker/past/address.ts';

test('a type with no pill does not keep the others hidden: when no pill is left, all the types are shown again', () => {
  const present = ['stop', 'config'] as const;
  assert.deepEqual(toggled(TYPES, 'stop', present), TYPES.filter((t) => t !== 'stop'));
  assert.deepEqual(toggled(TYPES.filter((t) => t !== 'stop'), 'config', present), [...TYPES]);
});

test('a pill turned back on joins the types shown', () => {
  assert.deepEqual(toggled(['config'], 'stop', ['stop', 'config']), ['config', 'stop']);
});
