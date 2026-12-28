import { test } from 'node:test';
import assert from 'node:assert/strict';
import { contient, inter, MARGE, poseBulle, reunion } from '../src/lib/aide/pose.ts';

const fen = { w: 1440, h: 900 };
const bulle = { w: 330, h: 200 };

test('reunion: the box around all, empty ones left out', () => {
  assert.equal(reunion([]), null);
  assert.equal(reunion([{ x: 1, y: 1, w: 0, h: 5 }]), null);
  assert.deepEqual(reunion([{ x: 10, y: 20, w: 30, h: 40 }, { x: 100, y: 5, w: 10, h: 10 }, { x: 0, y: 0, w: 0, h: 0 }]), { x: 10, y: 5, w: 100, h: 55 });
});

test('inter and contient', () => {
  assert.deepEqual(inter({ x: 0, y: 0, w: 10, h: 10 }, { x: 5, y: 5, w: 10, h: 10 }), { x: 5, y: 5, w: 5, h: 5 });
  assert.equal(inter({ x: 0, y: 0, w: 10, h: 10 }, { x: 10, y: 0, w: 10, h: 10 }), null);
  assert.ok(contient({ x: 0, y: 0, w: 10, h: 10 }, 10, 0));
  assert.ok(!contient({ x: 0, y: 0, w: 10, h: 10 }, 11, 0));
});

test('poseBulle: right first, then left, below, above', () => {
  assert.deepEqual(poseBulle({ x: 100, y: 100, w: 200, h: 100 }, bulle, fen), { x: 314, y: 100, w: 330 });
  const left = poseBulle({ x: 1000, y: 100, w: 400, h: 100 }, bulle, fen);
  assert.equal(left.x, 1000 - 14 - 330);
  const below = poseBulle({ x: 100, y: 100, w: 1300, h: 100 }, bulle, fen);
  assert.equal(below.y, 214);
  const above = poseBulle({ x: 100, y: 600, w: 1300, h: 250 }, bulle, fen);
  assert.equal(above.y, 600 - 14 - 200);
});

test('poseBulle: a zone as big as the window puts the bubble in its bottom right corner, whole in the window', () => {
  const p = poseBulle({ x: 0, y: 0, w: 1440, h: 900 }, bulle, fen);
  assert.deepEqual(p, { x: 1440 - 330 - 14, y: 900 - 200 - 14, w: 330 });
});

test('poseBulle: always whole in the window', () => {
  for (const zone of [{ x: 0, y: 850, w: 50, h: 50 }, { x: 1400, y: 0, w: 40, h: 20 }, { x: 700, y: 400, w: 1000, h: 800 }]) {
    const p = poseBulle(zone, bulle, fen);
    assert.ok(p.x >= MARGE && p.y >= MARGE && p.x + p.w <= fen.w - MARGE && p.y + bulle.h <= fen.h - MARGE, JSON.stringify(p));
  }
});

test('poseBulle: under 800 px the width of the window less 16, under the zone else over it', () => {
  const fen2 = { w: 390, h: 800 };
  assert.deepEqual(poseBulle({ x: 20, y: 100, w: 300, h: 100 }, bulle, fen2), { x: 8, y: 214, w: 374 });
  assert.deepEqual(poseBulle({ x: 20, y: 500, w: 300, h: 200 }, bulle, fen2), { x: 8, y: 286, w: 374 });
});
