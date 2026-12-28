// The bubble of the hour of a journal event: `npm run test:unit`.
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
const { seenBetween } = await import('../src/lib/connectHistory.ts');

const at = (h: number, m: number, s: number) => Date.UTC(2026, 11, 25, h, m, s);

test('an event seen between two readings says them; a gesture of Koncierge and a gap say nothing', () => {
  const between: [number, number] = [at(14, 2, 10), at(14, 2, 40)];
  assert.match(seenBetween({ between, by: 'user', type: 'connector.failed' })!, /14:02:10.*14:02:40/);
  assert.equal(seenBetween({ between, by: 'koncierge', type: 'connector.restarted' }), undefined);
  assert.equal(seenBetween({ between, type: 'connect.gap' }), undefined);
  assert.equal(seenBetween({ type: 'connector.failed' }), undefined);
});
