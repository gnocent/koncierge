// The hour that follows « depuis »: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

// format.ts reads the preferences of the browser, which node has not: French and UTC here.
registerHooks({
  resolve: (specifier, context, next) =>
    specifier === './prefs.svelte'
      ? { url: "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };", shortCircuit: true }
      : next(specifier, context),
});
const { sinceClock } = await import('../src/lib/format.ts');

const now = Date.UTC(2026, 11, 22, 17, 2);

test('sinceClock: the same day says the hour alone', () => {
  assert.equal(sinceClock(Date.UTC(2026, 11, 22, 6, 58, 17), now), '06:58');
});

test('sinceClock: the day before says the date then the hour', () => {
  assert.equal(sinceClock(Date.UTC(2026, 11, 21, 6, 58), now), '21/12 06:58');
});
