// Unit tests of the layout of the form candles: `npm run test:unit`. Dates are fixed; no clock, no zone of the machine.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { hitCandle, layoutCandles } from '../src/lib/dashboardCandles.ts';
import { chartUnit } from '../src/lib/dashboardChart.ts';

type Cell = { o: number; c: number; lo: number; hi: number } | null;
const T0 = Date.UTC(2026, 11, 21, 11) / 1000; // 12 h at UTC+1
const OPTS = { offset: 3600 };
const cell = (o: number, c: number, lo = Math.min(o, c), hi = Math.max(o, c)) => ({ o, c, lo, hi });
const data = (cells: Cell[], more: Partial<{ from: number; step: number; unit: string; worse: '' | 'up' | 'down' }> = {}) =>
  ({ from: T0, step: 3600, unit: 'messages', worse: 'up' as const, points: '' as const, cells, ...more });
const series = (n: number) => Array.from({ length: n }, (_, i) => cell(i * 10, (i + 1) * 10));
const SIZES = [{ w: 296, h: 136 }, { w: 456, h: 226 }, { w: 1376, h: 456 }];

test('no answer or only holes: empty', () => {
  for (const d of [undefined, data([]), data([null, null])]) {
    const l = layoutCandles(d, SIZES[1], OPTS);
    assert.equal(l.empty, true);
    assert.equal(l.candles.length, 0);
    assert.equal(l.note, null);
  }
});

test('three sizes, 24 and 30 candles: all inside the frame, bodies bounded, labels apart', () => {
  for (const size of SIZES) {
    for (const [n, step] of [[24, 3600], [30, 12 * 3600]]) {
      const l = layoutCandles(data(series(n), { step }), size, OPTS);
      assert.equal(l.candles.length, n);
      for (const k of l.candles) {
        assert.ok(k.body.x >= l.plot.x && k.body.x + k.body.w <= l.plot.x + l.plot.w);
        assert.ok(k.body.w <= 18 && k.body.h >= 2.5);
        assert.ok(k.y1 >= l.plot.y && k.y2 <= l.plot.y + l.plot.h + 1e-9);
      }
      assert.ok(l.ticks.length >= 2);
      for (let i = 1; i < l.ticks.length; i++) assert.ok(l.ticks[i].x - l.ticks[i - 1].x >= (step > 3 * 3600 ? 56 : 28) - 1e-9);
      for (const t of l.ticks) assert.ok(t.x >= l.plot.x && t.x <= l.plot.x + l.plot.w);
      for (const g of l.grid) assert.ok(g.y >= l.plot.y - 1e-9 && g.y <= l.plot.y + l.plot.h + 1e-9);
    }
  }
});

test('marks: round hours of the given clock, days beyond 3 h', () => {
  const hours = layoutCandles(data(series(24)), SIZES[1], OPTS);
  assert.deepEqual(hours.ticks.map((t) => [t.kind, t.hour]), [['hour', 12], ['hour', 18], ['hour', 0], ['hour', 6]]);
  assert.equal(hours.ticks[0].x, hours.plot.x);
  assert.equal(hours.ticks[2].date, '2026-12-22');
  const days = layoutCandles(data(series(30), { step: 12 * 3600 }), SIZES[2], OPTS);
  assert.ok(days.ticks.every((t) => t.kind === 'day' && t.hour === 0));
  assert.equal(days.ticks[0].date, '2026-12-22');
  assert.equal(days.ticks[0].weekday, 2);
});

test('a hole has no candle and no hit; the pointer finds its slice', () => {
  const l = layoutCandles(data([cell(1, 2), null, cell(2, 3)]), SIZES[1], OPTS);
  assert.deepEqual(l.candles.map((c) => c.index), [0, 2]);
  assert.equal(l.candles[1].t, T0 + 7200);
  const at = (i: number) => hitCandle(l, l.plot.x + (i + 0.5) * l.plot.slot, l.plot.y + 5);
  assert.equal(at(0)?.index, 0);
  assert.equal(at(1), null);
  assert.equal(at(2)?.index, 2);
  assert.equal(at(3), null);
  assert.equal(hitCandle(l, l.plot.x + 1, l.plot.y + l.plot.h + 5), null);
});

test('scale: from zero, from the lowest when negative, equal and null values stay finite', () => {
  const flat = layoutCandles(data([cell(5, 5), cell(5, 5)]), SIZES[1], OPTS);
  assert.ok(flat.candles.every((c) => c.sense === 'still' && c.body.h === 2.5));
  assert.equal(flat.grid[0].value, 0);
  assert.equal(flat.note, null);
  const zero = layoutCandles(data([cell(0, 0)]), SIZES[1], OPTS);
  assert.ok(Number.isFinite(zero.candles[0].body.y) && zero.grid.length > 0);
  const neg = layoutCandles(data([cell(-50, -10), cell(-10, 30)]), SIZES[1], OPTS);
  assert.ok(neg.grid.some((g) => g.value < 0));
  assert.ok(neg.candles[0].y2 <= neg.plot.y + neg.plot.h);
  const below = layoutCandles(data([cell(-50, -10)]), SIZES[1], OPTS);
  assert.ok(below.candles[0].y1 >= below.plot.y && below.candles[0].y2 <= below.plot.y + below.plot.h);
});

test('round graduations: whole counts, binary bytes', () => {
  const few = layoutCandles(data([cell(0, 2)]), SIZES[2], OPTS);
  assert.ok(few.grid.every((g) => Number.isInteger(g.value)));
  const mib = layoutCandles(data([cell(0, 700 * 1024 ** 2)], { unit: 'bytes per second' }), SIZES[1], OPTS);
  assert.deepEqual(mib.grid.map((g) => g.value / 1024 ** 2), [0, 200, 400, 600]);
});

test('sense of a candle, with and without a bad side', () => {
  const cells = [cell(10, 20), cell(20, 10), cell(1000, 1001)];
  const senses = (worse: '' | 'up' | 'down') => layoutCandles(data(cells, { worse }), SIZES[1], OPTS).candles.map((c) => c.sense);
  assert.deepEqual(senses('up'), ['worse', 'better', 'still']);
  assert.deepEqual(senses('down'), ['better', 'worse', 'still']);
  assert.deepEqual(senses(''), ['up', 'down', 'still']);
});

test('the strongest rise, or fall when down is bad: beside its candle, inside the frame, not in the mini size', () => {
  const inside = (l: ReturnType<typeof layoutCandles>) => {
    const n = l.note!;
    const x1 = n.anchor === 'end' ? n.x - 130 : n.x;
    assert.ok(x1 >= l.plot.x - 1e-9 && x1 + 130 <= l.plot.x + l.plot.w + 1e-9);
    assert.ok(n.y >= l.plot.y && n.y <= l.plot.y + l.plot.h);
  };
  const rest = Array.from({ length: 22 }, () => cell(10, 11));
  const first = layoutCandles(data([cell(0, 90), ...rest, cell(10, 5)]), SIZES[1], OPTS);
  assert.deepEqual([first.note?.index, first.note?.delta, first.note?.anchor], [0, 90, 'start']);
  inside(first);
  const last = layoutCandles(data([cell(90, 10), ...rest, cell(10, 80)]), SIZES[1], OPTS);
  assert.deepEqual([last.note?.index, last.note?.delta, last.note?.anchor], [23, 70, 'end']);
  inside(last);
  const fall = layoutCandles(data([cell(90, 10), ...rest, cell(10, 80)], { worse: 'down' }), SIZES[1], OPTS);
  assert.deepEqual([fall.note?.index, fall.note?.delta], [0, -80]);
  inside(fall);
  assert.equal(layoutCandles(data([cell(0, 90)]), SIZES[0], OPTS).note, null);
  assert.equal(layoutCandles(data([cell(90, 0)], { worse: '' }), SIZES[1], OPTS).note, null);
});

test('a wide figure of the scale widens the left margin, and the last day label stays inside', () => {
  const size = { w: 456, h: 226 };
  const wide = layoutCandles(data(series(24)), size, { ...OPTS, labelWidth: () => 70 });
  assert.equal(wide.plot.x, 79);
  assert.equal(wide.candles[0].x, wide.plot.x + wide.plot.slot / 2);
  assert.equal(wide.plot.x + wide.plot.w, size.w - 16);
  assert.equal(layoutCandles(data(series(24)), size, { ...OPTS, labelWidth: () => 20 }).plot.x, 58);
  // The last midnight is one hour before the end.
  const late = layoutCandles(data(series(30), { from: Date.UTC(2026, 11, 7, 11) / 1000, step: 12 * 3600 }), size, OPTS);
  assert.ok(late.ticks.every((t) => t.labelX <= size.w - 28 && t.labelX <= t.x));
});

test('the key: beside the candles when there is room, nothing over them; none otherwise', () => {
  const size = { w: 1376, h: 456 };
  const l = layoutCandles(data(series(24)), size, { ...OPTS, key: 60 });
  assert.ok(l.key);
  assert.ok(l.candles.every((c) => c.body.x + c.body.w < l.key!.fallName.x - 30));
  assert.ok(l.key!.max.x + 60 <= size.w);
  assert.ok(l.key!.rise.y1 >= l.plot.y && l.key!.fall.y2 <= l.plot.y + l.plot.h);
  assert.equal(layoutCandles(data(series(24)), SIZES[1], { ...OPTS, key: 60 }).key, null);
  assert.equal(layoutCandles(data(series(24)), size, OPTS).key, null);
});

test('the smallest block says so by its cells: no text of the move, whatever its pixels', () => {
  const size = { w: 456, h: 166 };
  assert.equal(layoutCandles(data(series(24)), size, { ...OPTS, cells: { w: 4, h: 2 } }).note, null);
  assert.ok(layoutCandles(data(series(24)), size, { ...OPTS, cells: { w: 6, h: 3 } }).note);
});

test('the text of the move moves away from the candles it would cover', () => {
  const cells = [...Array.from({ length: 11 }, () => cell(50, 50)), cell(50, 52, 0, 100), ...Array.from({ length: 12 }, () => cell(50, 50))];
  const l = layoutCandles(data(cells), SIZES[2], { ...OPTS, noteWidth: () => 90 });
  const n = l.note!;
  const x0 = n.anchor === 'end' ? n.x - 90 : n.x;
  assert.ok(l.candles.every((k) => k.body.x + k.body.w <= x0 || k.body.x >= x0 + 90 || k.y2 <= n.y - 12 || k.y1 >= n.y + 4));
});

// The figures of the scale as BlockCandles writes them: `value` for a percentage, `short` of lib/chart otherwise. Neither imports
// here (they depend on the state of the preferences): their rounding is written again, unit by unit.
function written(v: number, unit: string): string {
  const fmt = (x: number, d: number) => x.toLocaleString('en-GB', { maximumFractionDigits: d });
  const bytes = (n: number) => {
    const names = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'];
    let i = 0;
    for (; n >= 1024 && i < names.length - 1; i++) n /= 1024;
    return `${fmt(n, n < 10 && i > 0 ? 1 : 0)} ${names[i]}`;
  };
  switch (chartUnit(unit)) {
    case 'bytes':
      return bytes(v);
    case 'bytes/s':
      return `${bytes(v)}/s`;
    case 'seconds': {
      const s = Math.round(v);
      if (s < 60) return `${s} s`;
      if (s < 3600) return `${Math.floor(s / 60)} min`;
      const h = Math.floor(s / 3600);
      if (h < 24) return `${h} h ${Math.floor((s % 3600) / 60)}`;
      return `${Math.floor(h / 24)} d ${h % 24} h`;
    }
    case 'percent':
      return `${fmt(v, 1)} %`;
    case 'ms':
      return `${fmt(Math.round(v), 0)} ms`;
    case 'rate':
      return `${fmt(v, 1)}/s`;
    default:
      if (v >= 1000) return `${fmt(v / 1000, v >= 10_000 ? 0 : 1)} k`;
      return fmt(v, v < 10 ? 1 : 0);
  }
}

// The units of internal/dashboard/catalogue.go, one per way of writing.
const UNITS = [
  'bytes', 'bytes (all replicas)', 'bytes per second', 'bytes per second (estimated)', 'messages', 'messages per second',
  'messages per second (committed)', 'seconds', 'milliseconds (99th percentile)', 'percent busy', 'percent used', 'changes per second',
  'commits per second', 'requests per second', 'groups', 'partitions', 'partitions led', 'replicas', 'requests queued',
];

test('two graduations never read the same, whatever the unit and the size', () => {
  const tops = [0.3, 0.9, 3, 9, 12, 45, 70, 90, 100, 130, 700, 1100, 2500, 6000, 12_000, 90_000, 1e6, 5e7, 1e9];
  for (const unit of UNITS) {
    for (const max of tops) {
      for (const size of SIZES) {
        const grid = layoutCandles(data([cell(0, max)], { unit }), size, OPTS).grid;
        const texts = grid.map((g) => written(g.value, unit));
        assert.equal(new Set(texts).size, texts.length, `${unit}, up to ${max}: ${texts.join(' | ')}`);
        assert.ok(!texts.some((s) => s.startsWith('-0 ') || s === '-0'), `${unit}, up to ${max}`);
      }
    }
  }
});

test('the steps of each family', () => {
  const values = (unit: string, max: number, lo = 0) => layoutCandles(data([cell(0, max, lo, max)], { unit }), SIZES[2], OPTS).grid.map((g) => g.value);
  assert.deepEqual(values('seconds', 6000), [0, 1800, 3600, 5400]);
  assert.deepEqual(values('seconds', 80), [0, 30, 60]);
  assert.deepEqual(values('seconds', 100), [0, 60]); // 90 would read "1 min", as 60
  assert.deepEqual(values('milliseconds (99th percentile)', 9), [0, 5]);
  assert.deepEqual(values('requests per second', 0.9), [0, 0.5]);
  assert.deepEqual(values('messages per second', 45), [0, 20, 40]);
  assert.deepEqual(values('bytes', 700), [0, 200, 400, 600]);
  // No "-0" below zero.
  assert.ok(values('messages', 10, -1).every((v) => !Object.is(v, -0)));
});
