// The geometry of the drawing of a share group, day and reservoirs: `npm run test:unit`.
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
const { shareFrame, oldest } = await import('../src/pages/group/share/frame.ts');

const AT = 2_000_000;
const COLS = 96;
interface O { partitions?: number; members?: number; w?: number; h?: number; topics?: object[]; only?: number; lags?: number[] }
function setup(o: O = {}) {
  const n = o.partitions ?? 4;
  const all = Array.from({ length: n }, (_, i) => i);
  const members = Array.from({ length: o.members ?? 2 }, (_, i) => ({ id: `m${i}`, client_id: `app-${i}`, client_host: `10.0.0.${i}`, assigned: { jobs: i ? [i === 2 ? 7 : 0] : all } }));
  const positions = all.slice(0, o.only ?? n).map((p) => ({ topic: 'jobs', partition: p, lag: o.lags?.[p] ?? p * 1000, behind: p * 100_000, start_offset: 10 * p, end: 100 * p, produced: 5, leader: 1 }));
  const group = {
    at: AT * 1000, summary: { name: 'g', type: 'share' }, group: { name: 'g', state: 'Stable', members }, brokers: [{ id: 1, rack: 'a' }], roles: {},
    positions: o.topics ? [] : positions, positions_total: o.topics ? 0 : n, topics: o.topics,
  } as unknown as GroupDetail;
  const column = (v: number) => Array.from({ length: COLS }, () => v);
  const served = { live: true, from: AT - COLS * 900, step: 900, hours: COLS, total: { partitions: n, late: 0, lag: column(500), behind: column(120), produced: column(10), read: column(8), now: 500 }, hosts: { rows: [] }, members: { rows: [] } } as unknown as LagGridAll;
  const model = groupModel({ detail: group, grids: {}, served, at: AT * 1000 });
  return { model, frame: shareFrame({ model, group, w: o.w ?? 1100, h: o.h ?? 568, chosen: oldest(model), past: false, offsetMin: 0 }) };
}

test('the day: the three series and their scales, what is produced above, what waits under', () => {
  const { day } = setup().frame;
  assert.equal(day.lag.length, COLS);
  assert.ok(day.top < day.mid && day.mid < day.wait);
  assert.ok(Math.abs(day.rateK * 10 * 1.06 - 38) < 1e-9);
  assert.ok(Math.abs(day.lagK * 500 * 1.08 - 62) < 1e-9);
  // Late all along: it began before the period, no mark.
  assert.equal(day.mark, null);
});

test('the reservoirs: as high as what waits, coloured by age, the oldest chosen, lines down to the last reader', () => {
  const { model, frame } = setup();
  const now = frame.now!;
  assert.deepEqual(oldest(model), { kind: 'partition', key: 'jobs/3' });
  assert.deepEqual(now.tanks.map((t) => [t.partition, t.state, t.chosen, t.readers, t.start]), [[0, 'ok', false, [0, 1], 0], [1, 'warn', false, [0], 10], [2, 'warn', false, [0], 20], [3, 'bad', true, [0], 30]]);
  assert.equal(now.tanks[0].level, 0);
  assert.equal(now.tanks[3].level, now.th - 10);
  assert.equal(now.tanks[0].drop, now.members[1].y);
  assert.deepEqual(now.members.map((m) => m.reads), [4, 1]);
  assert.equal(now.empty, null);
});

test('no member: no line goes down, the empty box', () => {
  const now = setup({ members: 0 }).frame.now!;
  assert.ok(now.empty);
  assert.equal(now.tanks[1].drop, null);
});

test('too narrow a column or too thin a line: no reservoirs', () => {
  assert.equal(setup({ partitions: 40 }).frame.now, null);
  assert.equal(setup({ members: 20 }).frame.now, null);
});

test('a date long past: a reservoir a topic, from what the page serves by topic', () => {
  const { frame } = setup({ topics: [{ topic: 'jobs', partitions: 0, lag: 900, behind: 400_000 }, { topic: 'mails', partitions: 0, lag: 0 }] });
  assert.equal(frame.byTopic, true);
  assert.deepEqual(frame.now!.tanks.map((t) => [t.key, t.partition, t.lag, t.age, t.state]), [['jobs', null, 900, 400, 'bad'], ['mails', null, 0, null, 'ok']]);
});

test('a filtered part keeps the members that read what is shown', () => {
  const now = setup({ only: 4, partitions: 8, members: 3 }).frame.now!;
  assert.deepEqual(now.members.map((m) => m.id), ['m0', 'm1']);
  assert.equal(setup({ partitions: 4, members: 3 }).frame.now!.members.length, 3);
});
