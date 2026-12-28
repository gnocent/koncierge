// Unit tests of the layout of the miniature of a cluster: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { brokerState, layoutMiniature, lastRate, MAX_BROKERS, MIN_CELL, type MiniLayout } from '../src/lib/fleetMiniature.ts';
import type { FleetTopology } from '../src/lib/api/home.ts';

const mk = (racks: number, hostsPer: number, perHost: number, named = true): FleetTopology => {
  let id = 0;
  return { racks: Array.from({ length: racks }, (_, r) => ({ name: named ? `r${r}` : '', hosts: Array.from({ length: hostsPer }, (_, h) => ({ name: `h${r}${h}`, brokers: Array.from({ length: perHost }, () => ({ id: ++id, online: true })) })) })) };
};
const cells = (l: MiniLayout) => l.racks.flatMap((r) => r.hosts.flatMap((h) => h.cells));
function noOverlap(l: MiniLayout) {
  const cs = cells(l);
  for (const c of cs) {
    assert.ok(c.x >= 0 && c.y >= 0 && c.x + c.size <= l.width && c.y + c.size <= l.ribbon.y, 'inside the drawing');
    assert.ok(c.size >= MIN_CELL);
  }
  for (let i = 0; i < cs.length; i++) for (let j = i + 1; j < cs.length; j++) {
    const a = cs[i], b = cs[j];
    assert.ok(a.x + a.size <= b.x || b.x + b.size <= a.x || a.y + a.size <= b.y || b.y + b.size <= a.y, `cells ${i} and ${j} overlap`);
  }
}

test('one broker: one rack, one cell, large', () => {
  const l = layoutMiniature(mk(1, 1, 1), 300);
  assert.equal(cells(l).length, 1);
  assert.ok(cells(l)[0].size >= 20);
  noOverlap(l);
});

test('3 racks of 4 brokers: 12 cells, no overlap, racks side by side', () => {
  const l = layoutMiniature(mk(3, 1, 4), 300);
  assert.equal(l.racks.length, 3);
  assert.equal(cells(l).length, 12);
  assert.ok(l.racks[0].x + l.racks[0].w <= l.racks[1].x);
  noOverlap(l);
});

test('60 brokers on 6 racks and in one rack: every one drawn, readable', () => {
  for (const t of [mk(6, 1, 10), mk(1, 1, 60), mk(6, 2, 5)]) {
    const l = layoutMiniature(t, 300);
    assert.equal(cells(l).filter((c) => c.more === undefined).length, 60);
    noOverlap(l);
  }
});

test('beyond the limit the brokers are grouped in a +n cell, the total drawn stays at the limit', () => {
  const l = layoutMiniature(mk(2, 1, 100), 300);
  const cs = cells(l);
  assert.ok(cs.length <= MAX_BROKERS);
  assert.equal(cs.filter((c) => c.more !== undefined).reduce((n, c) => n + (c.more ?? 0), 0) + cs.filter((c) => c.more === undefined).length, 200);
  noOverlap(l);
  const many = layoutMiniature(mk(9, 1, 2), 300);
  assert.equal(many.racks.length, 6);
  assert.equal(cells(many).find((c) => c.more !== undefined)?.more, 8);
  noOverlap(many);
});

test('a cluster without rack declared has one unnamed rack', () => {
  const l = layoutMiniature(mk(1, 3, 2, false), 300);
  assert.equal(l.racks.length, 1);
  assert.equal(l.racks[0].name, '');
  assert.equal(l.racks[0].hosts.length, 3);
  noOverlap(l);
});

test('an offline broker is counted and its state differs; disk thresholds at 80 and 90', () => {
  const t = mk(1, 1, 3);
  t.racks[0].hosts[0].brokers[1].online = false;
  const l = layoutMiniature(t, 300);
  assert.equal(l.offline, 1);
  assert.deepEqual(cells(l).map((c) => c.state), ['ok', 'off', 'ok']);
  assert.equal(brokerState({ online: true, disk: 84 }), 'ok');
  assert.equal(brokerState({ online: true, disk: 85 }), 'hot');
  assert.equal(brokerState({ online: true, disk: 94 }), 'hot');
  assert.equal(brokerState({ online: true, disk: 95 }), 'full');
  assert.equal(brokerState({ online: false, disk: 95 }), 'off');
});

test('the last known rate skips the holes', () => {
  assert.equal(lastRate([1, 2, null, null]), 2);
  assert.equal(lastRate([null]), undefined);
  assert.equal(lastRate(undefined), undefined);
});

test('the drawing is as high as its content, the flow crosses the racks, the brokers to look at are counted', () => {
  const t = mk(2, 1, 3);
  t.racks[0].hosts[0].brokers[0].disk = 85;
  t.racks[1].hosts[0].brokers[2].online = false;
  const l = layoutMiniature(t, 300);
  assert.equal(l.watch, 2);
  assert.ok(l.height < 150, 'compact');
  assert.ok(l.flowY > 0 && l.flowY < l.ribbon.y, 'the flow runs through the racks');
  assert.ok(cells(l)[0].size >= 18, 'numbers can be read');
  noOverlap(l);
});

test('the disk of a broker is judged from the objective of its cluster', () => {
  assert.equal(brokerState({ online: true, disk: 82 }), 'ok');
  assert.equal(brokerState({ online: true, disk: 82 }, 0.8), 'hot');
  assert.equal(brokerState({ online: true, disk: 91 }, 0.8), 'hot');
});
