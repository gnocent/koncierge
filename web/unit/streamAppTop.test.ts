// The verdict and the figures at the head of the page of a Streams application: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { StreamApp, StreamFinding } from '../src/lib/api/ecosystem.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { topline } = await import('../src/pages/stream/top.ts');
const { fr, en } = await import('../src/lib/i18n/streamApp.ts');
const draw = await import('../src/lib/i18n/streamsDraw.ts');
const eco = await import('../src/lib/i18n/ecosystem.ts');

const catalogue = { ...eco.fr, ...draw.fr, ...fr } as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const NOW = 2_000_000_000;
const before = (o = {}) => ({ state: 'stable', now: 2, count: 2, drop_from: 0, drop_to: 0, red: false, ...o });
const app = (o: Partial<StreamApp> = {}) => ({
  at: NOW, now_ms: NOW, live: true, name: 'app', findings: [], checks: [], lag: 0, lag_known: true, behind_ms: 0, read: 10, produced: 10, blind: ['subtopologies_minimum'],
  subtopologies: [{ index: 0 }, { index: 1 }], repartitions: [], stores: [{ name: 'orders-store', changelog: 'app-orders-store-changelog' }],
  instances: { known: true, items: [{ id: 'a', host: 'h1' }, { id: 'b', host: 'h2' }], before: before(), carried: null },
  kept_state: { total: 2 ** 30, copies_min: 3, copies_max: 3, stores: [{ name: 'orders-store', changelog: 'app-orders-store-changelog', bytes: 2 ** 30 }] },
  estimates: [{ id: '', known: true, min_ms: 60_000, max_ms: 120_000 }], ...o,
} as unknown as StreamApp);
const top = (o: Partial<StreamApp> = {}, more = {}) => topline({ app: app(o), stale: false, narrow: false, words, ...more });
const item = (r: ReturnType<typeof top>, id: string) => r.items.find((i) => i.id === id)!;
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');
const said = (r: ReturnType<typeof top>) => [r.verdict.niveau, r.verdict.nom, plain(r.verdict.texte)];

test('nothing found and everything judged: all is well, five figures', () => {
  const r = top();
  assert.deepEqual(said(r), ['ok', 'Tout va bien', 'rien à signaler']);
  assert.deepEqual(r.items.map((i) => [i.testid, plain(i.valeur), plain(i.libelle)]), [
    ['stream-ind-instances', '2 instances', 'sur 2 machines'], ['stream-ind-lag', '0 non lus', 'à jour'], ['stream-ind-kept', '1 Gio gardés', 'en 3 copies'],
    ['stream-ind-restore', '1 à 2 min', 'pour reprendre l’état'], ['stream-ind-subs', '2 étapes au moins', 'ce qui ne se voit pas'],
  ]);
  assert.match(item(r, 'subs').bulle!, /minimum/);
});

test('the first finding is the verdict, each in its words', () => {
  const of = (f: StreamFinding, o: Partial<StreamApp> = {}) => said(top({ findings: [f, { code: 'not_compacted', level: 'warn' }], ...o }));
  assert.deepEqual(of({ code: 'stopped', level: 'bad' }), ['bad', 'Arrêtée', 'aucune instance ne tourne']);
  assert.deepEqual(of({ code: 'behind', level: 'bad', step: 7, value: 2_400_000 }), ['bad', 'Étape 7 en retard', 'le plus ancien : 40 min']);
  assert.deepEqual(of({ code: 'behind', level: 'warn', step: 0, value: 120_000 }, { read: 2, produced: 100 }), ['warn', 'Elle prend du retard', '2 msg/s lus sur 100']);
  assert.deepEqual(of({ code: 'one_copy', level: 'bad', topic: 'app-orders-store-changelog', count: 1 }), ['bad', 'Un état sur une copie', 'orders-store']);
  assert.deepEqual(of({ code: 'instances_left', level: 'warn', count: 1, before: 3 }), ['warn', 'Une instance partie', '2 sur 3']);
  assert.deepEqual(of({ code: 'foreign_reader', level: 'warn', group: 'audit' }), ['warn', 'Un autre lit son repartition', 'audit']);
  assert.deepEqual(of({ code: 'repart_stuck', level: 'warn', topic: 'app-KSTREAM-0000000009-repartition' }), ['warn', 'Un repartition non purgé', 'repartition 0009']);
  assert.deepEqual(of({ code: 'not_compacted', level: 'warn', topic: 'app-orders-store-changelog' }), ['warn', 'Un état jamais compacté', 'orders-store']);
});

test('a departure of over 7 days is said in grey, a recent one in amber', () => {
  const old = top({ instances: { known: true, items: [{ id: 'a', host: 'h1' }], before: before({ state: 'dropped', now: 1, count: 4 }) } as never });
  assert.deepEqual([item(old, 'instances').libelle, item(old, 'instances').niveau, old.verdict.niveau], ['4 avant', undefined, 'ok']);
  const recent = top({ findings: [{ code: 'instances_left', level: 'warn', count: 3, before: 4, since: NOW - 60_000 }], instances: { known: true, items: [{ id: 'a', host: 'h1' }], before: before({ state: 'dropped', now: 1, count: 4, red: true }) } as never });
  assert.match(item(recent, 'instances').libelle, /^4 avant \d\d:\d\d$/);
  assert.equal(item(recent, 'instances').niveau, 'warn');
});

test('without a store: nothing kept, nothing to restore', () => {
  const r = top({ stores: [], subtopologies: [{ index: 0 }, { index: 1 }] as never, kept_state: { total: 0, copies_min: 0, copies_max: 0, stores: [] } as never, estimates: [] });
  assert.deepEqual([item(r, 'kept').valeur, item(r, 'kept').libelle], ['aucun état gardé', 'rien à reprendre']);
  assert.deepEqual(r.items.map((i) => i.id), ['instances', 'lag', 'kept', 'subs']);
});

test('members refused: the reason, never « no instance », and not all well', () => {
  const r = top({ instances: { known: false, why: 'describe_denied', items: null, before: before({ state: 'unknown' }) } as never });
  assert.deepEqual([item(r, 'instances').valeur, item(r, 'instances').bulle], ['–', 'le droit Describe manque']);
  assert.deepEqual(said(r), ['mute', 'Rien vu', 'pas jugé : les instances']);
});

test('a duration that is not known is said so', () => {
  const r = top({ estimates: [{ id: '', known: false, reason: 'no_restore' }] as never }, { narrow: true });
  assert.deepEqual([item(r, 'restore').valeur, item(r, 'restore').libelle, item(r, 'restore').indisponible], ['durée inconnue', 'de reprise', undefined]);
});

test('a date of the past: no restore duration, the lag counts the abandoned topics, nothing judged is 0', () => {
  const r = top({ live: false, checks: null as never, instances: { known: true, past: true, items: [{ id: 'a', host: 'h1' }], before: before({ state: 'unknown' }) } as never, kept_state: null as never, estimates: null, lag_known: false, behind_ms: null });
  assert.deepEqual(r.items.map((i) => i.id), ['instances', 'lag', 'kept', 'subs']);
  assert.deepEqual([item(r, 'lag').valeur, item(r, 'lag').bulle], ['–', 'pas relevé à cette date']);
  assert.deepEqual([item(r, 'kept').valeur, item(r, 'kept').bulle], ['–', 'pas relevé à cette date']);
  assert.match(plain(r.verdict.texte), /^pas jugé : le retard, les contrôles, les départs$/);
  assert.match(item(top({ live: false }), 'lag').bulle!, /abandonnés/);
});

test('an old reading and the first pass are never green', () => {
  assert.equal(top({}, { stale: true }).verdict.niveau, 'mute');
  const r = top({ computing: true, checks: null as never, instances: undefined, kept_state: undefined, estimates: null });
  assert.equal(r.verdict.niveau, 'mute');
  assert.deepEqual([item(r, 'instances').bulle, item(r, 'kept').bulle], ['en calcul', 'en calcul']);
});

test('an answer without findings is not judged, and nothing breaks', () => {
  assert.deepEqual(said(top({ findings: undefined })), ['mute', 'Rien vu', 'pas jugé : les anomalies']);
});

test('the two catalogues say the same keys', () => assert.deepEqual(Object.keys(en), Object.keys(fr)));

test('a count of before not told says its cause in the bubble of the instances', () => {
  const of = (why?: string) => item(top({ instances: { known: true, items: [{ id: 'a', host: 'h1' }], before: before({ state: 'unknown', why }) } } as never), 'instances').bulle;
  assert.match(of('too_many')!, /plus souvent que l’historique/);
  assert.match(of()!, /Aucun relevé des membres exploitable/);
});
