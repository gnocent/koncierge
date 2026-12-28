// The values a form changes, against the saved ones: an element of a list is followed by its name, not by its place. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { changedValues, savedAt } from '../src/pages/settings/values.ts';

const before = [{ id: 'a', actions: { enabled: true, approval: ['topics'] } }, { id: 'b', max: 1000 }];
const after = [{ id: 'b', max: 500 }, { id: 'c' }];

test('what changes, element by element', () => {
  assert.deepEqual(changedValues(before, after), [
    { item: 'b', key: 'max', was: '1000', now: '500' },
    { item: 'c', key: '', now: '' },
    { item: 'a', key: '', was: '' },
  ]);
  assert.deepEqual(changedValues({ x: ['t'] }, { x: ['t', 'o'] }), [{ item: undefined, key: 'x', was: 't', now: 't, o' }]);
  assert.deepEqual(changedValues(before, before), []);
});

test('the saved value of a field, its element found by name', () => {
  assert.deepEqual(savedAt(before, after, '[0].max'), { was: '1000' });
  assert.equal(savedAt(before, before, '[0].actions.enabled'), null);
  assert.equal(savedAt(before, after, '[1].max'), null);
});

test('an element added to a list that has some already is said added, under its own names', () => {
  const was = [{ name: 'c1', connect: [{ name: 'sink', url: 'a' }] }];
  const now = [{ name: 'c1', connect: [{ name: 'sink', url: 'b' }, { name: 'source', url: 'c' }] }];
  assert.deepEqual(changedValues(was, now), [
    { item: 'c1 · sink', key: 'url', was: 'a', now: 'b' },
    { item: 'c1 · source', key: '', now: '' },
  ]);
  assert.deepEqual(changedValues(now, was).at(-1), { item: 'c1 · source', key: '', was: '' });
});

test('a change of order is not worked out here: the server says it', () => {
  const was = { rules: [{ name: 'a' }, { name: 'b', method: 'x' }, { name: 'c' }] };
  const now = { rules: [{ name: 'b', method: 'y' }, { name: 'a' }, { name: 'd' }] };
  assert.deepEqual(changedValues(was, now), [
    { item: 'b', key: 'method', was: 'x', now: 'y' },
    { item: 'd', key: '', now: '' },
    { item: 'c', key: '', was: '' },
  ]);
  assert.deepEqual(changedValues([{ name: 'x' }, { name: 'y' }], [{ name: 'y' }, { name: 'x' }]), []);
});
