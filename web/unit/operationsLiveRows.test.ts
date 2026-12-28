// The lines of the table of In progress: `npm run test:unit`.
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
const { rowsOf } = await import('../src/pages/operations/live/rows.ts');

const words = { t: ((k: string) => k) as never, tn: ((k: string, n: number) => `${k}:${n}`) as never, heading: () => 'next', scope: () => 'scope' };
const NOW = 3_600_000;

test('units with what was measured and what is forecast, then the works and those to come', () => {
  const rows = rowsOf({
    every_ms: 5000, ended: 0,
    operation: { state: 'active', operation: { id: 1, author: 'a' }, defs: [{ id: '1', kind: 'broker', brokers: [1] }, { id: '2', kind: 'broker', brokers: [2] }], units: [{ unit: '1', state: 'catching_up', down: 60_000, back: 120_000 }] },
    forecast: { units: [{ unit: '2', down: 7_200_000 }] },
    work: [{ kind: 'reassignment', job: 4, blocked: {}, done: 1, of: 3 }, { kind: 'reassignment', external: true }],
    next: [{ id: 1 }, { id: 2, start: 7_200_000, author: 'b' }],
  } as never, NOW, words);
  assert.deepEqual(rows.map((r) => [r.key, r.lu ?? r.op]), [['unit:1', 'unit:1'], ['unit:2', 'unit:2'], ['job:4', 'job:4'], ['outside:1', undefined], ['op:2', 2]]);
  assert.equal(rows[0].down?.ahead, undefined);
  assert.equal(rows[0].synced, undefined);
  assert.equal(rows[1].down?.ahead, true);
  // Nothing measured is not a zero.
  assert.equal(rows[1].burden, undefined);
  assert.equal(rows[2].bad, true);
  assert.equal(rows[2].checked, undefined);
});
