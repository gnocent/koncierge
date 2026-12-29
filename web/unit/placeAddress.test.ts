// Unit tests of the address of the physical view: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { addressPatch, letGo, readAddress, type BoardScreen } from '../src/pages/place/board/address.ts';

const read = (query: string, screen: BoardScreen = 'map') => readAddress(new URLSearchParams(query), screen);

test('an empty address is the drawing of the rate, in bytes', () => {
  assert.deepEqual(read(''), { by: 'flow', as: 'drawing', lu: null, unit: 'bytes', q: '', all: false });
});

test('the old parameters open what they showed', () => {
  assert.equal(read('layer=disk').by, 'disk');
  assert.equal(read('map=flow&layer=disk').by, 'exchanges');
  assert.equal(read('map=table').as, 'table');
  assert.deepEqual(['replicas', 'leaders', 'disk', 'growth', 'cpu', 'ram', 'produced', 'read'].map((m) => read(`map=evolution&measure=${m}`).by), ['leaders', 'leaders', 'disk', 'disk', 'load', 'load', 'flow', 'flow']);
  assert.equal(read('map=evolution').as, 'time');
  assert.equal(read('measure=disk').by, 'flow');
  assert.deepEqual(read('b=3').lu, { kind: 'broker', name: '3' });
  assert.equal(read('unit=bytes').unit, 'bytes');
});

test('the new parameters win over the old ones', () => {
  const a = read('by=load&layer=disk&as=table&map=evolution&lu=rack:par1-a&b=3');
  assert.deepEqual([a.by, a.as, a.lu], ['load', 'table', { kind: 'rack', name: 'par1-a' }]);
});

test('what a screen does not have is not read', () => {
  assert.equal(read('by=exchanges', 'rack').by, 'flow');
  assert.equal(read('as=time&map=table', 'machine').as, 'drawing');
  assert.equal(read('lu=topic:a', 'map').lu, null);
  assert.deepEqual(read('lu=topic:a:b', 'rack').lu, { kind: 'topic', name: 'a:b' });
  assert.equal(read('lu=broker:x').lu, null);
  assert.equal(read('by=nothing&layer=nothing').by, 'flow');
});

test('a state written is read back, without the old parameters', () => {
  const a = read('by=leaders&as=time&lu=machine:m1&unit=msgs&q=par&all=topics');
  const patch = addressPatch(a);
  assert.deepEqual([patch.layer, patch.map, patch.measure, patch.b], [null, null, null, null]);
  assert.deepEqual(read(new URLSearchParams(Object.entries(patch).filter(([, v]) => v !== null) as [string, string][]).toString()), a);
  assert.ok(Object.values(addressPatch(read(''))).every((v) => v === null));
});

test('Escape takes off the thing chosen, then the family, before it leaves the place', () => {
  const q = (s: string) => new URLSearchParams(s);
  assert.deepEqual(letGo(q('pane=activity&family=f&lu=topic:x')), { lu: null });
  assert.deepEqual(letGo(q('pane=activity&family=f')), { family: null, q: null });
  assert.equal(letGo(q('pane=activity')), null);
});

test('the axis of the requests is the axis of the writes: its old addresses lead to it', () => {
  assert.equal(read('by=requests').by, 'write');
  assert.equal(read('layer=requests').by, 'write');
  assert.equal(read('by=write').by, 'write');
  assert.equal(addressPatch(read('by=requests')).by, 'write');
});
