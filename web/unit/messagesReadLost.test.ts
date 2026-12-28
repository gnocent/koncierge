// What the new reader gives back of the old one: a silent registry, a long key, the detail of the cost. `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Message } from '../src/lib/api/messages.ts';

const STUBS: Record<string, string> = {
  'prefs.svelte': "export const prefs = { lang: 'fr', zone: 'utc' };",
  'router.svelte': 'export const router = {};',
};
registerHooks({
  resolve: (specifier, context, next) => {
    const stub = Object.keys(STUBS).find((s) => specifier.endsWith(`/${s}`));
    if (stub) return { url: `data:text/javascript,${encodeURIComponent(STUBS[stub])}`, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { silentOf } = await import('../src/pages/messages/read/silent.ts');
const { cutKey } = await import('../src/pages/messages/read/rows.ts');
const { costDetail } = await import('../src/pages/messages/read/ask.ts');

test('a silent registry counts its messages and names their schemas once', () => {
  const m = (schema_id: number, why?: string) => ({ schema_id, value: { undecoded_why: why } }) as unknown as Message;
  assert.deepEqual(silentOf([m(7, 'registry'), m(3, 'registry'), m(7, 'registry'), m(9, 'message'), m(1)]), { n: 3, ids: [3, 7] });
});

test('a long key keeps its two ends and its length, a short one is left alone', () => {
  assert.equal(cutKey('k'.repeat(40)), null);
  assert.deepEqual(cutKey(`${'a'.repeat(40)}-the-end`), { head: 'a'.repeat(40), tail: '-the-end', chars: 48 });
});

test('the cost says its volume, its rate and what estimates it; an unknown volume is not zero', () => {
  const e = { mode: 'last' as const, partitions: 3, brokers: 2, held: 9, messages: 500, rate: 50, duration_ms: 5000, filtered: false, notes: ['mean_unknown' as const] };
  const told = costDetail(e, false)!;
  assert.match(told, /Sur le réseau : inconnu/);
  assert.match(told, /Lus par seconde : ≈ 50/);
  assert.match(told, /3 sur 2 brokers/);
  assert.match(told, /taille moyenne d’un message est inconnue/);
  assert.equal(costDetail(null, false), undefined);
});
