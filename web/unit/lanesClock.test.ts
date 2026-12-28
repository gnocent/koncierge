// Unit tests of the clock of the frieze of lanes: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { DAY, HOUR, clock, lensFor, ticks, type Clock } from '../src/components/lanes/clock.ts';

const now = Date.UTC(2026, 11, 23, 8, 12);
const of = (span: number, focus?: [number, number], w = 1132) => clock({ from: now - span, to: now, now, focus: focus && { from: now - focus[0], to: now - focus[1] }, x0: 226, x1: w - 16, full: lensFor(w) });
const close = (a: number, b: number) => assert.ok(Math.abs(a - b) < 0.5, `${a} is not ${b}`);
const rises = (c: Clock) => Array.from({ length: 200 }, (_, i) => c.x(c.from + ((c.to - c.from) * i) / 199)).every((x, i, l) => !i || x >= l[i - 1]);
const apart = (c: Clock) => ticks(c).map((t) => t.x).sort((a, b) => a - b).every((x, i, l) => !i || x - l[i - 1] > 30);

test('24 hours: three speeds, the frame at its width, hours on both sides and finer inside', () => {
  const c = of(DAY, [6 * HOUR, 4 * HOUR]);
  assert.ok(c.lens && rises(c) && apart(c));
  close(c.b - c.a, 530);
  assert.ok(c.x1 - c.b >= 98);
  close(c.x(c.from), 226);
  close(c.x(now), c.x1);
  close(c.x(c.focus!.from), c.a);
  close(c.at(c.x(now - 5 * HOUR)) / 1000, (now - 5 * HOUR) / 1000);
  assert.ok(c.inside(now - 5 * HOUR) && !c.inside(now - 7 * HOUR));
  const t = ticks(c);
  assert.ok(t.some((k) => k.fine) && t.some((k) => !k.fine));
});

test('seven days: the frame gives some of its room and the marks are days', () => {
  const c = of(7 * DAY, [3 * DAY, 3 * DAY - 2 * HOUR]);
  close(c.b - c.a, Math.round(530 * 0.88));
  assert.ok(rises(c) && apart(c) && ticks(c).filter((k) => !k.fine).every((k) => k.day));
});

test('no frame under 3 h 45, without a moment, or when it takes more than 40 % of the period', () => {
  for (const c of [of(HOUR, [30 * 60_000, 0]), of(DAY), of(DAY, [11 * HOUR, HOUR])]) {
    assert.ok(!c.lens && !c.inside(now - HOUR) && rises(c));
    assert.equal(c.a, c.x1);
    close(c.x(now), c.x1);
  }
  assert.ok(of(4 * HOUR, [2 * HOUR, HOUR]).lens);
  const short = ticks(of(HOUR));
  assert.ok(short.length >= 2 && short.every((t) => !t.fine));
});

test('a moment that goes up to now ends at the right edge', () => {
  const c = of(DAY, [2 * HOUR, 0]);
  close(c.b, c.x1);
  close(c.b - c.a, 530);
  assert.ok(rises(c) && apart(c));
});

test('a moment at the start of the period begins at the left edge', () => {
  const c = of(DAY, [DAY + HOUR, DAY - 2 * HOUR]);
  close(c.a, c.x0);
  assert.ok(rises(c));
});

test('the widths of the screens of 1280 and 1920', () => {
  assert.deepEqual([lensFor(972), lensFor(1132), lensFor(1612), lensFor(900)], [484, 530, 800, 484]);
  for (const w of [972, 1612]) {
    const c = of(DAY, [6 * HOUR, 4 * HOUR], w);
    close(c.b - c.a, lensFor(w));
    assert.ok(c.x1 - c.b >= 98 && c.a > c.x0 && apart(c));
  }
});
