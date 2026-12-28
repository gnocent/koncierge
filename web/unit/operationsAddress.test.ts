// The addresses of the Operations screen, old and new: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { isTable, luParam, originsParam, paneOf, parseLu, parseOrigins, translate } from '../src/pages/operations/address.ts';

const q = (s: string) => new URLSearchParams(s);

test('the old panes lead to In progress, the rest of the address kept', () => {
  assert.equal(translate(q('')), null);
  assert.deepEqual(translate(q('block=follow')), { block: null });
  assert.deepEqual(translate(q('block=declared&op=3&declare=1')), { block: null });
  assert.equal(translate(q('block=history')), null);
  assert.equal(translate(q('block=versions&job=4')), null);
  assert.equal(translate(q('as=table')), null);
});

test('a job, a restart seen and an operation over are read in the history', () => {
  assert.deepEqual(translate(q('job=4')), { block: 'history' });
  assert.deepEqual(translate(q('block=declared&seen=10')), { block: 'history' });
  assert.equal(translate(q('op=3')), null);
  assert.equal(translate(q('op=3'), 'active'), null);
  assert.equal(translate(q('op=3'), 'programmed'), null);
  assert.deepEqual(translate(q('op=3'), 'ended'), { block: 'history' });
  assert.equal(translate(q('block=history&op=3'), 'ended'), null);
});

test('the tab and the view', () => {
  assert.equal(paneOf(q('')), 'follow');
  assert.equal(paneOf(q('block=history')), 'history');
  assert.equal(isTable(q('as=table')), true);
  assert.equal(isTable(q('')), false);
});

test('the line chosen', () => {
  assert.deepEqual(parseLu('broker:3'), { kind: 'broker', id: 3 });
  assert.deepEqual(parseLu('unit:host:a'), { kind: 'unit', name: 'host:a' });
  assert.deepEqual(parseLu('job:12'), { kind: 'job', id: 12 });
  for (const bad of [null, '', 'broker:', 'broker:x', 'rack:1', 'broker']) assert.equal(parseLu(bad), undefined, String(bad));
  assert.equal(luParam({ kind: 'unit', name: 'r1' }), 'unit:r1');
  assert.equal(luParam({ kind: 'job', id: 2 }), 'job:2');
});

test('the origins of the history', () => {
  assert.deepEqual(parseOrigins('seen,declared,x,seen'), ['declared', 'seen']);
  assert.deepEqual(parseOrigins(null), []);
  assert.equal(originsParam(['outside', 'job']), 'job,outside');
  assert.equal(originsParam([]), null);
});
