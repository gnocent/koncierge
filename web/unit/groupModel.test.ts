// Unit tests of the facts the six tabs of a consumer group are drawn from: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { GroupDetail, GroupMember, LagGrid, LagGridAll, LagSums, Position } from '../src/lib/api/groups.ts';
import { atFault } from '../src/lib/groupChoice.ts';
import { completed, groupModel, shareOfLag, type Row, type Sums } from '../src/lib/groupModel.ts';

const range = (n: number) => Array.from({ length: n }, (_, i) => i);
const FROM = 1_000_000;
const AT = (FROM + 96 * 900) * 1000;
const member = (i: number, over: Partial<GroupMember> = {}): GroupMember => ({ id: `m${i}`, client_id: `app-consumer-${i}`, client_host: `10.0.0.${i}`, rack: `r${(i % 2) + 1}`, ...over });
const pos = (partition: number, m: string | undefined, over: Partial<Position> = {}): Position => ({ topic: 't', partition, member: m, leader: 1, lag: 10, rate: 5, produced: 6, behind: 0, ...over });
const detail = (members: GroupMember[], positions: Position[], extra: Record<string, unknown> = {}): GroupDetail =>
  ({
    at: AT,
    summary: { name: 'g' },
    group: { name: 'g', state: 'Stable', members },
    positions,
    positions_total: positions.length,
    topics: [{ topic: 't', partitions: positions.length, lag: positions.reduce((a, p) => a + (p.lag ?? 0), 0) }],
    brokers: [{ id: 1, rack: 'r1', partitions: positions.length }],
    roles: { leader: { member: 'm1', from: 'stream' } },
    ...extra,
  }) as unknown as GroupDetail;
type Row = NonNullable<LagGrid['rows']>[number];
const col = (v: number | null, n = 96) => range(n).map(() => v);
const gridRow = (partition: number, over: Partial<Row> = {}): Row => ({ partition, max: 0, cells: col(10), now: 10, behind: col(0), produced: col(6), read: col(5), ...over });
const grid = (rows: Row[]): LagGrid => ({ at: AT, topic: 't', from: FROM, step: 900, hours: 96, rows }) as unknown as LagGrid;
const model = (d: GroupDetail, grids: Record<string, LagGrid> = {}, total?: { t: number; v: number }[]) => groupModel({ detail: d, grids, total, at: AT });

const four = () => {
  const members = [4, 2, 1, 3].map((i) => member(i));
  const positions = [pos(0, 'm1'), pos(1, 'm2', { lag: 5000, behind: 400_000, rate: 2 }), pos(2, 'm3'), pos(3, 'm4', { lag: 20 })];
  const rows = [0, 1, 2, 3].map((p) => gridRow(p, p === 1 ? { cells: col(5000), behind: col(400), open: true } : {}));
  return { d: detail(members, positions), g: { t: grid(rows) } };
};

test('four members on four machines, one late: sums, orders, columns, the worst age', () => {
  const { d, g } = four();
  const m = model(d, g);
  assert.deepEqual([m.name, m.now, m.win, m.cut, m.since], ['g', AT / 1000, { from: FROM, step: 900, cols: 96 }, false, FROM]);
  assert.deepEqual(m.members.map((x) => x.label), ['app-consumer-1', 'app-consumer-2', 'app-consumer-3', 'app-consumer-4']);
  assert.deepEqual(m.members.map((x) => x.leads), [true, false, false, false]);
  assert.deepEqual(m.machines.map((x) => x.host), ['10.0.0.2', '10.0.0.4', '10.0.0.1', '10.0.0.3']);
  assert.deepEqual(m.racks, ['r1', 'r2']);
  assert.deepEqual([m.total.partitions, m.total.late, m.total.lag, m.total.read, m.total.produced, m.total.behind], [4, 1, 5040, 17, 24, 400]);
  assert.equal(m.total.lagCells[95], 5030);
  assert.equal(m.total.readCells[0], 20);
  assert.equal(m.total.behindCells[0], 400);
  assert.deepEqual([m.brokers[0].id, m.brokers[0].rack, m.brokers[0].partitions], [1, 'r1', 4]);
  assert.equal(m.crowd, false);
  assert.deepEqual(m.spell, { open: true });
  assert.equal(m.rows[1].late, true);
  assert.deepEqual([m.rows[1].client, m.rows[1].host, m.rows[1].hostRack, m.rows[1].rack], ['app-consumer-2', '10.0.0.2', 'r1', 'r1']);
});

test('two members on one machine: one machine, its members by name, their sums added', () => {
  const same = [2, 1].map((i) => member(i, { client_host: '10.0.0.1' }));
  const m = model(detail(same, [pos(0, 'm1', { lag: 100, rate: 20 }), pos(1, 'm2', { lag: 400, rate: 10 })]));
  assert.deepEqual(m.machines.map((x) => [x.host, x.members.map((y) => y.id), x.partitions, x.lag, x.read]), [['10.0.0.1', ['m1', 'm2'], 2, 500, 30]]);
});

test('the names of the members lose what they all share, without a mark of the cut; the whole identifier stays', () => {
  const named = [1, 2].map((i) => member(i, { client_id: `clickstream-enricher-consumer-${i}` }));
  const m = model(detail(named, named.map((x, i) => pos(i, x.id))));
  assert.deepEqual(m.members.map((x) => [x.label, x.client]), [['consumer-1', 'clickstream-enricher-consumer-1'], ['consumer-2', 'clickstream-enricher-consumer-2']]);
});

test('`open` goes up into the sums: the worst age is then a least', () => {
  const { d, g } = four();
  const m = model(d, g);
  assert.deepEqual([m.rows[1].open, m.members[1].open, m.total.open, m.members[0].open], [true, true, true, false]);
});

test('a partition no member reads: in the total, its topic and its broker, on no machine', () => {
  const m = model(detail([member(1)], [pos(0, 'm1'), pos(1, undefined, { lag: 7 })]));
  assert.deepEqual([m.rows[1].member, m.rows[1].client, m.rows[1].host], [null, null, null]);
  assert.deepEqual([m.total.lag, m.topics[0].lag, m.brokers[0].lag, m.machines[0].lag, m.machines[0].partitions], [17, 17, 17, 10, 1]);
});

test('late in the last column, caught up now: the lag has ended, its start is not dated beside « à jour »', () => {
  const { d, g } = four();
  for (const p of d.positions!) Object.assign(p, { lag: 0, behind: 0 });
  const m = model(d, g);
  assert.equal(m.total.late, 0);
  assert.deepEqual(m.spell, { open: true, until: AT / 1000 });
});

test('an unknown age stays null and nothing is said up to date', () => {
  const m = model(detail([member(1)], [pos(0, 'm1', { behind: null, lag: undefined, rate: undefined, produced: undefined })]));
  assert.deepEqual([m.rows[0].behind, m.rows[0].late, m.rows[0].lag, m.total.behind, m.total.lag, m.total.read, m.total.produced, m.total.lost], [null, false, null, null, null, null, null, null]);
  assert.equal(m.total.behindCells.length, 96);
  assert.ok(m.total.behindCells.every((v) => v === null));
  assert.equal(m.spell, null);
});

const head = (unknown: number, began?: number) => {
  const of = (v: number) => range(96).map((i) => (i < unknown ? null : v));
  return groupModel({ detail: detail([member(1)], [pos(0, 'm1')]), grids: { t: grid([gridRow(0, { cells: of(10), produced: of(6), read: of(5), behind: of(0) })]) }, at: AT, began });
};

test('more than 2 h not collected at the head is left out; 2 h or less is kept', () => {
  const cut = head(9);
  assert.deepEqual([cut.cut, cut.since, cut.win, cut.total.lagCells.length], [true, FROM + 9 * 900, { from: FROM + 9 * 900, step: 900, cols: 87 }, 87]);
  assert.equal(cut.total.lagCells[0], 10);
  // The first column holds the start of the collection: nothing is said to be known before it.
  const start = FROM + 9 * 900 + 600;
  const young = head(9, start * 1000);
  assert.deepEqual([young.cut, young.since, young.win.from], [true, start, FROM + 9 * 900]);
  const kept = head(8);
  assert.deepEqual([kept.cut, kept.since, kept.win.cols, kept.total.lagCells[0]], [false, FROM, 96, null]);
});

test('a column where one partition of two is known sums what is known', () => {
  const m = model(detail([member(1)], [pos(0, 'm1'), pos(1, 'm1')]), { t: grid([gridRow(0), gridRow(1, { cells: col(null), produced: col(null) })]) });
  assert.deepEqual([m.total.lagCells[3], m.total.producedCells[3], m.total.readCells[3]], [10, 6, 10]);
});

test('the lag of the total is its own series when given: the highest point of each column', () => {
  const { d, g } = four();
  const m = model(d, g, [{ t: FROM + 1, v: 3 }, { t: FROM + 900, v: 9 }, { t: FROM + 901, v: 4 }]);
  assert.deepEqual(m.total.lagCells.slice(0, 3), [9, 4, null]);
  assert.equal(m.total.lag, 5040);
});

test('2 000 topics and 3 000 positions without any grid: right at that size, its time is said', () => {
  const positions = range(3000).map((i) => pos(Math.floor(i / 2000), `m${i % 50}`, { topic: `t${i % 2000}`, lag: 1 }));
  const members = range(50).map((i) => member(i));
  const topics = range(2000).map((i) => ({ topic: `t${i}`, partitions: i < 1000 ? 2 : 1, lag: i < 1000 ? 2 : 1 }));
  const d = detail(members, positions, { topics, brokers: [{ id: 1, rack: 'r1', partitions: 3000 }] });
  const start = performance.now();
  const m = model(d);
  const took = performance.now() - start;
  assert.deepEqual([m.total.partitions, m.total.lag, m.topics.length, m.members.length, m.machines.length, m.crowd], [3000, 3000, 2000, 50, 50, true]);
  assert.equal(m.topics.reduce((a, t) => a + (t.lag ?? 0), 0), 3000);
  assert.ok(m.total.lagCells.every((v) => v === null));
  assert.deepEqual(m.win, { from: AT / 1000 - 86400, step: 900, cols: 96 });
  console.log(`group model, 2 000 topics: ${took.toFixed(1)} ms`);
});

test('a page of the positions: the totals are those of the server, or unknown', () => {
  const d = detail([member(1, { assigned: { t: [0, 1, 2] } })], [pos(0, 'm1')], { positions_total: 3, summary: { name: 'g', lag: 99 }, topics: [{ topic: 't', partitions: 3, lag: 99, rate: 15 }], brokers: [{ id: 1, rack: 'r1', partitions: 3, lag: 99 }] });
  const m = model(d);
  assert.deepEqual([m.total.partitions, m.total.lag, m.total.read, m.total.produced], [3, 99, null, null]);
  assert.deepEqual([m.topics[0].partitions, m.topics[0].lag, m.topics[0].read, m.brokers[0].partitions, m.brokers[0].lag], [3, 99, 15, 3, 99]);
  assert.deepEqual([m.members[0].partitions, m.members[0].lag, m.machines[0].lag], [3, null, null]);
});

test('no member, stopped inside the window: the lag dates from the last advance', () => {
  const stop = FROM + 40 * 900 + 60;
  const behind = range(96).map((i) => (i < 41 ? 0 : (i - 40) * 900));
  const d = detail([], [pos(0, undefined, { lag: 500, behind: 50_000_000, last_advance: stop * 1000 })], { roles: {} });
  const m = model(d, { t: grid([gridRow(0, { behind })]) });
  assert.deepEqual([m.members, m.machines, m.spell], [[], [], { since: stop, open: false }]);
  assert.equal(m.rows[0].lastAdvance, stop);
});

test('a past date: the age and the rates the positions do not say come from the end of their rows', () => {
  const kept = { behind: null, rate: undefined, produced: undefined } as Partial<Position>;
  const d = detail([member(1), member(2)], [pos(0, 'm1', kept), pos(1, 'm2', { ...kept, lag: 5000 }), pos(2, 'm2', kept)]);
  // The last column of the second is not read yet; the third has not been read for a while.
  const late = col(400).map((v, i) => (i === 95 ? null : v));
  const old = col(400).map((v, i) => (i > 90 ? null : v));
  const g = { t: grid([gridRow(0), gridRow(1, { cells: col(5000), behind: late, open: true }), gridRow(2, { behind: old, read: old, produced: old })]) };
  const m = model(completed(d, g), g);
  assert.deepEqual(m.rows.map((r) => [r.behind, r.late, r.read, r.produced]), [[0, false, 5, 6], [400, true, 5, 6], [null, false, null, null]]);
  assert.deepEqual([m.total.late, m.total.behind, m.total.open], [1, 400, true]);
  // The balance of the server has no rate at a past date: that of a member is the sum of its positions, unknown when one is.
  const { balance } = completed({ ...d, balance: { state: 'balanced', members: [{ id: 'm1', partitions: 1 }, { id: 'm2', partitions: 2 }] } } as GroupDetail, g);
  assert.deepEqual(balance?.members?.map((b) => [b.rate, b.read, b.behind_ms]), [[6, 5, 0], [undefined, undefined, undefined]]);
  const two = completed({ ...d, positions: d.positions!.slice(0, 2).map((p) => ({ ...p, member: 'm1' })), balance: { state: 'balanced', members: [{ id: 'm1', partitions: 2 }] } } as GroupDetail, g);
  assert.deepEqual(two.balance?.members?.map((b) => [b.rate, b.read, b.behind_ms]), [[12, 10, 400_000]]);
  // Live, what is not measured stays unknown.
  assert.deepEqual(model(d, g).rows.map((r) => [r.behind, r.late, r.read]), [[null, false, null], [null, false, null], [null, false, null]]);
});

test('`only`: the sums are those of the rows kept, what has none goes, the names and the racks stay those of the whole', () => {
  const { d, g } = four();
  const whole = model(d, g);
  assert.deepEqual(groupModel({ detail: d, grids: g, at: AT, only: undefined }), whole);
  // What the server counts and the series of the total are of the whole group: not read.
  const served = { ...d, positions_total: 40, summary: { ...d.summary, lag: 999_999 } };
  const m = groupModel({ detail: served, grids: g, total: [{ t: AT / 1000, v: 777 }], at: AT, only: (r) => r.partition === 1 });
  assert.deepEqual([m.total.partitions, m.total.late, m.total.lag, m.total.read, m.total.lagCells[95]], [1, 1, 5000, 2, 5000]);
  assert.deepEqual(m.members.map((x) => [x.id, x.label, x.partitions]), [['m2', 'app-consumer-2', 1]]);
  assert.deepEqual(m.machines.map((x) => [x.host, x.partitions]), [['10.0.0.2', 1]]);
  assert.deepEqual(m.topics.map((x) => [x.name, x.partitions, x.lag]), [['t', 1, 5000]]);
  assert.deepEqual(m.brokers.map((x) => [x.id, x.rack, x.partitions]), [[1, 'r1', 1]]);
  assert.deepEqual(m.racks, whole.racks);
  const none = groupModel({ detail: served, grids: g, at: AT, only: () => false });
  assert.deepEqual([none.rows.length, none.members.length, none.machines.length, none.topics.length, none.brokers.length, none.total.lag], [0, 0, 0, 0, 0, null]);
});

const sumsOf = (over: Partial<LagSums> = {}, n = 96): LagSums => ({ partitions: 1, late: 0, lag: col(10, n), behind: col(0, n), produced: col(6, n), read: col(5, n), now: 10, ...over });
const all = (total: LagSums, over: Partial<LagGridAll> = {}): LagGridAll =>
  ({ at: AT, live: true, group: 'g', by: 'all', from: FROM, step: 900, hours: 96, total, hosts: { rows: [] }, members: { rows: [] }, lines: { by: 'partition', rows: [] }, ...over }) as unknown as LagGridAll;

test('with the reading by=all: the columns of the total, the machines and the members are its own, those of the partitions stay empty', () => {
  const { d } = four();
  const served = all(sumsOf({ lag: col(5030), behind: col(400) }), {
    hosts: { rows: [{ key: '10.0.0.2', ...sumsOf({ lag: col(5000) }) }, { key: '', ...sumsOf({ lag: col(1) }) }] },
    members: { rows: [{ key: 'm3', ...sumsOf({ read: col(7) }) }] },
  });
  const m = groupModel({ detail: d, grids: {}, served, total: [{ t: FROM + 1, v: 3 }], at: AT });
  assert.deepEqual(m.win, { from: FROM, step: 900, cols: 96 });
  assert.deepEqual([m.total.lagCells[0], m.total.producedCells[0], m.total.readCells[0], m.total.behindCells[0], m.total.lag], [5030, 6, 5, 400, 5040]);
  assert.deepEqual([m.machines[0].host, m.machines[0].lagCells[95], m.machines[1].lagCells[95]], ['10.0.0.2', 5000, null]);
  assert.deepEqual([m.members[2].readCells[0], m.members[0].readCells[0]], [7, null]);
  assert.ok(m.rows.every((r) => [r.lagCells, r.producedCells, r.readCells, r.behindCells].every((c) => c.length === 96 && c.every((v) => v === null))));
  assert.deepEqual(m.spell, { open: true });
});

test('with the reading by=all: more than 2 h without anything at its head is left out', () => {
  const of = (v: number) => range(96).map((i) => (i < 9 ? null : v));
  const s = sumsOf({ lag: of(10), produced: of(6), read: of(5), behind: of(0) });
  const m = groupModel({ detail: detail([member(1)], [pos(0, 'm1')]), grids: {}, served: all(s, { hosts: { rows: [{ key: '10.0.0.1', ...s }] } }), at: AT });
  assert.deepEqual([m.cut, m.since, m.win.cols, m.total.lagCells.length, m.machines[0].lagCells.length], [true, FROM + 9 * 900, 87, 87, 87]);
  assert.deepEqual([m.total.lagCells[0], m.machines[0].lagCells[0]], [10, 10]);
});

test('the family of a topic is the one of the sheet, under a filter too; null when the sheet does not say it', () => {
  const d = detail([member(1)], [pos(0, 'm1'), pos(0, 'm1', { topic: 'u' })], { topics: [{ topic: 't', family: 'fam', partitions: 1, lag: 10 }] });
  assert.deepEqual(model(d).topics.map((t) => [t.name, t.family]), [['t', 'fam'], ['u', null]]);
  assert.deepEqual(groupModel({ detail: d, grids: {}, at: AT, only: (r) => r.topic === 't' }).topics.map((t) => t.family), ['fam']);
});

test('the share of the lag is that of the late partitions: what is under way elsewhere is no lag', () => {
  const row = (lag: number | null, late: boolean) => ({ lag, late }) as Row;
  const of = (rows: Row[], partitions = rows.length) => ({ rows, partitions, lag: rows.reduce((a, r) => a + (r.lag ?? 0), 0) }) as Sums;
  const calm = of([row(720, false), row(720, false)]);
  const late = of([row(120, true), row(120, true)]);
  const all = of([...calm.rows, ...late.rows]);
  assert.deepEqual([shareOfLag(late, all), shareOfLag(calm, all)], [1, 0]);
  // Not every position is served: the totals, for want of better.
  assert.equal(shareOfLag(late, of(all.rows, 3000)), 240 / 1680);
  assert.equal(shareOfLag(of([]), of([])), null);
});

const manual = (positions: Position[], summary: Record<string, unknown> = {}, extra: Record<string, unknown> = {}) =>
  detail([], positions, { summary: { name: 'g', coordination: 'manual', active: 'active', ...summary }, ...extra });
const six = () => range(6).map((p) => pos(p, undefined, { lag: p === 2 ? 900 : 10, behind: p === 2 ? 400_000 : 0 }));

test('a manual group: one reader nobody declared holds every partition and its sums, on no machine', () => {
  for (const active of ['active', 'unknown', undefined]) {
    const m = model(manual(six(), { active }));
    assert.equal(m.manual, true);
    assert.deepEqual(m.members.map((x) => [x.id, x.label, x.client, x.host, x.rack, x.partitions, x.rows.length]), [['?', '', '', '', null, 6, 6]]);
    assert.deepEqual([m.members[0].lag, m.members[0].read, m.members[0].produced, m.members[0].late, m.members[0].behind], [950, 30, 36, 1, 400]);
    assert.deepEqual(m.rows.map((r) => [r.member, r.client, r.host]), range(6).map(() => ['?', '', '']));
    assert.deepEqual(m.machines, []);
  }
  assert.equal(model(detail([member(1)], [pos(0, 'm1')])).manual, false);
});

test('a manual group judged stopped has no reader', () => {
  const m = model(manual(six(), { active: 'inactive' }));
  assert.deepEqual([m.manual, m.members, m.machines, m.rows[0].member, m.rows[0].client], [true, [], [], null, null]);
});

test('a large manual group: the sums of its reader are those of the server, though its line of members has no key', () => {
  const line = (over: Partial<LagSums> = {}): LagSums => ({ lag: col(4000), produced: col(400), read: col(300), behind: col(0), now: 4000, late: 3, ...over });
  const served = { at: AT, live: true, from: FROM, step: 900, hours: 96, total: line(), hosts: { rows: [] }, members: { rows: [{ key: '', ...line() }] } } as unknown as LagGridAll;
  const d = manual(range(400).map((p) => pos(p, undefined)), { lag: 4000 }, { positions_total: 2000 });
  const m = groupModel({ detail: d, grids: {}, served, at: AT });
  assert.equal(m.members.length, 1);
  assert.deepEqual([m.members[0].partitions, m.members[0].lag, m.members[0].lagCells[0], m.members[0].readCells[95], m.machines.length], [2000, 4000, 4000, 300, 0]);
});

test('of a manual group, the object in question is the partition with the most left to read', () => {
  assert.deepEqual(atFault(model(manual(six()))), { kind: 'partition', key: 't/2' });
});

test('a manual group that is read does not date what waits from its last advance, as one nobody reads does', () => {
  const late = () => ({ t: grid([gridRow(0, { behind: col(400) })]) });
  const positions = [pos(0, undefined, { behind: 400_000, last_advance: (FROM + 3600) * 1000 })];
  assert.deepEqual(model(manual(positions), late()).spell, { open: true });
  assert.deepEqual(model(manual(positions, { active: 'inactive' }), late()).spell, { since: FROM + 3600, open: false });
});

test('the last rebalance is kept while the rates still hold what was read before it: six minutes', () => {
  const turned = (last?: number) =>
    groupModel({ detail: detail([member(1, { assigned: { t: [0] } })], [pos(0, 'm1')], { summary: { name: 'g', lag: 0, ...(last === undefined ? {} : { rebalances: { count: 1, longest_ms: 0, source: 'stream', last } }) } }), grids: {}, at: AT }).turned;
  assert.equal(turned(AT - 120_000), AT / 1000 - 120);
  assert.equal(turned(AT - 400_000), undefined);
  assert.equal(turned(), undefined);
});
