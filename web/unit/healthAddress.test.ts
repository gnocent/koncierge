// The addresses of the Health tabs (broker, host) and of the History of a broker, old ones included: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import * as health from '../src/pages/health/address.ts';
import * as past from '../src/pages/broker/past/address.ts';

const q = (s: string) => new URLSearchParams(s);

test('what is chosen depends on the subject', () => {
  assert.deepEqual(health.readAddress('broker', q('lu=leaders&view=repl')), { lu: { band: 'leaders' }, view: 'repl' });
  assert.deepEqual(health.readAddress('machine', q('lu=leaders&view=repl')), { lu: null, view: null });
  assert.deepEqual(health.parseLu('machine', 'disk:/data/broker-1'), { disk: '/data/broker-1' });
  assert.equal(health.luParam(health.parseLu('broker', 'disk:/var/kafka')), 'disk:/var/kafka');
  assert.equal(health.parseLu('machine', 'disk'), null);
  assert.equal(health.parseLu('broker', 'disk:'), null);
});

test('the old views of Health', () => {
  assert.deepEqual(health.translate('broker', q('view=disk')), { view: null, lu: 'disk' });
  assert.deepEqual(health.translate('machine', q('view=disk')), { view: null });
  for (const v of ['sat', 'rate']) assert.deepEqual(health.translate('machine', q(`view=${v}`)), { view: 'curves' });
  for (const v of ['view=repl&as=table', 'view=curves', '']) assert.equal(health.translate('broker', q(v)), null);
});

test('the History: the change chosen, the types shown, the neighbours', () => {
  assert.deepEqual(past.readAddress(q('lu=change:stop:42&show=isr,stop,nothing&near=1')), { lu: 'stop:42', show: ['stop', 'isr'], near: true });
  assert.deepEqual(past.readAddress(q('')), { lu: null, show: [...past.TYPES], near: false });
  assert.equal(past.showParam(past.TYPES), null);
  assert.equal(past.showParam(['isr', 'stop']), 'stop,isr');
  assert.deepEqual(past.translate(q('near=near&view=feed')), { near: '1', view: null });
  assert.equal(past.translate(q('near=1')), null);
});
