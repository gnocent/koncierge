// Unit tests of the sentence of an approval and of the state cell of a request with no certain end: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { approvedOutcome, unprefixed } from '../src/pages/approvals/decide.ts';
import { stateCell } from '../src/pages/approvals/lanes.ts';

test('the sentence follows the state and the result of the approved request', () => {
  assert.equal(approvedOutcome({ state: 'executed' }), 'executed');
  assert.equal(approvedOutcome({ state: 'failed', result: 'topic refused' }), 'failed');
  assert.equal(approvedOutcome({ state: 'failed', result: 'unknown: no answer' }), 'unknown');
  assert.equal(approvedOutcome(undefined), 'executed');
});

test('a request interrupted or with no answer is not red', () => {
  const cell = (result: string) => stateCell({ kind: 'topic.delete', state: 'failed', result }, 'x', ['d', 'r', 'f'], String);
  assert.equal(cell('unknown: no answer').tone, undefined);
  assert.equal(cell('interrupted: stopped').tone, undefined);
  assert.equal(cell('refused').tone, 'bad');
  assert.equal(unprefixed('unknown: no answer'), 'no answer');
});
