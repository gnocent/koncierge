// The facts that the History tab of a consumer group draws and says: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { StoredEvent } from '../src/lib/api/alerts.ts';
import type { ChronicleItem } from '../src/lib/api/chronicle.ts';
import type { GroupCommits, GroupDetail } from '../src/lib/api/groups.ts';
import type { GroupModel } from '../src/lib/groupModel.ts';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { commitHoles } = await import('../src/pages/group/history/marks.ts');
const { facts } = await import('../src/pages/group/history/facts.ts');

const NOW = 2_000_000;
const STEP = 900;
const COLS = 96;
const FROM = NOW - COLS * STEP;
const BEGAN = FROM + 60 * STEP;
const col = (i: number) => (i < 60 ? 0 : 1);

type M = { host: string; before: number; after: number };
function build(ms: M[], o: { summary?: object; late?: boolean; spellUntil?: number; rising?: number; events?: StoredEvent[]; chronicle?: ChronicleItem[]; curve?: { t: number; v: number }[] | null; commits?: GroupCommits | null; at?: number; restless?: boolean; limit?: number; spell?: boolean } = {}) {
  const cells = (f: (i: number) => number) => Array.from({ length: COLS }, (_, i) => f(i));
  const members = ms.map((m, i) => ({ id: `m${i}`, label: `app-${i}`, rows: [], client: `app-${i}`, host: m.host, readCells: cells((c) => (col(c) ? m.after : m.before)), producedCells: cells(() => 4) }));
  const machines = [...new Set(ms.map((m) => m.host))].map((host) => {
    const l = ms.filter((m) => m.host === host);
    return { host, rows: [], read: l.reduce((a, m) => a + m.after, 0), produced: 4 * l.length };
  });
  const late = o.late ?? false;
  const spell = o.spell === false || !late && o.spellUntil === undefined ? null : { since: BEGAN, open: false, ...(o.spellUntil !== undefined ? { until: o.spellUntil } : {}) };
  const model = {
    now: NOW, win: { from: FROM, step: STEP, cols: COLS }, since: FROM, members, machines, spell, restless: !!o.restless,
    total: { late: late ? 1 : 0, read: 1, produced: 2, readCells: cells((c) => (col(c) ? 1 : 4)), producedCells: cells(() => 4), behindCells: cells((c) => (spell && col(c) ? 600 : 0)), lagCells: cells(() => 0) },
    rows: [], brokers: [], topics: [],
  } as unknown as GroupModel;
  const group = {
    group: { members: ms.map((m, i) => ({ id: `m${i}`, client_id: `app-${i}`, client_host: m.host })) },
    summary: { ...(o.rising ? { catchup: { trend: 'rising', since: o.rising * 1000 } } : {}), ...o.summary },
    roles: { leader: { assign_ms: 300 } },
  } as unknown as GroupDetail;
  return facts({ model, group, events: o.events ?? [], limit: o.limit ?? 200, chronicle: o.chronicle ?? [], curve: o.curve ?? null, commits: o.commits ?? null, at: o.at });
}
const two = [{ host: 'a', before: 4, after: 4 }, { host: 'b', before: 4, after: 4 }];
const slow = [{ host: 'a', before: 4, after: 2 }, { host: 'b', before: 4, after: 4 }];
const series = (from: number, n: number, v = 10, step = 300) => Array.from({ length: n }, (_, i) => ({ t: from + i * step, v }));
const ev = (type: string, at: number, details: Record<string, unknown> = {}, id = at) => ({ id, ts_lo: 0, ts_hi: at * 1000, type, severity: 'info', subject: 'g', details }) as StoredEvent;
const item = (source: ChronicleItem['source'], at: number, o: Partial<ChronicleItem> = {}) => ({ source, ts: at * 1000, object: { kind: 'group', name: 'g' }, relation: 'self', key: `${source}${at}`, ...o }) as ChronicleItem;

test('commits: twice the points of 30 s, a slice goes to the next point, a hole stops it', () => {
  const points = [{ t: NOW - 1200, v: 10 }, { t: NOW - 900, v: 20 }, { t: NOW - 300, v: 30 }, { t: NOW - 100, v: 30 }];
  const c = build(two, { curve: points }).commits;
  assert.deepEqual(c.slices.map((s) => [s.from - NOW, s.to - NOW, s.v]), [[-1200, -900, 20], [-900, -600, 40], [-300, -100, 60], [-100, 0, 60]]);
  assert.deepEqual([c.most, c.now, c.steady, c.lateSince, c.why], [60, 60, false, null, null]);
});

test('commits: the last slice late says since when, and the last commit and rate of the server come first', () => {
  const c = build(two, { curve: series(NOW - 3000, 5), commits: { last_commit: (NOW - 7) * 1000, rate: 72, stream: 'live' } as GroupCommits }).commits;
  assert.deepEqual([c.lateSince, c.last, c.now, c.steady], [NOW - 3000 + 1200, NOW - 7, 72, true]);
});

test('commits: a series without a measure has its reason', () => {
  const why = (o: Parameters<typeof build>[1]) => build(two, o).commits.why;
  assert.equal(why({ curve: [] }), 'group.commits.why.noCurve');
  assert.equal(why({ curve: [], at: NOW * 1000 }), 'group.commits.why.past');
  assert.equal(why({ curve: [], commits: { stream: 'denied' } as GroupCommits }), 'group.commits.why.denied');
  assert.equal(why({ curve: null, commits: { stream: 'live', untracked: true } as GroupCommits }), 'group.commits.why.untracked');
  assert.equal(build(two, { curve: [] }).commits.now, null);
});

test('an alert of its own and an alert of a neighbour', () => {
  const f = build(two, { chronicle: [item('episode', BEGAN, { type: 'growing_lag', ts_lo: BEGAN * 1000, ongoing: true }), item('episode', BEGAN + 60, { type: 'rule_crossed:disk', relation: 'leader', object: { kind: 'broker', name: '2' }, ts_lo: (BEGAN - 60) * 1000 })] });
  assert.deepEqual(f.rung.map((r) => [r.type, r.since, r.until]), [['growing_lag', BEGAN, null]]);
  assert.deepEqual(f.near.map((r) => [r.name, r.since, r.until, r.on]), [['disk', BEGAN - 60, BEGAN + 60, { kind: 'broker', name: '2' }]]);
});

test('a gesture less than an hour before the beginning is the change; an older one is not, a state change never is', () => {
  const chronicle = [item('gesture', BEGAN - 240, { type: 'action.offsets', actor: 'zoe' }), item('gesture', BEGAN - 7200, { type: 'action.old' })];
  const f = build(slow, { late: true, chronicle, events: [ev('group_state_changed', BEGAN - 10), ev('offsets_removed', BEGAN - 30000)] });
  assert.deepEqual([f.moment?.change?.at, f.moment?.change?.by], [BEGAN - 240, 'zoe']);
  assert.deepEqual(f.done.map((d) => d.mark.type), ['offsets_removed', 'action.old', 'action.offsets']);
});

test('the lag begins: one machine slows down', () => {
  const m = build(slow, { late: true, curve: series(FROM, 288) }).moment!;
  assert.deepEqual([m.kind, m.at, m.around?.slowed, m.still, m.change, m.near], ['began', BEGAN, { who: 'machine', host: 'a' }, true, null, 0]);
  assert.deepEqual([m.commits, m.steady], [[20, 20], true]);
});

test('the lag begins: one member of a machine, or the whole group', () => {
  const one = build([{ host: 'a', before: 4, after: 1 }, { host: 'a', before: 4, after: 4 }, { host: 'b', before: 4, after: 4 }], { late: true }).moment!;
  assert.deepEqual(one.around?.slowed, { who: 'member', host: 'a', member: 'app-0' });
  const all = build([{ host: 'a', before: 4, after: 1 }, { host: 'b', before: 4, after: 1 }], { late: true }).moment!;
  assert.deepEqual([all.around?.slowed.who, all.still], ['group', true]);
});

test('the lag rises again', () => {
  const m = build(two, { late: true, rising: BEGAN + 3600 }).moment!;
  assert.deepEqual([m.kind, m.at], ['rises', BEGAN + 3600]);
});

test('no member left: the last departure, and the commits from five minutes after', () => {
  const left = BEGAN;
  const f = build([], { events: [ev('group_members_changed', left, { left: ['x-1', 'y-1'] })], curve: [...series(left - 3600, 12, 10), ...series(left + 300, 12, 0)] });
  assert.deepEqual([f.moment?.kind, f.moment?.at, f.moment?.left, f.moment?.steady], ['gone', left, 2, false]);
  assert.deepEqual(f.moment?.commits, [20, 0]);
  assert.deepEqual(f.moment?.around?.group.read, [4, 1]);
  assert.equal(build([]).moment, null);
});

test('unsettled without lag: no moment, and nothing at all', () => {
  const restless = build(two, { restless: true, events: [ev('group_rebalanced', BEGAN, { duration_ms: 48_000, left: ['app-0'] })] });
  assert.deepEqual([restless.restless, restless.moment, restless.caught, restless.story.moves.length], [true, null, null, 1]);
  const calm = build(two);
  assert.deepEqual([calm.restless, calm.moment, calm.caught, calm.rung, calm.done, calm.assignMs], [false, null, null, [], [], 300]);
});

test('a lag made up is told, and is no moment', () => {
  const f = build(two, { spellUntil: BEGAN + 1800 });
  assert.deepEqual([f.caught?.since, f.caught?.until, f.moment], [BEGAN, BEGAN + 1800, null]);
});

test('at a past date without commits, all is known since the start of the period; the stream gives a later start', () => {
  assert.equal(build(two, { at: NOW * 1000 }).since, FROM);
  assert.equal(build(two, { commits: { since: (FROM + 600) * 1000, stream: 'live' } as GroupCommits }).since, FROM + 600);
});

test('a full page of events: every count is a least', () => {
  const f = build(two, { limit: 1, events: [ev('group_rebalanced', BEGAN, { duration_ms: 1000 })] });
  assert.deepEqual([f.story.atLeast, f.since], [true, BEGAN]);
});

test('changes: the epochs that rose in the last hour, unless an event tells them; nothing at a past date', () => {
  const summary = (r: object) => ({ rebalances: { source: 'epoch', longest_ms: 0, count: 2, last: (NOW - 60) * 1000, ...r } });
  assert.deepEqual(build(two, { summary: summary({}) }).changes, { count: 2, from: NOW - 3600, last: NOW - 60, over: false });
  assert.equal(build(two, { summary: summary({ count: 0 }) }).changes, null);
  assert.equal(build(two, { summary: summary({ source: 'stream' }) }).changes, null);
  assert.equal(build(two, { summary: summary({}), at: NOW * 1000 }).changes, null);
  const events = [ev('group_members_changed', NOW - 600, { joined: ['app-2'], members: 2 })];
  assert.equal(build(two, { summary: summary({}), events }).changes, null);
  assert.equal(build(two, { summary: summary({ count: 120, over: true }), events }).changes?.count, 120);
});

test('commits: a point after the hour of the view is not told, a point read twice once: no two slices or holes start together', () => {
  const at = (t: number, v: number) => ({ t, v });
  const { slices } = build(two, { curve: [at(NOW - 900, 5), at(NOW - 900, 5), at(NOW - 600, 5), at(NOW, 1), at(NOW + 3000, 2), at(NOW + 6000, 3), at(NOW + 9000, 4)] }).commits;
  assert.deepEqual(slices.map((s) => s.from), [NOW - 900, NOW - 600]);
  assert.ok(slices.every((s) => s.to > s.from));
  const holes = commitHoles(slices);
  assert.equal(new Set(holes.map((h) => h.from)).size, holes.length);
});

test('a movement of clients before the first column read is still told; an older gesture is not', () => {
  const f = build(slow, { events: [ev('group_clients_changed', FROM - 100)], chronicle: [item('audit', FROM - 200, { type: 'action.old' } as Partial<ChronicleItem>)] });
  assert.deepEqual(f.done.map((d) => d.mark.type), ['group_clients_changed']);
});
