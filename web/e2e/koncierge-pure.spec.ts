import { test, expect } from '@playwright/test';
import { healthIndicators } from '../src/lib/konciergeIndicators';
import type { KonciergeHealth } from '../src/lib/api';

// The indicators of the health of Koncierge (v34, lot H2), outside the browser.
const cell = (level: string) => ({ source: 'metadata', state: 'ok', level, age_ms: 0 });
const cluster = (id: string, ...levels: string[]) => ({ id, name: id, level: 'ok', cells: levels.map(cell) });
const res = (o: Record<string, unknown> = {}) => ({ at: 1, heap_bytes: 5e7, sys_bytes: 0, goroutines: 9, volume_known: true, volume_total: 100, volume_free: 50, used_ratio: 0.5, meta_bytes: 0, per_day_bytes: 0, growth_7d_bytes: 0, projection_days: -1, level: 'ok', ...o });
const health = (clusters: ReturnType<typeof cluster>[], errors: { count: number }[] = [], resources: unknown = res()) => ({ started_at: 0, clusters, errors, resources }) as unknown as KonciergeHealth;
const by = (h: KonciergeHealth) => Object.fromEntries(healthIndicators(h).map((x) => [x.id, x]));

test.describe('the indicators of the health of Koncierge', () => {
  test('nothing to watch: no source out of limits, everything ok, the order of the screen', () => {
    const r = healthIndicators(health([]));
    expect(r.map((x) => x.id)).toEqual(['sources', 'volume', 'days', 'memory', 'errors']);
    expect(by(health([])).sources).toMatchObject({ value: 0, of: 0, niveau: 'ok', first: null });
    expect(by(health([])).errors).toMatchObject({ value: 0, niveau: 'ok' });
  });

  test('the sources out of limits are counted over those that are judged; the grey ones are not', () => {
    const s = by(health([cluster('a', 'ok', 'none'), cluster('b', 'ok', 'warn', 'ok'), cluster('c', 'bad', 'none')])).sources;
    expect(s).toMatchObject({ value: 2, of: 5, niveau: 'bad', first: 'b' });
    expect(by(health([cluster('a', 'warn')])).sources.niveau).toBe('warn');
  });

  test('the volume says the percent used, orange from 85, red from 95; unknown has no level', () => {
    const v = (ratio: number) => by(health([], [], res({ used_ratio: ratio }))).volume;
    expect(v(0.84)).toMatchObject({ value: 84, niveau: 'ok' });
    expect(v(0.85).niveau).toBe('warn');
    expect(v(0.95).niveau).toBe('bad');
    expect(by(health([], [], res({ volume_known: false }))).volume).toMatchObject({ value: null, niveau: undefined });
  });

  test('the days kept: red under a day, ok otherwise, -1 for no end in sight, unknown without a level', () => {
    const d = (days: number, known = true) => by(health([], [], res({ projection_days: days, volume_known: known }))).days;
    expect(d(0.5)).toMatchObject({ value: 0.5, niveau: 'bad' });
    expect(d(30)).toMatchObject({ value: 30, niveau: 'ok' });
    expect(d(-1)).toMatchObject({ value: -1, niveau: 'ok' });
    expect(d(3, false)).toMatchObject({ value: null, niveau: undefined });
  });

  test('the memory is the heap, without a level; the errors add the counts of the groups', () => {
    expect(by(health([])).memory.value).toBe(5e7);
    expect(by(health([])).memory.niveau).toBeUndefined();
    expect(by(health([], [{ count: 3 }, { count: 4 }])).errors).toMatchObject({ value: 7, niveau: 'warn' });
  });

  test('without a measure of the resources, only the sources and the errors', () => {
    expect(healthIndicators(health([], [], null)).map((x) => x.id)).toEqual(['sources', 'errors']);
    expect(healthIndicators(health([], [], res({ at: 0 }))).map((x) => x.id)).toEqual(['sources', 'errors']);
  });
});
