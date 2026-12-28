// The day a disk is full, the same in Health and in Activity: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { fullDaysLeft, fullFirst } from '../src/lib/diskFull.ts';

test('the one date the server serves, none picked between the last day and the week', () => {
  const both = { full_on: 5, full_at: 9, full_at_day: 5 };
  assert.equal(fullFirst(both), 5);
  const week = { full_at: 9 };
  assert.equal(fullFirst(week as { full_on?: number }), undefined);
  assert.equal(fullFirst({}), undefined);
  assert.equal(fullFirst(undefined), undefined);
});

test('the days left run from the reading, never below 0', () => {
  const day = 86_400_000;
  assert.equal(fullDaysLeft({ full_on: 3 * day }, day), 2);
  assert.equal(fullDaysLeft({ full_on: day }, 3 * day), 0);
  assert.equal(fullDaysLeft({}, day), undefined);
});
