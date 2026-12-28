// What History gives the frieze when the chronicle has a cause of its own, and when it does not answer: `npm run test:unit`.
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
const { friezeData } = await import('../src/pages/operations/past/data.ts');

const words = { t: (k: string) => k, tn: (k: string) => k, tk: (k: string) => k } as never;
const rows = [{ id: 'op:1', origin: 'declared', from: 100, to: 200, what: 'w', short: 's', failed: 0, cancelled: false }] as never;

test('the cause of the chronicle ties nothing in History', () => {
  const read = { from: 0, to: 1000, step_ms: 10, gaps: [], moment: { at: 50, episodes: [1], from: 0, to: 100, kind: 'alert', level: 'warn' }, alerts: [{ id: 1, kind: 'x', from: 50, severity: 'warn', object: { kind: 'group', name: 'g' } }], events: { total: 0, kinds: [] }, operations: [] } as never;
  const data = friezeData(read, rows, undefined, { from: 0, to: 1000 }, 900, false, words);
  assert.equal(data.focus, undefined);
  assert.equal(data.lanes.alerts.items[0].tie, undefined);
  assert.equal(data.lanes.operations.total, 1);
});

test('without the chronicle the operations are drawn alone, the other lanes not read', () => {
  const data = friezeData(null, rows, undefined, { from: 0, to: 1000 }, 900, false, words);
  assert.deepEqual([data.from, data.to, data.lanes.alerts.total, data.lanes.operations.total], [0, 1000, null, 1]);
});
