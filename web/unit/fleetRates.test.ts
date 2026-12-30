import assert from 'node:assert/strict';
import { test } from 'node:test';
import { firstCurve, onAxis } from '../src/pages/fleet/rates.ts';

const H = 3_600_000;
const cells = Array.from({ length: 48 }, (_, i) => i);

test('a reading an hour behind the axis is dated by its own end', () => {
  const axisEnd = 100 * H;
  const r = onAxis(cells, axisEnd - H, axisEnd, 24 * H);
  // [to − 24 h, to], the two slots before the axis left out.
  assert.equal(r.from, axisEnd - 24 * H);
  assert.equal(r.cells[0], 2);
  assert.equal(r.from + r.cells.length * r.step, axisEnd - H);
  assert.deepEqual([r.start, r.end], [0, 23 / 24]);
});

test('a reading on time fills the axis', () => {
  const r = onAxis(cells, undefined, 100 * H, 24 * H);
  assert.deepEqual([r.from, r.cells.length, r.start, r.end], [76 * H, 48, 0, 1]);
});

test('the first curve is announced for a read cluster just arrived, not otherwise', () => {
  const empty = { produced: [null, null], read: [null] };
  const now = 100 * H;
  assert.equal(firstCurve('ok', empty, now - 5 * 60_000, now), true);
  assert.equal(firstCurve('ok', empty, now - 30 * 60_000, now), false);
  assert.equal(firstCurve('ok', empty, undefined, now), false);
  assert.equal(firstCurve('never', empty, now - 60_000, now), false);
  assert.equal(firstCurve('ok', undefined, now - 60_000, now), false);
  assert.equal(firstCurve('ok', { produced: [null, 3], read: [null] }, now - 60_000, now), false);
});

test('the first curve is not announced on the 7 day view: the empty calculation is kept an hour', () => {
  const empty = { produced: [null], read: [null] };
  const now = 100 * H;
  assert.equal(firstCurve('ok', empty, now - 5 * 60_000, now, 7 * 24 * H), false);
  assert.equal(firstCurve('ok', empty, now - 5 * 60_000, now, 24 * H), true);
});
