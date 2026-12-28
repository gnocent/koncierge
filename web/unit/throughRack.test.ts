// The share and the copies of the Activity tab of a rack: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { crossingBand, shareBand } = await import('../src/pages/through/rack.ts');
const { fr } = await import('../src/lib/i18n/through.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? key);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');
const rows = (parts: Record<string, number>) => Object.entries(parts).map(([name, v]) => ({ name, share: [v, v] }));
const answer = (racks: object, crossing?: object) => ({ flow: {}, racks, crossing }) as never;
const x = { sent: [1024, 2048], received: [0, null] };

test('this rack stands first, in amber from twice its expected part', () => {
  const d = shareBand(answer({ state: 'ok', expected: 0.3, rows: rows({ a: 0.2, b: 0.68, c: 0.12 }) }), 'b', null, 4, words);
  assert.deepEqual(d.share!.racks.map((r) => [r.name, r.tint]), [['b', 'rack1'], ['a', 'rack0'], ['c', 'rack2']]);
  assert.deepEqual(d.band.rows.map((r) => [r.name, plain(r.values[0]), r.level]), [['b', '68 %', 'warn'], ['a', '20 %', undefined], ['c', '12 %', undefined]]);
});

test('from four racks, the two largest others are named and the rest makes one', () => {
  const d = shareBand(answer({ state: 'ok', expected: 0.2, rows: rows({ a: 0.1, b: 0.3, c: 0.05, d: 0.35, e: 0.2 }) }), 'a', null, 4, words);
  assert.deepEqual(d.band.rows.map((r) => [r.name, plain(r.values[0])]), [['a', '10 %'], ['b', '30 %'], ['d', '35 %'], ['et 2 autres racks', '25 %']]);
  const c = crossingBand(answer({ state: 'ok', rows: rows({ a: 0.1, b: 0.3, c: 0.05, d: 0.35, e: 0.2 }) }, { ...x, by: ['b', 'c', 'd', 'e'].map((rack) => ({ rack, sent: 1024 })) }), 'a', null, words)!;
  assert.deepEqual(c.band.section!.cols.map((q) => q.words), ['b', 'd', 'autres racks']);
  assert.deepEqual(c.band.lanes!.map((l) => l.cells!.map((q) => plain(q.words))), [['1 Kio', '1 Kio', '2 Kio'], ['inconnu', 'inconnu', 'inconnu']]);
});

test('a rack alone or undeclared has one line, and no copies', () => {
  const d = shareBand(answer({ state: 'alone' }, x), 'a', null, 3, words);
  assert.equal(d.quiet, 'Un seul rack');
  assert.equal(crossingBand(answer({ state: 'undeclared' }, x), 'a', null, words), undefined);
});

test('at a past date the copies are one total, and under the pointer a rack says nothing of its own', () => {
  const racks = { state: 'ok', rows: rows({ a: 0.5, b: 0.5 }) };
  const past = crossingBand(answer(racks, x), 'a', null, words)!;
  assert.deepEqual(past.band.section!.cols.map((c) => c.words), ['tous les racks']);
  assert.equal(plain(past.band.lanes![0].cells![0].words), '2 Kio');
  assert.equal(past.curves['crossing:received'].most, 2048);
  const hovered = crossingBand(answer(racks, { ...x, by: [{ rack: 'b', sent: 1024 }] }), 'a', 0, words)!;
  assert.equal(hovered.band.lanes![0].cells![0].words, '–');
});
