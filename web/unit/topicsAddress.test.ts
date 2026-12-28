// The address of the Topics screen and the translation of the old ones: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { luParam, readAddress, tableSort, toggleStates, translate } from '../src/pages/topics/address.ts';

const q = (s: string) => new URLSearchParams(s);

test('an empty address: size, drawn, nothing chosen', () => {
  assert.deepEqual(readAddress(q('tab=topics')), { axis: 'size', view: 'draw', lu: null, states: [] });
});

test('the axis, the view, the object and the states are read; unknown values are not', () => {
  assert.deepEqual(readAddress(q('by=lag&as=time&lu=topic:a.b&state=late,nope,offline')), { axis: 'lag', view: 'time', lu: { kind: 'topic', name: 'a.b' }, states: ['offline', 'late'] });
  assert.deepEqual(readAddress(q('by=nope&as=nope&lu=nope')), { axis: 'size', view: 'draw', lu: null, states: [] });
  assert.equal(luParam({ kind: 'family', name: 'x' }), 'family:x');
  assert.equal(luParam(null), null);
});

test('a sort without a view is the table', () => {
  assert.equal(readAddress(q('sort=lag')).view, 'table');
  assert.equal(readAddress(q('sort=lag&as=time')).view, 'time');
  // The filter of the split stays one of the table.
  assert.deepEqual([readAddress(q('as=table&split=under')).view, translate(q('as=table&split=under'))], ['table', null]);
});

test('the retention and the split have no time view, and neither exists in the past', () => {
  assert.equal(readAddress(q('by=split&as=time')).view, 'draw');
  assert.equal(readAddress(q('by=retention&as=time')).view, 'draw');
  assert.equal(readAddress(q('by=split&at=5')).axis, 'size');
  assert.equal(readAddress(q('by=lag&at=5')).axis, 'lag');
});

test('old addresses are translated', () => {
  const t = (s: string) => translate(q(s));
  assert.equal(t('tab=topics&by=read&q=a'), null);
  assert.deepEqual(t('as=map'), { as: null });
  assert.deepEqual(t('as=blocks'), { as: null });
  assert.deepEqual(t('as=split'), { as: null, by: 'split' });
  assert.deepEqual(t('as=time&by=growth'), { as: 'time', by: 'size' });
  assert.deepEqual(t('color=throughput'), { color: null, by: 'produced' });
  assert.deepEqual(t('color=lag'), { color: null, by: 'lag' });
  assert.deepEqual(t('color=retention&unit=bytes'), { color: null, by: 'retention', unit: null });
  assert.deepEqual(t('color=unread'), { color: null, readers: 'none' });
  assert.deepEqual(t('color=under_replicated'), { color: null, state: 'under_replicated' });
  assert.deepEqual(t('color=state'), { color: null });
  // A colour never replaces an axis that the address holds.
  assert.deepEqual(t('by=read&color=lag'), { color: null });
  assert.deepEqual(t('as=split&color=lag'), { as: null, by: 'split', color: null });
});

test('a pill puts its codes on or off together', () => {
  assert.equal(toggleStates([], ['late', 'abandoned']), 'late,abandoned');
  assert.equal(toggleStates(['offline', 'late', 'abandoned'], ['late', 'abandoned']), 'offline');
  assert.equal(toggleStates(['late'], ['late']), null);
  assert.equal(toggleStates(['late'], ['late', 'abandoned']), 'late,abandoned');
});

test('the table sorts on the axis chosen, the lag by the age of the oldest unread', () => {
  assert.deepEqual(tableSort('lag', false), { sort: 'age', down: true });
  assert.deepEqual(tableSort('size', false), { sort: 'bytes', down: true });
  assert.deepEqual(tableSort('size', true), { sort: 'partitions', down: true });
  assert.deepEqual(tableSort('retention', false), { sort: 'kept', down: false });
  assert.deepEqual([tableSort('produced', false).sort, tableSort('read', false).sort], ['rate', 'read']);
});
