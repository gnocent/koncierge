import { test } from 'node:test';
import assert from 'node:assert/strict';
import { arrange, columns, ribbons, scale, seen } from '../src/pages/topic/about/lanes.ts';

test('the three columns hold in the card, narrower under 1050 px', () => {
  for (const w of [940, 960, 1131, 1600]) {
    const c = columns(w);
    assert.ok(c.p0 < c.p1 && c.p1 < c.t0 && c.t0 < c.t1 && c.t1 < c.g0 && c.g0 < c.g1 && c.g1 <= w, `${w}`);
    assert.ok(c.t1 - c.t0 >= 420, `the topic at ${w}: ${c.t1 - c.t0}`);
  }
});

const anchors = [
  { node: 'b:1', left: 260, right: 600, y: 150, written: 30, reads: [20, 30] },
  { node: 'b:2', left: 260, right: 600, y: 180, written: 10, reads: [5, 10] },
  { node: 'b:3', left: 260, right: 600, y: 210, written: 0, reads: [0, 0] },
];

test('what is written leaves the producers in order and ends on each leader; what is not written has no ribbon', () => {
  const { written } = ribbons({ anchors, from: { x: 166, y0: 116, y1: 560 }, groups: [], k: 0.2 });
  assert.deepEqual(written.map((r) => r.node), ['b:1', 'b:2']);
  assert.deepEqual(written.map((r) => r.points[1].y), [150, 180]);
  const [a, b] = written.map((r) => r.points[0]);
  assert.ok(a.y + a.w / 2 <= b.y - b.w / 2, 'no overlap at the source');
  assert.ok(a.y - a.w / 2 >= 116 && b.y + b.w / 2 <= 560);
});

test('each consumer group receives from the brokers it reads, side by side on the edge of the row', () => {
  const { read } = ribbons({ anchors, from: { x: 166, y0: 116, y1: 560 }, groups: [{ x: 800, y: 160, h: 200 }, { x: 800, y: 420, h: 200 }], k: 0.2 });
  assert.equal(read.length, 4);
  const [first, second] = read.filter((r) => r.node === 'b:1').sort((a, b) => a.group - b.group).map((r) => r.points[0]);
  assert.ok(first.y + first.w / 2 <= second.y - second.w / 2 + 0.01);
  assert.equal(read[0].points[1].x, 800);
});

test('the scale keeps the widest broker inside its line', () => {
  const k = scale({ anchors, made: 40, line: 26, height: 440, card: 200 });
  assert.ok(30 * k <= 20 && 50 * k <= 21, `${k}`);
});

const reader = (group: string, more: object = {}) => ({ group, state: 'Stable', health: 'ok' as const, members: 3, rate: 40, lag: 0, ...more });

test('the consumer groups: stopped first, then the latest, then the greatest; unknown is not up to date', () => {
  const l = seen(
    [reader('small', { rate: 1 }), reader('late', { health: 'bad', lag: 10, behind: { lo: 0, hi: 0, age: 90_000 } }), reader('unread', { lag: undefined }), reader('gone', { lag: 5 }), reader('mute', { rate: 0, rate_unknown: true })],
    [{ name: 'gone', stopped: true }, { name: 'late', copies: { cross_rack: 11 } }],
  );
  assert.deepEqual(l.slice(0, 2).map((r) => r.group), ['gone', 'late']);
  assert.equal(l[1].age, 90);
  assert.equal(l[1].cross, 11);
  assert.equal(l.find((r) => r.group === 'unread')!.lag, null);
  assert.equal(l.find((r) => r.group === 'mute')!.rate, null);
});

test('up to three consumer groups take a card each, more a line each, past seven the rest is folded', () => {
  const boxes = (n: number, faults = 0) => arrange(n, faults, 36, 560);
  assert.equal(boxes(1).cards, true);
  assert.equal(boxes(3).boxes.length, 3);
  assert.equal(boxes(5).cards, false);
  assert.equal(boxes(5).folded, 0);
  assert.deepEqual([boxes(12).boxes.length, boxes(12).folded], [6, 7]);
  for (const n of [1, 2, 3, 5, 7, 12, 40]) {
    const { boxes: b } = boxes(n, 2);
    b.forEach((x, i) => assert.ok(x.y0 >= 36 && x.y0 + x.h <= 560.5 && (!i || x.y0 >= b[i - 1].y0 + b[i - 1].h), `${n}: ${i}`));
  }
});
