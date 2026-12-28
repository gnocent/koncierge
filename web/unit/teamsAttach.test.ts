// What « give a team » writes, in the address and in the section of the settings: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { giveSet, told, withRule } from '../src/pages/teams/attach.ts';

const value = [
  { name: 'Commandes', topics: ['^orders\\.'], webhook: { url: { set: true } } },
  { name: 'Données', groups: ['^etl$'] },
];

test('a rule is added to its team and everything else stays', () => {
  const next = withRule(value, 'Commandes', 'topic', '^payments\\.');
  assert.deepEqual(next[0], { name: 'Commandes', topics: ['^orders\\.', '^payments\\.'], webhook: { url: { set: true } } });
  assert.deepEqual(next[1], value[1]);
  assert.deepEqual(value[0].topics, ['^orders\\.'], 'the value read is not changed');
  assert.deepEqual(withRule(value, 'Données', 'topic', '^x$')[1], { name: 'Données', groups: ['^etl$'], topics: ['^x$'] });
});

test('a rule already there is not written twice', () => {
  assert.deepEqual(withRule(value, 'Données', 'group', '^etl$'), value);
});

test('a new team comes last', () => {
  assert.deepEqual(withRule(value, 'Paiement', 'group', '^pay$'), [...value, { name: 'Paiement', groups: ['^pay$'] }]);
  assert.deepEqual(withRule(null, 'Paiement', 'topic', '^a$'), [{ name: 'Paiement', topics: ['^a$'] }]);
});

test('the address carries the three, and takes them away together', () => {
  assert.deepEqual(giveSet({ kind: 'topic', name: 'a.b', rule: '^a\\.', team: 'X' }), { give: 'topic:a.b', team: 'X', rule: '^a\\.' });
  assert.deepEqual(giveSet({ kind: 'group', name: 'g' }), { give: 'group:g', team: null, rule: null });
  assert.deepEqual(giveSet(null), { give: null, team: null, rule: null });
});

test('what a save came to: in force is read again, a conflict asks again, the rest says why', () => {
  assert.deepEqual(told({ kind: 'saved', version: 8, hot: true, unchanged: false }), { key: 'rules.saved.inForce', vars: { n: 8 }, done: true, reload: true });
  assert.deepEqual(told({ kind: 'saved', version: 8, hot: false, unchanged: false }), { key: 'rules.saved.restart', vars: { n: 8 }, done: true });
  assert.deepEqual(told({ kind: 'saved', hot: true, unchanged: true }), { key: 'rules.saved.unchanged', done: true, reload: true });
  assert.deepEqual(told({ kind: 'not_applied', version: 8 }), { key: 'rules.saved.notApplied', vars: { n: 8 }, done: true, settings: true });
  assert.deepEqual(told({ kind: 'conflict' }), { key: 'eq.give.conflict', again: true });
  assert.deepEqual(told({ kind: 'file' }), { key: 'eq.give.file' });
  assert.deepEqual(told({ kind: 'repair' }), { key: 'rules.refused.repair' });
  assert.deepEqual(told({ kind: 'forbidden' }), { key: 'eq.d.adminOnly' });
  assert.deepEqual(told({ kind: 'refused', why: 'bad team' }), { key: 'rules.refused.other', vars: { why: 'bad team' } });
  assert.deepEqual(told({ kind: 'error', why: 'non' }), { key: 'rules.refused.other', vars: { why: 'non' } });
});
