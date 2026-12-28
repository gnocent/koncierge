import assert from 'node:assert/strict';
import { test } from 'node:test';
import { gapWords } from '../src/pages/topics/gap.ts';

const words = { pill: (pct: number) => `${pct > 0 ? '+' : '−'}${Math.abs(pct)} %`, zero: 'zero' };
const fig = (value: number | undefined, now: number | undefined) => ({ value, now, days: 7 });

test('the gap column says the pill of the rate, up or down', () => {
  assert.equal(gapWords(fig(100, 280), words), '+180 %');
  assert.equal(gapWords(fig(100, 40), words), '−60 %');
});

test('a usual of nothing is said, and what is not known or quiet is a dash', () => {
  assert.equal(gapWords(fig(0, 5), words), 'zero');
  assert.equal(gapWords(fig(100, 110), words), '—');
  assert.equal(gapWords(fig(undefined, 5), words), '—');
  assert.equal(gapWords(undefined, words), '—');
});
