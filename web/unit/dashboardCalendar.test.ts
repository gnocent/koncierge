// Unit tests of the layout of the form calendar: `npm run test:unit`. Dates are fixed; no clock, no zone of the machine.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { LEVELS, layoutCalendar, levelOf, serverClock, weekdayOf } from '../src/lib/dashboardCalendar.ts';

const day = (f: (h: number) => number | null, n = 24) => Array.from({ length: n }, (_, h) => f(h));
// Fri 2026-10-23 to Wed 2026-10-28; today (the last row) is at 10 h: 11 cells.
const base = {
  from: 0,
  days: ['2026-10-23', '2026-10-24', '2026-10-25', '2026-10-26', '2026-10-27', '2026-10-28'],
  hours: [day((h) => h), day((h) => h * 2), day((h) => (h === 3 ? null : h)), day((h) => h), day((h) => h), day((h) => h, 11)],
  unit: 'bytes per second',
};
const SIZE = { w: 456, h: 226 };

test('no row or no measure: empty', () => {
  assert.equal(layoutCalendar(undefined, SIZE).empty, true);
  assert.equal(layoutCalendar({ ...base, days: [], hours: [] }, SIZE).empty, true);
  assert.equal(layoutCalendar({ ...base, days: ['2026-10-28'], hours: [day(() => null, 3)] }, SIZE).empty, true);
});

test('weekdayOf reads a plain date', () => {
  assert.equal(weekdayOf('2026-10-25'), 0);
  assert.equal(weekdayOf('2026-10-24'), 6);
  assert.equal(weekdayOf('2026-10-26'), 1);
});

test('cells: one per hour of each row, the row of today is shorter, a missing hour is hatched', () => {
  const l = layoutCalendar(base, SIZE);
  assert.equal(l.cells.length, 24 * 5 + 11);
  assert.equal(l.cells.filter((c) => c.row === 5).length, 11);
  const hole = l.cells.find((c) => c.row === 2 && c.hour === 3);
  assert.equal(hole?.value, null);
  assert.equal(hole?.level, null);
  assert.equal(l.measured, l.cells.length - 1);
});

test('ramp: the minimum is level 0, the maximum the last level, the legend gives both', () => {
  const l = layoutCalendar(base, SIZE);
  assert.equal(l.legend?.min, 0);
  assert.equal(l.legend?.max, 46);
  assert.equal(l.cells.find((c) => c.row === 1 && c.hour === 23)?.level, LEVELS - 1);
  assert.equal(l.cells.find((c) => c.row === 0 && c.hour === 0)?.level, 0);
  assert.equal(levelOf(5, 5, 5), 3);
  assert.equal(levelOf(-1, 0, 10), 0);
  assert.equal(levelOf(11, 0, 10), LEVELS - 1);
});

test('days: weekends flagged, the labels come from the injected formatter, today is always written', () => {
  const l = layoutCalendar(base, SIZE, { dayLabel: (d, wd) => `${wd}:${d.slice(8)}` });
  assert.deepEqual(l.days.map((d) => d.weekend), [false, true, true, false, false, false]);
  assert.equal(l.days[1].label, '6:24');
  assert.equal(l.days[5].show, true);
  assert.ok(l.days.every((d) => d.show));
});

test('tight rows: some day labels are skipped, today stays', () => {
  const dates = Array.from({ length: 15 }, (_, i) => `2026-10-${String(14 + i).padStart(2, '0')}`);
  const l = layoutCalendar({ ...base, days: dates, hours: dates.map(() => day((h) => h)) }, { w: 456, h: 140 });
  const shown = l.days.filter((d) => d.show);
  assert.ok(shown.length < 15 && shown.length > 3);
  assert.equal(l.days[14].show, true);
});

test('hours: more labels with more width, and every cell stays inside the box', () => {
  const narrow = layoutCalendar(base, { w: 300, h: 226 });
  const wide = layoutCalendar(base, { w: 1376, h: 456 });
  assert.ok(narrow.hours.length < wide.hours.length);
  assert.equal(wide.hours.length, 24);
  for (const l of [narrow, wide]) {
    const g = l.grid;
    for (const c of l.cells) {
      assert.ok(c.x >= g.x - 1e-9 && c.x + c.w <= g.x + g.w + 1e-9);
      assert.ok(c.y >= g.y - 1e-9 && c.y + c.h <= g.y + g.h + 1e-9);
    }
    assert.ok(l.legend && l.legend.y + l.legend.h <= (l === narrow ? 226 : 456));
  }
});

test('serverOffset: the offset of the server, when the reader has another one', () => {
  const from = Date.UTC(2026, 9, 22, 22) / 1000; // midnight of the 23rd at UTC+2
  assert.equal(serverClock({ ...base, from }, () => 0), 'UTC+2');
  assert.equal(serverClock({ ...base, from }, () => 120), undefined);
  assert.equal(serverClock({ ...base, from: Date.UTC(2026, 9, 23, 3, 30) / 1000 }, () => 0), 'UTC−3:30');
  assert.equal(serverClock(undefined, () => 0), undefined);
});
