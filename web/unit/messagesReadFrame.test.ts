// The geometry of the reader of messages, over its sizes: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { frameOf, revealOf, scrollOf, ROW, TALL, type Frame, type Input } from '../src/pages/messages/read/frame.ts';

const measure = (s: string) => s.length * 7.1;
const AT = 1_000_000;
const input = (n: number, parts: number, more: Partial<Input> = {}): Input => ({
  width: 1131, height: 600,
  messages: Array.from({ length: n }, (_, i) => ({ timestamp: AT - i * 700, partition: (i * 7) % parts, offset: n - i, size: 100 + (i % 9) * 50, tall: i === 2 })),
  partitions: Array.from({ length: parts }, (_, i) => i),
  columns: Array.from({ length: 8 }, (_, i) => ({ name: `field${i}`, head: `field${i}`, texts: ['a value of some length', 'absent'], masked: i === 1 })),
  key: 'eu-west/checkout/k-266/7d1f3c52', groups: null, measure, ...more,
});

/** Nothing overlaps: the parts from left to right, the lines from top to bottom, the names and the columns side by side. */
function apart(f: Frame) {
  const { x } = f;
  const order = [x.rail0, x.rail1, x.time, x.lanes0, x.lanes1, x.read ?? x.lanes1, x.size, x.key, x.columns, x.end];
  assert.deepEqual(order, [...order].sort((a, b) => a - b), JSON.stringify(x));
  f.lines.forEach((l, i) => {
    assert.ok(l.y >= f.top && l.y + l.h <= f.bottom, `line ${l.i} out of the list`);
    if (i) assert.ok(l.y >= f.lines[i - 1].y + f.lines[i - 1].h);
    assert.ok(l.lane - f.chip / 2 >= x.lanes0 - 0.1 && l.lane + f.chip / 2 <= x.lanes1 + 0.1);
    assert.ok(l.at >= f.top && l.at <= f.bottom);
  });
  f.names.forEach((n, i) => i && assert.ok(n.x - f.names[i - 1].x >= 34, `names ${f.names[i - 1].partition} and ${n.partition}`));
  f.columns.forEach((c, i) => {
    if (i) assert.ok(c.x >= f.columns[i - 1].x + f.columns[i - 1].w - 0.2);
    assert.ok(c.x >= x.columns - 0.1 && c.x + c.w <= x.end + 12.2);
  });
  if (f.mark !== null) for (const l of f.lines) assert.ok(f.mark + 12.5 <= l.y + 0.1 || f.mark - 12.5 >= l.y + l.h - 0.1);
}

test('nothing overlaps from 1 to 1000 messages, 1 to 500 partitions and every width', () => {
  for (const n of [1, 100, 1000]) {
    for (const parts of [1, 24, 500]) {
      for (const width of [360, 970, 1131, 1600]) {
        for (const groups of [null, 0, 2, 40]) apart(frameOf(input(n, parts, { width, groups, mark: { partition: 0, offset: n } })));
      }
    }
  }
});

test('the rail holds every message, the list those that stand whole in the room', () => {
  const f = frameOf(input(1000, 24));
  assert.equal(f.rail.length, 1000);
  assert.equal(f.lines[0].i, 0);
  assert.equal(f.lines[2].h, TALL);
  assert.equal(f.lines[1].h, ROW);
  assert.equal(f.older, 1000 - f.lines.length);
  assert.equal(f.scrolls, 999 * ROW + TALL);
  assert.equal(f.rail[0].y, f.top + 8);
  assert.equal(f.rail[999].y, f.bottom - 8);
  assert.ok(f.shown!.h >= 12);
  // Scrolled, the list begins further down, the rail does not move.
  const g = frameOf(input(1000, 24, { scroll: 2600 }));
  assert.ok(g.lines[0].i > 90);
  assert.deepEqual(g.rail, f.rail);
  apart(g);
});

test('the same millisecond, one message, none', () => {
  const same = input(3, 1);
  same.messages = same.messages.map((m) => ({ ...m, timestamp: AT }));
  const f = frameOf(same);
  assert.deepEqual(f.rail.map((t) => t.y), [90, 90, 90]);
  apart(f);
  assert.equal(frameOf(input(1, 1)).lines.length, 1);
  const none = frameOf(input(0, 24));
  assert.deepEqual([none.lines, none.shown, none.older], [[], null, 0]);
});

test('the width holds more columns as it grows; below the least one the drawing keeps it', () => {
  const at = (width: number) => frameOf(input(10, 24, { width }));
  assert.ok(at(1600).columns.length > at(1131).columns.length);
  assert.ok(at(970).columns.length >= 1);
  assert.equal(at(360).width, 720);
  assert.equal(frameOf(input(10, 24, { width: 360, groups: 2 })).width, 940);
  // The reading went further than what it kept: the rail goes down to where it stopped.
  assert.ok(frameOf(input(10, 24, { oldest: AT - 3_600_000 })).rail[9].y < 100);
});

test('the scroll to a line shows it whole, in a short list and after taller lines', () => {
  for (const height of [260, 600]) {
    for (const i of [0, 2, 50, 99]) {
      const given = input(100, 24, { height });
      const scroll = scrollOf(frameOf(given), i);
      assert.ok(frameOf({ ...given, scroll }).lines.some((l) => l.i === i), `line ${i} at height ${height}`);
    }
  }
});

test('in JSON the partitions hold in one column of chips, with no column of fields', () => {
  for (const width of [360, 1131, 1600]) {
    for (const groups of [null, 2]) {
      const f = frameOf(input(20, 24, { width, groups, json: true }));
      apart(f);
      assert.equal(f.x.lanes1 - f.x.lanes0, f.chip + 6);
      assert.equal(new Set(f.lines.map((l) => l.lane)).size, 1);
      assert.deepEqual([f.columns, f.names], [[], []]);
      assert.ok(f.x.end - f.x.columns > frameOf(input(20, 24, { width, groups })).x.end - frameOf(input(20, 24, { width, groups })).x.columns);
    }
  }
});

test('the unfolded line takes half of the list at most, shows as soon as a part of it does, and is brought back whole', () => {
  const given = input(100, 24, { json: true, open: { i: 5, h: 340 } });
  const f = frameOf(given);
  const half = Math.floor((f.bottom - f.top) / 2);
  assert.equal(f.open!.h, half);
  assert.deepEqual(f.lines.filter((l) => l.open).map((l) => [l.i, l.h]), [[5, ROW + half]]);
  assert.equal(f.tops[6] - f.tops[5], ROW + half);
  assert.equal(f.scrolls, 99 * ROW + TALL + half);
  // Partly above, partly below the room: still there, unlike the other lines.
  for (const scroll of [f.tops[5] + 40, Math.max(0, f.tops[5] - (f.bottom - f.top) + 40)]) {
    assert.ok(frameOf({ ...given, scroll }).lines.some((l) => l.i === 5), `scrolled by ${scroll}`);
  }
  for (const scroll of [0, f.tops[5] + 40, 2000]) {
    const g = frameOf({ ...given, scroll: revealOf(f, 5, scroll) });
    const l = g.lines.find((x) => x.i === 5)!;
    assert.ok(l.y >= g.top && l.y + l.h <= g.bottom, `from ${scroll}`);
  }
  assert.ok(frameOf({ ...given, scroll: scrollOf(f, 5) }).lines.some((l) => l.i === 5));
  assert.equal(revealOf(f, 5, 0), Math.max(0, f.tops[5] + TALL + half - (f.bottom - f.top)));
});
