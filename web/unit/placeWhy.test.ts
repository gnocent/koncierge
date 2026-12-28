// The bubbles of a value of the map that is missing or estimated: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { machineWhy, readWhy } from '../src/pages/place/map/why.ts';

test('what is read says why it is missing, or that it is estimated', () => {
  assert.equal(readWhy('rack_aware', undefined, false), 'pb.why.rackAware');
  assert.equal(readWhy(undefined, 5, true), 'pb.why.readEstimated');
  assert.equal(readWhy('rack_aware', 5, false), undefined);
});

test('a missing CPU or memory says that the machine gives no measure', () => {
  assert.equal(machineWhy('no_agent', undefined), 'pb.why.noAgent');
  assert.equal(machineWhy(undefined, null), 'pb.why.noHost');
  assert.equal(machineWhy('no_agent', 0.2), undefined);
});
