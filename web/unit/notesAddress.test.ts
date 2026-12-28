// The address of the Notes screen: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { luParam, readAddress, translate , readDate } from '../src/pages/notes/address.ts';

const q = (s: string) => new URLSearchParams(s);

test('the screen as it opens', () => {
  assert.deepEqual(readAddress(q('tab=notes')), { axis: 'object', view: 'draw', lu: null, note: null, level: null, told: null, about: '', kw: '' });
});

test('what the address keeps', () => {
  const a = readAddress(q('by=keyword&as=table&lu=gone:a:b&note=12&level=alert&told=stale&about=team:A&kw=pay'));
  assert.deepEqual(a, { axis: 'keyword', view: 'table', lu: { kind: 'gone', name: 'a:b' }, note: 12, level: 'alert', told: 'stale', about: 'team:A', kw: 'pay' });
  assert.equal(luParam(a.lu), 'gone:a:b');
  const bad = readAddress(q('by=x&lu=team:A&note=x&level=y&told=old'));
  assert.deepEqual([bad.axis, bad.lu, bad.note, bad.level, bad.told], ['object', null, null, null, null]);
});

test('the old addresses', () => {
  assert.deepEqual(translate(q('as=keywords')), { as: null, by: 'keyword' });
  assert.deepEqual(translate(q('as=subjects')), { as: null, by: 'subject' });
  assert.deepEqual(translate(q('as=list')), { as: 'table', by: 'subject' });
  assert.equal(translate(q('as=table&note=3')), null);
});

test('the ages of a past date are counted from that date, which the address gives in ms', () => {
  assert.equal(readDate(1_798_065_600_000, 1_798_072_800_000), 1_798_065_600_000);
  assert.equal(readDate(undefined, 1_798_072_800_000), 1_798_072_800_000);
});
