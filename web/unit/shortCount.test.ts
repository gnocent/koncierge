// Unit tests of the short count of a lag: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { shortCount } from '../src/lib/shortCount.ts';

test('shortCount: a million is M in English as in French', () => {
  assert.equal(shortCount(4_380_000, 'en'), '4.38M');
  assert.match(shortCount(4_380_000, 'fr'), /^4,38\s*M$/);
  assert.equal(shortCount(5_000_000, 'en'), '5M');
});

test('shortCount: thousands and small counts are left as they were', () => {
  assert.equal(shortCount(1_500, 'en'), '1.5k');
  assert.equal(shortCount(42, 'en'), '42');
});
