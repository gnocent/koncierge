// The geometry of the drawing of the Partitions tab of a topic past thirty partitions: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { ClusterMap } from '../src/lib/api/home.ts';
import type { Distribution, PartitionInfo, TopicDetail } from '../src/lib/api/topics.ts';

registerHooks({
  resolve: (specifier, context, next) => {
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { partsFacts } = await import('../src/pages/topic/parts/facts.ts');
const { gridFrame, gridMin } = await import('../src/pages/topic/parts/grid.ts');

const range = (n: number) => Array.from({ length: n }, (_, i) => i);
/** Twelve brokers, four by rack. */
const map = { racks: ['a', 'b', 'c'].map((name, r) => ({ name, machines: [{ name: `h${r}`, brokers: range(4).map((i) => ({ id: 4 * r + i + 1, host: `h${r}`, lost: false })) }] })) } as unknown as ClusterMap;
const part = (id: number): PartitionInfo => ({ id, leader: 1 + (id % 12), replicas: [1 + (id % 12), 1 + ((id + 4) % 12)], isr: [1 + (id % 12), 1 + ((id + 4) % 12)], size: 300 });

function frame(n: number, w = 1100, h?: number) {
  const dist = { axes: [{ key: 'size', values: range(n).map((i) => ({ id: String(i), value: i === 7 ? 500 : 100 })), reference: 100, outliers: ['7'] }] } as unknown as Distribution;
  const facts = partsFacts({ partitions: range(n).map(part), summary: {} } as unknown as TopicDetail, map, dist);
  return { facts, f: gridFrame({ facts, weight: 'size', w, h: h ?? Math.max(560, gridMin(facts)), chosen: 9 }) };
}

/** The squares hold left of the racks without overlapping, the boxes of the brokers inside their racks. */
function holds({ f }: ReturnType<typeof frame>) {
  const last = f.cells[f.cells.length - 1];
  assert.ok(f.cell.w >= 6 && f.cell.h >= 6, `square ${f.cell.w}x${f.cell.h}`);
  assert.ok(Math.max(...f.cells.map((c) => c.x + f.cell.w)) <= f.end + 0.01);
  assert.ok(last.y + f.cell.h <= f.h);
  assert.ok(f.cells[1].x >= f.cells[0].x + f.cell.w && f.cells[f.cols].y >= f.cells[0].y + f.cell.h);
  for (const r of f.racks) for (const b of r.brokers) assert.ok(b.x >= r.x && b.x + b.w <= r.x + r.w && b.y + b.h <= r.y + r.h + 0.01, `broker ${b.b.id}`);
  assert.ok(f.racks[2].y + f.racks[2].h <= f.h && f.zx > f.end);
}

test('31: each square numbered; the ways of the one that stands out and of the chosen one', () => {
  const r = frame(31);
  holds(r);
  assert.equal(r.f.numbered, true);
  assert.deepEqual([...new Set(r.f.ways.map((w) => w.partition))], [7, 9]);
  assert.equal(r.f.ways.filter((w) => w.lead).length, 2);
  assert.equal(r.f.cells[7].hot, 'warn');
  assert.equal(r.f.cells[9].chosen, true);
});

test('500 and 1000: rows named by their first number, 25 a row, inside the drawing at 1280 and 1440', () => {
  for (const n of [500, 1000]) {
    for (const w of [900, 1130]) {
      const r = frame(n, w);
      holds(r);
      assert.equal(r.f.cols, w >= 1000 ? 25 : 20);
      assert.equal(r.f.cells.length, n);
    }
  }
  const big = frame(1000);
  assert.equal(big.f.numbered, false);
  assert.equal(big.f.labels[1].id, 25);
});
