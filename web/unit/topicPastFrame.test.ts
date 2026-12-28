// The geometry of the History tab of a topic: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Change, ConfigChanged, LeadersMoved, PastFacts } from '../src/pages/topic/past/facts.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { pastFrame, pastAt, leadersBand, aroundBand, aroundWords, troubles } = await import('../src/pages/topic/past/frame.ts');
const { groupPills, placePills } = await import('../src/lib/frieze.ts');
const { fr } = await import('../src/lib/i18n/topicPast.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const HOUR = 3600;
const facts = (over: Partial<PastFacts> = {}, cols = 96, step = 900) => ({
  from: 0, to: cols * step, step, period: cols * step, partitions: 6, born: null, changes: [], holes: [], near: [], read: null,
  made: Array.from({ length: cols }, () => 10), size: Array.from({ length: cols }, () => 100), ...over,
}) as PastFacts;
const config = (at: number): ConfigChanged => ({ kind: 'config', key: `c${at}`, at, since: at, setting: 'retention.ms', from: '604800000', to: '86400000' });
const leaders = (at: number, until: number | null, ids: number[], shrunk = ids): LeadersMoved => ({
  kind: 'leaders', key: `l${at}`, at, since: at, until, broker: 5, moved: ids.map((id) => ({ id, from: 5, to: 1 })), shrunk,
  spans: [...ids.map((id) => ({ id, left: true, from: at, to: until })), ...shrunk.map((id) => ({ id, left: false, from: at, to: until }))],
});
const box = (f: PastFacts, h = 120) => ({ x: (ms: number) => 192 + (ms / (f.to * 1000)) * 900, a: 192, b: 1092, y: 100, h });

test('five changes close together: the labels hold on the first line without covering each other', () => {
  const changes: Change[] = [0, 1, 2, 3, 4].map((i) => config(80_000 + i * 1500));
  const f = facts({ changes });
  const { pills, from, end } = pastFrame(f, words);
  assert.equal(pills.length, 5);
  assert.equal(pills[0].words, 'rétention : 7 j → 1 j');
  assert.equal(pills[0].short, 'rétention');
  const x = (ms: number) => 192 + ((ms - from) / (end - from)) * 900;
  const groups = groupPills(pills.map((p) => x(p.from))).map((g) => ({ px: x(pills[g[0]].from), words: pills[g[0]].words, short: pills[g[0]].short }));
  const places = placePills(groups, 186, 1098);
  places.forEach((p, i) => {
    assert.ok(p.x >= 186 && p.x + p.w <= 1098.1, JSON.stringify(p));
    if (i) assert.ok(places[i - 1].x + places[i - 1].w <= p.x + 0.1, JSON.stringify(places));
  });
});

test('15 days: one column per step, instants in milliseconds, the values of the column of an instant', () => {
  const made = Array.from({ length: 180 }, (_, i) => i);
  const f = facts({ made, read: made.map((v) => v * 2) }, 180, 2 * HOUR);
  const frame = pastFrame(f, words);
  assert.deepEqual([frame.from, frame.end, frame.n], [0, 15 * 86400 * 1000, 180]);
  assert.deepEqual(pastAt(f, 5 * HOUR), { col: 2, hole: false, made: 2, read: 4, size: 100, left: 0, out: 0 });
  assert.equal(pastAt(f, f.to).col, 179);
  assert.equal(pastAt(f, -1).col, 0);
});

test('a hole: said on the drawing, and nothing is measured inside it', () => {
  const f = facts({ holes: [{ from: 10 * HOUR, to: 12 * HOUR }] });
  const [hatch, label] = pastFrame(f, words).holes;
  assert.deepEqual(hatch, { from: 36_000_000, to: 43_200_000 });
  assert.equal(label.words, 'pas de relevé');
  assert.ok(label.from === label.to && label.to < hatch.from, 'a narrow hole: its words beside it');
  assert.deepEqual(pastAt(f, 11 * HOUR), { col: 44, hole: true, made: null, read: null, size: null, left: null, out: null });
  assert.equal(pastAt(f, 13 * HOUR).made, 10);
});

test('holes whose words would touch are one sentence, each still hatched', () => {
  const f = facts({ holes: [{ from: 10 * HOUR, to: 10.2 * HOUR }, { from: 10.4 * HOUR, to: 10.6 * HOUR }] });
  const { holes } = pastFrame(f, words);
  assert.deepEqual(holes.map((h) => h.words), [undefined, undefined, '2 coupures sans relevé']);
  // A third whose words would stand just beside those of the first two is told with them.
  const three = pastFrame(facts({ holes: [{ from: 10 * HOUR, to: 10.2 * HOUR }, { from: 10.4 * HOUR, to: 10.6 * HOUR }, { from: 15.2 * HOUR, to: 15.4 * HOUR }] }), words);
  assert.deepEqual(three.holes.slice(3).map((h) => h.words), ['3 coupures sans relevé']);
});

test('500 partitions: a line for each when few moved, else how many at once', () => {
  const few = facts({ partitions: 500, changes: [leaders(9000, 18000, [7, 3], [7, 3, 9])] });
  const rows = leadersBand(few, box(few));
  assert.equal(rows.kind, 'rows');
  if (rows.kind !== 'rows') return;
  assert.deepEqual(rows.rows.map((r) => [r.id, r.spans[0].level]), [[3, 'bad'], [7, 'bad'], [9, 'warn']]);
  assert.ok(rows.rows.at(-1)!.y + rows.rows.at(-1)!.h <= 220);
  assert.deepEqual([pastAt(few, 10_000).left, pastAt(few, 10_000).out, pastAt(few, 20_000).left], [2, 3, 0]);

  const all = Array.from({ length: 500 }, (_, i) => i);
  const many = facts({ partitions: 500, changes: [leaders(9000, null, all.slice(0, 100), all.slice(0, 400))] });
  const bars = leadersBand(many, box(many));
  assert.equal(bars.kind, 'bars');
  if (bars.kind !== 'bars') return;
  assert.equal(bars.max, 500);
  // Not back: up to the end of the period.
  assert.equal(bars.bars.length, 86);
  assert.deepEqual([bars.bars[0].left, bars.bars[0].out], [100, 400]);
  assert.ok(Math.abs(bars.bars[0].outH / bars.bars[0].leftH - 4) < 0.01 && bars.bars[0].outH < 120);
});

test('brokers that restart in turn: each column counts the partitions of its own time, not all those of the change', () => {
  const ids = Array.from({ length: 24 }, (_, i) => i);
  const inTurn: LeadersMoved = {
    ...leaders(9000, null, ids),
    spans: ids.flatMap((id) => {
      const from = 9000 + 900 * Math.floor(id / 8);
      return [{ id, left: false, from, to: from + 300 }, { id, left: true, from, to: id < 12 ? null : from + 600 }];
    }),
  };
  const f = facts({ partitions: 24, changes: [inTurn] });
  assert.deepEqual([9000, 9900, 10_800, 11_700].map((at) => [pastAt(f, at).left, pastAt(f, at).out]), [[8, 8], [16, 8], [20, 8], [12, 0]]);
  const bars = leadersBand(f, box(f));
  assert.deepEqual(bars.kind === 'bars' && bars.bars.slice(0, 4).map((b) => [b.left, b.out]), [[8, 8], [16, 8], [20, 8], [12, 0]]);
  // One colour at a time: without its leader first, else short of a copy.
  assert.deepEqual(troubles(f, 13), [{ from: 9900, to: 10_500, level: 'bad' }]);
  const late = facts({ changes: [{ ...leaders(9000, null, [1]), spans: [{ id: 1, left: true, from: 9000, to: 9300 }, { id: 1, left: false, from: 9000, to: 9900 }] }] });
  assert.deepEqual(troubles(late, 1), [{ from: 9000, to: 9300, level: 'bad' }, { from: 9300, to: 9900, level: 'warn' }]);
});

test('no leader moved: the replicas moved are marked, from the birth of the topic', () => {
  const f = facts({ born: HOUR, changes: [{ kind: 'replicas', key: 'r', at: 7200, since: 7000, until: 7200, count: 2 }] });
  assert.deepEqual(leadersBand(f, box(f)), { kind: 'calm', x: 229.5, replicas: [{ key: 'r', x: 267, count: 2 }] });
});

test('around: the consumer groups on a line, the brokers on the other, a short one still seen', () => {
  const near = [
    { kind: 'group', name: 'g', type: 'lag', from: 0, to: 1 },
    { kind: 'broker', name: '5', type: 'broker_down', from: 43_200, to: null },
  ];
  const [groups, others] = aroundBand(facts({ near }), box(facts()));
  assert.deepEqual(groups.map((s) => [s.name, s.x, s.w]), [['g', 192, 8]]);
  assert.deepEqual(others.map((s) => [s.name, s.x, s.w]), [['5', 642, 450]]);
});

test('around: the gestures and the operations have a third line, only when there are some', () => {
  const near = [
    { kind: 'group', name: 'g', type: 'group_rebalanced', from: 0, to: 0 },
    { kind: 'group', name: 'g', type: 'action.offsets.reset', from: 21_600, to: 21_600, deed: 'gesture', by: 'ops' },
    { kind: 'topic', name: 't', type: 'rolling restart', from: 43_200, to: null, deed: 'operation' },
  ];
  const lines = aroundBand(facts({ near }), box(facts()));
  assert.deepEqual(lines.map((l) => l.map((s) => s.name)), [['g'], [], ['g', 't']]);
  assert.equal(lines[2][0].w, 8);
  assert.equal(aroundBand(facts({ near: near.slice(0, 1) }), box(facts())).length, 2);
});

test('words that go before a mark settle even when a width taken off then added back is not the same number', () => {
  // 802.4 - 214.34127156944982 + 214.34127156944982 is a hair above 802.4: the words met their own mark again and again, and the page froze.
  const x = 802.4, w = 214.34127156944982;
  assert.ok(x - w + w > x);
  const [one] = aroundWords([{ kind: 'group', name: 'g', from: 1, to: 2, x, w: 20 } as never], [w], 940);
  assert.equal(one.end, true);
  assert.ok(one.free && one.x < x);
});

test('words beside a mark stand clear of the marks that touch it', () => {
  const span = (x: number, w: number) => ({ x, w }) as never;
  const [early, late] = aroundWords([span(893, 12), span(901, 22)], [120, 120], 940);
  assert.deepEqual([late.x, late.end, late.free], [885, true, true]);
  assert.equal(early.free, false);
  const [alone] = aroundWords([span(100, 10)], [120], 940);
  assert.deepEqual([alone.x, alone.end], [118, false]);
  // Marks side by side: only the first has room before it, and the words of the last are not read there.
  const row = aroundWords([span(300, 12), span(314, 12), span(328, 12), span(342, 500)], [120, 120, 120, 120], 940);
  assert.deepEqual(row.map((r) => r.free), [true, false, false, true]);
  assert.deepEqual([row[0].x, row[0].end], [292, true]);
  // Nothing is written over the names of the bands.
  assert.equal(aroundWords([span(250, 12), span(290, 12)], [120, 120], 940, 192)[0].free, false);
  const [wide] = aroundWords([span(500, 400)], [120], 940);
  assert.deepEqual([wide.x, wide.inside], [508, true]);
});

test('the card of an annotation is built at a click, not one for each of the period', async () => {
  const { readFileSync } = await import('node:fs');
  const src = readFileSync(new URL('../src/pages/topic/past/Past.svelte', import.meta.url), 'utf8');
  assert.match(src, /\{#if noteOpen\(n\.ref!\)\}\s*<AnnotationCard/);
});

test('what a consumer group went through is not an alert: neutral, a gesture is a point, an operation a span', async () => {
  const { aroundTone } = await import('../src/pages/topic/past/frame.ts');
  assert.equal(aroundTone({ kind: 'group', alert: true }), 'alert');
  assert.equal(aroundTone({ kind: 'group' }), 'calm');
  assert.equal(aroundTone({ kind: 'topic', deed: 'gesture' }), 'gesture');
  assert.equal(aroundTone({ kind: 'topic', deed: 'operation' }), 'span');
});
