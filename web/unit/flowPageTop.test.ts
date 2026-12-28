// The head of the Flow screen, one state after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Flow, FlowNode } from '../src/lib/api/flow.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { headOf, topline } = await import('../src/pages/flow/top.ts');
const { fr, en } = await import('../src/lib/i18n/flowPage.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) } as never;

const node = (name: string, more: Partial<FlowNode> = {}) => ({ id: name, kind: 'group', name, count: 1, rate: 10, pairs: 1, trouble: 0, readers: 1, ...more }) as FlowNode;
function top(more: Partial<Flow> = {}, o: { mute?: boolean; filtered?: boolean; narrow?: boolean } = {}) {
  const flow = {
    level: 'families', topics_total: 12, groups_total: 11, reads: { total: 12, late: 0, bad: 0 }, copies: {},
    producers: [node('p', { count: 30 }), node('q', { count: 20 })], producers_total: 45, topics: [node('t', { rate: 100, no_reader: 3 })], groups: [node('g', { rate: 70 })], ...more,
  } as unknown as Flow;
  return topline({ flow, mute: !!o.mute, filtered: !!o.filtered, narrow: !!o.narrow, words });
}
type Top = ReturnType<typeof top>;
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');
const said = (r: Top) => [r.verdict.niveau, r.verdict.nom, r.verdict.texte];
const tiles = (r: Top) => r.items.map((i) => [plain(i.valeur), plain(i.libelle)]);
const late = { reads: { total: 12, late: 3, bad: 2 }, groups: [node('eta', { trouble: 1, bad: 1, behind: { lo: 1, age: 1 } }), node('audit', { trouble: 2, bad: 1, behind: { lo: 9, age: 9 } }), node('ok')] };

test('all read', () => {
  const r = top();
  // Three topics have no reader: not everything produced is read.
  assert.deepEqual(said(r), ['ok', 'Aucune lecture en retard', '12 lectures à jour']);
  assert.equal(top({ topics: [node('t', { rate: 100 })] }).verdict.nom, 'Tout ce qui est produit est lu');
  assert.deepEqual(tiles(r), [['100 msg/s', 'produits, par 45 producteurs'], ['70 msg/s', 'lus, par 11 consumer groups'], ['3 topics', 'sans lecteur, sur 12']]);
  assert.deepEqual(r.etat, { niveau: 'ok', texte: 'Aucune lecture en retard' });
  assert.equal(r.items[0].testid, 'flow-band-produced');
});

test('to treat, to watch, and the stopped', () => {
  const r = top({ ...late, stopped_groups: 1 });
  assert.deepEqual(said(r), ['bad', '3 lectures sur 12 en retard', 'audit et eta']);
  assert.deepEqual(r.etat, { niveau: 'bad', texte: '3 lectures en retard' });
  assert.deepEqual([plain(r.items[3].valeur), r.items[3].libelle, r.items[3].niveau], ['1 consumer group', 'arrêté', 'warn']);
  assert.equal(top({ ...late, reads: { total: 12, late: 1, bad: 0 } }).verdict.niveau, 'warn');
});

test('the short words', () => {
  const r = top(late, { narrow: true });
  assert.deepEqual(said(r), ['bad', '3 en retard sur 12', '2 consumer groups']);
  assert.deepEqual(r.items.map((i) => i.libelle), ['produits', 'lus', 'sans lecteur']);
  assert.equal(top({ topics: [node('t')] }, { narrow: true }).verdict.nom, 'Tout est lu');
});

test('a crowd and a family zoomed', () => {
  assert.equal(top({ ...late, groups_by: 'family' }).verdict.texte, 'une lecture : un consumer group sur un topic');
  assert.equal(top({ groups_by: 'family' }).items[0].libelle, 'produits');
  assert.equal(top({ ...late, level: 'family', name: 'orders' }).verdict.texte, 'dans la famille orders');
});

test('what is not known is a dash with its reason, a partial sum a floor', () => {
  const past = top({ producers: [node('p', { count: 0, uncounted: true })], producers_total: 0, no_reader_unknown: true, topics: [node('t', { rate_partial: true } as Partial<FlowNode>)] });
  assert.equal(past.items[0].libelle, 'produits');
  assert.match(plain(past.items[0].valeur), /^≥ /);
  assert.deepEqual([past.items[2].valeur, past.items[2].indisponible], ['–', true]);
  assert.ok(past.items[2].bulle);
});

test('silent collection, filter, nothing, no reading', () => {
  const r = top(late, { mute: true, filtered: true });
  assert.deepEqual([r.verdict.niveau, r.etat], ['mute', { niveau: 'mute', texte: 'Collecte muette' }]);
  assert.deepEqual(r.items.slice(0, 2).map((i) => i.valeur), ['–', '–']);
  assert.match(r.verdict.texte, /· filtré$/);
  assert.deepEqual(top({ topics: [], groups: [] }), { verdict: { niveau: 'note', nom: 'Rien ne passe dans ce périmètre.', texte: '' }, items: [] });
  assert.equal(top({ reads: { total: 0, late: 0, bad: 0 } }).verdict.nom, 'Aucune lecture dans ce périmètre');
});

test('every word in both languages, a singular for every plural', () => {
  for (const [k, v] of Object.entries(fr)) {
    assert.ok(v && en[k as keyof typeof en], k);
    if (k.endsWith('.one')) assert.ok(`${k.slice(0, -4)}.other` in fr, k);
  }
});

test('reduced to brokers, the head says « across the cluster » only when it counts the whole of it', async () => {
  const { fr: frame } = await import('../src/lib/i18n/frame.ts');
  const say = { t: (key: string) => (frame as Record<string, string>)[key] ?? `?${key}` } as never;
  const verdict = { niveau: 'ok' as const, nom: 'n', texte: '2 lectures à jour' };
  const of = (zoom: Record<string, string>, filtered = false, reduced = true) => headOf(verdict, { reduced, zoom, filtered, words: say }).texte;
  assert.equal(of({ broker: '3' }), 'sur tout le cluster');
  assert.equal(of({ broker: '3' }, true), '2 lectures à jour · sur tous les brokers');
  assert.equal(of({ topic: 'orders', broker: '1,2' }), '2 lectures à jour · orders sur tous les brokers');
  assert.equal(of({ topic: 'orders' }, false, false), '2 lectures à jour');
});
