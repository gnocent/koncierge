// The geometry of the topology of a Streams application of 4 steps at most: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { StreamApp } from '../src/lib/api/ecosystem.ts';
import { topology } from '../src/pages/stream/topology.ts';

const app = (n: number, o: Partial<StreamApp> = {}, perStep = 1) => ({
  subtopologies: Array.from({ length: n }, (_, index) => ({ index, partitions: 12, stores: [] })),
  stores: Array.from({ length: n * perStep }, (_, i) => ({ name: `s${i}`, changelog: `c${i}`, subtopology: i % n, approx: i === 0 })),
  repartitions: Array.from({ length: n - 1 }, (_, i) => ({ topic: `r${i}`, name: `r${i}`, partitions: 12, from: i, to: i + 1, certain: i === 0, lag: 5, lag_known: i === 0, behind_ms: null })),
  sources: [{ topic: 'in', partitions: 12, lag: 3, lag_known: true, behind_ms: 0, read: 10, produced: 30 }, { topic: 'in2', partitions: 12, lag: 0, lag_known: false, behind_ms: null, read: null, produced: 10 }],
  written: [], written_seen: false, anomalies: [], checks: [], kept_state: { stores: [{ changelog: 'c0', bytes: 100, copies: 1 }] }, ...o,
} as unknown as StreamApp);

const apart = (l: { x: number; w: number }[], to: number, what: string) => {
  let at = 0;
  for (const b of l) {
    assert.ok(b.x >= at - 0.01 && b.w > 0, `${what}: ${b.x} < ${at}`);
    at = b.x + b.w;
  }
  assert.ok(at <= to + 0.01, `${what} beyond: ${at} > ${to}`);
};

test('1 to 4 steps: what is read, the steps, the outputs, side by side; the drawing widens rather than overlaps', () => {
  for (const n of [1, 2, 3, 4]) for (const width of [700, 900, 1500]) {
    const t = topology(app(n), width, 600);
    apart([t.sources[0], ...t.steps, t.outputs[0]], t.width, `${n}/${width}`);
    assert.ok(t.width >= width);
    assert.equal(t.steps.length, n);
    assert.equal(t.pipes.length, n - 1);
    for (const p of t.pipes) assert.ok(p.x0 < p.x1 && p.x0 >= t.steps[p.from].x, 'a pipe lies between its steps');
    for (const s of t.sources) assert.ok(s.y >= 0 && s.y + s.h <= t.height);
  }
});

test('what is supposed, and what is not measured, is said apart', () => {
  const t = topology(app(3), 1200, 600);
  assert.deepEqual(t.pipes.map((p) => [p.certain, p.lag]), [[true, 5], [false, null]]);
  assert.deepEqual(t.sources.map((s) => s.lag), [3, null]);
  assert.ok(t.sources[0].thick > t.sources[1].thick);
  assert.deepEqual(t.steps[0].stores.map((s) => [s.approx, s.bytes, s.copies, s.part]), [[true, 100, 1, 1]]);
  assert.deepEqual([t.steps[1].stores[0].bytes, t.steps[1].stores[0].part, t.steps[1].bad], [null, null, false]);
  assert.equal(t.steps[0].bad, true);
});

test('outputs not seen: one box that says so; seen: one a topic', () => {
  assert.deepEqual(topology(app(2), 1200, 600).outputs.map((o) => o.topic), [null]);
  const t = topology(app(2, { written: ['a', 'b'], written_seen: true }), 1200, 600);
  assert.deepEqual(t.outputs.map((o) => o.topic), ['a', 'b']);
});

test('another reader and a repartition never purged mark their pipe', () => {
  const t = topology(app(2, { anomalies: [{ topic: 'r0', group: 'audit', lag: 0 }], checks: [{ check: 'repart_stuck', topic: 'r0', gesture: false }] }), 1200, 600);
  assert.deepEqual([t.pipes[0].foreign, t.pipes[0].stuck], [['audit'], true]);
});

test('the stores of a step that do not fit are counted', () => {
  const t = topology(app(2, {}, 30), 1200, 500);
  assert.equal(t.steps[0].stores.length + t.steps[0].moreStores, 30);
  assert.ok(t.steps[0].moreStores > 0);
  assert.ok(t.steps[0].y + t.steps[0].h <= t.height);
});
