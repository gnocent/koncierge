// Unit tests of what the six tabs of a consumer group say in common: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { readFileSync } from 'node:fs';
import { groupConseils } from '../src/lib/groupAdvice.ts';
import type { GroupDetail, GroupMember, Position } from '../src/lib/api/groups.ts';
import { fr } from '../src/lib/i18n/groupFacts.ts';
import { advice, BAD_MS, colouredBy, isLate, isRestless, lagSpell, LATE_MS, lateLevel, nothingToDo, type RebalanceEvent } from '../src/lib/groupFacts.ts';

const member = (id: string, host: string, partitions: number[] = [0]): GroupMember => ({ id, client_id: `c-${id}`, client_host: host, assigned: partitions.length ? { t: partitions } : {} });
const pos = (partition: number, m: string | undefined, over: Partial<Position> = {}): Position => ({ topic: 't', partition, member: m, rate: 10, produced: 10, behind: 0, ...over });
const LATE = { behind: LATE_MS };

function group(positions: Position[], members: GroupMember[], summary: Record<string, unknown> = {}, extra: Record<string, unknown> = {}): GroupDetail {
  return {
    summary: { name: 'g', state: 'Stable', members: members.length, ...summary },
    group: { name: 'g', state: 'Stable', members },
    positions,
    positions_total: positions.length,
    topics: [{ topic: 't', partitions: positions.length, lag: 0 }],
    balance: { state: 'balanced' },
    ...extra,
  } as unknown as GroupDetail;
}
const two = [member('a', 'h1', [0]), member('b', 'h2', [1])];
const calm = () => [pos(0, 'a'), pos(1, 'b')];
const codes = (d: GroupDetail, events: RebalanceEvent[] = []) => advice(d, events).map((a) => a.code);
const turn = (ts_hi: number, ...left: string[]): RebalanceEvent => ({ type: 'group_rebalanced', ts_hi, details: { left, counted: true } });
const over = { rebalances: { over: true } };

test('the level of an age: unknown is never ok', () => {
  assert.equal(lateLevel(null), null);
  assert.equal(lateLevel(undefined), null);
  assert.equal(lateLevel(0), 'ok');
  assert.equal(lateLevel(LATE_MS - 1), 'ok');
  assert.equal(lateLevel(LATE_MS), 'warn');
  assert.equal(lateLevel(BAD_MS - 1), 'warn');
  assert.equal(lateLevel(BAD_MS), 'bad');
});

test('late from one minute on; past the end of the log never is; an unknown age is not late', () => {
  assert.equal(isLate(pos(0, 'a', LATE)), true);
  assert.equal(isLate(pos(0, 'a', { behind: LATE_MS - 1 })), false);
  assert.equal(isLate(pos(0, 'a', { behind: BAD_MS, beyond_end: 4 })), false);
  assert.equal(isLate(pos(0, 'a', { behind: null })), false);
  assert.equal(isLate(pos(0, 'a', { behind: undefined })), false);
});

test('the last stretch of lag: ended, ongoing, none', () => {
  assert.deepEqual(lagSpell([0, 90, 0, 70, 80, 0], 1000, 10, 1060), { since: 1030, until: 1050, open: false });
  assert.deepEqual(lagSpell([0, 0, 70, 80], 1000, 10, 1040), { since: 1020, open: false });
  assert.equal(lagSpell([0, 59, null], 1000, 10, 1030), null);
});

test('a stretch that covers the whole window began before it', () => {
  assert.deepEqual(lagSpell([90, 90, 90], 1000, 10, 1030), { open: true });
  assert.deepEqual(lagSpell([null, 90, 90], 1000, 10, 1030), { open: true });
});

test('a column not measured neither cuts a stretch nor begins one', () => {
  assert.deepEqual(lagSpell([0, 90, null, 90, 0], 1000, 10, 1050), { since: 1010, until: 1040, open: false });
  assert.deepEqual(lagSpell([0, null, 90, null], 1000, 10, 1040), { since: 1020, open: false });
});

test('unsettled is for a group that is not late and has members', () => {
  assert.equal(isRestless(group(calm(), two, over)), true);
  assert.equal(isRestless(group(calm(), two)), false);
  assert.equal(isRestless(group([pos(0, 'a', LATE), pos(1, 'b')], two, over)), false);
  assert.equal(isRestless(group([], [], over)), false);
  assert.equal(isRestless(group(calm(), [{ ...two[0], to_give_up: { t: [1] } }, two[1]])), true);
});

test('nothing to do', () => {
  assert.deepEqual(advice(group(calm(), two)), [{ code: 'none', values: {} }]);
});

test('a stuck partition comes first and keeps its jump', () => {
  const d = group(calm(), two, { blocked: [{ topic: 't', partition: 1, lag: 5, since: 9, others: [2] }] }, { coord_lost: { since: 3, cause: 'aside' } });
  assert.deepEqual(advice(d)[0], { code: 'stuck', values: { topic: 't', partition: 1, lag: 5, since: 9, others: [2] }, action: 'skip' });
  assert.deepEqual(codes(d), ['stuck', 'coordAside']);
});

test('the coordinator lost: no advice to start a member of a group known by its name only', () => {
  const d = group([], [], {}, { coord_lost: { since: 3, cause: 'no_leader', broker: 2 } });
  assert.deepEqual(advice(d), [{ code: 'coordNoLeader', values: { since: 3, broker: 2 } }]);
});

test('a manual group: stopped, or nothing tells; never "start a member"', () => {
  const manual = { coordination: 'manual', active: 'inactive', lag: 12 };
  assert.deepEqual(advice(group(calm(), [], manual)), [{ code: 'manualStopped', values: { n: 12 } }]);
  assert.deepEqual(codes(group(calm(), [], { ...manual, indiscernible: true })), ['manualIndiscernible']);
  assert.deepEqual(codes(group(calm(), [], { ...manual, active: 'active' })), ['none']);
});

test('a static member gone', () => {
  const d = group(calm(), two, {}, { static_gone: [{ member: 'x', instance: 'i-1', partitions: ['t/0', 't/1'], last_commit: 5, session_ms: 1, not_before: 8, not_after: 9 }] });
  assert.deepEqual(advice(d), [{ code: 'staticGone', values: { instance: 'i-1', n: 2, since: 5, at: 8 } }]);
});

test('no member, with and without messages lost', () => {
  assert.deepEqual(codes(group([pos(0, undefined)], [])), ['noMember']);
  assert.deepEqual(codes(group([pos(0, undefined)], [], { lost: 3 })), ['noMemberLost']);
});

test('a position past the end of the log', () => {
  const d = group([pos(0, 'a', { beyond_end: 4 }), pos(1, 'b', { beyond_end: 9 })], two);
  assert.deepEqual(advice(d), [{ code: 'past', values: { n: 2, topic: 't', messages: 9 } }]);
});

test('every member behind by the same share: more of them, capped by the partitions', () => {
  const slow = (p: number, m: string) => pos(p, m, { ...LATE, rate: 5 });
  // The count is the server's (members_need): the screen says it, in the sentence of what bounds it.
  const need = { members: 2, need: 5, cap: 12, by: 'partitions', percent: 50 };
  const d = group([slow(0, 'a'), slow(1, 'b')], two, {}, { positions_total: 12, members_need: need });
  assert.deepEqual(advice(d), [{ code: 'addMembers', values: { n: 2, percent: 50, need: 5 } }]);
  const capped = (by: string) => advice(group([slow(0, 'a'), slow(1, 'b')], two, {}, { members_need: { ...need, need: 4, cap: 4, by, capped: true } }));
  assert.deepEqual(capped('partitions'), [{ code: 'addMembersCapped', values: { n: 2, percent: 50, need: 4, partitions: 4 } }]);
  assert.deepEqual(capped('widest_topic'), [{ code: 'addMembersCappedWidest', values: { n: 2, percent: 50, need: 4, partitions: 4 } }]);
  assert.deepEqual(capped('tasks'), [{ code: 'addMembersCappedTasks', values: { n: 2, percent: 50, need: 4, partitions: 4 } }]);
  // Without it (a rate not measured) the screen counts nothing.
  assert.deepEqual(advice(group([slow(0, 'a'), slow(1, 'b')], two, {}, { positions_total: 12 })), [{ code: 'none', values: {} }]);
});

test('late, but reading what is produced or more: wait, no member is missing and no machine is at fault', () => {
  const fast = (p: number, m: string) => pos(p, m, { ...LATE, rate: 12 });
  assert.deepEqual(codes(group([fast(0, 'a'), fast(1, 'b')], two, {}, { positions_total: 12 })), ['catchingUp']);
  assert.deepEqual(codes(group([pos(0, 'a'), fast(1, 'b')], two)), ['catchingUp']);
  // As much as is produced, to 5 %: the lag stays, waiting would not end it.
  const even = (p: number, m: string, rate: number) => pos(p, m, { ...LATE, rate });
  assert.deepEqual(codes(group([even(0, 'a', 10), even(1, 'b', 10.4)], two, {}, { positions_total: 12 })), ['keepingPace']);
  assert.deepEqual(codes(group([even(0, 'a', 9.95), even(1, 'b', 9.95)], two, {}, { positions_total: 12 })), ['keepingPace']);
  assert.deepEqual(codes(group([pos(0, 'a'), even(1, 'b', 10.4)], two)), ['keepingPace']);
  // The whole keeps up, one topic does not: the topics up to date do not hide it.
  const idle = (p: number, m: string, rate: number) => pos(p, m, { ...LATE, topic: 'idle', rate, produced: rate * 4, lag: 40 });
  assert.deepEqual(advice(group([pos(0, 'a'), idle(1, 'a', 0), pos(2, 'b'), idle(3, 'b', 0)], two)), [{ code: 'unreadTopic', values: { topic: 'idle', n: 1, messages: 80 } }]);
  assert.deepEqual(advice(group([pos(0, 'a', { rate: 20 }), idle(1, 'a', 1), pos(2, 'b', { rate: 20 }), idle(3, 'b', 1)], two)), [{ code: 'slowTopic', values: { topic: 'idle', n: 1, percent: 25 } }]);
  // A hair under what is produced: still the topic, no member to add. One of its partitions up to date, or a reader with nothing else: not the topic.
  assert.deepEqual(codes(group([pos(0, 'a', { rate: 9.9 }), idle(1, 'a', 0), pos(2, 'b', { rate: 9.9 }), idle(3, 'b', 0)], two)), ['unreadTopic']);
  assert.ok(!codes(group([pos(0, 'a'), idle(1, 'a', 0), pos(2, 'b', { topic: 'idle' })], two)).includes('unreadTopic'));
  assert.ok(!codes(group([pos(0, 'a'), idle(1, 'b', 0)], two)).includes('unreadTopic'));
  // Just under what is produced: one member more, never fewer than there are.
  const d = group([pos(0, 'a', { ...LATE, rate: 9.8 }), pos(1, 'b', { ...LATE, rate: 9.8 })], two, {}, { positions_total: 12, members_need: { members: 2, need: 3, cap: 12, by: 'partitions', percent: 98 } });
  assert.deepEqual(advice(d), [{ code: 'addMembers', values: { n: 2, percent: 98, need: 3 } }]);
});

test('one machine behind: it is named', () => {
  const d = group([pos(0, 'a'), pos(1, 'b', { ...LATE, rate: 5 })], two);
  assert.deepEqual(advice(d), [{ code: 'slowMachineHalf', values: { host: 'h2' } }]);
  assert.deepEqual(advice(group([pos(0, 'a'), pos(1, 'b', { ...LATE, rate: 2 })], two)), [{ code: 'slowMachine', values: { host: 'h2', percent: 20 } }]);
  assert.deepEqual(codes(group([pos(0, 'a'), pos(1, 'b', { ...LATE, produced: 0 })], two)), ['slowMachineQuiet']);
});

test('a member that holds back partitions', () => {
  const d = group(calm(), [{ ...two[0], to_give_up: { t: [1, 2] } }, two[1]]);
  assert.deepEqual(advice(d), [{ code: 'holder', values: { member: 'c-a', partitions: [1, 2], n: 2 } }]);
});

test('a member that leaves again and again, by its name, since the first rebalance', () => {
  const gone = 'worker-0123456789abcdef0123456789abcdef';
  assert.deepEqual(advice(group(calm(), two), [turn(200, gone), turn(100, gone)]), [{ code: 'flapping', values: { member: 'worker', n: 2, since: 100 } }]);
  assert.deepEqual(codes(group(calm(), two), [turn(100, gone)]), ['none']);
  // It stops them all: no machine is at fault while it lasts.
  const stopped = [pos(0, 'a'), pos(1, 'b', { ...LATE, rate: 0 })];
  assert.deepEqual(codes(group(stopped, two, { rebalances: { over: true } }), [turn(200, gone), turn(100, gone)]), ['flapping']);
  assert.deepEqual(codes(group(stopped, two), [turn(200, gone), turn(100, gone)]), ['slowMachine', 'flapping']);
});

test('without end and no single member in the events: the one that moved most, else what is known', () => {
  const over = (r: object) => group(calm(), two, { rebalances: { over: true, count: 120, longest_ms: 0, ...r } });
  assert.deepEqual(advice(over({ source: 'epoch' })), [{ code: 'churnUnnamed', values: { n: 120 } }]);
  assert.deepEqual(advice(over({ source: 'captures' })), [{ code: 'churn', values: { n: 120 } }]);
  assert.deepEqual(advice(over({ source: 'stream', top_member: 'a', top_member_moves: 40 }), [turn(100, 'v'), turn(200, 'w')]), [{ code: 'churnMost', values: { member: 'c-a', moves: 40, n: 120 } }]);
  assert.deepEqual(codes(group(calm(), two, { rebalances: { count: 2, longest_ms: 0, source: 'epoch' } })), ['none']);
});

test('range leaves members without a partition', () => {
  const members = [member('a', 'h1', [0]), member('b', 'h2', [1]), member('c', 'h3', [])];
  const positions = [pos(0, 'a'), pos(1, 'b'), pos(2, 'a')];
  const d = (partitions: number) => group(positions, members, { protocol: 'range' }, { topics: [{ topic: 't', partitions, lag: 0 }] });
  assert.deepEqual(advice(d(1)), [{ code: 'range', values: { n: 1 } }]);
  assert.deepEqual(advice(d(3)), [{ code: 'range', values: { n: 3 } }]);
});

test('an unbalanced share: the loaded partitions are named', () => {
  const positions = [pos(0, 'a', { produced: 90 }), pos(1, 'b'), pos(2, 'b')];
  const d = group(positions, two, {}, { balance: { state: 'unbalanced' } });
  assert.deepEqual(advice(d), [{ code: 'hotPartitions', values: { partitions: [0], times: 9, n: 1 } }]);
  assert.deepEqual(codes(group(calm(), two, {}, { balance: { state: 'unbalanced' } })), ['unbalanced']);
  assert.deepEqual(codes(group([pos(0, undefined, LATE), pos(1, 'b')], two, {}, { balance: { state: 'unbalanced' } })), ['none']);
});

test('the better share counts the partitions assigned, not the positions of topics given up', () => {
  const balance = { state: 'unbalanced', cause: 'assignment', fair_rate: 10, worst_x: 2, best_x: 1, members: [{ partitions: 8 }, { partitions: 4 }] } as never;
  const found = advice(group(calm(), two, {}, { balance, positions_total: 24 })).find((a) => a.code === 'unbalanced');
  assert.equal((found?.values as { total: number }).total, 12);
});

test('a partition is hot against the others of its topic, not against those of another topic', () => {
  const on = (topic: string, partition: number, produced: number) => ({ ...pos(partition, partition % 2 ? 'b' : 'a', { produced }), topic });
  const topics = [{ topic: 't', partitions: 3, lag: 0 }, { topic: 'u', partitions: 3, lag: 0 }];
  const of = (busy: number[]) => group([...[1, 1, 1].map((v, i) => on('t', i, v)), ...busy.map((v, i) => on('u', i, v))], two, {}, { balance: { state: 'unbalanced' }, topics });
  // The topic u receives a hundred times more than t, each of its partitions as much as the others.
  assert.deepEqual(codes(of([100, 100, 100])), ['unbalanced']);
  assert.deepEqual(advice(of([100, 900, 100])), [{ code: 'hotPartitions', values: { partitions: [1], times: 9, n: 1, topic: 'u' } }]);
});

test('the retention that deletes what is not read, after the message that blocks', () => {
  const caught = { verdict: { name: 'retention' }, blocked: [{ topic: 't', partition: 1 }] };
  assert.deepEqual(codes(group(calm(), two, caught)), ['stuck', 'retention']);
});

test('an unbalanced share that whole partitions cannot better says what would make it even', () => {
  const held = [{ id: 'a', partitions: 2 }, { id: 'b', partitions: 1 }];
  const d = (over: Record<string, unknown>, extra: Record<string, unknown> = {}) => group(calm(), two, {}, { balance: { state: 'unbalanced', members: held, ...over }, ...extra });
  const cut = { cause: 'partitions', even: { partitions: 4, members: [1, 3] } };
  assert.deepEqual(advice(d(cut)), [{ code: 'evenShare', values: { total: 3, members: 2, partitions: 4, counts: [1, 3], topic: 't' } }]);
  const topics = ['t', 'u'].map((topic) => ({ topic, partitions: 1, lag: 0 }));
  assert.deepEqual(advice(d({ cause: 'partitions', even: { partitions: 4 } }, { topics })), [{ code: 'evenShare', values: { total: 3, members: 2, partitions: 4, counts: [] } }]);
  for (const even of [undefined, { partitions: 0 }, { partitions: 0, members: [] }])
    assert.deepEqual(advice(d({ cause: 'partitions', even })), [{ code: 'bestShare', values: { total: 3, members: 2 } }]);
  assert.deepEqual(codes(d({ cause: 'assignment' })), ['unbalanced']);
  assert.deepEqual(codes(d({})), ['unbalanced']);
});

test('an unbalanced share by the assignment says the rates of the busiest member and of a better share, when they differ', () => {
  const d = (over: Record<string, unknown>) => group(calm(), two, {}, { balance: { state: 'unbalanced', cause: 'assignment', ...over } });
  const a = advice(d({ fair_rate: 100, worst_x: 1.6, best_x: 1.2, members: [{ partitions: 3 }, { partitions: 1 }] }));
  assert.deepEqual([a[0].code, a[0].values.worst, a[0].values.best, a[0].values.members], ['unbalanced', 160, 120, 2]);
  assert.equal(a[0].values.total, 4);
  // Without the rates, or with the same one rounded, the old sentence.
  assert.deepEqual(advice(d({ fair_rate: 100, worst_x: 1.6 })), [{ code: 'unbalanced', values: {} }]);
  assert.deepEqual(advice(d({ fair_rate: 100, worst_x: 1.601, best_x: 1.6 })), [{ code: 'unbalanced', values: {} }]);
});

test('partitions that no member holds in a settled group are something to do, never « nothing »', () => {
  const orphan = (partition: number, topic: string, over: Partial<Position> = {}) => pos(partition, undefined, { ...LATE, lag: 40, topic, ...over });
  const d = group([...calm(), orphan(2, 't'), orphan(3, 't')], two);
  assert.deepEqual(advice(d), [{ code: 'unheld', values: { topic: 't', messages: 80, partitions: [2, 3] } }]);
  assert.deepEqual(advice(group([...calm(), orphan(0, 'u'), orphan(1, 'u')], two)), [{ code: 'unheldTopic', values: { topic: 'u', messages: 80, n: 1 } }]);
  assert.deepEqual(advice(group([...calm(), orphan(0, 'u'), orphan(0, 'v', { lag: 90 })], two)), [{ code: 'unheldTopic', values: { topic: 'v', messages: 130, n: 2 } }]);
  // Nothing to say of a share in progress, of one that was not read, of an empty partition, nor of what a static member that left still holds.
  assert.deepEqual(codes(group([...calm(), orphan(2, 't')], two, { state: 'PreparingRebalance' })), ['none']);
  assert.deepEqual(codes(group([...calm(), orphan(2, 't')], [two[0], { ...two[1], assigned: undefined }])), ['none']);
  assert.deepEqual(codes(group([...calm(), orphan(2, 't', { lag: 0, behind: 0 })], two)), ['none']);
  const left = { member: 'c', instance: 'i', partitions: ['t/2'], last_commit: 1, session_ms: 1, not_before: 2, not_after: 3 };
  assert.deepEqual(codes(group([...calm(), orphan(2, 't')], two, {}, { static_gone: [left] })), ['staticGone']);
});

test('no « nothing to do » under a verdict that says something is wrong', () => {
  assert.deepEqual(codes(group(calm(), two, { verdict: { name: 'slow' } })), []);
  assert.deepEqual(codes(group(calm(), two, { verdict: { name: 'healthy' } })), ['none']);
});

test('the order when several apply', () => {
  const gone = [turn(1, 'w'), turn(2, 'w')];
  const d = group([pos(0, 'a', { beyond_end: 2 }), pos(1, 'b', { ...LATE, rate: 2 })], [{ ...two[0], to_give_up: { t: [3] } }, two[1]]);
  assert.deepEqual(codes(d, gone), ['past', 'slowMachine', 'holder', 'flapping']);
});

test('every code has its sentence', () => {
  const all = ['stuck', 'unheld', 'unheldTopic', 'retention', 'coordNoLeader', 'coordAside', 'manualStopped', 'manualIndiscernible', 'staticGone', 'noMember', 'noMemberLost', 'shareAdd', 'shareRestart', 'shareRestartUnknown', 'past', 'catchingUp', 'keepingPace', 'unreadTopic', 'slowTopic', 'addMembers', 'addMembersCapped', 'addMembersCappedWidest', 'addMembersCappedTasks',
    'slowMachine', 'slowMachineHalf', 'slowMachineQuiet', 'holder', 'flapping', 'churnMost', 'churnUnnamed', 'churn', 'range', 'hotPartitions', 'hotPartitionsOf', 'evenShare', 'bestShare', 'unbalanced', 'unbalancedRates', 'none'];
  const keys = new Set(Object.keys(fr).filter((k) => k.startsWith('gfacts.do.')).map((k) => k.replace(/\.(one|other)$/, '')));
  assert.deepEqual([...keys].sort(), all.map((c) => `gfacts.do.${c}`).sort());
});

test('a share group behind asks for one more member, one without any for a restart', () => {
  const shared = (members: number, behind: number) => {
    const d = group([pos(0, undefined, { behind, lag: 5 })], Array.from({ length: members }, (_, i) => ({ id: `m${i}`, client_id: `app-${i}` })) as never);
    return { ...d, summary: { ...d.summary, type: 'share', lag: 5, partitions: 1 } } as typeof d;
  };
  assert.deepEqual(codes(shared(2, 600_000)), ['shareAdd']);
  assert.deepEqual(codes(shared(2, 0)), ['none']);
  assert.deepEqual(codes(shared(0, 600_000)), ['shareRestartUnknown']);
});

test('« nothing to do » is said of a healthy or idle verdict only, by the advice and by the column', () => {
  assert.deepEqual(['healthy', 'idle', 'unknown', 'slow', undefined].map((n) => nothingToDo(n)), [true, true, false, false, true]);
  // A preparing rebalance whose members hold nothing, or positions that were not read: the server could not judge.
  assert.deepEqual(codes(group(calm(), two, { verdict: { name: 'unknown' } })), []);
  assert.match(readFileSync(new URL('../src/pages/Group.svelte', import.meta.url), 'utf8'), /rien: nothingToDo\(verdict\.name\) \?/);
});

test('a topic is unread as a whole only when no member is assigned to it, and a page of positions gives a least total', () => {
  // The partitions of t that are read were cut from the page: only the late ones are served.
  const rows = [pos(2, undefined, { ...LATE, lag: 40 }), pos(3, undefined, { ...LATE, lag: 40 })];
  assert.deepEqual(advice(group(rows, two, {}, { positions_total: 6000 })), [{ code: 'unheld', values: { topic: 't', messages: 80, partitions: [2, 3], atLeast: 1 } }]);
  const tr = { t: (k: string, v: object = {}) => `${k}${JSON.stringify(v)}`, tn: (k: string) => k, num: String, since: String, lang: 'fr' } as never;
  const said = groupConseils(group(rows, two, {}, { positions_total: 6000 }), [], { href: () => '', at: undefined, tr });
  assert.match(said[0].texte, /gfacts\.atLeast/);
});

test('the trend of the moment of a partition and of the whole: one rule, the rates of the moment', async () => {
  const { hourlyGain } = await import('../src/lib/groupFacts.ts');
  assert.equal(hourlyGain(4.1, 3.1, false), -3600);
  assert.equal(hourlyGain(3, 4, false), 3600);
  assert.equal(hourlyGain(4, 4, true), 0);
  // Kept pace as a whole, and this partition reads twice what is produced: it drains, the detail says it.
  assert.equal(hourlyGain(200, 100, true), -360_000);
  assert.equal(hourlyGain(104, 100, true), 0);
  assert.equal(hourlyGain(95, 100, true), 0);
  assert.equal(hourlyGain(94, 100, true), 21_600);
  assert.equal(hourlyGain(null, 4, false), null);
});

test('a healthy consumer group in amber says what colours it; every kind of alert has its word', async () => {
  const { fr } = await import('../src/lib/i18n/alerts.ts');
  const word = (kind: string | null) => kind && (fr as Record<string, string>)[`alerts.kind.${kind}`];
  assert.equal(word(colouredBy('healthy', { state: 'warn', cause: 'rule_crossed' })), 'Seuil franchi');
  assert.equal(word(colouredBy('healthy', { state: 'bad', cause: 'flow' })), 'En retard');
  for (const [name, level] of [['healthy', { state: 'ok' }], ['healthy', undefined], ['healthy', { state: 'warn' }], ['slow', { state: 'bad', cause: 'flow' }]] as const) assert.equal(colouredBy(name, level), null);
});
