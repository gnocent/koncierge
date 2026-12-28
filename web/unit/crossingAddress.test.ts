import { test } from 'node:test';
import assert from 'node:assert/strict';
import { crossingAddress } from '../src/lib/crossingAddress.ts';

const at = (query: string) => crossingAddress('orders', new URLSearchParams(query));
const on = { q: 'orders', lu: 'topic:orders' };

test('each former view of a topic has its place on the page of the group', () => {
  for (const q of ['', 'view=tiles', 'view=topics', 'view=time', 'view=topics&sub=treemap', 'view=topics&sub=nope']) assert.deepEqual(at(q), { ...on, view: 'topics' }, q);
  for (const q of ['view=partitions', 'view=topics&sub=messages']) assert.deepEqual(at(q), { ...on, view: 'topics', form: 'table' }, q);
  for (const q of ['view=flow', 'view=topics&sub=flow']) assert.deepEqual(at(q), { ...on, view: 'description' }, q);
  for (const q of ['view=timeline', 'view=history', 'view=nope', 'view=topics&sub=time', 'view=topics&sub=curves', 'view=topics&sub=heatmap']) assert.deepEqual(at(q), on, q);
  for (const q of ['view=retention', 'view=topics&sub=retention']) assert.deepEqual(at(q), { q: 'orders', view: 'topics', sub: 'retention' }, q);
  for (const q of ['view=rebalances', 'view=activity']) assert.deepEqual(at(q), { ...on, view: 'activity' }, q);
  for (const q of ['view=members', 'view=messages']) assert.deepEqual(at(q), { ...on, view: 'members' }, q);
  assert.deepEqual(at('view=access'), { ...on, view: 'access' });
});

test('a member chosen and a jump asked are carried over', () => {
  assert.deepEqual(at('view=members&member=m-1'), { q: 'orders', view: 'topics', form: 'table', lu: 'member:m-1' });
  assert.deepEqual(at('skip=41,133'), { ...on, view: 'topics', skip: 'orders/41,orders/133' });
});

test('the date, the period, the plan and the rebalance are kept, the rest falls', () => {
  assert.deepEqual(at('at=5&win=1h&plan=x&rb=2&view=activity&before=3&by=host'), { ...on, view: 'activity', at: '5', win: '1h', plan: 'x', rb: '2' });
});

test('the zone the assistant points at follows the former address', () => {
  assert.equal(at('view=topics&sub=flow&hl=flow').hl, 'flow');
});
