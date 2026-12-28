// The lines of a tile of the Topics map: `npm run test:unit`. The words are echoed: key, then values.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { SaidFact } from '../src/pages/topics/says.ts';
import type { Words } from '../src/pages/topics/top.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { familySum, keptWindow, mostOf, redSaid, says, shade } = await import('../src/pages/topics/says.ts');

const said = (key: string, vars: Record<string, string | number> = {}) => [key.replace(/^tboard\./, ''), ...Object.values(vars)].join('|').replace(/\s/g, ' ');
const words: Words = { t: said, tn: (key, n, vars = {}) => said(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) };
const row = (more: Partial<SaidFact> = {}): SaidFact => ({ name: 'a', partitions: 3, bytes: 2048, rate: 10, state: 'ok', ...more });
const of = (r: SaidFact, axis: Parameters<typeof says>[1] = 'size', usual?: { now: number; value: number }) => says(r, axis, { most: { rate: 1000, read: 1000 }, usual, words });
const clean = (s: string) => s.replace(/\s/g, ' ');

test('size: the bytes, the rate under it, and on a big tile the partitions and the readers', () => {
  const v = of(row({ live_readers: 1, reader: { group: 'g', age_s: 0, lag: 0 } }));
  assert.equal(clean(v.big), '2 Kio');
  assert.deepEqual([v.under.tone, v.under.long, v.under.short], ['mute', 'tile.produced|10', 'top.rate|10']);
  assert.deepEqual(v.more, ['tile.produced|10', 'tile.sound.other|3', 'tile.readBy.one|1']);
  assert.equal(v.wash!.tint, 'produced');
});

test('what is at fault takes the line under the figure, in its tone', () => {
  const late = of(row({ state: 'late', live_readers: 1, reader: { group: 'g', age_s: 300, lag: 9 } })).under;
  assert.deepEqual([late.tone, late.long, late.short], ['bad', 'tile.readBehind|5 min', 'tile.behind|5 min']);
  assert.equal(of(row({ state: 'offline', offline: 2 })).under.long, 'tile.offlineOf.other|2|3');
  assert.equal(of(row({ state: 'under_replicated', under_replicated: 1 })).under.tone, 'warn');
  assert.equal(of(row({ state: 'no_reader' })).under.short, 'tile.noReader');
});

test('a figure that is not known is a dash, never 0', () => {
  const v = of(row({ bytes: undefined, rate: undefined }));
  assert.equal(v.big, '–');
  assert.equal(v.under.long, 'tile.unmeasured');
  assert.equal(v.wash!.k, 0);
});

test('produced: the usual is said, apart from it from a quarter away, as in the lists', () => {
  assert.equal(of(row(), 'produced', { now: 11, value: 10 }).under.long, 'tile.usual');
  assert.equal(of(row(), 'produced', { now: 12.4, value: 10 }).under.long, 'tile.usual');
  // Two figures under the floor are not compared.
  assert.equal(of(row(), 'produced', { now: 0.6, value: 0.4 }).under.long, 'tile.usual');
  assert.match(of(row(), 'produced', { now: 12.5, value: 10 }).under.long, /^tile\.ofUsual/);
  // Past +900 % a multiple, as in the pill of the lists.
  assert.equal(of(row(), 'produced', { now: 2600, value: 10 }).under.long, 'tile.timesUsual|260');
  assert.equal(of(row(), 'produced', { now: 100, value: 10 }).under.long, 'tile.ofUsual|+900 %');
  assert.equal(clean(of(row(), 'produced', { now: 5, value: 10 }).under.short), '−50 %');
  assert.equal(of(row(), 'produced').under.long, 'tile.produced|10');
});

test('read and lag without reader', () => {
  assert.equal(of(row(), 'read').big, 'tile.none');
  assert.deepEqual([of(row(), 'lag').big, of(row(), 'lag').level], ['tile.noReader', 'mute']);
  const v = of(row({ live_readers: 1, reader: { group: 'x-consumer', age_s: 10, lag: 0 } }), 'lag');
  assert.deepEqual([v.big, v.level, v.under.short, v.wash!.tint], ['tile.onTime', 'ok', 'x', 'ok']);
});

test('retention: erased before the time left, compacted by key', () => {
  assert.equal(of(row({ erased: true, retention_set_ms: 7 * 86_400_000 }), 'retention').under.long, 'tile.erased');
  assert.equal(of(row({ erased_in_ms: 17 * 3_600_000, at_risk: true }), 'retention').under.long, 'tile.erasedIn|17 h 00');
  // A topic that the server does not put at risk says nothing of when it would be erased.
  assert.equal(of(row({ erased_in_ms: 17 * 3_600_000 }), 'retention').under.long.includes('erasedIn'), false);
  assert.equal(of(row({ retention_by: 'compacted' }), 'retention').big, 'tile.compacted');
});

test('the washes are on a scale of four decades under the greatest', () => {
  assert.deepEqual(mostOf([row({ rate: 5, read: 1 }), row({ rate: 50 })]), { rate: 50, read: 1 });
  assert.equal(shade(1000, 1000), 1);
  assert.equal(shade(0, 1000), 0);
  assert.equal(shade(0.0001, 1000), 0.1);
});

test('a topic to watch less than a minute behind says that its lag grows, on every axis', () => {
  const r = row({ state: 'watch', live_readers: 1, reader: { group: 'g', age_s: 10, lag: 40 } });
  assert.deepEqual([of(r).under.tone, of(r).under.long], ['warn', 'tile.growing']);
  const v = of(r, 'lag');
  assert.deepEqual([v.level, v.under.long, v.wash], ['warn', 'tile.growing', undefined]);
  assert.notEqual(v.big, 'tile.onTime');
});

test('the kept window: the share not read by a live reader, none when compacted or without limit', () => {
  const r = row({ retention_set_ms: 1000_000, reader: { group: 'g', age_s: 500, lag: 9 } });
  assert.deepEqual(keptWindow(r), { set: 1000, behind: 500, share: 0.5, late: true, lost: false });
  assert.equal(keptWindow({ ...r, reader: { group: 'g', age_s: 500, lag: 9, stopped: true } })!.late, false);
  assert.equal(keptWindow({ ...r, retention_by: 'compacted' }), null);
  assert.equal(keptWindow(row()), null);
});

test('nobody reads is said only when it is known', () => {
  const r = row({ state: 'unmeasured', live_readers: undefined, reader: undefined, read: undefined });
  assert.equal(of(r, 'lag').big, 'tile.unmeasured');
  assert.equal(of(r, 'read').big, 'tile.unmeasured');
  assert.equal(of(r, 'size').more.includes('tile.nobody'), false);
});

test('retention: without limit only when it is unlimited, the kept time when the size erases', () => {
  const big = (more: Parameters<typeof row>[0]) => of(row(more), 'retention').big;
  assert.equal(big({ retention_by: 'unknown' }), '–');
  assert.equal(big({ retention_by: undefined }), '–');
  assert.equal(of(row({ retention_by: 'unknown' }), 'retention').under.long, 'tile.unmeasured');
  assert.equal(big({ retention_by: 'unlimited' }), 'tile.noLimit');
  assert.equal(big({ retention_by: 'size', retention_set_ms: 7 * 86_400_000, retention_kept_ms: 3 * 3_600_000 }), '≈ 3 h 00');
  assert.equal(keptWindow(row({ retention_by: 'size', retention_set_ms: 7 * 86_400_000, retention_kept_ms: 3_600_000 }))!.set, 3600);
});

test('the crowd counts late the late ones only, and marks a partial sum', () => {
  assert.deepEqual(redSaid([row({ state: 'offline' }), row({ state: 'offline' })]), { n: 2, key: 'act' });
  assert.deepEqual(redSaid([row({ state: 'late' }), row({ state: 'abandoned' })]), { n: 2, key: 'late' });
  assert.deepEqual(familySum([row({ rate: 5 }), row({ rate: undefined })], 'produced'), { v: 5, partial: true });
  assert.deepEqual(familySum([row({ read: 5, live_readers: 1 }), row({ state: 'unmeasured', read: undefined })], 'read'), { v: 5, partial: true });
});

test('under-replicated while a group did not answer: its readers are not known', () => {
  const r = row({ state: 'under_replicated', under_replicated: 1 });
  assert.equal(of(r).more[2], 'tile.unmeasured');
  assert.equal(of(r, 'read').big, 'tile.unmeasured');
  assert.equal(of(r, 'lag').big, 'tile.unmeasured');
  assert.equal(of(row({ state: 'under_replicated', under_replicated: 1, no_reader: true }), 'read').big, 'tile.none');
});

test('a rate or a size that lacks a partition is told as a floor', () => {
  const v = of(row({ rate_partial: true, size_partial: true }));
  assert.equal(clean(v.big), '≥ 2 Kio');
  assert.equal(v.under.long, 'tile.produced|10'.replace('tile.produced|10', 'atLeast|tile.produced|10'));
  assert.equal(of(row({ rate_partial: true }), 'produced').big, 'atLeast|top.rate|10');
  assert.equal(clean(of(row(), 'size').big), '2 Kio');
});
