// The bars of the last 15 days of a shipped rule: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { dayBars } from '../src/pages/alerts/rules/days.ts';

const NOW = Date.UTC(2026, 11, 25, 12);
const DAY = 86_400_000;

test('one bar a day, oldest first, today last, the busiest day at full height', () => {
  const bars = dayBars([0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 4, 6, 8], NOW)!;
  assert.equal(bars.length, 15);
  assert.equal(bars[14].at, NOW);
  assert.equal(bars[0].at, NOW - 14 * DAY);
  assert.deepEqual([bars[14].h, bars[13].h, bars[12].h], [1, 0.75, 0.5]);
});

test('a quiet day has no height, and a day with one alert is never flat', () => {
  const bars = dayBars([0, 1, 100], NOW)!;
  assert.equal(bars[0].h, 0);
  assert.equal(bars[1].h, 0.12);
});

test('nothing to draw under zero alerts, or when the counts were not served', () => {
  assert.equal(dayBars([0, 0, 0], NOW), null);
  assert.equal(dayBars(undefined, NOW), null);
  assert.equal(dayBars([], NOW), null);
});
