// The head of the fleet, one state after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { FleetItem, FleetTopology } from '../src/lib/api/home';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { lostFirst, topline } = await import('../src/pages/fleet/top.ts');
const { fr } = await import('../src/lib/i18n/fleetBoard.ts');

const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), (fr as Record<string, string>)[key] ?? `?${key}`);
const w = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) };
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');

const item = (id: string, level: 'ok' | 'warn' | 'bad' | 'mute', more: Partial<FleetItem> = {}) =>
  ({ id, name: `kafka-${id}`, state: 'ok', level: { state: level }, counts: { severe: 1, warn: 0, info: 0, upcoming: 0 }, summary: { produce: 100, read: 50, storage: { used: 25, total: 100 } }, ...more }) as unknown as FleetItem;
const shape = (...online: boolean[]): FleetTopology => ({ racks: [{ name: 'r', hosts: [{ name: 'h', brokers: online.map((o, i) => ({ id: i, online: o })) }] }] });
const of = (items: FleetItem[], topology = (_: string): FleetTopology | undefined => shape(true)) => {
  const r = topline(items, topology, w);
  return { ...r, values: r.items.map((i) => plain(i.valeur)), labels: r.items.map((i) => plain(i.libelle)) };
};

test('all well', () => {
  const r = of([item('a', 'ok'), item('b', 'ok')]);
  assert.deepEqual([r.verdict.niveau, r.verdict.nom, r.etat?.texte], ['ok', 'Les 2 clusters vont bien', 'À jour']);
  assert.deepEqual(r.values, ['200 msg/s', '100 msg/s', '25 %', '2 brokers']);
  assert.equal(r.labels[3], 'tous en marche');
});

test('a sick cluster and one to watch', () => {
  const r = of([item('a', 'bad'), item('b', 'warn')], () => shape(true, false));
  assert.deepEqual([r.verdict.niveau, r.verdict.nom, r.verdict.texte, r.etat?.texte], ['bad', 'kafka-a', 'à traiter, le seul sur 2', '1 à traiter']);
  assert.deepEqual([r.values[0], r.values[4], r.labels[4], r.items[4].niveau], ['1 cluster', '4 brokers', 'dont 2 arrêtés', 'bad']);
});

test('the last figures of a lost cluster are not added', () => {
  const lost = item('a', 'bad', { state: 'unreachable', last_contact: 0 });
  const r = of([lost, item('b', 'ok')], () => shape(false));
  assert.match(r.verdict.texte, /^injoignable depuis /);
  assert.equal(r.values[0], '≥ 100 msg/s');
  assert.equal(r.labels[3], 'dont 1 arrêté');
  assert.equal(of([lost, item('b', 'ok')], (id) => shape(id === 'b')).labels[3], 'au dernier contact');
});

test('not measured is a dash, never 0', () => {
  const r = of([item('a', 'ok', { summary: {} })], () => undefined);
  assert.deepEqual(r.values, ['–', '–', '–', '–']);
  assert.ok(r.items.every((i) => i.indisponible));
});

test('never green while a cluster is not read', () => {
  const r = of([item('a', 'ok'), item('b', 'mute', { state: 'reading' })]);
  assert.deepEqual([r.verdict.niveau, r.verdict.nom, r.etat], ['mute', '1 cluster va bien', null]);
});

test('a cluster never joined comes first and the verdict names it', () => {
  const never = item('z', 'warn', { state: 'never' });
  const list = lostFirst([item('a', 'warn'), item('b', 'ok'), never]);
  assert.deepEqual(list.map((c) => c.id), ['z', 'a', 'b']);
  const r = of(list);
  assert.deepEqual([r.verdict.niveau, r.verdict.nom, plain(r.verdict.texte)], ['warn', 'kafka-z', 'jamais joint ; 1 autre à surveiller']);
  assert.equal(r.items.some((i) => i.id === 'watch'), false);
});

test('disks of a cluster not read make the used figure a floor', () => {
  assert.match(plain(of([item('a', 'ok'), item('b', 'ok', { summary: {} })]).labels[2]), /^des disques, ≥ 25 o sur 100 o$/);
  assert.equal(of([item('a', 'ok')]).labels[2].includes('≥'), false);
});

test('with a cluster to act on, the verdict still names the one never joined', () => {
  const never = item('z', 'warn', { state: 'never' });
  assert.equal(plain(of([item('a', 'bad'), never, item('b', 'ok')]).verdict.texte), 'à traiter, le seul sur 3 ; kafka-z jamais joint');
  assert.equal(plain(of([item('a', 'bad'), item('c', 'bad'), never]).verdict.texte), 'maintenant ; kafka-z jamais joint');
  assert.equal(plain(of([item('a', 'bad'), never, item('y', 'warn', { state: 'never' })]).verdict.texte), 'à traiter, le seul sur 3 ; 2 clusters jamais joints');
});
