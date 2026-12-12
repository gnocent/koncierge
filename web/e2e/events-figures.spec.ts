import { test, expect } from '@playwright/test';
import { eventFigures } from '../src/lib/eventsFigures';
import type { EventGroup } from '../src/lib/api';

// v34 E2.10: the figures of the band of the events, outside the browser (pure function, the bounds are given).
const FROM = 0;
const TO = 2400;
const g = (o: Partial<EventGroup>): EventGroup => ({ ts_lo: 0, ts_hi: 100, type: 'leader_changed', severity: 'info', count: 1, subject: 'a/0', ...o });

test.describe('the figures of the events band', () => {
  test('nothing read: all at zero', () => {
    for (const none of [null, undefined, []]) {
      const f = eventFigures(none, FROM, TO, 4);
      expect(f).toMatchObject({ events: 0, severe: 0, warn: 0, objects: 0, notified: 0, gaps: 0 });
      expect(f.series.events).toEqual([0, 0, 0, 0]);
    }
  });
  test('the events are the sum of the groups, by gravity, and the objects are distinct', () => {
    const f = eventFigures([g({ count: 3, severity: 'severe', subject: 'a/0' }), g({ count: 2, severity: 'warn', subject: 'a/0' }), g({ subject: 'b' })], FROM, TO, 4);
    expect(f).toMatchObject({ events: 6, severe: 3, warn: 2, objects: 2 });
  });
  test('a gap of the log is a gap, not an event nor an object', () => {
    const f = eventFigures([g({ type: 'metadata_log_gap', count: 1, subject: 'cluster' }), g({ type: 'metadata_log_gap', count: 5, subject: 'x' })], FROM, TO, 4);
    expect(f).toMatchObject({ gaps: 1, events: 5, objects: 1 });
  });
  test('a rule counts for the events it notified for, at most those of the line', () => {
    const rule = (events?: number) => ({ rule: 'r', channels: [], ...(events === undefined ? {} : { events }) });
    const f = eventFigures([g({ count: 10, notified: [rule(4), rule(7)] }), g({ count: 2, notified: [rule()] }), g({ count: 3, notified: [rule(9)] }), g({ count: 5 })], FROM, TO, 4);
    expect(f.notified).toBe(7 + 2 + 3);
  });
  test('the series put each group in its cell; the end of the period falls in the last one; what is outside is not drawn', () => {
    const f = eventFigures([g({ ts_hi: 0, count: 1 }), g({ ts_hi: 700, count: 2, severity: 'severe' }), g({ ts_hi: TO, count: 4, severity: 'warn' }), g({ ts_hi: TO + 1, count: 8 }), g({ ts_hi: -1, count: 16 })], FROM, TO, 4);
    expect(f.series.events).toEqual([1, 2, 0, 4]);
    expect(f.series.severe).toEqual([0, 2, 0, 0]);
    expect(f.series.warn).toEqual([0, 0, 0, 4]);
    expect(f.events).toBe(31);
  });
  test('an empty period draws nothing and still counts', () => {
    const f = eventFigures([g({ count: 2 })], 100, 100, 3);
    expect(f.events).toBe(2);
    expect(f.series.events).toEqual([0, 0, 0]);
  });
});
