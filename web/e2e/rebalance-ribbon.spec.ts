import { test, expect } from '@playwright/test';
import { causeKind, rebalanceRibbon } from '../src/lib/rebalanceRibbon';
import type { StoredEvent } from '../src/lib/api';

// The ribbon of the rebalances (v34, C4a.7): a pure reading of the events of the period, every date passed in; nothing reads the clock.

const H = 3_600_000;
const FROM = 1_000 * H;
const TO = FROM + 2 * H;

const causeOf = (e: StoredEvent) => `cause-${e.id}`;

const ev = (id: number, type: string, hi: number, details: Record<string, unknown> = {}, lo = hi): StoredEvent =>
  ({ id, type, ts_lo: lo, ts_hi: hi, severity: 'info', subject: 'g', details }) as StoredEvent;

test('an exact rebalance is a stroke from its start to its date, placed and sized over the period', () => {
  const r = rebalanceRibbon({ events: [ev(1, 'group_rebalanced', FROM + H, { duration_ms: H / 2, joined: ['a'], counted: true })], from: FROM, to: TO, now: TO, causeOf });
  expect(r.total).toBe(1); // the server says which count
  expect(r.strokes[0]).toMatchObject({ id: 1, x: 0.25, w: 0.25, kind: 'joined', open: false, exact: true, durMs: H / 2 });
  expect(r.last).toMatchObject({ from: FROM + H / 2, to: FROM + H, durMs: H / 2, kind: 'joined', open: false });
});

test('the causes are told as classes, the first sight and the moves included', () => {
  expect(causeKind(ev(1, 'group_rebalanced', TO, { baseline: true }))).toBe('first');
  expect(causeKind(ev(1, 'group_rebalanced', TO, { joined: ['a'], left: ['b'] }))).toBe('both');
  expect(causeKind(ev(1, 'group_rebalanced', TO, { left: ['b'] }))).toBe('left');
  expect(causeKind(ev(1, 'group_rebalanced', TO, {}))).toBe('moved');
});

test('a change seen between two captures spans them, with no duration; the exact ones win when the stream gave some', () => {
  const seen = ev(2, 'group_members_changed', FROM + H, { joined: ['a'] }, FROM + H - 60_000);
  const only = rebalanceRibbon({ events: [seen], from: FROM, to: TO, now: TO, causeOf });
  expect(only.strokes[0]).toMatchObject({ id: 2, exact: false, durMs: undefined, from: FROM + H - 60_000, to: FROM + H });
  const both = rebalanceRibbon({ events: [seen, ev(3, 'group_rebalanced', FROM + H / 2, { duration_ms: 1000 })], from: FROM, to: TO, now: TO, causeOf });
  expect(both.strokes.map((s) => s.id)).toEqual([3]);
});

test('a stroke is cut at the bounds of the period and one outside it is left out', () => {
  const r = rebalanceRibbon({
    events: [ev(1, 'group_rebalanced', FROM + H / 4, { duration_ms: H / 2 }), ev(2, 'group_rebalanced', FROM - H, { duration_ms: 1000 }), ev(3, 'group_rebalanced', TO + H, { duration_ms: 1000 })],
    from: FROM,
    to: TO,
    now: TO, causeOf,
  });
  expect(r.strokes.map((s) => s.id)).toEqual([1]);
  expect(r.strokes[0].x).toBe(0);
  expect(r.strokes[0].w).toBeCloseTo(0.125, 10);
});

test('the rebalance in progress ends at the clock and is the last; without a start it is given the margin of a capture', () => {
  const done = ev(1, 'group_rebalanced', FROM + H / 2, { duration_ms: 1000 });
  const known = rebalanceRibbon({ events: [done], from: FROM, to: TO, open: { since: FROM + H, cause: 'x' }, now: FROM + 1.5 * H, causeOf });
  expect(known.strokes.map((s) => s.open)).toEqual([false, true]);
  expect(known.strokes[1]).toMatchObject({ x: 0.5, w: 0.25, to: FROM + 1.5 * H });
  expect(known.last).toMatchObject({ open: true, cause: 'x', durMs: undefined });
  const unknown = rebalanceRibbon({ events: [], from: FROM, to: TO, open: { cause: 'y' }, now: TO, causeOf });
  expect(unknown.strokes[0]).toMatchObject({ open: true, from: TO - 15_000, to: TO });
  expect(unknown.total).toBe(1);
});

test('nothing in the period: no stroke, no last; a list cut says so', () => {
  const r = rebalanceRibbon({ events: [], from: FROM, to: TO, now: TO, causeOf, cut: true });
  expect(r).toMatchObject({ strokes: [], total: 0, cut: true });
  expect(r.last).toBeUndefined();
});
