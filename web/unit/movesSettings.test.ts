import assert from 'node:assert/strict';
import { test } from 'node:test';
import { rateBlocks } from '../src/pages/moves/settings.ts';

test('the notches of the guardrails, the value in force among them', () => {
  assert.deepEqual(rateBlocks([10, 25, 50], 25), [10, 25, 50]);
});

test('a throttle that is no notch keeps its value, at its place', () => {
  assert.deepEqual(rateBlocks([10, 25, 50], 20), [10, 20, 25, 50]);
  assert.deepEqual(rateBlocks([10, 25], 750), [10, 25, 750]);
});
