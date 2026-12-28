import { test } from 'node:test';
import assert from 'node:assert/strict';
import type { BrokerVersions, Versions } from '../src/lib/api/operations.ts';
import { adviceOf, checks, climbFacts, halted, lanePaint, copiesOf, crowdFacts, finalizeCommand, gateFacts, paintOf, sameVersion, tableRows, versionsFacts } from '../src/pages/versions/facts.ts';

const span = (line: string, from = 100, to = 0, patch?: string) => ({ from, to, line, source: 'features', ...(patch ? { patch } : {}) });
const broker = (id: number, spans = [span('4.0')], stops: BrokerVersions['stops'] = []): BrokerVersions => ({ broker: id, host: `m${id > 2 ? 'b' : 'a'}`, rack: id > 2 ? 'r2' : 'r1', spans, stops });
const answer = (brokers: BrokerVersions[], more: Partial<Versions> = {}): Versions => ({ from: 0, to: 0, brokers, groups: null, ...more });

test('one version: the count, since when, and the machines by rack', () => {
  const f = versionsFacts(answer([broker(1, [span('3.9', 100, 500), span('4.0', 500)]), broker(3), broker(2)]), 1000);
  assert.deepEqual([f.kind, f.level, f.total, f.onVersion, f.version, f.since, f.atLeast], ['same', 'ok', 3, 3, '4.0', 500, false]);
  assert.deepEqual(f.racks.map((r) => [r.name, r.machines.map((m) => [m.name, m.brokers.map((b) => b.id)])]), [['r1', [['ma', [1, 2]]]], ['r2', [['mb', [3]]]]]);
});

test('since is « at least » when the latest run starts at the first reading', () => {
  const f = versionsFacts(answer([broker(1), broker(2, [span('4.0', 100, 300), span('4.0', 400)])]), 1000);
  assert.deepEqual([f.since, f.atLeast], [100, true]);
});

test('a broker stopped or never read is not counted on the version', () => {
  const f = versionsFacts(answer([broker(1), broker(2, []), broker(3, [span('4.0')], [{ from: 200, to: 0 }])]), 1000);
  assert.deepEqual([f.onVersion, f.down, f.unread, f.level], [1, [3], [2], 'warn']);
});

test('a climb, two versions or nothing read', () => {
  assert.equal(versionsFacts(answer([broker(1)], { climb: { state: 'to_finalize', to: '4.0', unit: 'broker' } }), 1000).kind, 'climb');
  assert.equal(versionsFacts(answer([broker(1), broker(2, [span('3.9')])]), 1000).kind, 'climb');
  assert.equal(versionsFacts(answer([broker(1, [])]), 1000).kind, 'unread');
  assert.equal(versionsFacts(answer([]), 1000).kind, 'empty');
});

test('nothing is ready while the quorum or the finalised level is not read', () => {
  const f = versionsFacts(answer([broker(1)], { finalized: { line: '4.0', level_name: '4.0-IV3' } }), 1000);
  const states = (c: Parameters<typeof checks>[1]) => checks(f, c);
  assert.equal(states({ under: 0, quorum: true }).ready, true);
  assert.equal(states({ under: 0, quorum: false }).ready, false);
  assert.equal(states({ under: 2, quorum: true }).copies, 'no');
  assert.equal(states({ quorum: true }).copies, 'unknown');
  assert.equal(checks(versionsFacts(answer([broker(1)]), 1000), { under: 0, quorum: true }).ready, false);
});

const climbing = (more: Partial<NonNullable<Versions['climb']>> = {}) =>
  answer([broker(1, [span('3.9', 100, 500), span('4.0', 500)], [{ from: 400, to: 500 }]), broker(2, [span('3.9')]), broker(3, [span('3.9')]), broker(4, [])], {
    climb: { state: 'going', from: '3.9', to: '4.0', since: 400, unit: 'broker', done: [{ broker: 1, version: '4.0' }], left: [{ broker: 2, version: '3.9' }, { broker: 3, version: '3.9' }], unread: [4], order: ['3', '2'], ...more },
  });

test('a climb: an unread version is neither old nor done, and the order is that of the server', () => {
  const f = climbFacts(climbing(), 1000)!;
  assert.deepEqual([f.done, f.left, f.unread, f.began], [1, 2, 1, 400]);
  assert.deepEqual(f.machines.flatMap((m) => m.lanes.map((l) => [l.id, l.state, l.order])), [[1, 'done', undefined], [2, 'left', 2], [3, 'left', 1], [4, 'unread', undefined]]);
  assert.equal(climbFacts(answer([]), 1000), null);
});

test('a broker stopped on the target is halted', () => {
  const f = climbFacts(climbing(), 1000)!;
  const lanes = f.machines.flatMap((m) => m.lanes);
  assert.equal(halted(lanes[0]!), false);
  assert.equal(halted({ stops: [{ from: 900, to: 0 }] }), true);
});

test('an end is given only when a usual duration exists', () => {
  const timed = climbFacts(climbing({ end: 5000, every_ms: 2000 }), 1000)!;
  assert.deepEqual([timed.end, timed.every, timed.machines.flatMap((m) => m.lanes)[2]!.plan], [5000, 2000, 1000]);
  const soonest = climbFacts(climbing({ end: 5000, every_ms: 2000, earliest: true }), 1000)!;
  assert.deepEqual([soonest.end, soonest.every, soonest.machines.flatMap((m) => m.lanes)[2]!.plan], [undefined, undefined, undefined]);
});

test('paint of a version in a climb', () => {
  assert.deepEqual(['4.0.1', '3.9.1', '4.0.0', '3.8.1', '4.1'].map((v) => paintOf(v, '4.0.1', '3.9.1')), ['done', 'old', 'mid', 'odd', 'odd']);
  assert.equal(paintOf('4.0', '4.0.1', '3.9'), 'done');
});

test('the copies of the next one: the other racks whole, its own only where it shares', () => {
  const next = { unit: '3', brokers: [3], ready: { verdict: 'yes' as const, reasons: null, quorum: 'kept', counts: {} }, others: [{ broker: 1, copies: 4, late: 1 }] };
  const c = copiesOf(climbFacts(climbing({ next }), 1000)!);
  assert.deepEqual(c.racks.map((r) => [r.rack, r.copies, r.rows.map((x) => [x.id, x.copies, x.late])]), [['r1', 4, [[1, 4, 1], [2, 0, 0]]]]);
});

const nexts = [{ line: '4.0', url: 'u', brings: [{ id: 'consumer_protocol', url: 'u' }, { id: 'transactions_v2', url: 'u' }] }, { line: '4.1', url: 'u', brings: [{ id: 'share_groups_preview', url: 'u' }] }];
const final39 = { line: '3.9', level_name: '3.9-IV0' };

test('the finalised version keeps closed what the target line opens, until every broker is there', () => {
  const g = gateFacts({ ...climbing(), finalized: final39, nexts }, 1000);
  assert.deepEqual([g.mode, g.target, g.below, g.marks, g.cards], ['closed', '4.0', 3, [true, false, false, false], ['consumer_protocol', 'transactions_v2']]);
});

test('every broker there: finalising would open; finalised there: done; not read: said', () => {
  const all = answer([broker(1), broker(2)], { climb: { state: 'to_finalize', to: '4.0.1', unit: 'broker' }, finalized: { ...final39, can: '4.0' }, opens: [{ id: 'transactions_v2', url: 'u' }] });
  const open = gateFacts(all, 1000);
  assert.deepEqual([open.mode, open.target, open.below, open.cards], ['open', '4.0', 0, ['transactions_v2']]);
  assert.equal(gateFacts(answer([broker(1)], { finalized: { line: '4.0', level_name: '4.0-IV3' } }), 1000).mode, 'done');
  assert.equal(gateFacts(answer([broker(1)]), 1000).mode, 'unread');
});

test('the command to finalise: by release on 4.x, by metadata before', () => {
  assert.equal(finalizeCommand('4.0'), 'kafka-features.sh --bootstrap-server … upgrade --release-version 4.0');
  assert.equal(finalizeCommand('3.9'), 'kafka-features.sh --bootstrap-server … upgrade --metadata 3.9');
});

test('a line a broker: its version and since when, its stops, and where it stands in the climb', () => {
  const rows = tableRows(climbing({ end: 5000, every_ms: 2000 }), 1000);
  assert.deepEqual(rows.map((r) => [r.broker, r.state, r.version, r.since, r.stops.length, r.climb, r.order, r.plan]), [
    [1, 'version', '4.0', 500, 1, 'done', undefined, undefined],
    [2, 'version', '3.9', 100, 0, 'left', 2, 3000],
    [3, 'version', '3.9', 100, 0, 'left', 1, 1000],
    [4, 'unread', '', null, 0, 'unread', undefined, undefined],
  ]);
  const down = tableRows(answer([broker(1, [span('4.0')], [{ from: 200, to: 0 }])]), 1000)[0]!;
  assert.deepEqual([down.state, down.version, down.since, down.climb], ['down', '', 200, undefined]);
});

test('a crowd: a line a machine by rack, the count of each version, and the copies gathered by machine', () => {
  const f = climbFacts(climbing({ end: 5000, every_ms: 2000 }), 1000)!;
  const c = crowdFacts(f);
  assert.equal(c.racks.flatMap((r) => r.machines).length, f.machines.length);
  assert.equal(c.versions.reduce((s, v) => s + v.n, 0), 3);
  assert.ok(c.racks.flatMap((r) => r.machines).some((m) => m.paints.includes('unread')));
  const one = copiesOf(f);
  const by = copiesOf(f, true);
  assert.deepEqual(by.racks.map((r) => r.copies), one.racks.map((r) => r.copies));
  assert.ok(by.racks.every((r) => r.rows.every((x) => x.name) && new Set(r.rows.map((x) => x.name)).size === r.rows.length));
});

const near = (more: Partial<NonNullable<Versions['climb']>>, brokers: BrokerVersions[], extra: Partial<Versions> = {}) =>
  answer(brokers, { climb: { state: 'going', from: '3.9', to: '4.0', since: 400, unit: 'broker', ...more }, ...extra });

test('a next one nobody can judge waits, and is said unsure', () => {
  const next = { unit: '2', brokers: [2], ready: { verdict: 'unknown' as const, reasons: ['capture_old'], quorum: 'unknown', counts: {} } };
  const f = climbFacts(climbing({ next }), 1000)!;
  assert.deepEqual([f.wait, f.unsure], [true, true]);
});

test('a broker stopped after its climb is not done, keeps the gate closed and is counted apart', () => {
  const brokers = [broker(1), broker(2, [span('4.0')], [{ from: 800, to: 0 }]), broker(3, [])];
  const v = near({ done: [{ broker: 1, version: '4.0' }], down: [2], unread: [3] }, brokers, { finalized: final39 });
  const f = climbFacts(v, 1000)!;
  assert.deepEqual([f.done, f.down, f.machines.flatMap((m) => m.lanes.map((l) => l.state))], [1, [2], ['done', 'done', 'unread']]);
  assert.deepEqual(crowdFacts(f).versions.map((x) => [x.v, x.n]), [['4.0', 1]]);
  const g = gateFacts(v, 1000);
  assert.deepEqual([g.mode, g.below, g.down, g.unread], ['closed', 2, 1, 1]);
});

test('versions are compared on the numbers both give', () => {
  assert.equal(paintOf('4.0.1', '4.0', '3.9'), 'done');
  assert.deepEqual([sameVersion('3.9.2', '3.9'), sameVersion('3.9.2', '3.9.1')], [true, false]);
});

test('the start of a climb: the declaration, else at least the first reading; an older open stop is not its start', () => {
  const brokers = [broker(1), broker(2, [span('3.9')], [{ from: 50, to: 0 }])];
  const declared = climbFacts(near({ declared: { id: 1, by: 'p', at: 400, unit: 'broker' } }, brokers), 1000)!;
  assert.deepEqual([declared.began, declared.atLeast], [400, false]);
  const seen = climbFacts(near({}, brokers), 1000)!;
  assert.deepEqual([seen.began, seen.atLeast], [400, false]);
  const first = climbFacts(near({}, brokers, { mixed_at_least: true }), 1000)!;
  assert.deepEqual([first.began, first.atLeast], [400, true]);
});

const calm = { past: false, blind: false, finalized: false, held: false };

test('the next one already stopped is to be restarted, not « not known whether it can stop »', () => {
  const next = { brokers: [3], unit: '3', ready: { verdict: 'unknown', counts: {} } } as unknown as NonNullable<NonNullable<Versions['climb']>['next']>;
  const v = climbing({ next, down: [3] });
  const c = climbFacts(v, 1000)!;
  assert.deepEqual(c.nextDown, [3]);
  assert.equal(adviceOf(c, calm), 'nextDown');
  assert.equal(adviceOf(climbFacts(climbing({ next }), 1000)!, calm), 'unsure');
});

test('an old reading, a past date or a finalized cluster call for no act taken from them', () => {
  const c = climbFacts(climbing({ state: 'to_finalize' }), 1000)!;
  assert.equal(adviceOf(c, calm), 'finalize');
  assert.equal(adviceOf(c, { ...calm, blind: true }), 'blind');
  assert.equal(adviceOf(c, { ...calm, past: true, held: true }), 'none');
  assert.equal(adviceOf(c, { ...calm, held: true }), 'held');
  assert.equal(adviceOf(c, { ...calm, finalized: true }), 'none');
  const stopped = climbFacts(climbing({ down: [1] }), 1000)!;
  assert.equal(adviceOf(stopped, { ...calm, held: true, finalized: true }), 'down');
});

test('a stopped broker is not painted as done, whatever version it last ran', () => {
  const to = { to: '4.0.1', from: '3.9.1' };
  assert.equal(lanePaint({ stops: [] }, '4.0.1', to), 'done');
  assert.equal(lanePaint({ stops: [{ from: 900, to: 0 }] }, '4.0.1', to), 'old');
});
