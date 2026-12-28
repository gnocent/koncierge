// The kept formatters write what `toLocaleString` writes, in each language. `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => (specifier.endsWith('/prefs.svelte') ? { url: PREFS, shortCircuit: true } : next(specifier, context)),
});
const { written } = await import('../src/lib/format.ts');
const { prefs } = (await import(PREFS)) as { prefs: { lang: string } };

test('written is toLocaleString with the formatter kept', () => {
  for (const [lang, locale] of [['fr', 'fr-FR'], ['en', 'en-GB']]) {
    prefs.lang = lang;
    for (const n of [0, 0.04, 0.1, 1.25, 9.96, 60, 1234.5, 41_900_000])
      for (const [max, min] of [[undefined, undefined], [0, undefined], [1, undefined], [2, 2]] as const)
        assert.equal(written(n, max, min), n.toLocaleString(locale, { maximumFractionDigits: max, minimumFractionDigits: min }));
  }
});
