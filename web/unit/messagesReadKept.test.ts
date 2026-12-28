import assert from 'node:assert/strict';
import test from 'node:test';
import { registerHooks } from 'node:module';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte')) return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { offsetRanges } = await import('../src/pages/messages/read/notes.ts');
const { recentTitle } = await import('../src/pages/messages/topics.ts');

const words = { t: ((k: string) => k) as never, tn: ((k: string) => k) as never, rate: (n: number) => String(n) };

test('the offsets read are said partition by partition', () => {
  assert.deepEqual(offsetRanges([{ partition: 2, offset: 9 }, { partition: 0, offset: 4 }, { partition: 2, offset: 3 }]), [{ partition: 0, first: 4, last: 4 }, { partition: 2, first: 3, last: 9 }]);
  assert.deepEqual(offsetRanges([]), []);
});

test('a recent topic outside the listed ones says when it was last read', () => {
  assert.equal(recentTitle('a', undefined, words), 'a');
  assert.equal(recentTitle('a', undefined, words, '24 déc.'), 'a\nmread.side.readAt');
});
