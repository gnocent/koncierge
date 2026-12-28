// What a machine of a reassignment may total when a copy is only partly read: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { GiverMachine, Receiver } from '../src/pages/moves/model.ts';
import { copiedOf, giverLeft, leftOf } from '../src/pages/moves/partial.ts';

const rec = (blind: boolean) => ({ blind, copied_bytes: 40, left: 60 }) as Receiver;
const giver = (...copied: (number | null)[]) => ({ total: 100, copied: 40, parts: copied.map((c) => ({ copied: c })) }) as GiverMachine;

test('one receiver partly read: the machine says no total, neither copied nor left', () => {
  assert.deepEqual([copiedOf([rec(false), rec(false)]), leftOf([rec(false), rec(false)])], [80, 120]);
  assert.deepEqual([copiedOf([rec(false), rec(true)]), leftOf([rec(false), rec(true)])], [null, null]);
});

test('a giving machine: nothing left to say when a partition is not read or not listed', () => {
  assert.deepEqual([giverLeft(giver(40), false, false), giverLeft(giver(40), true, false)], [60, 40]);
  assert.deepEqual([giverLeft(giver(40, null), false, false), giverLeft(giver(40), false, true)], [null, null]);
});
