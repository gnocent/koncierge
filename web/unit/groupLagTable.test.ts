// The lines of the table of the Lag tab of a consumer group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Position } from '../src/lib/api/groups.ts';
import type { GroupModel, Row } from '../src/lib/groupModel.ts';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { table } = await import('../src/pages/group/lag/table.ts');

const row = (partition: number, host: string, o: Partial<Row> = {}): Row => ({
  key: `t|${partition}`, topic: 't', partition, member: `m-${host}`, client: `c-${host}`, host, hostRack: 'a', leader: 1, rack: 'a',
  commit: 100, end: 100, lag: 0, read: 1, produced: 2, behind: 0, open: false, late: false, past: 0, lost: null, lastAdvance: null,
  lagCells: [], producedCells: [], readCells: [], behindCells: [], lostCells: [], ...o,
});
type Options = Parameters<typeof table>[2];
const build = (rows: Row[], o: Partial<Options> = {}) => table({ rows } as unknown as GroupModel, 'host', { positions: [], live: true, sort: 'lag', down: true, ...o });
const keys = (t: ReturnType<typeof build>) => t.lines.map((l) => l.key);

test('outside a large group a closed head keeps its line and hides its partitions', () => {
  const rows = [row(0, 'a'), row(1, 'a'), row(2, 'b'), row(3, 'b')];
  const all = keys(build(rows));
  const shut = keys(build(rows, { closed: new Set(['head:a']) }));
  assert.equal(shut.length, all.length - 2);
  assert.ok(shut.includes('head:a') && shut.includes('head:b'));
});

test('the partitions under the values of the axis, with their sums; the value that carries the lag first', () => {
  const t = build([row(0, 'h1', { lag: 5 }), row(1, 'h2', { lag: 40, late: true }), row(2, 'h2', { lag: 60, late: true }), row(3, 'h1')]);
  assert.deepEqual(keys(t), ['head:h2', 't/2', 't/1', 'head:h1', 't/0', 't/3']);
  const head = t.lines[0] as Extract<(typeof t.lines)[number], { kind: 'head' }>;
  assert.equal(head.lag, 100);
  assert.equal(head.late, 2);
  assert.equal(t.most, 1000);
});

test('one partition for each value: no head', () => {
  assert.deepEqual(keys(build([row(0, 'h1'), row(1, 'h2', { lag: 9 })])), ['t/1', 't/0']);
});

test('the sort goes both ways, and what is not known stays last', () => {
  const rows = [row(0, 'h', { lag: 3 }), row(1, 'h', { lag: null }), row(2, 'h', { lag: 8 })];
  assert.deepEqual(keys(build(rows)).slice(1), ['t/2', 't/0', 't/1']);
  assert.deepEqual(keys(build(rows, { down: false })).slice(1), ['t/0', 't/2', 't/1']);
});

test('a position past the end comes first in the sort by what is not read', () => {
  assert.deepEqual(keys(build([row(0, 'h', { lag: 8 }), row(1, 'h', { past: 5 })])).slice(1), ['t/1', 't/0']);
});

test('the columns of the case: the deleted ones, the machine, the time left', () => {
  const plain = build([row(0, 'h'), row(1, 'h')]);
  assert.ok(!plain.columns.includes('erased') && !plain.columns.includes('start') && !plain.columns.includes('last'));
  assert.ok(!plain.columns.includes('machine'), 'the axis is the machine');
  const positions = [{ topic: 't', partition: 0, retention_left_ms: 5000 }] as Position[];
  const lost = build([row(0, 'h', { lost: 4, lag: 10, commit: 100, lastAdvance: 1 })], { positions });
  assert.deepEqual(lost.columns.filter((c) => ['start', 'readable', 'erased', 'margin', 'last'].includes(c)), ['start', 'readable', 'erased', 'margin', 'last']);
  assert.ok(build([row(0, 'h')], { live: false }).columns.includes('margin'), 'at a past date the column says why it is empty');
});

test('the time left, or why there is none', () => {
  const positions = [{ topic: 't', partition: 0, retention_left_ms: 5000, retention_left_open: true }] as Position[];
  const part = (t: ReturnType<typeof build>, key: string) => t.lines.find((l) => l.key === key) as Extract<ReturnType<typeof build>['lines'][number], { kind: 'part' }>;
  const t = build([row(0, 'h'), row(1, 'h', { behind: null }), row(2, 'h', { past: 3 }), row(3, 'h')], { positions });
  assert.deepEqual([part(t, 't/0').margin, part(t, 't/0').open], [5, true]);
  assert.equal(part(t, 't/1').why, 'ageUnknown');
  assert.equal(part(t, 't/2').why, 'past');
  assert.equal(part(t, 't/3').why, 'none');
  assert.equal(part(build([row(0, 'h')], { live: false, positions }), 't/0').why, 'live');
  const none = build([row(0, 'h', { lost: 4 })], { positions: [{ topic: 't', partition: 0, retention_left_ms: 0 }] as Position[] });
  assert.equal(part(none, 't/0').why, 'erased');
  assert.ok(!none.columns.includes('margin'), 'nothing but dashes');
});

test('the head of a value with unread messages of an age not known is not up to date', () => {
  const head = (rows: Row[]) => build(rows).lines[0] as Extract<ReturnType<typeof build>['lines'][number], { kind: 'head' }>;
  const calm = head([row(0, 'h'), row(1, 'h', { behind: null, lag: 5, undated: true })]);
  assert.deepEqual([calm.undated, calm.behind], [1, null]);
  const late = head([row(0, 'h', { late: true, behind: 600, lag: 1 }), row(1, 'h', { behind: null, lag: 5, undated: true })]);
  assert.deepEqual([late.behind, late.open], [600, true]);
});

test('the least time left of a value keeps its « at most »', () => {
  const positions = [{ topic: 't', partition: 0, retention_left_ms: 5000, retention_left_open: true }, { topic: 't', partition: 1, retention_left_ms: 9000 }] as Position[];
  const head = build([row(0, 'h'), row(1, 'h')], { positions }).lines[0] as Extract<ReturnType<typeof build>['lines'][number], { kind: 'head' }>;
  assert.deepEqual([head.margin, head.marginOpen], [5, true]);
});

test('a large value unfolds the partitions it did not write', () => {
  const rows = Array.from({ length: 25 }, (_, i) => row(i, 'h'));
  const of = (all?: string) => build(rows, { crowd: { cells: new Map(), all } }).lines;
  assert.deepEqual([of().length, of().at(-1)!.kind], [22, 'more']);
  assert.deepEqual([of('head:h').length, of('head:h').at(-1)!.kind], [26, 'part']);
});

test('the column of the loss at this pace: the nearest first, lost before a date, none after, not measured last', async () => {
  const { lossOf } = await import('../src/pages/group/lag/table.ts');
  const p = (o: object) => ({ topic: 't', partition: 0, start: [], end: [], commit: [], ...o }) as never;
  assert.deepEqual(lossOf(p({ zone: 'overrun' })), { kind: 'lost' });
  assert.deepEqual(lossOf(p({ eta: 5_000_000 })), { kind: 'at', at: 5000 });
  assert.deepEqual(lossOf(p({ no_overrun: true })), { kind: 'none' });
  assert.equal(lossOf(p({ no_projection: 'compacted' })), null);
  const rows = [row(0, 'a'), row(1, 'a'), row(2, 'a'), row(3, 'a')];
  const losses = new Map([['t/0', { kind: 'none' as const }], ['t/1', { kind: 'at' as const, at: 900 }], ['t/2', { kind: 'lost' as const }], ['t/3', null]]);
  const t = build(rows, { losses, sort: 'loss', down: false, closed: new Set() });
  assert.ok(t.columns.includes('loss'));
  assert.deepEqual(t.lines.filter((l) => l.kind === 'part').map((l) => l.key), ['t/2', 't/1', 't/0', 't/3']);
  // Offered live before it is read, and never at a past date.
  assert.ok(build(rows).columns.includes('loss'));
  assert.ok(!build(rows, { live: false }).columns.includes('loss'));
});
