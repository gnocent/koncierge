import { test } from 'node:test';
import assert from 'node:assert/strict';
import type { BrokerLot, LotBroker, LotCell } from '../src/lib/api/home.ts';
import { advice, blind, columnOf, counted, crowdFacts, faint, floored, rackFacts, readFacts, spreadFacts, underOn, verdictLevel } from '../src/pages/spread/facts.ts';

const cell = (value: number, more: Partial<LotCell> = {}): LotCell => ({ value, estimated: false, uneven: false, ...more });
const broker = (id: number, cells: LotBroker['cells'], state: LotBroker['state'] = 'ok'): LotBroker => ({ id, rack: id > 2 ? 'b' : 'a', machine: `m${id}`, state, cells });
const lot = (brokers: LotBroker[], odd: number[] = [], worst?: BrokerLot['worst']): BrokerLot => ({ at: 0, live: true, by: 'broker', measures: [{ id: 'bytes_in', counted: 3, median: 10, lo: 8, hi: 14, max: 100 }], brokers, odd, worst });

test('the worst is the one the server names, with its part of the writes', () => {
  const f = spreadFacts(lot([broker(3, { bytes_in: cell(10) }), broker(1, { bytes_in: cell(100, { out: 'over', times: 10 }), leaders: cell(26) }), broker(2, { bytes_in: cell(10) })], [1], { id: 1, measure: 'bytes_in' }), null);
  assert.equal(f.kind, 'worst');
  assert.equal(f.level, 'warn');
  assert.deepEqual([f.worst?.id, f.worst?.share, f.worst?.leaders, f.worst?.median], [1, 100 / 120, 26, 10]);
  assert.deepEqual(f.racks.map((r) => [r.name, r.lines.map((l) => l.id)]), [['a', [1, 2]], ['b', [3]]]);
});

test('a lost broker comes first; nothing out says so; no median says there are too few', () => {
  assert.equal(spreadFacts(lot([broker(1, {}, 'lost'), broker(2, { bytes_in: cell(10) })], [1]), null).level, 'bad');
  assert.equal(spreadFacts(lot([broker(2, { bytes_in: cell(10) })]), null).kind, 'same');
  const few = spreadFacts({ ...lot([broker(2, { bytes_in: cell(10) })]), measures: [{ id: 'bytes_in', counted: 1, max: 10 }] }, null);
  assert.deepEqual([few.kind, few.level], ['few', 'mute']);
});

test('the settings that differ are given to their broker', () => {
  const f = spreadFacts(lot([broker(1, {}), broker(2, {})]), { at: 0, live: true, tracked: 13, brokers: 2, gaps: [{ key: 'num.io.threads', differ: [{ broker: 2 }] }] });
  assert.deepEqual(f.settings, { tracked: 13, differ: 1 });
  assert.deepEqual(f.racks[0]!.lines.map((l) => l.settings), [[], ['num.io.threads']]);
});

test('a broker named only for a measure with no column is not counted out', () => {
  const f = spreadFacts(lot([broker(1, { copied_in: cell(100, { out: 'over', times: 10 }) })], [1]), null);
  assert.deepEqual([f.out, f.level, f.racks[0]!.lines[0]!.odd], [0, 'ok', false]);
});

test('a measure word of the address names its column; anything else names none', () => {
  assert.deepEqual(['produced', 'read', 'disk', 'bytes_in', 'x', null].map(columnOf), ['bytes_in', 'bytes_out', 'disk', undefined, undefined, undefined]);
});

test('the copy a broker alone receives is kept for its bubble', () => {
  const f = spreadFacts(lot([broker(1, { copied_in: cell(100, { out: 'over', times: 10 }) })], [1]), null);
  assert.equal(f.racks[0]!.lines[0]!.copied?.times, 10);
});

test('the racks are drawn against the highest of them or their median', () => {
  const f = rackFacts({ at: 0, live: true, by: 'rack', odd: ['a'], measures: [{ id: 'leaders', counted: 3, median: 72, max: 73 }], groups: [{ name: 'b', rack: 'b', brokers: [3, 4], cells: {} }, { name: 'a', rack: 'a', brokers: [1], cells: { leaders: cell(73) } }] });
  assert.deepEqual([f.rows.map((r) => r.name), f.cols[1]!.most, f.cols[0]!.most], [['a', 'b'], 73, 1]);
});

test('a crowd gathers the machine whose brokers stand out alike, and leaves the others on one line', () => {
  const on = (id: number, machine: string, cells: LotBroker['cells'] = {}): LotBroker => ({ ...broker(id, cells), rack: 'a', machine });
  const under = (value: number) => ({ disk: cell(value, { out: 'under' as const, times: value / 10 }) });
  const [r] = crowdFacts(spreadFacts(lot([on(1, 'x', under(2)), on(2, 'x', under(4)), on(3, 'y', under(2)), on(4, 'y', { disk: cell(10) }), on(5, 'z', { disk: cell(10) })], [1, 2, 3]), null));
  assert.deepEqual(r!.rows.map((x) => [x.machine, x.lines.map((l) => l.id)]), [['x', [1, 2]], ['', [3]]]);
  assert.deepEqual([r!.rows[0]!.cells.disk?.value, r!.rows[0]!.cells.disk?.out], [3, 'under']);
  assert.deepEqual(r!.rest.map((l) => l.id), [4, 5]);
});

test('no share of the cluster is told when a broker lacks the value or gives a floor', () => {
  const cell = (value: number, more = {}) => ({ value, estimated: false, uneven: false, ...more });
  const over = cell(90, { out: 'over', times: 3 });
  const lot = (third: object) => ({
    measures: [{ id: 'bytes_in', median: 30, max: 90 }],
    odd: [1],
    brokers: [over, cell(30), third].map((c, i) => ({ id: i + 1, rack: 'r', machine: `m${i}`, state: 'ok', cells: c ? { bytes_in: c } : {} })),
  });
  const share = (third: object) => spreadFacts(lot(third) as never, null).worst?.share;
  assert.equal(share(cell(30)), 0.6);
  assert.equal(share(undefined as never), undefined);
  assert.equal(share(cell(30, { partial: true })), undefined);
});

test('a median written as zero is not one to count times from', () => {
  assert.deepEqual([faint('cpu', 0.0004), faint('cpu', 0.006), faint('bytes_in', 0.3), faint('bytes_in', 10), faint('replicas', 0), faint('disk', undefined)], [true, false, true, false, false, false]);
});

test('a sum that leaves a broker out, or a value with messages left out, is a floor; a mean of shares is not', () => {
  assert.equal(floored('bytes_in', cell(10), 1), true);
  assert.equal(floored('replicas', cell(10), 2), true);
  assert.equal(floored('cpu', cell(0.4), 1), false);
  assert.equal(floored('bytes_in', cell(10, { partial: true })), true);
  assert.equal(floored('bytes_in', cell(10)), false);
  assert.equal(floored('bytes_in', undefined, 1), false);
});

const reads = (id: number, v: number, more: Partial<LotCell> = {}, state: LotBroker['state'] = 'ok', rack = 'a'): LotBroker => ({ ...broker(id, { bytes_in: cell(v, more) }, state), rack });

test('an empty or an under broker is named apart from those that hold close shares', () => {
  const f = spreadFacts(lot([reads(1, 10), reads(2, 10), reads(3, 4, { out: 'under' }), reads(4, 0, {}, 'empty')], [3, 4]), null);
  assert.deepEqual([f.kind, f.under.map((l) => l.id), f.empty.map((l) => l.id), f.peers, f.unread], ['same', [3], [4], 2, 0]);
});

test('a broker without a measure, or set aside, leaves no green', () => {
  const f = spreadFacts(lot([reads(1, 10), broker(2, {}), reads(3, 10, {}, 'stale')]), null);
  assert.deepEqual([f.unread, f.peers, f.level], [2, 1, 'mute']);
  const why = { ...lot([broker(1, {})]), measures: [{ id: 'cpu' as const, counted: 0, why: 'no_agent' as const }] };
  assert.equal(spreadFacts(why, null).unread, 0);
});

test('the mean is that of the brokers the server compares', () => {
  const f = spreadFacts(lot([reads(1, 10), reads(2, 20), reads(3, 90, {}, 'stale'), reads(4, 0, {}, 'empty')]), null);
  assert.deepEqual(counted(f.racks.flatMap((r) => r.lines), 'bytes_in'), [10, 20]);
  assert.equal(f.cols.find((c) => c.id === 'bytes_in')?.mean, 15);
});

test('an empty broker is cited in the same rack alone; nothing is moved for memory or processor', () => {
  const worst = reads(1, 100, { out: 'over', times: 10 });
  const at = (rack: string) => advice(spreadFacts(lot([worst, reads(2, 10), reads(4, 0, {}, 'empty', rack)], [1, 4], { id: 1, measure: 'bytes_in' }), null));
  assert.deepEqual(at('a'), { kind: 'rebalance', id: 1, empty: 4 });
  assert.deepEqual(at('b'), { kind: 'move', id: 1, cpu: undefined });
  const ram = broker(1, { ram: cell(0.72, { out: 'over', times: 2.4 }) });
  assert.deepEqual(advice(spreadFacts(lot([ram, reads(4, 0, {}, 'empty')], [1], { id: 1, measure: 'ram' }), null)), { kind: 'look', id: 1, measure: 'ram', value: 0.72 });
});

test('a broker emptied on purpose is not one to rebalance towards', () => {
  const worst = reads(1, 100, { out: 'over', times: 10 });
  const gone = { ...reads(4, 0, {}, 'empty'), drained_at: 1 };
  assert.deepEqual(advice(spreadFacts(lot([worst, reads(2, 10), gone], [1, 4], { id: 1, measure: 'bytes_in' }), null)), { kind: 'move', id: 1, cpu: undefined });
});

test('a broker under is named with the measures; a failed reading leaves no colour', () => {
  assert.deepEqual(underOn(broker(1, { cpu: cell(1, { out: 'under' }), replicas: cell(9) })), ['cpu']);
  assert.deepEqual([verdictLevel('ok', true), verdictLevel('ok', false), verdictLevel('bad', true)], ['mute', 'ok', 'mute']);
});

test('without the reading of the brokers no figure is told, whatever else was read', () => {
  assert.equal(readFacts(null, { at: 0, live: true, tracked: 13, brokers: 2, gaps: [] }), null);
  assert.equal(readFacts(null, null), null);
});

test('a measure shown alone that no broker has is blind; one that a broker has, or all of them together, is not', () => {
  const f = spreadFacts(lot([reads(1, 10), broker(2, {})]), null);
  assert.deepEqual([blind(f, 'cpu'), blind(f, 'bytes_in'), blind(f, undefined)], [true, false, false]);
});

test('six full disks alike are over a threshold, not out of the lot; one set apart is out', () => {
  const full = (id: number, more: Partial<LotCell> = {}) => broker(id, { disk: cell(0.9, { out: 'over', ...more }) });
  const six = [1, 2, 3, 4, 5, 6].map((id) => full(id));
  const f = spreadFacts(lot(six, [1, 2, 3, 4, 5, 6]), null);
  assert.deepEqual([f.out, f.high], [0, 6]);
  const one = spreadFacts(lot([full(1, { uneven: true, times: 3 }), ...six.slice(1)], [1, 2, 3, 4, 5, 6]), null);
  assert.deepEqual([one.out, one.high], [1, 5]);
});
