// Unit tests of the geometry of the thread of the object: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { band, hourTicks, lens, niceScale, niceScaleBytes, peak, resample, ribbon, x } from '../src/lib/fil.ts';

const win = { from: 3600, step: 60, cols: 4 };

test('resample: finer source is averaged, coarser source is repeated, holes stay null', () => {
  assert.deepEqual(resample([1, 3, 5, 7, null, null, 2, null], 3600, 30, win), [2, 6, null, 2]);
  assert.deepEqual(resample([10, 20], 3600, 120, win), [10, 10, 20, 20]);
  assert.deepEqual(resample([1, null, 3], 3600, 60, win), [1, null, 3, null]);
  assert.deepEqual(resample([5], 0, 3600, { from: 3600, step: 900, cols: 2 }), [null, null]);
});

test('niceScale: round bound, 3 to 5 graduations', () => {
  assert.deepEqual(niceScale(9), { max: 10, ticks: [2, 4, 6, 8, 10] });
  assert.deepEqual(niceScale(11), { max: 12.5, ticks: [2.5, 5, 7.5, 10, 12.5] });
  assert.deepEqual(niceScale(430), { max: 500, ticks: [100, 200, 300, 400, 500] });
  for (const m of [0.07, 1, 3.3, 47, 1234, 98765]) {
    const s = niceScale(m);
    assert.ok(s.max >= m && s.ticks.length >= 3 && s.ticks.length <= 5, String(m));
  }
  assert.equal(niceScale(0).max, 1);
});

test('niceScaleBytes: the step is round in the binary unit, 3 to 5 graduations', () => {
  const MiB = 1024 * 1024;
  assert.deepEqual(niceScaleBytes(2.38 * MiB), { max: 2.5 * MiB, ticks: [0.5, 1, 1.5, 2, 2.5].map((k) => k * MiB) });
  assert.deepEqual(niceScaleBytes(300 * 1024), { max: 300 * 1024, ticks: [100, 200, 300].map((k) => k * 1024) });
  for (const m of [0.5, 700, 5000, 3.3 * MiB, 90 * MiB, 7e9]) {
    const s = niceScaleBytes(m);
    assert.ok(s.max >= m && s.ticks.length >= 3 && s.ticks.length <= 5, String(m));
  }
  assert.equal(niceScaleBytes(0).max, 1);
});

test('ribbon: a hole in the middle gives two segments and one gap; mirrored below the axis', () => {
  const up = ribbon([1, 2, null, 4], 1, win, 400, 100, 50, 4);
  assert.equal(up.segments.length, 2);
  assert.deepEqual(up.segments.map((s) => [s.from, s.to]), [[0, 1], [3, 3]]);
  assert.deepEqual(up.gaps, [{ from: 2, to: 2 }]);
  assert.ok(up.segments[0].d.includes(`${x(win, 1, 400)} 75`));
  const down = ribbon([4, 4, 4, 4], -1, win, 400, 100, 50, 4);
  assert.ok(down.segments[0].d.includes(' 150'));
  assert.deepEqual(ribbon([null, null, null, null], 1, win, 400, 100, 50, 4), { segments: [], gaps: [{ from: 0, to: 3 }] });
});

test('lens: empty at zero, symmetric and bounded otherwise', () => {
  assert.equal(lens([0, 0, null, 0], win, 400, 50, 20, 10), '');
  const d = lens([0, 5, 20, 0], win, 400, 50, 20, 10);
  assert.ok(d.includes('150 40') && d.includes('150 60'));
  assert.ok(d.includes('250 30') && d.includes('250 70'));
});

test('lens: a lone column is as wide as a column', () => {
  assert.equal(lens([0, 10, 0, 0], win, 400, 50, 20, 10), 'M100 50L150 30L200 50L150 70Z');
});

test('peak: first maximum, null when empty or all null', () => {
  assert.deepEqual(peak([1, null, 7, 7, 2]), { col: 2, value: 7 });
  assert.equal(peak([]), null);
  assert.equal(peak([null, null]), null);
});

test('hourTicks: positions and labels follow the given offset, not the machine', () => {
  const w = { from: 0, step: 60, cols: 120 };
  assert.deepEqual(hourTicks(w, 0, 120).map((t) => [t.col, t.x, t.label]), [[0, 0, '00:00'], [15, 15, '00:15'], [30, 30, '00:30'], [45, 45, '00:45'], [60, 60, '01:00'], [75, 75, '01:15'], [90, 90, '01:30'], [105, 105, '01:45']]);
  assert.deepEqual(hourTicks({ from: 1800, step: 60, cols: 120 }, 120, 120).map((t) => t.label), ['02:30', '02:45', '03:00', '03:15', '03:30', '03:45', '04:00', '04:15']);
  const days = hourTicks({ from: 0, step: 3600, cols: 120 }, 60, 120);
  assert.deepEqual(days.map((t) => t.label).slice(0, 2), ['02/01', '03/01']);
  assert.equal(days[0].col, 23);
});

test('hourTicks: past one day, midnight is written as its date', () => {
  const l = hourTicks({ from: 86400, step: 3600, cols: 72 }, 0, 72).map((t) => t.label);
  assert.deepEqual(l, ['02/01', '12:00', '03/01', '12:00', '04/01', '12:00']);
});

test('band: one closed path per run of the upper edge, between the two edges; a null lower counts as zero', () => {
  const d = band([null, 1, 1, 1], [2, 2, null, 4], 1, win, 400, 100, 50, 4);
  assert.equal(d.length, 2);
  assert.ok(d.every((p) => p.startsWith('M') && p.endsWith('Z')));
  // First run: lower is zero (y = axis 100) at its left edge, the upper 2/4 of 50 above it (y = 75).
  assert.ok(d[0].startsWith(`M0 100L0 75`));
});
