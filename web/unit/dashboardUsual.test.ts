// Unit tests of the usual range of a curve: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { bandSegments, bandTop, hourText, outSegments, usualLegend } from '../src/lib/dashboardUsual.ts';
import type { Tr } from '../src/lib/dashboardDescribe.ts';
import { fr } from '../src/lib/i18n/dashboard.ts';

const TR: Tr = { t: (k, v = {}) => ((fr as Record<string, string>)[k] ?? k).replace(/\{(\w+)\}/g, (_, n) => String(v[n])) };
const pts = [10, 20, 30, 40, 50].map((t, i) => ({ t, v: i }));
const H = 3_600_000;

test('bandSegments: a null bound breaks the band', () => {
  const segs = bandSegments(pts, { lo: [1, 1, null, 1, 1], hi: [2, 2, 2, null, 2] });
  assert.deepEqual(segs.map((s) => s.map((p) => p.t)), [[10, 20], [50]]);
  assert.deepEqual(bandSegments(pts, { lo: [], hi: [] }), []);
});

test('outSegments: runs outside the band, started from the point before', () => {
  assert.deepEqual(outSegments(pts, [0, 1, 1, 0, -1]).map((s) => s.map((p) => p.t)), [[10, 20, 30], [40, 50]]);
  assert.deepEqual(outSegments(pts, [1, 0, 0, 0, 0]), []);
  assert.deepEqual(outSegments(pts, [0, 0, 0, 0, 0]), []);
  assert.deepEqual(outSegments(pts, [1, 1, 0, 0, 0]).map((s) => s.map((p) => p.t)), [[10, 20]]);
});

test('bandTop: the highest hi, 0 without band', () => {
  assert.equal(bandTop({ hi: [null, 4, 9, null] }), 9);
  assert.equal(bandTop(undefined), 0);
});

test('hourText: the clock of the offset, not the one of the machine', () => {
  const t = Date.UTC(2026, 11, 21, 13, 0);
  assert.equal(hourText(t, 0), '21/12 13:00');
  assert.equal(hourText(t, 2 * H), '21/12 15:00');
  assert.equal(hourText(t, 11 * H), '22/12 00:00');
  assert.equal(hourText(t, 5.5 * H), '21/12 18:30');
});

test('usualLegend: missing, inside, above in percent, below, and in value when the bound is 0', () => {
  const t = Date.UTC(2026, 11, 21, 13, 0);
  const fmt = (v: number) => `${v} msg/s`;
  const base = { lo: [], hi: [], out: [] as (-1 | 0 | 1)[] };
  assert.deepEqual(usualLegend({ ...base, worst: null, missing: true }, TR, fmt, 0), { kind: 'missing', text: 'pas encore d’habitude' });
  assert.deepEqual(usualLegend({ ...base, worst: null }, TR, fmt, 0), { kind: 'inside', text: 'dans sa plage habituelle' });
  assert.equal(usualLegend({ ...base, worst: { t, value: 158, bound: 100 } }, TR, fmt, 2 * H).text, '+58 % au-dessus de l’habituel le 21/12 15:00');
  assert.equal(usualLegend({ ...base, worst: { t, value: 40, bound: 100 } }, TR, fmt, 0).text, '−60 % en dessous de l’habituel le 21/12 13:00');
  const z = usualLegend({ ...base, worst: { t, value: 12, bound: 0 } }, TR, fmt, 0);
  assert.equal(z.kind, 'outside');
  assert.equal(z.text, '12 msg/s au-dessus de l’habituel le 21/12 13:00');
});
