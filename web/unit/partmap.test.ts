// Unit tests of the layout of the map by partition: `npm run test:unit` (Node 24 reads TypeScript as it is).
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { weightsOf, weightOf, CELL_FLOOR, FRAME_FLOOR, MAX_CELLS, MAX_FRAMES, headHeight, layCells, layMap, type MapPart, type MapTopic } from '../src/lib/partmap.ts';

const parts = (ws: number[]): MapPart[] => ws.map((weight, partition) => ({ partition, weight }));
const topic = (name: string, weight: number, ws = [1]): MapTopic => ({ topic: name, weight, parts: parts(ws) });
const area = (b: { w: number; h: number }) => b.w * b.h;

test('the areas of the cells are proportional to their weights, and fill the box', () => {
  const cells = layCells(parts([6, 3, 1]), 0, 0, 100, 100);
  assert.equal(cells.length, 3);
  const total = cells.reduce((n, c) => n + area(c), 0);
  assert.ok(Math.abs(total - 10_000) < 1e-6);
  const by = new Map(cells.map((c) => [c.part!.partition, area(c)]));
  assert.ok(Math.abs(by.get(0)! / by.get(2)! - 6) < 1e-6);
  assert.ok(Math.abs(by.get(1)! / by.get(2)! - 3) < 1e-6);
});

test('the cells are the biggest first, and the box offsets are kept', () => {
  const cells = layCells(parts([1, 9, 4]), 10, 20, 50, 40);
  assert.deepEqual(cells.map((c) => c.part!.partition), [1, 2, 0]);
  for (const c of cells) assert.ok(c.x >= 10 - 1e-9 && c.y >= 20 - 1e-9 && c.x + c.w <= 60 + 1e-9 && c.y + c.h <= 60 + 1e-9);
});

test('a cell weighs 1.5 % of its topic at least', () => {
  const cells = layCells(parts([1000, 1000, 0]), 0, 0, 100, 100);
  const zero = cells.find((c) => c.part!.partition === 2)!;
  const big = cells.find((c) => c.part!.partition === 0)!;
  const floor = (2000 * CELL_FLOOR) / (2000 + 2000 * CELL_FLOOR);
  assert.ok(Math.abs(area(zero) / 10_000 - floor) < 0.002);
  assert.ok(area(big) > area(zero));
});

test('a topic that reads nothing: every cell counts the same', () => {
  const cells = layCells(parts([0, 0, 0, 0]), 0, 0, 100, 100);
  for (const c of cells) assert.ok(Math.abs(area(c) - 2500) < 1e-6);
});

test('at most 64 cells, then one that gathers the others', () => {
  const cells = layCells(parts(Array.from({ length: 96 }, (_, i) => 100 - i)), 0, 0, 400, 300);
  assert.equal(cells.length, MAX_CELLS + 1);
  const more = cells.filter((c) => c.kind === 'more');
  assert.equal(more.length, 1);
  assert.equal(more[0].n, 32);
  assert.equal(cells.filter((c) => c.kind === 'part').length, MAX_CELLS);
});

test('64 partitions are all drawn, none gathered', () => {
  const cells = layCells(parts(Array.from({ length: 64 }, () => 1)), 0, 0, 400, 300);
  assert.equal(cells.length, 64);
  assert.ok(cells.every((c) => c.kind === 'part'));
});

test('the frames are proportional to the weights of the topics', () => {
  const frames = layMap([topic('a', 600), topic('b', 300), topic('c', 100)], 1000, 500);
  const by = new Map(frames.map((f) => [f.topic!.topic, area(f)]));
  assert.ok(Math.abs(by.get('a')! / by.get('c')! - 6) < 1e-6);
  assert.ok(Math.abs([...by.values()].reduce((a, b) => a + b, 0) - 500_000) < 1e-3);
});

test('a frame weighs 2.5 % of the total at least', () => {
  const frames = layMap([topic('big', 10_000), topic('idle', 0)], 1000, 1000);
  const idle = frames.find((f) => f.topic!.topic === 'idle')!;
  const share = area(idle) / 1_000_000;
  assert.ok(share > FRAME_FLOOR * 0.9 && share < FRAME_FLOOR * 1.1, String(share));
});

test('at most 30 frames, then one that says how many topics it gathers', () => {
  const topics = Array.from({ length: 2000 }, (_, i) => topic(`t${i}`, 2000 - i));
  const frames = layMap(topics, 1280, 520);
  assert.equal(frames.filter((f) => f.kind === 'topic').length, MAX_FRAMES);
  const rest = frames.filter((f) => f.kind === 'rest');
  assert.equal(rest.length, 1);
  assert.equal(rest[0].n, 1970);
  // The biggest topics are the ones drawn.
  assert.ok(frames.some((f) => f.topic?.topic === 't0'));
  assert.ok(!frames.some((f) => f.topic?.topic === 't1999'));
});

test('30 topics exactly: no frame of the others', () => {
  const frames = layMap(Array.from({ length: 30 }, (_, i) => topic(`t${i}`, 10 + i)), 1280, 520);
  assert.equal(frames.length, 30);
  assert.ok(frames.every((f) => f.kind === 'topic'));
});

test('one topic fills the box, its cells under its title', () => {
  const frames = layMap([topic('only', 50, [5, 4, 3, 2, 1])], 800, 400);
  assert.equal(frames.length, 1);
  assert.equal(area(frames[0]), 320_000);
  assert.ok(frames[0].head > 0);
  assert.equal(frames[0].cells.length, 5);
  for (const c of frames[0].cells) assert.ok(c.y >= frames[0].head - 1e-9);
});

test('a topic without partition has a frame and no cell; nothing read anywhere still draws every frame', () => {
  const frames = layMap([{ topic: 'a', weight: 0, parts: [] }, topic('b', 0)], 600, 300);
  assert.equal(frames.length, 2);
  assert.equal(frames.find((f) => f.topic!.topic === 'a')!.cells.length, 0);
  assert.equal(area(frames[0]), 90_000);
});

test('the title is left out of a frame too small, and keeps to three lines', () => {
  assert.ok(headHeight('orders', 200, 200) > 0);
  assert.equal(headHeight('orders', 50, 200), 0);
  assert.equal(headHeight('orders', 200, 40), 0);
  assert.equal(headHeight('x'.repeat(120), 100, 1000), 0);
  assert.ok(headHeight('x'.repeat(40), 100, 1000) <= 26 + 16 * 3);
});

test('the empty map', () => {
  assert.deepEqual(layMap([], 500, 300), []);
});

test('weightsOf gives what weightOf gives, the mean of the siblings being computed once', () => {
  const rows = [{ rate: 4 }, { rate: 8 }, { rate: 0, lag: 10 }, { rate: 0, lag: 10, net_rate: 3 }, { rate: 0, lag: 0 }];
  assert.deepEqual(weightsOf(rows), rows.map((r) => weightOf(r, rows)));
  assert.deepEqual(weightsOf(rows), [4, 8, 6, 3, 0]);
});
