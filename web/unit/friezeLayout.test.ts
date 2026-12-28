// Unit tests of the heights of a frieze of bands: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { heights, lineScale, lineSpan } from '../src/lib/friezeLayout.ts';

const flux = { min: 90, most: 150 };
const rest = { min: 46, most: 62 };
const sum = (l: number[]) => l.reduce((a, v) => a + v, 0);
const near = (a: number, b: number) => assert.ok(Math.abs(a - b) < 0.6, `${a} is not ${b}`);

test('the lines grow to their most, the flow takes what is left', () => {
  const [f, topics, requests] = heights([flux, { min: 0, most: 0, lanes: [{ min: 38, most: 48 }, { min: 22, most: 32 }] }, rest], 500);
  assert.deepEqual(topics.lanes, [48, 32]);
  assert.equal(topics.band, 80);
  assert.equal(requests.band, 62);
  near(f.band, 500 - 80 - 62);
  assert.deepEqual(f.lanes, []);
});

test('short of room, all grow together and nothing goes under its least', () => {
  const lines = { min: 0, most: 0, lanes: [{ min: 22, most: 60 }, { min: 22, most: 60 }] };
  const [f, l] = heights([flux, lines], 154);
  near(f.band, 90);
  near(l.lanes[0], 32);
  near(l.lanes[1], 32);
  const [g, m] = heights([flux, lines], 40);
  assert.equal(g.band, 90);
  assert.deepEqual(m.lanes, [22, 22]);
});

test('lines on one scale: each follows its highest value, and never goes under its least', () => {
  const lanes = [{ min: 24, most: 64, span: 1000 }, { min: 24, most: 64, span: 500 }, { min: 24, most: 64, span: 1 }];
  const [f, l] = heights([flux, { min: 0, most: 0, common: true, lanes }], 260);
  assert.ok(l.k! > 0);
  near(l.lanes[0], 1000 * l.k! + 6);
  near(l.lanes[1], 500 * l.k! + 6);
  assert.equal(l.lanes[2], 24);
  near(f.band + sum(l.lanes), 260);
});

test('a common scale with nothing to show has no scale', () => {
  const [l] = heights([{ min: 0, most: 0, common: true, lanes: [{ min: 24, most: 40, span: 0 }, { min: 24, most: 40 }] }], 400);
  assert.equal(l.k, undefined);
  assert.deepEqual(l.lanes, [40, 40]);
});

test('a line alone takes its own scale, what is copied stacked on what is written', () => {
  const s = lineScale(100, 56, { up: [10, 20], over: [5, 20], low: [20, null] });
  near(s.base, 100 + 3 + 50 - (50 * 20 * 1.04) / (60 * 1.04));
  near(40 * 1.04 * s.k, s.base - 103);
});

test('a line on a shared scale is centred by its two highest values', () => {
  const s = lineScale(0, 40, { up: [30], low: [10], k: 0.5 });
  assert.deepEqual([s.k, s.base], [0.5, 25]);
  assert.equal(lineSpan([30, null], [10], [5]), 45 * 1.05);
  assert.equal(lineSpan([null]), 0);
});

test('a consumer group stands on the foot of its line, under what is written for it', () => {
  const s = lineScale(0, 36, { wanted: [100, null], low: [40] });
  assert.equal(s.base, 33);
  near(100 * 1.06 * s.k, 30);
});

test('starts of alerts under 14 px fold into one, the latest alone is named; a text moves aside from a mark', async () => {
  const { clearOf, foldMarks } = await import('../src/lib/friezeLayout.ts');
  const say = (at: number) => (n: number) => `${n}@${at}`;
  const out = foldMarks([{ at: 100, to: 130, fold: say(100) }, { at: 10, fold: say(10) }, { at: 105, to: 200, fold: say(105) }, { at: 50 }], (t) => t);
  assert.deepEqual(out.map((m) => [m.at, m.to, m.words]), [[50, undefined, undefined], [10, undefined, undefined], [100, 200, '2@100']]);
  assert.equal(foldMarks([{ at: 1, words: 'stop' }, { at: 90, fold: say(90) }], (t) => t)[1].words, undefined);
  assert.deepEqual([clearOf(500, 100, [200]), clearOf(500, 100, [450, 500]), clearOf(500, 100, [])], [500, 442, 500]);
});

test('the period compared is on the scale of the line', async () => {
  const { lineScale } = await import('../src/lib/friezeLayout.ts');
  assert.ok(lineScale(0, 100, { up: [10], past: [40] }).k < lineScale(0, 100, { up: [10] }).k);
});
