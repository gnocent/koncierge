import assert from 'node:assert/strict';
import { test } from 'node:test';
import { said } from '../src/pages/settings/limitsFacts.ts';
import { owned, type Reach } from '../src/pages/settings/teamsFacts.ts';
import { changeWords, clusterFacts, moves, revertEffects, type SectionChange } from '../src/pages/settings/facts.ts';
import { changedValues } from '../src/pages/settings/values.ts';

test('topics not judged: a count past is a floor, none past is unknown, never calm', () => {
  assert.deepEqual(said({ id: 'a', state: 'past', objects: 3 }), { kind: 'past', n: 3 });
  assert.deepEqual(said({ id: 'a', state: 'past', objects: 3, unjudged: 2 }), { kind: 'atLeast', n: 3 });
  assert.deepEqual(said({ id: 'a', state: 'unknown', unjudged: 4 }), { kind: 'unjudged', n: 4 });
  assert.deepEqual(said({ id: 'a', state: 'unknown' }), { kind: 'unknown', n: 0 });
});

test('a cluster counted on an old reading says its hour', () => {
  const count = { id: 'a', topics: 1, groups: 0 };
  const reach: Reach = { teams: [], none: { clusters: [count], spread: [], spread_total: 0 }, unread: [], groups_incomplete: [], stale: [{ id: 'a', at: 7 }] };
  assert.deepEqual(owned(reach, null, ['a'])!.cells[0], { id: 'a', n: 1, topics: 1, groups: 0, why: 'stale', at: 7 });
});

test('the order comes from the server alone', () => {
  assert.deepEqual(changedValues([{ name: 'x' }, { name: 'y' }], [{ name: 'y' }, { name: 'x' }]), []);
  const none = { count: 0, names: [] };
  const c = { section: 'teams', status: 'changed', apply: 'hot', lines_added: 2, lines_removed: 2, added: none, removed: none, changed: none, reordered: { count: 2, names: ['y', 'x'] } } as SectionChange;
  const count = (key: string, n: number) => `${n} ${key}`;
  assert.deepEqual(changeWords(c, count), { head: '2 settingsPast.n.reordered', full: '2 settingsPast.n.reordered', names: 'y, x' });
  const say = (key: string, p?: Record<string, string | number>) => `${key}${p ? `(${Object.values(p).join('|')})` : ''}`;
  assert.deepEqual(revertEffects([c], say, (k) => k), ['settingsPast.effect.reordered(y, x|settingsPast.when.hot)']);
});

test('a connection setting that the column does not show still waits', () => {
  const base = { id: 'a', tls: { enabled: true }, sasl: { mechanism: 'PLAIN' }, metrics: { brokers: ['x'] } };
  const of = (over: object) => moves(clusterFacts(base), clusterFacts({ ...base, ...over })).map((m) => m.k);
  assert.deepEqual(of({ sasl: { mechanism: 'SCRAM-SHA-512' } }), ['link']);
  assert.deepEqual(of({ tls: { enabled: true, ca_file: '/ca' } }), ['link']);
  assert.deepEqual(of({ metrics: { brokers: ['y'] } }), ['link']);
  assert.deepEqual(of({}), []);
});
