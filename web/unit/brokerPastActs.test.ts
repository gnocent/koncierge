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

const { marksOfChronicle } = await import('../src/pages/broker/past/lanes.ts');

const t = ((k: string, v?: Record<string, string>) => (v ? `${k}(${Object.values(v).join(',')})` : k)) as never;
const words = { t, tn: t };
const acts = { gestures: true, operations: true, title: (i: { type?: string }) => i.type ?? '', hour: (ms: number) => `h${ms}` };
const chronicle = {
  items: [
    { source: 'gesture', type: 'leaders', ts: 14, actor: 'ops', relation: 'self' },
    { source: 'gesture', type: 'leaders', ts: 15, relation: 'neighbour' },
    { source: 'operation', type: 'maintenance', ts_lo: 13, ts: 15, actor: 'ops' },
    { source: 'job', type: 'reassign', ts: 16, ongoing: true, ts_lo: 12 },
  ],
} as never;

test('the gestures with their author and the operations with their span stand on the line of the broker, not those of a neighbour', () => {
  const marks = marksOfChronicle(chronicle, false, () => 'alert', words, acts);
  assert.deepEqual(marks.map((m) => [m.at, m.to, m.words]), [
    [14, undefined, 'leaders bpast.mark.by(ops), h14'],
    [13, 15, 'maintenance bpast.mark.by(ops), bpast.mark.fromTo(h13,h15)'],
    [12, 16, 'reassign, bpast.mark.since(h12)'],
  ]);
});

test('a type that is not shown, or no acts at all, leaves the line as it was', () => {
  assert.equal(marksOfChronicle(chronicle, false, () => 'alert', words).length, 0);
  assert.equal(marksOfChronicle(chronicle, false, () => 'alert', words, { ...acts, gestures: false, operations: false }).length, 0);
  assert.equal(marksOfChronicle(chronicle, false, () => 'alert', words, { ...acts, gestures: false }).length, 2);
});

test('gestures that stand close are one mark, told by their number; one alone keeps its words', async () => {
  const { foldMarks } = await import('../src/lib/friezeLayout.ts');
  const fold = (n: number) => `${n} gestes`;
  const mk = (at: number) => ({ at, words: `g${at}`, kind: 'gesture' as const, fold });
  assert.equal(foldMarks([mk(100), mk(103), mk(106)], (a) => a)[0].words, '3 gestes');
  assert.equal(foldMarks([mk(100)], (a) => a)[0].words, 'g100');
  assert.equal(foldMarks([mk(100), mk(300)], (a) => a).length, 2);
});

test('gestures and operations that stand close are two folds, and each bubble counts its marks and tells each of them', async () => {
  const { foldMarks } = await import('../src/lib/friezeLayout.ts');
  const fold = (n: number) => `${n} marks`;
  const mk = (at: number, kind: 'gesture' | 'operation') => ({ at, words: `${kind[0]}${at} by ana, 10:0${at % 10}`, kind, fold });
  const out = foldMarks([mk(100, 'gesture'), mk(102, 'operation'), mk(104, 'gesture'), mk(106, 'operation')], (a) => a);
  assert.equal(out.length, 2);
  assert.deepEqual(out.map((m) => m.kind), ['gesture', 'operation']);
  assert.equal(out[0].tip, '2 marks\ng100 by ana, 10:00\ng104 by ana, 10:04');
  assert.equal(out[1].tip, '2 marks\no102 by ana, 10:02\no106 by ana, 10:06');
  assert.equal(foldMarks([mk(100, 'gesture')], (a) => a)[0].tip, 'g100 by ana, 10:00');
});
