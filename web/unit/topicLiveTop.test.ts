import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import test from 'node:test';
import type { Words } from '../src/pages/topic/live/top.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const fr: Record<string, string> = { ...(await import('../src/lib/i18n/common.ts')).fr, ...(await import('../src/lib/i18n/flow.ts')).fr, ...(await import('../src/lib/i18n/home.ts')).fr, ...(await import('../src/lib/i18n/topicLive.ts')).fr };
const { topline } = await import('../src/pages/topic/live/top.ts');
const { kept, partitions, readers } = await import('../src/pages/topic/live/facts.ts');

const t = (key: string, p: Record<string, unknown> = {}) => fr[key].replace(/\{(\w+)\}/g, (_, k) => String(p[k]));
const words = { t, tn: (key: string, n: number, p: object = {}) => t(`${key}.${n > 1 ? 'other' : 'one'}`, { n, ...p }) } as unknown as Words;
const ok = { group: 'a', members: 1, rate: 40, lag: 0 };
const late = { group: 'b', members: 1, rate: 20, lag: 9, delay: 600 };
const stopped = { group: 'c', members: 0, rate: 0, lag: 9 };
const share = { group: 's', members: 1, rate_unknown: true };
const run = (o: Partial<Parameters<typeof topline>[0]> = {}) => topline({ rate: 40, usual: { value: 38, now: 40, days: 7 }, state: 'ok', parts: partitions(null, []), read: readers([ok]), store: kept(null, 3), now: 1e9, period: 86_400_000, words, ...o });
const of = (r: ReturnType<typeof run>, id: string) => r.items.find((i) => i.id === id)!;

test('one case by verdict, live', () => {
  assert.equal(run().verdict.nom, 'Comme d’habitude');
  assert.equal(run({ state: 'abandoned', read: readers([stopped]) }).verdict.nom, 'Son lecteur est arrêté');
  const behind = run({ state: 'late', read: readers([late]) }).verdict;
  assert.deepEqual([behind.nom, behind.texte], ['Lu en retard', 'produit comme d’habitude']);
  assert.equal(run({ usual: { value: 10, now: 40, days: 7 } }).verdict.nom, 'Loin de son habitude');
  // A quarter away is no longer « as usual », the rule of the lists; under it, it is noise.
  const at = (value: number, now: number) => { const v = run({ usual: { value, now, days: 7 } }).verdict; return [v.niveau, v.nom, v.texte]; };
  assert.deepEqual(at(14.5, 24.4), ['note', 'Plus que d’habitude', 'produit, +68 % sur 1 h']);
  assert.deepEqual(at(50, 30), ['note', 'Moins que d’habitude', 'produit, −40 % sur 1 h']);
  assert.equal(at(40, 48)[1], 'Comme d’habitude');
  assert.equal(run({ state: 'late', read: readers([late]), usual: { value: 30, now: 40, days: 7 } }).verdict.texte, 'produit plus que d’habitude');
  assert.equal(run({ state: 'late', read: readers([late, ok]), usual: { reason: 'short_history' } as never }).verdict.texte, '1 consumer group sur 2');
});

test('a consumer group stopped with something left to read is said, the state of the topic staying that of those who read', () => {
  const said = (o: Parameters<typeof run>[0], ...list: Parameters<typeof readers>[0]) => { const v = run({ read: readers(list), ...o }).verdict; return [v.niveau, v.nom, v.texte]; };
  assert.deepEqual(said({}, ok, stopped), ['note', 'Comme d’habitude', 'c est arrêté']);
  assert.deepEqual(said({ usual: { reason: 'short_history' } as never }, ok, stopped), ['mute', 'Pas encore d’habitude', 'c est arrêté']);
  assert.deepEqual(said({}, ok, stopped, { ...stopped, group: 'd' })[2], '2 consumer groups sont arrêtés');
  // Stopped, and nothing waits for it.
  assert.equal(said({}, ok, { ...stopped, lag: 0 })[2], 'produit et lu, sur 1 h');
});

test('at a past date there is no usual', () => {
  const past = (list: Parameters<typeof readers>[0]) => run({ at: 1, state: undefined, read: readers(list) }).verdict.nom;
  assert.equal(past([stopped]), 'Son lecteur était arrêté');
  assert.equal(past([late]), 'Lu en retard');
  assert.equal(past([]), 'Sans lecteur');
  assert.equal(past([share]), 'Retard pas mesuré');
  assert.equal(past([ok]), 'Lu à jour');
  assert.equal(past(null), 'Lecteurs pas lus');
});

test('what is not measured is never usual, 0 or up to date', () => {
  const none = run({ usual: { days: 2, reason: 'few_days' }, rate: null });
  assert.equal(none.verdict.nom, 'Pas encore d’habitude');
  assert.match(none.verdict.bulle ?? '', /mesures à cette heure sur 2 des 7 derniers jours, il en faut 5/);
  const young = run({ usual: { days: 0, age_days: 3, reason: 'short_history' } });
  assert.match(young.verdict.bulle ?? '', /3 jours d’historique, il en faut 7/);
  assert.match(of(young, 'produced').bulle ?? '', /3 jours d’historique, il en faut 7/);
  assert.equal(of(none, 'produced').indisponible, true);
  const floor = run({ read: readers([ok, share]) });
  assert.equal(of(floor, 'read').valeur, 'au moins 40 msg/s');
  assert.equal(of(floor, 'read').libelle, 'retard pas mesuré');
  assert.equal(floor.verdict.texte, 'produit, sur 1 h');
  assert.equal(of(run({ read: readers([share]) }), 'read').indisponible, true);
  assert.equal(of(run(), 'kept').indisponible, true);
});

test('late: what is written is told from the same rule as the figures beside it', () => {
  const said = (usual: object, more: object = {}) => run({ state: 'late', read: readers([late, ok]), usual: { days: 7, ...usual } as never, ...more }).verdict.texte;
  assert.equal(said({ value: 38, now: 40 }), 'produit comme d’habitude');
  assert.equal(said({ value: 30, now: 40 }), 'produit plus que d’habitude');
  assert.equal(said({ value: 40, now: 28 }), 'produit moins que d’habitude');
  // Nothing at this hour as a rule, and 50 now: no percentage, and not « as usual ».
  assert.equal(said({ value: 0, now: 50 }), 'produit plus que d’habitude');
  // The readers not read yet: nobody is counted.
  assert.equal(said({ reason: 'short_history' }, { read: null }), 'produit, sur 1 h');
});

test('two small figures are not compared: the rule of the lists and of the advice', () => {
  const small = run({ rate: 0.9, usual: { value: 0.4, now: 0.9, days: 7 } });
  assert.deepEqual([small.verdict.niveau, small.verdict.nom], ['note', 'Comme d’habitude']);
  assert.equal(run({ rate: 2, usual: { value: 0.4, now: 2, days: 7 } }).verdict.nom, 'Loin de son habitude');
});

test('under a replication state the verdict speaks of the readers', () => {
  for (const state of ['offline', 'under_replicated', 'unmeasured'] as const) {
    assert.equal(run({ state, read: readers([stopped]) }).verdict.nom, 'Son lecteur est arrêté', state);
    assert.equal(run({ state, read: readers([late]) }).verdict.nom, 'Lu en retard', state);
    assert.equal(run({ state, read: readers([stopped, ok]) }).verdict.nom, 'Comme d’habitude', state);
  }
});

test('a stopped reader without lag is not the one spoken of', () => {
  const idle = { group: 'i', members: 0, lag: 0 };
  assert.equal(run({ at: 1, state: undefined, read: readers([idle]) }).verdict.nom, 'Lu à jour');
  const r = run({ state: 'abandoned', read: readers([idle, { ...stopped, lost_messages: 2000 }]) });
  assert.match(of(r, 'lost').valeur, /^2.000 effacés$/);
});

test('an age that is a floor is written so', () => {
  assert.match(of(run({ state: 'late', read: readers([{ ...late, undated: 1 }]) }), 'lag').valeur, /^≥ /);
});

test('« alike » only when the produced axis is received and measured', () => {
  const now = [{ id: 0, rate: 3 }, { id: 1, rate: 4 }];
  const timeline = { step: 60, items: [{ partition: 0, produced: [1] }, { partition: 1, produced: [1] }] } as never;
  const tile = (axis?: never) => of(run({ parts: partitions(timeline, now, axis) }), 'partitions');
  assert.deepEqual([tile().valeur, tile().libelle], ['2', 'partitions']);
  assert.equal(tile({ values: [] } as never).valeur, '2 se valent');
});

test('a cluster that cannot be reached is said before any verdict', () => {
  const v = run({ mute: 1e9 - 60_000 }).verdict;
  assert.deepEqual([v.niveau, v.nom], ['warn', 'Cluster injoignable']);
});

test('offline, then under the minimum: said before the lag and before a stopped reader', () => {
  const v = (o: Parameters<typeof run>[0]) => { const { niveau, nom, texte } = run(o).verdict; return [niveau, nom, texte]; };
  assert.deepEqual(v({ state: 'offline', offline: 3, read: readers([late]) }), ['bad', '3 partitions hors ligne', 'ni écrites ni lues : plus de leader']);
  assert.deepEqual(v({ state: 'offline', offline: 1, read: readers([stopped]) })[1], '1 partition hors ligne');
  assert.deepEqual(v({ state: 'under_min_isr', read: readers([late]) }), ['bad', 'Écritures refusées', 'trop peu de copies à jour, pour acks=all']);
  // A view at a date does not know the state of the replicas.
  assert.equal(run({ at: 1, state: undefined, offline: 3, read: readers([late]) }).verdict.nom, 'Lu en retard');
});

test('each rate says over which time, with the bytes of what is produced; a past date says what is read live only', () => {
  const r = run({ over: { made: 'deux lectures', read: '24 relevés' }, volume: '≈ 4 Kio/s · Estimation' });
  assert.equal(of(r, 'produced').bulle, 'deux lectures · ≈ 4 Kio/s · Estimation');
  assert.equal(of(r, 'read').bulle, '24 relevés');
  assert.equal(of(run({ rate: null, over: { made: 'x' } }), 'produced').bulle, undefined);
  assert.equal(of(run({ at: 1 }), 'kept').libelle, 'connu en direct seulement');
});

test('the bubbles of what is read and of the partitions say their bytes, nothing when the size of the messages is not known', () => {
  const weight = (v: number, floor?: boolean) => `${floor ? '≥' : '≈'} ${v} Kio/s`;
  const over = { made: 'sur 6 min', read: 'sur 6 min' };
  assert.equal(of(run({ weight, over }), 'read').bulle, '≈ 40 Kio/s · sur 6 min');
  assert.equal(of(run({ over }), 'read').bulle, 'sur 6 min');
  assert.equal(of(run({ weight, over, read: readers([ok, share]) }), 'read').bulle, '≥ 40 Kio/s · sur 6 min');
  assert.equal(of(run({ weight, over, state: 'late', read: readers([late]) }), 'read').bulle, '≈ 20 Kio/s lus sur ≈ 40 Kio/s produits · sur 6 min');
  const parts = { rows: [{ partition: 0, now: 4, cells: [] }, { partition: 1, now: 6, cells: [] }], hot: [], share: null, judged: true } as never;
  assert.equal(of(run({ weight, over, parts }), 'partitions').bulle, 'de ≈ 4 Kio/s à ≈ 6 Kio/s · Produit dans chaque partition · sur 6 min');
  assert.equal(of(run({ over, parts }), 'partitions').bulle, 'Produit dans chaque partition · sur 6 min');
});
