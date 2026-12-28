// The streams of a family: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { streams, thickness } from '../src/pages/families/streams.ts';
import { barOf } from '../src/pages/families/bar.ts';

const box = { x1: 500, b1: 300, y: 100, h: 120, named: 0 };
const reader = (group: string, rate: number, more: object = {}) => ({ group, rate, age_s: 0, ...more });
const many = (n: number) => Array.from({ length: n }, (_, i) => reader(`g${i}`, 10));

test('a strand is as thick as the share of the entry that its group reads, never invisible, never past the full', () => {
  assert.equal(thickness(100, 100, 54), 54);
  assert.equal(thickness(25, 100, 54), 13.5);
  assert.equal(thickness(500, 100, 54), 54);
  assert.equal(thickness(0.001, 100000, 54), 1.6);
  assert.equal(thickness(0, 100, 54), 0);
});

test('a family that is small has strands as full as a big one: no scale is shared', () => {
  const w = (rate: number) => streams({ rate, groups: 1, readers: [reader('g', rate)] }, box).strands[0].width;
  assert.equal(w(2), w(4500));
});

test('the bar has a floor for each topic up to six, a plain bar beyond, the red at the top for the topics late', () => {
  assert.deepEqual(barOf({ topics: 3, late: 1 }), { floors: 3, red: 1 / 3 });
  assert.deepEqual(barOf({ topics: 6, late: 0 }), { floors: 6, red: 0 });
  assert.deepEqual(barOf({ topics: 10, late: 1 }), { floors: 1, red: 0.1 });
  assert.deepEqual(barOf({ topics: 4, late: 1, states: { abandoned: 2 } }), { floors: 4, red: 0.5 });
  assert.equal(barOf({ topics: 2, late: 5 }).red, 1);
});

test('one strand per group, the late and the stopped said so', () => {
  const s = streams({ rate: 100, groups: 3, readers: [reader('late', 1, { age_s: 300 }), reader('fine', 100), reader('mute', 0)] }, box);
  assert.deepEqual(s.strands.map((q) => [q.reader.group, q.kind, q.late]), [['late', 'read', true], ['fine', 'read', false], ['mute', 'idle', false]]);
  assert.deepEqual(s.strands.map((q) => q.y), [147, 160, 173]);
  assert.ok(s.strands[0].width < s.strands[1].width);
  assert.deepEqual([s.rest, s.none, s.mark], [null, null, { x: 492, size: 10 }]);
});

test('a stopped group is drawn only when no group reads any more', () => {
  const stopped = reader('old', 0, { stopped: true });
  assert.deepEqual(streams({ rate: 1, groups: 2, readers: [stopped, reader('on', 1)] }, box).strands.map((q) => q.reader.group), ['on']);
  assert.equal(streams({ rate: 1, groups: 2, readers: [stopped, reader('on', 1)] }, box).rest, null);
  const alone = streams({ rate: 1, groups: 1, readers: [stopped] }, box);
  assert.deepEqual([alone.strands[0].kind, alone.strands[0].late], ['stopped', true]);
});

test('beyond six, five and the others counted; five and four when they are named', () => {
  const six = streams({ rate: 1, groups: 6, readers: many(6) }, box);
  assert.deepEqual([six.strands.length, six.rest], [6, null]);
  // The server names six of them at most.
  const more = streams({ rate: 1, groups: 14, readers: many(6) }, box);
  assert.deepEqual([more.strands.length, more.rest!.count], [5, 9]);
  const named = streams({ rate: 1, groups: 14, readers: many(6) }, { ...box, named: 100 });
  assert.deepEqual([named.strands.length, named.rest!.count, named.mark.x], [4, 10, 400]);
});

test('nobody reads: a stub and no strand; none to draw', () => {
  const s = streams({ rate: 0, groups: 0 }, box);
  assert.deepEqual([s.strands, s.rest], [[], null]);
  assert.deepEqual(s.none, { x0: 302, x1: 334, y: 160 });
});

test('the strands stay within the height of the box', () => {
  const s = streams({ rate: 10, groups: 40, readers: many(6) }, { ...box, h: 30 });
  for (const q of s.strands) assert.ok(q.y >= box.y && q.y <= box.y + 30);
  assert.ok(s.rest!.y <= box.y + 30);
});

test('a rate that is not measured is said so: never a group that reads nothing', () => {
  const s = streams({ rate: 10, groups: 2, readers: [{ group: 'blind' }, reader('on', 4)] }, box);
  assert.deepEqual(s.strands.map((q) => q.kind), ['unmeasured', 'read']);
  assert.ok(s.strands[0].width > 0);
});
