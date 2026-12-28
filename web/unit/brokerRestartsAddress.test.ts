// The address of the tab Restarts of a broker: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { luParam, parseLu, readAddress, unitOf } from '../src/pages/broker/restarts/address.ts';

const read = (s: string) => readAddress(new URLSearchParams(s));

test('the broker and the drawing by default; unknown values are ignored', () => {
  assert.deepEqual(read(''), { by: 'broker', view: 'draw', lu: null });
  assert.deepEqual(read('by=cluster&as=x&lu=run:a'), { by: 'broker', view: 'draw', lu: null });
  assert.deepEqual(read('by=rack&as=table&lu=broker:0'), { by: 'rack', view: 'table', lu: { kind: 'broker', id: 0 } });
  assert.equal(luParam(parseLu('run:42')), 'run:42');
});

test('a unit is asked only when it is known', () => {
  assert.deepEqual(unitOf('broker', { id: 0 }), { broker: '0' });
  assert.deepEqual(unitOf('machine', { id: 1, machine: 'm' }), { machine: 'm' });
  assert.equal(unitOf('rack', { id: 1, rack: '' }), null);
});
