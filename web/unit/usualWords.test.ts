// What a figure says of itself against its usual: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

// The modules of the application import without an extension, and read the preferences of the browser: French and UTC here.
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier === './prefs.svelte') return { url: "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };", shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { usualHeadWords, usualPillWords } = await import('../src/lib/usualWords.ts');

const flat = (s: string) => s.replace(/\s/g, ' ');
const pill = (now: number, value: number, unit: 'rate' | 'lag' | 'bytes') => flat(usualPillWords(Math.round(((now - value) / value) * 100), value, unit));
const head = (now: number, value: number, unit: 'rate' | 'lag' | 'bytes') => flat(usualHeadWords({ now, value, days: 7 }, unit));

test('past +900 %, a lag says its usual and no multiple', () => {
  assert.equal(pill(112848, 16, 'lag'), 'd’hab. 16');
  assert.equal(head(112848, 16, 'lag'), 'd’habitude : 16 messages');
});

test('past +900 %, a rate says how many times the usual', () => {
  assert.equal(pill(120, 10, 'rate'), '× 12');
  assert.equal(pill(120, 10, 'bytes'), '× 12');
  assert.match(head(120, 10, 'rate'), /^d’habitude : 10 msg\/s$/);
});

test('up to +900 %, a percentage against the usual', () => {
  assert.equal(pill(14, 10, 'lag'), '+40 %');
  assert.equal(pill(100, 10, 'lag'), '+900 %');
  assert.equal(head(14, 10, 'lag'), 'par rapport à l’habitude (10 messages)');
});
