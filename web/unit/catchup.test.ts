// The short base of a catch-up: `npm run test:unit`.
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
const { catchView } = await import('../src/lib/catchup.ts');

test('a group of several topics that keeps pace says the speeds of the whole group, not those of one topic left unnamed', () => {
  const c = { state: 'keeping_pace', topic: 'orders', read: 500, produced: 480, topic_read: 120, topic_produced: 118 } as never;
  const v = catchView(c, { seconds: 300 } as never)!;
  assert.match(v.baseShort, /500/);
  assert.doesNotMatch(v.baseShort, /\b120\b|\b118\b/);
});
