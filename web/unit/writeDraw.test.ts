// The numbers behind the axis Write of the plan: the scale shared by every column, the mean of a rack, the wires to the broker that is waited
// for (on its left, on its right, in its column, on a large cluster): `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const d = await import('../src/pages/place/board/writeDraw.ts');
import type { WriteBroker } from '../src/lib/api/writes.ts';

const b = (id: number, more: Partial<WriteBroker> = {}): WriteBroker => ({ id, state: 'ok', mean_ms: 1.3, steps: { queue: 0.1, leader: 0.2, copies: 0.9, response: 0.1 }, lots: 10, ...more });
// Two rows of three tiles, 140 wide, 20 apart: ids 1 2 3 on the first row, 4 5 6 on the second.
const spots = [1, 2, 3, 4, 5, 6].map((id) => ({ id, x: 10 + ((id - 1) % 3) * 160, y: 10 + (id > 3 ? 270 : 0), w: 140, h: 250 }));

test('the scale is the smallest of the list that holds the longest step', () => {
  assert.equal(d.scaleOf(0), 20);
  assert.equal(d.scaleOf(20), 20);
  assert.equal(d.scaleOf(25), 60);
  assert.equal(d.scaleOf(61), 120);
  assert.equal(d.scaleOf(250), 250);
  assert.equal(d.scaleOf(999), 1000);
  assert.equal(d.scaleOf(70_000), 120_000);
  assert.equal(d.scaleOfWrites([b(1, { steps: { copies: 31 } }), b(2, { steps: { leader: 58 } }), { id: 3, state: 'silent' }]), 60);
  assert.equal(d.scaleOfWrites(null), 20);
});

test('what a tile shows: the columns, the duration alone, nothing', () => {
  assert.equal(d.lookOf(b(1)), 'steps');
  assert.equal(d.lookOf(b(1, { steps: undefined })), 'mean');
  assert.equal(d.lookOf({ id: 1, state: 'silent' }), 'none');
  assert.equal(d.lookOf({ id: 1, state: 'quiet', lots: 0 }), 'steps'); // measured, nothing written: empty columns, not hatched
  assert.equal(d.lookOf({ id: 1, state: 'unknown' }), 'none');
  assert.equal(d.lookOf(undefined), 'none');
});

test('the mean of a rack is weighted by the batches, and a broker not measured is left out', () => {
  const m = d.weightedMean([b(1, { mean_ms: 10, lots: 30 }), b(2, { mean_ms: 40, lots: 10 }), { id: 3, state: 'silent' }, undefined]);
  assert.equal(m, 17.5);
  assert.equal(d.weightedMean([{ id: 3, state: 'silent' }]), null);
});

test('a broker that waits for nobody draws no wire, nor one whose target is not on the plan', () => {
  assert.deepEqual(d.wires(spots, [b(1), b(2, { waits_for: undefined })]), []);
  assert.deepEqual(d.wires(spots, [b(1, { waits_for: 9 })]), []);
  assert.deepEqual(d.wires(spots, [b(9, { waits_for: 1 })]), []);
});

test('a wire from the left reaches the left edge of its target, one from the right its right edge', () => {
  const [l, r] = d.wires(spots, [b(1, { waits_for: 2, mean_ms: 40 }), b(3, { waits_for: 2, mean_ms: 40 })]);
  assert.deepEqual([l.from, l.to, r.from, r.to], [1, 2, 3, 2]);
  // the left one leaves the right edge of 1 (x 144) and ends inside 2 (x 170 to 310); the right one leaves 3 by its left edge (x 336).
  assert.match(l.d, /^M144 /);
  assert.match(l.d, / 176 [\d.]+$/);
  assert.match(r.d, /^M336 /);
  assert.match(r.d, / 304 [\d.]+$/);
  assert.ok(l.width > 2.5 && l.width <= 9);
});

test('wires of one target arrive one above the other, and the longer wait is the thicker', () => {
  const w = d.wires(spots, [b(1, { waits_for: 5, mean_ms: 10 }), b(3, { waits_for: 5, mean_ms: 50 }), b(4, { waits_for: 5, mean_ms: 50 })]);
  const ends = w.map((x) => Number(x.d.split(' ').at(-1)));
  assert.equal(new Set(ends).size, 3);
  assert.ok(w[0].width < w[1].width);
});

test('a wire to a broker of the same column goes down the aisle on its left', () => {
  const [w] = d.wires(spots, [b(4, { waits_for: 1, mean_ms: 30 })]);
  assert.match(w.d, /^M16 [\d.]+H[\d.]+/);
  assert.match(w.d, /V[\d.]+/);
  assert.match(w.d, /H16(\.\d)?$/);
});

test('on a large cluster the wires are thin', () => {
  const small = [1, 2].map((id) => ({ id, x: 10 + id * 40, y: 10, w: 33, h: 77 }));
  const [w] = d.wires(small, [b(1, { waits_for: 2, mean_ms: 50 })]);
  assert.ok(w.width <= 3.4);
});

test('a frame draws only the wires that cross it: 96 brokers on 96 machines that wait for the same one', () => {
  const tiles = Array.from({ length: 96 }, (_, i) => ({ id: i + 1, x: 10 + (i % 12) * 160, y: 10 + Math.floor(i / 12) * 270, w: 140, h: 250 }));
  const all = d.wires(tiles, tiles.slice(1).map((t) => b(t.id, { waits_for: 1, mean_ms: 30 })));
  assert.equal(all.length, 95);
  const drawn = tiles.reduce((n, t) => n + d.wiresIn(all, t).length, 0);
  // A wire crosses about ten frames on its way (its row, then the aisle of its target): 96 frames each drawing the 95 wires would be 9 120.
  assert.ok(drawn < 15 * all.length, `${drawn} drawn for ${all.length} wires`);
  assert.ok(!('ms' in all[0]) && all[0].boxes.length > 0);
  const one = d.wiresIn(all, tiles[95]);
  assert.ok(one.length < all.length && one.length > 0);
});
