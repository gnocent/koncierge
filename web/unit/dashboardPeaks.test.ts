// Unit tests of the peaks of the dashboard: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { peakOf, peakRanks, peakSummary, peakTime, type Peak } from '../src/lib/dashboardPeaks.ts';

const at = (col: number): Peak => ({ state: 'peak', col, v: 1 });
const flat: Peak = { state: 'flat' };
const none: Peak = { state: 'none' };

test('the peak of a row: the latest of equal highest slots, holes ignored', () => {
  assert.deepEqual(peakOf([1, 9, 2, 9, 1]), { state: 'peak', col: 3, v: 9 });
  assert.deepEqual(peakOf([null, 0, null, 0, 40, null]), { state: 'peak', col: 4, v: 40 });
});

test('a row within 20 % of its median is flat, one with fewer than two measures has nothing to say', () => {
  assert.deepEqual(peakOf([100, 105, 95, 100]), { state: 'flat' });
  assert.deepEqual(peakOf([100, 100, 119]), { state: 'flat' });
  assert.deepEqual(peakOf([100, 100, 121]), { state: 'peak', col: 2, v: 121 });
  assert.deepEqual(peakOf([0, 0, null]), { state: 'flat' });
  assert.deepEqual(peakOf([null, 7, null]), { state: 'none' });
  assert.deepEqual(peakOf([null, null]), { state: 'none' });
});

test('the rows: earliest peak first, then the flat ones, then those without a measure', () => {
  assert.deepEqual(peakRanks([none, at(12), flat, at(3), at(12), flat]), [5, 1, 3, 0, 2, 4]);
});

test('the sentence: half of the peaks in three slots that follow each other, else their first and last', () => {
  assert.deepEqual(peakSummary([at(18), at(19), at(20), at(19), at(2), flat, none]), { kind: 'around', n: 4, of: 5, col: 19 });
  assert.deepEqual(peakSummary([at(9), at(14), at(22), at(1), at(18)]), { kind: 'spread', from: 1, to: 22 });
  // two peaks apart are not «1 of 2 around»
  assert.deepEqual(peakSummary([at(4), at(15)]), { kind: 'spread', from: 4, to: 15 });
  assert.deepEqual(peakSummary([at(4), flat]), { kind: 'around', n: 1, of: 1, col: 4 });
  assert.equal(peakSummary([flat, none]), undefined);
});

test('the hour of a slot, in the zone asked, the day beyond 24 h', () => {
  const from = Date.UTC(2026, 11, 23, 18, 40) / 1000; // a Wednesday
  assert.equal(peakTime(from, 3600, 0, 24, 'fr', 'UTC'), '19 h');
  assert.equal(peakTime(from, 3600, 0, 24, 'en', 'UTC'), '19:00');
  assert.equal(peakTime(from, 3600, 0, 24, 'fr', 'Europe/Paris'), '20 h');
  assert.equal(peakTime(from, 150, 2, 24, 'fr', 'UTC'), '18:45');
  assert.equal(peakTime(from, 25_200, 0, 24, 'fr', 'UTC'), 'mer. 22 h');
  assert.equal(peakTime(from, 25_200, 1, 24, 'fr', 'UTC'), 'jeu. 5 h');
  assert.match(peakTime(from, 54_000, 0, 24, 'fr', 'UTC'), /^jeu\. 24, 2 h$/);
});
