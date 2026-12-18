// The disk of a broker is hot from the objective of its cluster, not from a fixed share. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { isHotDisk } from '../src/lib/hotShare.ts';

test('a disk at 82 % is hot with an objective of 80 %, not with 90 %; 85 % until the objective is known', () => {
  assert.equal(isHotDisk(0.82, 0.8), true);
  assert.equal(isHotDisk(0.82, 0.9), false);
  assert.equal(isHotDisk(0.82), false);
  assert.equal(isHotDisk(0.86), true);
  assert.equal(isHotDisk(null, 0.5), false);
});
