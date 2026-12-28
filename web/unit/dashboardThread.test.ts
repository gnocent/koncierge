// Unit tests of the drawing of the form thread: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { DashboardThread } from '../src/lib/api/dashboard.ts';
import { bandRect, columnAt, lagReference, legendKeep, legendPlan, legendShort, readingAt, lastValue, layoutThread, shownReaders, threadMode } from '../src/lib/dashboardThread.ts';

const reader = (name: string, lag_now: number | null, read: (number | null)[], lag: (number | null)[]) => ({ name, state: 'Stable', read: { cells: read }, lag: { cells: lag }, lag_now: lag_now ?? 0, ...(lag_now === null ? { lag_unknown: true } : {}) });
const thread = (produced: (number | null)[], readers: ReturnType<typeof reader>[] = [], more = 0): DashboardThread => ({
  from: 1_800_000_000, step: 300, produced: { cells: produced }, readers, more, lost: false, topics: 0,
});
const cells = [10, 20, 30, 20];
const rich = thread(cells, [reader('a', 5, cells, [0, 1, 2, 5]), reader('b', 900, [10, 10, 10, 10], [0, 100, 500, 900]), reader('c', 50, cells, [1, 1, 1, 50])], 2);

test('the mode follows the cells: 6x2 mini, 8x3 default, 12x4 maxi', () => {
  assert.equal(threadMode(6, 2), 'mini');
  assert.equal(threadMode(12, 2), 'mini');
  assert.equal(threadMode(7, 2), 'mini');
  assert.equal(threadMode(8, 3), 'default');
  assert.equal(threadMode(12, 4), 'maxi');
});

test('default: the left column, one reader (the most behind), a shared scale from zero', () => {
  const m = layoutThread(rich, 900, 309, 8, 3);
  assert.equal(m.mode, 'default');
  assert.equal(m.plot.x, 132);
  assert.equal(m.readers.length, 1);
  assert.equal(m.readers[0].name, 'b');
  assert.equal(m.more, 4);
  assert.equal(m.scale.max, 30);
  assert.ok(m.produced.segments.length === 1 && m.read.segments.length === 1 && m.lag.startsWith('M'));
  assert.deepEqual(m.values, { produced: 20, read: 10, lag: 900 });
  assert.ok(m.ticks.length > 0 && m.ticks.every((t) => t.x >= 0 && t.x <= m.plot.w));
});

test('mini: no left column, the readers reduced to the most behind, two ticks at most', () => {
  const m = layoutThread(rich, 670, 194, 6, 2);
  assert.equal(m.mode, 'mini');
  assert.equal(m.plot.x, 0);
  assert.equal(m.readers.length, 1);
  assert.ok(m.ticks.length <= 2);
});

test('mini: the peak of the lag has its line above the drawing, that a thread without reader does not lose', () => {
  assert.equal(layoutThread(rich, 670, 194, 6, 2).plot.y, 20);
  assert.equal(layoutThread(thread(cells), 670, 194, 6, 2).plot.y, 4);
  assert.equal(layoutThread(rich, 900, 300, 8, 3).plot.y, 4);
});

test('maxi: one band per reader, three at most, the most behind first', () => {
  const four = thread(cells, [...rich.readers, reader('d', 7, cells, [0, 0, 0, 7])]);
  const m = layoutThread(four, 1360, 424, 12, 4);
  assert.deepEqual(m.readers.map((r) => r.name), ['b', 'c', 'd']);
  assert.equal(m.more, 1);
  assert.equal(m.plot.x, 196);
});

test('an empty series, or one of null cells only, draws nothing', () => {
  for (const t of [thread([]), thread([null, null, null]), thread([null, null], [reader('a', 0, [null, null], [null, null])])]) {
    const m = layoutThread(t, 900, 309, 8, 3);
    assert.equal(m.empty, true);
    assert.deepEqual(m.produced, { segments: [], gaps: [] });
    assert.equal(m.lag, '');
    assert.deepEqual(m.ticks, []);
    assert.equal(m.values.produced, null);
  }
});

test('null cells are gaps, not drawn', () => {
  const m = layoutThread(thread([10, null, null, 20]), 900, 309, 8, 3);
  assert.equal(m.produced.segments.length, 2);
  assert.deepEqual(m.produced.gaps, [{ from: 1, to: 2 }]);
});

test('no lag: no lens; a lag of two seconds against a busy topic stays a thin line, not a full lens', () => {
  assert.equal(layoutThread(thread(cells, [reader('a', 0, cells, [0, 0, 0, 0])]), 900, 309, 8, 3).lag, '');
  const m = layoutThread(thread([100, 100, 100, 100], [reader('a', 2, [100, 100, 100, 100], [2, 2, 2, 2])]), 900, 309, 8, 3);
  const ys = [...m.lag.matchAll(/ (-?[\d.]+)(?=L|Z)/g)].map((x) => Number(x[1]));
  assert.ok(Math.max(...ys.map((y) => Math.abs(y - m.axisY))) < m.half * 0.4 * 0.05);
});

test('lref: the strongest lag, and at least 60 s of the mean production', () => {
  assert.equal(lagReference([[1, 5, 3]], [10, 10]), 600);
  assert.equal(lagReference([[1, 5000, 3]], [10, 10]), 5000);
  assert.equal(lagReference([[]], []), 0);
  assert.equal(layoutThread(thread([10, 10], [reader('a', 5, [10, 10], [1, 5])]), 900, 309, 8, 3).lref, 600);
});

test('zero width or height: no negative size, no path', () => {
  for (const [w, h] of [[0, 0], [0, 309], [900, 0], [-5, -5], [100, 10]]) {
    const m = layoutThread(rich, w, h, 8, 3);
    assert.ok(m.plot.w >= 0 && m.plot.h >= 0 && m.plot.x >= 0 && m.half >= 0);
    if (m.plot.w === 0 || m.plot.h === 0) assert.deepEqual([m.produced.segments, m.lag, m.ticks], [[], '', []]);
  }
});

test('lastValue and shownReaders', () => {
  assert.equal(lastValue([1, null, 3, null]), 3);
  assert.equal(lastValue([null]), null);
  assert.deepEqual(shownReaders([], 'maxi'), []);
});

test('maxi: the geometry of every band, the production above, shared scale', () => {
  const m = layoutThread(rich, 1360, 424, 12, 4);
  assert.equal(m.bands.length, 3);
  assert.deepEqual(m.bands.map((b) => b.reader.name), ['b', 'c', 'a']);
  const axes = m.bands.map((b) => b.axisY);
  assert.ok(m.axisY < axes[0] && axes[0] < axes[1] && axes[1] < axes[2]);
  assert.ok(m.bands.every((b) => b.read.segments.length === 1 && b.lag.startsWith('M') && b.axisY + b.half <= m.plot.y + m.plot.h + 0.001));
  assert.equal(m.more, 2);
  assert.equal(m.read, m.bands[0].read);
});

test('states: stopped reader, rising lag, no reader, lost, partial, curve without measure', () => {
  const dead = { ...reader('x', 9, cells, [1, 2, 9, 9]), state: 'Dead' };
  const b = layoutThread(thread(cells, [dead]), 900, 309, 8, 3).bands[0];
  assert.deepEqual([b.stopped, b.rising, b.lagPeak], [true, true, 9]);
  const flat = layoutThread(thread(cells, [{ ...dead, lag: { cells: [9, 5, 3] } }]), 900, 309, 8, 3).bands[0];
  assert.deepEqual([flat.stopped, flat.rising], [true, false]);
  const none = layoutThread(thread(cells), 900, 309, 8, 3);
  assert.deepEqual([none.bands.length, none.empty, none.produced.segments.length], [0, false, 1]);
  assert.equal(layoutThread({ ...rich, lost: true }, 900, 309, 8, 3).empty, true);
  assert.equal(layoutThread({ ...thread(cells), produced: { cells, partial: { n: 1, of: 2 } } }, 900, 309, 8, 3).partial, true);
  const na = layoutThread({ ...thread(cells), produced: { na: 'old' } }, 900, 309, 8, 3);
  assert.equal(na.empty, true);
  assert.equal(layoutThread({ ...rich, topics: 3 }, 1360, 424, 12, 4).bands.length, 1);
});

test('columnAt: the column under the pointer, null outside the plot', () => {
  assert.equal(columnAt(0, 100, 4), 0);
  assert.equal(columnAt(49, 100, 4), 1);
  assert.equal(columnAt(100, 100, 4), 3);
  assert.equal(columnAt(-1, 100, 4), null);
  assert.equal(columnAt(101, 100, 4), null);
  assert.equal(columnAt(5, 0, 4), null);
  assert.equal(columnAt(5, 100, 0), null);
});

test('readingAt: time, production, and per reader the reading and the lag; no measure is null, not 0', () => {
  const t = thread([10, null, 30, 20], [reader('a', 5, [1, null, 3, 4], [0, null, 2, 5])]);
  const m = layoutThread(t, 900, 309, 8, 3);
  assert.deepEqual(readingAt(m, 0), { at: 1_800_000_000, produced: 10, readers: [{ name: 'a', read: 1, lag: 0 }] });
  assert.deepEqual(readingAt(m, 1), { at: 1_800_000_300, produced: null, readers: [{ name: 'a', read: null, lag: null }] });
  assert.equal(readingAt(m, 4), null);
  assert.equal(readingAt(m, -1), null);
});

test('readingAt: one entry per reader drawn, the most behind first; bandRect: the strips follow the mode', () => {
  const m = layoutThread(rich, 1200, 400, 12, 4);
  assert.deepEqual(readingAt(m, 3)?.readers.map((r) => r.name), ['b', 'c', 'a']);
  const r0 = bandRect(m, 0), r1 = bandRect(m, 1);
  assert.ok(r0.y >= m.axisY && r1.y > r0.y && Math.abs(r0.h - r1.h) < 1e-9);
  const d = layoutThread(rich, 900, 309, 8, 3);
  assert.deepEqual(bandRect(d, 0), { y: d.axisY, h: d.half });
});

test('a 12x2 thread is mini: no left column, one reader, the peak of the lag with its time', () => {
  const m = layoutThread(rich, 1360, 194, 12, 2);
  assert.equal(m.mode, 'mini');
  assert.equal(m.plot.x, 0);
  assert.equal(m.readers.length, 1);
  assert.deepEqual([m.bands[0].lagPeak, m.bands[0].lagPeakAt], [900, 1_800_000_000 + 3 * 300]);
});

test('maxi without reader: no band, the production alone with its peak', () => {
  const m = layoutThread(thread(cells), 1360, 424, 12, 4);
  assert.equal(m.mode, 'maxi');
  assert.deepEqual([m.bands.length, m.empty, m.producedPeak], [0, false, 30]);
  assert.equal(m.produced.segments.length, 1);
});

test('a lost topic or group is empty and says it is lost', () => {
  const m = layoutThread({ ...rich, lost: true }, 900, 309, 8, 3);
  assert.deepEqual([m.empty, m.lost], [true, true]);
});

test('production na with a reading: drawn, the window follows the reading, the production says it is missing', () => {
  const t = { ...thread([], [reader('a', 5, cells, [0, 1, 2, 5])]), produced: { na: 'old' as const } };
  const m = layoutThread(t, 900, 309, 8, 3);
  assert.deepEqual([m.empty, m.producedNa, m.win.cols, m.produced.segments.length, m.read.segments.length], [false, true, 4, 0, 1]);
  assert.equal(m.values.produced, null);
});

test('lag_unknown (lag_now 0): the lag is unknown, not 0, and it does not rank first', () => {
  const m = layoutThread(thread(cells, [reader('a', null, cells, [null, null, null, null]), reader('b', 3, cells, [1, 2, 3, 3])]), 900, 309, 8, 3);
  assert.equal(m.readers[0].name, 'b');
  const only = layoutThread(thread(cells, [reader('a', null, cells, [null, null, null, null])]), 900, 309, 8, 3);
  assert.deepEqual([only.values.lag, only.bands[0].lagNow, only.bands[0].lagPeak, only.bands[0].lagPeakAt], [null, null, null, null]);
});

test('a partial curve says how many series it follows', () => {
  const m = layoutThread({ ...thread(cells), produced: { cells, partial: { n: 3, of: 12 } } }, 900, 309, 8, 3);
  assert.deepEqual(m.partialOf, { n: 3, of: 12 });
});

test('a narrow block keeps a narrower left column', () => {
  assert.equal(layoutThread(rich, 370, 309, 8, 3).plot.x, 89);
  assert.equal(layoutThread(rich, 900, 309, 8, 3).plot.x, 132);
});

test('legend: a group writes only the lines that end above the next group, by priority; the title stays', () => {
  assert.equal(legendKeep([100, 116, 132], 140), 3);
  assert.equal(legendKeep([100, 116, 132], 120), 2);
  assert.equal(legendKeep([100, 116, 132], 90), 1);
  assert.equal(legendKeep([], 90), 0);
});

test('legend plan: a low block drops the secondary lines (« 1 topic lu » no longer covers « Lecture »), a tall one keeps all', () => {
  const th = rich;
  const tall = legendPlan(layoutThread(th, 700, 300, 8, 3), 300);
  assert.deepEqual(tall, { prod: 2, bands: [3], read: 2 });
  const low = layoutThread(th, 700, 150, 8, 3);
  const p = legendPlan(low, 150);
  assert.ok(p.bands[0] < 3 && p.bands[0] >= 1);
  assert.ok(legendPlan(layoutThread(th, 700, 60, 8, 3), 60).prod >= 1);
});

test('legend: a column narrower than 110 px writes the short form (the figure without its word); 89 px is narrow', () => {
  assert.equal(legendShort(89), true);
  assert.equal(legendShort(109.9), true);
  assert.equal(legendShort(110), false);
  // The column of a block 412 px wide is 24 % of it, less its margin: 89 px at most.
  const m = layoutThread(rich, 412, 200, 8, 3);
  assert.ok(legendShort(m.plot.x - 8));
});
