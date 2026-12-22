// Unit tests of the sub-views of the lag of a group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { formOf, LAG_SUBS, lagSubOf, MEMBER_SUBS, memberSubOf } from '../src/lib/groupViews.ts';

const base = { view: 'topics', asked: 'topics', topic: undefined, share: false };

test('the lag has two pages', () => {
  assert.deepEqual([...LAG_SUBS], ['map', 'trajectory']);
});

test('the old values of a consumer group with no topic', () => {
  const cases: [string, string, string | undefined][] = [
    ['map', 'map', undefined],
    ['trajectory', 'trajectory', undefined],
    ['treemap', 'map', undefined],
    ['time', 'map', undefined],
    ['messages', 'map', 'table'],
    ['retention', 'trajectory', undefined],
    ['curves', 'trajectory', undefined],
    ['heatmap', 'trajectory', undefined],
    ['unknown', 'map', undefined],
  ];
  for (const [s, want, form] of cases) {
    const r = lagSubOf({ ...base, sub: s });
    assert.equal(r.sub, s === 'unknown' ? 'map' : want, s);
    assert.equal(r.form, form, s);
  }
});

test('an empty or absent sub reads the map; view=time too', () => {
  assert.deepEqual(lagSubOf({ ...base, sub: '' }), { sub: 'map' });
  assert.deepEqual(lagSubOf({ ...base, sub: null }), { sub: 'map' });
  assert.deepEqual(lagSubOf({ ...base, asked: 'time', sub: null }), { sub: 'map' });
});

test('the other places keep sub as it is', () => {
  assert.deepEqual(lagSubOf({ ...base, view: 'members', asked: 'members', sub: 'time' }), { sub: 'time' });
  assert.deepEqual(lagSubOf({ ...base, topic: 't1', sub: 'time' }), { sub: 'time' });
  assert.deepEqual(lagSubOf({ ...base, share: true, sub: 'treemap' }), { sub: 'treemap' });
});

test('form=table only', () => {
  assert.equal(formOf(new URLSearchParams('form=table')), 'table');
  assert.equal(formOf(new URLSearchParams('form=x')), 'map');
  assert.equal(formOf(new URLSearchParams('')), 'map');
});

const mb = { view: 'members', asked: 'members', share: false, manual: false };

test('the members have two pages', () => {
  assert.deepEqual([...MEMBER_SUBS], ['chain', 'balance']);
});

test('the old values of the members', () => {
  const cases: [string | null, unknown][] = [
    [null, { view: 'members', sub: 'chain' }],
    ['', { view: 'members', sub: 'chain' }],
    ['chain', { view: 'members', sub: 'chain' }],
    ['balance', { view: 'members', sub: 'balance' }],
    ['time', { view: 'members', sub: 'balance' }],
    ['messages', { view: 'members', sub: 'balance' }],
    ['unknown', { view: 'members', sub: 'chain' }],
    ['treemap', { view: 'topics', sub: 'map', by: 'member' }],
    ['machines', { view: 'topics', sub: 'map', by: 'host' }],
  ];
  for (const [s, want] of cases) assert.deepEqual(memberSubOf({ ...mb, sub: s }), want, String(s));
});

test('an old address (asked time or messages) with no sub reads the balance', () => {
  assert.deepEqual(memberSubOf({ ...mb, asked: 'time', sub: null }), { view: 'members', sub: 'balance' });
  assert.deepEqual(memberSubOf({ ...mb, asked: 'messages', sub: null }), { view: 'members', sub: 'balance' });
});

test('share and manual pass as they are', () => {
  assert.deepEqual(memberSubOf({ ...mb, share: true, sub: 'treemap' }), { view: 'members', sub: 'treemap' });
  assert.deepEqual(memberSubOf({ ...mb, manual: true, sub: 'machines' }), { view: 'members', sub: 'machines' });
});

test('applying the members alias twice gives the same result', () => {
  for (const s of ['chain', 'balance', 'time', 'messages', 'x', '']) {
    const one = memberSubOf({ ...mb, asked: 'time', sub: s });
    assert.deepEqual(memberSubOf({ ...mb, asked: 'time', sub: one.sub }), one, s);
  }
  // the folded treemap leaves Membres: its new address is read by the topics, not again here
  assert.equal(memberSubOf({ ...mb, sub: 'treemap' }).view, 'topics');
});
