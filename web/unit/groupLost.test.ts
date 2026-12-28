// What the former screens of a consumer group said and the new ones keep: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GroupRetention, Position } from '../src/lib/api/groups.ts';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { positionRows } = await import('../src/lib/groupExport.ts');
const { keptSaid } = await import('../src/pages/group/lag/detail.ts');
const { movedTopics, tableAsked } = await import('../src/pages/group/history/detail.ts');

test('the export has the read rate of each partition, empty when not measured', () => {
  const p = (partition: number): Position => ({ topic: 'a', partition, member: 'm', lag: 3 });
  const rows = positionRows([p(0), p(1)], new Map([['a|0', 0]]), () => 'client');
  assert.deepEqual([rows[0].read_rate, rows[1].read_rate, rows[0].member], [0, null, 'client']);
});

const read = { topics: [{ topic: 'a', partitions: 2, retention_ms: 604_800_000, segment_ms: 3_600_000 }, { topic: 'b', partitions: 1, retention_ms: -1 }], items: [{ topic: 'a', partition: 0, history_ms: 2_400_000 }] } as unknown as GroupRetention;

test('what the topic keeps, only for a partition the retention threatens or has reached', () => {
  assert.deepEqual(keptSaid(read, { topic: 'a', partition: 0, status: 'danger', lost: null }), { retention: 604_800, segment: 3600, history: 2400 });
  assert.deepEqual(keptSaid(read, { topic: 'b', partition: 0, status: null, lost: 5 }), { retention: -1, segment: null, history: null });
  assert.equal(keptSaid(read, { topic: 'a', partition: 0, status: 'safe', lost: 0 }), null);
  assert.equal(keptSaid(null, { topic: 'a', partition: 0, status: 'danger', lost: null }), null);
});

test('the topics of the partitions that changed hands, each partition once', () => {
  const at = (topic: string, partition: number) => ({ topic, partition });
  assert.deepEqual(movedTopics([{ id: 'x', lost: [at('a', 0), at('b', 0), at('b', 1)], gained: [] }, { id: 'y', lost: [], gained: [at('a', 0), at('b', 0), at('b', 1)] }]), [{ topic: 'b', n: 2 }, { topic: 'a', n: 1 }]);
});

test('the table of the history is asked for by rbview or by as', () => {
  assert.deepEqual(['rbview=table', 'as=table', 'as=map', ''].map((q) => tableAsked(new URLSearchParams(q))), [true, true, false, false]);
});
