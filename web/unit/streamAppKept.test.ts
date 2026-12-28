// The state a Streams application keeps: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { StreamApp } from '../src/lib/api/ecosystem.ts';
import { kept, seenRestores } from '../src/pages/stream/kept.ts';

/** `n` stores, three a step; the second one has one copy. */
const app = (n: number, o: Partial<StreamApp> = {}, seats = 3) => ({
  live: true, checks: [{ check: 'one_copy', topic: 'c1', gesture: true, copies: 3 }],
  stores: Array.from({ length: n }, (_, i) => ({ name: `s${i}`, changelog: `c${i}`, subtopology: Math.floor(i / 3), approx: false })),
  kept_state: { total: 1000, stores: Array.from({ length: n }, (_, i) => ({ changelog: `c${i}`, bytes: 100 + i, copies: i === 1 ? 1 : 3 })), by_instance: Array.from({ length: seats }, (_, i) => ({ id: `i${i}`, floor: 1, ceil: 100 * (i + 1) })) },
  instances: { known: true, items: Array.from({ length: seats }, (_, i) => ({ id: `i${i}`, host: `h${i}` })) }, estimates: [{ id: 'i0', known: true, min_ms: 1000, max_ms: 2000 }], ...o,
} as unknown as StreamApp);
const draw = (a: StreamApp, width = 1190) => kept({ app: a, width, height: 560 });

test('1 and 6 stores: a barrel a copy, the heaviest first, the missing copies outlined', () => {
  for (const n of [1, 6]) {
    const f = draw(app(n));
    assert.equal(f.big, true);
    assert.equal(f.stacks.length, n);
    assert.equal(f.tiles.length, 0);
  }
  const f = draw(app(6));
  assert.deepEqual(f.stacks.map((s) => s.name), ['s5', 's4', 's3', 's2', 's1', 's0']);
  assert.deepEqual(f.stacks[4].copiesAt.map((c) => c.missing), [true, true, false]);
  assert.equal(f.disks, (615 - 101) * 3 + 101);
});

test('7 and 90 stores: an area each, sliced by step, all inside the drawing', () => {
  for (const n of [7, 90]) {
    const f = draw(app(n));
    assert.equal(f.big, false);
    assert.equal(f.tiles.length, n);
    assert.ok(f.tiles.every((s) => s.x >= 14 && s.x + s.w <= f.width - 14 + 1 && s.y + s.h <= f.split));
    assert.deepEqual(f.groups.filter((g) => g.single.length).map((g) => [g.step, g.single]), [[0, ['s1']]]);
  }
});

test('a size or a number of copies not known is never zero', () => {
  const f = draw(app(2, { kept_state: { total: null, stores: [], by_instance: null } as never }));
  assert.deepEqual(f.stacks.map((s) => [s.bytes, s.copies, s.part, s.copiesAt.length]), [[null, null, null, 1], [null, null, null, 1]]);
  assert.deepEqual([f.total, f.disks, f.blind], [null, null, true]);
});

test('8 instances: four lines, the four others counted; a duration only where estimated and live', () => {
  const timed = { estimates: [{ id: 'i7', known: true, min_ms: 1000, max_ms: 2000 }] } as never;
  const f = draw(app(3, timed, 8));
  assert.deepEqual([f.seats.length, f.others, f.blind], [4, 4, false]);
  assert.deepEqual(f.seats.map((s) => !!s.time), [true, false, false, false]);
  assert.equal(draw(app(3, { live: false })).seats[0].time, null);
});

const copiesAt = (copies: number, checks: unknown[]) => draw(app(1, { checks, kept_state: { total: 1, stores: [{ changelog: 'c0', bytes: 1, copies }], by_instance: null } } as never)).stacks[0].copiesAt.map((c) => c.missing);

test('a copy is missing only on a store flagged one_copy, up to the number proposed; elsewhere a barrel a copy', () => {
  const flag = (copies?: number) => [{ check: 'one_copy', topic: 'c0', gesture: true, copies }];
  assert.deepEqual(copiesAt(2, []), [false, false]);
  assert.deepEqual(copiesAt(4, []), [false, false, false, false]);
  assert.deepEqual(copiesAt(1, flag(2)), [true, false]);
  assert.deepEqual(copiesAt(1, flag()), [false]);
});

test('10 instances: the four heaviest drawn, the most one of the others reads again, those not measured counted', () => {
  const f = draw(app(3, {}, 10));
  assert.deepEqual(f.seats.map((s) => s.id), ['i9', 'i8', 'i7', 'i6']);
  assert.deepEqual([f.others, f.othersMost, f.othersUnread], [6, 600, 0]);
  const part = draw(app(3, { kept_state: { total: 1000, stores: [], by_instance: [0, 1, 2, 3, 4].map((i) => ({ id: `i${i}`, floor: 1, ceil: 10 + i })) } as never }, 7));
  assert.deepEqual([part.others, part.othersMost, part.othersUnread], [3, null, 2]);
});

test('a restoration kept or open was measured: only the part is missing', () => {
  const of = (...v: string[]) => seenRestores(app(1, { restores: v.map((verdict) => ({ verdict })) } as never));
  assert.equal(of('small', 'kept', 'small'), 'part');
  assert.equal(of('open'), 'part');
  assert.equal(of('small', 'small'), 2);
  assert.equal(of(), 0);
  assert.equal(seenRestores(app(1, { live: false })), 'past');
  assert.equal(seenRestores(app(1)), 'unread');
});
