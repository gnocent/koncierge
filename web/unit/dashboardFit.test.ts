// Unit tests of the fit of an indicator to its cell: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { CARD_MIN, compactNumber, diskSpread, fitClusterGrid, fitHead, fitIndicator, fitRows, gridColumns, heatLabelRem, heatValueRem, minMiniWidth, titleNames, trendSense } from '../src/lib/dashboardFit.ts';
import { layoutMiniature } from '../src/lib/fleetMiniature.ts';

const big = '1 845 744';

test('2x1: the figure fits whole, the curve stands on the right', () => {
  const f = fitIndicator(200, 62, big, { series: true, label: false });
  assert.equal(f.curve, 'right');
  assert.equal(f.abbreviated, false);
  assert.ok(f.font >= 18 && f.font * 0.6 * big.length + f.curveW + 8 <= 200);
  assert.ok(f.curveW >= 36);
});

test('3x1: wide cell, curve on the right and bigger figure', () => {
  const a = fitIndicator(200, 62, big, { series: true, label: false });
  const b = fitIndicator(315, 62, big, { series: true, label: false });
  assert.equal(b.curve, 'right');
  assert.ok(b.curveW > a.curveW);
});

test('4x2: two rows, the curve takes the right column over the whole body, trend shown', () => {
  // Was: the curve under the figure, 430 wide. The validated sketch puts it on the right, at least 40 % of the width.
  const f = fitIndicator(430, 180, big, { series: true, label: false });
  assert.equal(f.curve, 'right');
  assert.ok(f.curveW >= 430 * 0.4, String(f.curveW));
  assert.equal(f.curveH, 180);
  assert.ok(f.font >= 40, String(f.font));
  assert.ok(f.font * 0.6 * big.length + 8 + f.curveW <= 430);
  assert.equal(f.trend, true);
});

const rich = { short: '35,4 M', series: true, label: false, lines: { trend: 12, exact: 28, owner: 24, ref: 20 } };

test('2x1 lines: the figure and, if it fits, the pill; nothing else', () => {
  const f = fitIndicator(200, 62, '35 393 343', rich);
  assert.equal(f.trend, true);
  assert.deepEqual([f.exact, f.owner, f.ref], [false, false, false]);
  assert.equal(f.curve, 'right');
});

test('3x1 lines: the cell is wider, not higher: one line still, and it says whose figure it is; the pill goes in the bubble', () => {
  const f = fitIndicator(315, 62, '35 393 343', rich);
  assert.equal(f.trend, false);
  assert.deepEqual([f.exact, f.owner, f.ref], [false, true, false]);
});

test('4x2 lines: the owner and the reference fit on the left, the curve keeps its column', () => {
  const f = fitIndicator(430, 180, big, { ...rich, short: undefined });
  assert.equal(f.curve, 'right');
  assert.equal(f.abbreviated, false);
  assert.equal(f.trend, true);
  assert.deepEqual([f.exact, f.owner, f.ref], [false, true, true]);
  assert.ok(f.curveW >= 430 * 0.4 && f.curveH >= 90);
});

test('two rows give lines up reference first, then the exact value, the owner last', () => {
  const at = (h: number) => fitIndicator(240, h, '1 845 744 123', { short: '1,8 Md', series: true, label: false, lines: { trend: 12, exact: 12, owner: 10, ref: 12 } });
  const tall = at(200);
  assert.deepEqual([tall.exact, tall.owner, tall.ref], [true, true, true]);
  const seen = [200, 130, 110, 100, 92].map((h) => at(h));
  for (const f of seen) {
    assert.equal(f.curve, 'right');
    if (f.ref) assert.ok(f.exact && f.owner, 'ref kept without the others');
    if (f.exact) assert.ok(f.owner, 'exact kept without owner');
  }
  assert.ok(seen.some((f) => f.owner && !f.exact && !f.ref), 'the owner stays alone at some height');
});

test('one row: the owner goes before the reference when one line fits', () => {
  const f = fitIndicator(315, 90 - 1, '35 393 343', { ...rich, lines: { trend: 12, owner: 24, ref: 20 } });
  assert.ok(!f.ref || f.owner);
});

test('one row: the tile says who holds the maximum, beside the pill or in its place', () => {
  const at = (w: number) => fitIndicator(w, 59, '769 Gio', { max: 24, series: true, label: false, lines: { trend: 16, owner: 8, ref: 20 } });
  const wide = at(306);
  assert.deepEqual([wide.owner, wide.trend, wide.beside], [true, true, true]);
  assert.ok(wide.curveW >= 72, `a curve that can be read: ${wide.curveW}`);
  const narrow = at(220);
  assert.deepEqual([narrow.owner, narrow.trend, narrow.beside], [true, false, false]);
  // Without an owner to name, the pill keeps its line.
  const none = fitIndicator(306, 59, '3,1 Mio/s', { max: 24, series: true, label: false, lines: { trend: 16, ref: 20 } });
  assert.deepEqual([none.owner, none.trend, none.beside], [false, true, false]);
});

test('lines are given up in order: reference, owner, exact value; the exact value only under an abbreviated figure', () => {
  // A narrow cell forces the short figure; the room then lets one, two, three lines in, in the reverse order of the give-up.
  const at = (h: number) => fitIndicator(120, h, '1 845 744 123', { short: '1,8 Md', series: true, label: false, lines: { trend: 12, exact: 12, owner: 10, ref: 12 } });
  const order = [160, 120, 100].map((h) => at(h));
  for (const f of order) assert.equal(f.abbreviated, true);
  for (const f of order) {
    if (f.ref) assert.ok(f.owner, 'ref kept without owner');
    if (f.owner) assert.ok(f.exact, 'owner kept without exact value');
  }
  assert.ok(order[0].exact && order[0].owner && order[0].ref, 'all three at the tallest');
  assert.ok(order.some((f) => f.exact && !f.owner), 'only the exact value at some height');
});

test('a line wider than the cell is left out, never cut', () => {
  const f = fitIndicator(100, 180, '35 393 343', { short: '35,4 M', series: true, label: false, lines: { trend: 12, exact: 40, owner: 40, ref: 40 } });
  assert.deepEqual([f.exact, f.owner, f.ref], [false, false, false]);
});

test('a figure too long for the smallest font is shortened, never cut', () => {
  const f = fitIndicator(100, 40, '1 845 744 123', { short: '1,8 Md', series: false, label: false });
  assert.equal(f.abbreviated, true);
  assert.equal(f.text, '1,8 Md');
  assert.ok(f.font * 0.6 * f.text.length <= 100);
});

test('no series: no curve, the figure takes the cell', () => {
  const f = fitIndicator(200, 100, '42', { series: false, label: false });
  assert.equal(f.curve, 'none');
  assert.equal(f.trend, false);
  assert.ok(Math.abs(f.font - 75) < 1e-9);
});

test('compact notation and grid of cells', () => {
  assert.equal(compactNumber(1_800_000, 'en'), '1.8M');
  assert.equal(gridColumns(1, 400, 100), 1);
  assert.equal(gridColumns(3, 600, 100), 3);
  assert.equal(gridColumns(4, 200, 300), 1);
});

test('fitRows: every row fits, the pitch fills the height with no maximum', () => {
  assert.deepEqual(fitRows(300, 3, 28, 0), { shown: 3, more: 0, pitch: 100 });
});

test('fitRows: a row more is kept for the "+ N" line when the server set rows apart', () => {
  assert.deepEqual(fitRows(200, 3, 28, 5), { shown: 3, more: 5, pitch: 50 });
});

test('fitRows: too many rows are cut from the end, one row less, and counted with the aside', () => {
  const f = fitRows(100, 10, 28, 2);
  assert.equal(f.shown, 2);
  assert.equal(f.more, 10);
  assert.ok(Math.abs(f.pitch * (f.shown + 1) - 100) < 1e-9);
});

test('fitRows: at least one row is shown, an unmeasured box shows all', () => {
  assert.equal(fitRows(20, 5, 28, 0).shown, 1);
  assert.equal(fitRows(20, 5, 28, 0).more, 4);
  assert.deepEqual(fitRows(0, 5, 28, 1), { shown: 5, more: 1, pitch: 28 });
});

test('cluster cards: one cluster takes the whole block, three stand side by side when the block is wide', () => {
  assert.deepEqual(fitClusterGrid(440, 300, 1), { cols: 1, shown: 1, more: 0, cardW: 440, cardH: 300 });
  assert.equal(fitClusterGrid(900, 220, 3).cols, 3);
});

test('cluster cards: thirteen clusters all keep a readable card; in a small block the last ones are counted', () => {
  const all = fitClusterGrid(900, 420, 13);
  assert.equal(all.shown, 13);
  assert.ok(all.cardH >= CARD_MIN && all.cardW >= 220 && all.cols * all.cardW <= 900);
  const few = fitClusterGrid(440, 150, 13);
  assert.equal(few.shown + few.more, 13);
  assert.ok(few.more > 0 && few.cardH >= CARD_MIN);
});

test('a cell shorter than 21 px: the font never goes above the cell', () => {
  const f = fitIndicator(200, 12, big, { series: false, label: false });
  assert.ok(f.font <= 12 && f.font > 0);
});

test('a cell narrower than 44 px: the font is never negative', () => {
  for (const w of [0, 10, 30, 43]) {
    const f = fitIndicator(w, 60, big, { short: '1,8 M', series: true, label: true });
    assert.ok(f.font > 0, `w=${w} font=${f.font}`);
  }
});

test('head: the bar replaces the pastille, then the title, then shrinks; never wider than the room', () => {
  assert.deepEqual(fitHead(0, { goW: 14, pcW: 40 }), { mode: 'all', level: 0 });
  assert.deepEqual(fitHead(400, { goW: 14, pcW: 40 }), { mode: 'all', level: 0 });
  assert.deepEqual(fitHead(210, { goW: 14, pcW: 40 }), { mode: 'nopc', level: 0 });
  assert.deepEqual(fitHead(160, { goW: 14, pcW: 40 }), { mode: 'bar', level: 0 });
  assert.deepEqual(fitHead(130, { goW: 14, pcW: 40 }), { mode: 'bar', level: 1 });
  assert.deepEqual(fitHead(100, { goW: 14, pcW: 0 }), { mode: 'bar', level: 2 });
});

test('head: the measured bar wins over its estimate, so the title keeps its room', () => {
  // 210 px leave the estimated bar (126) and 48 px of title, not a bar measured at 160.
  assert.deepEqual(fitHead(210, { goW: 14, pcW: 0 }), { mode: 'all', level: 0 });
  assert.deepEqual(fitHead(210, { goW: 14, pcW: 0, barW: 160 }), { mode: 'bar', level: 0 });
});

test('miniature: every rack name stands whole before its dot in the narrowest drawing', () => {
  const topology = { racks: ['par1-rack-a', 'par1-rack-b', 'par1-rack-c'].map((name, r) => ({ name, hosts: [{ name: `h${r}`, brokers: [{ id: r + 1, online: true }] }] })) };
  for (const rack of layoutMiniature(topology, minMiniWidth(topology)).racks) assert.ok(8 + rack.name.length * 7.2 <= rack.w - 14, `${rack.name} in ${rack.w}`);
});

test('heat: the names column is computed on the 14 px root, 40 % of the block at most', () => {
  assert.equal(heatLabelRem(1000, 10), (10 * 5.4 + 8) / 14);
  assert.equal(heatLabelRem(100, 40), 40 / 14);
  assert.equal(heatLabelRem(0, 40), 9);
  assert.equal(heatLabelRem(1000, 0), 2.6);
});

test('heat: the values column grows to the longest value, never under 5.6 rem', () => {
  assert.equal(heatValueRem(4), 5.6);
  assert.ok(heatValueRem(16) * 14 >= 16 * 6 + 7);
});

test('a title names an object as a whole word', () => {
  assert.equal(titleNames('Broker 10 disk', '1'), false);
  assert.equal(titleNames('Broker 10 disk', '10'), true);
  assert.equal(titleNames('Broker 1, 10', '1'), true);
  assert.equal(titleNames('Disk (a.b)', 'a.b'), true);
  assert.equal(titleNames('Disk', ''), false);
});

test('a gap that rounds to zero is steady, not « +0 »', () => {
  const brief = (v: number) => String(Math.round(v));
  assert.equal(trendSense(0.2, brief), 'flat');
  assert.equal(trendSense(-0.4, brief), 'flat');
  assert.equal(trendSense(3, brief), 'up');
  assert.equal(trendSense(-3, brief), 'down');
  assert.equal(trendSense(undefined, brief), undefined);
});

const brokers = (...b: { id: number; online: boolean; disk?: number }[]) => ({ racks: [{ name: '', hosts: [{ name: 'h', brokers: b }] }] });

test('diskSpread: a disk at 0 is a measure, an unknown disk and a stopped broker are not, no disk at all gives null', () => {
  assert.deepEqual(diskSpread(brokers({ id: 1, online: true, disk: 0 }, { id: 2, online: true, disk: 40 })), { min: 0, max: 40, avg: 20 });
  assert.deepEqual(diskSpread(brokers({ id: 1, online: true, disk: 12.4 }, { id: 2, online: true })), { min: 12, max: 12, avg: 12 });
  assert.deepEqual(diskSpread(brokers({ id: 1, online: true, disk: 10 }, { id: 2, online: false, disk: 90 })), { min: 10, max: 10, avg: 10 });
  assert.equal(diskSpread(brokers({ id: 1, online: true }, { id: 2, online: false, disk: 50 })), null);
  assert.equal(diskSpread(undefined), null);
});
