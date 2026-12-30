// What the right column of the History tab says of what is chosen: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GroupDetail } from '../src/lib/api/groups.ts';
import type { Move } from '../src/lib/groupStory.ts';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { cycleOf, zoomOf, movedOf, sameAsBefore, swing, until, commitRows, momentTicks, caughtOf, ZOOM_MEMBERS } = await import('../src/pages/group/history/detail.ts');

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
