// The verdict, the figures and the advice of the Journal, one case after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GesturesAnswer } from '../src/lib/api/chronicle.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { topline } = await import('../src/pages/journal/top.ts');
const { fr, en } = await import('../src/lib/i18n/journalBoard.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const H = 3_600_000;
const TO = 100 * 24 * H + 12 * H; // noon, UTC
type Item = GesturesAnswer['rows'][number]['items'][number];
const item = (nature: Item['nature'], actor: string, ago = 1, target = 'pay'): Item => ({ id: 1, ts: TO - ago * H, actor, target, nature });
const unanswered = (actor: string, target = 'orders'): Item => ({ ...item('failed', actor, 1, target), unsure: true });
const byActor = (items: Item[]) => [...new Set(items.map((i) => i.actor))].map((key) => {
  const own = items.filter((i) => i.actor === key);
  return { key, total: own.length, denied: own.filter((i) => i.nature === 'denied').length, failed: own.filter((i) => i.nature === 'failed' && !i.unsure).length, unsure: own.filter((i) => i.unsure).length, items: own };
});
const data = (items: Item[], natures: GesturesAnswer['natures'], o: Partial<GesturesAnswer> = {}) => ({
  from: TO - 24 * H, to: TO, total: items.length, natures, people: 2, rows: byActor(items), ...o,
});
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');
const top = (d: ReturnType<typeof data> | null, gaps: { from: number; to: number; ongoing: boolean }[] = []) => {
  const r = topline({ data: d, gaps, narrow: false, words })!;
  return { said: [r.verdict.niveau, plain(r.verdict.nom), plain(r.verdict.texte)], items: r.items.map((i) => [i.id, plain(i.valeur), plain(i.libelle)]), advice: [plain(r.advice.texte), r.advice.link] };
};

test('a reader, and nothing at all', () => {
  assert.deepEqual(top(null).said.slice(0, 2), ['mute', 'Journal réservé aux opérateurs']);
  assert.equal(topline({ data: data([], {}), gaps: [], narrow: false, words }), null);
});

test('nothing to look at', () => {
  const r = top(data([item('gesture', 'ana'), item('read', 'bob')], { gesture: 8, read: 1 }));
  assert.deepEqual(r.said, ['note', '8 gestes, rien à revoir', 'en 24 h, par 2 comptes']);
  assert.deepEqual(r.items, [['reads', '1 lecture', 'messages, logs, diagnostics']]);
  assert.deepEqual(r.advice, ['Rien à revoir.', undefined]);
});

test('refused and failed, the most refused first', () => {
  const r = top(data([item('denied', 'bob'), item('denied', 'eve'), item('denied', 'eve'), item('failed', 'ana', 2, 'orders')], { gesture: 5, denied: 3, failed: 1, change: 2 }));
  assert.deepEqual(r.said, ['warn', '5 gestes, 4 à revoir', 'en 24 h, par 2 comptes']);
  assert.deepEqual(r.items, [['denied', '3 refusés', 'eve et bob'], ['failed', '1 en échec', 'en tout ou en partie'], ['outside', '2 changements', 'hors de Koncierge']]);
  assert.equal(r.advice[0], 'Voir avec eve : 2 gestes refusés. Reprendre le geste en échec, sur orders.');
});

test('effects not seen', () => {
  const gaps = [{ from: TO - 6 * H, to: TO, ongoing: true }];
  const r = top(data([item('gesture', 'ana', 1), item('gesture', 'ana', 8)], { gesture: 2 }), gaps);
  assert.deepEqual(r.said, ['bad', 'Effets inconnus depuis 06:00', 'les gestes, eux, sont toujours écrits']);
  assert.deepEqual(r.items, [['since', '1 geste', 'fait depuis, effet pas vu'], ['gestures', '2 gestes', 'en 24 h, 2 comptes']]);
  assert.equal(r.advice[1], 'health');
  assert.equal(top(data([item('gesture', 'ana', 1)], { gesture: 2 }, { rest: { total: 3 } }), gaps).items[0][1], 'au moins 1');
});

test('reads and no gesture: the reads are what is said', () => {
  const r = top(data([item('read', 'ops')], { read: 20 }, { total: 20, people: 1 }));
  assert.deepEqual(r.said, ['note', '20 lectures, aucun geste', 'en 24 h, par 1 compte']);
  assert.deepEqual(r.items, []);
});

const row = (key: string, total: number, denied: number, failed: number, items: Item[] = []) => ({ key, total, denied, failed, items });
const run = (d: ReturnType<typeof data>, more: Partial<Parameters<typeof topline>[0]> = {}) => topline({ data: d, gaps: [], narrow: false, words, ...more })!;

test('refusals and failures are counted by the rows, not by the listed gestures', () => {
  const d = data([item('denied', 'bob')], { denied: 300, failed: 2 }, { total: 300, rows: [row('bob', 302, 300, 2)] });
  const r = run(d);
  assert.equal(plain(r.advice.texte), 'Voir avec bob : 300 gestes refusés. Reprendre les 2 gestes en échec.');
  assert.equal(plain(run(data([], { failed: 1 }, { total: 1, rows: [row('ana', 40, 0, 1)] })).advice.texte), 'Reprendre le geste en échec.');
});

test('a cut reading: every count is a floor, and nothing is said fine', () => {
  const r = run(data([item('gesture', 'ana')], { gesture: 8 }, { partial: true }));
  assert.deepEqual([r.verdict.niveau, plain(r.verdict.nom)], ['mute', 'au moins 8 gestes, lecture coupée']);
  const bad = run(data([item('denied', 'bob')], { gesture: 8, denied: 1 }, { partial: true }));
  assert.equal(plain(bad.verdict.nom), 'au moins 8 gestes, au moins 1 à revoir');
  assert.equal(plain(bad.items[0].valeur), 'au moins 1 refusé');
  const none = run(data([], {}, { missing: ['e'] }));
  assert.deepEqual([none.verdict.niveau, plain(none.verdict.nom)], ['mute', 'Journal pas lu en entier']);
});

test('a hole that began before the period is dated by its true start', () => {
  const gaps = [{ from: TO - 24 * H, to: TO, ongoing: true, since: TO - 72 * H }];
  const r = run(data([item('gesture', 'ana')], { gesture: 1 }), { gaps });
  assert.equal(plain(r.verdict.nom), 'Effets inconnus depuis le 08/04 à 12:00');
  assert.equal(plain(r.items[0].valeur), 'au moins 1');
});

test('a past date advises nothing; an old reading is dated and not green', () => {
  const d = data([item('denied', 'bob')], { gesture: 1, denied: 1 });
  assert.equal(run(d, { past: true }).advice.texte, '');
  const old = run(data([item('gesture', 'ana')], { gesture: 1 }), { stale: TO - 2 * H });
  assert.deepEqual([old.verdict.niveau, plain(old.verdict.texte), old.advice.texte], ['mute', 'lecture de 10:00', '']);
});

test('both languages', () => assert.deepEqual(Object.keys(en), Object.keys(fr)));

test('a hole that closed: grey, with its hour, never green', () => {
  const gaps = [{ from: TO - 6 * H, to: TO - 5 * H, ongoing: false }];
  const r = top(data([item('gesture', 'ana')], { gesture: 1 }), gaps);
  assert.equal(r.said[0], 'mute');
  assert.match(r.said[2], /pas collecté de .*06:00.* à .*07:00/);
  assert.match(r.advice[0], /^Rien à revoir hors du trou de collecte/);
});

test('a gesture without an answer is to check on the cluster, apart from the failures', () => {
  const one = top(data([unanswered('ana')], { gesture: 3, unsure: 1 }));
  assert.deepEqual(one.said, ['warn', '3 gestes, 1 à revoir', 'en 24 h, par 2 comptes']);
  assert.deepEqual(one.items, [['unsure', '1 sans réponse', 'Kafka n’a pas dit si c’est fait']]);
  assert.equal(one.advice[0], 'Vérifier sur le cluster le geste sans réponse, sur orders, avant de le refaire.');
  const many = top(data([unanswered('ana'), unanswered('bob'), unanswered('ana')], { gesture: 5, unsure: 3 }));
  assert.equal(many.advice[0], 'Vérifier sur le cluster les 3 gestes sans réponse avant de les refaire.');
  const both = top(data([unanswered('ana'), item('failed', 'bob', 2, 'pay')], { gesture: 5, failed: 1, unsure: 1 }));
  assert.deepEqual(both.items.map((i) => i[0]), ['failed', 'unsure']);
  assert.equal(both.advice[0], 'Vérifier sur le cluster le geste sans réponse, sur orders, avant de le refaire. Reprendre le geste en échec, sur pay.');
  const unnamed = top(data([{ ...unanswered('ana'), target: undefined }], { gesture: 2, unsure: 1 }));
  assert.equal(unnamed.advice[0], 'Vérifier sur le cluster le geste sans réponse avant de le refaire.');
});
