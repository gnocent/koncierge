import assert from 'node:assert/strict';
import { test } from 'node:test';
import { flowFrame, roomOf, TOP } from '../src/pages/flow/frame.ts';
import { flowLines } from '../src/pages/flow/model.ts';
import type { Flow, FlowNode } from '../src/lib/api/flow.ts';

const node = (id: string, kind: FlowNode['kind'], o: Partial<FlowNode> = {}): FlowNode => ({ id, kind, name: id, count: 1, rate: 10, pairs: 1, trouble: 0, readers: 1, ...o });

/** `n` topics and as many consumer groups, one of each reading; a few late, one topic in five unread, one rate far above the others. */
function flow(n: number): Flow {
  const ids = [...Array(n).keys()];
  const unread = (i: number) => i % 5 === 4;
  return {
    level: 'topics',
    producers: ids.map((i) => node(`p:t:${i}`, 'producers', { count: 3 })),
    topics: ids.map((i) => node(`t:${i}`, 'topic', { rate: i === 2 ? 4000 : 10 + i, ...(unread(i) ? { readers: 0, no_reader: 1, pairs: 0 } : {}), trouble: i < 3 ? 1 : 0 })),
    groups: ids.filter((i) => !unread(i)).map((i) => node(`g:${i}`, 'group', { rate: i === 2 ? 4000 : 10 + i })),
    links: ids.filter((i) => !unread(i)).map((i) => ({ source: `t:${i}`, target: `g:${i}`, kind: 'read' as const, rate: i === 2 ? 4000 : 10 + i, lag: 0, state: 'ok' as const, pairs: 3, trouble: i < 3 ? 2 : 0, bad: i < 3 ? 1 : 0 })),
  } as unknown as Flow;
}

test('nothing overlaps or leaves the drawing: 12, 30 and 60 lines, at three widths and two heights', () => {
  for (const n of [12, 30, 60]) {
    for (const w of [835, 1131, 1610]) {
      for (const h of [330, 545]) {
        const lines = flowLines(flow(n), null, roomOf(h));
        const f = flowFrame({ lines, w, h, crowd: false });
        const at = `${n} lines, ${w} x ${h}`;
        f.topics.forEach((t, i) => {
          assert.ok(t.y >= TOP - 1 && t.y + t.h <= h, `topic out, ${at}`);
          if (i) assert.ok(t.y >= f.topics[i - 1].y + f.topics[i - 1].h, `topics overlap, ${at}`);
        });
        f.groups.forEach((g, i) => {
          // The two text lines of a consumer group reach 15 px above its middle and 18 under it.
          assert.ok(g.c - 15 >= TOP - 1 && g.c + 18 <= h, `group out, ${at}`);
          if (i) assert.ok(g.c - f.groups[i - 1].c >= 33, `groups overlap, ${at}`);
        });
        for (const r of f.ribbons) assert.ok(Math.min(r.y0, r.y1) >= 0 && Math.max(r.y0, r.y1) + r.w <= h, `ribbon out, ${at}`);
        const x = f.x;
        assert.ok(x.p1 < x.t0 && x.t0 + 100 < x.t1 && x.t1 + 80 < x.g0 && x.g0 < x.g1 && x.g1 < x.d0 && x.d0 < x.d1 && x.d1 < w, `columns, ${at}`);
      }
    }
  }
});

test('a ribbon of several readings is shared by its counts, the late ones above', () => {
  const lines = flowLines(flow(3), null, roomOf(545));
  const r = flowFrame({ lines, w: 1131, h: 545, crowd: false }).ribbons.find((x) => x.link.parts.bad)!;
  assert.deepEqual(r.parts.map((p) => p.tone), ['bad', 'warn', 'ok']);
  assert.ok(Math.abs(r.parts.reduce((a, p) => a + p.w, 0) - r.w) < 1e-9);
  assert.equal(r.parts[0].y0, r.y0);
});

test('a topic that nobody reads is a dead end', () => {
  const f = flowFrame({ lines: flowLines(flow(5), null, roomOf(545)), w: 1131, h: 545, crowd: false });
  assert.deepEqual(f.topics.filter((t) => t.stub).map((t) => t.line.id), ['t:4']);
});

test('an age measured every five minutes fills the finer columns, not a real hole', async () => {
  const { heldAges } = await import('../src/pages/flow/frame.ts');
  assert.deepEqual(heldAges([1, null, null, null, null, 2, null, null, null, null, null, null], 60), [1, 1, 1, 1, 1, 2, 2, 2, 2, 2, null, null]);
  assert.deepEqual(heldAges([null, 3, null], 900), [null, 3, null]);
  assert.equal(heldAges([null, null], 60), null);
  assert.equal(heldAges(undefined, 60), null);
});
