// Unit tests of the layout of the form cumulative: `npm run test:unit`. Times are fixed; no clock, no zone of the machine.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { hitCumulative, layoutCumulative, modeOfCumulative } from '../src/lib/dashboardCumulative.ts';

const FROM = Date.UTC(2026, 9, 20) / 1000; // midnight
const STEP = 300;
const N = 288;

/** 100 written per column; the lag of column i is `lag(i)`. */
function answer(lag: (i: number) => number, over: object = {}) {
  const written = Array.from({ length: N }, (_, i) => 100 * i + 0);
  const read = written.map((w, i) => w - lag(i));
  let wi = 0;
  for (let i = 1; i < N; i++) if (lag(i) > lag(wi)) wi = i;
  // As the server: the time since the writes had reached what is read at the worst; null when that is before the window.
  const own = read[wi] < 0 ? null : Math.round((wi - read[wi] / 100) * STEP);
  return {
    from: FROM, step: STEP, state: 'ok' as const, topics: ['orders'], written: written as (number | null)[], read: read as (number | null)[],
    worst: { t: FROM + wi * STEP + 120, lag: lag(wi), behind: 6000 as number | null, own }, marks: [] as { t: number; to: number; kind: 'stopped' | 'back' | 'recreated'; topic: string }[],
    ...over,
  };
}
/** A gap that widens up to 4000 messages at column `at`, then closes. */
const bump = (at: number) => (i: number) => Math.max(0, 4000 - 40 * Math.abs(i - at));

const MINI = { w: 300, h: 190, cols: 4, rows: 3 };
const DEF = { w: 600, h: 300, cols: 6, rows: 3 };
const MAXI = { w: 1180, h: 360, cols: 12, rows: 4 };
const inside = (t: { x: number; y: number; anchor: string }, w: number, width: number, h: number) => {
  const a = t.anchor === 'end' ? t.x - width : t.x;
  assert.ok(a >= 0 && a + width <= w && t.y >= 12 && t.y <= h, `text at ${t.x},${t.y} ${t.anchor} out of ${w}×${h}`);
};

test('three sizes: mini has the curves, the gap and the figure; the two others the strip and the arrows', () => {
  assert.deepEqual([MINI, DEF, MAXI].map((s) => modeOfCumulative(s.cols, s.rows)), ['mini', 'default', 'maxi']);
  const mini = layoutCumulative(answer(bump(150)), MINI);
  assert.ok(mini.written && mini.read && mini.gap && mini.area);
  assert.equal(mini.figure?.lag, 4000);
  assert.equal(mini.strip, null);
  assert.equal(mini.down, null);
  assert.equal(mini.across, null);
  for (const size of [DEF, MAXI]) {
    const l = layoutCumulative(answer(bump(150)), size);
    assert.ok(l.down && l.across && l.strip);
    assert.equal(l.strip.worst?.lag, 4000);
    assert.ok(l.strip.y0 <= size.h - 20 && l.strip.y0 - l.strip.h >= l.plot.y + l.plot.h);
    inside(l.figure!, size.w, 112, size.h);
    inside(l.across.text, size.w, 150, size.h);
    assert.ok(l.names!.read - l.names!.written >= 14);
    assert.ok(l.names!.read <= l.plot.y + l.plot.h);
  }
});

test('the horizontal arrow ends where the writes had reached what is read at the worst', () => {
  const l = layoutCumulative(answer(bump(150)), DEF);
  // Read at column 150: 11 000, written 40 columns earlier.
  assert.equal(l.across!.own, 40 * STEP);
  assert.equal(l.across!.cut, false);
  assert.equal(Math.round(l.across!.x1), Math.round(l.columns[110].x));
  assert.equal(l.across!.x2, l.columns[150].x);
  assert.equal(l.across!.y, l.columns[150].yRead);
  assert.equal(l.down!.y2, l.columns[150].yWritten);
  assert.equal(l.across!.behind, 6000);
  assert.equal(l.across!.upTo, false);
  assert.equal(layoutCumulative(answer(bump(150), { worst: { t: FROM + 150 * STEP, lag: 4000, behind: 12061, own: 40 * STEP } }), DEF).across!.upTo, true);
  // Between two columns the head stands between them; the duration is that of the answer.
  const half = layoutCumulative(answer(bump(150), { read: answer(bump(150)).read.map((v, i) => (i === 150 ? 11950 : v)) }), DEF);
  assert.ok(half.across!.x1 > half.columns[119].x && half.across!.x1 < half.columns[120].x);
  assert.equal(half.across!.own, 40 * STEP);
});

test('a start before the window cuts the arrow at the left edge, without a duration of its own', () => {
  const d = answer(bump(150));
  d.written = d.written.map((v) => v! + 40000);
  d.read = d.read.map((v) => v! + 40000);
  const l = layoutCumulative(d, DEF);
  assert.equal(l.across, null, 'a gap too thin for arrows');
  const early = layoutCumulative(answer(bump(20)), DEF);
  assert.equal(early.across!.cut, true);
  assert.equal(early.across!.x1, early.plot.x);
  assert.equal(early.across!.own, null);
  assert.equal(early.across!.upTo, false);
});

test('the worst in the first and in the last column: the texts stay in the frame', () => {
  for (const at of [0, N - 1]) {
    const lag = (i: number) => (i === at ? 9000 : 0);
    for (const size of [MINI, DEF, MAXI]) {
      const l = layoutCumulative(answer(lag), size);
      inside(l.figure!, size.w, 112, size.h);
      if (l.across) inside(l.across.text, size.w, 150, size.h);
    }
  }
});

test('a hole in the middle cuts the two curves, and a lone point is a dot', () => {
  const d = answer(bump(150));
  for (let i = 100; i < 120; i++) d.written[i] = d.read[i] = null;
  d.written[110] = 11000;
  d.read[110] = 10000;
  const l = layoutCumulative(d, DEF);
  assert.equal(l.written.split('M').length - 1, 2);
  assert.equal(l.read.split('M').length - 1, 2);
  assert.equal(l.gap.split('Z').length - 1, 2);
  assert.equal(l.dots.length, 2);
  assert.equal(l.columns[105].yRead, null);
});

test('the pointer over a missed collection reads the nearest point; in a long hole it reads nothing', () => {
  const d = answer(bump(150));
  for (const i of [60, ...Array.from({ length: 20 }, (_, k) => 100 + k)]) d.written[i] = d.read[i] = null;
  const l = layoutCumulative(d, DEF);
  assert.equal(hitCumulative(l, l.columns[60].x - 0.2), 59);
  assert.equal(hitCumulative(l, l.columns[60].x + 0.2), 61);
  assert.equal(hitCumulative(l, l.columns[101].x), 99);
  assert.equal(hitCumulative(l, l.columns[110].x), null);
});

test('reads under zero: the scale starts at the lowest, the ticks are round and hold zero', () => {
  const d = answer(() => 3000);
  const l = layoutCumulative(d, DEF);
  assert.equal(l.columns[0].yRead, l.plot.y + l.plot.h);
  assert.ok(l.yTicks.some((t) => t.v === 0));
  assert.equal(l.yTicks[1].v - l.yTicks[0].v, 10000);
});

test('caught up: flat, no figure, no arrow, a strip without a worst', () => {
  const l = layoutCumulative(answer((i) => (i === 40 ? 20 : 0), { worst: { t: FROM + 40 * STEP, lag: 20, behind: null, own: 0 } }), DEF);
  assert.equal(l.flat, true);
  assert.equal(l.figure, null);
  assert.equal(l.down, null);
  assert.equal(l.strip!.worst, null);
});

test('no answer, no point, share group, one column, no worst', () => {
  assert.equal(layoutCumulative(undefined, DEF).empty, true);
  assert.equal(layoutCumulative(answer(bump(1), { state: 'share' }), DEF).empty, true);
  assert.equal(layoutCumulative(answer(bump(1), { written: [null], read: [null] }), DEF).empty, true);
  const one = layoutCumulative(answer(() => 50, { written: [500], read: [100], worst: { t: FROM, lag: 400, behind: null, own: null } }), DEF);
  assert.equal(one.empty, false);
  assert.equal(one.columns[0].x, one.plot.x + one.plot.w);
  assert.equal(one.dots.length, 2);
  assert.equal(hitCumulative(one, one.plot.x), 0);
  const without = layoutCumulative(answer(bump(150), { worst: undefined }), DEF);
  assert.equal(without.figure, null);
  assert.equal(without.across, null);
  assert.equal(without.strip!.worst, null);
  assert.equal(without.flat, false);
});

test('marks: a zone for a stop, a place otherwise; texts that would touch are left out, the most recent kept', () => {
  const at = (i: number) => FROM + i * STEP;
  const marks = [
    { t: at(20), to: at(40), kind: 'stopped' as const, topic: '' },
    { t: at(199), to: at(200), kind: 'back' as const, topic: 'orders' },
    { t: at(203), to: at(204), kind: 'recreated' as const, topic: 'orders' },
  ];
  const l = layoutCumulative(answer(bump(150), { marks }), DEF);
  assert.ok(l.marks[0].x2 > l.marks[0].x1 && l.marks[0].text);
  assert.equal(l.marks[1].x1, l.columns[200].x);
  assert.equal(l.marks[1].x2, l.columns[200].x);
  assert.equal(l.marks[1].text, null);
  assert.ok(l.marks[2].text && l.marks[2].text.x + 50 <= l.plot.x + l.plot.w);
  assert.ok(layoutCumulative(answer(bump(150), { marks }), MINI).marks.every((m) => !m.text));
});

test('a stop is written where it starts, at the bottom when the figure of the worst takes the top, never over a text', () => {
  const at = (i: number) => FROM + i * STEP;
  // The reader stops at `from`: the worst is the last sample, its figure at the top right.
  const stop = (from: number) => {
    const read = Array.from({ length: 288 }, (_, i) => 1000 * Math.min(i, from));
    const written = Array.from({ length: 288 }, (_, i) => 1000 * i);
    const worst = { t: at(287), lag: 1000 * (287 - from), behind: null, own: (287 - from) * STEP };
    return layoutCumulative(answer(() => 0, { written, read, worst, marks: [{ t: at(from), to: at(287), kind: 'stopped' as const, topic: '' }] }), DEF);
  };
  const long = stop(60);
  assert.equal(long.figure!.anchor, 'end');
  assert.equal(long.marks[0].text!.x, long.marks[0].x1 + 54); // half of the text, after the start
  assert.ok(long.marks[0].text!.x + 50 < long.figure!.x - 112);
  const short = stop(220);
  assert.ok(short.marks[0].text!.y > short.figure!.y + 14);
  assert.ok(Math.abs(short.marks[0].text!.y - short.across!.text.y) >= 14 || short.marks[0].text!.x + 50 < short.across!.text.x - 150);
  assert.equal(stop(250).marks[0].text, null); // a zone thinner than the word, under the figure
});

test('times: round in the zone given; the column under the pointer, the worst one dated by its sample', () => {
  const l = layoutCumulative(answer(bump(150)), DEF, { zone: 120 });
  assert.deepEqual(l.xTicks.map((t) => (t.t + 7200) % 10800), l.xTicks.map(() => 0));
  assert.ok(l.xTicks.length >= 3);
  assert.equal(hitCumulative(l, l.columns[37].x + 0.2), 37);
  assert.equal(hitCumulative(l, 2), null);
  assert.equal(l.columns[150].t, FROM + 150 * STEP + 120);
  assert.equal(l.columns[37].t, FROM + 37 * STEP);
});

test('real widths of the texts: a longer one changes its side, a longer mark is left out sooner', () => {
  const widths = { figure: () => 300, across: () => 320, mark: () => 700 };
  const marks = [{ t: FROM, to: FROM + STEP, kind: 'back' as const, topic: 'orders' }];
  const d = answer(bump(150), { marks });
  const short = layoutCumulative(d, DEF);
  assert.equal(short.figure!.anchor, 'end');
  assert.equal(short.across!.text.anchor, 'start');
  assert.ok(short.marks[0].text);
  const long = layoutCumulative(d, DEF, { widths });
  assert.equal(long.figure!.anchor, 'start');
  assert.equal(long.across!.text.anchor, 'end');
  assert.ok(long.across!.text.x - 320 >= long.plot.x);
  assert.equal(long.marks[0].text, null);
});

test('a change of hour never gives the same time twice', () => {
  // Europe/Paris, 24 h around the night of the spring and of the autumn change, wide enough for a step of one hour.
  for (const from of [Date.UTC(2027, 2, 27, 12) / 1000, Date.UTC(2027, 9, 30, 12) / 1000]) {
    const l = layoutCumulative(answer(bump(150), { from }), { ...MAXI, w: 1800 }, { zone: 'Europe/Paris' });
    const times = l.xTicks.map((t) => t.t);
    assert.ok(times.length >= 20);
    assert.equal(new Set(times).size, times.length);
  }
});

test('the scale counts in whole messages, and never writes a negative zero', () => {
  const flow = (written: number[], read: number[]) => answer(() => 0, { written, read, worst: undefined });
  const all = (v: number) => Array.from({ length: N }, () => v);
  const one = all(1).map((v, i) => (i < 100 ? 0 : v));
  for (const d of [flow(all(0), all(0)), flow(one, all(0)), flow(all(20), all(-3))]) {
    const ticks = layoutCumulative(d, DEF).yTicks;
    assert.ok(ticks.length >= 2);
    for (const t of ticks) assert.ok(Number.isInteger(t.v) && !Object.is(t.v, -0), `tick ${t.v}`);
  }
});

test('the duration of the horizontal arrow is that of the answer, cut when it gives none', () => {
  const at = (own: number | null) => layoutCumulative(answer(bump(150), { worst: { t: FROM + 150 * STEP, lag: 4000, behind: 6000, own } }), DEF).across!;
  assert.equal(at(1234).own, 1234);
  assert.equal(at(1234).upTo, true);
  assert.equal(at(1234).cut, false);
  assert.equal(at(null).own, null);
  assert.equal(at(null).cut, true);
  assert.equal(at(null).upTo, false);
});

test('a small lag is not caught up when it is old or when the reader stopped', () => {
  const flat = (behind: number | null, lag = 20, marks: object[] = []) =>
    layoutCumulative(answer((i) => (i === 40 ? lag : 0), { worst: { t: FROM + 40 * STEP, lag, behind, own: 0 }, marks }), DEF).flat;
  const stopped = [{ t: FROM, to: FROM + STEP, kind: 'stopped', topic: '' }];
  assert.equal(flat(null), true);
  assert.equal(flat(300), true);
  assert.equal(flat(1200), false);
  assert.equal(flat(null, 20, stopped), false);
  assert.equal(flat(1200, 0, stopped), true);
});
