// Unit tests of what the readers of a topic are said to do: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { EffectiveRetention, TopicReaderPlace, TopicReaders } from '../src/lib/api/topics.ts';

registerHooks({
  resolve: (specifier, context, next) => {
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { chosenReader, readerFacts } = await import('../src/pages/topic/readers/facts.ts');

const H = 3_600_000, D = 24 * H, NOW = 1_798_114_267_000;
const group = (over: Partial<TopicReaderPlace> = {}): TopicReaderPlace => ({ group: 'g', state: 'Stable', members: 3, rate: 10, lag: 0, ...over });
const answer = (items: TopicReaderPlace[], over: Partial<TopicReaders> = {}): TopicReaders => ({ at: NOW, live: true, partitions: [0, 1], items, ...over });
const retention = (verdict: EffectiveRetention['verdict'], over: Partial<EffectiveRetention> = {}): EffectiveRetention => ({ verdict, set_ms: 7 * D, set_bytes: -1, counts: {}, partitions: [], ...over });
const one = (over: Partial<TopicReaderPlace>) => readerFacts(answer([group(over)]), retention('time')).readers[0];
const said = (over: Partial<TopicReaderPlace>) => {
  const { kind, word, tone, age, since } = one(over);
  return { kind, word, tone, age, since };
};
const late = (ms: number, over: Partial<TopicReaderPlace> = {}) => ({ lag: 100, behind: { lo: ms, hi: ms, age: ms }, ...over });

test('a word of state each', () => {
  assert.deepEqual(said({}), { kind: 'ok', word: 'ok', tone: 'ok', age: 0, since: null });
  assert.deepEqual(said(late(30_000)), { kind: 'ok', word: 'ok', tone: 'ok', age: 30, since: null });
  assert.deepEqual(said(late(120_000)), { kind: 'late', word: 'late', tone: 'warn', age: 120, since: null });
  assert.deepEqual(said(late(H, { catchup: { state: 'never', since: NOW - H } })), { kind: 'late', word: 'slow', tone: 'bad', age: 3600, since: (NOW - H) / 1000 });
  assert.equal(said(late(H, { catchup: { state: 'eta' } })).word, 'catching');
  assert.equal(said(late(H, { catchup: { state: 'keeping_pace' } })).word, 'late');
  assert.equal(said(late(H, { coordination: 'manual', active: 'unknown', members: 0 })).word, 'lateUnknown');
  assert.equal(said(late(H, { coordination: 'manual', active: 'inactive', members: 0 })).word, 'stopped');
  assert.equal(said({ lag: undefined, lag_unreadable: 'refused' }).word, 'unread');
  assert.equal(said({ positions: { age_s: [0, 0], past_end: [1] } }).word, 'pastEnd');
  assert.equal(said({ members: 0 }).word, 'ok', 'nothing waits');
});

test('stopped for twelve days: red, since its last advance; for a minute too', () => {
  assert.deepEqual(said(late(12 * D, { members: 0, last_advance: NOW - 12 * D })), { kind: 'stopped', word: 'stopped', tone: 'bad', age: 12 * 86_400, since: (NOW - 12 * D) / 1000 });
  assert.equal(said(late(10_000, { members: 0 })).tone, 'bad');
});

test('what nothing dates is not measured, never up to date', () => {
  const none = { kind: 'unmeasured', word: 'unmeasured', tone: 'mute', since: null };
  assert.deepEqual(said({ ...late(0), undated: 1 }), { ...none, age: 0 });
  assert.deepEqual(said({ lag: 5 }), { ...none, age: null });
  assert.deepEqual(said({ lag: 5, behind: { lo: 20_000, open: true } }), { ...none, age: 20 });
  const g = one({ ...late(H), undated: 1 });
  assert.deepEqual([g.kind, g.atLeast], ['late', true]);
  assert.equal(one({ lag: 5, behind: { lo: 10 * 60_000, open: true } }).atLeast, true);
});

test('the rows, and where their bars begin', () => {
  const positions = { age_s: [0, 120], lag: [0, 7], lost: [0, 3], open: [1] };
  assert.deepEqual(one({ lag: 7, positions }).rows, [
    { id: 0, age: 0, lag: 0, lost: 0, open: false, pastEnd: false, start: 7 * 86_400 },
    { id: 1, age: 120, lag: 7, lost: 3, open: true, pastEnd: false, start: 7 * 86_400 },
  ]);
  const bands = readerFacts(answer([group({ positions: { age_s: [60, 0] } })], { partitions: undefined, bands: 64 }), retention('time')).readers[0];
  assert.deepEqual(bands.rows!.map((r) => [r.id, r.lag, r.start]), [[null, null, 7 * 86_400], [null, null, 7 * 86_400]]);
});

test('each retention', () => {
  const of = (r: EffectiveRetention | undefined, live = true) => {
    const f = readerFacts(answer([group({ positions: { age_s: [0, 0] } })], { live }), r);
    return [f.limit, f.endless, f.unsaid, f.readers[0].rows!.map((x) => x.start)];
  };
  const part = (partition: number, over: object) => ({ partition, verdict: 'time' as const, size: 1, ...over });
  const week = 7 * 86_400;
  assert.deepEqual(of(retention('time')), [{ age: week, by: 'set' }, false, null, [week, week]]);
  assert.deepEqual(of(retention('size', { median_ms: 2 * D, partitions: [part(0, { kept_ms: D })] })), [{ age: 172_800, by: 'size' }, false, null, [86_400, null]]);
  for (const v of ['not_yet', 'size_soon'] as const) {
    assert.deepEqual(of(retention(v, { partitions: [part(0, { age_min_ms: H, age_max_ms: 3 * H }), part(1, {})] })), [{ age: week, by: 'set' }, false, null, [7200, null]], v);
  }
  assert.deepEqual(of(retention('not_yet', { set_ms: -1 })), [null, false, null, [null, null]]);
  for (const v of ['unlimited', 'compacted'] as const) assert.deepEqual(of(retention(v)), [null, true, null, [null, null]], v);
  assert.deepEqual(of(retention('time', { set_ms: 400 * D })), [null, true, null, [null, null]]);
  assert.deepEqual(of(retention('unknown')), [null, false, 'unread', [null, null]]);
  assert.deepEqual(of(undefined), [null, false, 'unread', [null, null]]);
  assert.deepEqual(of(retention('time'), false), [null, false, 'past', [null, null]]);
});

test('each reason for no position', () => {
  for (const why of ['cut', 'lag_unread', 'not_kept', 'past_cut', 'none'] as const) {
    const g = one({ ...late(H), no_positions: why });
    assert.deepEqual([g.rows, g.from.no_positions, g.kind], [null, why, 'late'], why);
  }
});

test('the counts, the worst, the crowd and the chosen one', () => {
  const items = [group({ group: 'a', ...late(2 * H) }), group({ group: 'b', ...late(H, { members: 0 }) }), group({ group: 'c' }), group({ group: 'd', lag: 1 })];
  const f = readerFacts(answer(items), undefined);
  assert.deepEqual(f.counts, { stopped: 1, late: 1, unmeasured: 1, ok: 1 });
  assert.deepEqual([f.worst, f.crowd, f.readers.map((g) => g.group).join('')], [7200, false, 'abcd']);
  assert.equal(readerFacts(answer([...items, group({ group: 'e' }), group({ group: 'f' })]), undefined).crowd, true);
  assert.equal(chosenReader(f.readers, 'c')!.group, 'c');
  assert.equal(chosenReader(f.readers, 'gone')!.group, 'a');
  assert.equal(chosenReader([], null), null);
});
