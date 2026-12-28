// The geometry of the drawing of the list of the Streams applications: nothing over anything. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { StreamItem } from '../src/lib/api/ecosystem.ts';
import { frame } from '../src/pages/streams/frame.ts';

const app = (name: string, steps: number, wrong: boolean, instances = 3) => ({
  name, sources: ['a', 'b', 'c', 'd', 'e'], findings: wrong ? [{ code: 'behind', level: 'bad' }] : [],
  steps: Array.from({ length: steps }, (_, index) => ({ index, stores: Array.from({ length: index === 0 ? 9 : 1 }, (_, j) => ({ name: `s${j}`, bytes: 1, copies: 3 })) })),
  instances: { known: true, items: Array.from({ length: instances }, () => ({})), before: { state: 'dropped', count: instances + 12 } },
} as unknown as StreamItem);
const apps = (n: number, steps: number, wrong = 2) => Array.from({ length: n }, (_, i) => app(`app${i}`, steps, i < wrong));

interface Span { x: number; w: number }
const apart = (l: Span[], from: number, to: number, what: string) => {
  let at = from;
  for (const b of l) {
    assert.ok(b.x >= at - 0.01 && b.w > 0, `${what} over the one before: ${b.x} < ${at}`);
    at = b.x + b.w;
  }
  assert.ok(at <= to + 0.01, `${what} beyond its room: ${at} > ${to}`);
};

test('1, 4, 5 and 48 applications, 12 steps, at 900 and 1500 px: nothing over anything', () => {
  for (const n of [1, 4, 5, 48]) for (const steps of [1, 3, 12]) for (const width of [900, 1500]) {
    const f = frame(apps(n, steps), width, 560);
    const c = f.columns;
    apart([c.a0, c.a1, c.c0, c.c1].reduce<Span[]>((l, x, i, a) => (i % 2 ? [...l, { x: a[i - 1], w: x - a[i - 1] }] : l), []), 0, c.i0, 'column');
    assert.ok(c.i0 < c.w0 && c.w0 < c.w1 && c.w1 <= width, 'columns in order');
    apart([...f.tall.map((t) => ({ x: t.y, w: t.h })), ...f.rows.map((r) => ({ x: r.y, w: r.h }))], 0, f.height, `${n}/${steps}/${width} line`);
    for (const t of f.tall) {
      assert.ok(t.h <= 172);
      apart(t.topics.map((p) => ({ x: p.y, w: p.h })), t.y, t.y + t.h, 'topic');
      apart(t.seats.map((s) => ({ x: s.x, w: s.size })), c.i0, c.w0, 'seat');
      apart(t.steps.map((s) => ({ x: s.x, w: s.w })), c.c0, c.c1, `${n}/${steps}/${width} step`);
      for (const s of t.steps) if (t.roomy) apart(s.barrels.map((b) => ({ x: b.x, w: 17 })), s.x, s.x + s.w, 'barrel');
      assert.equal(t.steps.length + t.moreSteps, steps);
    }
    for (const r of f.rows) apart(r.steps.map((s) => ({ x: s.x, w: s.w })), c.c0, c.c1, 'small step');
    assert.equal(f.tall.length + f.rows.length + f.hidden, n);
  }
});

test('up to four all are tall; beyond, five at most of those with something found, then six lines and the count', () => {
  assert.equal(frame(apps(4, 1, 0), 1200, 560).tall.length, 4);
  const f = frame(apps(48, 1, 9), 1200, 560);
  assert.deepEqual([f.tall.length, f.rows.length, f.hidden, f.hiddenQuiet], [5, 6, 37, true]);
  assert.equal(frame(apps(48, 1, 20), 1200, 560).hiddenQuiet, false);
  assert.deepEqual([frame(apps(5, 1, 0), 1200, 560).tall.length, frame(apps(5, 1, 0), 1200, 560).rows.length], [0, 5]);
});

test('three topics then the rest, the stores that do not fit counted, the instances gone dashed', () => {
  const t = frame([app('a', 1, true, 2)], 1500, 560).tall[0];
  assert.deepEqual([t.topics.length, t.moreTopics], [3, 2]);
  assert.equal(t.steps[0].barrels.length + t.steps[0].moreStores, 9);
  assert.ok(t.steps[0].moreStores > 0);
  assert.deepEqual(t.seats.slice(0, 3).map((s) => s.here), [true, true, false]);
});

test('an application with neither steps nor instances read draws none', () => {
  const t = frame([{ name: 'a', sources: [], findings: undefined } as unknown as StreamItem], 900, 560).tall[0];
  assert.deepEqual([t.steps, t.seats, t.topics], [[], [], []]);
});

test('a low screen keeps each tall line high enough for its words, and the drawing grows', () => {
  const f = frame(apps(11, 1, 5), 900, 450);
  for (const t of f.tall) assert.ok(t.h >= 52, `${t.h}`);
  assert.ok(f.height >= f.rows.at(-1)!.y + 40);
  assert.equal(f.folded.length, f.hidden);
  const alone = frame(apps(20, 1, 5).slice(0, 5), 900, 300);
  assert.ok(alone.height >= alone.tall.at(-1)!.y + alone.tall.at(-1)!.h);
});
