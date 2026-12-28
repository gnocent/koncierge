// What the right column of Activity says of the delay of a chosen topic: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { GroupTopic } from '../src/lib/api/groups.ts';
import { topicDelay } from '../src/pages/group/activity/detail.ts';

const of = (over: Record<string, unknown>) => topicDelay({ topic: 't', rate: 1, lag: 5, ...over } as unknown as GroupTopic);

test('the age of the oldest unread, in seconds: the figure of the server, else a bound; at least that when open', () => {
  assert.deepEqual(of({ behind: { lo: 1000, hi: 9000, age: 4000 } }).age, { s: 4, open: false });
  assert.deepEqual(of({ behind: { lo: 7000, open: true } }).age, { s: 7, open: true });
  assert.equal(of({}).age, null);
});

test('caught up in so long, or never; nothing when the server does not say', () => {
  assert.deepEqual(of({ catchup: { state: 'eta', eta_ms: 90_000 } }).catch, { in: 90 });
  assert.equal(of({ catchup: { state: 'never' } }).catch, 'never');
  assert.equal(of({ catchup: { state: 'stopped' } }).catch, 'never');
  assert.equal(of({ catchup: { state: 'keeping_pace' } }).catch, 'keeping');
  for (const state of ['up_to_date', 'unknown']) assert.equal(of({ catchup: { state } }).catch, null);
  assert.deepEqual(topicDelay(undefined), { age: null, catch: null });
});
