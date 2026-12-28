// What the fleet says when its points or some clusters are not read: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { FleetItem, FleetLine, FleetTopology } from '../src/lib/api/home';
import type { Words } from '../src/pages/fleet/says.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { advice, noPoint, sayAt, statePoint } = await import('../src/pages/fleet/says.ts');
const { topline } = await import('../src/pages/fleet/top.ts');
const { fr } = await import('../src/lib/i18n/fleetBoard.ts');

const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), (fr as Record<string, string>)[key] ?? `?${key}`);
const w: Words = { t, tn: (key, n, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }), title: (l) => l.kind };
const item = (id: string, level: string, more: object = {}) =>
  ({ id, name: `kafka-${id}`, state: 'ok', level: { state: level }, counts: { severe: 0, warn: 0, info: 0, upcoming: 1 }, summary: { produce: 100, read: 50, storage: { used: 25, total: 100 } }, ...more }) as unknown as FleetItem;
const shape: FleetTopology = { racks: [{ name: 'r', hosts: [{ name: 'h', brokers: [{ id: 1, online: true }] }] }] };
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');

test('no point is said only of a cluster served ok', () => {
  assert.equal(noPoint(item('a', 'ok'), w), null);
  for (const level of ['warn', 'bad', 'mute']) assert.equal(noPoint(item('a', level), w), 'Points pas lus');
  assert.equal(advice(item('a', 'bad'), [], w).text, 'Les points d’attention de kafka-a ne sont pas lus.');
  assert.equal(advice(item('a', 'mute', { state: 'reading' }), [], w).text, 'Attendre la première lecture de kafka-a.');
  assert.equal(advice(item('a', 'ok'), [], w).text, 'Rien. Aucun cluster ne demande d’action.');
});

test('a severe deadline is a severe point', () => {
  const line = { kind: 'cert_expiring', severity: 'severe', class: 'risk' } as unknown as FleetLine;
  const one = [item('a', 'bad')];
  assert.equal(topline(one, () => shape, w, () => [line]).verdict.texte, '1 point grave');
  assert.equal(topline(one, () => shape, w).verdict.texte, 'à traiter');
});

test('a total without the lost clusters is at least, and says how many', () => {
  const lost = item('a', 'bad', { state: 'unreachable' });
  const r = topline([lost, item('b', 'ok'), item('c', 'ok')], (id) => (id === 'a' ? undefined : shape), w);
  const [produced, , disks, brokers] = r.items;
  assert.equal(plain(produced.valeur), '≥ 200 msg/s');
  assert.equal(produced.bulle, 'Sans 1 cluster non mesuré.');
  assert.equal(disks.bulle, 'Sans 1 cluster non mesuré.');
  assert.equal(plain(brokers.valeur), '≥ 2 brokers');
});

test('the tile of the clusters to watch says it once', () => {
  const r = topline([item('a', 'bad'), item('b', 'warn'), item('c', 'warn')], () => shape, w);
  assert.deepEqual([plain(r.items[0].valeur), r.items[0].libelle], ['2 clusters', 'à surveiller']);
});

test('past a day, the hour has its day', () => {
  const now = Date.UTC(2026, 11, 24, 12);
  assert.equal(sayAt(now - 3_600_000, now), '11:00');
  assert.match(sayAt(now - 3 * 86_400_000, now), /21.*12:00/);
  assert.match(statePoint(item('a', 'bad', { state: 'unreachable', last_contact: now - 3 * 86_400_000 }), w)!.text, /21.*12:00/);
});
