// Unit tests of the places of the board: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { BOX, filterRacks, isBig, plan, tallest, zoom, type Box, type MachinePlace, type PlanRack, type RackPlace } from '../src/pages/place/board/plan.ts';

const SIDE = 14;
const GAP = 12;

/** The columns that make the biggest places for `n` things of the shape `k` (width over height). */
function best(n: number, w: number, h: number, k: number, gap: number) {
  let out = { c: 1, r: n, w, h, s: -Infinity };
  for (let c = 1; c <= n; c++) {
    const r = Math.ceil(n / c);
    const cw = (w - (c - 1) * gap) / c;
    const ch = (h - (r - 1) * gap) / r;
    const s = Math.min(cw / k, ch) * Math.sqrt(n / (c * r));
    if (s > out.s + 0.5) out = { c, r, w: cw, h: ch, s };
  }
  return out;
}

/** The places as they were when every box filled the room: what a full cluster must keep. */
function filled(racks: PlanRack[], { width, top, bottom }: { width: number; top: number; bottom: number }): RackPlace[] {
  const n = racks.length;
  const cols = width < 600 ? 1 : n <= 4 ? n : n <= 9 ? 3 : 4;
  const rows = Math.ceil(n / cols);
  const w = (width - 2 * SIDE - (cols - 1) * GAP) / cols;
  const h = (bottom - top - (rows - 1) * GAP) / rows;
  const strip = h > 250 ? 30 : 0;
  return racks.map((rack, i) => {
    const x = SIDE + (i % cols) * (w + GAP);
    const y = top + Math.floor(i / cols) * (h + GAP);
    return { name: rack.name, x, y, w, h, strip, machines: machinesIn(rack, { x: x + 14, y: y + 34, w: w - 28, h: h - 34 - (strip ? strip + 4 : 10) }) };
  });
}

function machinesIn(rack: PlanRack, room: Box): MachinePlace[] {
  const n = rack.machines.length;
  const per = Math.max(1, ...rack.machines.map((m) => m.brokers.length));
  let pick = { c: 1, gap: 0, w: room.w, h: room.h, head: 0, tiles: { c: 1, w: 0, h: 0 }, full: -Infinity };
  for (let c = 1; c <= n; c++) {
    const gap = n > 4 ? 6 : 8;
    const r = Math.ceil(n / c);
    const w = (room.w - (c - 1) * gap) / c;
    const h = (room.h - (r - 1) * gap) / r;
    const head = h > 130 ? 28 : 21;
    const tiles = best(per, w - 12, h - head - 6, 0.5, w > 200 ? 6 : 4);
    const full = tiles.s * (n / (c * r)) ** 2;
    if (full > pick.full) pick = { c, gap, w, h, head, tiles, full };
  }
  const { c, gap, w, h, head, tiles } = pick;
  const between = w > 200 ? 6 : 4;
  return rack.machines.map((m, j) => {
    const x = room.x + (j % c) * (w + gap);
    const y = room.y + Math.floor(j / c) * (h + gap);
    return {
      name: m.name,
      x,
      y,
      w,
      h,
      head,
      tiles: m.brokers.map((id, k) => ({ id, x: x + 6 + (k % tiles.c) * (tiles.w + between), y: y + head + Math.floor(k / tiles.c) * (tiles.h + between), w: tiles.w, h: tiles.h })),
    };
  });
}

/** `brokers` spread over `racks`, each rack of machines of `per` brokers. */
function cluster(brokers: number, racks: number, per: number): PlanRack[] {
  const out: PlanRack[] = Array.from({ length: racks }, (_, i) => ({ name: racks === 1 ? '' : `r${i}`, machines: [] }));
  for (let id = 1; id <= brokers; id++) {
    const rack = out[(id - 1) % racks];
    const last = rack.machines.at(-1);
    if (last && last.brokers.length < per) last.brokers.push(id);
    else rack.machines.push({ name: `m${id}`, brokers: [id] });
  }
  return out;
}

const inside = (a: Box, b: Box) => a.x >= b.x - 0.01 && a.y >= b.y - 0.01 && a.x + a.w <= b.x + b.w + 0.01 && a.y + a.h <= b.y + b.h + 0.01;
const apart = (list: Box[]) => list.every((a, i) => list.slice(i + 1).every((b) => a.x + a.w <= b.x + 0.01 || b.x + b.w <= a.x + 0.01 || a.y + a.h <= b.y + 0.01 || b.y + b.h <= a.y + 0.01));

const CASES: [string, PlanRack[]][] = [
  ['1 broker', cluster(1, 1, 1)],
  ['12 brokers', cluster(12, 3, 4)],
  ['36 brokers', cluster(36, 3, 1)],
  ['36 brokers, 4 to a machine', cluster(36, 3, 4)],
  ['96 brokers', cluster(96, 3, 8)],
  ['9 racks', cluster(27, 9, 1)],
  ['no rack', cluster(12, 1, 1)],
];

for (const [name, racks] of CASES)
  for (const [width, bottom] of [[1100, 700], [900, 560], [390, 2400]]) {
    test(`${name} in ${width}: nothing overlaps nor sticks out`, () => {
      const places = plan(racks, { width, top: 14, bottom });
      assert.equal(places.length, racks.length);
      assert.ok(apart(places));
      for (const r of places) {
        assert.ok(inside(r, { x: 0, y: 14, w: width, h: bottom - 14 }), r.name);
        assert.ok(apart(r.machines));
        for (const m of r.machines) {
          assert.ok(inside(m, r), m.name);
          assert.ok(apart(m.tiles), m.name);
          for (const t of m.tiles) assert.ok(t.w > 0 && t.h > 0 && inside(t, m), `broker ${t.id}: ${JSON.stringify(t)}`);
        }
      }
      assert.deepEqual(places.flatMap((r) => r.machines.flatMap((m) => m.tiles.map((t) => t.id))).sort((a, b) => a - b), racks.flatMap((r) => r.machines.flatMap((m) => m.brokers)).sort((a, b) => a - b));
    });
  }

test('a few brokers are told in full, a crowd is not', () => {
  const tiles = (brokers: number, per: number) => plan(cluster(brokers, 3, per), { width: 1100, top: 14, bottom: 700 }).flatMap((r) => r.machines.flatMap((m) => m.tiles));
  assert.ok(tiles(6, 1).every(isBig));
  assert.ok(!tiles(96, 8).some(isBig));
});

test('a low rack has no foot', () => {
  assert.equal(plan(cluster(3, 3, 1), { width: 1100, top: 14, bottom: 700 })[0].strip, 30);
  assert.equal(plan(cluster(9, 9, 1), { width: 1100, top: 14, bottom: 700 })[0].strip, 0);
});

test('a filter keeps a rack by its name, else a machine, else a broker', () => {
  const racks = [{ name: 'par1-a', machines: [{ name: 'kafka-a1', brokers: [1, 2] }] }, { name: 'par1-b', machines: [{ name: 'kafka-b1', brokers: [3] }, { name: 'kafka-b2', brokers: [12] }] }];
  assert.equal(filterRacks(racks, ''), racks);
  assert.deepEqual(filterRacks(racks, 'PAR1-B'), [racks[1]]);
  assert.deepEqual(filterRacks(racks, 'kafka-b2'), [{ name: 'par1-b', machines: [racks[1].machines[1]] }]);
  assert.deepEqual(filterRacks(racks, '2'), [{ name: 'par1-a', machines: [{ name: 'kafka-a1', brokers: [2] }] }, { name: 'par1-b', machines: [racks[1].machines[1]] }]);
  assert.deepEqual(filterRacks(racks, 'Broker 12'), [{ name: 'par1-b', machines: [racks[1].machines[1]] }]);
  assert.deepEqual(filterRacks(racks, 'zz'), []);
});

/** `[width, height of the room]` of the board on screens of 1280, 1440 and 1920. */
const SCREENS = [[971, 582], [1131, 582], [1611, 762]];
const tilesOf = (p: RackPlace[]) => p.flatMap((r) => r.machines.flatMap((m) => m.tiles));

test('a box has a size that fits it, and the room left goes around: the same on both sides, a third above', () => {
  for (const [width, height] of SCREENS)
    for (const racks of [1, 2, 3, 4])
      for (const per of [1, 2])
        for (let n = racks * per; n <= 24; n++) {
          const places = plan(cluster(n, racks, per), { width, top: 14, bottom: height - 30 });
          const say = `${width} ${n} brokers, ${racks} racks, ${per} a machine`;
          for (const t of tilesOf(places)) assert.ok(t.w <= BOX.top.w + 0.6 && t.h <= tallest(t.w) + 0.6, `${say}: ${t.w}×${t.h}`);
          const tiles = tilesOf(places);
          assert.ok(apart(tiles.map((t) => ({ ...t, w: t.w + 3.9 }))), say);
          for (const r of places) assert.ok(inside(r, { x: 14, y: 14, w: width - 28, h: height - 44 }), say);
          const left = Math.min(...places.map((r) => r.x)), right = width - Math.max(...places.map((r) => r.x + r.w));
          assert.ok(Math.abs(left - right) <= 2, `${say}: ${left} and ${right}`);
          const above = Math.min(...places.map((r) => r.y)) - 14, under = height - 30 - Math.max(...places.map((r) => r.y + r.h));
          assert.ok(Math.abs(under - 2 * above) <= 2, `${say}: ${above} above, ${under} under`);
        }
});

test('from twelve brokers at 1440, nothing moves where a box was not stretched', () => {
  let compared = 0;
  for (const racks of [1, 2, 3, 4])
    for (const per of [1, 2])
      for (let n = 12; n <= 24; n++) {
        const o = { width: 1131, top: 14, bottom: 552 };
        const now = tilesOf(plan(cluster(n, racks, per), o));
        const before = tilesOf(filled(cluster(n, racks, per), o));
        // Thin boxes as tall as the room are what the rule puts an end to.
        if (before.some((b) => b.h > BOX.top.h)) continue;
        compared++;
        before.forEach((b, i) => {
          const t = now[i];
          assert.ok(Math.abs(b.x - t.x) + Math.abs(b.y - t.y) + Math.abs(b.w - t.w) + Math.abs(b.h - t.h) < 12 && Math.abs(b.w - t.w) < 2 && Math.abs(b.h - t.h) < 3, `${n} brokers, ${racks} racks, ${per} a machine: ${JSON.stringify([b, t])}`);
        });
      }
  assert.ok(compared > 60, String(compared));
});

test('a few brokers: boxes of 260 at most, further apart, and their small drawings larger', () => {
  const [a] = tilesOf(plan(cluster(3, 1, 3), { width: 1611, top: 14, bottom: 732 }));
  assert.equal(a.w, BOX.top.w);
  assert.equal(a.h, tallest(a.w));
  assert.ok(zoom(a.w) > 1.9 && zoom(132) === 1);
});

test('the foot a page keeps under each box is added to what a box can use', () => {
  const [a] = tilesOf(plan(cluster(3, 1, 1), { width: 1131, top: 14, bottom: 800, under: 122 }));
  assert.ok(a.h > tallest(a.w) && a.h <= tallest(a.w) + 122);
});
