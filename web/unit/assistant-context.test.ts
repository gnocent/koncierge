// The object of the screen for the assistant panel. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { assistantContext } from '../src/lib/assistant-context.ts';
import { match } from '../src/lib/routes.ts';

const ctx = (path: string) => assistantContext(match(path));

test('one case per type of object', () => {
  assert.deepEqual(ctx('/c/prod'), { type: 'cluster', name: 'prod', cluster: 'prod' });
  assert.deepEqual(ctx('/c/prod/b/3'), { type: 'broker', name: '3', cluster: 'prod' });
  assert.deepEqual(ctx('/c/prod/t/orders'), { type: 'topic', name: 'orders', cluster: 'prod' });
  assert.deepEqual(ctx('/c/prod/g/billing'), { type: 'group', name: 'billing', cluster: 'prod' });
  assert.deepEqual(ctx('/c/prod/rack/dc1'), { type: 'rack', name: 'dc1', cluster: 'prod' });
  assert.deepEqual(ctx('/c/prod/m/host-1'), { type: 'machine', name: 'host-1', cluster: 'prod' });
});

test('the crossing of a group and a topic is the group', () => {
  assert.deepEqual(ctx('/c/prod/g/billing/t/orders'), { type: 'group', name: 'billing', cluster: 'prod' });
});

test('screens without an object give null', () => {
  assert.equal(ctx('/'), null);
  assert.equal(ctx('/settings'), null);
  assert.equal(ctx('/c/prod/alerts'), null);
  assert.equal(ctx('/c/prod/flow'), null);
  assert.equal(ctx('/nowhere/at/all'), null);
});
