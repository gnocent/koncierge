// The summary of one connector: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Connector } from '../src/lib/api/ecosystem.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { summary } = await import('../src/pages/connector/summary.ts');

const words = { t: ((k: string) => k) as never, tn: ((k: string, n: number) => `${k} ${n}`) as never };
const connector = (more: Partial<Connector>): Connector => ({
  connect: 'main', name: 'c', type: 'sink', class: 'S3Sink', state: 'RUNNING', health: 'RUNNING', task_states: {}, topics: ['t'], all_topics: ['t'], topics_total: 1,
  failures_7d: 0, at: 0, config: {}, tasks: [{ id: 0, state: 'RUNNING', worker: 'w:8083' }], ...more,
});
const read = (more: Partial<Connector>, rows = 12) => summary({ connector: connector(more), now: 1_000_000, rows, words });
const parts = (n: number) => [...Array(n)].map((_, i) => ({ topic: 't', partition: i, position: 0, end: i, lag: i, task: i % 2 }));
const sink = (n: number, members = 2) => ({ group: 'g', read: true, at: 1, partitions: parts(n), members, subjects: [] });

test('a sink: its partitions, the failed task first with its setting, an empty consumer group said', () => {
  const s = read({
    sink: sink(3, 0), tasks: [{ id: 0, state: 'RUNNING' }, { id: 1, state: 'FAILED', failed_since: 1000, cause_text: 'no bucket' }],
    causes: [{ task: 1, code: 'target_missing', exception: 'E', rank: 1, line: '', setting: 's3.bucket.name', gestures: [] }],
    config: { 's3.region': 'eu-west-3', 'format.class': 'a.b.ParquetFormat' },
  });
  assert.deepEqual(s.partitions.map((p) => [p.name, p.share, p.late]), [['p0', 0, false], ['p1', 0.5, true], ['p2', 1, true]]);
  assert.deepEqual(s.tasks.map((x) => [x.id, x.tone, x.quote, x.setting]), [[1, 'bad', 'no bucket', 's3.bucket.name'], [0, 'ok', undefined, undefined]]);
  assert.deepEqual([s.emptyGroup, s.tasks[1].text, s.outside.extra], [true, 'csheet.sum.readsNothing', 'csheet.sum.regionIn']);
});

test('24 partitions that do not fit: the most behind, and how many are left', () => {
  const s = read({ sink: sink(24) });
  assert.deepEqual([s.partitions.length, s.partitions[0].name, s.more], [11, 'p13', 13]);
});

test('a source that runs: its positions; unreadable or absent positions are said', () => {
  const offsets = { kind: 'source' as const, at: 5000, items: [{ partition: { server: 'pg' }, offset: { lsn: 12 } }] };
  const s = read({ type: 'source', offsets });
  assert.deepEqual([s.positions, s.partitions, s.notes.map((n) => n.testid)], [[{ partition: 'server pg', offset: 'lsn 12' }], [], ['connector-offsets-at']]);
  assert.deepEqual(read({ type: 'source', offsets: { ...offsets, at: 0, items: [], error: 'unreachable' } }).notes.map((n) => n.text), ['connect.offsets.errorNever']);
  assert.deepEqual(read({ type: 'source' }).notes.map((n) => n.testid), ['connector-offsets-unread']);
  assert.deepEqual(read({ type: 'source', offsets: { ...offsets, unsupported: true } }).notes.map((n) => n.testid), ['connector-offsets-unsupported']);
});

test('more than four tasks: three cards, the failed ones first', () => {
  const s = read({ tasks: [...Array(6)].map((_, id) => ({ id, state: id === 5 ? 'FAILED' : 'RUNNING' })) });
  assert.deepEqual([s.tasks.map((x) => x.id), s.moreTasks], [[5, 0, 1], 3]);
});
