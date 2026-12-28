// The limits of a column of quotas, written in one unit: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'en', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { limitFit } = await import('../src/lib/security.ts');

test('a separator of thousands is not taken for empty decimals', () => {
  const values = [1000 * 1048576, 1048576];
  const fit = limitFit('producer_byte_rate', values);
  assert.equal(fit(values[0]), '1,000 MiB/s');
  assert.equal(limitFit('producer_byte_rate', [1048576])(1048576), '1 MiB/s');
});
