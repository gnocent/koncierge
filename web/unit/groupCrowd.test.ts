// Unit tests of the facts of the drawings of a large consumer group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { GroupDetail, GroupMember, LagByRow, LagGridAll, LagLine, LagSums, Position } from '../src/lib/api/groups.ts';
import { crowdLines, crowdStory } from '../src/lib/groupCrowd.ts';
import { completed, groupModel } from '../src/lib/groupModel.ts';

const range = (n: number) => Array.from({ length: n }, (_, i) => i);
const FROM = 1_000_000;
const AT = (FROM + 4 * 900) * 1000;
const four = (v: number | null) => range(4).map(() => v);
const sums = (over: Partial<LagSums> = {}): LagSums => ({ partitions: 1, late: 0, lag: four(10), behind: four(0), produced: four(6), read: four(5), now: 10, ...over });
const line = (key: string, over: Partial<LagLine> = {}): LagLine => ({ key, ...sums(), ...over });
const member = (i: number, host = i): GroupMember => ({ id: `m${i}`, client_id: `app-${String(i).padStart(2, '0')}`, client_host: `h${host}`, rack: 'r1' });
const pos = (topic: string, partition: number, m: string | undefined, over: Partial<Position> = {}): Position => ({ topic, partition, member: m, leader: 1, lag: 10, rate: 5, produced: 6, behind: 0, ...over });
const late = { lag: 5000, behind: 400_000 };

const read = (members: GroupMember[], positions: Position[], by: LagGridAll['lines']['by'] = 'partition', lines: LagLine[] = [], hosts: LagByRow[] = []) => {
  const perTopic = new Map<string, number>();
  for (const p of positions) perTopic.set(p.topic, (perTopic.get(p.topic) ?? 0) + 1);
  const names = [...perTopic.keys()];
  const detail = {
    at: AT,
    summary: { name: 'g' },
    group: { name: 'g', state: 'Stable', members },
    positions,
    positions_total: positions.length,
    topics: names.map((topic) => ({ topic, family: topic.split('.').slice(0, 2).join('.'), partitions: perTopic.get(topic), lag: 0, rate: 0 })),
    brokers: [{ id: 1, rack: 'r1', partitions: positions.length }],
  } as unknown as GroupDetail;
  const served: LagGridAll = {
    at: AT, live: true, group: 'g', by: 'all', from: FROM, step: 900, hours: 4, partitions: positions.length, topics: names.length, read: positions.length, measured: positions.length, complete: true,
    total: sums({ partitions: positions.length }), hosts: { rows: hosts }, members: { rows: [] }, lines: { by, rows: lines },
  };
  return { detail, served, model: groupModel({ detail, grids: {}, served, at: AT }) };
};
const hosts = (l: { host?: string; client?: string }[]) => l.map((m) => m.host);

test('one machine of five late: it alone is tall, the others are lines, the worst age of the period first then the most read', () => {
  const members = range(5).map((i) => member(i));
  const rows = [
    { key: 'h1', ...sums({ behind: [0, 30, 0, 0] }) },
    { key: 'h4', ...sums({ behind: [0, null, 90, 0] }) },
  ];
  const { model } = read(members, members.map((m, i) => pos('t', i, m.id, i === 2 ? late : { rate: i === 3 ? 50 : 5 })), 'partition', [], rows);
  const s = crowdStory(model);
  assert.deepEqual([s.alone, s.equal, s.topicsLate], [false, false, 1]);
  assert.deepEqual(hosts(s.tall), ['h2']);
  assert.deepEqual(hosts(s.thin), ['h4', 'h1', 'h3', 'h0']);
  assert.equal(s.tall[0], model.machines[0]);
});

test('more than three machines late: the three with the most lag, the most first', () => {
  const members = range(5).map((i) => member(i));
  const { model } = read(members, members.map((m, i) => pos('t', i, m.id, i ? { ...late, lag: 1000 * i } : {})));
  assert.deepEqual(hosts(crowdStory(model).tall), ['h4', 'h3', 'h2']);
});

test('up to date, or all late, twelve machines at most: all at the same height; thirteen are lines', () => {
  const twelve = range(12).map((i) => member(i));
  const up = crowdStory(read(twelve, twelve.map((m, i) => pos('t', i, m.id))).model);
  assert.deepEqual([up.equal, up.tall.length, up.thin.length, up.topicsLate], [true, 12, 0, 0]);
  const all = crowdStory(read(twelve, twelve.map((m, i) => pos('t', i, m.id, late))).model);
  assert.deepEqual([all.equal, all.tall.length], [true, 12]);
  const more = range(13).map((i) => member(i));
  const s = crowdStory(read(more, more.map((m, i) => pos('t', i, m.id))).model);
  assert.deepEqual([s.equal, s.tall.length, s.thin.length], [false, 0, 13]);
});

test('nobody late and some machines have nothing to read: those that read are tall', () => {
  const members = range(6).map((i) => member(i));
  const s = crowdStory(read(members, [pos('t', 0, 'm1'), pos('t', 1, 'm4')]).model);
  assert.equal(s.equal, false);
  assert.deepEqual(hosts(s.tall).sort(), ['h1', 'h4']);
  assert.equal(s.thin.length, 4);
});

test('one machine kept: its members take the place of the machines', () => {
  const members = range(3).map((i) => member(i, 0));
  const { model } = read(members, members.map((m, i) => pos('t', i, m.id, i === 1 ? late : {})));
  const s = crowdStory(model);
  assert.deepEqual([s.alone, s.equal, s.thin.length], [true, true, 0]);
  assert.deepEqual(s.tall, model.members);
});

test('nobody reads: no one to draw', () => {
  const s = crowdStory(read([], [pos('a', 0, undefined, late), pos('b', 0, undefined, late)]).model);
  assert.deepEqual([s.tall, s.thin, s.topicsLate], [[], [], 2]);
});

test('the lines of one topic are its partitions: their figures of the moment are those of the positions, no beginning is taken off', () => {
  const { model, served } = read([member(1)], [pos('t', 0, 'm1', { ...late, retention_left_open: true }), pos('t', 1, 'm1')], 'partition', [line('0', { lag: [1, 2, 3, 4], behind: [0, 0, 1, 400], late: 9, now: 1 }), line('1')]);
  const l = crowdLines(model, served);
  assert.deepEqual([l.by, l.stem], ['partition', '']);
  assert.deepEqual(l.rows[0], {
    key: '0', name: '0', last: undefined, count: 1, topics: 1, partitions: 1, late: 1, lag: 5000, produced: 6, read: 5, behind: 400, open: true,
    cells: [1, 2, 3, 4], behindCells: [0, 0, 1, 400], rows: [model.rows[0]],
  });
});

test('families: the common beginning is written once; a folded line has what the server says, its last known columns and no partition', () => {
  const positions = [pos('shop.sales.orders.a', 0, 'm1'), pos('shop.sales.orders.b', 0, 'm1'), pos('shop.stock.levels', 0, 'm1', { lag: undefined }), ...range(7).map((i) => pos(`shop.web${i}.x`, 0, 'm1'))];
  const lines = [
    line('shop.sales', { partitions: 2, topics: 2 }),
    line('shop.stock', { topics: 1 }),
    line('shop.web0', { last: 'shop.web6', count: 7, topics: 7, partitions: 7, late: 2, open: true, now: 700, produced: [1, 2, 3, null], read: [null, null, null, null], behind: [0, 90, 80, null] }),
  ];
  const { model, served } = read([member(1)], positions, 'family', lines);
  const l = crowdLines(model, served);
  assert.deepEqual([l.by, l.stem], ['family', 'shop.']);
  assert.deepEqual(l.rows.map((r) => [r.name, r.last, r.count, r.topics, r.partitions, r.rows.length]), [['sales', undefined, 1, 2, 2, 2], ['stock', undefined, 1, 1, 1, 1], ['web0', 'web6', 7, 7, 7, 0]]);
  assert.deepEqual([l.rows[0].lag, l.rows[0].produced, l.rows[1].lag], [20, 12, null]);
  const f = l.rows[2];
  assert.deepEqual([f.key, f.lag, f.late, f.produced, f.read, f.behind, f.open], ['shop.web0', 700, 2, 3, null, 80, true]);
});

test('a line of which not all the positions are at hand takes the figures of the server', () => {
  const { model, served } = read([member(1)], [pos('t', 0, 'm1')], 'topic', [line('t', { partitions: 3, now: 99, late: 2 })]);
  const [r] = crowdLines(model, served).rows;
  assert.deepEqual([r.lag, r.late, r.produced, r.partitions, r.rows.length], [99, 2, 6, 3, 1]);
});

test('few topics keep their whole name; many topics of one family lose their beginning', () => {
  const few = read([member(1)], [pos('shop.sales.a', 0, 'm1'), pos('shop.sales.b', 0, 'm1')], 'topic', [line('shop.sales.a'), line('shop.sales.b')]);
  assert.equal(crowdLines(few.model, few.served).stem, '');
  const positions = range(9).map((i) => pos(`shop.sales.t${i}`, 0, 'm1'));
  const many = read([member(1)], positions, 'topic', positions.map((p) => line(p.topic)));
  const l = crowdLines(many.model, many.served);
  assert.deepEqual([l.stem, l.rows[3].name], ['shop.sales.', 't3']);
  const none = read([member(1)], [], 'family');
  assert.deepEqual(crowdLines(none.model, none.served), { by: 'family', stem: '', rows: [] });
});

test('3 000 positions, 50 members and their reading: right at that size, its time is said', () => {
  const members = range(50).map((i) => member(i));
  const positions = range(3000).map((i) => pos(`shop.f${i % 100}.t${i % 2000}`, Math.floor(i / 2000), `m${i % 50}`, i % 50 === 7 ? late : {}));
  const families = range(100).map((i) => line(`shop.f${i}`, { partitions: 30, topics: 20 }));
  const h = range(50).map((i) => ({ key: `h${i}`, ...sums({ partitions: 60 }) }));
  const { detail, served } = read(members, positions, 'family', families, h);
  const start = performance.now();
  const model = groupModel({ detail, grids: {}, served, at: AT });
  const l = crowdLines(model, served);
  const s = crowdStory(model);
  const took = performance.now() - start;
  assert.deepEqual([model.total.partitions, l.rows.length, s.tall.length, s.thin.length], [3000, 100, 1, 49]);
  console.log(`crowd reading, 3 000 positions: ${took.toFixed(1)} ms`);
});

test('a past date: what the positions do not say is the end of the served sums, of the total, the machines, the members and the lines', () => {
  const members = [member(0), member(1)];
  const kept = { behind: undefined, rate: undefined, produced: undefined };
  const { detail, served } = read(members, members.map((m, i) => pos('t', i, m.id, kept)));
  // The last column is not read yet: the one before stands.
  const end = sums({ partitions: 2, late: 1, now: 900, behind: [0, 0, 400, null], read: [5, 5, 7, null], produced: four(8), lost: [0, 0, 3, null], open: true });
  const old = { ...served, live: false, total: end, hosts: { rows: [{ key: 'h1', ...end }] }, members: { rows: [{ key: 'm1', ...end }] }, lines: { by: 'partition' as const, rows: [line('1', { late: 1, now: 900, behind: [0, 0, 400, null] })] } };
  const model = groupModel({ detail, grids: {}, served: old, at: AT });
  for (const s of [model.total, model.machines.find((m) => m.host === 'h1')!, model.members[1]])
    assert.deepEqual([s.late, s.lag, s.read, s.produced, s.behind, s.open, s.lost], [1, 900, 7, 8, 400, true, 3]);
  assert.equal(crowdStory(model).topicsLate, null);
  const [l] = crowdLines(model, old).rows;
  assert.deepEqual([l.late, l.lag, l.read, l.behind], [1, 900, 5, 400]);
  const balance = { state: 'balanced', members: [{ id: 'm1', partitions: 1 }] };
  const [b] = completed({ ...detail, balance } as GroupDetail, {}, old).balance!.members!;
  assert.deepEqual([b.rate, b.read, b.lag, b.behind_ms], [8, 7, 900, 400_000]);
});

test('a part without a reading of its own: the lines come from the columns of its topics, the late ones first', () => {
  const members = [member(0)];
  const { model } = read(members, [pos('cdc.a', 0, 'm0'), pos('cdc.b', 0, 'm0', late), pos('cdc.c', 0, 'm0', { produced: 50 })]);
  const s = crowdLines(model, null);
  assert.deepEqual([s.by, s.stem], ['topic', '']);
  assert.deepEqual(s.rows.map((r) => [r.key, r.late]), [['cdc.b', 1], ['cdc.c', 0], ['cdc.a', 0]]);
  const one = crowdLines(read(members, [pos('t', 0, 'm0'), pos('t', 1, 'm0', late)]).model, null);
  assert.deepEqual([one.by, one.rows.map((r) => r.key)], ['partition', ['1', '0']]);
});

test('all the messages of a large consumer group have one size only when each of its topics has it', () => {
  const members = range(2).map((i) => member(i));
  const positions = [pos('a', 0, 'm0'), pos('b', 0, 'm1')];
  const { detail, served } = read(members, positions, 'partition', [], range(2).map((i) => ({ key: `h${i}`, ...sums() })));
  const weighed = (...means: (number | undefined)[]) => {
    const topics = detail.topics!.map((t, i) => ({ ...t, mean_size: means[i] }));
    return groupModel({ detail: { ...detail, topics }, grids: {}, served: { ...served, total: sums({ partitions: 2, read_size: 1024, produced_size: 1024 }) }, at: AT });
  };
  const one = (m: ReturnType<typeof groupModel>) => [m.total, m.machines[0]].map((x) => !!x.sizes?.one);
  assert.deepEqual(one(weighed(1024, 1024)), [true, true]);
  // The means of the window are equal, the sizes are not; or one of them is not known.
  assert.deepEqual(one(weighed(100, 10_240)), [false, false]);
  assert.deepEqual(one(weighed(1024, undefined)), [false, false]);
});
