// The words of the sections and the boxes of the clusters in the settings: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { clusterFacts, columns, moves, navWord, sharedPrefix, unguarded } from '../src/pages/settings/facts.ts';

test('a section says one word: what it counts, or what its default does', () => {
  assert.deepEqual(navWord({ key: 'clusters', present: true, count: 13 }, undefined), { key: 'settingsFrame.nav.clusters', n: 13 });
  assert.deepEqual(navWord({ key: 'alerts', present: true, count: 5, thresholds_set: [] }, undefined), { key: 'settingsFrame.nav.rules.default', n: 5 });
  assert.deepEqual(navWord({ key: 'alerts', present: true, count: 5, thresholds_set: ['disk_target'] }, undefined), { key: 'settingsFrame.nav.rules', n: 5 });
  assert.deepEqual(navWord({ key: 'auth.ldap', present: false }, 'local'), { key: 'settingsFrame.nav.auth.local' });
  assert.equal(navWord({ key: 'auth.ldap', present: false }, undefined), null);
});

const plain = { environment: 'production', actions: { enabled: true } };
const clusters = [{ id: 'a', ...plain }, { id: 'b', ...plain }, { id: 'c', environment: 'production' }, { id: 'd', ...plain }, { id: 'e' }].map(clusterFacts);

test('one column per environment, the one that differs first, without environment last', () => {
  assert.deepEqual(columns(clusters), [{ env: 'production', at: [2, 0, 1, 3], apart: 1 }, { env: '', at: [4] }]);
});

test('what waits between the running cluster and the written one', () => {
  const written = clusterFacts({ id: 'a', environment: 'production', actions: { enabled: true, approval: ['offsets'], guardrails: { max_partitions: 500 } } });
  assert.deepEqual(moves(clusters[0], written), [{ k: 'approval', now: 'offsets' }, { k: 'max', was: 1000, now: 500 }]);
  assert.deepEqual(moves(written, clusters[2]), [{ k: 'write', was: true, now: false }, { k: 'approval', was: 'offsets' }, { k: 'max', was: 500, now: 1000 }]);
});

test('the clusters of production written without approval, and the prefix of a crowd', () => {
  assert.deepEqual(unguarded([clusterFacts({ id: 'a', ...plain }), clusterFacts({ id: 'b', environment: 'development', actions: { enabled: true } })]), ['a']);
  assert.equal(sharedPrefix(['kafka-prod-1', 'kafka-dev-2']), 'kafka-');
  assert.equal(sharedPrefix(['alpha', 'beta']), '');
});

test('a column for each environment a cluster may declare, none is folded into the undeclared', () => {
  const envs = ['', 'development', 'integration', 'qualification', 'preproduction', 'backup', 'production'];
  const list = envs.map((env) => clusterFacts({ id: env || 'x', environment: env }));
  assert.deepEqual(columns(list).map((c) => c.env), ['production', 'backup', 'preproduction', 'qualification', 'integration', 'development', '']);
});
