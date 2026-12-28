// The condition of the restart rule of a consumer group reads as a count per hour: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { prefs } = await import(PREFS);
const { condition } = await import('../src/pages/group/settings/say.ts');

const rule = (state: string, threshold: number) => ({ kind: 'group_rebalancing', state, true: false, since: null, measure: { type: 'rebalances', threshold } }) as never;

test('the restart rule says its threshold per hour, in the plural form of its number', () => {
  assert.equal(condition(rule('watching', 5)), 'sonne à 5 redémarrages par heure');
  assert.equal(condition(rule('watching', 1)), 'sonne à 1 redémarrage par heure');
  assert.equal(condition(rule('off', 5)), 'muette à 5 redémarrages par heure');
});

test('the same in English', () => {
  prefs.lang = 'en';
  assert.equal(condition(rule('watching', 5)), 'rings at 5 restarts per hour');
  assert.equal(condition(rule('watching', 1)), 'rings at 1 restart per hour');
  assert.equal(condition(rule('off', 5)), 'silent at 5 restarts per hour');
  prefs.lang = 'fr';
});
