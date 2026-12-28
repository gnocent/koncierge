// The instances of a Streams application: `npm run test:unit`.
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
const { presence } = await import('../src/pages/stream/presence.ts');

const DAY = 86_400_000;
const NOW = 100 * DAY;
/** `n` instances; the last one left a day ago. History of 7 days. */
const app = (n: number, o: Partial<StreamApp> = {}) => {
  const ids = Array.from({ length: n }, (_, i) => `id-${String(i).padStart(2, '0')}`);
  return {
    live: true, at: NOW, now_ms: NOW, history_start: NOW - 7 * DAY, repartitions: [{ topic: 'r' }],
    instances: {
      known: true,
      items: ids.slice(0, -1).map((id) => ({ id, host: `h-${id}`, threads: [{}, {}], assigned: [{ topic: 'in', partitions: [0, 1] }, { topic: 'r', partitions: [0] }], received: { read: 1, rep: 0 } })),
      carried: [{ id: ids.at(-1), host: 'gone', read: 2, rep: 1 }],
    },
    presence: {
      from: NOW - 7 * DAY, to: NOW, since: NOW - 7 * DAY, too_short: false,
      instances: ids.map((id, i) => ({ id, host: '', spans: [{ from: NOW - 7 * DAY, to: i === n - 1 ? NOW - DAY : NOW }] })),
      rebalances: [{ at: NOW - DAY, kind: 'departure' }],
    },
    ...o,
  } as unknown as StreamApp;
};
const draw = (a: StreamApp, period: '7d' | '15d' = '7d', width = 1190) => presence({ app: a, period, width, height: 500, past: false, offsetMin: 0 });

test('no instance: no line, nothing made up', () => {
  const f = draw(app(0, { instances: { known: true, items: [] } as never, presence: null }));
  assert.equal(f.lines.length, 0);
});

test('3 and 8 instances: tall lines, a square a partition, the one gone first', () => {
  for (const n of [3, 8]) {
    const f = draw(app(n));
    assert.equal(f.tall, true);
    assert.equal(f.lines.length, n);
    const [gone, here] = f.lines;
    assert.deepEqual([gone.here, gone.host, gone.reads, gone.reps, gone.share], [false, 'gone', 2, 1, 86]);
    assert.equal(gone.away, DAY);
    assert.deepEqual([here.here, here.share, here.threads], [true, 100, 2]);
    assert.deepEqual(here.squares!.map((s) => [s.rep, s.got]), [[false, false], [false, true], [true, false]]);
    assert.equal(f.rebalances, 1);
    for (let i = 1; i < n; i++) assert.ok(f.lines[i].y >= f.lines[i - 1].y + f.h);
  }
});

test('9 and 40 instances: thin lines with a bar', () => {
  for (const n of [9, 40]) {
    const f = draw(app(n));
    assert.equal(f.tall, false);
    assert.equal(f.lines.length, n);
    assert.ok(f.lines.every((l) => !l.squares && l.bar));
    assert.ok(f.h >= 20 && f.height > f.end);
  }
});

test('15 days asked of 7 known: the rest is folded, the share is told of what is known', () => {
  const f = draw(app(3), '15d');
  assert.deepEqual(f.folded && [f.folded.from, f.axis.x0 - f.columns.f], [(NOW - 7 * DAY) / 1000, 96]);
  assert.equal(f.lines[1].share, 100);
});

test('what is not known stays unknown', () => {
  const f = draw(app(3, { presence: null }));
  assert.ok(f.lines.every((l) => l.share === null && l.away === null));
  const g = draw(app(3, { instances: { known: false, items: null } as never }));
  assert.ok(g.lines.every((l) => l.reads === null && !l.squares && !l.bar));
});
