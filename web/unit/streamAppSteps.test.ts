// The many steps of a Streams application, read like lines of text: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { StreamApp } from '../src/lib/api/ecosystem.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { steps } = await import('../src/pages/stream/steps.ts');

const app = (n: number, o: Partial<StreamApp> = {}) => ({
  subtopologies: Array.from({ length: n }, (_, index) => ({ index, partitions: 12, stores: [] })),
  stores: Array.from({ length: n }, (_, i) => ({ name: `store-${i}`, changelog: `c${i}`, subtopology: i, approx: false })),
  repartitions: Array.from({ length: n - 1 }, (_, i) => ({ topic: `r${i}`, name: `r${i}`, partitions: 12, from: i, to: i + 1, certain: true, lag: 5, lag_known: true, behind_ms: i === 8 ? 900_000 : 0 })),
  sources: [{ topic: 'in', partitions: 12, lag: 3, lag_known: true, behind_ms: 0, read: 10, produced: 30 }],
  anomalies: [], checks: [], kept_state: { stores: [{ changelog: 'c3', bytes: 100, copies: 1 }] }, ...o,
} as unknown as StreamApp);
const draw = (a: StreamApp, q = '', width = 1100) => steps(a, { width, height: 600, q, word: 'étape' });

test('5 and 12 steps: every one, four a line, none on another', () => {
  for (const n of [5, 12]) {
    const f = draw(app(n));
    assert.deepEqual(f.boxes.map((b) => b.index), Array.from({ length: n }, (_, i) => i));
    assert.equal(f.rest, null);
    for (const [i, a] of f.boxes.entries()) {
      assert.ok(a.x >= 0 && a.x + a.w <= f.width && a.y + a.h <= f.height);
      for (const b of f.boxes.slice(i + 1)) assert.ok(a.x + a.w <= b.x || b.x + b.w <= a.x || a.y + a.h <= b.y || b.y + b.h <= a.y);
    }
    assert.equal(f.pipes.length + f.wraps.length, n - 1);
    assert.equal(f.wraps.length, Math.ceil(n / 4) - 1);
  }
});

test('13 and 40 steps: the 8 worst in their order, the others counted', () => {
  for (const n of [13, 40]) {
    const f = draw(app(n));
    assert.equal(f.boxes.length, 8);
    assert.equal(f.rest!.n, n - 8);
    assert.equal(f.rest!.upToDate, true);
    const shown = f.boxes.map((b) => b.index);
    assert.ok(shown.includes(9) && shown.includes(3), 'the late one and the one copy one');
    assert.deepEqual(shown, [...shown].sort((a, b) => a - b));
  }
});

test('a filter finds a folded step, by its number or a store', () => {
  assert.deepEqual(draw(app(40), '37').boxes.map((b) => b.index), [37]);
  assert.deepEqual(draw(app(40), 'étape 37').boxes.map((b) => b.index), [37]);
  assert.deepEqual(draw(app(40), 'Store-37').boxes.map((b) => b.index), [37]);
  const none = draw(app(40), 'zzz');
  assert.deepEqual([none.boxes.length, none.rest], [0, null]);
});

test('what is not measured is not zero', () => {
  const f = draw(app(5, { sources: [{ topic: 'in', partitions: 12, lag: 0, lag_known: false }] as StreamApp['sources'] }));
  assert.equal(f.boxes[0].lag, null);
  assert.equal(f.boxes[1].bytes, null);
  assert.deepEqual([f.boxes[3].bytes, f.boxes[3].single], [100, true]);
});
