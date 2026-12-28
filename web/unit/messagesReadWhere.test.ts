import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { MessagePage } from '../src/lib/api/messages';

const STUBS: Record<string, string> = {
  'prefs.svelte': "export const prefs = { lang: 'fr', zone: 'utc' };",
  'router.svelte': 'export const router = {};',
};
// The modules of the application import without an extension, and read the preferences and the address of the browser.
registerHooks({
  resolve: (specifier, context, next) => {
    const stub = Object.keys(STUBS).find((s) => specifier.endsWith(`/${s}`));
    if (stub) return { url: `data:text/javascript,${encodeURIComponent(STUBS[stub])}`, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { fromParams, toParams } = await import('../src/lib/messages/where.ts');
const { add, aim, chipsOf, drop, groupsOf, patchOf, put, saysSame, short, GROUPED } = await import('../src/pages/messages/read/where.ts');

const message = (cells: Record<string, string>, masked?: string) => ({
  partition: 0,
  offset: 0,
  timestamp: 0,
  key: { text: 'k' },
  value: { text: '{}' },
  cells: Object.fromEntries(Object.entries(cells).map(([k, text]) => [k, { kind: 'string', text, count: 0 }])),
  ...(masked ? { masked: [{ path: `value.${masked}`, rule: 'emails', category: 'email' }] } : {}),
});
const page = (items: object[]) => ({ items }) as unknown as MessagePage;

test('the blocks go to the address and come back', () => {
  let s = aim({ and: [], or: [] }, { group: 'and', i: 0 }, 'key');
  s.blocks = put(s.blocks, s.sel, { ...s.blocks.and[0], op: 'eq', value: 'k-266' });
  const more = add(s.blocks, 'or');
  const blocks = put(more.blocks, more.sel, { ...more.blocks.or[0], on: 'field', op: 'gt', name: 'total.amount', value: '100' });
  const patch = patchOf(blocks);
  assert.equal(patch.wait, 1);
  assert.equal(patch.key, null);
  const said = { key: '', value: '', header: '', field: '', decoded: '', where: String(patch.where) };
  assert.ok(saysSame(blocks, said));
  assert.deepEqual(toParams(fromParams(said)), said);
  assert.equal(drop(blocks, more.sel).or.length, 0);
});

test('a line being typed is left out of the address', () => {
  const s = aim({ and: [], or: [] }, { group: 'and', i: 0 }, 'field', 'status');
  assert.equal(patchOf(s.blocks).field, null);
  assert.equal(patchOf(s.blocks).where, null);
});

test('a masked field is filterable and says no value', () => {
  const chips = chipsOf(page([message({ email: 'a•••', country: 'FR' }, 'email'), message({ email: 'b•••' }, 'email')]));
  assert.deepEqual(chips[0], { name: 'email', masked: true });
  assert.deepEqual(chips[1], { name: 'country', masked: false, top: 'FR', partial: { n: 1, of: 2 } });
  assert.equal(aim({ and: [], or: [] }, { group: 'and', i: 0 }, 'field', 'email').blocks.and[0].name, 'email');
});

test('300 fields are chosen by their prefix', () => {
  const cells = Object.fromEntries(Array.from({ length: 300 }, (_, i) => [`g${i % 6}.f${i}`, 'x']));
  const chips = chipsOf(page([message(cells)]));
  assert.ok(chips.length === 300 && chips.length > GROUPED);
  assert.equal(groupsOf(chips).length, 6);
});

test('the sentence says a condition in few words', () => {
  assert.equal(short({ on: 'key', op: 'eq', name: '', value: 'k-266', unit: 'KiB' }), 'clé est k-266');
  assert.equal(short({ on: 'field', op: 'absent', name: 'status', value: '', unit: 'KiB' }), 'status absent');
});
