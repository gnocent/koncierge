// What the address of the Events screen says, and the older ones: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { choose, readAddress, translate } from '../src/pages/events/address.ts';

const q = (s: string) => new URLSearchParams(s);

test('older addresses', () => {
  assert.deepEqual(translate(q('as=list')), { as: 'table' });
  assert.deepEqual(translate(q('level=warn')), { level: undefined, sev: 'severe,warn' });
  assert.deepEqual(translate(q('level=severe&kind=brokers')), { level: undefined, sev: 'severe' });
  assert.deepEqual(translate(q('level=warn&sev=info')), { level: undefined });
  assert.deepEqual(translate(q('level=nope')), { level: undefined });
  assert.equal(translate(q('as=table&sev=severe&win=1h&at=5')), undefined);
});

test('what an address says', () => {
  assert.deepEqual(readAddress(q('')), { view: 'drawing', moment: undefined, chosen: undefined, sev: [], kinds: [], q: '', subject: '' });
  const a = readAddress(q('as=table&moment=5000&ev=5:broker_left:exact&sev=severe,nope,expected&kind=brokers,acl&q=pay&subject=3'));
  assert.deepEqual(a, { view: 'table', moment: 5000, chosen: 'event:5:broker_left:exact', sev: ['severe', 'expected'], kinds: ['brokers', 'acl'], q: 'pay', subject: '3' });
  assert.equal(readAddress(q('sel=operation:d3')).chosen, 'operation:d3');
  assert.equal(readAddress(q('sel=other:1')).chosen, undefined);
});

test('one choice only in the address', () => {
  assert.deepEqual(choose('event:5:broker_left'), { ev: '5:broker_left', sel: undefined });
  assert.deepEqual(choose('alert:12'), { ev: undefined, sel: 'alert:12' });
  assert.deepEqual(choose(null), { ev: undefined, sel: undefined });
});

test('the table asks for the levels shown, expected among them', async () => {
  const { groupQuery } = await import('../src/pages/events/address.ts');
  const q = groupQuery({ kinds: [], sev: ['expected'] }, () => [], '', '');
  assert.equal(q.sev, 'expected');
  assert.equal('severities' in q, false);
});
