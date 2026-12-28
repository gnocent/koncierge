import assert from 'node:assert/strict';
import { test } from 'node:test';
import { luParam, readAddress, translate, pastPane } from '../src/pages/moves/address.ts';

const q = (s: string) => new URLSearchParams(s);

test('without parameters: the running job, drawn', () => {
  assert.deepEqual(readAddress(q('')), { axis: 'running', view: 'draw', job: null, lu: null, state: null, error: null, offset: 0 });
});

test('the axis, the view, the job and what the table filters', () => {
  const a = readAddress(q('by=past&view=time&job=4&state=failed&error=kafka:X: y&offset=50'));
  assert.deepEqual([a.axis, a.view, a.job, a.state, a.error, a.offset], ['past', 'time', 4, 'failed', 'kafka:X: y', 50]);
  assert.equal(readAddress(q('view=flow&job=x&offset=-1')).view, 'draw');
  assert.equal(readAddress(q('job=x')).job, null);
  assert.equal(readAddress(q('offset=-1')).offset, 0);
});

test('what is read: a broker, a machine, a partition', () => {
  for (const [s, lu] of [
    ['broker:7', { kind: 'broker', id: 7 }],
    ['machine:kafka-b.lan', { kind: 'machine', host: 'kafka-b.lan' }],
    ['part:orders.v1/12', { kind: 'part', topic: 'orders.v1', partition: 12 }],
  ] as const) {
    assert.deepEqual(readAddress(q(`lu=${s}`)).lu, lu);
    assert.equal(luParam(lu), s);
  }
  for (const s of ['broker:x', 'part:orders', 'machine:', 'topic:a']) assert.equal(readAddress(q(`lu=${s}`)).lu, null, s);
  assert.equal(luParam(null), null);
});

test('the old addresses are translated', () => {
  assert.equal(translate(q('')), null);
  assert.equal(translate(q('view=table&job=3&at=1&win=24h')), null);
  assert.deepEqual(translate(q('view=list')), { view: 'table' });
  assert.deepEqual(translate(q('view=flow')), { view: null });
  assert.deepEqual(translate(q('as=table')), { as: null, by: 'past', view: 'table' });
  assert.deepEqual(translate(q('as=timeline')), { as: null });
  assert.deepEqual(translate(q('brokers=table')), { brokers: null, view: 'table' });
  assert.deepEqual(translate(q('brokers=map&layer=copy')), { brokers: null, layer: null });
  assert.deepEqual(translate(q('brokers=table&view=time')), { brokers: null });
});

test('the past axis lists the jobs; only an opened one has its drawing and the table of its partitions', () => {
  assert.equal(pastPane('draw', false), 'time');
  assert.equal(pastPane('table', false), 'table');
  assert.equal(pastPane('draw', true), 'job');
  assert.equal(pastPane('table', true), 'job');
  assert.equal(pastPane('time', true), 'time');
});
