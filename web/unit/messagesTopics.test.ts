// The choice of a topic: which cards are offered, and when the families take over. `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

// The modules of the application import without an extension.
registerHooks({
  resolve: (specifier, context, next) => {
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { byFamilies, columns, ready, recentTitle, step, surfaces } = await import('../src/pages/messages/topics.ts');

const topics = (n: number) => Array.from({ length: n }, (_, i) => ({ name: `t${String(i).padStart(3, '0')}`, rate: i }));
const names = (l: { name: string }[]) => l.map((t) => t.name);
const offered = (r: ReturnType<typeof ready<{ name: string; rate?: number }>>) => [...r.lately, ...r.critical, ...r.busiest];
const offer = (all: { name: string; rate?: number }[], recent: string[], critical: { name: string }[] = [], cols = 4) =>
  ready(recent, new Map(all.filter((t) => recent.includes(t.name)).map((t) => [t.name, t])), critical, all, cols);

test('no topic, eight, twenty-four: all fit as cards; four hundred go by families', () => {
  assert.deepEqual([0, 8, 24, 25, 400].map(byFamilies), [false, false, false, true, true]);
  assert.deepEqual(offered(offer([], [])), []);
  assert.equal(offered(offer(topics(8), [])).length, 8);
  assert.equal(offered(offer(topics(24), [])).length, 8);
  assert.equal(offered(offer(topics(400), [])).length, 8);
});

test('the busiest first, after those read lately, last read first', () => {
  const r = offer(topics(8), ['t001', 't003']);
  assert.deepEqual(names(r.lately), ['t001', 't003']);
  assert.deepEqual(names(r.busiest), ['t007', 't006', 't005', 't004', 't002', 't000']);
});

test('a recent topic that is gone is not offered', () => {
  assert.deepEqual(names(offer(topics(8), ['gone', 't002']).lately), ['t002']);
});

test('the critical ones complete the first row, and nothing is drawn twice', () => {
  const all = topics(40);
  const r = offer(all, ['t005', 't006'], [all[5], all[1], all[39], all[2]]);
  assert.deepEqual(names(r.critical), ['t039', 't002']);
  const drawn = names(offered(r));
  assert.equal(new Set(drawn).size, drawn.length);
  assert.ok(!names(r.busiest).includes('t039'));
  assert.deepEqual(offer(all, ['t001', 't002', 't003', 't004'], [all[9]]).critical, []);
});

test('the columns follow the width', () => {
  assert.deepEqual([390, 700, 960, 1500].map(columns), [1, 2, 3, 4]);
});

test('the families fill their room, the small one keeps some, the busy one is the bluest', () => {
  const fam = (name: string, n: number, rate: number) => ({ name, topics: n, rate }) as never;
  const s = surfaces([fam('big', 300, 10), fam('busy', 99, 1000), fam('tiny', 1, 0)], 600, 300);
  assert.equal(s.length, 3);
  assert.equal(Math.round(s.reduce((a, t) => a + t.w * t.h, 0)), 180_000);
  const of = (name: string) => s.find((t) => (t.item as { name: string }).name === name)!;
  assert.ok(of('tiny').w * of('tiny').h > 180_000 / 100);
  assert.ok(of('busy').shade > of('big').shade && of('big').shade > of('tiny').shade);
  assert.deepEqual(surfaces([], 600, 300), []);
});

test('the arrows go around', () => {
  assert.deepEqual([step(0, -1, 3), step(2, 1, 3), step(0, 1, 0)], [2, 0, 0]);
});

test('the bubble of a topic read lately says what the page knows of it, else its name alone', () => {
  const words = { t: (_: string, v: { r: string }) => `${v.r} msg/s`, tn: (_: string, n: number) => `${n} partitions`, rate: (n: number) => String(n) } as never;
  assert.equal(recentTitle('orders', { partitions: 12, rate: 340 }, words), 'orders\n12 partitions, 340 msg/s');
  assert.equal(recentTitle('orders', { partitions: 12 }, words), 'orders\n12 partitions, —');
  assert.equal(recentTitle('orders', undefined, words), 'orders');
});
