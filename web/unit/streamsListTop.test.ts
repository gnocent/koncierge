// The order, the words and the figures at the head of the list of the Streams applications: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { StreamItem, StreamList } from '../src/lib/api/ecosystem.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { filtered, keptWhy, ordered, quiet, wrongs } = await import('../src/pages/streams/facts.ts');
const { instancesOf } = await import('../src/pages/streams/instances.ts');
const { topline } = await import('../src/pages/streams/top.ts');
const { fr, en } = await import('../src/lib/i18n/streamsList.ts');
const draw = await import('../src/lib/i18n/streamsDraw.ts');

const catalogue = { ...draw.fr, ...fr } as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const NOW = 2_000_000_000;
const app = (name: string, o: Partial<StreamItem> = {}): StreamItem => ({
  name, confidence: 'certain', sources: ['in'], written: ['out'], lag: 0, lag_known: true, behind_ms: 0, read: 10, produced: 10, findings: [], checks: [], kept_total: 2 ** 30,
  instances: { known: true, items: [{ id: 'i', host: 'h' }], before: { state: 'stable', now: 1, count: 1, drop_from: 0, drop_to: 0, red: false } }, ...o,
} as unknown as StreamItem);
const stopped = (name: string) => app(name, { lag: 500, behind_ms: 1000, instances: { known: true, items: [], before: { state: 'absent', now: 0, count: 0, drop_from: 0, drop_to: 0, red: true } }, findings: [{ code: 'stopped', level: 'bad', since: NOW - 3600_000 }] });
const late = (name: string, ms = 600_000) => app(name, { lag: 1000, behind_ms: ms, read: 2, findings: [{ code: 'behind', level: 'bad', step: 0, value: ms }] });
const orphans = (o: object = {}) => ({ judged: true, reason: null, history_days: 8, items: [], ...o }) as StreamList['orphans'];
const top = (items: StreamItem[], o: Partial<StreamList> & { stale?: boolean; narrow?: boolean } = {}) =>
  topline({ list: { at: NOW, now_ms: NOW, live: true, items, orphans: orphans(), ...o }, stale: !!o.stale, narrow: !!o.narrow, words });
const item = (r: ReturnType<typeof top>, id: string) => r.items.find((i) => i.id === id)!;
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');

test('the stopped one before everything, then bad, warn, the oldest, the name', () => {
  const warn = app('w', { findings: [{ code: 'not_compacted', level: 'warn', topic: 'x' }] });
  const l = ordered([app('b'), app('a'), warn, late('l1'), late('l2', 900_000), stopped('s')]);
  assert.deepEqual(l.map((a) => a.name), ['s', 'l2', 'l1', 'w', 'a', 'b']);
  const r = top([app('a'), late('l'), stopped('s')]);
  assert.deepEqual(r.verdict, { niveau: 'bad', nom: '1 application sur 3 arrêtée', texte: 'et 1 autre à regarder' });
});

test('48 applications, five with something wrong', () => {
  const items = Array.from({ length: 48 }, (_, i) => (i < 5 ? late(`l${i}`, 600_000 - i) : app(`a${i}`)));
  const r = top(items);
  assert.deepEqual(r.verdict, { niveau: 'bad', nom: '5 applications sur 48 à regarder', texte: 'l0 et 4 autres' });
  assert.equal(item(r, 'instances').valeur, '48 instances');
  assert.equal(item(r, 'instances').libelle, 'aucune n’est partie');
  assert.deepEqual([plain(item(r, 'lag').valeur), item(r, 'lag').libelle, item(r, 'lag').niveau], ['5 000 non lus', 'le plus ancien : 10 min', 'bad']);
  assert.equal(item(r, 'kept').libelle, 'd’état gardé');
  assert.deepEqual(r.items.map((i) => i.testid), ['streams-band-instances', 'streams-band-lag', 'streams-band-kept', 'streams-band-orphans']);
});

test('nothing: said only when everything is judged, and green never on an old reading', () => {
  assert.deepEqual(top([app('a'), app('b')]).verdict, { niveau: 'ok', nom: '2 applications tournent', texte: 'rien à signaler' });
  assert.equal(item(top([app('a')]), 'lag').libelle, 'toutes à jour');
  assert.equal(top([app('a')], { stale: true }).verdict.niveau, 'mute');
  assert.deepEqual(top([], {}), { verdict: { niveau: 'mute', nom: 'Aucune application', texte: '' }, items: [] });
});

test('checks at null are not judged, and said so', () => {
  const r = top([app('a', { checks: null as never }), app('b')]);
  assert.deepEqual([r.verdict.niveau, r.verdict.texte], ['mute', 'rien vu ; pas jugé : les contrôles de 1 application']);
});

test('a date of the past: no instance, no forgotten topic, never 0', () => {
  const past = app('a', { instances: undefined, checks: undefined, behind_ms: null, lag_known: false, kept_total: null });
  const r = top([past], { live: false, orphans: null });
  assert.deepEqual([r.verdict.niveau, r.verdict.nom], ['mute', '1 application à cette date']);
  assert.match(r.verdict.texte, /^rien vu ; pas jugé : /);
  for (const id of ['instances', 'lag', 'kept', 'orphans']) assert.deepEqual([item(r, id).valeur, item(r, id).indisponible, item(r, id).niveau], ['–', true, undefined], id);
  assert.equal(item(r, 'orphans').bulle, 'pas relevé à cette date');
  // The first pass is not over: not green either.
  assert.equal(top([past], { computing: true }).verdict.niveau, 'mute');
});

test('the forgotten topics: counted, or how long before they can be', () => {
  const found = top([app('a')], { orphans: orphans({ items: [{ bytes: 2 ** 30 }, { bytes: null }] }) });
  assert.deepEqual([item(found, 'orphans').valeur, plain(item(found, 'orphans').libelle), item(found, 'orphans').niveau], ['2 topics oubliés', '1 Gio, au moins, plus rien ne les utilise', 'warn']);
  const wait = top([app('a')], { orphans: orphans({ judged: false, reason: 'short_history', history_days: 5 }) });
  assert.deepEqual([item(wait, 'orphans').valeur, item(wait, 'orphans').libelle], ['encore 2 j', 'pour repérer les topics oubliés']);
  const blind = top([app('a')], { orphans: orphans({ judged: false, reason: 'no_describe' }) });
  assert.deepEqual([item(blind, 'orphans').valeur, item(blind, 'orphans').bulle], ['–', 'le droit Describe manque']);
});

test('the words of each finding, long and short', () => {
  const a = app('a', { read: 2, produced: 100, findings: [
    { code: 'behind', level: 'bad', value: 600_000 }, { code: 'one_copy', level: 'bad', count: 2 }, { code: 'instances_left', level: 'warn', count: 1, since: NOW - 60_000 },
    { code: 'foreign_reader', level: 'warn', group: 'g' }, { code: 'repart_stuck', level: 'warn' }, { code: 'not_compacted', level: 'warn' }] });
  const w = wrongs(a, NOW / 1000, words);
  assert.deepEqual(w.map((x) => x.text).slice(0, 3), ['elle lit 2 msg/s pour 100 produits', '2 états n’ont qu’une copie', `une instance partie à ${new Date(NOW - 60_000).toISOString().slice(11, 16)}`]);
  assert.deepEqual(w.map((x) => x.short).slice(3), ['un autre lit son repartition', 'un repartition non purgé', 'un état jamais compacté']);
  assert.equal(wrongs(stopped('s'), NOW / 1000, words)[0].short, 'arrêtée');
  assert.equal(wrongs(app('b', { read: null, findings: [{ code: 'behind', level: 'warn', value: 120_000 }] }), NOW / 1000, words)[0].text, 'un message attend depuis 2 min');
});

test('the filter finds a topic that is written, and keeps the confidence', () => {
  const items = [app('a', { written: ['sales.out'] }), app('b', { confidence: 'probable' })];
  assert.deepEqual(filtered(items, 'SALES', '').map((a) => a.name), ['a']);
  assert.deepEqual(filtered(items, '', 'probable').map((a) => a.name), ['b']);
  assert.equal(filtered(items, 'in', '').length, 2);
});

test('an answer without findings is not judged, and nothing breaks', () => {
  const bare = app('a', { findings: undefined, behind_ms: undefined as never, lag: 5 });
  const r = top([bare]);
  assert.deepEqual([r.verdict.niveau, r.verdict.texte], ['mute', 'rien vu ; pas jugé : les anomalies de 1 application, le retard de 1 application, les départs de 1 application']);
  assert.equal(item(r, 'instances').libelle, 'départs pas tous jugés');
  assert.deepEqual(wrongs(bare, NOW / 1000, words), []);
});

test('the two catalogues say the same keys', () => assert.deepEqual(Object.keys(en), Object.keys(fr)));

test('nothing to report only when the checks, the age and the departures are all judged', () => {
  assert.equal(quiet([app('a')], false), 'clean');
  for (const o of [{ checks: null as never }, { behind_ms: null, lag: 5 }, { behind_judged: false }, { instances: undefined }, { findings: undefined }])
    assert.equal(quiet([app('a'), app('b', o)], false), 'unjudged', JSON.stringify(o));
  assert.equal(quiet([app('a')], true), 'stale');
  assert.equal(quiet([app('a', { checks: null as never }), late('l')], false), 'found');
});

test('instances gone for more than 7 days are not those of a recent drop', () => {
  const left = (red: boolean) => app('a', { instances: { known: true, items: [{ id: 'i', host: 'h' }], before: { state: 'dropped', now: 1, count: 3, drop_from: 0, drop_to: 0, red } } });
  assert.deepEqual([instancesOf(left(true)).old, instancesOf(left(false)).old, instancesOf(app('a')).old], [false, true, false]);
});

test('a stopped application keeps the count of before', () => {
  const stopped = (count: number) => app('a', { instances: { known: true, items: [], before: { state: 'absent', now: 0, count, drop_from: 0, drop_to: 0, red: true } } });
  assert.deepEqual([instancesOf(stopped(2)).before, instancesOf(stopped(0)).before], [2, null]);
});

test('why a size of state is not known', () => {
  assert.equal(keptWhy(app('a', { kept_total: null, kept_total_why: 'broker_silent' }), words), '?streams.why.broker_silent');
  assert.equal(keptWhy(app('a', { kept_total: null }), words), undefined);
  assert.equal(keptWhy(app('a'), words), undefined);
  const r = top([app('a', { kept_total: null, kept_total_why: 'describe_denied' })]);
  assert.equal(item(r, 'kept').bulle, '?streams.why.describe_denied');
});
