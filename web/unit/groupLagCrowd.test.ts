// Unit tests of the drawing of the Lag tab of a large consumer group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { GroupDetail, GroupMember, LagGridAll, LagLine, LagSums, Position } from '../src/lib/api/groups.ts';
import type { AxisCode } from '../src/lib/groupLagChain.ts';
import { groupModel } from '../src/lib/groupModel.ts';
import { crowdAt, lagCrowd, type CrowdFrame, type CrowdWords } from '../src/pages/group/lag/crowd.ts';

const range = (n: number) => Array.from({ length: n }, (_, i) => i);
const FROM = 1_000_000;
const COLS = 96;
const AT = (FROM + COLS * 900) * 1000;
const fill = (v: number | null) => range(COLS).map(() => v);

interface Case { machines: number; members: number; topics: number; partitions: number; brokers: number; racks: number; late: (machine: number) => boolean }

function group(c: Case) {
  const members: GroupMember[] = range(c.members).map((i) => ({ id: `m${i}`, client_id: `app-${i}`, client_host: `10.0.0.${i % c.machines}`, rack: `r${(i % c.machines) % c.racks}` }));
  const name = (i: number) => `cdc.family${i % Math.min(30, c.topics)}.topic_${i}`;
  const positions: Position[] = range(c.partitions).map((i) => {
    const m = c.members ? i % Math.max(1, c.members) : undefined;
    const late = c.late(m === undefined ? 0 : m % c.machines);
    return { topic: name(i % c.topics), partition: Math.floor(i / c.topics), member: m === undefined ? undefined : `m${m}`, leader: (i % c.brokers) + 1, commit: 10, end: 20, lag: late ? 5000 : 10, rate: 5, produced: 6, behind: late ? 400_000 : 0 };
  });
  const by: LagGridAll['lines']['by'] = c.topics === 1 ? 'partition' : c.topics <= 8 ? 'topic' : 'family';
  const keyOf = (p: Position) => (by === 'partition' ? String(p.partition) : by === 'topic' ? p.topic : p.topic.split('.').slice(0, 2).join('.'));
  const held = new Map<string, Position[]>();
  for (const p of positions) held.set(keyOf(p), [...(held.get(keyOf(p)) ?? []), p]);
  const sums = (l: Position[]): LagSums => {
    const late = l.filter((p) => p.behind).length;
    return { partitions: l.length, late, lag: fill(late ? 5000 : 10), behind: fill(late ? 400 : 0), produced: fill(6 * l.length), read: fill(5 * l.length), now: l.reduce((a, p) => a + (p.lag ?? 0), 0) };
  };
  let rows: LagLine[] = [...held].map(([key, l]) => ({ key, ...sums(l) })).sort((a, b) => b.late - a.late);
  if (rows.length > 40) rows = [...rows.slice(0, 8), ...range(Math.ceil((rows.length - 8) / 8)).map((i) => {
    const l = rows.slice(8 + i * 8, 16 + i * 8);
    return { ...l[0], last: l.at(-1)!.key, count: l.length };
  })];
  const own = (of: (p: Position) => string | undefined) => {
    const m = new Map<string, Position[]>();
    for (const p of positions) if (of(p) !== undefined) m.set(of(p)!, [...(m.get(of(p)!) ?? []), p]);
    return [...m].map(([key, l]) => ({ key, ...sums(l) }));
  };
  const hostOf = (p: Position) => (p.member ? members[Number(p.member.slice(1))].client_host : undefined);
  const topics = [...new Set(positions.map((p) => p.topic))];
  const detail = {
    at: AT, summary: { name: 'g' }, group: { name: 'g', state: 'Stable', members }, positions, positions_total: positions.length,
    topics: topics.map((topic) => ({ topic, family: topic.split('.').slice(0, 2).join('.'), partitions: 1, lag: 0, rate: 0 })),
    brokers: range(c.brokers).map((i) => ({ id: i + 1, rack: `r${i % c.racks}`, partitions: 1 })),
  } as unknown as GroupDetail;
  const served: LagGridAll = {
    at: AT, live: true, group: 'g', by: 'all', from: FROM, step: 900, hours: COLS, partitions: positions.length, topics: topics.length, read: positions.length, measured: positions.length, complete: true,
    total: sums(positions), hosts: { rows: own(hostOf) }, members: { rows: own((p) => p.member) }, lines: { by, rows },
  };
  return { served, model: groupModel({ detail, grids: {}, served, at: AT }) };
}

const words: CrowdWords = {
  t: (k, v) => `${String(k).split('.').at(-1)} ${Object.values(v ?? {}).join(' ')}`.trim(),
  tn: (k, n) => `${n} ${String(k).split('.').at(-1)}`,
  span: (s) => `${s} s`,
  per: (v) => String(v ?? '–'),
  count: (v) => String(v ?? '–'),
  kilo: (v) => String(v ?? '–'),
  part: () => '50 %',
  hour: () => '12:00',
};
const measure = (s: string, size: number) => s.length * size * 0.55;
const draw = (g: ReturnType<typeof group>, axis: AxisCode, w: number, h: number) => lagCrowd({ ...g, axis, w, h, chosen: null, past: false, offsetMin: 0, began: FROM + 60 * 900, words, measure });

const span = (x: CrowdFrame['texts'][number]) => {
  const w = measure(x.s, x.size);
  const x0 = x.anchor === 'start' ? x.x : x.anchor === 'end' ? x.x - w : x.x - w / 2;
  return { x0, x1: x0 + w, y0: x.y - x.size * 0.75, y1: x.y + x.size * 0.2 };
};

function check(f: CrowdFrame, w: number, h: number, what: string) {
  const H = Math.max(f.minH, h);
  const inside = (x: number, y: number) => x >= -1 && x <= w + 1 && y >= -1 && y <= H + 1;
  for (const b of [...f.boxes, ...f.faults]) assert.ok(b.w >= 0 && b.h >= 0 && inside(b.x, b.y) && inside(b.x + b.w, b.y + b.h), `${what} box ${JSON.stringify(b)}`);
  for (const p of [...f.under, ...f.paths]) assert.ok(!/NaN|Infinity|[hv]-?\d[\d.]*[hv]-\d+\.?\d*v-/.test(p.d) && !/NaN|Infinity/.test(p.d), `${what} path`);
  const l = f.texts.map((x) => ({ s: x.s, ...span(x) }));
  for (const a of l) assert.ok(inside(a.x0, a.y0) && inside(a.x1, a.y1), `${what} text outside: ${a.s} ${a.x0} ${a.x1} ${a.y0} ${a.y1}`);
  l.forEach((a, i) => {
    for (const b of l.slice(i + 1)) assert.ok(!(a.x0 < b.x1 - 1 && b.x0 < a.x1 - 1 && a.y0 < b.y1 - 1 && b.y0 < a.y1 - 1), `${what} texts over each other: « ${a.s} » « ${b.s} » at ${a.x0} ${a.y0}`);
  });
  assert.ok(f.under.length + f.paths.length + f.boxes.length + f.pics.length + f.texts.length <= 700, `${what} too many elements`);
}

const one = (machine: number) => machine === 3;
const BASE: Case = { machines: 10, members: 50, topics: 2000, partitions: 3000, brokers: 12, racks: 3, late: one };
const CASES: Record<string, Case> = {
  lake: BASE,
  single: { ...BASE, machines: 50, topics: 1, partitions: 200 },
  idle: { ...BASE, machines: 2, topics: 1, partitions: 49, members: 50, late: () => false },
  calm: { ...BASE, late: () => false },
  nobody: { ...BASE, members: 0, late: () => true },
  wide: { ...BASE, machines: 50, members: 200, partitions: 5000, brokers: 200, racks: 9, late: () => true },
  eight: { ...BASE, machines: 1, members: 1, topics: 8, partitions: 64, brokers: 1, racks: 1 },
};
const AXES: AxisCode[] = ['host', 'member', 'client_rack', 'broker', 'broker_rack', 'subnet'];

test('every size and axis holds: nothing outside, nothing negative, no two texts over each other', () => {
  for (const [name, c] of Object.entries(CASES)) {
    const g = group(c);
    for (const [w, h] of [[900, 480], [1000, 560], [1340, 620], [1820, 820]])
      for (const axis of AXES) check(draw(g, axis, w, h), w, h, `${name} ${axis} ${w}x${h}`);
  }
});

test('what is late is named by family, the value at fault has its large box, the rest is one carpet', () => {
  const f = draw(group(BASE), 'host', 1340, 620);
  assert.equal(f.kind, 'family');
  assert.equal(f.guilty, true);
  assert.equal(f.faults.length, 1);
  assert.equal(f.faults[0].label, '10.0.0.3');
  assert.ok(f.texts.some((x) => x.s === '2700 calm'));
  assert.ok(f.texts.some((x) => x.s === '9 host'));
});

test('a single topic names its partitions; idle members are counted', () => {
  const f = draw(group(CASES.single), 'host', 1340, 620);
  assert.equal(f.kind, 'partition');
  assert.ok(f.hits.some((h) => h.choice?.kind === 'partition'));
  const idle = draw(group({ ...BASE, topics: 1, partitions: 49, members: 100 }), 'host', 1340, 620);
  assert.ok(idle.texts.some((x) => x.s === '51 idle'));
});

test('the object under a point is that of its row, then of its box', () => {
  const f = draw(group(BASE), 'host', 1340, 620);
  const first = f.hits[0];
  assert.equal(crowdAt(f, first.x0 + 5, (first.y0 + first.y1) / 2), 0);
  assert.deepEqual(first.choice?.kind, 'family');
  const fault = f.faults[0];
  assert.deepEqual(f.hits[crowdAt(f, fault.x + 5, fault.y + 5)].choice, { kind: 'host', key: '10.0.0.3' });
  assert.equal(crowdAt(f, 1, 1), -1);
});

test('time of the geometry on 3 000 partitions', () => {
  const g = group(BASE);
  const from = performance.now();
  draw(g, 'host', 1340, 620);
  console.log(`lagCrowd, 3 000 partitions: ${(performance.now() - from).toFixed(1)} ms`);
});
