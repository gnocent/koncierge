// The geometry of the History tab of a consumer group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { StoredEvent } from '../src/lib/api/alerts.ts';
import type { GroupDetail } from '../src/lib/api/groups.ts';
import type { GroupModel } from '../src/lib/groupModel.ts';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { facts } = await import('../src/pages/group/history/facts.ts');
const { historyFrame } = await import('../src/pages/group/history/frame.ts');
const { agePaint } = await import('../src/lib/groupDraw.ts');

const NOW = 2_000_000;
const range = (n: number) => Array.from({ length: n }, (_, i) => i);
const ev = (type: string, at: number, details: Record<string, unknown>) => ({ id: at, ts_lo: 0, ts_hi: at * 1000, type, severity: 'info', subject: 'g', details }) as StoredEvent;

interface Case { n?: number; late?: boolean; cols?: number; step?: number; events?: StoredEvent[]; gone?: boolean; cut?: boolean }
function build({ n = 4, late = false, cols = 96, step = 900, events = [], gone = false, cut = false }: Case = {}) {
  const from = NOW - cols * step, began = from + Math.floor(cols * 0.6) * step + 100;
  const cells = (f: (i: number) => number) => range(cols).map(f);
  const behind = cells((i) => (late && i >= Math.floor(cols * 0.6) ? 600 : 0));
  const members = (gone ? [] : range(n)).map((i) => ({
    id: `app-${i}`, client: `app-${i}`, label: `app-${i}`, host: `10.0.0.${i % 2}`, leads: i === 0, late: late ? 1 : 0,
    rows: [{ partition: i + n, topic: 't' }, { partition: i, topic: 't' }], behindCells: behind, readCells: cells(() => (late ? 1 : 4)), producedCells: cells(() => 4),
  }));
  const machines = [...new Set(members.map((m) => m.host))].map((host) => ({ host, members: members.filter((m) => m.host === host), rows: [], read: 1, produced: 4 }));
  const model = {
    now: NOW, win: { from, step, cols }, since: from, cut, members, machines, restless: false, rows: [], brokers: [], topics: [],
    spell: late ? { since: began, open: false } : null,
    total: { late: late ? 1 : 0, read: 1, produced: 4, readCells: cells(() => 1), producedCells: cells(() => 4), behindCells: behind, lagCells: cells(() => 0) },
  } as unknown as GroupModel;
  const group = { group: { members: members.map((m) => ({ id: m.id, client_id: m.client, client_host: m.host })) }, summary: {}, roles: {} } as unknown as GroupDetail;
  return { model, events, facts: facts({ model, group, events, limit: 200, chronicle: [], curve: null, commits: null, at: undefined }) };
}
const frame = (c: Case = {}, w = 1131, h = 568, shown?: Parameters<typeof historyFrame>[0]['shown']) => historyFrame({ ...build(c), w, h, shown });
/** One member leaves and comes back, `k` times, every `every` seconds. */
const trips = (k: number, every: number, last: number) => range(k).flatMap((i) => {
  const t = NOW - last - (k - 1 - i) * every;
  return [ev('group_rebalanced', t - 600, { left: ['app-1'], duration_ms: 3000, members: 3, generation: 2 * i + 1 }), ev('group_rebalanced', t, { joined: ['app-1'], duration_ms: 3000, members: 4, generation: 2 * i + 2 })];
});
const bands = (f: ReturnType<typeof frame>) => Object.entries(f.bands).filter(([, b]) => b).map(([k, b]) => ({ k, ...b! }));
/** The bands follow each other 25 px apart, from 40 to 28 px of the foot. */
const fills = (f: ReturnType<typeof frame>) => {
  const l = bands(f);
  assert.equal(l[0].y, 40);
  l.slice(1).forEach((b, i) => assert.ok(Math.abs(b.y - (l[i].y + l[i].h) - 25) < 0.01, b.k));
  assert.ok(Math.abs(l.at(-1)!.y + l.at(-1)!.h - (f.h - 28)) < 0.01);
  assert.ok(l.every((b) => b.h > 0), JSON.stringify(l));
};

test('the columns at the three widths, and the fold of what was not collected', () => {
  for (const w of [971, 1131, 1611]) {
    const f = frame({}, w);
    assert.deepEqual(f.cols, { t: 14, n: 158, a: 262, b: w - 205, v: w - 189, e: w - 14 });
    assert.equal(f.x(NOW), w - 205);
    assert.equal(f.x(0), 262);
    assert.ok(f.axis.hours.every((h) => h.x > 282 && h.x < w - 261));
  }
  assert.equal(frame({ cut: true }).cols.a, 358);
});

test('late with one machine slower: the lag takes what the commits leave, the colour changes at the minute it began', () => {
  const f = frame({ n: 8, late: true });
  fills(f);
  assert.equal(f.bands.move!.h, 30);
  assert.equal(f.bands.who!.h, Math.min(32, Math.max(18, 184 / 8)) * 8);
  assert.ok(Math.abs(f.bands.commit!.h / (f.bands.commit!.h + f.bands.lag!.h) - 0.44) < 0.001);
  assert.equal(f.lanes.length, 8);
  assert.deepEqual(f.lanes[0].held, [0, 8]);
  const began = f.model.spell!.since;
  assert.ok(f.lanes[0].colours.some((c) => c.x === f.x(began)));
  assert.ok(f.lanes[0].clip.every((c) => c.h <= f.lanes[0].t));
  assert.ok(f.lanes[0].clip.at(-1)!.h < f.lanes[0].t / 2);
});

test('120 rebalances: no hour beside them, the stops are 3 px at least, the age over the whole period', () => {
  const f = frame({ events: trips(60, 120, 30) });
  fills(f);
  assert.equal(f.moves.length, 120);
  assert.deepEqual(f.bursts, []);
  assert.ok(f.stops.every((s) => s.v - s.u >= 2.99 && s.v <= f.cols.b));
  assert.ok(f.moves.every((m) => m.w >= 4));
  const busy = f.lanes.find((l) => l.id === 'app-1')!;
  assert.equal(busy.departures, 60);
  assert.equal(busy.colours[0].x, f.cols.a);
  assert.ok(busy.colours.every((c) => c.paint === agePaint(0)));
});

test('three departures and returns: each burst has its hour and the time to the next', () => {
  const f = frame({ events: trips(3, 24_660, 8000) });
  assert.equal(f.bursts.length, 3);
  assert.deepEqual([f.bursts[0].next?.gap, f.bursts[2].next], [24_660, null]);
  const [out, back] = f.moves;
  assert.deepEqual([out.out, back.out, out.y, back.y + back.h], [true, false, f.bands.move!.y + f.bands.move!.h / 2, f.bands.move!.y + f.bands.move!.h / 2]);
  assert.deepEqual([out.generation, out.members], [1, 3]);
  const lane = f.lanes.find((l) => l.id === 'app-1')!;
  assert.equal(lane.present.length, 4);
  assert.equal(lane.gaps.length, 3);
  assert.ok(f.lanes[0].stopped.length >= 3);
});

test('a join seen between two captures is not exact, and stops nobody', () => {
  const f = frame({ events: [ev('group_members_changed', NOW - 3000, { joined: ['app-3'], to: 4 })] });
  assert.deepEqual(f.moves.map((m) => [m.exact, m.out, m.members]), [[false, false, 4]]);
  assert.deepEqual(f.stops, []);
});

test('nobody left: a ribbon for each who left until that minute, the lag has the rest', () => {
  const at = NOW - 20_000;
  const f = frame({ gone: true, events: [ev('group_rebalanced', at, { left: ['app-0', 'app-1'], duration_ms: 1000, members: 0 })] });
  fills(f);
  assert.deepEqual([f.bands.move!.h, f.bands.who!.h, f.bands.commit!.h], [64, 44, 66]);
  assert.deepEqual(f.gone!.ribbons.map((r) => r.name), ['app-0', 'app-1']);
  assert.equal(f.gone!.x, f.x(at));
  assert.equal(f.bursts.length, 0);
  const long = frame({ gone: true });
  assert.deepEqual([long.bands.move!.h, long.bands.who!.h, long.gone!.ribbons.length, long.gone!.x], [44, 44, 0, long.cols.a]);
});

test('past ten members, those of a machine share a row and the drawing still fits', () => {
  for (const n of [12, 40]) {
    const f = frame({ n, late: true });
    fills(f);
    assert.deepEqual([f.crowd!.rows.map((v) => v.of.length), f.lanes.length, f.h], [[n / 2, n / 2], 0, 568]);
  }
});

test('a period of one hour', () => {
  const f = frame({ cols: 12, step: 300 });
  fills(f);
  assert.ok(f.axis.hours.length >= 2);
});

test('a band put out takes no height; the lag always stays', () => {
  const all = frame({ late: true });
  for (const id of ['move', 'commit', 'alerts'] as const) {
    const f = frame({ late: true }, 1131, 568, id === 'alerts' ? { alerts: false, done: false } : { [id]: false });
    fills(f);
    assert.equal(f.bands[id === 'alerts' ? 'alert' : id], null);
    assert.ok(f.bands.lag!.h > all.bands.lag!.h);
  }
  const calm = frame({}, 1131, 568, { commit: false });
  fills(calm);
});

test('changes that are only counted: the last hour of the band, 8 px at least, and the room of a band that moves', () => {
  const c = (count: number, over: object = {}) => {
    const b = build(over);
    return historyFrame({ ...b, facts: { ...b.facts, changes: count ? { count, from: NOW - 3600, last: NOW - 60, over: true } : null }, w: 1131, h: 568 });
  };
  const day = c(120);
  assert.deepEqual([day.changes!.x + day.changes!.w, Math.round(day.changes!.w)], [day.cols.b, Math.round((day.cols.b - day.cols.a) / 24)]);
  assert.equal(c(2, { cols: 84, step: 7200 }).changes!.w, 8);
  assert.equal(c(0).changes, null);
  assert.ok(c(120, { late: true }).bands.move!.h > c(0, { late: true }).bands.move!.h);
  fills(day);
});

test('a member back for less than a pixel between two stops: no stop of a negative width', () => {
  // Every two minutes it leaves, and it is back at the end of the 48 s that the others take to share its partitions.
  const events = range(270).flatMap((i) => {
    const t = NOW - 60 - i * 120;
    return [ev('group_rebalanced', t - 48, { left: ['app-1'], duration_ms: 48_000, members: 3 }), ev('group_rebalanced', t, { joined: ['app-1'], duration_ms: 48_000, members: 4 })];
  });
  for (const w of [971, 1131]) {
    const f = historyFrame({ ...build({ events }), w, h: 568 });
    const widths = f.lanes.flatMap((l) => [...l.stopped, ...l.clip, ...l.colours].map((s) => s.w));
    assert.ok(widths.length > 100 && widths.every((v) => v >= 0), `${w}: ${widths.filter((v) => v < 0).length} of ${widths.length}`);
  }
});

test('a share group: the frame says it, and has no band of commits', () => {
  const f = historyFrame({ ...build(), w: 1131, h: 568, shown: { commit: false }, share: new Map([['app-0', [1, 0]]]) });
  assert.deepEqual([f.share, f.bands.commit], [true, null]);
  assert.deepEqual(f.lanes.find((l) => l.id === 'app-0')!.held, [0, 1]);
  assert.equal(frame().share, false);
});

const ringing = (i: number, type: string, until: number | null = NOW - 3000 + i) => ({ key: `a${i}`, name: type, type, since: NOW - 80_000 + i * 2000, until, on: null });
const rung = (rungs: ReturnType<typeof ringing>[], w = 1131, h = 568) => {
  const c = build({ n: 4, late: true });
  return historyFrame({ ...c, facts: { ...c.facts, rung: rungs }, w, h });
};

test('29 alerts of 3 rules: one line a rule, its episodes on it', () => {
  const f = rung(range(29).map((i) => ringing(i, `r${i % 3}`, i === 28 ? null : undefined)));
  assert.equal(f.told.length, 3);
  assert.deepEqual(f.told.map((l) => (l.kind === 'own' ? [l.rung.type, l.episodes!.length] : null)), [['r1', 10], ['r0', 10], ['r2', 9]]);
  assert.equal(new Set(f.told.map((l) => (l.kind === 'own' ? l.rung.key : ''))).size, 3);
  fills(f);
});

test('29 rules: the gravest five, then the others counted; the drawing is as high as its bands ask', () => {
  const rungs = range(29).map((i) => ringing(i, i === 2 ? 'stopped_with_lag' : `r${i}`, i === 0 ? null : undefined));
  const f = rung(rungs, 1131, 100);
  assert.deepEqual(f.told.map((l) => (l.kind === 'own' ? l.rung.type : l.kind === 'more' ? l.n : null)), ['r0', 'stopped_with_lag', 'r28', 'r27', 'r26', 24]);
  assert.equal(f.h, f.minH);
  assert.ok(f.minH > 420);
  fills(f);
  assert.ok(f.bands.commit!.h >= 30 && f.bands.lag!.h >= 40, JSON.stringify(f.bands));
});

test('one start of what is known: less than a column after the first one collected, it is said as that one', () => {
  const c = build({ cut: true });
  const at = (s: number) => historyFrame({ ...c, facts: { ...c.facts, since: c.model.since + s }, w: 1131, h: 568 });
  assert.equal(at(240).since, c.model.since);
  assert.equal(at(240).unknown, null);
  assert.equal(at(3600).since, c.model.since + 3600);
  assert.ok(at(3600).unknown !== null);
});
