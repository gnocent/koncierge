// The geometry of the drawing of a large share group, columns and lines: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GroupDetail, LagGridAll } from '../src/lib/api/groups.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { groupModel } = await import('../src/lib/groupModel.ts');
const { shareFrame } = await import('../src/pages/group/share/frame.ts');
const { shareCrowd } = await import('../src/pages/group/share/crowd.ts');

const AT = 2_000_000;
const COLS = 96;
interface O { topics?: number; per?: number; families?: number; members?: number; hosts?: number; h?: number; chosen?: { kind: 'partition' | 'topic'; key: string } }
function setup(o: O = {}) {
  const nt = o.topics ?? 3, per = o.per ?? 32, nm = o.members ?? 60, nh = o.hosts ?? 12;
  const topic = (i: number) => `mail.t${i}`;
  const positions = Array.from({ length: nt * per }, (_, i) => {
    const t = Math.floor(i / per), p = i % per;
    // The first topic is late, the more the higher the partition; the others are up to date.
    return { topic: topic(t), partition: p, lag: t ? 0 : (p + 1) * 10, behind: t ? 0 : (p + 1) * 60_000, start_offset: 0, end: 1000, produced: 5, leader: 1 };
  });
  const members = Array.from({ length: nm }, (_, i) => ({ id: `m${i}`, client_id: `app-${i}`, client_host: `10.0.${String(i % nh).padStart(3, '0')}.1`, rack: `r${i % 3}`, assigned: { [topic(i % nt)]: [i % per] } }));
  const topics = Array.from({ length: nt }, (_, t) => ({ topic: topic(t), partitions: per, lag: 0, family: o.families ? `f${t % o.families}` : undefined }));
  const group = {
    at: AT * 1000, summary: { name: 'g', type: 'share' }, group: { name: 'g', state: 'Stable', members }, brokers: [{ id: 1, rack: 'a' }], roles: {},
    positions, positions_total: positions.length, topics,
  } as unknown as GroupDetail;
  const column = (v: number) => Array.from({ length: COLS }, () => v);
  const served = { live: true, from: AT - COLS * 900, step: 900, hours: COLS, total: { partitions: positions.length, late: 0, lag: column(500), behind: column(120), produced: column(10), read: column(8), now: 500 }, hosts: { rows: [] }, members: { rows: [] } } as unknown as LagGridAll;
  const model = groupModel({ detail: group, grids: {}, served, at: AT * 1000 });
  const h = o.h ?? 720;
  const { day } = shareFrame({ model, group, w: 1100, h, chosen: null, past: false, offsetMin: 0 });
  return { day, crowd: shareCrowd({ model, group, day, h, chosen: o.chosen ?? null }) };
}

test('96 partitions: a column each, the late topic first and the worst first inside, a line a machine', () => {
  const { day, crowd } = setup({ chosen: { kind: 'partition', key: 'mail.t0/31' } });
  assert.equal(crowd.by, 'partition');
  assert.equal(crowd.columns.length, 96);
  assert.deepEqual(crowd.heads.map((h) => [h.name, h.late, h.partitions]), [['t0', 32, 32], ['t1', 0, 32], ['t2', 0, 32]]);
  assert.deepEqual([crowd.columns[0].key, crowd.columns[0].level, crowd.columns[0].state, crowd.columns[0].chosen], ['mail.t0/31', crowd.th, 'bad', true]);
  assert.ok(Math.abs(crowd.columns.at(-1)!.x + crowd.columns.at(-1)!.w - day.x1) < 1e-6);
  assert.equal(crowd.lineBy, 'host');
  assert.equal(crowd.lines.length, 12);
  assert.equal(crowd.lines.reduce((a, l) => a + l.members, 0), 60);
  // m0 reads mail.t0/0, the last column of its topic.
  assert.equal(crowd.lines[0].cells[31], 1);
});

test('400 partitions: a column a topic, what waits added, members counted once', () => {
  const { crowd } = setup({ topics: 4, per: 100, chosen: { kind: 'partition', key: 'mail.t0/7' } });
  assert.equal(crowd.by, 'topic');
  assert.deepEqual(crowd.columns.map((c) => [c.key, c.lag, c.late, c.partitions, c.chosen]), [['mail.t0', 50500, 100, 100, true], ['mail.t1', 0, 0, 100, false], ['mail.t2', 0, 0, 100, false], ['mail.t3', 0, 0, 100, false]]);
  assert.equal(crowd.heads.length, 0);
  assert.equal(crowd.lines.reduce((a, l) => a + l.cells[0], 0), 15);
});

test('2 000 partitions in 200 topics: a column a family, the late one first, the rest folded', () => {
  const { day, crowd } = setup({ topics: 200, per: 10, families: 50 });
  assert.equal(crowd.by, 'family');
  const room = Math.floor((day.x1 - day.x0) / 24);
  assert.equal(crowd.columns.length, room);
  assert.deepEqual([crowd.columns[0].key, crowd.columns[0].late, crowd.columns[0].partitions], ['f0', 10, 40]);
  assert.deepEqual([crowd.columns.at(-1)!.folded, crowd.columns.at(-1)!.late], [50 - room + 1, 0]);
});

test('more machines than lines of 14 px: a line a rack', () => {
  const { crowd } = setup({ hosts: 60 });
  assert.equal(crowd.lineBy, 'rack');
  assert.deepEqual(crowd.lines.map((l) => [l.key, l.members]), [['r0', 20], ['r1', 20], ['r2', 20]]);
});

test('a lag that is not dated is never « up to date » beside partitions that are', () => {
  const positions = Array.from({ length: 400 }, (_, p) => ({ topic: 'mail.t0', partition: p, lag: p === 1 ? 40_000 : 0, behind: p === 1 ? undefined : 0, start_offset: 0, end: 1000, produced: 5, leader: 1 }));
  const group = { at: AT * 1000, summary: { name: 'g', type: 'share' }, group: { name: 'g', members: [] }, brokers: [], roles: {}, positions, positions_total: 400, topics: [{ topic: 'mail.t0', partitions: 400, lag: 40_000 }] } as unknown as GroupDetail;
  const model = groupModel({ detail: group, grids: {}, at: AT * 1000 });
  const { day } = shareFrame({ model, group, w: 1100, h: 720, chosen: null, past: false, offsetMin: 0 });
  const crowd = shareCrowd({ model, group, day, h: 720, chosen: null });
  assert.deepEqual(Object.fromEntries(crowd.columns.map((c) => [c.key, [c.state, c.unknown]])), { 'mail.t0': ['unknown', 1] });
});
