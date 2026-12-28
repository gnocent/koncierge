// The address of the Audit of every cluster: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { axisOf, readAddress, translate } from '../src/pages/audit/address.ts';

const NOW = 100 * 86_400_000;
const read = (q: string) => readAddress(new URLSearchParams(q), NOW);

test('a bare address: the last day, drawn, by account unless there is one only', () => {
  assert.deepEqual(read(''), { view: 'drawing', by: undefined, period: '24h', dates: undefined, long: false });
  assert.equal(axisOf(undefined, 3), 'actor');
  assert.equal(axisOf(undefined, 1), 'object');
  assert.equal(axisOf('cluster', 1), 'cluster');
});

test('what the table alone holds', () => {
  for (const q of ['as=table', 'entry=4', 'plan=abc']) assert.equal(read(q).view, 'table', q);
  assert.deepEqual([read('period=all').view, read('period=all').long], ['table', true]);
  assert.equal(read(`period=other&from=${NOW - 40 * 86_400_000}`).view, 'table');
  assert.deepEqual(read(`period=other&from=${NOW - 86_400_000}&to=${NOW}`).dates, { from: NOW - 86_400_000, to: NOW });
});

test('the frieze of an older address is the drawing', () => {
  assert.deepEqual(translate(new URLSearchParams('as=frieze&entry=4')), { as: undefined, entry: undefined });
  assert.equal(translate(new URLSearchParams('as=table')), undefined);
});
