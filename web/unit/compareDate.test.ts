// Unit tests of the comparison with an older date: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

registerHooks({ resolve: (id, context, next) => next(/^\.{1,2}\//.test(id) && !/\.\w+$/.test(id) ? `${id}.ts` : id, context) });
const { SLICE_MS, again, dateOf, datedOf, sliceOf } = await import('../src/lib/compareDate.ts');

const recent = sliceOf(Date.UTC(2026, 11, 23, 16, 2));
const HOUR = 3_600_000;

test('the block of an older date, to a slice', () => {
  assert.equal(datedOf(undefined, recent), 'none');
  assert.deepEqual([1, 24, 168].map((h) => datedOf(recent - h * HOUR, recent)), ['1h', '1d', '1w']);
  assert.deepEqual([SLICE_MS, SLICE_MS + 1].map((d) => datedOf(recent - HOUR - d, recent)), ['1h', 'other']);
});

test('what a block writes; the free date is said by no block', () => {
  assert.equal(dateOf('none', recent), undefined);
  assert.equal(dateOf('1w', recent), recent - 168 * HOUR);
  assert.equal(datedOf(dateOf('other', recent), recent), 'other');
});

test('read again later: a block follows, a free date stays', () => {
  const later = recent + 3 * SLICE_MS;
  assert.equal(again(recent - HOUR, recent, later), later - HOUR);
  assert.equal(again(recent - 5 * HOUR, recent, later), recent - 5 * HOUR);
});
