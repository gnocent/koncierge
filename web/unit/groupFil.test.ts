// Unit tests of the model of the first view of a consumer group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { groupFil, lagDurations, laneTopic, memberRows, partitionRows, memberLabels, memberSpread, partitionSide } from '../src/lib/groupFil.ts';
import type { Flow } from '../src/lib/api/flow.ts';
import type { GroupDetail, GroupMember, LagGrid } from '../src/lib/api/groups.ts';

// Topic `tN` produces N per column over 3 columns; `lags` gives the lag of the moment of each.
const mk = (n: number, extra: Record<string, unknown> = {}, total?: (number | null)[]) => {
  const names = Array.from({ length: n }, (_, i) => `t${i + 1}`);
  const flow = {
    series_from: 100, series_step: 60,
    produced_series: Object.fromEntries(names.map((t, i) => [`t:${t}`, { cells: [i + 1, i + 1, i + 1] }])),
    intake_series: { 'g:g': { cells: total ?? [n * (n + 1) / 2, n * (n + 1) / 2, null] } },
    read_series: { 'g:g': { cells: [1, 2, 3] } },
    lag_series: { 'g:g': { cells: [10, 20, 30] } },
    ...extra,
  } as unknown as Flow;
  const detail = { readings: names.map((t, i) => ({ topic: t, rate: i, lag: i })) } as unknown as GroupDetail;
  return { flow, detail, names };
};

test('one topic read: no layer, the total is the intake', () => {
  const { flow, detail } = mk(1);
  const f = groupFil(flow, detail, 'g');
  assert.deepEqual(f.layers, []);
  assert.deepEqual(f.produced, [1, 1, null]);
  assert.deepEqual(f.topics, ['t1']);
  assert.deepEqual(f.folded, []);
  assert.equal(f.cols, 3);
  assert.equal(f.from, 100);
  assert.equal(f.step, 60);
});

test('five topics: all are layers, the largest at the bottom, no rest', () => {
  const { flow, detail } = mk(5);
  const f = groupFil(flow, detail, 'g');
  assert.deepEqual(f.layers.map((l) => l.id), ['t5', 't4', 't3', 't2', 't1']);
  assert.deepEqual(f.topics, ['t5', 't4', 't3', 't2', 't1']);
  assert.deepEqual(f.folded, []);
});

test('twelve topics: six layers and the rest, lines by lag, six folded', () => {
  const { flow, detail } = mk(12);
  const f = groupFil(flow, detail, 'g');
  assert.deepEqual(f.layers.map((l) => l.id), ['t12', 't11', 't10', 't9', 't8', 't7', '__rest']);
  assert.deepEqual(f.layers[6].values, [21, 21, null]);
  assert.equal(f.layers[6].label, '');
  assert.deepEqual(f.topics, ['t12', 't11', 't10', 't9', 't8', 't7']);
  assert.deepEqual(f.folded, ['t6', 't5', 't4', 't3', 't2', 't1']);
});

test('a capped produced series: the rest is 0, never negative', () => {
  const { flow, detail } = mk(8, {}, [10, 30, null]);
  const f = groupFil(flow, detail, 'g');
  assert.deepEqual(f.layers[6].values, [0, 0, null]);
  assert.deepEqual(f.produced, [10, 30, null]);
});

test('a topic without series is no layer: what it produces goes to the rest', () => {
  const { flow, detail } = mk(3);
  delete (flow.produced_series as Record<string, unknown>)['t:t3'];
  const f = groupFil(flow, detail, 'g');
  assert.deepEqual(f.layers.map((l) => l.id), ['t2', 't1', '__rest']);
  assert.deepEqual(f.layers[2].values, [3, 3, null]);
});

test('a valid selection isolates the topic; the read and the lag stay those of the group', () => {
  const { flow, detail } = mk(8);
  const f = groupFil(flow, detail, 'g', { selected: 't3' });
  assert.equal(f.selected, 't3');
  assert.deepEqual(f.produced, [3, 3, 3]);
  assert.deepEqual(f.layers, []);
  assert.deepEqual(f.read, [1, 2, 3]);
  assert.deepEqual(f.lag, [10, 20, 30]);
});

test('the selection of a topic not read is dropped', () => {
  const { flow, detail } = mk(3);
  const f = groupFil(flow, detail, 'g', { selected: 'nope' });
  assert.equal(f.selected, null);
  assert.equal(f.layers.length, 3);
});

test('without lag the lines go by read rate, then by name', () => {
  const { flow } = mk(3);
  const detail = { readings: [{ topic: 'b', rate: 1, lag: 0 }, { topic: 'a', rate: 1, lag: 0 }, { topic: 'c', rate: 5, lag: 0 }] } as unknown as GroupDetail;
  assert.deepEqual(groupFil(flow, detail, 'g', { max: 2 }).topics, ['c', 'a']);
});

test('series absent or unavailable: no series, the lines stay', () => {
  const { flow, detail } = mk(3);
  for (const fl of [{ ...flow, series_unavailable: true } as Flow, { ...flow, series_from: undefined } as Flow]) {
    const f = groupFil(fl, detail, 'g');
    assert.equal(f.seriesUnavailable, true);
    assert.deepEqual([f.produced, f.layers, f.read, f.lag], [[], [], [], []]);
    assert.equal(f.topics.length, 3);
  }
});

test('lagDurations: seconds per column, null where a figure or the rate is missing', () => {
  assert.deepEqual(lagDurations([100, 50, null, 10, 0], [10, 0, 5, null, 4]), [10, null, null, null, 0]);
});

test('laneTopic: the selection, else the first topic, else null', () => {
  const { flow, detail } = mk(3);
  assert.equal(laneTopic(groupFil(flow, detail, 'g', { selected: 't1' })), 't1');
  assert.equal(laneTopic(groupFil(flow, detail, 'g')), 't3');
  assert.equal(laneTopic(groupFil(flow, { readings: [] } as unknown as GroupDetail, 'g')), null);
});

// A grid of 3 hours from 7200, 2 partitions served (p0 reads 10, p1 reads 20 per column) and a rest of 5 partitions.
const grid = (extra: Partial<LagGrid> = {}): LagGrid => ({
  at: 0, live: true, group: 'g', topic: 't', from: 7200, step: 3600, hours: 3, partitions: 7, read: 7, measured: 7, complete: true, thresholds: null,
  rows: [
    { partition: 0, max: 30, cells: [1, 2, 3], read: [10, 10, 10] },
    { partition: 1, max: 60, cells: [4, null, 6], read: [20, 20, null] },
  ],
  rest: { count: 5, cells: [7, 8, 9] },
  read_rate: 70,
  ...extra,
} as LagGrid);

test('partitionRows: the grid is set on a wider window, the rest line follows', () => {
  const win = { from: 3600, step: 3600, cols: 5 };
  const { rows, refRate, restCount } = partitionRows(grid(), win);
  assert.deepEqual(rows.map((r) => r.id), ['p0', 'p1', 'rest']);
  assert.deepEqual(rows[0].cells, [null, 1, 2, 3, null]);
  assert.equal(rows[0].now, 3);
  assert.deepEqual(rows[1].cells, [null, 4, null, 6, null]);
  assert.equal(rows[2].label, '');
  assert.equal(restCount, 5);
  assert.equal(refRate, 10);
});

test('partitionRows: no reference rate when nothing was measured', () => {
  const win = { from: 7200, step: 3600, cols: 3 };
  assert.equal(partitionRows(grid({ measured: 0 }), win).refRate, null);
  assert.equal(partitionRows(grid({ read_rate: undefined }), win).refRate, null);
  assert.equal(partitionRows(grid({ rest: undefined }), win).rows.length, 2);
});

const mem = (id: string, host: string, parts: number[]): GroupMember => ({ id, client_id: id, client_host: host, assigned: { t: parts } });
const win3 = { from: 7200, step: 3600, cols: 3 };

test('memberRows: members by machine, a separator between machines, partitions nobody holds', () => {
  const ms = [mem('c', '/10.0.0.2', [1]), mem('b', '/10.0.0.1', []), mem('a', '/10.0.0.1', [0])];
  const r = memberRows(grid(), ms, 't', win3);
  assert.equal(r.kind, 'members');
  assert.deepEqual(r.rows.map((x) => x.id), ['a', 'b', 'c']);
  assert.deepEqual(r.rows.map((x) => x.sep ?? false), [false, false, true]);
  assert.equal(r.rows[0].host, '10.0.0.1');
  assert.deepEqual(r.rows[0].cells, [10, 10, 10]);
  assert.deepEqual(r.rows[1].cells, [null, null, null]);
  assert.deepEqual(r.rows[2].cells, [20, 20, null]);
  assert.equal(r.rows[2].now, 20);
  assert.equal(r.unassigned, 5);
  assert.equal(memberRows(grid(), [...ms, mem('d', '/10.0.0.3', [])], 't', win3).unassigned, 5);
  assert.equal(memberRows(grid(), [mem('a', '/h', [0])], 't', win3).unassigned, 6);
});

test('memberRows: more than 12 members fold to one line per machine', () => {
  const ms = Array.from({ length: 13 }, (_, i) => mem(`m${i}`, i < 7 ? '/h1' : '/h2', i === 0 ? [0] : i === 1 ? [1] : []));
  const r = memberRows(grid(), ms, 't', win3);
  assert.equal(r.kind, 'machines');
  assert.deepEqual(r.rows.map((x) => [x.label, x.count]), [['h1', 7], ['h2', 6]]);
  assert.deepEqual(r.rows[0].cells, [30, 30, 10]);
  assert.equal(memberRows(grid(), ms, 't', win3, { max: 20 }).kind, 'members');
});

test('memberRows: the partitions folded in the rest are held by members, not unassigned', () => {
  const rows = Array.from({ length: 48 }, (_, i) => ({ partition: i, max: 1, cells: [1, 1, 1], read: [1, 1, 1] }));
  const g = (restCount: number) => grid({ rows, rest: { count: restCount, cells: [1, 1, 1] } });
  const all = [mem('a', '/h', Array.from({ length: 84 }, (_, i) => i))];
  assert.equal(memberRows(g(36), all, 't', win3).unassigned, 0);
  const most = [mem('a', '/h', Array.from({ length: 80 }, (_, i) => i))];
  assert.equal(memberRows(g(36), most, 't', win3).unassigned, 4);
});

test('memberRows: beyond max machines the busiest are kept, the others fold in one line', () => {
  const rows = Array.from({ length: 40 }, (_, i) => ({ partition: i, max: 1, cells: [1, 1, 1], read: [i + 1, i + 1, i + 1] }));
  const g = grid({ rows, rest: undefined });
  const ms = Array.from({ length: 40 }, (_, i) => mem(`m${i}`, `/h${String(i).padStart(2, '0')}`, [i]));
  const r = memberRows(g, ms, 't', win3);
  assert.equal(r.kind, 'machines');
  assert.equal(r.rows.length, 12);
  assert.equal(r.rows[11].id, '__others');
  assert.equal(r.foldedMachines, 29);
  assert.equal(r.rows[11].count, 29);
  assert.equal(r.rows[0].host, 'h39');
  assert.equal(r.rows.reduce((s, x) => s + (x.now ?? 0), 0), (40 * 41) / 2);
  const few = memberRows(g, ms.map((m, i) => ({ ...m, client_host: `/k${i % 8}` })), 't', win3);
  assert.deepEqual([few.rows.length, few.foldedMachines, few.rows.some((x) => x.id === '__others')], [8, 0, false]);
});

test('memberRows: one member, none, manual', () => {
  assert.equal(memberRows(grid(), [mem('a', '/h', [0])], 't', win3).kind, 'one');
  const none = memberRows(grid(), [], 't', win3);
  assert.deepEqual([none.kind, none.rows.length], ['none', 0]);
  assert.equal(memberRows(grid(), null, 't', win3).kind, 'none');
  const man = memberRows(grid(), [mem('a', '/h', [0])], 't', win3, { manual: true });
  assert.deepEqual([man.kind, man.rows.length], ['manual', 0]);
});

test('memberLabels keeps what tells the members apart', () => {
  const rows = (ls: string[]) => ls.map((label, i) => ({ id: `m-${i}-ab${i}f`, label }));
  assert.deepEqual(memberLabels(rows(['clickstream-enricher-consumer-1', 'clickstream-enricher-consumer-12'])), ['…consumer-1', '…consumer-12']);
  assert.deepEqual(memberLabels(rows(['app-1', 'app-2'])), ['app-1', 'app-2']);
  assert.deepEqual(memberLabels(rows(['billing', 'orders'])), ['billing', 'orders']);
  assert.deepEqual(memberLabels(rows(['same-client', 'same-client'])), ['same-client · ab0f', 'same-client · ab1f']);
  assert.deepEqual(memberLabels(rows(['alone'])), ['alone']);
});

test('memberSpread: under two known values there is no gap to say', () => {
  assert.equal(memberSpread([]), null);
  assert.equal(memberSpread([5]), null);
  assert.equal(memberSpread([5, null]), null);
});
test('memberSpread: unknown values are ignored', () => {
  assert.deepEqual(memberSpread([null, 244, 545, null]), { min: 244, max: 545, ratio: 545 / 244 });
});
test('memberSpread: a lowest value of 0 gives no ratio', () => {
  assert.deepEqual(memberSpread([0, 545]), { min: 0, max: 545, ratio: null });
});

test('partitionSide: no lag anywhere says nothing', () => {
  assert.deepEqual(partitionSide([]), { worst: null, peak: null });
  assert.deepEqual(partitionSide([{ id: 'p0', label: 'p0', cells: [0, null, 0], now: 0 }]), { worst: null, peak: null });
});
test('partitionSide: the worst line of the moment and the strongest cell of the window', () => {
  const rows = [
    { id: 'p0', label: 'p0', cells: [14, 5, 0], now: 0 },
    { id: 'p1', label: 'p1', cells: [2, 3, 4], now: 4 },
    { id: 'p2', label: 'p2', cells: [null, 1, 9], now: 9 },
  ];
  assert.deepEqual(partitionSide(rows), { worst: { label: 'p2', now: 9 }, peak: { label: 'p0', value: 14, col: 0 } });
});
