// The geometry of the drawing of the Partitions tab of a topic up to thirty partitions: `npm run test:unit`.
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
const { rowsFrame, rowsMin } = await import('../src/pages/topic/parts/rows.ts');

const range = (n: number) => Array.from({ length: n }, (_, i) => i);
/** Six brokers, two by rack. */
const map = { racks: ['a', 'b', 'c'].map((name, r) => ({ name, machines: [{ name: `h${r}`, brokers: [2 * r + 1, 2 * r + 2].map((id) => ({ id, host: `h${r}`, lost: false })) }] })) } as unknown as ClusterMap;
const part = (id: number, over: Partial<PartitionInfo> = {}): PartitionInfo => ({ id, leader: 1, replicas: [1, 3, 5], isr: [1, 3, 5], size: 300, rate: 10, ...over });

function frame(parts: PartitionInfo[], { sizes = parts.map((_, i) => (i ? 100 : 400)), h = 700, w = 1200 }: { sizes?: (number | null)[]; h?: number; w?: number } = {}) {
  const dist = {
    axes: [{ key: 'size', values: sizes.flatMap((value, i) => (value === null ? [] : [{ id: String(i), value }])), reference: 100, outliers: ['0'] }],
  } as unknown as Distribution;
  const facts = partsFacts({ partitions: parts, summary: {} } as unknown as TopicDetail, map, dist);
  return { facts, f: rowsFrame({ facts, weight: 'size', w, h, chosen: 0 }) };
}

/** Every line is inside the drawing, one under the other, its copies in the columns of the racks and its bar before the value. */
function holds({ f }: ReturnType<typeof frame>) {
  for (const [i, r] of f.rows.entries()) {
    assert.ok(r.y - f.line / 2 >= f.top - 0.01 && r.y + f.line / 2 <= f.h - 70, `line ${i}`);
    assert.ok(f.x.a + r.len <= f.x.v - 90, `bar ${i}`);
    for (const c of r.copies) assert.ok(c.x - f.copy.w / 2 >= f.x.z && c.x + f.copy.w / 2 <= f.x.b, `copy ${i}`);
    assert.ok(f.copy.h < f.line, `copy ${i} under its line`);
  }
}

test('one partition: a single line that does not fill the height, no median', () => {
  const r = frame([part(0)]);
  holds(r);
  assert.equal(r.f.rows.length, 1);
  assert.equal(r.f.line, 58);
  assert.equal(r.f.median, null);
  assert.equal(r.f.rows[0].chosen, true);
});

test('twelve: the racks in order, the heaviest has the longest bar, an offline one has no leader', () => {
  const r = frame(range(12).map((i) => part(i, i === 5 ? { leader: -1, isr: [] } : {})));
  holds(r);
  assert.deepEqual(r.f.racks.map((x) => [x.name, x.copies]), [['a', 12], ['b', 12], ['c', 12]]);
  assert.equal(r.f.rows[0].hot, 'warn');
  assert.ok(r.f.rows[0].len > 3 * r.f.rows[1].len);
  assert.equal(r.f.rows[5].lead, null);
  assert.ok(r.f.median! > r.f.x.a && r.f.median! < r.f.x.v);
  assert.equal(r.f.brokers.find((b) => b.b.id === 2)!.copies, 0);
});

test('thirty at its least height stays readable, and an unmeasured weight is not zero', () => {
  const parts = range(30).map((i) => part(i));
  const min = rowsMin(frame(parts).facts);
  const r = frame(parts, { h: min.h, w: min.w, sizes: parts.map((_, i) => (i ? 100 : null)) });
  holds(r);
  assert.ok(r.f.line >= 16);
  assert.equal(r.f.rows[0].value, null);
  assert.equal(r.f.rows[0].len, 0);
});

test('a group of one broker beside larger ones keeps the room of its name; the others share the rest', () => {
  const wide = { racks: ['a', 'b', 'c'].map((name, r) => ({ name, machines: [{ name: `h${r}`, brokers: range(4).map((i) => ({ id: 4 * r + i + 1, host: `h${r}`, lost: false })) }] })) } as unknown as ClusterMap;
  const facts = partsFacts({ partitions: range(6).map((id) => part(id, { leader: 1, replicas: [1, 5, 99] })), summary: {} } as unknown as TopicDetail, wide, { axes: [] } as unknown as Distribution);
  for (const w of [900, 1100, 1500]) {
    const f = rowsFrame({ facts, weight: 'size', w, h: 700, chosen: 0 });
    const lost = f.racks.at(-1)!;
    assert.ok(lost.w >= 74, `${lost.w} at ${w}`);
    assert.ok(Math.abs(lost.x + lost.w - f.x.b) < 0.01, `ends at the edge at ${w}`);
    for (const r of f.rows) for (const c of r.copies) assert.ok(c.x - f.copy.w / 2 >= f.x.z && c.x + f.copy.w / 2 <= f.x.b);
  }
  // Racks of the same size keep theirs.
  const { f } = frame([part(0)], { w: 900 });
  assert.equal(new Set(f.racks.map((r) => Math.round(r.w))).size, 1);
});
