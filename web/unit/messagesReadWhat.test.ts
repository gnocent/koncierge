// The panel « what to read » of the reader of messages: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Address } from '../src/lib/messages/address.ts';
import { dateAt, dayOf, formatShut, fromDate, jumpPatch, pick, shapeOf, shutOf, windowOf, windowPatch } from '../src/pages/messages/read/what.ts';

const addr = (more: Partial<Address> = {}) => ({ partition: undefined, everyPart: false, tail: false, ...more }) as Address;
const day = dayOf({ from: 1000, step: 1, data_from: 3000, items: [{ partition: 0, produced: [0, 0, 5, 7] }, { partition: 1, produced: [0, 0, 1, 1] }] });

test('the ways that are off say why', () => {
  assert.equal(shutOf('offset', addr(), 24), 'onePartition');
  assert.equal(shutOf('offset', addr({ partition: 3 }), 24), null);
  assert.equal(shutOf('last', addr(), 1001), 'tooMany');
  assert.equal(shutOf('last', addr({ partition: 3 }), 1001), null);
  assert.equal(shutOf('tail', addr({ parts: '1-2' }), 24), 'subset');
});

test('a collection hole is not zero: nothing is drawn there and a click there fills nothing', () => {
  assert.deepEqual(day.total, [null, null, 6, 8]);
  assert.equal(day.produced, 14);
  assert.equal(dateAt(day, 10, 400), null);
  assert.equal(dateAt(day, 300, 400), 4000);
  const shape = shapeOf(day, 400, 100);
  assert.equal(shape.length, 1);
  assert.deepEqual(shape.holes, [[0, 200]]);
});

test('every choice waits for « Lire »', () => {
  assert.equal(fromDate(4000.4).from, 4000);
  for (const p of [fromDate(1), pick('last'), pick('date'), pick('offset', 10), pick('tail'), jumpPatch({ kind: 'span', span: '-PT15M' })!]) assert.equal(p.wait, 1);
  assert.equal(pick('offset', 10).around, 9);
  assert.equal(jumpPatch({ kind: 'ask', offset: 1 }), null);
});

test('the windows fill both bounds, on the clock asked', () => {
  const now = Date.UTC(2026, 2, 10, 12, 30, 0, 500);
  assert.deepEqual(windowOf('hour', now, true), [Date.UTC(2026, 2, 10, 11, 30), Date.UTC(2026, 2, 10, 12, 30)]);
  assert.deepEqual(windowOf('today', now, true), [Date.UTC(2026, 2, 10), Date.UTC(2026, 2, 11)]);
  assert.deepEqual(windowOf('yesterday', now, true), [Date.UTC(2026, 2, 9), Date.UTC(2026, 2, 10)]);
  assert.deepEqual(windowOf('yesterday', now, false), [new Date(2026, 2, 9).getTime(), new Date(2026, 2, 10).getTime()]);
  assert.equal(windowPatch(1, 2).wait, 1);
});

test('at a past date the follow is shut', () => {
  assert.equal(shutOf('tail', addr(), 24, true), 'past');
  assert.equal(shutOf('date', addr(), 24, true), null);
});

test('a masked account is told of the forced decodings before reading', () => {
  assert.equal(formatShut('kafka', true, false), 'kafkaMasked');
  assert.equal(formatShut('text', true, false), null);
  assert.equal(formatShut('text', false, true), 'masked');
  assert.equal(formatShut('auto', true, true), null);
});
