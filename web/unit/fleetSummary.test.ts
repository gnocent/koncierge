// Unit tests of the summary band of the home (sentence, counters, line of the fleet): `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { currentSummary, fleetCounters, fleetLine, fleetSentence, stripLabel, type Tr } from '../src/lib/fleetSummary.ts';
import { fr } from '../src/lib/i18n/home.ts';
import type { Fleet, FleetItem, FleetLevelSlot } from '../src/lib/api/home.ts';

const cat = fr as Record<string, string>;
const fill = (s: string, v: Record<string, string | number> = {}) => s.replace(/\{(\w+)\}/g, (_, k) => String(v[k]));
const tr: Tr = {
  t: (k, v) => fill(cat[k], v),
  tn: (k, n, v) => fill(cat[`${k}.${n <= 1 ? 'one' : 'other'}`], { ...v, n }),
};
const slots = (...l: (FleetLevelSlot['level'] | 'x')[]): FleetLevelSlot[] => l.map((x) => (x === 'x' ? { level: '', no_history: true } : { level: x }));
const item = (name: string, o: { severe?: number; down?: boolean; slots?: FleetLevelSlot[]; priority?: number } = {}) =>
  ({
    id: name, name, priority: o.priority ?? 1, state: o.down ? 'unreachable' : 'ok',
    counts: { severe: o.severe ?? 0, warn: 0, info: 0, upcoming: 0 },
    levels: o.slots ? { span: '24h', from_ms: 0, to_ms: o.slots.length * 1800_000, slots: o.slots } : undefined,
  }) as unknown as FleetItem;
const fleet = (items: FleetItem[], t: Partial<Fleet['fleet']> = {}) =>
  ({ items, fleet: { clusters: items.length, severe: 0, warn: 0, info: 0, upcoming: 0, unreachable: 0, ...t }, actions: { items: [], total: 0 } }) as unknown as Fleet;

test('a calm fleet is under control', () => {
  assert.equal(fleetSentence(fleet([item('a'), item('b'), item('c'), item('d')]), tr), 'Tout est sous contrôle : 4 clusters, aucun point élevé.');
});

test('medium and low points only: nothing urgent', () => {
  assert.equal(fleetSentence(fleet([item('a')], { warn: 2, info: 1 }), tr), '1 cluster, rien d’urgent : 2 points à regarder.');
});

test('one high point names the cluster, several name the worst and count the others', () => {
  assert.equal(fleetSentence(fleet([item('a'), item('kafka-prod-par1', { severe: 2 }), item('c'), item('d')], { severe: 2 }), tr), '4 clusters, 1 demande une action maintenant : kafka-prod-par1 a 2 points élevés.');
  assert.equal(fleetSentence(fleet([item('a', { severe: 1 }), item('b', { severe: 3 })], { severe: 4 }), tr), '2 clusters, 2 demandent une action maintenant : b a 3 points élevés et 1 autre.');
});

test('an unreachable cluster comes first and says so', () => {
  const s = fleetSentence(fleet([item('a', { severe: 5 }), item('z', { down: true })], { unreachable: 1 }), tr);
  assert.match(s, /: z est injoignable et 1 autre\.$/);
  assert.deepEqual(fleetCounters(fleet([item('z', { down: true })], { unreachable: 1, severe: 2, warn: 3 })).map((c) => c.n), [2, 3, 0, 0, 1]);
});

test('the line of the fleet keeps the worst level of each slot, unreachable above high', () => {
  const line = fleetLine([item('a', { slots: slots('', 'low', 'high', 'medium') }), item('b', { slots: slots('', 'medium', 'unreachable', 'low') })]);
  assert.deepEqual(line.map((s) => s.level), ['', 'medium', 'unreachable', 'medium']);
});

test('no history only where no cluster has one; a cluster without levels is ignored', () => {
  const line = fleetLine([item('a', { slots: slots('x', 'x', 'low') }), item('b', { slots: slots('x', 'high', 'x') }), item('c')]);
  assert.deepEqual(line, [{ level: '', no_history: true }, { level: 'high' }, { level: 'low' }]);
  assert.deepEqual(fleetLine([item('c')]), []);
});

test('the label of the strip names the first run of high slots, even with a long name', () => {
  const long = 'kafka-prod-paris-datacenter-principal-cluster-numero-un';
  const a = item(long, { slots: slots('', 'high', 'high', '') });
  const hour = (ms: number) => `${ms / 1800_000}h`;
  assert.equal(stripLabel([item('b'), a], '24h', tr, hour), `Santé des clusters · 24 dernières heures : élevé de 1h à 3h sur ${long}`);
  assert.equal(stripLabel([item('b')], '24h', tr, hour), 'Santé des clusters · 24 dernières heures : aucun incident de service');
});

test('a summary that the server dates is not shown as the state of now', () => {
  const lost = { summary: { produce: 12, replication: 3 }, summary_at: 1000 };
  assert.deepEqual(currentSummary(lost).summary, {});
  assert.deepEqual(currentSummary(lost).last, lost.summary);
  const ok = { summary: { produce: 12 } };
  assert.equal(currentSummary(ok), ok);
});
