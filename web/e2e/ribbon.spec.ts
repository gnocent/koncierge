import { test, expect } from '@playwright/test';
import { durationOf, LANES_SHOWN, ribbonOf } from '../src/lib/ribbon';
import type { ChronicleItem } from '../src/lib/api/chronicle';

// The ribbon of the Activity tab (v33, lot D4a), outside the browser: ribbon.ts imports types only. Window 0 to 1000 ms on 1000 px: one ms a pixel.
const obj = { kind: 'topic', name: 'orders' };
const it = (o: Partial<ChronicleItem> & { name?: string; kind?: string }): ChronicleItem => {
  const { name, kind, ...rest } = o;
  return { source: 'event', type: 'topic_config_changed', ts: 500, relation: name ? 'read_by' : 'self', object: { kind: kind ?? 'group', name: name ?? '' } as ChronicleItem['object'], ...rest };
};
const self = (o: Partial<ChronicleItem> = {}): ChronicleItem => ({ source: 'event', type: 'topic_config_changed', ts: 500, relation: 'self', object: obj, ...o });
const args = { from: 0, to: 1000, width: 1000 };

test.describe('the ribbon of an object', () => {
  test('the object comes first, then the most active neighbours (the newest first on a tie), the cluster last; the others are folded by kind with their counts', () => {
    const items: ChronicleItem[] = [
      it({ name: 'g1', ts: 100 }),
      ...['g2', 'g2', 'g2'].map((name, i) => it({ name, ts: 200 + i * 100 })),
      it({ name: 'g3', ts: 150 }), it({ name: 'g3', ts: 650 }),
      it({ name: 'g4', ts: 300 }), it({ name: 'g4', ts: 700 }),
      it({ name: 'g5', ts: 400 }),
      it({ name: '3', kind: 'broker', ts: 420 }),
      it({ name: '', kind: 'cluster', ts: 600, relation: 'cluster' }),
      self({ ts: 800 }),
    ];
    const r = ribbonOf({ object: obj, items }, args);
    expect(r.lanes.map((l) => l.key)).toEqual(['topic:orders', 'group:g2', 'group:g4', 'group:g3', 'broker:3', 'cluster:']);
    expect(r.lanes.map((l) => l.role)).toEqual(['self', 'near', 'near', 'near', 'near', 'cluster']);
    expect(LANES_SHOWN).toBe(4);
    expect(r.folded.map((l) => l.key)).toEqual(['group:g5', 'group:g1']);
    expect(r.rest).toEqual([{ kind: 'group', lanes: 2, entries: 2 }]);
  });

  test('a duration is a stroke between its bounds, an instant is a dot; an element outside the window is left out', () => {
    const items = [self({ ts: 400, ts_lo: 100, ref: 1 }), self({ ts: 900, ref: 2 }), self({ ts: 5000, ref: 3 }), self({ ts: -5, ref: 4 })];
    const [lane] = ribbonOf({ object: obj, items }, args).lanes;
    expect(lane.spans.map((s) => [s.x0, s.x1])).toEqual([[100, 400]]);
    expect(durationOf(lane.spans[0].entry)).toBe(300);
    expect(lane.piles.map((p) => p.x)).toEqual([900]);
    expect(lane.entries).toHaveLength(2);
  });

  test('dots closer than the limit are one pile, a long run of close dots too, and a farther one starts another', () => {
    const at = [100, 120, 140, 160, 300, 328];
    const items = at.map((ts, i) => self({ ts, ref: i }));
    const [lane] = ribbonOf({ object: obj, items }, args).lanes;
    expect(lane.piles.map((p) => p.entries.length)).toEqual([4, 1, 1]);
    const [tight] = ribbonOf({ object: obj, items }, { ...args, pile: 100 }).lanes;
    expect(tight.piles.map((p) => p.entries.length)).toEqual([4, 2]);
  });

  test('the holes of the collection are kept apart from the lanes, with their bounds', () => {
    const gap: ChronicleItem = { source: 'gap', ts: 700, ts_lo: 300, object: obj };
    const r = ribbonOf({ object: obj, items: [gap, self({ ts: 50 })] }, args);
    expect(r.gaps).toEqual([{ from: 300, to: 700 }]);
    expect(r.lanes).toHaveLength(1);
  });

  test('a hole as the server sends it (an event whose relation is gap) is a hole, not a change', () => {
    const gap: ChronicleItem = { source: 'event', relation: 'gap', ts: 700, ts_lo: 300, object: obj };
    const r = ribbonOf({ object: obj, items: [gap] }, args);
    expect(r.gaps).toEqual([{ from: 300, to: 700 }]);
    expect(r.lanes).toEqual([]);
  });

  test('nothing in, nothing out: no answer, an empty one or a window with no width give no lane', () => {
    for (const r of [ribbonOf(null, args), ribbonOf({ object: obj, items: [] }, args), ribbonOf({ object: obj, items: [self()] }, { ...args, width: 0 })]) expect(r.lanes).toEqual([]);
  });
});

test.describe('the keys of the elements', () => {
  test('two reassignments of one topic keep two distinct keys from the server, in the ribbon as in the marks', async () => {
    const a = self({ type: 'replicas_changed', ts: 200, ts_lo: 100, key: 'event::0:replicas_changed:100:200:topic:orders' });
    const b = self({ type: 'replicas_changed', ts: 400, ts_lo: 300, key: 'event::0:replicas_changed:300:400:topic:orders' });
    const r = ribbonOf({ object: obj, items: [a, b] }, args);
    const keys = r.lanes.flatMap((l) => l.entries.map((e) => e.key));
    expect(new Set(keys).size).toBe(2);
  });
});
