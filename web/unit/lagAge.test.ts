// The lag in time is the age of the oldest unread message the server serves (`behind.age`), never a bound nor the lag over a
// rate; unknown is said, not "up to date". `npm run test:unit`.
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
const { behindWords } = await import('../src/lib/flow.ts');
const { lagValue } = await import('../src/lib/lagvalue.ts');
const { duration } = await import('../src/lib/format.ts');

// 4 h 38 of age, between 4 h 26 and 5 h 35.
const behind = { lo: 15_960_000, hi: 20_100_000, age: 16_721_000 };
const age = duration(16_721_000);

const node = (x: object) => ({ id: 'g', lag: 125_469, rate: 25.93, ...x }) as never;

test('the words of a delay are one duration, the age', () => {
  assert.equal(behindWords(behind), age);
  assert.equal(behindWords({ lo: 60_000, age: 120_000, open: true }), `plus de ${duration(120_000)}`);
  assert.equal(behindWords({ lo: 0, hi: 0, age: 0 }), 'à jour');
});

test('the value beside a group node is the age, and an unknown age is not up to date', () => {
  assert.equal(lagValue('time', node({ behind })).text, age);
  assert.equal(lagValue('time', node({ delay: 16_721 })).text, age);
  assert.equal(lagValue('time', node({})).text, '—');
  assert.equal(lagValue('time', node({})).none, true);
  assert.equal(lagValue('time', node({ lag: undefined })).text, '—');
  assert.equal(lagValue('time', node({ lag: 0 })).text, 'à jour');
});
