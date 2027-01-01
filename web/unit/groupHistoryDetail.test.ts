// What the right column of the History tab says of what is chosen: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GroupDetail } from '../src/lib/api/groups.ts';
import type { StoredEvent } from '../src/lib/api/alerts.ts';
import type { Move } from '../src/lib/groupStory.ts';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { cycleOf, zoomOf, movedOf, sameAsBefore, swing, until, commitRows, momentTicks, caughtOf, takenAfter, nextReading, afterUnreadOf, ZOOM_MEMBERS } = await import('../src/pages/group/history/detail.ts');
const { movesOf } = await import('../src/pages/group/history/pick.ts');
const { groupStory } = await import('../src/lib/groupStory.ts');

const move = (from: number, at: number, o: Partial<Move> = {}): Move => ({ at, from, exact: true, vague: false, joined: [], left: [], ...o });
const told = (...l: Move[]) => l.map((m, i) => ({ id: String(i), move: m, event: null }));
const actors = (n: number) => Array.from({ length: n }, (_, i) => ({ key: `c${i}`, name: `c${i}` }));

test('the last departure and its return, with the stable time before them', () => {
  const moves = told(move(0, 5, { joined: ['c2'] }), move(100, 103, { left: ['c2'] }), move(103, 106, { joined: ['c2'] }));
  const c = cycleOf(moves)!;
  assert.deepEqual([c.out.id, c.back.id], ['1', '2']);
  assert.equal(c.pad, (106 - 100) * 0.4);
  assert.equal(cycleOf(told(move(0, 5, { joined: ['c1'] }))), null);
  assert.equal(cycleOf(told(move(0, 1, { left: ['a'] }), move(2, 3, { joined: ['b'] }))), null);
});

test('the zoom: who is stopped, who is away, and the others that read between the two', () => {
  const c = cycleOf(told(move(100, 103, { left: ['c1'] }), move(160, 163, { joined: ['c1'] })))!;
  const z = zoomOf(c, actors(2));
  assert.deepEqual([z.from, z.to], [100, 163]);
  assert.deepEqual(z.rows[0], { name: 'c0', gone: false, reading: [[103, 160]], stopped: [[100, 103], [160, 163]], absent: [] });
  assert.deepEqual(z.rows[1], { name: 'c1', gone: true, reading: [], stopped: [[160, 163]], absent: [[100, 160]] });
  assert.deepEqual(z.phases.map((p) => p.s), [3, 3]);
});

test('past ten members, the one who left, then the others on one line', () => {
  const c = cycleOf(told(move(0, 3, { left: ['c4'] }), move(3, 6, { joined: ['c4'] })))!;
  const z = zoomOf(c, actors(ZOOM_MEMBERS + 2));
  assert.deepEqual(z.rows.map((r) => [r.name, r.others]), [['c4', undefined], ['', ZOOM_MEMBERS + 1]]);
});

test('the partitions that changed hands, by member', () => {
  const g = (o: Record<string, number[]>) => ({ group: { members: Object.entries(o).map(([id, ps]) => ({ id, assigned: { t: ps } })) } }) as unknown as GroupDetail;
  const m = movedOf(g({ a: [0, 1], b: [2] }), g({ a: [0], b: [2, 1] }))!;
  assert.equal(m.count, 1);
  assert.deepEqual(m.members, [{ id: 'a', lost: [{ topic: 't', partition: 1 }], gained: [] }, { id: 'b', lost: [], gained: [{ topic: 't', partition: 1 }] }]);
  assert.equal(movedOf(null, g({})), null);
});

test('before and at worst; nothing measured is null, and nothing after the date of the view', () => {
  const cells = [1, 1, 1, 1, 1, 1, 9, 4, 4, 4, 4, 4];
  assert.deepEqual(swing(cells, 3600, 3600, 'max'), { before: 1, worst: 9 });
  assert.equal(swing([null, ...cells.slice(1).map(() => null)], 3600, 3600, 'max'), null);
  assert.deepEqual(until(cells, 3600, 2400)!.slice(1, 4), [1, null, null]);
});

test('the commits by partition: the oldest first, ten, then the others', () => {
  const partitions = Array.from({ length: 12 }, (_, i) => ({ topic: 't', partition: i, offset: i, at: 100 - i }));
  const r = commitRows({ source: 'stream', stream: 'live', commits_total: 1, partitions_total: 30, partitions });
  assert.equal(r.rows[0].partition, 11);
  assert.deepEqual([r.rows.length, r.more], [10, 20]);
  assert.deepEqual(commitRows(null), { rows: [], more: 0 });
});

test('a moment: the machine at fault, the others held, and the departure of all', () => {
  const hours = (read: [number, number], produced: [number, number]) => ({ read, produced });
  const around = {
    at: 0,
    group: hours([10, 8], [10, 10]),
    machines: [{ host: 'a', ...hours([5, 2], [5, 5]) }, { host: 'b', ...hours([5, 6], [5, 5]) }],
    members: [{ id: '1', name: 'c1', host: 'a', ...hours([5, 2], [5, 5]) }],
    slowed: { who: 'machine' as const, host: 'a' },
    partial: false,
  };
  const t = momentTicks({ kind: 'began', around, near: 0, commits: [100, 101], steady: true });
  assert.deepEqual(t.map((v) => [v.kind, v.good]), [['commits', true], ['others', true], ['culprit', false]]);
  assert.deepEqual(t[2].kind === 'culprit' && [t[2].due, t[2].reads], [[5, 5], [{ id: '1', name: 'c1', values: [5, 2] }]]);
  const gone = momentTicks({ kind: 'gone', left: 3, around, near: 1, commits: [5, null], steady: false });
  assert.deepEqual(gone.map((v) => [v.kind, v.good]), [['members', false], ['commits', null], ['read', false], ['written', true]]);
});

test('a lag caught up: the worst age and the most messages of its own columns', () => {
  const model = { win: { from: 0, step: 10 }, total: { behindCells: [999, 50, 70, 5], lagCells: [999, 3, 8, 1] } } as unknown as Parameters<typeof caughtOf>[0];
  assert.deepEqual(caughtOf(model, { since: 10, until: 30, open: false }), { from: 10, to: 30, peak: 70, most: 8 });
});

test('15 minutes after the end of a rebalance, when the readings go so far', async () => {
  const { laterOf } = await import('../src/pages/group/history/detail.ts');
  assert.equal(laterOf([0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11]), 9);
  assert.equal(laterOf([0, 1, 2]), null);
  assert.equal(laterOf(null), null);
});

test('no partition moved: « the same as before » when someone left, the plain count otherwise', () => {
  assert.equal(sameAsBefore(0, true), true);
  assert.equal(sameAsBefore(0, false), false);
  assert.equal(sameAsBefore(3, true), false);
});

test('a reading taken before the end is not an after', () => {
  const g = (read_at?: number) => ({ at: 5000, read_at }) as unknown as GroupDetail;
  assert.equal(takenAfter(g(900), 1000), null);
  assert.equal(takenAfter(g(1000), 1000)?.read_at, 1000);
  assert.equal(takenAfter(g(1500), 1000)?.read_at, 1500);
  assert.equal(takenAfter(g(), 1000)?.at, 5000);
});

test('the next reading: one rhythm after the last, when that is still to come', () => {
  assert.equal(nextReading(1000, 30_000, 20_000), 31_000);
  assert.equal(nextReading(1000, 30_000, 31_000), null);
  assert.equal(nextReading(1000, 30_000, 50_000), null);
});

test('a reading that contradicts the rebalance is not an after', () => {
  // As Kafka names them: the client then a random part, so that the band of the story (`client`) is the identifier of no member.
  const id = (client: string, n: number) => `${client}-${String(n).padStart(32, '0')}`;
  const [a, b, c] = [id('billing', 1), id('billing', 2), id('audit', 3)];
  const g = (...ids: string[]) => ({ at: 5000, read_at: 2000, group: { members: ids.map((i) => ({ id: i, client_id: i.slice(0, -33), instance_id: '', client_host: '/10.0.0.1' })) } }) as unknown as GroupDetail;
  const event = (joined: string[], left: string[]) => ({ id: 7, type: 'group_rebalanced', ts_lo: 0, ts_hi: 1000, details: { joined, left } }) as unknown as StoredEvent;
  assert.equal(takenAfter(g(a, b), 1000, event([], [b])), null, 'a member that left is still there');
  assert.equal(takenAfter(g(a), 1000, event([c], [])), null, 'a member that joined is not there');
  assert.ok(takenAfter(g(a, c), 1000, event([c], [b])), 'who came is there, who went is not');
  assert.ok(takenAfter(g(a), 1000, event([], [])), 'nobody came or went: nothing contradicts');
  assert.ok(takenAfter(g(a), 1000, null), 'no event: only the date is judged');
  // A static member: the stream names it by its instance, which its identifier does not hold.
  const pod = (n: number) => ({ at: 5000, read_at: 2000, group: { members: [{ id: id('pod', n), client_id: 'pod', instance_id: `pod-${n}`, client_host: '/10.0.0.1' }] } }) as unknown as GroupDetail;
  assert.ok(takenAfter(pod(2), 1000, event(['pod-2'], [])), 'a static member that joined is there');
  assert.equal(takenAfter(pod(1), 1000, event(['pod-2'], [])), null, 'a static member that joined is not there');
  assert.equal(takenAfter(pod(2), 1000, event([], ['pod-2'])), null, 'a static member that left is still there');
  // Through the story, as the screen does: it says who came by band, and the reading still stands.
  const events = [event([c], [b])];
  const [first] = movesOf(groupStory({ members: g(a, c).group!.members, events, limit: 2000, since: 0, now: 60 }), events);
  assert.deepEqual(first.move.joined, ['audit']);
  assert.ok(takenAfter(g(a, c), 1000, first.event));
});

test('what is said while no reading after the end is there', () => {
  const base = { hasAfter: false, failed: false, loaded: true, dated: false, now: 100_000, endMs: 10_000, lastAt: 90_000, every: 30_000 };
  assert.equal(afterUnreadOf({ ...base, hasAfter: true }), null, 'an after is there');
  assert.equal(afterUnreadOf({ ...base, failed: true }), null, 'the request failed');
  assert.equal(afterUnreadOf({ ...base, loaded: false }), null, 'not loaded: a dash');
  assert.deepEqual(afterUnreadOf(base), { kind: 'next', at: 120_000 });
  assert.deepEqual(afterUnreadOf({ ...base, every: undefined }), { kind: 'soon' });
  assert.deepEqual(afterUnreadOf({ ...base, lastAt: 0 }), { kind: 'soon' }, 'the next is past');
  assert.deepEqual(afterUnreadOf({ ...base, dated: true }), { kind: 'missed' });
  assert.deepEqual(afterUnreadOf({ ...base, now: 10_000 + 1801_000 }), { kind: 'missed' }, 'thirty minutes gone');
  assert.deepEqual(afterUnreadOf({ ...base, now: 20_000, loaded: false }), { kind: 'next', at: 120_000 }, 'live, in the first 30 s, nothing asked yet');
  assert.equal(afterUnreadOf({ ...base, now: 20_000, dated: true, loaded: false }), null, 'dated, less than 30 s: a dash');
});
