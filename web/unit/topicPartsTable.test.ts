// The table and the filters of the Partitions tab of a topic: `npm run test:unit`.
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
const { kept, readOnly, table } = await import('../src/pages/topic/parts/table.ts');

const range = (n: number) => Array.from({ length: n }, (_, i) => i);
const map = { racks: [{ name: 'a', machines: [{ name: 'h', brokers: [1, 2, 3].map((id) => ({ id, host: 'h', lost: false })) }] }] } as unknown as ClusterMap;
const part = (id: number, over: Partial<PartitionInfo> = {}): PartitionInfo => ({ id, leader: 1, replicas: [1, 2], isr: [1, 2], ...over });
function facts(parts: PartitionInfo[], sizes: (number | null)[] = []) {
  const dist = { axes: [{ key: 'size', values: sizes.flatMap((value, i) => (value === null ? [] : [{ id: String(i), value }])), reference: 100 }] } as unknown as Distribution;
  return partsFacts({ partitions: parts, summary: {} } as unknown as TopicDetail, map, dist);
}
const ids = (r: { lines: { p: { id: number } }[] }) => r.lines.map((l) => l.p.id);

test('sorted by a figure, the unknown is last whatever the direction', () => {
  const f = facts([part(0), part(1), part(2)], [10, null, 30]);
  const by = (down: boolean) => ids(table(f, { rows: f.partitions, sort: 'size', down, all: false }));
  assert.deepEqual(by(true), [2, 0, 1]);
  assert.deepEqual(by(false), [0, 2, 1]);
});

test('by number up to thirty; beyond, the worst first and sixty lines', () => {
  const small = facts([part(1, { leader: -1, isr: [] }), part(0)]);
  assert.deepEqual(ids(table(small, { rows: small.partitions, sort: null, down: true, all: false })), [0, 1]);
  const f = facts(range(100).map((i) => part(i, i === 70 ? { leader: -1, isr: [] } : i === 80 ? { isr: [1] } : {})));
  const r = table(f, { rows: f.partitions, sort: null, down: true, all: false });
  assert.deepEqual(ids(r).slice(0, 3), [70, 80, 0]);
  assert.equal(r.lines.length, 60);
  assert.equal(r.others, 40);
  assert.equal(table(f, { rows: f.partitions, sort: null, down: true, all: true }).lines.length, 100);
});

test('the field names a partition or a broker, the filters add up', () => {
  const f = facts([part(0, { replicas: [1, 3], isr: [1, 3] }), part(1, { isr: [1] }), part(2, { leader: -1, isr: [] }), part(3)]);
  const by = (q: string, only = '') => kept(f, { q, only: readOnly(only), weight: 'size' }).map((p) => p.id);
  assert.deepEqual(by('p3'), [3]);
  assert.deepEqual(by('b3'), [0]);
  assert.deepEqual(by('broker 2'), [1, 2, 3]);
  assert.deepEqual(by('3'), [0, 3]);
  assert.deepEqual(by('zz'), []);
  assert.deepEqual(by('', 'off,behind,nothing'), [1, 2]);
});
