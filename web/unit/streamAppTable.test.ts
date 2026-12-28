import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import test from 'node:test';
import type { StreamApp } from '../src/lib/api/ecosystem';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { sheet, sortRows } = await import('../src/pages/stream/table.ts');
const DASH = '–';

const words = { t: ((k: string) => k) as never, tn: ((k: string) => k) as never };
const app = {
  at: 1e12, live: true, name: 'a', anomalies: [], history_start: 0,
  subtopologies: [{ index: 0, partitions: 4, stores: ['s'] }, { index: 1, partitions: 4, stores: [] }],
  stores: [{ name: 's', changelog: 'a-s-changelog', partitions: 4, subtopology: 0, approx: false }],
  repartitions: [{ topic: 'a-r-repartition', name: 'r', partitions: 4, from: 0, to: 1, certain: true, lag: 7, lag_known: true, behind_ms: 400_000 }],
  sources: [{ topic: 'in', partitions: 4, lag: 0, lag_known: false, behind_ms: null, read: null, produced: null }],
  lives: [{ topic: 'a-s-changelog', repartition: false, status: 'live', last_write: 1e12 }, { topic: 'a-r-repartition', repartition: true, status: 'unknown' }],
  checks: [{ check: 'one_copy', topic: 'a-s-changelog', gesture: true }],
} as unknown as StreamApp;

const texts = (s: ReturnType<typeof sheet>, i: number) => s.rows[i].cells.map((c) => c.text);

test('the table of the health says what to look at, and a dash where nothing is known', () => {
  const s = sheet(app, 'health', words);
  assert.equal(s.columns.length, 7);
  assert.equal(texts(s, 0)[4], '1');
  assert.equal(texts(s, 0)[5], DASH);
  assert.equal(texts(s, 0)[6], 'sapp.table.watch.oneCopy');
  assert.equal(texts(s, 1)[2], DASH);
  assert.equal(s.rows[0].lu, 'store:s');
  assert.equal(sortRows(s.rows, 6, true)[0].key, 'a-s-changelog');
});

test('the table of the steps never says zero for what is not measured', () => {
  const s = sheet(app, 'steps', words);
  assert.equal(s.rows[0].lu, 'step:0');
  assert.equal(texts(s, 0)[5], DASH);
  assert.equal(texts(s, 0)[4], DASH);
  assert.equal(texts(s, 1)[5], '7');
  assert.equal(s.rows[1].cells[6].tone, 'bad');
  assert.equal(sortRows(s.rows, 5, true)[1].key, '0');
});
