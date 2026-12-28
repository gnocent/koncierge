// The address of a reading of a subset of the partitions (`5,8-15`): how it is written, and that « Suivant » and a restated reading keep it.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { ReadRequest } from '../src/lib/messages/reader.svelte.ts';

const ROUTER = 'data:text/javascript,export const router = { sets: [], set(q) { this.sets.push(q); } };';
registerHooks({
  resolve: (specifier, context, next) => (specifier.endsWith('/router.svelte') ? { url: ROUTER, shortCircuit: true } : next(specifier, context)),
});
const { router } = (await import(ROUTER)) as { router: { sets: Record<string, unknown>[] } };
const { addressOfRequest, goOnAll, partsOf, readsOnOpen, restate } = await import('../src/lib/messages/address.ts');

test('a subset is written in order and tight', () => {
  for (const [from, to] of [['5,8-15', '5,8-15'], ['9,8,5', '5,8-9'], ['8-10,5,9-12,13', '5,8-13'], ['3,3', '3-3'], ['0-2147483647', '0-2147483647']]) assert.equal(partsOf(from), to, from);
  for (const bad of [null, '', '5', 'all', '5,', '-3', '8-5', '1-2-3', '1,a', '0-99999999999']) assert.equal(partsOf(bad), undefined, String(bad));
});

const request: ReadRequest = { cluster: 'c', name: 't', partition: 'all', parts: '5,8-15', from: 1000, key: '', value: '', header: '', field: '', decoded: '', limit: 100 };

test('the address of the next page and of a restated reading keeps the subset, and never reads by itself', () => {
  const a = addressOfRequest(request, undefined);
  assert.equal(a.parts, '5,8-15');
  assert.equal(readsOnOpen({ ...a, offset: 3 }), false);
  goOnAll(a, 'next');
  restate(a, { from: 2000 });
  assert.deepEqual(router.sets.map((q) => q.partition), ['5,8-15', '5,8-15']);
  restate({ ...a, parts: undefined }, {});
  assert.equal(router.sets.at(-1)!.partition, 'all');
});
