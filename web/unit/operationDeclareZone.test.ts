// The zone said after a date of « Copier le constat »; the hour typed in « Déclarer une opération » is proved in e2e/operations-v31.spec.ts: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

// The preferences of the browser and the words, which node has not: UTC here.
const stubs: Record<string, string> = {
  './prefs.svelte': "export const prefs = { lang: 'fr', zone: 'utc' };",
  './i18n': 'export const t = (k) => k;',
};
registerHooks({
  resolve: (specifier, context, next) =>
    stubs[specifier] ? { url: 'data:text/javascript,' + encodeURIComponent(stubs[specifier]), shortCircuit: true } : next(specifier, context),
});
const { zoneWord } = await import('../src/lib/localDate.ts');

test('the zone said after a date of the copied finding follows the offset of that date', () => {
  process.env.TZ = 'Europe/Paris';
  assert.equal(zoneWord(Date.UTC(2026, 6, 15), 'local'), 'UTC+2');
  assert.equal(zoneWord(Date.UTC(2026, 0, 15), 'local'), 'UTC+1');
  assert.equal(zoneWord(Date.UTC(2026, 6, 15)), 'UTC');
  process.env.TZ = 'Asia/Kolkata';
  assert.equal(zoneWord(Date.UTC(2026, 0, 15), 'local'), 'UTC+5:30');
});
