// What a reading that found nothing draws: what was judged, what was not, where to go on.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { goOnOf, keyAtOf, nothingOf, unprovenOf } from '../src/pages/messages/read/nothing.ts';

const day = { from: 1000, step: 100, total: [10, 10, 10, 10], produced: 40 };
const page = { scanned: 10, stopped: 'scan' as const, scanned_first: 1100, scanned_last: 1200, from: 0, next: 0 };

test('a reading forward stops at its newest message and leaves what follows unread', () => {
  const n = nothingOf(page, day, { from: 1100 });
  assert.deepEqual(n.judged, [0.25, 0.5]);
  assert.deepEqual(n.unread, [[0.5, 1]]);
  assert.equal(n.stopAt, 1200);
  assert.equal(n.share, 10 / 30);
});

test('the last N are read backwards: what is older was not read', () => {
  const n = nothingOf({ ...page, scanned_first: 1300, scanned_last: 1400 }, day, {});
  assert.deepEqual(n.unread, [[0, 0.75]]);
  assert.equal(n.stopAt, 1300);
});

test('a complete reading leaves nothing hatched and stops nowhere', () => {
  const n = nothingOf({ ...page, stopped: 'end' }, day, { from: 1100 });
  assert.deepEqual(n.unread, []);
  assert.equal(n.stopAt, null);
});

test('without the day, the share is not known', () => {
  const n = nothingOf(page, null, {});
  assert.equal(n.share, null);
  assert.equal(n.judged, null);
});

test('where to go on: the cursor of every partition, or the next offset of one', () => {
  assert.deepEqual(goOnOf({ ...page, cursor: 'abc' }, undefined), { cursor: 'abc' });
  assert.deepEqual(goOnOf({ ...page, next: 42 }, 3), { offset: 42 });
  assert.equal(goOnOf({ ...page, stopped: 'end', next: 42 }, 3), null);
  assert.equal(goOnOf(page, undefined), null);
});

test('the partition of the key is offered only when it is not the one read', () => {
  assert.equal(keyAtOf(17, undefined), 17);
  assert.equal(keyAtOf(17, 17), null);
  assert.equal(keyAtOf(undefined, undefined), null);
});

test('a filter that found nothing proves nothing further on unless what was asked was covered', () => {
  assert.equal(unprovenOf({ stopped: 'scan' }, {}), true);
  assert.equal(unprovenOf({ stopped: 'end' }, {}), false);
  assert.equal(unprovenOf({ stopped: 'end' }, { last: 100 }), true);
});

test('a connection not made yet is asked again from the same place', () => {
  assert.deepEqual(goOnOf({ ...page, stopped: 'connecting' as const }, 2), { offset: 0 });
  assert.equal(goOnOf(page, 2), null);
});
