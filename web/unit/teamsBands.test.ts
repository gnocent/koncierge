// The shape of the drawing of the teams: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { TeamGroupFact, TeamTopicFact } from '../src/lib/api/flow.ts';
import { FOOT, MIN_LINE, searched, shape, TOP, type Objects, type Shape } from '../src/pages/teams/bands.ts';

const topic = (name: string, team?: string): TeamTopicFact => ({ name, team, partitions: 3, rate: 1 });
const group = (name: string, team?: string, reads: string[] = [], late = false): TeamGroupFact => ({ name, team, late, age_s: late ? 100 : 0, level: 'ok', reads: reads.map((r) => ({ topic: r })) });
const teams = (n: number) => Array.from({ length: n }, (_, i) => `T${i}`);
const spread = (n: number, t: number): Objects => ({ teams: teams(t), topics: Array.from({ length: n }, (_, i) => topic(`t${i}`, `T${i % t}`)), groups: [] });

/** Every line is in the drawing, lines are at least 24 px apart, and each object of a band is named or counted. */
function sound(s: Shape, o: Objects) {
  assert.ok(s.form === 'bands');
  assert.ok(s.unit >= MIN_LINE);
  let end = TOP;
  for (const b of s.bands) {
    assert.ok(b.y >= end && b.y + b.h <= s.height - FOOT + 0.01, `band ${b.team} stays in`);
    end = b.y + b.h;
    for (const [col, all] of [[b.topics, o.topics], [b.groups, o.groups]] as const) {
      assert.equal(col.shown.length + col.rest.length, all.filter((x) => (x.team ?? '') === b.team).length, `nothing lost in ${b.team}`);
      for (const y of col.ys) assert.ok(y - MIN_LINE / 2 >= b.y && y + MIN_LINE / 2 <= b.y + b.h);
    }
  }
  return s;
}

test('one team, nine teams, and what nobody owns', () => {
  const one = spread(5, 1);
  assert.equal(sound(shape(one, 600), one).bands.length, 1);
  const nine: Objects = { ...spread(54, 9), groups: [group('g', undefined)] };
  const s = sound(shape(nine, 600), nine);
  assert.deepEqual([s.bands.length, s.bands.at(-1)!.team], [10, '']);
});

test('ten teams or 61 objects make tiles', () => {
  assert.equal(shape(spread(10, 10), 600).form, 'tiles');
  assert.equal(shape(spread(60, 3), 600).form, 'bands');
  assert.equal(shape(spread(61, 3), 600).form, 'tiles');
});

test('the longest band is folded first', () => {
  const o = spread(60, 1);
  const [b] = sound(shape(o, 500), o).bands;
  assert.ok(b.topics.rest.length > 0 && b.topics.shown.length > 10);
});

test('a team of 2000 topics and 400 groups opens with its three nearest', () => {
  const o: Objects = {
    teams: teams(12),
    topics: [...Array.from({ length: 2000 }, (_, i) => topic(`big${i}`, 'T0')), ...teams(12).slice(1).map((t) => topic(`of-${t}`, t))],
    groups: [...Array.from({ length: 400 }, (_, i) => group(`g${i}`, 'T0', ['of-T5'])), group('late', 'T7', ['big1999'], true), group('b', 'T3', ['big0']), group('c', 'T2', ['big0']), group('d', 'T1', ['big0'])],
  };
  const s = sound(shape(o, 600, 'T0'), o);
  assert.deepEqual(s.bands.map((b) => b.team), ['T0', 'T5', 'T7', 'T1']);
  assert.deepEqual([s.bands[0].topics.shown.length, s.bands[0].topics.rest.length, s.bands[0].groups.shown.length], [6, 1994, 6]);
  // The topic that another team reads comes first, and so does the late group.
  assert.equal(s.bands[0].topics.shown[0].name, 'big0');
  assert.equal(s.bands[2].groups.shown[0].name, 'late');
});

test('a card too low grows rather than let a line out', () => {
  const o = spread(27, 9);
  const s = sound(shape(o, 300), o);
  assert.ok(s.height > 300);
});

test('a search chooses the lines, not who reads: the whole cluster keeps the readers of another name', () => {
  const all: Objects = { teams: ['A', 'billing'], topics: [topic('orders', 'A')], groups: [group('billing', 'billing', ['orders'])] };
  assert.deepEqual(searched(all, 'orders').groups, []);
  assert.equal(all.groups.length, 1);
});

