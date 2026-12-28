// Unit tests of what a rebalance stops and for how long: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { stopKind, stoppedTime } from '../src/lib/groupStops.ts';

test('a group is said not to stop only when its assignor or its protocol says it', () => {
  assert.equal(stopKind({ stops: true, protocol: 'range' }), 'all');
  assert.equal(stopKind({ protocol: 'cooperative-sticky' }), 'none');
  assert.equal(stopKind({ type: 'consumer' }), 'none');
  assert.equal(stopKind({}), 'unknown');
  assert.equal(stopKind({ type: 'streams', protocol: 'range' }), 'unknown');
});

test('a time stopped is a floor when one duration is a bound or missing', () => {
  assert.deepEqual(stoppedTime([{ durationMs: 3000, durationBound: false }, { durationMs: 1000, durationBound: false }]), { ms: 4000, atLeast: false });
  assert.deepEqual(stoppedTime([{ durationMs: 3000, durationBound: false }, { durationMs: 1000 }]), { ms: 4000, atLeast: true });
  assert.deepEqual(stoppedTime([{ durationMs: null, durationBound: false }]), { ms: 0, atLeast: true });
});
