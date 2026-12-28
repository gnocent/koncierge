// What is said of the last write of a topic, and when an age alone does not say it: `npm run test:unit`.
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
const { lastWriteOdd } = await import('../src/lib/lastWrite.ts');

const NOW = Date.UTC(2026, 11, 24, 12);

test('an age says all of a write that was seen, however old', () => {
  assert.equal(lastWriteOdd({ last_write: NOW - 1000 }), false);
  assert.equal(lastWriteOdd({ last_write: NOW - 9 * 86_400_000 }), false);
});

test('open, unknown, never, or a date carried by the messages: there is more to say', () => {
  assert.equal(lastWriteOdd({ last_write: NOW - 1000, last_write_open: true }), true);
  assert.equal(lastWriteOdd({}), true);
  assert.equal(lastWriteOdd({ never_written: true }), true);
  assert.equal(lastWriteOdd({ last_write: NOW - 1000, newest: { at: NOW - 5000, clock: 'CreateTime' } }), true);
  // A mark that is still to come says nothing yet.
  assert.equal(lastWriteOdd({ last_write: NOW - 1000, newest: {} }), false);
});
