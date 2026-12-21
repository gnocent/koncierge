// Unit tests of the fit of an indicator to its cell: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { compactNumber, fitClusterRow, fitHead, fitIndicator, fitMiniature, fitRows, gridColumns, heatLabelRem, heatValueRem, minMiniWidth, titleNames, trendSense } from '../src/lib/dashboardFit.ts';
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

test('3x1 lines: the cell is wider, not higher: still the figure and the pill', () => {
  const f = fitIndicator(315, 62, '35 393 343', rich);
  assert.equal(f.trend, true);
  assert.deepEqual([f.exact, f.owner, f.ref], [false, false, false]);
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

test('fitClusterRow: wide and short stays on one line, the miniature as high as the row', () => {
  const f = fitClusterRow(1100, 120, { nameLen: 15, pillLen: 11, causeLen: 40, freshLen: 12, hasMini: true, size: 2 });
  assert.equal(f.layout, 'one');
  assert.ok(f.nameAvail >= Math.ceil(15 * 18 * 0.62));
  assert.ok(f.miniH > 0 && f.miniW <= 1100 * 0.4);
});

test('fitClusterRow: a narrow row goes on two rows, the miniature takes the height left, nothing wider than the row', () => {
  const f = fitClusterRow(320, 90, { nameLen: 15, pillLen: 11, causeLen: 40, freshLen: 12, hasMini: true, size: 1 });
  assert.equal(f.layout, 'two');
  assert.ok(f.miniW <= 160 && f.miniH > 20);
  assert.equal(f.causeLines, 2);
});

test('fitClusterRow: no room for two rows keeps one line and cuts the name only then', () => {
  const f = fitClusterRow(260, 34, { nameLen: 30, pillLen: 11, causeLen: 40, freshLen: 12, hasMini: true, size: 0 });
  assert.equal(f.layout, 'one');
  assert.ok(f.nameAvail < Math.ceil(30 * 12 * 0.62));
  assert.equal(f.causeLines, 1);
});

test('fitClusterRow: a tall narrow row stacks, the miniature as wide as the row, the phrase under it with the lines it has', () => {
  const f = fitClusterRow(320, 190, { nameLen: 15, pillLen: 11, causeLen: 40, freshLen: 0, hasMini: true, size: 1 });
  assert.equal(f.layout, 'stack');
  assert.ok(f.miniW > 160 && f.miniW <= 302, String(f.miniW));
  assert.ok(f.miniH + 20 + 2 * 13 * 1.25 <= 180);
  assert.equal(f.causeLines, 2);
});

test('fitClusterRow: the name comes first, a green dot for the freshness leaves it its width', () => {
  const dot = fitClusterRow(330, 70, { nameLen: 16, pillLen: 11, causeLen: 40, freshLen: 0, hasMini: false, size: 1 });
  const text = fitClusterRow(330, 70, { nameLen: 16, pillLen: 11, causeLen: 40, freshLen: 12, hasMini: false, size: 1 });
  assert.ok(dot.nameAvail >= Math.ceil(16 * 15 * 0.62));
  assert.ok(dot.nameAvail >= text.nameAvail);
});

test('fitClusterRow: a taller row gives the miniature more room, never beyond the room it is given', () => {
  const small = fitClusterRow(430, 150, { nameLen: 15, pillLen: 11, causeLen: 40, freshLen: 0, hasMini: true, size: 3 });
  const tall = fitClusterRow(430, 300, { nameLen: 15, pillLen: 11, causeLen: 40, freshLen: 0, hasMini: true, size: 3 });
  assert.ok(tall.miniW * tall.miniH > small.miniW * small.miniH);
  assert.ok(tall.miniW <= 430 - 18 && tall.miniH <= 300 - 10);
  assert.ok(Math.abs(tall.miniW / tall.miniH - 3.3) < 0.1);
});

test('fitClusterRow: the box of the phrase has the lines it is allowed', () => {
  for (const [w, h] of [[320, 60], [320, 150], [700, 200], [1100, 120]]) {
    const f = fitClusterRow(w, h, { nameLen: 12, pillLen: 11, causeLen: 60, freshLen: 0, hasMini: true, size: 2 });
    assert.ok(f.causeLines === 1 || f.causeLines === 2);
  }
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

test('miniature: every rack name stands whole before its dot, however small the room', () => {
  const broker = (id: number) => ({ id, online: true, disk: 40 });
  const topology = { racks: ['par1-a', 'par1-b', 'par1-c'].map((name, i) => ({ name, hosts: [{ name: 'h' + i, brokers: [broker(i * 2 + 1), broker(i * 2 + 2)] }] })) } as never;
  for (const [aw, ah] of [[150, 90], [300, 120], [460, 170]]) {
    const box = fitMiniature(topology, aw, ah);
    assert.ok(box.width >= minMiniWidth(topology), `${aw}x${ah}: drawn at ${box.width}`);
    for (const r of layoutMiniature(topology, box.width).racks) assert.ok(8 + r.name.length * 7.2 + 14 <= r.w + 1e-9, `${aw}x${ah}: ${r.name} in ${r.w}`);
    assert.ok(box.w <= aw && box.h <= ah, `${aw}x${ah}: box ${box.w}x${box.h}`);
  }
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
