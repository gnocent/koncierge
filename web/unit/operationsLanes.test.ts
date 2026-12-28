// The moment History opens by default, its four lines, the ranks of the bars and the crowd: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { LanesData } from '../src/components/lanes/types.ts';
import type { Row } from '../src/pages/operations/past/rows.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { chosenRow, focusOf, tallLines, named, places, ranks, pastLanes, lineShapes, stepsOf } = await import('../src/pages/operations/past/lanes.ts');

const words = { t: (k: string) => k } as never;
const MIN = 60_000;
const row = (id: string, origin: Row['origin'], from: number, to: number | undefined, more: Partial<Row> = {}): Row =>
  ({ id, origin, from: from * MIN, to: to === undefined ? undefined : to * MIN, what: id, short: id, state: { words: '' }, failed: 0, cancelled: false, brokers: [], ...more }) as Row;
const rows = [
  row('seen:1', 'seen', 300, 310, { seen: { from: 300 * MIN, restarts: [{ broker: 7, down: 301 * MIN, state: 'checked' }] } }),
  row('op:1', 'declared', 100, 160, { op: { id: 1 } as never }),
  row('op:2', 'declared', 200, 200, { op: { id: 2 } as never, cancelled: true }),
  row('job:3', 'job', 50, 60, { job: { id: 3 } as never }),
  row('outside:1', 'outside', 70, 80),
];

test('by default the last operation declared, else the last restart nobody declared', () => {
  assert.equal(chosenRow(rows, {})!.id, 'op:1');
  assert.equal(chosenRow(rows.filter((r) => r.origin !== 'declared'), {})!.id, 'seen:1');
  assert.equal(chosenRow([rows[3]], {}), undefined);
  assert.equal(chosenRow(rows, { job: 3 })!.id, 'job:3');
  assert.equal(chosenRow(rows, { seen: 301 * MIN })!.id, 'seen:1');
  assert.equal(chosenRow(rows, { op: 9 }), undefined);
});

test('the moment runs from the first stop to the last check, five minutes around', () => {
  const detail = { operation: { id: 1 }, units: [{ unit: 'a', down: 110 * MIN, checks: { at: 130 * MIN } }, { unit: 'b', down: 135 * MIN, checks: { at: 150 * MIN } }] } as never;
  const focus = focusOf(rows[1], detail, 1000 * MIN, words)!;
  assert.deepEqual([focus.from, focus.at, focus.end, focus.to, focus.kind], [105 * MIN, 110 * MIN, 150 * MIN, 155 * MIN, 'operation']);
  // Without its detail, from its start to its end; still going on, up to now and no further.
  assert.equal(focusOf(rows[1], undefined, 1000 * MIN, words)!.from, 95 * MIN);
  assert.equal(focusOf(row('op:5', 'declared', 100, undefined), undefined, 120 * MIN, words)!.to, 120 * MIN);
  assert.equal(focusOf(rows[4], undefined, 1000 * MIN, words), undefined);
});

test('four lines, a crowd named only inside the moment', () => {
  const many = Array.from({ length: 13 }, (_, i) => row(`seen:${i}`, 'seen', i, i + 1));
  const lines = tallLines([...many, rows[1]], words);
  assert.deepEqual(lines.map((l) => [l.origin, l.rows.length, l.crowded]), [['declared', 1, false], ['job', 0, false], ['seen', 13, true], ['outside', 0, false]]);
  assert.equal(named(lines[2], false), false);
  assert.equal(named(lines[2], true), true);
  assert.equal(named(lines[0], false), true);
});

test('bars stack on ranks, six at most', () => {
  const x = (ms: number) => ms / MIN;
  const apart = ranks([row('a', 'job', 0, 10), row('b', 'job', 5, 20), row('c', 'job', 30, 40)], x, 0);
  assert.deepEqual(apart.bars.map((b) => b.rank), [0, 1, 0]);
  assert.equal(apart.used, 2);
  const full = ranks(Array.from({ length: 8 }, (_, i) => row(`${i}`, 'job', i, 100 + (i === 2 ? -50 : i))), x, 0);
  assert.equal(full.used, 6);
  assert.equal(full.bars[6].rank, 2);
});

test('the line of the operation opened takes what its stairs need', () => {
  const calm = places(0, 436, 0, false);
  assert.deepEqual(calm.map((p) => p.h), [100, 100, 100, 100]);
  assert.equal(calm[0].y, 32);
  const open = places(0, 436, 20, false);
  assert.equal(Math.round(open[0].h), 232);
  assert.equal(open.reduce((s, p) => s + p.h, 0), 400);
});

test('the open lane and the moment come from the operations, the thin ones stay', () => {
  const base = { from: 0, to: 1, now: 1, past: false, gaps: [], lanes: { alerts: { total: 2, items: [] }, operations: { total: 9, items: [] } } } as unknown as LanesData;
  const out = pastLanes(base, rows, undefined);
  assert.equal(out.lanes.alerts.total, 2);
  assert.equal(out.lanes.operations.total, 5);
  assert.deepEqual(out.lanes.operations.items.map((m) => m.look), ['seen', undefined, 'cancelled', undefined, 'outside']);
});

// Bars of a line in a box 400 px long, a frame from 150 to 300 when `lens`; a word is 6 px a letter.
const drawn = (mine: Row[], o: { h?: number; lens?: boolean; crowded?: boolean } = {}) =>
  lineShapes({ origin: 'job', icon: 'reassign', name: '', rows: mine, crowded: !!o.crowded }, { y: 0, h: o.h ?? 60 },
    { x: (ms) => ms / MIN, x0: 0, x1: 400, a: o.lens ? 150 : 400, b: o.lens ? 300 : 400, lens: !!o.lens, now: 400 * MIN, gaps: [] },
    (r) => r.short, (s) => 6 * s.length);

test('a name goes in its bar, else under it, else it is left to the bubble', () => {
  const [wide, narrow] = drawn([row('wide', 'job', 10, 100), row('narrow', 'job', 200, 202)]);
  assert.deepEqual([wide.text!.said, wide.text!.anchor, wide.text!.x], ['wide', 'start', wide.x + 6]);
  assert.ok(narrow.text!.y > narrow.y + narrow.h);
  // A line too low for words under it, and no room beside: nothing is written over another bar.
  const close = drawn([row('one', 'job', 0, 2), row('a-very-long-name-here', 'job', 5, 7), row('two', 'job', 10, 12)], { h: 20 });
  assert.equal(close[1].text, undefined);
});

test('a crowded line names only what is inside the moment', () => {
  const [out, within] = drawn([row('out', 'job', 10, 100), row('in', 'job', 180, 260)], { lens: true, crowded: true });
  assert.equal(out.text, undefined);
  assert.equal(within.text!.said, 'in');
});

test('bars still going on end now, and thin ones carry no name', () => {
  const many = Array.from({ length: 6 }, (_, i) => row(`n${i}`, 'job', 10, i ? 100 : undefined));
  const shapes = drawn(many, { h: 40 });
  assert.equal(shapes[0].open, true);
  assert.equal(shapes[0].w, 390);
  assert.ok(shapes.every((s) => s.h < 11 && s.text === undefined));
});

test('the stairs of the operation opened: one line per unit seen to stop, a step after the unit that was done', () => {
  const x = (ms: number) => ms / 1000;
  const unit = (id: string, more: object) => ({ operation: 1, unit: id, state: 'checked', ...more }) as never;
  const { steps, more } = stepsOf(
    [unit('2', { down: 100_000, back: 120_000, synced: 150_000, checks: { at: 160_000 } }), unit('1', { down: 10_000, back: 30_000, synced: 60_000, checks: { at: 70_000 } }), unit('3', { state: 'pending' }), unit('4', { state: 'down', down: 200_000 })],
    x,
    { y: 0, h: 120 },
    300_000,
  );
  assert.deepEqual(steps.map((s) => s.unit), ['1', '2', '4']);
  assert.equal(more, 0);
  assert.deepEqual(steps[1].parts.map((p) => p.kind), ['down', 'catching', 'checked']);
  assert.equal(steps[1].after?.x, steps[0].x1);
  assert.deepEqual(steps[2].parts, [{ kind: 'down', x: 200, w: 100 }]);
});

test('the stairs of History: green only for a unit judged good, red for worse, nothing while the check is waited for', () => {
  const x = (ms: number) => ms / 1000;
  const unit = (id: string, state: string, down: number) => ({ operation: 1, unit: id, state, down, back: down + 1000, synced: down + 2000, checks: { at: down + 3000 } }) as never;
  const { steps } = stepsOf([unit('1', 'checked', 1000), unit('2', 'marked', 10_000), unit('3', 'worse', 20_000), unit('4', 'catching_up', 30_000)], x, { y: 0, h: 120 }, 90_000);
  assert.deepEqual(steps.map((s) => s.parts.at(-1)!.kind), ['checked', 'checked', 'review', 'catching']);
});
