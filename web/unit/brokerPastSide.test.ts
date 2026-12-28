// The right column of the History tab of a broker: the rows of what is chosen, and the advice: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { BrokerChange } from '../src/lib/api/health.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { rowsOf, adviceOf, exportRows } = await import('../src/pages/broker/past/side.ts');
const { fr } = await import('../src/lib/i18n/brokerPast.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) } as never;

const H = 3_600_000;
const values = (c: BrokerChange, now = 4 * H) => rowsOf(c, { words, long: false, now }).map((r) => `${r[0]} ${r[1]}`);
const stop: BrokerChange = { id: 's', kind: 'stop', from: 2 * H, to: 2.5 * H, led_at: 3 * H, how: 'clean' };

test('a stop says when it left, came back and was whole again; what is not measured is said', () => {
  assert.deepEqual(values(stop), ['Arrêté à 02:00', 'Revenu à 02:30', 'Départ arrêt contrôlé', 'Leaders revenus à 03:00', 'ISR complet pas mesuré']);
  assert.equal(values({ ...stop, to: undefined })[1], 'Revenu pas revenu');
  // Read after midnight, the hours of the day before are said with their day.
  assert.deepEqual(values(stop, 26 * H).slice(0, 2), ['Arrêté le 01/01 à 02:00', 'Revenu le 01/01 à 02:30']);
});

test('a setting says its lines; an author is said hidden only when there is one', () => {
  const c: BrokerChange = { id: 'c', kind: 'config', from: H, lines: [{ key: 'num.io.threads', old: '8', new: '16' }] };
  assert.deepEqual(values(c), ['Changé à 01:00', 'num.io.threads 8 → 16']);
  assert.equal(values({ ...c, by_hidden: true }).at(-1), 'Par auteur non visible');
  assert.equal(values({ ...c, by: 'marc' }).at(-1), 'Par marc');
});

test('the history says only what it knows alone, never that there is nothing to do', () => {
  const base = { words, lost: false, unread: false, partial: false, isr: 0 as number | null, leaders: 15, replicas: 95, last: stop };
  assert.equal(adviceOf(base), 'C’est fini : ses leaders sont revenus et ses 95 réplicas suivent.');
  assert.equal(adviceOf({ ...base, isr: null }), 'Rien à conclure : les réplicas hors ISR ne sont pas mesurés.');
  assert.equal(adviceOf({ ...base, unread: true }), 'Rien à conclure : l’historique n’a pas été lu.');
  assert.equal(adviceOf({ ...base, isr: 3 }), '');
  assert.equal(adviceOf({ ...base, lost: true }), '');
  assert.equal(adviceOf({ ...base, last: undefined }), '');
  assert.equal(adviceOf({ ...base, last: undefined, partial: true }), 'Rien à conclure : l’historique est incomplet.');
});

test('an ISR left before the window is said before, and lasts more than what is seen', () => {
  const c: BrokerChange = { id: 'i', kind: 'isr', from: 2 * H, to: 3 * H, before: true };
  assert.deepEqual(values(c).slice(0, 3), ['Depuis avant 02:00', 'Jusqu’à 03:00', 'Durée plus de 1 h 00']);
  assert.equal(values(c, 26 * H)[0], 'Depuis avant le 01/01 à 02:00');
});

test('a setting never set is not said removed', () => {
  const c: BrokerChange = { id: 'c', kind: 'config', from: H, lines: [{ key: 'a', new: '16' }, { key: 'b', old: '8' }] };
  assert.deepEqual(values(c).slice(1), ['a non posé (défaut) → 16', 'b 8 → retiré']);
});

test('the export says that an author is hidden, and that a start is not known', () => {
  const [hidden, before] = exportRows([{ id: 'c', kind: 'config', from: H, by_hidden: true }, { id: 'i', kind: 'isr', from: H, before: true }]);
  assert.equal(hidden.by_hidden, true);
  assert.equal(before.before, true);
});

const { holesOf, marksOfChronicle } = await import('../src/pages/broker/past/lanes.ts');

const chronicle = (items: object[]) => ({ items }) as never;
const gap = (from: number, to: number) => ({ source: 'gap', ts_lo: from, ts: to, object: {} });

test('two gaps are counted once; an alert stays when the notes are hidden', () => {
  const holes = holesOf(chronicle([gap(2 * H, 3 * H), gap(3.5 * H, 4 * H)]), null, null, 0, 24 * H, words);
  assert.deepEqual(holes.filter((h) => h.words).map((h) => h.words), ['pas collecté 2 fois, 1 h 30']);
  const marks = marksOfChronicle(chronicle([{ source: 'episode', ts: H, object: {} }, { source: 'annotation', ts: H, object: {} }]), false, () => 'Disque plein', words);
  assert.deepEqual(marks.map((m) => m.words), ['Disque plein']);
});
