// A date of full disk said outside of a graph: `npm run test:unit`.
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
const { fullDay } = await import('../src/lib/fullDay.ts');

const now = Date.UTC(2026, 11, 24);
const day = 86_400_000;

test('a date within the horizon of the server, with its year when it is not that of the reading', () => {
  assert.equal(fullDay(now + 5 * day, now), '29/12');
  assert.equal(fullDay(now + 17 * day, now), '10/01/2027');
  assert.equal(fullDay(now + 61 * day, now), undefined);
  assert.equal(fullDay(now + 260 * day, now), undefined);
  assert.equal(fullDay(undefined, now), undefined);
  assert.equal(fullDay(null, now), undefined);
});
