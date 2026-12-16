// Unit tests of the model of the line of identity and of the band of a consumer group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { groupBand, spreadCells, type GroupBandInput } from '../src/lib/groupFilBand.ts';
import type { GroupDetail } from '../src/lib/api/groups.ts';
import type { GroupSummaryFigures } from '../src/lib/groupSummary.ts';

const member = (id: string, host: string) => ({ id, client_id: id, client_host: host });
const detail = (x: Record<string, unknown> = {}, summary: Record<string, unknown> = {}): GroupDetail =>
  ({
    summary: { name: 'g', state: 'Stable', protocol_type: 'consumer', protocol: 'range', members: 3, topics: ['a', 'b'], partitions: 12, team: 'pay', ...summary },
    group: { name: 'g', state: 'Stable', members: [member('m1', '10.0.0.1'), member('m2', '10.0.0.1'), member('m3', '10.0.0.2')] },
    positions: [], positions_total: 12, topics: [], readings: [],
    roles: { coordinator: { id: 2, rack: 'r1', coordinated: 5 } },
    balance: { state: 'balanced', members: [{ id: 'm1', partitions: 4, rate: 100 }, { id: 'm2', partitions: 4, rate: 110 }, { id: 'm3', partitions: 4, rate: 120 }], worst_x: 1.1 },
    ...x,
  }) as unknown as GroupDetail;
const figures = (x: Partial<GroupSummaryFigures> = {}): GroupSummaryFigures => ({ beyond: false, ...x });
const input = (x: Partial<GroupBandInput> = {}): GroupBandInput => ({ group: detail(), figures: figures(), ...x });

test('load: the read rate of the moment and the partitions', () => {
  const b = groupBand(input({ figures: figures({ read: { rate: 250 } }) }));
  assert.deepEqual(b.load, { tone: '', rate: 250, partitions: 12 });
});

test('entering and leaving: produced, read, the gap, never a tone of its own', () => {
  const ok = groupBand(input({ figures: figures({ read: { rate: 95 }, produced: { rate: 100 } }) })).flow;
  assert.deepEqual(ok, { tone: '', produced: 100, read: 95, gap: 5 });
  assert.equal(groupBand(input({ figures: figures({ read: { rate: 10 }, produced: { rate: 100 } }) })).flow?.tone, '');
});

test('no flow: figures absent, no flow tile, load rate unknown and not 0', () => {
  const b = groupBand(input());
  assert.equal(b.flow, null);
  assert.equal(b.load.rate, null);
  assert.equal(b.lag, null);
});

test('lag: duration first, messages, peak of the window with its column, catch-up and its reference', () => {
  const b = groupBand(input({
    group: detail({}, { catchup: { state: 'eta', eta_ms: 600000, read: 80, produced: 50 } }),
    figures: figures({ lag: 4800, delay: { secs: 60, ref: { rate: 80, source: 'usual' } }, delaySerie: { from: 0, step: 60, cells: [10, null, 90, 30] } }),
    catchup: { view: { state: 'eta' }, tone: 'warn' },
  }));
  assert.deepEqual(b.lag, {
    tone: 'warn', seconds: 60, ref: { source: 'usual' }, messages: 4800, beyond: false,
    peak: { value: 90, unit: 'seconds', column: 2 },
    catchup: { state: 'eta', etaMs: 600000 },
  });
});

test('lag: without a delay series the peak is in messages', () => {
  const b = groupBand(input({ figures: figures({ lag: 5, lagSerie: { from: 0, step: 60, cells: [1, 7, 3] } }) }));
  assert.deepEqual(b.lag?.peak, { value: 7, unit: 'messages', column: 1 });
  assert.equal(b.lag?.seconds, null);
  assert.equal(b.lag?.catchup, null);
});

test('lag nil: ok, no peak when no cell is known; beyond the end is not ok', () => {
  const up = groupBand(input({ figures: figures({ lag: 0, lagSerie: { from: 0, step: 60, cells: [null, null] } }) })).lag;
  assert.equal(up?.tone, 'ok');
  assert.equal(up?.peak, null);
  assert.equal(up?.messages, 0);
  assert.equal(groupBand(input({ figures: figures({ lag: 0, beyond: true }) })).lag?.tone, '');
});

test('size: the margin before loss and its tone, from the view of the retention; absent when it is', () => {
  const ret = { main: 'dans 2 h', sub: 'a', note: '', tone: 'warn' as const };
  const g = detail({ readings: [{ topic: 'a', retention_risk: true }, { topic: 'b' }] });
  const b = groupBand(input({ group: g, retention: ret }));
  assert.deepEqual(b.size, { tone: 'warn', margin: { main: 'dans 2 h', sub: 'a', note: '' }, atRisk: 1 });
  assert.equal(groupBand(input()).size, null);
});

test('balance: the code, the span of the rates, the worst factor and the orphans', () => {
  const b = groupBand(input({ figures: figures({ orphans: 2 }) })).balance;
  assert.deepEqual(b, { tone: 'ok', code: 'balanced', min: 100, max: 120, worstX: 1.1, orphans: 2 });
  const bad = detail({ balance: { state: 'unbalanced', members: [{ id: 'a', partitions: 1, rate: 900 }, { id: 'b', partitions: 5, rate: 400 }], worst_x: 1.4 } });
  const u = groupBand(input({ group: bad })).balance;
  assert.deepEqual([u?.code, u?.tone, u?.min, u?.max, u?.worstX, u?.orphans], ['unbalanced', 'warn', 400, 900, 1.4, null]);
});

test('balance: idle warns, unmeasured keeps the partitions and says no span', () => {
  const idle = groupBand(input({ group: detail({ balance: { state: 'idle', idle: 1, members: [{ id: 'a', partitions: 3, rate: 5 }, { id: 'b', partitions: 0, rate: 0 }] } }) })).balance;
  assert.deepEqual([idle?.code, idle?.tone, idle?.min, idle?.max], ['idle', 'warn', 0, 5]);
  const un = groupBand(input({ group: detail({ balance: { state: 'unmeasured', members: [{ id: 'a', partitions: 3 }] } }) })).balance;
  assert.deepEqual([un?.code, un?.tone, un?.min, un?.max, un?.worstX], ['unmeasured', '', null, null, null]);
});

test('balance: manual assignment is not applicable, no balance is no tile, a single member spans itself', () => {
  const manual = groupBand(input({ group: detail({}, { coordination: 'manual' }) })).balance;
  assert.deepEqual([manual?.code, manual?.tone, manual?.min, manual?.worstX], ['not_applicable', '', null, null]);
  assert.equal(groupBand(input({ group: detail({ balance: undefined }) })).balance, null);
  const one = groupBand(input({ group: detail({ balance: { state: 'balanced', members: [{ id: 'a', partitions: 4, rate: 50 }] } }) })).balance;
  assert.deepEqual([one?.min, one?.max], [50, 50]);
});

test('identity: state, protocol, assignor, members and distinct machines, topics, partitions, coordinator, team', () => {
  assert.deepEqual(groupBand(input()).identity, {
    state: 'Stable', protocol: 'consumer', assignor: 'range', manual: false, members: 3, machines: 2, topics: 2, partitions: 12,
    coordinator: { id: 2, rack: 'r1', unreachable: false }, team: 'pay',
  });
});

test('identity: a group without member, a manual one, one with a single member, fields not served stay absent', () => {
  const empty = groupBand(input({ group: detail({ group: { name: 'g', state: 'Empty', members: null } }, { state: 'Empty', members: 0 }) })).identity;
  assert.deepEqual([empty.state, empty.members, empty.machines], ['Empty', 0, null]);
  const manual = groupBand(input({ group: detail({}, { coordination: 'manual' }) })).identity;
  assert.deepEqual([manual.manual, manual.members], [true, null]);
  const one = groupBand(input({ group: detail({ group: { name: 'g', state: 'Stable', members: [member('m1', 'h')] } }) })).identity;
  assert.deepEqual([one.members, one.machines], [1, 1]);
  const bare = groupBand(input({ group: detail({ roles: undefined }, { protocol_type: undefined, protocol: undefined, team: undefined, topics: null, partitions: undefined }) })).identity;
  assert.deepEqual([bare.protocol, bare.assignor, bare.team, bare.topics, bare.coordinator, bare.partitions], [null, null, null, null, null, 12]);
});

test('identity: the kind of group is its type (classic), before the protocol type Kafka tells', () => {
  assert.equal(groupBand(input({ group: detail({}, { type: 'classic' }) })).identity.protocol, 'classic');
});

test('spreadCells: per column, max over min of the known values; null under two values or with a least reader at 0', () => {
  assert.deepEqual(spreadCells([[10, 5, null, 0, 4], [20, null, 3, 8, 4], [40, 5, null, 2, null]]), [4, 1, null, null, 1]);
  assert.deepEqual(spreadCells([]), []);
});
