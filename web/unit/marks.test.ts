// A mark that goes on is placed at its start: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { marksIn, startOf, type Mark } from '../src/lib/marks.ts';

const mark = (key: string, over: Partial<Mark>): Mark => ({ key, kind: 'alert', source: 'episode', type: '', at: 1000, from: 0, ongoing: false, ...over }) as Mark;

test('an alert that goes on is placed at its start, not at the reading', () => {
  assert.equal(startOf(mark('a', { from: 200, ongoing: true })), 200);
  assert.equal(startOf(mark('a', { from: 0, ongoing: true })), 1000);
  assert.equal(startOf(mark('a', { from: 200 })), 1000);
  assert.equal(marksIn([mark('a', { from: 200, ongoing: true })], 0, 500).length, 1);
});
