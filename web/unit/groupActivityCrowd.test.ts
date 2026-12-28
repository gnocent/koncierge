// Unit tests of the bands of Activity for a large consumer group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { CrowdLine } from '../src/lib/groupCrowd.ts';
import { crowdBands, hit, memberPlaces, topicPlaces } from '../src/pages/group/activity/crowd.ts';

const range = (n: number) => Array.from({ length: n }, (_, i) => i);
const line = (i: number, over: Partial<CrowdLine> = {}): CrowdLine => ({
  key: `f${i}`, name: `f${i}`, last: undefined, count: 1, topics: 1, partitions: 1, late: 0, lag: 0, produced: 100 - (i % 90), read: 5, behind: 0, open: false,
  cells: [0, 0], behindCells: [0, 0], rows: [], ...over,
});
const lines = (n: number, late = 0) => range(n).map((i) => line(i, i < late ? { late: 1, lag: 1000 - i } : {}));

test('at every size the bands hold in the height, none negative, and the tank keeps some room', () => {
  for (const h of [500, 579, 700, 900])
    for (const [tall, thin, equal] of [[1, 9, false], [1, 49, false], [12, 0, true], [3, 197, false], [0, 0, false]] as const)
      for (const n of [1, 4, 24, 40, 200])
        for (const late of [0, 1, n])
          for (const turns of [false, true])
            for (const one of [false, true]) {
              const b = crowdBands({ h, tall, thin, equal, none: !tall && !thin, turns, one, lines: lines(n, late), late: late > 0 });
              const used = b.flux + (one ? 31 : 0) + b.members + 11 + (b.turns ? b.turns + 11 : 0) + b.topics + 11;
              const tank = h - 60 - used - 11;
              const where = JSON.stringify({ h, tall, thin, n, late, turns, one, b, tank });
              assert.ok(b.flux >= 70 && b.machine >= 14 && b.line >= 0 && b.topics >= 18, where);
              assert.ok(tank >= 30 || (h < 579 && tank >= 0), where);
              const t = topicPlaces(lines(n, late), b, 100, late > 0);
              for (const p of [...t.named, ...t.rest]) assert.ok(p.h > 0 && p.y >= 100 && p.y + p.h <= 100 + b.topics + 0.5, `${where} ${p.y} ${p.h}`);
              assert.ok(t.named.length + t.rest.reduce((a, p) => a + p.line.count, 0) === n, where);
            }
});

test('late: five lines named at most, the others a line each, folded past 40 and all counted', () => {
  const b = crowdBands({ h: 700, tall: 1, thin: 9, equal: false, none: false, turns: false, one: false, lines: lines(100, 8), late: true });
  const t = topicPlaces(lines(100, 8), b, 0, true);
  assert.equal(t.named.length, 5);
  assert.ok(t.rest.length <= 40);
  assert.equal(t.rest.reduce((a, p) => a + p.line.count, 0), 95);
});

test('up to date: the height of a line is what is produced for it', () => {
  const all = [line(0, { produced: 600 }), line(1, { produced: 300 }), line(2, { produced: 100 })];
  const b = crowdBands({ h: 700, tall: 1, thin: 9, equal: false, none: false, turns: false, one: false, lines: all, late: false });
  const t = topicPlaces(all, b, 0, false);
  assert.ok(Math.abs(t.rest[0].h / t.rest[1].h - 2) < 0.01);
});

test('the machines in cause tall, the others one line each, and the object under a point', () => {
  const p = memberPlaces({ tall: 2, thin: 3, equal: false, machine: 36, line: 5 }, 100);
  assert.deepEqual(p.tall, [118, 159]);
  assert.deepEqual(p.thin, [200, 205, 210]);
  const zones = [{ y0: 200, y1: 205, key: 'a' }, { y0: 205, y1: 210, key: 'b' }];
  assert.equal(hit(zones, 207)?.key, 'b');
  assert.equal(hit(zones, 100), null);
});
