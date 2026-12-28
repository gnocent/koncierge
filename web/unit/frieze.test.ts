// Unit tests of the geometry of the frieze of bands: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { clearSpot, columns, friezeAxis, groupPills, holeSpans, mirror, nice, niceBytes, pillWidth, placePills, spreadLabels, type PillAsk } from '../src/lib/frieze.ts';
import { area } from '../src/lib/groupDraw.ts';

const pill = (px: number, o: Partial<PillAsk> = {}): PillAsk => ({ px, words: '8 réplicas reçus', short: '+8', ...o });
const apart = (l: { x: number; w: number }[]) => l.every((p, i) => !i || p.x >= l[i - 1].x + l[i - 1].w);
const inside = (l: { x: number; w: number }[], lo: number, hi: number) => l.every((p) => p.x >= lo && p.x + p.w <= hi + 0.1);

test('one pill keeps its words over its moment, even at the right edge', () => {
  const [p] = placePills([pill(500)], 100, 900);
  assert.deepEqual([p.mode, p.x, p.w], ['words', 488, pillWidth(pill(0), 'words')]);
  const [end] = placePills([pill(900)], 100, 900);
  assert.equal(end.mode, 'words');
  assert.ok(inside([end], 100, 900));
});

test('twenty pills: pictograms, side by side and inside the line', () => {
  const l = placePills(Array.from({ length: 20 }, (_, i) => pill(120 + i * 40)), 100, 900);
  assert.ok(inside(l, 100, 900) && apart(l));
  assert.ok(l.some((p) => p.mode === 'icon'));
  const tight = placePills(Array.from({ length: 20 }, () => pill(250)), 100, 300);
  assert.ok(inside(tight, 100, 300));
  assert.ok(tight.every((p, i) => !i || p.x > tight[i - 1].x));
});

test('pills at the same instant do not cover each other, and the chosen one keeps its words', () => {
  const l = placePills([pill(500), pill(500), pill(500, { on: true })], 100, 900);
  assert.ok(apart(l) && inside(l, 100, 900));
  assert.equal(l[2].mode, 'words');
  assert.equal(l[1].mode, 'icon');
});

test('a hole at the start and at the end cuts the curve and is said in instants', () => {
  const cells = [null, null, 1, 2, 3, null];
  assert.deepEqual(holeSpans(cells, 0, 600), [{ from: 0, to: 200 }, { from: 500, to: 600 }]);
  const [piece, ...more] = area(cells, { x0: 0, x1: 60, base: 10, k: 1 });
  assert.equal(more.length, 0);
  assert.equal(piece.line, 'M20 9L25 9L35 8L45 7L50 7');
});

test('two labels at the same level are set apart, inside the band', () => {
  assert.deepEqual(spreadLabels([50, 50], 14, 0, 100), [50, 64]);
  assert.deepEqual(spreadLabels([100, 100], 14, 0, 100), [86, 100]);
});

test('steps of a scale, and a maximum of nothing', () => {
  assert.deepEqual([230, 50, 1.4, 0].map(nice), [200, 50, 1, 1]);
  assert.equal(niceBytes(220 * 1024), 200 * 1024);
  const m = mirror(10, 80, [0, null], [null]);
  assert.ok(Number.isFinite(m.k) && m.up <= 90 && m.up >= 10);
  const both = mirror(0, 100, [100], [300]);
  assert.equal(both.way, 1);
  assert.ok(Math.abs(both.up + 300 * 1.04 * both.k - 100) < 0.01);
});

test('one column only', () => {
  const c = columns(1000, 2000, 1, 0, 100);
  assert.deepEqual([c.mid(0), c.when(0), c.col(-5), c.col(400)], [50, 1500, 0, 0]);
  assert.equal(area([5], { x0: 0, x1: 100, base: 10, k: 1 })[0].line, 'M0 5L50 5L100 5');
});

test('the axis of a past period writes its end, not « now »', () => {
  const day = 86_400_000, now = 20 * day;
  assert.equal(friezeAxis({ from: now - day, end: now, now, a: 0, b: 1000, offsetMin: 0 }).past, null);
  assert.equal(friezeAxis({ from: now - 3 * day, end: now - 2 * day, now, a: 0, b: 1000, offsetMin: 0 }).past, '19/01 00:00');
});

test('the words on a peak keep clear of the marks', () => {
  assert.equal(clearSpot(500, 40, [], 0, 1000), 500);
  assert.equal(clearSpot(500, 40, [500], 0, 1000), 451);
  assert.equal(clearSpot(10, 40, [], 0, 1000), 44);
});

test('pills closer than 26 px are one', () => {
  assert.deepEqual(groupPills([100, 110, 125, 126, 300]), [[0, 1, 2], [3], [4]]);
  assert.deepEqual(groupPills([]), []);
});

test('a scale of messages: its own step, and a floor under one a second', () => {
  assert.equal(mirror(0, 100, [3000], [], { step: nice }).step, 2000);
  const slow = mirror(0, 100, [0.4], [], { step: nice, floor: 0.001 });
  assert.equal(slow.step, 0.2);
  assert.ok(slow.up - 0.4 * slow.k < 10);
});
