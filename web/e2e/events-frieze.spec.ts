import { test, expect } from '@playwright/test';
import { eventsFriezeOf, genreOf, groupKey, isGap, landmarksOf } from '../src/lib/eventsFrieze';
import type { EventGroup } from '../src/lib/api';

// v34 E2.5: the frieze of the events, outside the browser (pure function, the bounds are given).
const FROM = 1_000_000;
const TO = FROM + 1_000_000;
const group = (type: string, subject: string, at: number, o: Partial<EventGroup> = {}): EventGroup => ({ ts_lo: 0, ts_hi: at, type, severity: 'info', count: 1, subject, ...o });

test.describe('the frieze of the events', () => {
  test('nothing: no line, no gap, five graduations from the start to the end', () => {
    const f = eventsFriezeOf([], FROM, TO);
    expect(f.lines).toEqual([]);
    expect(f.gaps).toEqual([]);
    expect(f.marks).toBe(0);
    expect(f.ticks.map((k) => k.pct)).toEqual([0, 25, 50, 75, 100]);
    expect(f.ticks[0].at).toBe(FROM);
    expect(f.ticks[4].at).toBe(TO);
  });
  test('one line for each object, in the order they first appear, the marks at their place on the period', () => {
    const f = eventsFriezeOf([group('leader_changed', '3', FROM + 500_000), group('isr_shrunk', 't/0', FROM + 250_000, { severity: 'warn' }), group('leader_changed', '3', FROM + 100_000)], FROM, TO);
    expect(f.lines.map((l) => l.subject)).toEqual(['3', 't/0']);
    expect(f.lines[0].marks.map((m) => m.pct)).toEqual([50, 10]);
    expect(f.lines[1].marks[0]).toMatchObject({ pct: 25, severity: 'warn', genre: 'alert', type: 'isr_shrunk', count: 1 });
    expect(f.marks).toBe(3);
  });
  test('the mark carries the count of the group and the key the page tells its lines by', () => {
    const f = eventsFriezeOf([group('broker_left', '4', FROM + 10, { count: 4, severity: 'severe' })], FROM, TO);
    expect(f.lines[0].marks[0]).toMatchObject({ count: 4, severity: 'severe', genre: 'operation', id: `${FROM + 10}:broker_left` });
    expect(groupKey({ ts_lo: FROM, ts_hi: FROM, type: 'isr_shrunk' })).toBe(`${FROM}:isr_shrunk:exact`);
    expect(groupKey({ ts_lo: 0, ts_hi: FROM, type: 'isr_shrunk' })).toBe(`${FROM}:isr_shrunk`);
  });
  test('the genre comes from the kind of event, an alert for what is none of the others', () => {
    expect(genreOf('leader_changed')).toBe('leader');
    expect(genreOf('topic_config_changed')).toBe('config');
    expect(genreOf('reassignment_started')).toBe('operation');
    expect(genreOf('isr_shrunk')).toBe('alert');
    expect(genreOf('a_kind_not_known_yet')).toBe('alert');
  });
  test('a gap of the log is a stretch, not a mark, and no line of its own', () => {
    const gap = group('metadata_log_gap', 'c1', FROM + 300_000, { ts_lo: FROM + 200_000, severity: 'warn' });
    expect(isGap(gap)).toBe(true);
    expect(isGap({ ...gap, count: 2 })).toBe(false);
    const f = eventsFriezeOf([gap], FROM, TO);
    expect(f.lines).toEqual([]);
    expect(f.marks).toBe(0);
    expect(f.gaps).toEqual([{ left: 20, width: 10, from: FROM + 200_000, to: FROM + 300_000 }]);
    // Several gaps summed up in one group are an event of the journal like another.
    expect(eventsFriezeOf([{ ...gap, count: 2 }], FROM, TO).lines).toHaveLength(1);
  });
  test('a date outside the bounds is held at the edge, and a null period does not divide by zero', () => {
    const f = eventsFriezeOf([group('leader_changed', '3', FROM - 5), group('leader_changed', '3', TO + 5)], FROM, TO);
    expect(f.lines[0].marks.map((m) => m.pct)).toEqual([0, 100]);
    expect(eventsFriezeOf([group('leader_changed', '3', FROM)], FROM, FROM).lines[0].marks[0].pct).toBe(0);
  });
  test('two landmarks: the oldest severe group and the oldest reassignment, in the order of the time, none when there is none', () => {
    const gs = [group('isr_shrunk', 't/0', FROM + 800_000, { severity: 'severe' }), group('reassignment_started', 't/0', FROM + 400_000), group('isr_shrunk', 't/0', FROM + 600_000, { severity: 'severe' }), group('reassignment_started', 't/1', FROM + 700_000)];
    expect(landmarksOf(gs, FROM, TO)).toEqual([
      { kind: 'reassign', at: FROM + 400_000, pct: 40 },
      { kind: 'incident', at: FROM + 600_000, pct: 60 },
    ]);
    expect(landmarksOf([group('leader_changed', '3', FROM + 10)], FROM, TO)).toEqual([]);
    expect(landmarksOf([], FROM, TO)).toEqual([]);
  });
});
