// The geometry of the life of a Streams application: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { StreamApp } from '../src/lib/api/ecosystem.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { life } = await import('../src/pages/stream/life.ts');

const NOW = 2_000_000_000_000;
const HOUR = 3_600_000;
const series = { from: NOW - 24 * HOUR, step: 300, lag: Array.from({ length: 288 }, () => 10), behind: Array.from({ length: 288 }, () => 0) };
const app = (steps: number, o: Partial<StreamApp> = {}) => ({
  at: NOW, now_ms: NOW, live: true, name: 'app',
  subtopologies: Array.from({ length: steps }, (_, index) => ({ index })),
  sources: [{ lag: 5, lag_known: true, behind_ms: 0 }],
  repartitions: Array.from({ length: steps - 1 }, (_, i) => ({ to: i + 1, lag: i, lag_known: true, behind_ms: i === steps - 2 ? 600_000 : 0 })),
  day: series, hours: null, lags: [], changes: [{ at: NOW - 2 * HOUR, lo: 0, appeared: [], disappeared: [] }],
  instances: { items: [{ id: 'a' }], before: { state: 'dropped', drop_to: NOW - HOUR } },
  presence: { from: NOW - 168 * HOUR, to: NOW, since: NOW - 168 * HOUR, instances: [{ id: 'a', host: 'h', spans: [{ from: NOW - 168 * HOUR, to: NOW }] }, { id: 'b', host: 'g', spans: [{ from: NOW - 168 * HOUR, to: NOW - HOUR }] }] }, ...o,
} as unknown as StreamApp);
const of = (steps: number, o: Partial<StreamApp> = {}, period: '24h' | '7d' = '24h') => life({ app: app(steps, o), period, width: 1300, past: false, offsetMin: 0 });

test('up to 4 steps no band by step; 5 steps, a band each', () => {
  assert.equal(of(4).steps.length, 0);
  const five = of(5);
  assert.deepEqual(five.steps.map((s) => s.index), [0, 1, 2, 3, 4]);
  assert.equal(five.more, 0);
  assert.equal(five.steps[4].behind_ms, 600_000);
  assert.equal(five.lag.h, 90);
  assert.equal(of(4).lag.h, 140);
});

test('40 steps: the worst 12, the others counted, and the height stays', () => {
  const forty = of(40);
  assert.equal(forty.steps.length, 12);
  assert.equal(forty.more, 28);
  assert.ok(forty.steps.some((s) => s.index === 39), 'the late one is kept');
  assert.equal(forty.height, of(60).height);
  for (const [a, b] of [[forty.lag.y + forty.lag.h, forty.steps[0].y], [forty.steps.at(-1)!.y + 16, forty.instances.y], [forty.instances.y + forty.instances.h, forty.foot]]) assert.ok(a <= b, `${a} <= ${b}`);
  assert.ok(of(5).height < forty.height);
});

test('instances: a line each, those gone first; many of them, one band', () => {
  assert.deepEqual(of(2).instances.seats.map((s) => [s.id, s.here]), [['b', false], ['a', true]]);
  const many = Array.from({ length: 40 }, (_, i) => ({ id: `i${i}`, host: '', spans: [{ from: NOW - 24 * HOUR, to: NOW }] }));
  const crowd = of(2, { presence: { from: NOW - 168 * HOUR, to: NOW, since: NOW - 168 * HOUR, instances: many } } as never).instances;
  assert.equal(crowd.seats.length, 0);
  assert.equal(crowd.crowd!.max, 40);
});

test('a history shorter than the period is folded at its head, events outside it are left out', () => {
  assert.equal(of(2).folded, null);
  const short = of(2, { history_start: NOW - 90 * 60_000 } as never, '7d');
  assert.equal(short.axis.x0, short.columns.a + 96);
  assert.deepEqual(short.events.map((e) => e.kind), ['leave']);
  assert.deepEqual(of(2).events.map((e) => e.kind), ['change', 'leave']);
});

test('nothing measured: no area, never a zero', () => {
  assert.equal(of(2, { day: null }).lag.area, null);
  assert.equal(of(5, { repartitions: [] }).steps[2].lag, null);
});

const topics = (n: number, o: object = {}) => Array.from({ length: n }, (_, i) => ({ topic: `app-${i}-changelog`, repartition: false, status: 'live', last_write: NOW, ...o }));

test('no internal topic: neither row nor fold', () => {
  const f = of(2, { lives: [], stores: [], repartitions: [] } as never);
  assert.deepEqual([f.topics, f.rest], [[], null]);
});

test('the topics that changed have a line each, appeared, abandoned, idle then silent; the others are folded', () => {
  const lives = [
    ...topics(1, { topic: 'quiet', status: 'silent', last_write: NOW - 30 * HOUR }),
    ...topics(1, { topic: 'stopped', status: 'idle', last_write: NOW - 3 * HOUR }),
    ...topics(1, { topic: 'left', status: 'abandoned', last_write: NOW - 5 * HOUR }),
    ...topics(1, { topic: 'born', appeared: NOW - 2 * HOUR }), ...topics(2),
  ];
  const f = of(2, { lives } as never);
  assert.deepEqual(f.topics.map((r) => [r.topic, r.said]), [['born', 'written'], ['left', 'abandoned'], ['stopped', 'idle'], ['quiet', 'silent']]);
  assert.deepEqual([f.rest?.n, f.rest?.moved, f.rest?.blank], [2, 0, false]);
  const [born, left, , quiet] = f.topics;
  assert.ok(born.bar!.x > f.axis.x0 && !born.off);
  assert.ok(left.off!.gone && left.off!.x < f.axis.x1);
  assert.equal(quiet.bar, null);
  assert.equal(quiet.off!.x, f.axis.x0);
  assert.ok(f.instances.y + f.instances.h <= born.y && f.rest!.y + 20 <= f.foot);
});

test('51 topics: 6 lines at most, the rest folded and told, all of them once unfolded', () => {
  const lives = [...topics(9, { status: 'idle', last_write: NOW - 3 * HOUR }), ...topics(42, { status: 'unknown' })];
  const f = of(2, { lives } as never);
  assert.equal(f.topics.length, 6);
  assert.deepEqual([f.rest?.n, f.rest?.moved, f.rest?.blank], [45, 3, true]);
  const all = life({ app: app(2, { lives } as never), period: '24h', width: 1300, past: false, offsetMin: 0, all: true });
  assert.equal(all.topics.length, 51);
  assert.equal(all.rest, null);
  assert.ok(all.height > f.height);
});

test('topics not read: one hatched row, never nothing', () => {
  const f = of(2, { lives: undefined, stores: [{}], repartitions: [{ to: 1 }] } as never);
  assert.deepEqual([f.topics.length, f.rest?.n, f.rest?.blank], [0, 2, true]);
});

test('a history shorter than the period: a topic there all along starts where the axis does', () => {
  const f = of(2, { history_start: NOW - 90 * 60_000, lives: topics(1, { status: 'idle', last_write: NOW - HOUR }) } as never, '7d');
  assert.equal(f.topics[0].bar!.x, f.axis.x0);
});

test('a topic alive with no known last write is not said written', () => {
  assert.equal(of(2, { lives: topics(1, { status: 'live', last_write: 0, appeared: NOW - 2 * HOUR }) } as never).topics[0].said, 'unknown');
});

test('a change of topology carries the internal topics that left it', () => {
  const changes = [{ at: NOW - 2 * HOUR, lo: 0, appeared: [], disappeared: ['app-a-changelog', 'app-b-changelog'] }];
  assert.deepEqual(of(2, { changes } as never).events.find((e) => e.kind === 'change')!.gone, ['app-a-changelog', 'app-b-changelog']);
  assert.equal(of(2).events.find((e) => e.kind === 'change')!.gone, undefined);
});
