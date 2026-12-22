// Unit tests of the lag in time and of the choice between a time and messages: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { DEFAULT_RETENTION_MS, lagShown } from '../src/lib/lagtime.ts';

const DAY = 24 * 3600 * 1000;

test('lagShown: a time within the retention stays a time', () => {
  assert.deepEqual(lagShown(100, 3600, 2 * DAY), { kind: 'time', seconds: 3600 });
});

test('lagShown: a time beyond the retention becomes the messages', () => {
  assert.deepEqual(lagShown(41_900_000, 272 * 86400, 7 * DAY), { kind: 'messages', lag: 41_900_000 });
});

test('lagShown: unknown retention takes 7 days', () => {
  assert.equal(DEFAULT_RETENTION_MS, 7 * DAY);
  assert.equal(lagShown(1, 6 * 86400, undefined).kind, 'time');
  assert.equal(lagShown(1, 8 * 86400, null).kind, 'messages');
});
