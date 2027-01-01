// Unit tests of the cut of a legend into lines: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { wrapWords } from '../src/lib/wrapWords.ts';

const m = (s: string) => s.length;

test('a short text stays on one line', () => {
  assert.deepEqual(wrapWords('a b c', 20, m), ['a b c']);
});

test('a long text is cut at spaces, each line within the room', () => {
  const lines = wrapWords('one two three four five', 9, m);
  assert.deepEqual(lines, ['one two', 'three', 'four five']);
  for (const l of lines) assert.ok(l.length <= 9);
});

test('a word wider than the room stays alone', () => {
  assert.deepEqual(wrapWords('a verylongword b', 5, m), ['a', 'verylongword', 'b']);
});

test('an empty text has no line', () => {
  assert.deepEqual(wrapWords('  ', 5, m), []);
});

test('a space that does not break keeps a mark with its word', () => {
  assert.deepEqual(wrapWords('aaaa bbbb\u00a0: cc', 9, m), ['aaaa', 'bbbb\u00a0: cc']);
});
