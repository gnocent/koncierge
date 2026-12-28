import assert from 'node:assert/strict';
import { test } from 'node:test';
import { openParam, readAddress, translate } from '../src/pages/compare/address.ts';

const q = (s: string) => new URLSearchParams(s);

test('without parameters: by broker, drawn, the dates left to the screen', () => {
  assert.deepEqual(readAddress(q('')), { axis: 'broker', view: 'draw', from: null, to: null, open: null });
});

test('the dates, the axis and the view', () => {
  const a = readAddress(q('from=10&to=20&by=topic&view=table'));
  assert.deepEqual([a.from, a.to, a.axis, a.view], [10, 20, 'topic', 'table']);
  assert.equal(readAddress(q('at=30')).to, 30);
  assert.equal(readAddress(q('from=x')).from, null);
});

test('what is open', () => {
  for (const [s, open] of [
    ['b7', { kind: 'broker', id: 7 }],
    ['mkafka-b.lan', { kind: 'machine', host: 'kafka-b.lan' }],
    ['topics', { kind: 'topics' }],
    ['groups', { kind: 'groups' }],
  ] as const) {
    assert.deepEqual(readAddress(q(`open=${s}`)).open, open);
    assert.equal(openParam(open), s);
  }
  assert.equal(readAddress(q('open=m')).open, null);
  assert.equal(openParam(null), null);
});

test('the two old drawings are now one', () => {
  for (const v of ['racks', 'flux']) assert.deepEqual(translate(q(`view=${v}`)), { view: null });
  assert.equal(translate(q('view=table&open=b1')), null);
});
