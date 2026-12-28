// Unit tests of the layout of the form marimekko: `npm run test:unit`. Data written here; no DOM, no clock.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { hitMarimekko, layoutMarimekko, type MarimekkoLayout } from '../src/lib/dashboardMarimekko.ts';

const MINI = { w: 296, h: 150 };
const DEF = { w: 600, h: 300 };
const MAXI = { w: 1200, h: 460 };

// Brokers 1 and 2 on rack a, 3 and 4 on rack b; broker 4 holds nothing.
const parts = [
  { name: '1', rack: 'a', empty: false },
  { name: '2', rack: 'a', empty: false },
  { name: '3', rack: 'b', empty: false },
  { name: '4', rack: 'b', empty: true },
];
const topic = (name: string, bytes: number[], gap: '' | 'missing' | 'kept' = '', hot: number[] = []) => ({
  name,
  bytes: bytes.reduce((s, b) => s + b, 0),
  gap,
  cells: bytes.map((b, i) => ({ bytes: b, hot: hot.includes(i) })),
});
const data = (topics: ReturnType<typeof topic>[], p = parts, by: 'broker' | 'rack' = 'broker') => ({ by, unit: 'bytes', parts: p, topics });
const two = data([topic('big', [300, 300, 600, 0], '', [2]), topic('small', [100, 100, 200, 0])]);
// One topic that crushes eleven others.
const twelve = data([topic('huge', [9000, 9000, 9000, 0]), ...Array.from({ length: 11 }, (_, i) => topic(`t${i}`, [20, 20, 20, 0]))]);

const near = (a: number, b: number) => assert.ok(Math.abs(a - b) < 1e-6, `${a} is not ${b}`);

/** In every column the cells and the gaps between racks fill the height, and nothing leaves the drawing. */
function check(l: MarimekkoLayout, size: { w: number; h: number }) {
  for (const c of l.columns) {
    const racks = new Set(c.cells.map((x) => x.rack)).size;
    const last = c.cells[c.cells.length - 1];
    assert.ok(c.x >= 0 && c.x + c.w <= size.w);
    assert.ok(last.y + last.h <= size.h);
    if (racks === new Set(l.columns.flatMap((k) => k.cells.map((x) => x.rack))).size) {
      near(c.cells.reduce((s, x) => s + x.h, 0), l.grid.h - 6 * (racks - 1));
    }
  }
}

test('no data, no topic, no byte: empty', () => {
  assert.equal(layoutMarimekko(undefined, DEF).empty, true);
  assert.equal(layoutMarimekko(data([]), DEF).empty, true);
  assert.equal(layoutMarimekko(data([topic('z', [0, 0, 0, 0])]), DEF).empty, true);
});

test('two topics at three sizes: widths by size, heights by broker, a zero cell is not drawn', () => {
  for (const [size, mode] of [[MINI, 'mini'], [DEF, 'default'], [MAXI, 'maxi']] as const) {
    const l = layoutMarimekko(two, size);
    assert.equal(l.mode, mode);
    check(l, size);
    const [a, b] = l.columns;
    near(a.w / b.w, 3);
    near(b.x - (a.x + a.w), 3);
    assert.deepEqual(a.cells.map((c) => c.name), ['1', '2', '3']);
    near(a.cells[2].h / a.cells[0].h, 2);
    near(a.cells[1].y - (a.cells[0].y + a.cells[0].h), 0);
    near(a.cells[2].y - (a.cells[1].y + a.cells[1].h), 6);
    assert.equal(a.cells[2].hot, true);
    assert.deepEqual(l.racks.map((r) => [r.name, r.empty]), [['a', []], ['b', ['4']]]);
  }
});

test('mini has no text in the cells and no share of the racks', () => {
  const l = layoutMarimekko(two, MINI);
  assert.ok(l.columns.every((c) => c.cells.every((x) => !x.showName && x.pct === '')));
  assert.ok(l.racks.every((r) => r.share === null));
});

test('racks: their share, and labels that do not overlap', () => {
  const l = layoutMarimekko(two, DEF);
  near(l.racks[0].share ?? 0, 0.5);
  assert.ok(l.racks[1].y - l.racks[0].y >= ((l.racks[0].lines + l.racks[1].lines) * 14) / 2);
  // The first topic is almost only on rack a: the labels are pushed apart.
  const s = layoutMarimekko(data([topic('x', [500, 500, 1, 0])]), DEF);
  assert.ok(s.racks[1].y - s.racks[0].y >= 35);
  assert.ok(s.racks[1].y + (s.racks[1].lines * 14) / 2 <= s.grid.y + s.grid.h);
});

test('twelve topics, one crushing: the small ones are summed in one column', () => {
  for (const size of [MINI, DEF]) {
    const l = layoutMarimekko(twelve, size);
    check(l, size);
    assert.equal(l.columns.length, 2);
    const rest = l.columns[1];
    assert.equal(rest.name, '');
    assert.equal(rest.others.length, 11);
    assert.equal(rest.bytes, 660);
    assert.deepEqual(rest.cells.map((c) => c.bytes), [220, 220, 220]);
  }
});

test('the head of the last column stays inside, however thin: the others with their count, a topic with its name or not at all', () => {
  const wide = (s: string) => s.length * 7.5;
  for (const small of [1, 20, 200, 700]) {
    const seven = Array.from({ length: 7 }, (_, i) => topic(`t${i}`, [small, small, small, 0]));
    for (const topics of [seven, [topic('orders.created.dlq', [small, small, small, 0])]]) {
      for (const size of [MINI, DEF, { w: 1180, h: 400 }]) {
        const l = layoutMarimekko(data([topic('huge', [9000, 9000, 9000, 0]), ...topics]), size);
        const end = l.columns[l.columns.length - 1];
        const at = `${small} at ${size.w}`;
        check(l, size);
        if (end.others.length) assert.ok(end.nameWidth > 0 && end.nameX + Math.max(end.nameWidth, wide(`+${end.others.length}`)) / 2 <= size.w + 0.01, `${at}: starts at ${end.nameX}`);
        else assert.ok(end.nameWidth === 0 ? end.w < 40 : end.nameWidth === end.w && end.nameX + end.w / 2 <= size.w, `${at}: room of ${end.nameWidth}`);
      }
    }
  }
});

test('a single small column stays as it is', () => {
  const l = layoutMarimekko(data([topic('big', [900, 900, 900, 0]), topic('tiny', [1, 1, 1, 0])]), DEF);
  assert.deepEqual(l.columns.map((c) => [c.name, c.others.length]), [['big', 0], ['tiny', 0]]);
  assert.ok(l.columns[1].w < 30);
});

test('the head: the same height whatever the widths, a name alone under 90 px', () => {
  const wide = layoutMarimekko(two, DEF);
  assert.ok(wide.columns.every((c) => !c.narrow && c.nameWidth === c.w));
  const l = layoutMarimekko(data([topic('big', [800, 800, 800, 0]), topic('slim', [100, 100, 100, 0])]), DEF);
  assert.deepEqual(l.columns.map((c) => c.narrow), [false, true]);
  assert.equal(l.grid.y, wide.grid.y);
  assert.ok(l.columns[1].nameWidth > 0);
  // Its name stands just above it, lower than the names that have their size under them.
  assert.ok(l.columns[1].nameY > l.columns[0].nameY && l.columns[1].nameY < l.grid.y);
});

test('text of a cell: name and percentage, the percentage alone, or nothing', () => {
  const rack = [{ name: 'a-long-rack-name', rack: 'a-long-rack-name', empty: false }];
  const wide = layoutMarimekko(data([topic('x', [100])], rack, 'rack'), DEF);
  assert.deepEqual([wide.columns[0].cells[0].showName, wide.columns[0].cells[0].pct], [true, '100 %']);
  const l = layoutMarimekko(data([topic('big', [800]), topic('slim', [100])], rack, 'rack'), DEF);
  const slim = l.columns[1].cells[0];
  assert.deepEqual([slim.showName, slim.pct], [false, '100 %']);
  const none = layoutMarimekko(two, DEF, { measure: () => 10000 });
  assert.ok(none.columns.every((c) => c.cells.every((x) => !x.showName && x.pct === '')));
});

test('a topic of one partition: one cell of the whole height', () => {
  const l = layoutMarimekko(data([topic('one', [500, 0, 0, 0])]), DEF);
  assert.equal(l.columns[0].cells.length, 1);
  near(l.columns[0].cells[0].h, l.grid.h - 6);
  assert.equal(l.columns[0].cells[0].pct, '100 %');
});

test('a column with a gap has no percentage, and the others keep the gap', () => {
  const l = layoutMarimekko(data([topic('m', [300, 300, 300, 0], 'missing'), topic('k', [300, 300, 300, 0], 'kept')]), DEF);
  assert.deepEqual(l.columns.map((c) => c.gap), ['missing', 'kept']);
  assert.ok(l.columns.every((c) => c.cells.every((x) => x.pct === '' && x.showName)));
  const s = layoutMarimekko(data([topic('big', [9000, 9000, 9000, 0]), topic('a', [1, 1, 1, 0], 'kept'), topic('b', [1, 1, 1, 0], 'missing')]), DEF);
  assert.equal(s.columns[1].gap, 'missing');
});

test('one rack, no rack, and racks as parts', () => {
  const one = parts.map((p) => ({ ...p, rack: 'a' }));
  const o = layoutMarimekko(data([topic('x', [1, 1, 1, 0])], one), DEF);
  check(o, DEF);
  assert.equal(o.racks.length, 1);
  assert.equal(o.racks[0].share, 1);
  const none = parts.map((p) => ({ ...p, rack: '', empty: false }));
  const n = layoutMarimekko(data([topic('x', [1, 1, 1, 0])], none), DEF);
  assert.deepEqual([n.racks, n.labelWidth, n.grid.x], [[], 0, 0]);
  const racks = [{ name: 'a', rack: 'a', empty: false }, { name: 'b', rack: 'b', empty: true }, { name: 'c', rack: 'c', empty: false }];
  const r = layoutMarimekko(data([topic('x', [1, 0, 1])], racks, 'rack'), DEF);
  assert.deepEqual(r.columns[0].cells.map((c) => c.name), ['a', 'c']);
  assert.deepEqual(r.racks[1].empty, ['b']);
});

test('the labels get the room of the line of the empty parts', () => {
  const short = layoutMarimekko(two, DEF);
  const long = layoutMarimekko(two, DEF, { emptyText: (names) => `${names.join(', ')} empty` });
  assert.ok(long.labelWidth > short.labelWidth);
});

test('a hot broker says its times the equal share, unless a broker of the rack holds nothing', () => {
  const l = layoutMarimekko(data([topic('full', [100, 300, 100, 100], '', [1]), topic('holed', [100, 100, 300, 0], '', [2])]), DEF);
  assert.deepEqual(l.columns[0].cells.map((c) => c.times), [null, 1.5, null, null]);
  assert.equal(l.columns[1].cells[2].times, null);
});

test('a narrow column of brokers writes the percentages in all its cells or in none', () => {
  // 1 % and 98 % share a column of which only the narrower text would leave 12 px beside the broker.
  const t = data([topic('big', [800, 800, 800, 0]), topic('slim', [9, 100, 100, 0])]);
  const measure = (s: string) => s.length * 7.5;
  const slimOf = (w: number) => layoutMarimekko(t, { w, h: 2000 }, { measure }).columns[1];
  const at = (width: number) => {
    for (let w = 360; w < 2000; w++) if (slimOf(w).w >= width) return slimOf(w);
    throw new Error('no such width');
  };
  // "1" + "4 %" fits from 7.5 + 22.5 + 26 = 56 px, "1" + "48 %" from 63.5 px.
  const narrow = at(58);
  assert.ok(narrow.w < 63);
  assert.deepEqual(narrow.cells.map((c) => [c.showName, c.pct]), [[true, ''], [true, ''], [true, '']]);
  assert.deepEqual(at(64).cells.map((c) => c.pct), ['4 %', '48 %', '48 %']);
  const none = layoutMarimekko(t, DEF, { measure: () => 10000 }).columns[1];
  assert.ok(none.cells.every((c) => !c.showName && c.pct === ''));
});

test('the cell under the pointer', () => {
  const l = layoutMarimekko(two, DEF);
  const [a] = l.columns;
  const c = a.cells[1];
  assert.equal(hitMarimekko(l, c.x + 1, c.y + 1)?.cell, c);
  assert.equal(hitMarimekko(l, c.x + 1, 2)?.column, a);
  assert.equal(hitMarimekko(l, c.x + 1, 2)?.cell, null);
  assert.equal(hitMarimekko(l, a.x + a.w + 1.5, c.y + 1), null);
  assert.equal(hitMarimekko(l, 0, c.y + 1), null);
});

test('topics of no byte, one beside a big one and two gathered: finite widths and heights, no cell', () => {
  const none = [0, 0, 0, 0];
  for (const topics of [[topic('big', [9, 9, 9, 0]), topic('void', none)], [topic('big', [9, 9, 9, 0]), topic('v1', none), topic('v2', none)]]) {
    const l = layoutMarimekko(data(topics), DEF);
    assert.deepEqual(l.columns.map((c) => [c.name, c.cells.length]), [['big', 3], [topics.length === 2 ? 'void' : '', 0]]);
    assert.ok(l.columns.every((c) => [c.x, c.w, c.nameWidth].every(Number.isFinite) && c.cells.every((x) => Number.isFinite(x.h))));
    assert.ok(l.racks.every((r) => Number.isFinite(r.y) && Number.isFinite(r.share)));
    assert.equal(hitMarimekko(l, l.columns[1].x, l.grid.y + 1)?.cell ?? null, null);
  }
});

test('a missing size leaves the racks without their share', () => {
  const l = layoutMarimekko(data([topic('big', [300, 300, 300, 0]), topic('m', [300, 300, 0, 0], 'missing')]), DEF);
  assert.deepEqual(l.racks.map((r) => [r.share, r.lines]), [[null, 1], [null, 2]]);
  const k = layoutMarimekko(data([topic('big', [300, 300, 600, 0], 'kept')]), DEF);
  assert.deepEqual(k.racks.map((r) => r.share), [0.5, 0.5]);
});
