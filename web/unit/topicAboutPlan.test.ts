import assert from 'node:assert/strict';
import test from 'node:test';
import { plan, type Box, type Held, type Rack } from '../src/pages/topic/about/plan.ts';

const racksOf = (n: number): Rack[] => [0, 1, 2].map((r) => ({ name: `r${r}`, brokers: Array.from({ length: n / 3 }, (_, i) => ({ id: r * (n / 3) + i + 1, host: `h${r}-${Math.floor(i / 2)}` })) }));
const partsOf = (n: number, brokers: number): Held[] => Array.from({ length: n }, (_, id) => ({ id, leader: (id % brokers) + 1, replicas: [0, 1, 2].map((k) => ((id + k * (brokers / 3)) % brokers) + 1) }));
const inside = (a: Box, b: Box) => a.x >= b.x - 0.01 && a.y >= b.y - 0.01 && a.x + a.w <= b.x + b.w + 0.01 && a.y + a.h <= b.y + b.h + 0.01;
const apart = (l: Box[]) => l.every((a, i) => l.slice(i + 1).every((b) => a.x + a.w <= b.x + 0.01 || b.x + b.w <= a.x + 0.01 || a.y + a.h <= b.y + 0.01 || b.y + b.h <= a.y + 0.01));

test('nothing overlaps, from 12 to 200 partitions and from 3 to 96 brokers', () => {
  for (const n of [12, 24, 48, 200])
    for (const b of [3, 12, 96]) {
      const card = { x: 204, y: 36, w: 520, h: 612 };
      const p = plan({ box: card, racks: racksOf(b), parts: partsOf(n, b), named: new Set([0, 1]) });
      const at = `${n} partitions, ${b} brokers`;
      assert.equal(p.crowd, b > 14, at);
      assert.equal(p.density, n > 24 ? 'squares' : n > 12 ? 'bare' : 'chips', at);
      assert.ok(apart(p.zones) && p.zones.every((z) => inside(z, card)), at);
      for (const z of p.zones) {
        assert.ok(apart(z.rows) && z.rows.every((r) => inside(r, z)), at);
        assert.ok(apart(z.machines) && z.machines.every((m) => inside(m, z) && apart(m.gauges) && m.gauges.every((g) => inside(g, m))), at);
        for (const r of z.rows) assert.ok(apart(r.chips) && r.chips.every((c) => c.w > 0 && inside(c, r)), `${at}, broker ${r.broker}`);
      }
      if (!p.crowd) assert.equal(p.zones.flatMap((z) => z.rows.flatMap((r) => r.chips)).length, n * 3, at);
    }
});

test('a broker that holds nothing says so', () => {
  const p = plan({ box: { x: 0, w: 520, h: 612 }, racks: racksOf(6), parts: [{ id: 0, leader: 1, replicas: [1] }] });
  assert.deepEqual(p.zones.flatMap((z) => z.rows).filter((r) => !r.empty).map((r) => r.broker), [1]);
});

test('every line leaves the room of its rate, by smaller chips then by squares', () => {
  const racks = [{ name: 'a', brokers: [{ id: 1, host: 'h1' }, { id: 2, host: 'h2' }] }];
  // Broker 2 holds every copy: two leaders and ten copies out of 24 partitions, then 48 partitions.
  for (const n of [24, 48]) {
    const parts = Array.from({ length: n }, (_, id) => ({ id, leader: id < n - 10 ? 1 : 2, replicas: id < n - 10 ? [1] : [2] }));
    parts.forEach((q, id) => { if (id < 10) q.replicas = [1, 2]; });
    for (const w of [424, 505]) {
      const p = plan({ box: { x: 0, w, h: 600 }, racks, parts, named: new Set([n - 1]) });
      for (const row of p.zones[0].rows) for (const c of row.chips) assert.ok(c.x + c.w <= row.x + row.w - 100 + 0.5, `${n} in ${w}: broker ${row.broker} ${c.x + c.w}`);
    }
  }
});
