// Unit tests of what the History tab tells: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { StoredEvent } from '../src/lib/api/alerts.ts';
import type { GroupMember, LagByRow, LagGridBy } from '../src/lib/api/groups.ts';
import { around, groupStory } from '../src/lib/groupStory.ts';
import { en, fr } from '../src/lib/i18n/groupHistory.ts';

const SINCE = 1_000_000;
const NOW = SINCE + 3600;
const uuid = (n: number) => n.toString(16).padStart(32, '0');
const member = (id: string, client: string, host: string, over: Partial<GroupMember> = {}): GroupMember => ({ id, client_id: client, client_host: host, ...over });

let next = 0;
const event = (type: string, at: number, details: Record<string, unknown>, lo = 0): StoredEvent => ({ id: ++next, ts_lo: lo * 1000, ts_hi: at * 1000, type, severity: 'info', subject: 'g', details });
const turn = (at: number, joined: string[], left: string[], ms: number | null = 3000) => event('group_rebalanced', at, { joined, left, ...(ms === null ? {} : { duration_ms: ms }) });
const tell = (members: GroupMember[], events: StoredEvent[], limit = 2000) => groupStory({ members, events, limit, since: SINCE, now: NOW });

test('no member, no event, no arrival: nothing fails', () => {
  const s = tell([], []);
  assert.deepEqual([s.moves, s.bands, s.stops, s.departures, s.arrivals, s.mover, s.stoppedMs, s.atLeast], [[], [], [], 0, 0, null, 0, false]);
  const only = tell([], [turn(SINCE + 100, [], [`gone-${uuid(1)}`])]);
  assert.deepEqual(only.bands.map((b) => [b.key, b.members, b.spans]), [['gone', 0, [[SINCE, SINCE + 97]]]]);
  assert.equal(only.mover?.every, undefined);
});

test('a member that leaves and comes back every 12 minutes: one band by client_id, its cadence', () => {
  const stable = member(`b-${uuid(100)}`, 'b', 'h2');
  const events: StoredEvent[] = [];
  let id = `a-${uuid(1)}`;
  for (let i = 0; i < 4; i++) {
    const t = SINCE + 100 + i * 720;
    events.push(turn(t + 3, [], [id]));
    id = `a-${uuid(i + 2)}`;
    events.push(turn(t + 63, [id], []));
  }
  const s = tell([member(id, 'a', 'h1'), stable], [...events].reverse());
  assert.deepEqual([s.departures, s.arrivals, s.moves.length, s.stoppedMs], [4, 4, 8, 24_000]);
  assert.deepEqual([s.mover?.key, s.mover?.departures, s.mover?.every], ['a', 4, 720]);
  const [a, b] = s.bands;
  assert.deepEqual([a.key, a.hosts, a.members, a.spans.length], ['a', ['h1'], 1, 5]);
  assert.deepEqual([a.spans[0], a.spans[1], a.spans[4]], [[SINCE, SINCE + 100], [SINCE + 160, SINCE + 820], [SINCE + 2320, NOW]]);
  assert.deepEqual([b.key, b.spans], ['b', [[SINCE, NOW]]]);
});

test('an uneven cadence is not said', () => {
  const s = tell([], [100, 800, 2500].map((t) => turn(SINCE + t, [], [`a-${uuid(t)}`])));
  assert.equal(s.mover?.every, undefined);
});

test('a static member is grouped by its instance, two members of one client_id by machine', () => {
  const st = member(`inst-1-${uuid(1)}`, 'app', 'h1', { instance_id: 'inst-1' });
  const two = [member(`w-${uuid(2)}`, 'w', 'h1'), member(`w-${uuid(3)}`, 'w', 'h1'), member(`w-${uuid(4)}`, 'w', 'h2')];
  const s = tell([st, ...two], [turn(SINCE + 100, [st.id], [`inst-1-${uuid(9)}`])]);
  assert.deepEqual(s.bands.map((b) => [b.key, b.hosts, b.members]), [['inst-1', ['h1'], 1], ['w', ['h1'], 2], ['w', ['h2'], 1]]);
  assert.deepEqual(s.bands[0].spans, [[SINCE, NOW]]);
  // A member gone cannot be put on a machine: the members of its client_id are then one band.
  const gone = tell(two, [turn(SINCE + 100, [], [`w-${uuid(9)}`])]);
  assert.deepEqual(gone.bands.map((b) => [b.key, b.hosts, b.members]), [['w', ['h1', 'h2'], 3]]);
});

test('arrivals seen between two captures: a span, said vague past one minute; a baseline is no move', () => {
  const s = tell([], [
    event('group_members_changed', SINCE + 500, { joined: ['x'], left: [] }, SINCE + 440),
    event('group_members_changed', SINCE + 900, { joined: ['y'], left: [] }, SINCE + 839),
    event('group_rebalanced', SINCE + 50, { joined: ['z'], left: [], baseline: true }),
    event('group_state_changed', SINCE + 60, { from: 'a', to: 'b' }),
  ]);
  assert.deepEqual(s.moves.map((m) => [m.exact, m.lo, m.vague, m.durationMs]), [[false, SINCE + 440, false, undefined], [false, SINCE + 839, true, undefined]]);
});

test('a full page of events: at least, and nothing known before its oldest', () => {
  const s = tell([member(`a-${uuid(1)}`, 'a', 'h')], [turn(SINCE + 900, [], []), turn(SINCE + 1800, [], [])], 2);
  assert.equal(s.atLeast, true);
  assert.equal(s.since, SINCE + 900);
  assert.deepEqual(s.bands[0].spans, [[SINCE + 900, NOW]]);
});

test('rebalances that follow each other are one stop', () => {
  const s = tell([], [turn(SINCE + 100, [], []), turn(SINCE + 103, [], []), turn(SINCE + 500, [], [], null)]);
  assert.deepEqual(s.stops, [[SINCE + 97, SINCE + 103]]);
  assert.equal(s.stoppedMs, 6000);
});

// Columns of 15 min; the moment is in column 4: the hour before is columns 0 to 3, the hour after 5 to 8.
const cells = (before: number, after: number) => [before, before, before, before, 999, after, after, after, after];
const row = (key: string, host: string, before: number, after: number): LagByRow => ({ key, host, client_id: key, read: cells(before, after), produced: cells(100, 100), behind: [], lag: [], partitions: 1, late: 0, now: null });
const grid = (rows: LagByRow[]): LagGridBy => ({ from: SINCE, step: 900, rows }) as unknown as LagGridBy;
const AT = SINCE + 4 * 900 + 10;

test('who slowed: the group, a machine, one member of a machine, nobody', () => {
  const all = around(grid([row('a', 'h1', 100, 50), row('b', 'h2', 100, 52)]), AT);
  assert.deepEqual(all.slowed, { who: 'group' });
  assert.deepEqual([all.group.read, all.group.produced], [[200, 102], [200, 200]]);
  const host = around(grid([row('a', 'h1', 100, 40), row('b', 'h1', 100, 50), row('c', 'h2', 100, 100)]), AT);
  assert.deepEqual(host.slowed, { who: 'machine', host: 'h1' });
  assert.deepEqual(host.machines.map((m) => [m.host, m.read]), [['h1', [200, 90]], ['h2', [100, 100]]]);
  const one = around(grid([row('a', 'h1', 100, 10), row('b', 'h1', 100, 100), row('c', 'h2', 100, 100)]), AT);
  assert.deepEqual(one.slowed, { who: 'member', host: 'h1', member: 'a' });
  assert.deepEqual(one.members[0].read, [100, 10]);
  assert.deepEqual(around(grid([row('a', 'h1', 100, 99), row('b', 'h2', 100, 101)]), AT).slowed, { who: 'nobody' });
});

test('nothing measured, no member, only unheld partitions: unknown, never a zero', () => {
  assert.deepEqual(around(grid([]), AT).slowed, { who: 'unknown' });
  assert.deepEqual(around(grid([]), AT).group.read, [null, null]);
  const unheld = around(grid([{ ...row('', 'h', 1, 1), host: undefined }]), AT);
  assert.equal(unheld.members.length, 0);
  const holes = around(grid([{ ...row('a', 'h1', 100, 50), read: [null, null, null, null, null, 50, 50, 50, 50] }]), AT);
  assert.deepEqual([holes.machines[0].read, holes.slowed], [[null, 50], { who: 'unknown' }]);
});

test('every verdict has its sentence in both languages', () => {
  const keys = ['group', 'machine', 'member', 'nobody', 'unknown'];
  for (const c of [fr, en] as Record<string, string>[]) assert.deepEqual(Object.keys(c).sort(), keys.map((k) => `ghistory.slowed.${k}`).sort());
});
