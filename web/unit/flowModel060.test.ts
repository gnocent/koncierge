// The bytes of the lines and of the ribbons of the flow (0.60): `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { bytesOf } from '../src/pages/flow/model.ts';

test('the bytes of several nodes or links add up; a floor as soon as one is, or has a rate and no bytes', () => {
  assert.deepEqual(bytesOf([{ rate: 10, bytes_rate: 1000 }, { rate: 5, bytes_rate: 200 }]), { bytes: 1200, bytesFloor: false });
  assert.deepEqual(bytesOf([{ rate: 10, bytes_rate: 1000 }, { rate: 5 }]), { bytes: 1000, bytesFloor: true });
  assert.deepEqual(bytesOf([{ rate: 10, bytes_rate: 1000, bytes_partial: true }]), { bytes: 1000, bytesFloor: true });
  // Nothing goes through the second: nothing is missing.
  assert.deepEqual(bytesOf([{ rate: 10, bytes_rate: 1000 }, { rate: 0 }]), { bytes: 1000, bytesFloor: false });
});

test('no bytes where no mean size is known, at a date in the past', () => {
  assert.deepEqual(bytesOf([{ rate: 10 }, { rate: 5 }]), {});
  assert.deepEqual(bytesOf([]), {});
});
