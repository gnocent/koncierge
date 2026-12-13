// Unit tests of the arcs of the ring of a cluster tile: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { ringArcs } from '../src/lib/fleetRing.ts';

const c = (severe: number, warn: number, info: number, upcoming = 0) => ({ severe, warn, info, upcoming });

test('nothing to report: no arc, and the risks to come do not make one', () => {
  assert.deepEqual(ringArcs(c(0, 0, 0, 4)), []);
});

test('the arcs follow the counts, in the order high, medium, low, and fill the ring', () => {
  const a = ringArcs(c(2, 1, 1));
  assert.deepEqual(a.map((x) => x.level), ['severe', 'warn', 'info']);
  assert.equal(a[0].start, 0);
  assert.ok(Math.abs(a[0].len - 0.5) < 1e-9);
  const end = a[2].start + a[2].len;
  assert.ok(Math.abs(end - 1) < 1e-9);
});

test('a level with few problems keeps a visible arc beside a large one, and the ring still closes', () => {
  const a = ringArcs(c(100, 0, 1));
  assert.equal(a.length, 2);
  assert.ok(a[1].len >= 0.08 - 1e-9);
  assert.ok(Math.abs(a[1].start + a[1].len - 1) < 1e-9);
});
