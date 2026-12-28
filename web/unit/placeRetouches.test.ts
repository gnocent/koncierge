// What the retouches of the screens of a place say: `npm run test:unit`.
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
const { simSubject } = await import('../src/pages/place/map/sim.ts');
const { fr } = await import('../src/lib/i18n/placeBoard.ts');

const t = (key: string, v: Record<string, string | number> = {}) => (fr as Record<string, string>)[key].replace(/\{(\w+)\}/g, (_, k) => String(v[k]));

test('a stopped rack is called a rack, once', () => {
  assert.equal(simSubject({ scope: 'rack', name: 'par1-a' }, t), 'le rack par1-a');
  assert.equal(simSubject({ scope: 'rack', name: 'rack-a' }, t), 'le rack-a');
  assert.equal(simSubject({ scope: 'machine', name: 'kafka-par1-a' } as never, t), 'kafka-par1-a');
});

test('the column of the topics of a broker agrees with its number, and leaders are spread in the plural', () => {
  assert.deepEqual([fr['pb.floor.lead.one'], fr['pb.floor.lead.other'], fr['pb.tag.spreadLeaders']], ['leader', 'leaders', 'répartis']);
});
