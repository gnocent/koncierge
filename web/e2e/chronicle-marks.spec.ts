import { test, expect } from '@playwright/test';
import { MARK_COLOURS, boundsOf, gestureOf, hasSpan, marksIn, startOf, whenKind, marksOf, parseMarksScope, pilesOf, PILE_PX } from '../src/lib/marks';
import { beforeObject } from '../src/lib/justBefore';
import type { ChronicleItem } from '../src/lib/api/chronicle';

// The marks of a curve (v33, lot D4a), outside the browser: marks.ts imports types only.
const topic = { kind: 'topic', name: 'payments.orders' };
const it = (o: Partial<ChronicleItem>): ChronicleItem => ({ source: 'event', ts: 1000, object: topic, relation: 'self', ...o });

test.describe('the marks of a curve', () => {
  test('the address decides the scope, and a curve carries nothing unless it is asked', () => {
    expect(parseMarksScope('self')).toBe('self');
    expect(parseMarksScope('near')).toBe('near');
    expect(parseMarksScope('none')).toBe('none');
    // The default is the object and its neighbours (the choice validated for v33); only `none` turns the marks off.
    for (const v of [null, undefined, '', 'all', 'NEAR']) expect(parseMarksScope(v)).toBe('near');
  });

  test('each element becomes a kind with its own colour: a declared change is not a note, a rebalancing is no mark', () => {
    const marks = marksOf(
      {
        items: [
          it({ type: 'topic_config_changed', ref: 1, ts: 10 }),
          it({ source: 'gesture', type: 'action.topic.config', ref: 2, ts: 20, actor: 'alice' }),
          it({ source: 'annotation', type: 'change', ref: 3, ts: 30 }),
          it({ source: 'annotation', type: 'note', ref: 4, ts: 40 }),
          it({ source: 'episode', type: 'lag', ref: 5, ts: 50 }),
          it({ source: 'operation', ref: 6, ts: 60 }),
          it({ source: 'job', ref: 7, ts: 70 }),
          it({ type: 'replicas_changed', ref: 8, ts: 80 }),
          it({ source: 'gap', ts: 90 }),
          // What the server really sends for a hole: an event whose relation is gap.
          it({ relation: 'gap', ref: 10, ts: 95 }),
          // The rebalancing of a group is the blue zone of the curve, not a mark.
          it({ type: 'group_rebalanced', ref: 9, ts: 85 }),
        ],
      },
      'self',
    );
    // A reassignment of replicas is marked on a topic (ts 80, last of the list).
    expect(marks.map((m) => m.kind)).toEqual(['change', 'gesture', 'declared', 'note', 'alert', 'operation', 'job', 'change']);
    expect(new Set(marks.map((m) => MARK_COLOURS[m.kind])).size).toBe(7);
    expect(marks[1].actor).toBe('alice');
    expect(marks.map((m) => m.key)).toContain('event:8');
    expect(marks.map((m) => m.key)).not.toContain('event:9');
    expect(marks.map((m) => m.key)).not.toContain('event:10');
  });

  test('on the object only, or with its neighbours; none gives nothing; the order is the oldest first', () => {
    const items = [
      it({ ref: 1, ts: 300 }),
      it({ ref: 2, ts: 100, relation: 'read_by', object: { kind: 'group', name: 'billing' } }),
      it({ ref: 3, ts: 200, relation: 'cluster', object: { kind: 'cluster', name: '' } }),
    ];
    expect(marksOf({ items }, 'none')).toEqual([]);
    expect(marksOf(null, 'near')).toEqual([]);
    expect(marksOf({ items }, 'self').map((m) => m.at)).toEqual([200, 300]);
    const near = marksOf({ items }, 'near');
    expect(near.map((m) => [m.at, m.near])).toEqual([[100, true], [200, false], [300, false]]);
    expect(marksIn(near, 150, 250).map((m) => m.at)).toEqual([200]);
  });

  test('a window keeps what overlaps it, and a span is placed at its start', () => {
  const [m] = marksOf({ items: [it({ source: 'annotation', type: 'change', ref: 1, ts_lo: 1400, ts: 1800 })] }, 'self');
  // Announced 1400 to 1800, window 1500 to 1600: it overlaps, though its end is outside.
  expect(marksIn([m], 1500, 1600)).toHaveLength(1);
  expect(marksIn([m], 1900, 2000)).toHaveLength(0);
  expect(marksIn([m], 1000, 1300)).toHaveLength(0);
  expect(pilesOf([m], (ms) => ms)[0].x).toBe(1400);
});

test('a problem or alert is placed on the object that its elements name', () => {
  expect(beforeObject('retention_risk', undefined, [{ name: 'billing' }], 1)).toEqual({ kind: 'group', name: 'billing' });
  expect(beforeObject('broker_lost', '3', [{ name: 'payments.orders' }], 1)).toEqual({ kind: 'broker', name: '3' });
  expect(beforeObject('broker_lost', '3', [{ name: 'a' }, { name: 'b' }], 2)).toEqual({ kind: 'broker', name: '3' });
});

test('a date seen late keeps its two bounds, and an instant has no lower one', () => {
    const [late, instant] = marksOf({ items: [it({ ref: 1, ts: 900, ts_lo: 700 }), it({ ref: 2, ts: 950 })] }, 'self');
    expect([late.from, late.at]).toEqual([700, 900]);
    expect([instant.from, instant.at]).toEqual([0, 950]);
    // An annotation of one instant carries the same date on both bounds: no interval.
    expect(marksOf({ items: [it({ source: 'annotation', type: 'note', ref: 3, ts_lo: 500, ts: 500 })] }, 'self')[0].from).toBe(0);
  });

  test('marks closer than 28 px make one pile, and a long run of close marks is one pile', () => {
    const marks = marksOf({ items: [10, 30, 50, 120, 400, 420].map((ts, i) => it({ ref: i + 1, ts })) }, 'self');
    const piles = pilesOf(marks, (ms) => ms);
    expect(PILE_PX).toBe(28);
    // 10, 30, 50: each within 28 px of the one before (the run is one pile); 120 alone; 400 and 420 together.
    expect(piles.map((p) => p.marks.length)).toEqual([3, 1, 2]);
    expect(piles.map((p) => p.x)).toEqual([10, 120, 400]);
    // Exactly 28 px apart: told apart.
    expect(pilesOf(marksOf({ items: [it({ ref: 1, ts: 0 }), it({ ref: 2, ts: 28 })] }, 'self'), (ms) => ms).length).toBe(2);
  });
});

test.describe('the date and the title of a mark', () => {
  const kinds = (o: Partial<ChronicleItem>) => marksOf({ items: [it({ ts: 2000, ts_lo: 1000, ...o })] }, 'near')[0];

  test('only what a person announced has a span: an event seen after a gap, an alert, an operation sit at their date', () => {
    expect(hasSpan(kinds({ source: 'annotation', type: 'change' }))).toBe(true);
    expect(startOf(kinds({ source: 'annotation', type: 'note' }))).toBe(1000);
    for (const o of [{ type: 'topic_config_changed' }, { source: 'episode', type: 'lag' }, { source: 'operation', type: 'x' }]) {
      const m = kinds(o);
      expect(hasSpan(m)).toBe(false);
      expect(startOf(m)).toBe(2000);
    }
  });

  test('what goes on is said "since", an event "between", a closed span "from to"', () => {
    expect(whenKind(kinds({ source: 'episode', type: 'lag', ongoing: true }))).toBe('since');
    expect(whenKind(kinds({ source: 'episode', type: 'lag' }))).toBe('span');
    expect(whenKind(kinds({ type: 'topic_config_changed' }))).toBe('between');
    expect(whenKind(kinds({ ts_lo: 0 }))).toBe('instant');
  });

  test('the bounds of a pile are its oldest and its newest date, whatever the order', () => {
    expect(boundsOf([{ at: 1430 }, { at: 1410 }, { at: 1420 }])).toEqual({ from: 1410, to: 1430 });
  });

  test('the gesture is the action of the audit trail: its outcome is said, the prefix "action." is not a word of the title', () => {
    expect(gestureOf('action.topic.config')).toEqual({ kind: 'topic.config', outcome: '' });
    expect(gestureOf('action.failed.offsets.reset')).toEqual({ kind: 'offsets.reset', outcome: 'failed' });
    expect(gestureOf('action.started.topic.delete')).toEqual({ kind: 'topic.delete', outcome: 'started' });
    expect(gestureOf('action.partial.topic.config')).toEqual({ kind: 'topic.config', outcome: 'partial' });
    expect(gestureOf('topic.create')).toEqual({ kind: 'topic.create', outcome: '' });
  });
});
