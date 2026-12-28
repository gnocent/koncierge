// Unit tests of the column of boxes and of the columns hidden by default: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { foldOf, leaving, onScreen, pickOne, pickShown, pickState } from '../src/lib/tablePick.ts';

test('the box of the head says nothing, a part or all of the rows shown', () => {
  assert.equal(pickState([], ['a', 'b']), 'none');
  assert.equal(pickState(['a'], ['a', 'b']), 'some');
  assert.equal(pickState(['a', 'b', 'z'], ['a', 'b']), 'all');
  assert.equal(pickState(['z'], ['a']), 'none');
  assert.equal(pickState(['z'], []), 'none');
});

test('the box of the head acts on the rows shown only', () => {
  assert.deepEqual(pickShown(['z', 'a'], ['a', 'b']), ['z', 'a', 'b']);
  assert.deepEqual(pickShown(['z', 'a', 'b'], ['a', 'b']), ['z']);
});

test('one box adds or removes its key', () => {
  assert.deepEqual(pickOne(['a'], 'b', true), ['a', 'b']);
  assert.deepEqual(pickOne(['a', 'b'], 'a', false), ['b']);
});

test('a column hidden by default stays hidden until the person ticks it', () => {
  assert.equal(foldOf('always', undefined), 'always');
  assert.equal(foldOf('always', true), undefined);
  assert.equal(foldOf(true, undefined), true);
});

test('the columns leave by how they fold, the last first; the name and what is hidden until asked for do not', () => {
  assert.deepEqual(leaving([{ id: 'name', fold: undefined }, { id: 'a', fold: true }, { id: 'b', fold: 'wide' }, { id: 'c', fold: 'panel' }, { id: 'd', fold: 'always' }, { id: 'e', fold: true }, { id: 'f', fold: 'wide' }]), ['f', 'b', 'c', 'e', 'a']);
  assert.deepEqual(leaving([{ id: 'name', fold: undefined }]), []);
});

test('the column the rows are sorted on never folds, by its key or by its second one', () => {
  const columns = [{ id: 'name', fold: undefined }, { id: 'a', fold: true, sort: 'retention' }, { id: 'b', fold: 'panel', sort: 'messages', alt: { sort: 'bytes' } }, { id: 'c', fold: true }] as const;
  assert.deepEqual(leaving(columns, 'retention'), ['b', 'c']);
  assert.deepEqual(leaving(columns, 'bytes'), ['c', 'a']);
  assert.deepEqual(leaving(columns, 'name'), ['b', 'c', 'a']);
});

test('the box of a column says whether it is on the screen', () => {
  assert.equal(onScreen(true, undefined, false), true);
  assert.equal(onScreen(true, undefined, true), false);
  assert.equal(onScreen(undefined, true, false), true);
  assert.equal(onScreen(true, false, false), false);
  assert.equal(onScreen('always', undefined, false), false);
});

test('on a phone every column but the name, the state and those asked for may leave, the folding ones first', () => {
  const cols = [{ id: 'name' }, { id: 'state' }, { id: 'level' }, { id: 'size', sort: 'size' }, { id: 'team' }, { id: 'kept', asked: true }, { id: 'read' }].map((c) => ({ fold: undefined, ...c, ...(c.id === 'team' ? { fold: true as const } : {}) }));
  assert.deepEqual(leaving(cols, 'size'), ['team']);
  assert.deepEqual(leaving(cols, 'size', true), ['team', 'read', 'level']);
});
