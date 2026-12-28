// What the address of the Journal says, and the older ones: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { axisOf, choose, offersWeek, readAddress, translate } from '../src/pages/journal/address.ts';

const H = 3_600_000;
const NOW = 1000 * H;
const tr = (s: string) => translate(new URLSearchParams(s), NOW);
const read = (s: string) => readAddress(new URLSearchParams(s));

test('older periods', () => {
  assert.deepEqual(tr('period=24h'), { period: undefined, win: '24h' });
  assert.deepEqual(tr('period=7d&show=reads&object=pay'), { period: undefined, win: '7d' });
  assert.deepEqual(tr('period=30d'), { period: 'all', as: 'table' });
  assert.deepEqual(tr('period=all'), { period: 'all', as: 'table' });
  assert.equal(tr('period=all&as=table'), undefined);
  assert.deepEqual(tr('period=nope'), { period: undefined });
});

test('bounds of an older address', () => {
  const none = { period: undefined, from: undefined, to: undefined };
  assert.deepEqual(tr(`period=other&from=${10 * H}&to=${13 * H}`), { ...none, at: String(13 * H), win: '6h' });
  assert.deepEqual(tr(`period=other&from=${NOW - 2 * 24 * H}`), { ...none, win: '7d' });
  assert.deepEqual(tr(`period=other&to=${13 * H}`), { ...none, at: String(13 * H), period: 'all', as: 'table' });
  assert.deepEqual(tr(`period=other&from=${H}&to=${600 * H}`), { ...none, at: String(600 * H), period: 'all', as: 'table' });
  assert.deepEqual(tr('period=other'), none);
});

test('older view, and nothing to do', () => {
  assert.deepEqual(tr('as=frieze'), { as: undefined });
  assert.equal(tr('as=table&win=7d&at=5&entry=3&from=1&to=2'), undefined);
  // The period of the table is its own filter.
  assert.equal(tr('as=table&period=7d'), undefined);
  assert.equal(tr(`as=table&period=other&from=${H}&to=${2 * H}`), undefined);
});

test('what an address says', () => {
  assert.deepEqual(read(''), { view: 'drawing', by: undefined, chosen: undefined, unbounded: false });
  assert.deepEqual(read('as=table&by=object&entry=c:x1&period=all'), { view: 'table', by: 'object', chosen: 'gesture:c:x1', unbounded: true });
  assert.equal(read('sel=alert:4').chosen, 'alert:4');
  assert.equal(read('sel=gesture:4').chosen, undefined);
});

test('the axis, and one choice only', () => {
  assert.deepEqual([axisOf(undefined, 1), axisOf(undefined, 3), axisOf('actor', 1)], ['object', 'actor', 'actor']);
  assert.deepEqual(choose('gesture:88'), { entry: '88', sel: undefined });
  assert.deepEqual(choose('operation:d3'), { entry: undefined, sel: 'operation:d3' });
  assert.deepEqual(choose(null), { entry: undefined, sel: undefined });
});

test('seven days are not offered to who reads them already', () => {
  assert.deepEqual([offersWeek(24 * H), offersWeek(7 * 24 * H), offersWeek(15 * 24 * H)], [true, false, false]);
});
