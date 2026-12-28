// What the fleet says of a point of attention: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { FleetItem, FleetLine } from '../src/lib/api/home';
import type { Words } from '../src/pages/fleet/says.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { advice, point, statePoint } = await import('../src/pages/fleet/says.ts');
const { en, fr } = await import('../src/lib/i18n/fleetBoard.ts');

const t = (key: string, vars: Record<string, string | number> = {}) => {
  const text = (fr as Record<string, string>)[key];
  assert.ok(text !== undefined, key);
  return text.replace(/\{(\w+)\}/g, (_, v) => String(vars[v]));
};
const w: Words = { t, tn: (key, n, vars) => t(`${key}.${n > 1 ? 'other' : 'one'}`, { n, ...vars }), title: (l) => `title ${l.kind}` };
const line = (kind: string, more: object = {}) => ({ kind, severity: 'warn', total: 1, ...more }) as unknown as FleetLine;
const item = (state: string, more: object = {}) => ({ id: 'c', name: 'kafka-a', state, ...more }) as unknown as FleetItem;

test('the two languages have the same keys', () => assert.deepEqual(Object.keys(en), Object.keys(fr)));

test('a point', () => {
  assert.deepEqual(point(line('group_late', { total: 2 }), w), { picto: 'people', text: '2 consumer groups en retard', short: 'en retard' });
  assert.equal(point(line('broker_lost', { subject: '3' }), w).text, 'Broker 3 arrêté');
  assert.equal(point(line('connector_failed', { subject: 'x/sink' }), w).text, 'Connecteur en échec : sink');
  assert.deepEqual(point(line('exposed_rack'), w), { picto: 'caution', text: 'title exposed_rack', short: 'title exposed_rack' });
});

test('every kind with a sentence of its own has its words', () => {
  for (const key of Object.keys(fr)) {
    const kind = /^park\.short\.([a-z_]+)$/.exec(key)?.[1];
    if (!kind || ['unreachable', 'never', 'failed', 'reading'].includes(kind)) continue;
    for (const total of [1, 2]) assert.notEqual(point(line(kind, { total, subject: 'x' }), w).picto, 'caution', kind);
  }
});

test('a group already caught by the retention is losing messages', () => {
  assert.equal(point(line('retention_risk', { items: [{ name: 'g', overrun: 24 }] }), w).text, '1 consumer group perd des messages');
  assert.equal(point(line('retention_risk', { items: [{ name: 'g' }] }), w).text, '1 consumer group bientôt en perte');
});

test('a cluster that is not read says its state', () => {
  assert.equal(statePoint(item('ok'), w), null);
  assert.equal(statePoint(item('reading'), w)?.text, 'Première lecture en cours');
  assert.equal(statePoint(item('never'), w)?.short, 'jamais joint');
  assert.equal(statePoint(item('unreachable'), w)?.text, 'Injoignable');
  assert.match(statePoint(item('unreachable', { last_contact: 0 }), w)!.text, /^Injoignable depuis \d\d/);
});

test('what to do', () => {
  assert.equal(advice(undefined, [], w).text, 'Rien. Aucun cluster ne demande d’action.');
  assert.equal(advice(item('ok'), [line('no_reader', { severity: 'info' })], w).cluster, null);
  assert.equal(advice(item('ok'), [line('broker_lost', { subject: '2' })], w).text, 'Relancer le broker 2 de kafka-a.');
  assert.equal(advice(item('ok'), [line('leaders_not_preferred')], w).text, 'Ouvrir kafka-a : des leaders déplacés.');
  assert.equal(advice(item('never'), [], w).text, 'Vérifier l’adresse de kafka-a.');
});
