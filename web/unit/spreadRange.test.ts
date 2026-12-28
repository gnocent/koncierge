import { test } from 'node:test';
import assert from 'node:assert/strict';
import { evolutionQuery, gapText, range } from '../src/pages/spread/facts.ts';

test('mean, lowest and highest, and the gap to the mean', () => {
  assert.deepEqual(range([1, 2, 9]), { mean: 4, min: 1, max: 9 });
  assert.equal(range([]), undefined);
  assert.equal(gapText(9, 4), '+125 %');
  assert.equal(gapText(1, 4), '−75 %');
  assert.equal(gapText(1, 0), undefined);
  assert.equal(gapText(4, 4), '0 %');
});

test('the curves of a column', () => {
  assert.deepEqual(evolutionQuery('cpu'), { as: 'time', by: 'load' });
  assert.deepEqual(evolutionQuery('bytes_in'), { as: 'time', by: undefined });
});
