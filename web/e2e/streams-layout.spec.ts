import { test, expect } from '@playwright/test';
import { ABSENT_SHOWN, barrelFill, bar, curvePath, lagsInWindow, limited, LIMITS, silhouettes, streamBand, streamEtat } from '../src/lib/streams';

// The layout of the drawing of a Kafka Streams application (v33, figures 2a, 2c, 3a): pure functions, no server.

test('a list is cut at its limit and says how many are hidden', () => {
  expect(limited([1, 2, 3, 4], LIMITS.stores)).toEqual({ shown: [1, 2, 3, 4], hidden: 0 });
  expect(limited([1, 2, 3, 4, 5, 6, 7], LIMITS.stores)).toEqual({ shown: [1, 2, 3, 4], hidden: 3 });
});

test('up to 12 instances are all drawn, beyond that 8 silhouettes, the absent ones at most 3', () => {
  expect(silhouettes(2, 1)).toEqual({ drawn: 2, more: 0, absentDrawn: 1, absentMore: 0 });
  expect(silhouettes(10, 2)).toEqual({ drawn: 10, more: 0, absentDrawn: 2, absentMore: 0 });
  expect(silhouettes(47, 3)).toEqual({ drawn: 8, more: 39, absentDrawn: 3, absentMore: 0 });
  expect(silhouettes(47, 6)).toEqual({ drawn: 8, more: 39, absentDrawn: ABSENT_SHOWN, absentMore: 3 });
});

test('the curve of a lag spans the box, rises to the top, and is empty under two points', () => {
  expect(curvePath([{ at: 0, lag: 5 }], 100, 20)).toBe('');
  expect(curvePath([{ at: 0, lag: 0 }, { at: 10, lag: 10 }], 100, 20)).toBe('M0.0,20.0 L100.0,0.0');
  expect(curvePath([{ at: 0, lag: 7 }, { at: 10, lag: 7 }], 100, 20)).toBe('M0.0,10.0 L100.0,10.0');
});

test('a barrel is filled by the share of the largest, and an unknown size is not zero', () => {
  expect(barrelFill(62, 62)).toBe(1);
  expect(barrelFill(31, 62)).toBe(0.5);
  expect(barrelFill(0, 0)).toBe(0);
  expect(barrelFill(null, 62)).toBeNull();
});

test('the bar of an instance depends on its share, not on how many partitions the application has', () => {
  expect(bar(12, 6, 18, 90)).toEqual({ read: 60, rep: 30 });
  expect(bar(120, 60, 180, 90)).toEqual({ read: 60, rep: 30 });
  expect(bar(1, 1, 0, 90)).toEqual({ read: 0, rep: 0 });
});

// E4 review W1/W2: the screen judges nothing; `now` and `rising` are the server's whatever the window, `first` is the one of the points kept.
test('the lag of a window: the points and first follow the window, now and rising are the server\'s', () => {
  const H = 3600_000;
  const pts = [0, 1, 2, 3].map((i) => ({ at: i * H + 25 * 60_000, lag: [100, 800, 2600, 5000][i] }));
  const lags = [{ index: 0, known: true, first: 100, now: 5000, rising: true, points: pts }];
  const [six] = lagsInWindow(lags, 6 * H)!;
  expect(six.points).toHaveLength(4);
  const [one] = lagsInWindow(lags, 1 * H)!;
  expect(one.points.map((p) => p.lag)).toEqual([2600, 5000]);
  expect([one.first, one.now, one.rising]).toEqual([2600, 5000, true]);
  const [calm] = lagsInWindow([{ ...lags[0], rising: false }], 2 * H)!;
  expect([calm.first, calm.now, calm.rising]).toEqual([800, 5000, false]);
  const [blind] = lagsInWindow([{ ...lags[0], now_known: false }], 6 * H)!;
  expect([blind.rising, blind.now_known]).toEqual([false, false]);
});

test('the state of an application: stopped, then an anomaly, then an old reading, then a lag that rises, else nothing to report', () => {
  const base = { anomalies: [], members: 3, instances: { known: true }, lags: [{ rising: false }] } as never;
  expect(streamEtat(base, false)).toEqual({ niveau: 'ok', why: 'ok' });
  expect(streamEtat({ ...(base as object), lags: [{ rising: true }] } as never, false).why).toBe('rising');
  expect(streamEtat(base, true)).toEqual({ niveau: 'warn', why: 'stale' });
  expect(streamEtat({ ...(base as object), anomalies: [{}] } as never, true).why).toBe('anomaly');
  expect(streamEtat({ ...(base as object), members: 0 } as never, true)).toEqual({ niveau: 'bad', why: 'stopped' });
  // Members that were not read are not a stop.
  expect(streamEtat({ ...(base as object), members: 0, instances: { known: false } } as never, false).why).toBe('ok');
});

test('the strip says what is not known as unknown, never as zero', () => {
  const app = {
    subtopologies: [{}, {}], stores: [{}], anomalies: [], members: 2, lag: 0, lag_known: false,
    instances: { known: false, items: null }, lags: [], kept_state: undefined, estimates: null,
  } as never;
  const by = (a: never) => Object.fromEntries(streamBand(a).map((i) => [i.id, i]));
  const b = by(app);
  expect(b.instances.value).toBeNull();
  expect(b.lag.value).toBeNull();
  expect(b.kept.value).toBeNull();
  expect(b.restore.value).toBeNull();
  expect(b.subs.value).toBe(2);
  expect(b.anomalies).toMatchObject({ value: 0, niveau: 'ok' });
  const known = by({ ...(app as object), lag: 1500, lag_known: true, instances: { known: true, items: [{}, {}] }, members: 2, lags: [{ rising: true }], anomalies: [{}],
    estimates: [{ id: '', known: true, min_ms: 1000, max_ms: 5000 }], kept_state: { complete: true, all_approx: false, total: 42 } } as never);
  expect(known.instances).toMatchObject({ value: 2, niveau: 'ok' });
  expect(known.lag).toMatchObject({ value: 1500, niveau: 'warn', trend: 'up' });
  expect(known.restore.value).toBe(5000);
  expect(known.kept).toMatchObject({ value: 42, atLeast: false });
  expect(known.anomalies).toMatchObject({ value: 1, niveau: 'bad' });
  expect(by({ ...(app as object), subtopologies: [{}], stores: [] } as never).subs.value).toBeNull();
});
