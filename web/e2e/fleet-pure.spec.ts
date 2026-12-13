import { test, expect } from '@playwright/test';
import { fleetIndicators } from '../src/lib/fleetIndicators';
import { fleetViewOf, openedOf, viewParams } from '../src/lib/fleetAddress';

// The address of the home of the fleet (v34, lot H1), outside the browser.
const q = (s: string) => new URLSearchParams(s);

test.describe('the view and the open cluster of the home, read from the address and written back', () => {
  test('as=table wins, then dense=1, else Control (v35 R1: the default view; the old as=synthese leads there too)', () => {
    expect(fleetViewOf(q(''))).toBe('controle');
    expect(fleetViewOf(q('as=synthese'))).toBe('controle');
    expect(fleetViewOf(q('as=full'))).toBe('full');
    expect(fleetViewOf(q('dense=1'))).toBe('dense');
    expect(fleetViewOf(q('as=table'))).toBe('table');
    expect(fleetViewOf(q('as=table&dense=1'))).toBe('table');
    expect(fleetViewOf(q('dense=0&as=cards'))).toBe('controle');
  });

  test('the view at its default leaves no parameter, the others write theirs', () => {
    expect(viewParams('controle')).toEqual({ dense: null, as: null });
    expect(viewParams('full')).toEqual({ dense: null, as: 'full' });
    expect(viewParams('dense')).toEqual({ dense: '1', as: null });
    expect(viewParams('table')).toEqual({ dense: null, as: 'table' });
  });

  test('the open cluster is the cluster parameter, or null', () => {
    expect(openedOf(q('cluster=flotte'))).toBe('flotte');
    expect(openedOf(q(''))).toBeNull();
    expect(openedOf(q('cluster='))).toBeNull();
  });
});

// The six indicators of the home.
const counts = (severe = 0, warn = 0, info = 0, upcoming = 0) => ({ severe, warn, info, upcoming });
const item = (id: string, state: 'ok' | 'unreachable' | 'never' | 'reading' | 'failed', c = counts()) => ({ id, state, counts: c });
const totals = (clusters: number, c = counts(), unreachable = 0, never = 0) => ({ ...c, clusters, unreachable, never, reading: 0, failed: 0 });
const by = (xs: ReturnType<typeof fleetIndicators>) => Object.fromEntries(xs.map((x) => [x.id, x]));

test.describe('the six indicators of the home', () => {
  test('no cluster: zeros, no share, no target', () => {
    const r = fleetIndicators(totals(0), [], []);
    expect(r.map((x) => x.id)).toEqual(['clusters', 'severe', 'warn', 'info', 'upcoming', 'unreachable']);
    expect(r.every((x) => x.value === 0 && x.first === null && x.parts.every((p) => p.share === 0))).toBe(true);
    expect(by(r).severe.niveau).toBe('ok');
    expect(by(r).warn.niveau).toBe('ok');
    expect(by(r).clusters.niveau).toBeUndefined();
  });

  test('everything healthy: ok at zero for the two levels, the clusters share by environment', () => {
    const r = by(fleetIndicators(totals(4), [{ environment: 'production', clusters: 3, severe: 0, unreadable: 0 }, { environment: 'none', clusters: 1, severe: 0, unreadable: 0 }], [item('a', 'ok'), item('b', 'ok')]));
    expect(r.severe.niveau).toBe('ok');
    expect(r.info.niveau).toBeUndefined();
    expect(r.unreachable.niveau).toBeUndefined();
    expect(r.clusters.parts).toEqual([{ key: 'production', share: 0.75 }, { key: 'none', share: 0.25 }]);
  });

  test('levels carry their share of the findings, their level and the first cluster in the server order; a lost cluster counts', () => {
    const items = [item('a', 'ok', counts(0, 1, 0, 2)), item('b', 'unreachable'), item('c', 'ok', counts(2, 0, 1, 0)), item('d', 'never')];
    const r = by(fleetIndicators(totals(4, counts(2, 1, 1, 2), 1, 1), [], items));
    expect(r.severe).toMatchObject({ value: 2, niveau: 'bad', first: 'c' });
    expect(r.severe.parts[0].share).toBeCloseTo(2 / 6);
    expect(r.warn).toMatchObject({ value: 1, niveau: 'warn', first: 'a' });
    expect(r.upcoming).toMatchObject({ value: 2, first: 'a' });
    expect(r.unreachable).toMatchObject({ value: 2, first: 'b' });
    expect(r.unreachable.parts[0].share).toBe(0.5);
  });
});
