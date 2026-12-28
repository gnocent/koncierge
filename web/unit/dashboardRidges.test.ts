// Unit tests of the layout of the form ridges: `npm run test:unit`. Dates are fixed; no clock, no zone of the machine.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { hitRidges, layoutRidges } from '../src/lib/dashboardRidges.ts';
import type { RidgesLayout, RidgesSize } from '../src/lib/dashboardRidges.ts';

const day = (f: (h: number) => number | null, n = 24) => Array.from({ length: n }, (_, h) => f(h));
const SIZES: RidgesSize[] = [{ w: 300, h: 170 }, { w: 600, h: 300 }, { w: 1100, h: 420 }];
const SIZE = SIZES[1];
// Today (the last row) is at 10 h: 11 measures.
const make = (n: number, f: (i: number, h: number) => number | null = (i, h) => (h % 5) * (i + 1)) => {
  const days = Array.from({ length: n }, (_, i) => `2026-10-${String(14 + i).padStart(2, '0')}`);
  return { from: 0, days, hours: days.map((_, i) => day((h) => f(i, h), i === n - 1 ? 11 : 24)), unit: 'msg/s' };
};
const ys = (path: string) => [...path.matchAll(/[\d.-]+,([\d.-]+)/g)].map((m) => Number(m[1]));
const xs = (path: string) => [...path.matchAll(/([\d.-]+),[\d.-]+/g)].map((m) => Number(m[1]));

test('no row or no measure: empty', () => {
  assert.equal(layoutRidges(undefined, SIZE).empty, true);
  assert.equal(layoutRidges({ ...make(7), days: [], hours: [] }, SIZE).empty, true);
  assert.equal(layoutRidges(make(7, () => null), SIZE).empty, true);
  assert.equal(hitRidges(layoutRidges(undefined, SIZE), 100, 100), null);
});

test('a week that starts on quiet days leaves no void at its head: the highest point touches it', () => {
  for (const quiet of [1, 0.5, 0.67]) {
    const l = layoutRidges(make(7, (i, h) => (i === 0 ? quiet : 1) * (h % 5) * 10), SIZE);
    const top = Math.min(...l.days.flatMap((d) => d.points.map((p) => p.y)));
    assert.ok(Math.abs(top - l.plot.y) < 1e-6, `${quiet}: ${top} against ${l.plot.y}`);
  }
});

test('7 and 15 days at three sizes: all inside, the highest crest covers three rows at most', () => {
  for (const n of [7, 15]) {
    for (const size of SIZES) {
      const l = layoutRidges(make(n), size);
      const pitch = l.days[1].y - l.days[0].y;
      assert.ok(l.amp <= 3 * pitch + 1e-9);
      assert.ok(l.days[n - 1].y <= size.h - 18 + 1e-9);
      assert.ok(l.labelX > 0 && l.figureX < size.w);
      for (const d of l.days) {
        for (const piece of d.pieces) {
          assert.ok(ys(piece.area).every((y) => y >= l.plot.y - 0.1 && y <= size.h - 18 + 0.1));
          assert.ok(xs(piece.area).every((x) => x >= 0 && x <= size.w));
        }
      }
      assert.ok(l.hours.every((h, i) => i === 0 || h.x - l.hours[i - 1].x >= 28));
    }
  }
});

test('one scale for every day, from zero; a negative measure stays on the base line', () => {
  const l = layoutRidges(make(3, (i, h) => (h === 1 ? -5 : (i + 1) * 10)), SIZE);
  assert.equal(l.max, 30);
  assert.deepEqual(l.days.map((d) => d.max), [10, 20, 30]);
  const height = (i: number, h: number) => l.days[i].y - l.days[i].points[h].y;
  assert.ok(Math.abs(height(2, 0) - l.amp) < 1e-9);
  assert.ok(Math.abs(height(0, 0) - l.amp / 3) < 1e-9);
  assert.equal(height(0, 1), 0);
});

test('a hole cuts the crest; a lone measure stays visible; a day without measure is listed', () => {
  const l = layoutRidges(make(3, (i, h) => (i === 1 ? null : h === 2 || h === 4 ? null : h)), SIZE);
  assert.deepEqual(l.days[0].pieces.map((p) => p.points.length), [2, 1, 19]);
  const lone = l.days[0].pieces[1];
  assert.equal(lone.points[0].hour, 3);
  assert.ok(xs(lone.line).at(-1)! > xs(lone.line)[0]);
  assert.equal(l.days[1].max, null);
  assert.deepEqual(l.days[1].pieces, []);
});

test('today stops at its hour; weekends and labels', () => {
  const l = layoutRidges(make(7), SIZE, { dayLabel: (d, wd) => `${wd}:${d.slice(8)}` });
  const today = l.days[6];
  assert.equal(today.today, true);
  assert.equal(today.points.at(-1)?.hour, 10);
  assert.equal(l.days.filter((d) => d.today).length, 1);
  // Wed 2026-10-14 to Tue 2026-10-20.
  assert.deepEqual(l.days.map((d) => d.weekend), [false, false, false, true, true, false, false]);
  assert.equal(l.days[3].label, '6:17');
});

test('tight rows: labels 14 px apart at least, today always written', () => {
  for (const size of SIZES) {
    const l = layoutRidges(make(15), size);
    const shown = l.days.filter((d) => d.show);
    assert.equal(l.days[14].show, true);
    assert.ok(shown.every((d, i) => i === 0 || d.y - shown[i - 1].y >= 14 - 1e-9));
  }
  assert.ok(layoutRidges(make(15), SIZES[0]).days.filter((d) => d.show).length < 15);
  assert.ok(layoutRidges(make(7), SIZES[2]).days.every((d) => d.show));
});

test('all measures at zero: flat crests', () => {
  const l = layoutRidges(make(7, () => 0), SIZE);
  assert.equal(l.empty, false);
  assert.equal(l.max, 0);
  for (const d of l.days) assert.ok(d.points.every((p) => p.y === d.y));
});

test('the smoothing stays between two neighbours', () => {
  const l = layoutRidges(make(2, (_, h) => (h % 2 ? 100 : 0)), SIZE);
  for (const d of l.days) {
    for (const piece of d.pieces) assert.ok(ys(piece.line).every((y) => y >= d.y - l.amp - 0.1 && y <= d.y + 0.1));
  }
});

test('hit: the front crest first, else the nearest measure, null outside or without measure', () => {
  const l: RidgesLayout = layoutRidges(make(7, (i, h) => (h === 20 ? null : i === 6 ? 10 : 100)), SIZE);
  const x = (h: number) => l.plot.x + (h / 23) * l.plot.w;
  const today = l.days[6];
  // Inside the crest of today, which covers the days behind.
  assert.equal(hitRidges(l, x(5) + 1, today.y - 1)?.day, 6);
  assert.equal(hitRidges(l, x(5) + 1, today.y - 1)?.hour, 5);
  // After the hour of today: the day before is the front one there.
  assert.equal(hitRidges(l, x(15), l.days[5].y - 1)?.day, 5);
  // Above every crest: the nearest measure in height.
  assert.equal(hitRidges(l, x(0), l.plot.y)?.day, 0);
  assert.equal(hitRidges(l, x(20), today.y - 1), null);
  assert.equal(hitRidges(l, 2, today.y - 1), null);
  assert.equal(hitRidges(l, x(5), SIZE.h - 2), null);
});

test('measured columns: the plot takes what they leave', () => {
  const l = layoutRidges(make(7), SIZE, { labelW: 90, figureW: 100 });
  assert.equal(l.plot.x, 90);
  assert.equal(l.plot.w, SIZE.w - 190);
  assert.equal(l.labelX, 82);
  assert.equal(l.figureX, SIZE.w - 92);
});
