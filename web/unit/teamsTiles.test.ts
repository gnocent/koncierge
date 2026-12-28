// The tiles of a crowd of teams: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { TeamGroupFact, TeamTopicFact } from '../src/lib/api/flow.ts';
import { tiles, upToDate } from '../src/pages/teams/tiles.ts';

const topic = (name: string, team: string) => ({ name, team: team || undefined, partitions: 1 }) as TeamTopicFact;
const group = (name: string, team: string, late = false) => ({ name, team: team || undefined, late, age_s: late ? 90 : 0, level: 'ok', reads: [] }) as TeamGroupFact;
const names = Array.from({ length: 60 }, (_, i) => `team-${i}`);

function crowd() {
  const topics: TeamTopicFact[] = [], groups: TeamGroupFact[] = [];
  names.forEach((n, i) => {
    for (let k = 0; k < 5 + i; k++) topics.push(topic(`${n}.t${k}`, n));
    groups.push(group(`${n}.g`, n, i === 3));
  });
  for (let k = 0; k < 146; k++) topics.push(topic(`orphan.${k}`, ''));
  return { teams: names, topics, groups };
}

const inside = (r: ReturnType<typeof tiles>) => {
  for (const t of r.tiles) {
    assert.ok(t.x >= 0 && t.y >= 0 && t.x + t.w <= 1000.001 && t.y + t.h <= 500.001, `tile ${t.team}`);
    t.squares.forEach((_, i) => {
      const sx = t.sx + (i % t.cols) * (r.z + 2), sy = t.sy + Math.floor(i / t.cols) * (r.z + 2);
      assert.ok(sx + r.z <= t.x + t.w + 0.001 && sy + r.z <= t.y + t.h + 0.001, `square ${i} of ${t.team}`);
    });
  }
};

test('a tile per team and one for nobody, a square per object, the late first', () => {
  const o = crowd(), r = tiles(o, 0, 0, 1000, 500);
  inside(r);
  assert.equal(r.tiles.length, 61);
  assert.equal(r.tiles.reduce((a, t) => a + t.squares.length, 0), o.topics.length + o.groups.length);
  const late = r.tiles.find((t) => t.team === 'team-3')!;
  assert.deepEqual([late.age, late.squares[0].kind], [90, 'late']);
  assert.ok(r.z >= 3);
});

test('a team of 2 000 topics and 400 consumer groups stays in its tile', () => {
  const o = crowd();
  for (let k = 0; k < 2000; k++) o.topics.push(topic(`big.${k}`, 'team-0'));
  for (let k = 0; k < 400; k++) o.groups.push(group(`big.g${k}`, 'team-0'));
  const r = tiles(o, 0, 0, 1000, 500);
  inside(r);
  const big = r.tiles.find((t) => t.team === 'team-0')!;
  assert.deepEqual([big.topics, big.groups], [2005, 401]);
});

test('a lag not read is not up to date', () => {
  assert.equal(upToDate({ channels: ['mail'], lag_unknown: 3 }), false);
  assert.equal(upToDate({ channels: ['mail'] }), true);
});

