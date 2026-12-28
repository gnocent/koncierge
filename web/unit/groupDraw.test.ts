// Unit tests of the geometry shared by the drawings of a consumer group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { AGE_STEPS, agePaint, ageStops, area, between, holes, link, rackPaint, rackTint, ribbon, strips, timeAxis, tint, TINTS } from '../src/lib/groupDraw.ts';

const plot = { x0: 0, x1: 100, base: 50, k: 1 };
const xs = (d: string) => [...d.matchAll(/[ML](-?[\d.]+) /g)].map((m) => Number(m[1]));

test('the steps of the age at their bounds', () => {
  assert.deepEqual(AGE_STEPS, [60, 300, 900, 7200]);
  assert.deepEqual([59, 60, 299, 300, 900, 7199, 7200].map(agePaint), ['a0', 'a19', 'a19', 'a26', 'a33', 'a33', 'a39'].map((s) => `var(--hm-${s})`));
  assert.equal(agePaint(null), 'url(#gd-missing)');
  assert.equal(agePaint(undefined), 'url(#gd-missing)');
});

test('an area cut by an unknown column: two pieces that do not touch', () => {
  const s = area([10, 20, null, 30, 40], plot);
  assert.equal(s.length, 2);
  assert.equal(s[0].line, 'M0 40L10 40L30 30L40 30');
  assert.equal(s[0].fill, 'M0 40L10 40L30 30L40 30L40 50L0 50Z');
  assert.equal(s[1].line, 'M60 20L70 20L90 10L100 10');
  assert.deepEqual(area([], plot), []);
  assert.deepEqual(area([null, null], plot), []);
});

test('between: only above 0.2 %, never through an unknown column', () => {
  assert.deepEqual(between([1000, 1000], [1002, 999], plot), []);
  assert.equal(between([1000, 1000], [1002.1, 1000], plot).length, 1);
  assert.deepEqual(between([null, 10], [20, null], plot), []);
  const s = between([10, 10, null, 10], [20, 10, 20, 20], plot);
  assert.equal(s.length, 2);
  // The line follows `high` and tapers to `low` at the next column known.
  assert.equal(s[0].line, 'M0 30L12.5 30L37.5 40');
  assert.ok(Math.min(...xs(s[1].line)) >= 75);
  assert.equal(s[1].line, 'M75 30L87.5 30L100 30');
});

test('strips cover the whole width without a gap', () => {
  const s = strips(['a', 'a', 'b', 'c', 'c', 'c', 'a'], 10, 110);
  assert.deepEqual(s.map((p) => p.paint), ['a', 'b', 'c', 'a']);
  assert.equal(s[0].x, 10);
  for (let i = 1; i < s.length; i++) assert.ok(Math.abs(s[i - 1].x + s[i - 1].w - s[i].x) < 1e-9);
  assert.ok(Math.abs(s.reduce((a, p) => a + p.w, 0) - 100) < 1e-9);
  assert.deepEqual(strips([], 0, 10), []);
});

test('the stops of the ages keep only the edges of a run', () => {
  const s = ageStops([0, 0, 0, 0, 7200, null]);
  assert.deepEqual(s.map((p) => p.paint), ['var(--hm-a0)', 'var(--hm-a0)', 'var(--hm-a39)', 'url(#gd-missing)']);
  assert.deepEqual(s.map((p) => Math.round(p.at * 12)), [1, 7, 9, 11]);
});

test('holes are runs of unknown columns, the end excluded', () => {
  assert.deepEqual(holes([null, null, 1, null, 2, null]), [{ from: 0, to: 2 }, { from: 3, to: 4 }, { from: 5, to: 6 }]);
  assert.deepEqual(holes([1, 2]), []);
});

test('the hours of the local day, at +60 and +330 minutes, none under « now »', () => {
  const now = Date.UTC(2026, 11, 23, 16, 2) / 1000, from = now - 86400;
  const a = timeAxis({ from, now, x0: 0, x1: 960, offsetMin: 60 });
  assert.equal(a.x(from), 0);
  assert.equal(a.x(now), 960);
  // 16:00 UTC is 17:00 there; 16:00 local is within 92 px of « now ».
  assert.deepEqual(a.hours.map((h) => h.label), ['20:00', '00:00', '04:00', '08:00', '12:00']);
  assert.ok(a.hours.every((h) => Math.abs(h.x - 960) >= 92 && h.x >= 8));
  const b = timeAxis({ from, now, x0: 0, x1: 960, offsetMin: 330 });
  assert.deepEqual(b.hours.map((h) => h.label), ['00:00', '04:00', '08:00', '12:00', '16:00']);
  assert.equal(b.hours[0].t, Date.UTC(2026, 11, 22, 18, 30) / 1000);
});

test('an hour touching « now » is dropped; with `ahead`, 58 px are enough', () => {
  const now = Date.UTC(2026, 11, 23, 16, 0) / 1000, from = now - 86400;
  const a = timeAxis({ from, now, x0: 0, x1: 960, offsetMin: 0 });
  assert.ok(!a.hours.some((h) => h.t === now));
  const b = timeAxis({ from, now, ahead: 6 * 3600, x0: 0, x1: 900, offsetMin: 0 });
  assert.equal(b.x(now + 6 * 3600), 900);
  assert.ok(b.hours.some((h) => h.t > now));
  assert.ok(!b.hours.some((h) => h.t === now));
});

test('a cut period has eight marks at most, a long one has dates', () => {
  const now = Date.UTC(2026, 11, 23, 16, 2) / 1000;
  for (const span of [1200, 3600, 7 * 3600, 20 * 3600]) {
    const a = timeAxis({ from: now - span, now, short: true, x0: 0, x1: 2000, offsetMin: 60 });
    assert.ok(a.hours.length >= 2 && a.hours.length <= 8, `${span}: ${a.hours.length}`);
  }
  const week = timeAxis({ from: now - 7 * 86400, now, x0: 0, x1: 960, offsetMin: 60 });
  assert.ok(week.hours.length > 0 && week.hours.every((h) => /^\d\d\/\d\d$/.test(h.label)));
});

test('a ribbon is a closed path with flat ends', () => {
  assert.equal(link(0, 10, 100, 40, 6, 8), 'M0 10C50 10 50 40 100 40L100 48C50 48 50 16 0 16Z');
});

test('a rack takes the colour of its rank, slate after the third', () => {
  const racks = ['a', 'b', 'c', 'd'];
  assert.deepEqual(['a', 'c', 'd', null].map((r) => rackPaint(r, racks)), ['var(--rack-1)', 'var(--rack-3)', 'var(--rack-n)', 'var(--rack-n)']);
});

test('at a past date the axis says the hour of the view instead of « now »', () => {
  const now = Date.UTC(2026, 11, 12, 11, 0) / 1000;
  assert.equal(timeAxis({ from: now - 86400, now, x0: 0, x1: 960, offsetMin: 60 }).past, null);
  assert.equal(timeAxis({ from: now - 86400, now, past: now + 3600, x0: 0, x1: 960, offsetMin: 60 }).past, '12:00');
});

test('past a day, midnight is written as its date and the other marks keep their hour', () => {
  const now = Date.UTC(2026, 11, 23, 16, 2) / 1000;
  const a = timeAxis({ from: now - 2 * 86400, now, x0: 0, x1: 960, offsetMin: 0 });
  assert.deepEqual(a.hours.map((h) => h.label), ['18:00', '22/12', '06:00', '12:00', '18:00', '23/12', '06:00']);
});

test('a past date of another day than the real one says its day', () => {
  const now = Date.UTC(2026, 11, 12, 13, 0) / 1000, o = { from: now - 86400, now, x0: 0, x1: 960, offsetMin: 60 };
  assert.equal(timeAxis({ ...o, past: now + 3600 }).past, '14:00');
  assert.equal(timeAxis({ ...o, past: now + 86400 }).past, '12/12 14:00');
});

test('a tint has three gradients, and a rack the one of its rank', () => {
  for (const name of Object.keys(TINTS) as (keyof typeof TINTS)[]) assert.equal(tint(name, 'chip'), `url(#gt-${name}-chip)`);
  const racks = ['a', 'b', 'c', 'd'];
  assert.deepEqual(['a', 'c', 'd', 'gone', null, undefined].map((r) => rackTint(r, racks)), ['rack0', 'rack2', 'rackn', 'rackn', 'rackn', 'rackn']);
});

test('a ribbon through its points: a closed body, and two sides that keep the widths', () => {
  const two = ribbon([{ x: 0, y: 10, w: 4 }, { x: 20, y: 30, w: 8 }]);
  assert.equal(two.body, 'M0 8C10 8 10 26 20 26L20 34C10 34 10 12 0 12Z');
  assert.equal(two.sides, 'M0 8C10 8 10 26 20 26M0 12C10 12 10 34 20 34');
  const three = ribbon([{ x: 0, y: 10, w: 4 }, { x: 20, y: 30, w: 8 }, { x: 40, y: 10, w: 2 }]);
  // Each side goes through the middle point at its own width, there and back.
  assert.equal([...three.body.matchAll(/20 26|20 34/g)].length, 2);
  assert.ok(three.body.endsWith('Z') && !three.sides.includes('Z'));
});

test('a period under 20 h has its hours even when nobody says that it is short: quarters over an hour, hours over six', () => {
  const now = Date.UTC(2026, 11, 26, 10, 7) / 1000;
  const labels = (span: number) => timeAxis({ from: now - span, now, x0: 0, x1: 960, offsetMin: 0 }).hours.map((h) => h.label);
  assert.deepEqual(labels(3600), ['09:15', '09:30', '09:45', '10:00']);
  assert.deepEqual(labels(6 * 3600), ['05:00', '06:00', '07:00', '08:00', '09:00']);
  // A day keeps its marks every four hours.
  assert.deepEqual(labels(86_400).slice(0, 2), ['12:00', '16:00']);
});
