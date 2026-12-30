// Unit tests of what an election of leaders says of its result: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { electSaid, type ElectWords } from '../src/lib/electSaid.ts';

const words: ElectWords = {
  elected: (n) => `elected ${n}.`,
  refusedOld: (n) => `refused ${n}.`,
  refused: (n, names, code) => `refused ${n} (${names}): ${code}.`,
  unknown: (n) => `unknown ${n}.`,
  notSent: (n) => `not sent ${n}.`,
  notStarted: (n) => `not started ${n}.`,
  more: (n) => `and ${n} more`,
};

test('everything elected says the number only', () => {
  assert.deepEqual(electSaid({ elected: 4, failed: 0, refused: [], unknown: 0, not_sent: 0 }, words), { text: 'elected 4.', more: false });
});

test('two reasons of refusal, one sentence each, three names at most', () => {
  const r = {
    elected: 2,
    failed: 6,
    refused: [
      { code: 'PREFERRED_LEADER_NOT_AVAILABLE', n: 5, objects: ['a/0', 'a/1', 'a/2', 'a/3', 'a/4'] },
      { code: 'ELIGIBLE_LEADERS_NOT_AVAILABLE', n: 1, objects: ['b/0'] },
    ],
  };
  assert.deepEqual(electSaid(r, words), {
    text: 'elected 2. refused 5 (a/0, a/1, a/2 and 2 more): PREFERRED_LEADER_NOT_AVAILABLE. refused 1 (b/0): ELIGIBLE_LEADERS_NOT_AVAILABLE.',
    more: true,
  });
});

test('no answer: the elected are omitted at zero', () => {
  assert.deepEqual(electSaid({ elected: 0, failed: 0, refused: [], unknown: 3, not_sent: 0 }, words), { text: 'unknown 3.', more: true });
});

test('not sent comes after the elected and the unknown', () => {
  assert.deepEqual(electSaid({ elected: 1, unknown: 2, not_sent: 4 }, words), { text: 'elected 1. unknown 2. not sent 4.', more: true });
});

test('a balance with work: elected, a refusal and no answer together', () => {
  const r = { elected: 3, failed: 1, refused: [{ code: 'X', n: 1, objects: ['c/0'] }], unknown: 2, not_sent: 0, job: 7 };
  assert.equal(electSaid(r, words).text, 'elected 3. refused 1 (c/0): X. unknown 2.');
});

test('an older answer without the groups keeps the old sentence', () => {
  assert.deepEqual(electSaid({ elected: 2, failed: 1 }, words), { text: 'elected 2. refused 1.', more: true });
  assert.deepEqual(electSaid(undefined, words), { text: 'elected 0.', more: false });
});

test('a job that did not start says how many partitions and why', () => {
  assert.deepEqual(electSaid({ elected: 3, not_started: 5, job_error: 'throttle: down' }, words), { text: 'elected 3. not started 5. throttle: down', more: true });
});
