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
const { pillsOf } = await import('../src/pages/events/pills.ts');

test('a level that has only holes keeps its pill, and the bubble tells the holes', () => {
  const pills = pillsOf({ severe: 2 }, [], { severe: 6, info: 1 });
  assert.deepEqual(pills.map((p) => [p.id, p.compte]), [['severe', '2'], ['info', '0']]);
  assert.match(pills[0].bulle!, /6 trous/);
  assert.equal(pillsOf({ severe: 2 }, []).some((p) => p.bulle), false);
});
