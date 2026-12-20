// Unit tests of the plain-language description of a dashboard block (fr and en): `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { describe, titleOf, type Tr } from '../src/lib/dashboardDescribe.ts';
import { en, fr } from '../src/lib/i18n/dashboard.ts';
import type { DashboardBlock } from '../src/lib/api/dashboard.ts';

const mk = (cat: Record<string, string>): Tr => ({
  t: (k, v = {}) => (cat[k] ?? k).replace(/\{(\w+)\}/g, (_, n) => String(v[n])),
});
const TR = mk(fr);
const TEN = mk(en);
const block = (x: Partial<DashboardBlock>): DashboardBlock => ({
  id: 'b', form: 'line', title: '', w: 6, h: 4, clusters: ['prod-paris'], object: 'group',
  selection: { mode: 'names', names: ['billing-service'] }, measure: 'group_lag', reduce: 'each', window: '24h', ...x,
});
const readers = { mode: 'readers', of: { mode: 'pattern', pattern: 'orders.*' } } as const;

test('title of a top 3 proposal by group_lag', () => {
  const b = block({ form: 'bars', selection: { mode: 'top', n: 3, by: 'group_lag' }, window: 'now' });
  assert.equal(titleOf(b, TR), 'Les 3 consumer groups au plus fort retard');
});

test('a title the block has is kept', () => {
  assert.equal(titleOf(block({ title: 'Mon titre' }), TR), 'Mon titre');
});

test('line: readers of orders.*, one series per group, 24 h', () => {
  assert.equal(describe(block({ selection: readers }), TR), 'Retard en messages · consumer groups lecteurs de orders.* · une série par groupe · 24 h');
});

test('bars: ranked', () => {
  const b = block({ form: 'bars', object: 'topic', measure: 'topic_size', selection: { mode: 'pattern', pattern: 'orders.*' }, window: 'now' });
  assert.equal(describe(b, TR), 'Taille sur disque · topics orders.* · classés · maintenant');
});

test('flow of orders.*', () => {
  const b = block({ form: 'flow', object: 'topic', selection: { mode: 'pattern', pattern: 'orders.*' }, window: 'now' });
  assert.equal(describe(b, TR), 'orders.* → leurs consumer groups · retard en couleur · maintenant');
});

test('an indicator has no description', () => {
  assert.equal(describe(block({ form: 'indicator', object: 'broker', measure: 'broker_disk', reduce: 'max', window: 'now' }), TR), '');
});

test('english', () => {
  assert.equal(describe(block({ selection: readers }), TEN), 'Lag in messages · consumer groups reading orders.* · one series per group · 24 h');
});

const prop = (id: string, x: Partial<DashboardBlock>) => block({ id, form: 'bars', window: 'now', ...x });

test('the three proposals are titled from their ids, fr and en', () => {
  const lag = prop('proposal-lag', { selection: { mode: 'top', n: 3, by: 'group_lag' } });
  const disk = prop('proposal-disk', { form: 'indicator', object: 'broker', measure: 'broker_disk', selection: { mode: 'top', n: 1, by: 'broker_disk' } });
  const grow = prop('proposal-growth', { object: 'topic', measure: 'topic_growth', selection: { mode: 'top', n: 3, by: 'topic_growth' } });
  assert.equal(titleOf(lag, TR), 'Les 3 consumer groups au plus fort retard');
  assert.equal(titleOf(disk, TR), 'Disque des brokers · maximum');
  assert.equal(titleOf(grow, TR), 'Les topics qui grossissent');
  assert.equal(titleOf(lag, TEN), 'The 3 consumer groups with the highest lag');
  assert.equal(titleOf(disk, TEN), 'Broker disk · maximum');
  assert.equal(titleOf(grow, TEN), 'The topics that are growing');
});

test('top 1 is singular', () => {
  const b = block({ object: 'broker', measure: 'broker_disk', selection: { mode: 'top', n: 1, by: 'broker_disk' } });
  assert.equal(titleOf(b, TR), 'Le broker au plus fort disque');
  assert.equal(titleOf(b, TEN), 'The broker with the highest disk');
});

test('topic growth has its own feminine-safe wording', () => {
  const b = block({ object: 'topic', measure: 'topic_growth', selection: { mode: 'top', n: 3, by: 'topic_growth' } });
  assert.equal(titleOf(b, TR), 'Les 3 topics qui grossissent le plus');
  assert.equal(titleOf(b, TEN), 'The 3 fastest-growing topics');
});

test('a cluster block is titled measure · cluster', () => {
  const b = block({ object: 'cluster', measure: 'cluster_partitions', clusters: ['demo'], selection: { mode: 'names', names: ['demo'] } });
  assert.equal(titleOf(b, TR), 'Partitions à risque · demo');
  assert.equal(titleOf(b, TEN), 'Partitions at risk · demo');
});

test('a cluster state block is titled and described as in the mockup, fr and en', () => {
  const b = block({ form: 'cluster_state', object: 'cluster', measure: '', clusters: ['prod-paris', 'prod-lyon', 'recette'], selection: { mode: 'names', names: [] }, window: 'now' });
  assert.equal(titleOf(b, TR), 'État des clusters');
  assert.equal(describe(b, TR), '3 clusters · problèmes par niveau · fraîcheur de la collecte');
  assert.equal(describe({ ...b, clusters: ['prod-paris'] }, TR), '1 cluster · problèmes par niveau · fraîcheur de la collecte');
  assert.equal(titleOf(b, TEN), 'Cluster state');
});
