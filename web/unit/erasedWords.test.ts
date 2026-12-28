// The verdict of a group the retention caught says how many messages were erased, when the server tells it: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
// The modules of the application import without an extension, and read the preferences of the browser.
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { prefs } = await import(PREFS);
const { proofText } = await import('../src/lib/verdict.ts');

const say = (lost?: number) => proofText({ code: 'retention_lost', values: { topic: 'orders', topics: 1, lost }, text: '' } as never, 0).replace(/\s/g, ' ');
const BARE = 'Sur orders, la position est avant le début du journal : la rétention a supprimé des messages que le consumer group n’avait pas lus.';

test('the number of erased messages is said when served, and the sentence stands without it', () => {
  assert.equal(say(), BARE);
  assert.equal(say(758378), `${BARE} 758 378 messages effacés avant d’être lus.`);
  assert.equal(say(1), `${BARE} 1 message effacé avant d’être lu.`);
});

test('the same in English', () => {
  prefs.lang = 'en';
  assert.match(say(758378), / 758.378 messages deleted before they were read\.$/);
  assert.match(say(1), / 1 message deleted before it was read\.$/);
  prefs.lang = 'fr';
});
