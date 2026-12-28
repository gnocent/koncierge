// Who reads the messages shown: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { groupsOf, boxesOf, readOf, cellsOf, waitingAt, worstOf } = await import('../src/pages/messages/read/readers.ts');

const NOW = 1_000_000;
const items = [{ partition: 0, offset: 10, timestamp: NOW - 400_000 }, { partition: 1, offset: 5, timestamp: NOW - 90_000 }];
const by = (groups: string[], commits: (number | null)[][]) => ({ at: NOW, groups, groups_total: groups.length, incomplete: false, positions: commits.map((c, partition) => ({ partition, commits: c })) });
const room = { top: 82, bottom: 600, width: 174 };

test('none, then two: the one that waits five minutes is red and stands under the one that read all', () => {
  assert.deepEqual(boxesOf(groupsOf(by([], [[], []]), items), room), []);
  const g = groupsOf(by(['done', 'late'], [[11, 10], [6, 6]]), items);
  assert.deepEqual(g.map((x) => [x.group, x.state, x.parts, x.at]), [['late', 'bad', [0], 0], ['done', 'done', [], null]]);
  assert.deepEqual(boxesOf(g, room).map((b) => b.kind === 'group' && b.group.group), ['done', 'late']);
});

test('one minute is amber, five minutes red, less is neither late nor done', () => {
  const at = (age: number) => groupsOf(by(['a'], [[0]]), [{ partition: 0, offset: 1, timestamp: NOW - age }])[0].state;
  assert.deepEqual([59_000, 60_000, 299_000, 300_000].map(at), ['fresh', 'warn', 'warn', 'bad']);
});

test('a group of which no position is known is not up to date', () => {
  const g = groupsOf(by(['a', 'b'], [[11, null], [6, null]]), items);
  assert.deepEqual(g.map((x) => [x.group, x.state]), [['b', 'unknown'], ['a', 'done']]);
});

test('forty groups: the late ones large, three at most, the others in squares that hold in the height', () => {
  const names = Array.from({ length: 40 }, (_, i) => `g${String(i).padStart(2, '0')}`);
  const g = groupsOf(by(names, [names.map((_, i) => (i < 5 ? 10 : 11)), names.map(() => 6)]), items);
  const boxes = boxesOf(g, room);
  assert.deepEqual(boxes.map((b) => b.kind), ['many', 'group', 'group', 'group', 'more']);
  assert.ok(boxes[0].kind === 'many' && boxes[0].groups.length + boxes[0].hidden === 35);
  assert.ok(boxes.at(-1)!.y + boxes.at(-1)!.h <= room.bottom);
});

test('a line says how many have read it: an unknown position leaves the total, and the worst that waits gives its colour', () => {
  const b = by(['a', 'late', 'mute'], [[11, 10, null], [6, 6, null]]);
  const g = groupsOf(b, items);
  assert.deepEqual(readOf(b, g, items[0]), { read: 1, of: 2, waiting: ['late'], unknown: 1, state: 'bad' });
  assert.deepEqual(readOf(b, g, items[1]), { read: 2, of: 2, waiting: [], unknown: 1, state: 'done' });
});

test('the boxes of a consumer group: one by partition of the topic, painted by the age of what waits', () => {
  const part = (partition: number, lag?: number, behind?: number | null) => ({ partition, groups: lag === undefined ? [] : [{ group: 'a', offset: 1, lag, behind, active: true }] });
  const c = cellsOf([part(0, 0, 0), part(1, 5, 30_000), part(2, 7, 60_000), part(3, 9, 300_000), part(4), part(5, 2, null)], 'a', NOW);
  assert.deepEqual(c.cells.map((x) => x.state), ['done', 'fresh', 'warn', 'bad', 'unknown', 'unknown']);
  assert.equal(c.unread, 23);
  assert.equal(c.since, NOW - 300_000);
  assert.deepEqual(cellsOf([part(0)], 'a', NOW), { cells: [{ partition: 0, state: 'unknown' }], unread: null, since: null });
});

test('« where it stands » is the position on the partition that waits the longest, not a message of the page', () => {
  const p = (partition: number, offset: number, lag: number, behind: number | null) => ({ partition, start: 0, end: 100, groups: [{ group: 'a', offset, lag, behind }] });
  const log = [p(0, 40, 60, 90_000), p(1, 10, 90, 600_000), p(2, 100, 0, 0)];
  assert.deepEqual(waitingAt(log, 'a'), { partition: 1, offset: 10 });
  assert.equal(waitingAt([log[2]], 'a'), null);
  assert.equal(waitingAt(log, 'nobody'), null);
  assert.equal(worstOf(cellsOf(log, 'a', NOW).cells), 'bad');
});

test('a consumer group that the log says late is not told recent by the messages shown', () => {
  const by = { at: 1_000_000, groups: ['slow'], positions: [{ partition: 0, commits: [5] }], groups_total: 1, incomplete: false };
  const shown = [{ partition: 0, offset: 9, timestamp: 999_000 }];
  const log = [0, 1].map((partition) => ({ partition, start: 0, end: 10, groups: [{ group: 'slow', offset: 5, lag: partition ? 0 : 5, behind: partition ? null : 3_600_000, active: true }] }));
  assert.equal(groupsOf(by, shown)[0].state, 'fresh');
  const [g] = groupsOf(by, shown, log as unknown as Parameters<typeof groupsOf>[2]);
  assert.deepEqual([g.state, g.unread, g.parts, g.of], ['bad', 5, [0], 2]);
});
