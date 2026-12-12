import { test, expect } from '@playwright/test';
import { silencesFrieze, SILENCE_DAYS } from '../src/lib/silencesFrieze';
import type { AlertSilence } from '../src/lib/api/alerts';

// v34 E1.30: the silences on a frieze of 7 days, outside the browser (pure function, the instant is given).
const NOW = 10_000_000_000;
const D = 86_400_000;
const H = 3_600_000;
const sil = (id: number, startAgo: number, endIn: number, o: Partial<AlertSilence> = {}): AlertSilence => ({
  id,
  cluster: 'banc',
  object: 'legacy-events',
  until: NOW + endIn,
  author: 'ops',
  reason: 'migration',
  created: NOW - startAgo,
  ...o,
});

test.describe('the silences on a frieze', () => {
  test('nothing: no line', () => {
    expect(SILENCE_DAYS).toBe(7);
    expect(silencesFrieze(null, NOW)).toEqual([]);
    expect(silencesFrieze([], NOW)).toEqual([]);
  });
  test('a silence inside the window: its object, reason, start and end, and its place in %', () => {
    const [l] = silencesFrieze([sil(1, 3.5 * D, -2.5 * D)], NOW);
    expect(l).toMatchObject({ id: 1, object: 'legacy-events', reason: 'migration', author: 'ops', start: NOW - 3.5 * D, end: NOW - 2.5 * D, ended: true, running: false, outside: false, cutLeft: false });
    expect(l.left).toBeCloseTo(50, 6);
    expect(l.width).toBeCloseTo((1 / 7) * 100, 6);
  });
  test('a silence that goes on is cut at the right edge', () => {
    const [l] = silencesFrieze([sil(1, 1 * D, 3 * D)], NOW);
    expect(l.running).toBe(true);
    expect(l.ended).toBe(false);
    expect(l.left).toBeCloseTo((6 / 7) * 100, 6);
    expect(l.left + l.width).toBeCloseTo(100, 6);
  });
  test('a silence that began before the window is cut at the left edge', () => {
    const [l] = silencesFrieze([sil(1, 10 * D, -6 * D)], NOW);
    expect(l.cutLeft).toBe(true);
    expect(l.left).toBe(0);
    expect(l.width).toBeCloseTo((1 / 7) * 100, 6);
  });
  test('a silence over before the window, or not begun, is a line with no segment', () => {
    const lines = silencesFrieze([sil(1, 12 * D, -9 * D), sil(2, -1 * H, 2 * H)], NOW);
    expect(lines).toHaveLength(2);
    for (const l of lines) expect(l).toMatchObject({ outside: true, left: 0, width: 0 });
    expect(lines.find((l) => l.id === 1)?.ended).toBe(true);
    expect(lines.find((l) => l.id === 2)?.running).toBe(true);
  });
  test('a very short silence keeps a visible width, and stays inside the frieze', () => {
    const [l] = silencesFrieze([sil(1, 1_000, 0)], NOW);
    expect(l.width).toBeGreaterThan(0.5);
    expect(l.left + l.width).toBeLessThanOrEqual(100 + 1e-9);
  });
  test('no object is the whole cluster (empty); the lines are ordered by their end, the latest first', () => {
    const lines = silencesFrieze([sil(1, 2 * D, -1 * D, { object: undefined, reason: undefined }), sil(2, 1 * D, 5 * H)], NOW);
    expect(lines.map((l) => l.id)).toEqual([2, 1]);
    expect(lines[1]).toMatchObject({ object: '', reason: '' });
  });
});
