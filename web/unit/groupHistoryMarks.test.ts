// What the commits, the lag and the moment of the History tab of a consumer group calculate: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { HistoryFrame, Mark } from '../src/pages/group/history/frame.ts';
import { commitBars, commitHoles, cycleBox, lagScale, lineAt, momentDiscs, nameX, rungBoxes, standApart } from '../src/pages/group/history/marks.ts';

const x = (t: number) => t;

test('the commits: a bar a slice, to the scale of the highest, 1 px apart when wide, nothing for 0', () => {
  const { most, bars } = commitBars([{ from: 0, to: 10, v: 50 }, { from: 10, to: 13, v: 100 }, { from: 13, to: 23, v: 0 }], x, 100, 64);
  assert.equal(most, 100);
  assert.deepEqual(bars, [{ x: 0, w: 9, y: 70, h: 30 }, { x: 10, w: 3.1, y: 40, h: 60 }]);
  assert.deepEqual(commitBars([{ from: 5, to: 5, v: 3 }], x, 100, 64).bars, []);
  assert.deepEqual(commitBars([], x, 100, 64), { most: 1, bars: [] });
});

test('a slice read at 0 leaves no hole, one that was not read leaves its own', () => {
  assert.deepEqual(commitHoles([{ from: 0, to: 10, v: 5 }, { from: 10, to: 20, v: 0 }, { from: 40, to: 50, v: 2 }]), [{ from: 20, to: 40 }]);
  assert.deepEqual(commitHoles([]), []);
});

test('two numbers that would touch are moved apart, and stay in their band', () => {
  assert.deepEqual(standApart(20, 120, 0, 200), [20, 120]);
  assert.deepEqual(standApart(90, 100, 0, 200), [78, 112]);
  assert.deepEqual(standApart(180, 195, 0, 200), [166, 200]);
  assert.deepEqual(standApart(2, 5, 0, 200), [0, 34]);
});

test('the height of the line of the lag under a point', () => {
  // Four columns of 10 px: their centres are at 5, 15, 25, 35; base 100, 1 px a message.
  assert.equal(lineAt([0, 10, 30, null], 0, 40, 100, 1, 20), 80);
  assert.equal(lineAt([0, 10, 30, null], 0, 40, 100, 1, 28), 70);
  assert.equal(lineAt([0, 10, 30, null], 0, 40, 100, 1, 38), 100);
});

test('the scale of the lag never goes under 1 000 messages', () => {
  assert.equal(lagScale([0, 50, null], 40, 103), 0.1);
  assert.equal(lagScale([0, 4000], null, 103), 0.025);
  assert.equal(lagScale([], 2000, 103), 0.05);
});

test('the name of the moment stays over the time', () => {
  assert.equal(nameX(500, 200, 262, 900), 500);
  assert.equal(nameX(270, 200, 262, 900), 362);
  assert.equal(nameX(895, 200, 262, 900), 800);
});

const band = (y: number, h: number) => ({ y, h });
const frame = (o: { moment?: object | null; moves?: Mark[]; why?: string | null } = {}) =>
  ({
    x, w: 1100, h: 568,
    bands: { move: band(40, 90), who: band(155, 100), alert: band(280, 30), commit: band(335, 60), lag: band(420, 120) },
    lanes: [{ y: 170, culprit: false }, { y: 200, culprit: true }],
    moves: o.moves ?? [],
    facts: { moment: o.moment ?? null, commits: { why: o.why ?? null } },
  }) as unknown as HistoryFrame;
const began = { at: 500, kind: 'began', near: 0, steady: true, commits: [10, 10] };

test('a disc a band: ✓ where nothing moved, ✗ where it did, and a small one on each ribbon at fault', () => {
  assert.deepEqual(momentDiscs(frame({ moment: began }), 540), [
    { id: 'move', x: 500, y: 85, k: 1, good: true },
    { id: 'commit', x: 500, y: 365, k: 1, good: true },
    { id: 'lag', x: 500, y: 540, k: 1, good: false },
    { id: 'lane-1', x: 500, y: 200, k: 0.8, good: false },
  ]);
  const gone = momentDiscs(frame({ moment: { ...began, kind: 'gone', near: 1, steady: false } }), 540);
  assert.deepEqual(gone.map((d) => [d.id, d.good]), [['move', false], ['commit', false], ['lag', false], ['lane-1', false], ['who', false]]);
});

test('commits that are not measured get no disc', () => {
  const none = momentDiscs(frame({ moment: { ...began, commits: [null, 10], steady: false } }), 540);
  assert.ok(!none.some((d) => d.id === 'commit'));
  assert.ok(!momentDiscs(frame({ moment: began, why: 'group.commits.why.past' }), 540).some((d) => d.id === 'commit'));
});

test('without a moment, the frame around the last departure and its return', () => {
  const mark = (at: number, left: string[], joined: string[]) => ({ x: at - 4, w: 4, move: { at, left, joined, exact: true } }) as unknown as Mark;
  const moves = [mark(300, ['b'], []), mark(320, [], ['b']), mark(600, ['a'], []), mark(640, [], ['a'])];
  assert.deepEqual(cycleBox(frame({ moves })), { x: 593, y: 36, w: 50, h: 222 });
  assert.equal(cycleBox(frame({ moves: moves.slice(0, 1) })), null);
  assert.equal(cycleBox(frame({ moves: [moves[1]] })), null);
  assert.equal(cycleBox(frame({ moves, moment: began })), null);
});

// Six px a letter, bold or not; a name too long keeps its end.
const wide = (s: string) => s.length * 6;
const cut = (s: string, avail: number) => (wide(s) <= avail ? s : `…${s.slice(-Math.max(1, Math.floor(avail / 6) - 1))}`);
const alert = (since: number, o: { name?: string; until?: number | null; kind?: 'own' | 'near' } = {}) => ({ kind: o.kind ?? 'own', rung: { key: `a${since}`, name: o.name ?? 'Retard', type: 't', since, until: o.until ?? null, on: null } });
const gesture = (at: number, text: string) => ({ kind: 'done', done: { at, text, mark: { key: `m${at}` } } });
const rungs = (told: object[], o: { moment?: object | null; began?: number } = {}) =>
  rungBoxes(
    { x, cols: { n: 76, a: 100, b: 900 }, told, rows: told.map((_, i) => 10 + 30 * i), facts: { moment: o.moment ?? null }, model: { spell: o.began === undefined ? null : { since: o.began } } } as unknown as HistoryFrame,
    wide,
    cut,
  );

test('alerts: open to now, closed at their end, the name inside, and the time from the start of the lag to the first', () => {
  const [open, over] = rungs([alert(500), alert(600, { until: 700 })], { began: 300 });
  assert.deepEqual([open.x0, open.x1, open.open, open.nameAt, open.plate, open.line, open.y], [500, 900, true, { x: 530, end: false }, null, 300, 10]);
  assert.deepEqual([over.x0, over.x1, over.open, over.line, over.delay], [600, 700, false, 900, null]);
  assert.deepEqual(open.delay, { x0: 300, x1: 500, from: 300, to: 500 });
  assert.equal(rungs([alert(360)], { began: 300 })[0].delay, null);
});

test('the names go before the boxes, on a plate, when the mark would cross one or a box is too short', () => {
  const crossed = rungs([alert(500), alert(700)], { moment: { at: 520 } });
  assert.deepEqual(crossed.map((b) => b.nameAt), [{ x: 491, end: true }, { x: 691, end: true }]);
  assert.deepEqual(crossed[0].plate, { x: 491 - 36 - 5, w: 48 });
  assert.equal(rungs([alert(880)])[0].nameAt.end, true);
  assert.equal(rungs([alert(400, { until: 420 })])[0].nameAt.end, true);
});

test('no room between the mark and the box: the names go before the mark', () => {
  const [b] = rungs([alert(540)], { moment: { at: 500 } });
  assert.equal(b.nameAt.end, false);
  const [tight] = rungs([alert(540), alert(510)], { moment: { at: 520 } });
  assert.deepEqual(tight.nameAt, { x: 511, end: true });
});

test('the time before the first alert never crosses the names: they go before the start of the lag', () => {
  const names = rungs([alert(850), alert(870)], { moment: { at: 800 }, began: 400 });
  assert.deepEqual(names.map((n) => n.nameAt), [{ x: 391, end: true }, { x: 391, end: true }]);
  assert.deepEqual(names[0].delay, { x0: 400, x1: 850, from: 400, to: 850 });
  // No room before that start: the names stay before the mark, and the time is not drawn across them.
  const [tight] = rungs([alert(850)], { moment: { at: 800 }, began: 110 });
  assert.deepEqual([tight.nameAt.x, tight.delay], [791, null]);
});

test('a name too long is cut and kept whole for the bubble', () => {
  const [b] = rungs([alert(200, { name: 'x'.repeat(100) })], { moment: { at: 210 } });
  assert.ok(wide(b.name) <= b.nameAt.x - 100);
  assert.equal(b.full.length, 100);
});

test('a gesture: a label that ends at its hour, or starts there without room before it', () => {
  const [late, early] = rungs([gesture(600, 'note'), gesture(120, 'note')]);
  assert.deepEqual([late.x0, late.x1, late.tick, late.line], [534, 600, 600, 900]);
  assert.deepEqual([early.x0, early.x1, early.nameAt], [120, 186, { x: 152, end: false }]);
});

test('an alert that just rang keeps a box that can be seen, inside the drawing', () => {
  const [open, over] = rungs([alert(899), alert(898, { until: 899 })]);
  assert.deepEqual([open.x0, open.x1], [886, 900]);
  assert.deepEqual([over.x0, over.x1], [886, 899]);
});
