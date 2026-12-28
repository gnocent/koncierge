import assert from 'node:assert/strict';
import { test } from 'node:test';
import { idRanges } from '../src/pages/versions/facts.ts';

test('a run of three ids or more is said by its ends', () => {
  assert.equal(idRanges([56, 53, 55, 54]), '53–56');
  assert.equal(idRanges([1, 2]), '1, 2');
  assert.equal(idRanges([1, 5, 6, 7, 9]), '1, 5–7, 9');
});
