// Unit tests of the geometry of the readers of a topic: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { TopicReaderPlace } from '../src/lib/api/topics.ts';

registerHooks({
  resolve: (specifier, context, next) => {
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { readerFacts } = await import('../src/pages/topic/readers/facts.ts');
const { columns, flagBox, gapBox, madeAt, readFrame } = await import('../src/pages/topic/readers/frame.ts');

const WIDTHS = [835, 1131, 1610];
const HEIGHTS = [320, 468, 568, 880];
/** `n` readers of `parts` positions; `kind` says what each does. */
function facts(n: number, parts: number, kind: (i: number) => 'late' | 'stopped' | 'unmeasured' | 'ok') {
  const items = Array.from({ length: n }, (_, i): TopicReaderPlace => {
    const k = kind(i);
    const age = k === 'late' || k === 'stopped' ? 3600 : 0;
    return {
      group: `g${i}`, state: 'Stable', rate: 1, members: k === 'stopped' ? 0 : 1, lag: k === 'ok' ? 0 : 5,
      ...(age ? { behind: { lo: age * 1000, age: age * 1000 } } : {}),
      ...(parts ? { positions: { age_s: Array.from({ length: parts }, () => (k === 'unmeasured' ? null : age)) } } : {}),
    };
  });
  return readerFacts({ at: 1_798_114_267_000, live: true, items }, undefined);
}
const KINDS = ['late', 'stopped', 'unmeasured', 'ok'] as const;
const MIXES: ((i: number, n: number) => (typeof KINDS)[number])[] = [() => 'late', () => 'ok', () => 'unmeasured', (i, n) => KINDS[Math.floor((4 * i) / n)], (i) => (i < 1 ? 'late' : 'ok')];

function check(n: number, parts: number, mix: number, width: number, height: number) {
  const at = `${n} readers, ${parts} partitions, mix ${mix}, ${width}×${height}`;
  const f = facts(n, parts, (i) => MIXES[mix](i, n));
  const g = readFrame({ facts: f, width, height, spread: 3_600_000 });
  const boxes = [g.head, ...g.bands, ...(g.gap ? [g.gap] : []), ...g.lines, ...(g.sheaf ? [g.sheaf] : [])].sort((a, b) => a.y - b.y);
  assert.ok(g.head.y >= g.top, at);
  for (const [i, b] of boxes.entries()) {
    assert.ok(b.h > 0, at);
    assert.ok(b.y + b.h <= (boxes[i + 1]?.y ?? g.foot) + 1e-6, `${at}: box ${i} overlaps`);
  }
  assert.ok(g.h >= height && g.foot === g.h - 26, at);
  for (const b of g.bands) {
    assert.ok(b.h >= 56, at);
    assert.equal(b.mode === 'single', !parts, at);
    if (parts) assert.ok(Math.abs(b.p * parts - b.h) < 1e-6 && (b.mode === 'rows') === b.p >= 13, at);
  }
  for (const l of g.lines) {
    assert.ok(l.h >= 15, at);
    if (!l.reader) assert.ok(l.more.length >= 2, at);
  }
  // Each reader is drawn once.
  const drawn = [...g.bands.map((b) => b.reader), ...g.lines.flatMap((l) => (l.reader ? [l.reader] : l.more)), ...(g.sheaf?.readers ?? [])];
  assert.deepEqual(drawn.map((r) => r.group).sort(), f.readers.map((r) => r.group).sort(), at);
  for (const r of g.sheaf?.readers ?? []) assert.equal(r.kind, 'ok', at);
  const c = g.cols;
  assert.ok(c.name < c.a0 && c.a1 - c.a0 >= 250 && c.a1 < c.read && c.read < c.lag && c.lag < c.h1 && c.h1 < width, at);
}

test('nothing overlaps, from 1 to 60 readers and 1 to 500 partitions, at three widths', () => {
  for (const width of WIDTHS)
    for (const height of HEIGHTS)
      for (const n of [1, 2, 3, 5, 6, 7, 9, 12, 20, 40, 60])
        for (const parts of [0, 1, 3, 12, 24, 48, 64, 500])
          for (let mix = 0; mix < MIXES.length; mix++) check(n, parts, mix, width, height);
});

test('a line each, bars alone, then one shape', () => {
  const mode = (parts: number) => readFrame({ facts: facts(1, parts, () => 'late'), width: 1131, height: 568 }).bands[0].mode;
  assert.deepEqual([3, 12, 48, 500].map(mode), ['rows', 'rows', 'bars', 'body']);
});

test('the gap has its row between the ones behind and the ones up to date', () => {
  const at = (spread?: number, mix: (i: number) => 'late' | 'ok' = (i) => (i ? 'ok' : 'late')) => readFrame({ facts: facts(2, 12, mix), width: 1131, height: 568, spread });
  const g = at(3_420_000);
  assert.ok(g.gap && g.gap.y > g.bands[0].y && g.gap.y < g.bands[1].y);
  assert.equal(at(20_000).gap, null);
  assert.equal(at(undefined).gap, null);
  assert.equal(at(3_420_000, () => 'ok').gap, null);
});

test('a crowd: two bands, lines, the rest counted apart, a sheaf of the up to date', () => {
  const g = readFrame({ facts: facts(40, 12, (i) => (i < 20 ? 'late' : i < 24 ? 'unmeasured' : 'ok')), width: 1131, height: 468 });
  assert.equal(g.bands.length, 2);
  const [late, grey] = (['behind', 'unmeasured'] as const).map((k) => g.lines.filter((l) => l.kind === k));
  assert.equal(late.length - 1 + late.at(-1)!.more.length, 18);
  assert.equal(grey.length, 1);
  assert.equal(grey[0].more.length, 4);
  assert.equal(g.sheaf!.readers.length, 16);
});

test('nobody: the place of a reader', () => {
  const g = readFrame({ facts: facts(0, 0, () => 'ok'), width: 835, height: 468 });
  assert.deepEqual([g.bands, g.lines, g.sheaf, g.h], [[], [], null, 468]);
});

test('the labels stay within the plot', () => {
  for (const width of WIDTHS) {
    const c = columns(width);
    for (const x of [c.a0, (c.a0 + c.a1) / 2, c.a1]) {
      for (const b of [flagBox(x, 's’est arrêté là, le 12/12 à 07:04', c), gapBox(x, c.a1, '57 min d’écart', c)]) assert.ok(b.x >= c.a0 && b.x + b.w <= c.a1, `${width} ${x}`);
    }
  }
});

test('a point of what is produced is dated by the end of its interval: the bubble says the interval before it', () => {
  const points = [{ t: 900, v: 1 }, { t: 1800, v: 2 }, { t: 2700, v: 3 }];
  const x = (age: number) => 100 - age / 27;
  assert.deepEqual(madeAt(points, 1, 3, 0, 100, 2700, x), { from: 900, step: 900, v: 2 });
  assert.deepEqual(madeAt(points, 0, 3, 0, 100, 2700, x), { from: 0, step: 900, v: 1 });
});
