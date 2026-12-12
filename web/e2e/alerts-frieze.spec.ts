import { test, expect } from '@playwright/test';
import { friezeOf, friezeSpan, FRIEZE_SPANS } from '../src/lib/alertsFrieze';
import type { FollowedAlert } from '../src/lib/api';

// v34 E1.9: the frieze of the alerts that go on, outside the browser (pure function, the instant is given).
const NOW = 10_000_000_000;
const H = 3_600_000;
const alert = (id: string, hoursAgo: number, o: Record<string, unknown> = {}): FollowedAlert => ({ id, severity: 'warn', since: NOW - hoursAgo * H, ...o }) as unknown as FollowedAlert;
const link = (root: string) => ({ root, root_episode: 1, root_kind: 'x', touch: 1, of: 1, held: [], held_more: [], ended: false });

test.describe('the frieze of the alerts', () => {
  test('nothing: no line, no link, the shortest period', () => {
    const f = friezeOf([], NOW, false);
    expect(f.rows).toEqual([]);
    expect(f.links).toEqual([]);
    expect(f.span).toBe(FRIEZE_SPANS[0]);
  });
  test('the period is the shortest that holds the oldest alert, and the longest cuts what is older', () => {
    expect(friezeSpan([alert('a', 0.5), alert('b', 5)], NOW)).toBe(6 * H);
    expect(friezeSpan([alert('a', 24)], NOW)).toBe(24 * H);
    expect(friezeSpan([alert('a', 24.1)], NOW)).toBe(7 * 24 * H);
    expect(friezeSpan([alert('a', 24 * 40)], NOW)).toBe(15 * 24 * H);
  });
  test('a segment goes from the start of the alert to the right edge, still open', () => {
    const f = friezeOf([alert('a', 6), alert('b', 3)], NOW, false);
    expect(f.span).toBe(6 * H);
    expect(f.rows[0]).toMatchObject({ id: 'a', left: 0, cutLeft: false });
    expect(f.rows[1].left).toBeCloseTo(50);
    for (const r of f.rows) expect(r.left + r.width).toBeCloseTo(100);
  });
  test('an alert as young as now keeps a visible segment, one older than the period is cut on the left', () => {
    const young = friezeOf([alert('a', 0)], NOW, false).rows[0];
    expect(young.width).toBeGreaterThan(0);
    expect(young.left + young.width).toBeCloseTo(100);
    const cut = friezeOf([alert('a', 24 * 40), alert('b', 1)], NOW, false).rows[0];
    expect(cut).toMatchObject({ left: 0, width: 100, cutLeft: true });
  });
  test('a given period is kept, so that several friezes share one scale', () => {
    const f = friezeOf([alert('a', 1)], NOW, false, 24 * H);
    expect(f.span).toBe(24 * H);
    expect(f.rows[0].left).toBeCloseTo((23 / 24) * 100);
  });
  test('a mute source freezes every line', () => {
    expect(friezeOf([alert('a', 1)], NOW, true).rows.every((r) => r.mute)).toBe(true);
    expect(friezeOf([alert('a', 1)], NOW, false).rows.every((r) => !r.mute)).toBe(true);
  });
  test('the foot has five graduations, from the start of the period to now', () => {
    const f = friezeOf([alert('a', 24)], NOW, false);
    expect(f.ticks.map((t) => t.pct)).toEqual([0, 25, 50, 75, 100]);
    expect(f.ticks[0].ago).toBe(24 * H);
    expect(f.ticks[4].ago).toBe(0);
  });
  test('a cause leads to its consequence, read from either end, once, at the start of the consequence', () => {
    const root = alert('r', 6);
    const effect = alert('e', 3, { link: link('r') });
    const both = friezeOf([root, effect], NOW, false);
    expect(both.links).toEqual([{ from: 0, to: 1, x: both.rows[1].left }]);
    // The root names its consequence and the consequence names its root: still one link.
    const named = friezeOf([{ ...root, linked: [{ alert: 'e', kind: 'x', touch: 1, of: 1, held: [], taken: false }] } as FollowedAlert, effect], NOW, false);
    expect(named.links).toHaveLength(1);
    // Only the root names it.
    const rootOnly = friezeOf([{ ...root, linked: [{ alert: 'e', kind: 'x', touch: 1, of: 1, held: [], taken: false }] } as FollowedAlert, alert('e', 3)], NOW, false);
    expect(rootOnly.links).toHaveLength(1);
  });
  test('a link whose other end is not shown, or that names itself, is not drawn', () => {
    expect(friezeOf([alert('e', 3, { link: link('gone') })], NOW, false).links).toEqual([]);
    expect(friezeOf([alert('e', 3, { link: link('e') })], NOW, false).links).toEqual([]);
  });
  test('the cause may come after the consequence in the list', () => {
    const f = friezeOf([alert('e', 3, { link: link('r') }), alert('r', 6)], NOW, false);
    expect(f.links).toEqual([{ from: 1, to: 0, x: f.rows[0].left }]);
  });
});
