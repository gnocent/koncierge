// The rows of the view in time of the topics: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { SaidFact } from '../src/pages/topics/says.ts';
import type { TimeHeat } from '../src/pages/topics/time.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { timeRows } = await import('../src/pages/topics/time.ts');

const words = { t: (k: string, v?: Record<string, string | number>) => (v ? `${k} ${Object.values(v).join(' ')}` : k), tn: (k: string) => k };
const topic = (name: string, more: Partial<SaidFact> = {}): SaidFact => ({ name, partitions: 1, offline: 0, under_replicated: 0, under_min_isr: 0, state: 'ok', live_readers: 1, bytes: 100, rate: 10, read: 10, reader: { group: 'g', age_s: 0, lag: 0, stopped: false }, ...more }) as SaidFact;
const heat = (name: string, cells: (number | null)[], behind?: (number | null)[]) => new Map([[name, { cells, behind }]]);
const of = (rows: SaidFact[], axis: 'size' | 'produced' | 'read' | 'lag', h: TimeHeat = {}, families = false) => timeRows({ rows, axis, heat: h, families, words });

test('flows: produced above, read below, the quarter under way replaced, and the word at the right', () => {
  const [r] = of([topic('a')], 'produced', { produced: heat('a', [4, 8, 1]), read: heat('a', [3, 5, 0]) });
  assert.deepEqual(r.draw, { kind: 'flows', up: [4, 8, 8], down: [3, 5, 5], most: 8 });
  assert.equal(r.value, 'tboard.top.rate 10');
  assert.equal(r.right, 'tboard.time.upTo 8');
  assert.equal(of([topic('a')], 'read', { produced: heat('a', [4, 8, 1]), read: heat('a', [3, 5, 0]) })[0].right, 'tboard.time.upTo 5');
  const late = of([topic('b', { state: 'late', read: 0.2 })], 'produced')[0];
  assert.deepEqual([late.right, late.rightTone], ['tboard.time.readShare 2 %', 'bad']);
  const fast = of([topic('b', { state: 'late', read: 15.1 })], 'produced')[0];
  assert.deepEqual([fast.right, fast.rightTone], ['tboard.time.catching tboard.time.readShare 151 %', 'mute']);
  assert.equal(of([topic('c', { state: 'abandoned', read: 0, live_readers: 0 })], 'produced')[0].right, 'tboard.time.noLonger');
  assert.equal(of([topic('d', { read: 0, live_readers: 0, reader: undefined, state: 'no_reader' })], 'produced')[0].right, 'tboard.tile.nobody');
});

test('size: what was gained or lost since the start, and the size it is of', () => {
  const [grown] = of([topic('a', { bytes: 2048 })], 'size', { size: heat('a', [null, 1024, 1536, 2048]) });
  assert.deepEqual(grown.draw, { kind: 'size', delta: [null, 0, 512, 1024], lo: 0, hi: 1024, reach: 1024 });
  assert.equal(grown.value, '+1 Kio');
  assert.equal(grown.right, 'tboard.time.over 2 Kio');
  assert.equal(of([topic('a')], 'size', { size: heat('a', [2048, 1024]) })[0].value, '−1 Kio');
  const still = of([topic('a')], 'size', { size: heat('a', [100000, 100001]) })[0];
  assert.deepEqual([still.value, still.tone], ['tboard.time.stable', 'mute']);
  const blind = of([topic('a')], 'size')[0];
  assert.deepEqual([blind.draw, blind.value, blind.right], [null, '100 o', '']);
});

test('lag: the oldest first, the unread at the right, green when up to date', () => {
  const rows = [topic('a'), topic('b', { reader: { group: 'g', age_s: 3600, lag: 9, stopped: false }, state: 'late' }), topic('c', { reader: undefined, live_readers: 0 }), topic('d', { reader: { group: 'g', age_s: 120, lag: 1, stopped: false } })];
  const out = of(rows, 'lag', { lag: heat('b', [0, 500, 20], [0, 90, 10]) });
  assert.deepEqual(out.map((r) => r.name), ['b', 'd', 'a', 'c']);
  assert.deepEqual(out[0].draw, { kind: 'lag', cells: [0, 500, 500], ages: [0, 90, 90], most: 1000, late: true });
  assert.equal(out[0].right, 'tboard.tile.unread 500');
  assert.deepEqual(out.map((r) => r.tone), ['bad', 'warn', 'ok', 'mute']);
  assert.deepEqual([out[2].value, out[3].value], ['tboard.tile.onTime', 'tboard.tile.noReader']);
});

test('many topics: a row for each family, named without the word they all begin with', () => {
  const rows = [topic('cdc.a.x', { family: 'cdc.a', bytes: 1 }), topic('cdc.a.y', { family: 'cdc.a', bytes: 2, rate: 5, reader: { group: 'g', age_s: 600, lag: 1, stopped: false } }), topic('cdc.b.x', { family: 'cdc.b', bytes: 9 })];
  const out = of(rows, 'size', {}, true);
  assert.deepEqual(out.map((r) => [r.key, r.name, r.value]), [['cdc.b', 'b', '9 o'], ['cdc.a', 'a', '3 o']]);
  assert.equal(of(rows, 'lag', {}, true)[0].key, 'cdc.a');
});

test('size: the bubble of a line says its bytes in the unit of all the lines, and in full', () => {
  const [a, b] = of([topic('a', { bytes: 3 * 1024 ** 3 }), topic('b', { bytes: 1024 ** 2 })], 'size');
  assert.match(a.tip!, /^3,00 Gio · 3\s221\s225\s472 o$/);
  assert.match(b.tip!, /^< 0,01 Gio · 1\s048\s576 o$/);
});

test('a reader behind is not said catching up beside another, nobody is said only when known, a stopped age is kept', () => {
  const two = of([topic('b', { state: 'late', live_readers: 2, rate: 100, read: 100, reader: { group: 'g', age_s: 10800, lag: 9 } })], 'produced')[0];
  assert.equal(two.rightTone, 'bad');
  assert.equal(two.right.includes('catching'), false);
  const blind = topic('u', { state: 'unmeasured', live_readers: undefined, reader: undefined, read: undefined });
  assert.equal(of([blind], 'produced')[0].right, 'tboard.tile.unmeasured');
  assert.equal(of([blind], 'lag')[0].value, 'tboard.tile.unmeasured');
  const left = of([topic('s', { state: 'abandoned', live_readers: 0, reader: { group: 'g', age_s: 12 * 86400, lag: 9, stopped: true } })], 'lag')[0];
  assert.equal(left.tone, 'bad');
});

test('a speed of reading that was not measured does not say that nobody reads, nor that a reader stopped', () => {
  const family = (read: number | undefined, more = {}) => of([topic('f.a', { family: 'f', read }), topic('f.b', { family: 'f', read, ...more })], 'produced', { produced: new Map([['f', { cells: [4, 8, 8] }]]) }, true)[0].right;
  assert.equal(family(0), 'tboard.tile.nobody');
  assert.equal(family(undefined), 'tboard.time.upTo 8');
  // One is a 0, the other is not known: their sum is only a floor.
  assert.equal(family(0, { read: undefined }), 'tboard.time.upTo 8');
  const late = of([topic('b', { state: 'late', read: undefined, reader: { group: 'g', age_s: 10_800, lag: 9 } })], 'produced')[0];
  assert.deepEqual([late.right.startsWith('tboard.tile.behind'), late.rightTone], [true, 'bad']);
});

test('lag of a family: the worst topic, and never green with one that is not known', () => {
  const of1 = (more: Partial<SaidFact>) => of([topic('f.a', { family: 'f' }), topic('f.b', { family: 'f', ...more })], 'lag', {}, true)[0];
  const left = of1({ state: 'abandoned', live_readers: 0, reader: { group: 'h', age_s: 3600, lag: 9, stopped: true } });
  assert.deepEqual([left.value, left.tone], ['1 h 00', 'bad']);
  const blind = of1({ state: 'unmeasured', live_readers: 0, reader: undefined });
  assert.deepEqual([blind.value, blind.tone], ['tboard.tile.unmeasured', 'mute']);
  const half = of1({ state: 'unmeasured', live_readers: 2 });
  assert.deepEqual([half.value, half.tone], ['tboard.tile.unmeasured', 'mute']);
  assert.equal(of1({}).tone, 'ok');
});

test('size: ranked by what was gained, the part of the gain at the right, the ones that fell last, and the size order without any gain', () => {
  const growth = (l: [string, number, number?][]): NonNullable<TimeHeat['growth']> => new Map(l.map(([n, mean, share]) => [n, { cells: [], mean, share }]));
  const rows = [topic('big', { bytes: 900 }), topic('small', { bytes: 100 }), topic('fell', { bytes: 500 }), topic('mid', { bytes: 300 })];
  const got = of(rows, 'size', { growth: growth([['small', 80, 0.8], ['mid', 19.6, 0.196], ['big', 0.2, 0.002], ['fell', -50]]) });
  assert.deepEqual(got.map((r) => r.key), ['small', 'mid', 'big', 'fell']);
  assert.deepEqual(got.map((r) => r.share), ['tboard.time.share 80', 'tboard.time.share 20', 'tboard.time.shareLess', undefined]);
  const flat = of(rows, 'size', { growth: growth([['big', 0], ['fell', -5]]) });
  assert.deepEqual(flat.map((r) => [r.key, r.share]), [['big', undefined], ['fell', undefined], ['mid', undefined], ['small', undefined]]);
  assert.deepEqual(of(rows, 'size').map((r) => r.key), ['big', 'fell', 'mid', 'small']);
});

test('size: a share of 0 to 1 reads as a percent, and a topic that holds a part of the gain says its gain, not stable', () => {
  const rows = [topic('a', { bytes: 1_000_000_000 })];
  const cells = [1_000_000_000 - 700_000, 1_000_000_000];
  const got = of(rows, 'size', { size: new Map([['a', { cells }]]), growth: new Map([['a', { cells: [], mean: 700_000, share: 0.85 }]]) });
  assert.equal(got[0].share, 'tboard.time.share 85');
  assert.notEqual(got[0].value, 'tboard.time.stable');
});

test('size: a gain of nothing has no sign', () => {
  const at = (now: number) => of([topic('a', { bytes: 1_000 })], 'size', { size: new Map([['a', { cells: [1_000, now] }]]), growth: new Map([['a', { cells: [], mean: 1, share: 1 }]]) })[0].value;
  assert.deepEqual([at(1_000), at(2_000), at(0)].map((v) => v[0]), ['0', '+', '−']);
});
