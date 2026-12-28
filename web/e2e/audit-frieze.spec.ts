import { test, expect } from '@playwright/test';
import { auditFrieze, MAX_LANES, PENDING_MS, TIERS, type FriezeParams } from '../src/lib/auditFrieze';
import type { Row } from '../src/lib/audit';
import type { AuditEntry } from '../src/lib/api';

// v34 E4a.1 and E4a.2: the frieze of the journal, outside the browser (pure function, the bounds and the instant are given).
const FROM = 1_000_000_000;
const TO = FROM + 10_000_000; // the axis is 10 000 000 ms: x = (ts - FROM) / 10 000 000
const NOW = TO;
const at = (x: number) => FROM + Math.round(x * 10_000_000);
let seq = 0;
const gesture = (x: number, o: Partial<AuditEntry> = {}): AuditEntry => ({ id: ++seq, ts: at(x), actor: 'alice', action: 'action.topic.create', target: 'prod/orders', nature: 'gesture', ...o });
const read = (x: number, o: Partial<AuditEntry> = {}) => gesture(x, { action: 'read.topic', nature: 'read', ...o });
const change = (x: number, o: Partial<AuditEntry> = {}): AuditEntry => ({ id: 0, ts: at(x), actor: '', action: 'change.config', target: 'prod/orders', nature: 'change', change_id: `prod/w1/${++seq}`, cursor: `c${seq}`, ...o });
const rows = (es: AuditEntry[]): Row[] => es.map((e) => ({ e }));
// What the page gives (`splitTarget` and `awaitsChange` of lib/audit.ts, which a spec outside the browser cannot load): the same rule, small.
const split = (t?: string) => {
  const cut = (t ?? '').indexOf('/');
  return cut <= 0 ? { cluster: '', object: t ?? '' } : { cluster: t!.slice(0, cut), object: t!.slice(cut + 1) };
};
const awaits = (e: AuditEntry) => e.action === 'action.topic.create';
const P = (o: Partial<FriezeParams> = {}): FriezeParams => ({ axis: 'actor', from: FROM, to: TO, now: NOW, split, awaits, ...o });
// A folded series (what `fold` makes of changes of replicas in a row), written by hand.
const series = (cs: AuditEntry[], topics: string[]): Row[] => [{ e: cs[0], series: { key: 'job:48', changes: cs, job: 48, partitions: cs.length, topics } }];
// A gesture with the change that explains it folded under.
const seenRow = (g: AuditEntry, c: AuditEntry): Row[] => [{ e: g, seen: [c] }];

test.describe('the frieze of the journal', () => {
  test('nothing, or empty bounds: no line, no unread zone without pages', () => {
    expect(auditFrieze([], P())).toEqual({ lanes: [], others: null, unread: null, outside: 0 });
    expect(auditFrieze(rows([gesture(0.5)]), P({ to: FROM })).lanes).toEqual([]);
  });

  test('by author: one line each, counts by nature, marks by position', () => {
    const f = auditFrieze(rows([gesture(0.8), read(0.2), gesture(0.5, { actor: 'bob', action: 'action.topic.delete', nature: 'gesture' }), gesture(0.4, { nature: 'denied' })]), P());
    expect(f.lanes.map((l) => [l.key, l.label, l.total])).toEqual([['alice', 'alice', 3], ['bob', 'bob', 1]]);
    expect(f.lanes[0].counts).toEqual({ gesture: 1, read: 1, denied: 1, change: 0 });
    expect(f.lanes[0].marks.map((m) => [m.x, m.nature])).toEqual([[0.2, 'read'], [0.4, 'denied'], [0.8, 'gesture']]);
    expect(f.unread).toBeNull();
  });

  test('by object: the target is the line, the cluster is kept; a target without object is the line of no object', () => {
    const f = auditFrieze(rows([gesture(0.1), gesture(0.2, { target: 'prod/payments' }), gesture(0.3, { target: 'dev/orders' }), gesture(0.4, { target: 'svc-account' })]), P({ axis: 'object' }));
    expect(f.lanes.map((l) => [l.key, l.label, l.cluster, l.none])).toEqual([
      ['dev/orders', 'orders', 'dev', false],
      ['prod/orders', 'orders', 'prod', false],
      ['prod/payments', 'payments', 'prod', false],
      ['svc-account', 'svc-account', '', false],
    ]);
    const none = auditFrieze(rows([gesture(0.1, { target: undefined })]), P({ axis: 'object' }));
    expect(none.lanes[0]).toMatchObject({ key: '', none: true });
  });

  test('by cluster: the cluster of the target; an entry without cluster is the line of none', () => {
    const f = auditFrieze(rows([gesture(0.1), gesture(0.2, { target: 'dev/x' }), gesture(0.3, { target: undefined, action: 'platform.login' })]), P({ axis: 'cluster' }));
    expect(f.lanes.map((l) => [l.key, l.none, l.total])).toEqual([['', true, 1], ['dev', false, 1], ['prod', false, 1]]);
  });

  test('a series of replicas is one mark ×N, counted N; a series of one topic sits on the line of that topic', () => {
    const cs = [3, 2, 1].map((i) => change(0.5, { action: 'change.replicas_changed', target: `prod/orders/${i}`, job: 48 }));
    const f = auditFrieze(series(cs, ['orders']), P({ axis: 'object' }));
    expect(f.lanes).toHaveLength(1);
    expect(f.lanes[0]).toMatchObject({ key: 'prod/orders', total: 3, counts: { change: 3 } });
    expect(f.lanes[0].marks).toHaveLength(1);
    expect(f.lanes[0].marks[0]).toMatchObject({ n: 3, nature: 'change', noAuthor: true });
  });

  test('a mark without author says it; a change folded under its gesture is the seen state, not a mark', () => {
    const g = gesture(0.5, { id: 9000 });
    const c = change(0.52, { gesture: 9000, target: 'prod/orders' });
    const f = auditFrieze(seenRow(g, c), P());
    expect(f.lanes).toHaveLength(1);
    expect(f.lanes[0].marks).toHaveLength(1);
    expect(f.lanes[0].marks[0]).toMatchObject({ noAuthor: false, state: 'seen' });
    expect(f.lanes[0].total).toBe(1);
    const lone = auditFrieze(rows([change(0.3)]), P());
    expect(lone.lanes[0]).toMatchObject({ key: '' , none: true });
    expect(lone.lanes[0].marks[0]).toMatchObject({ noAuthor: true, state: 'none' });
  });

  test('a gesture awaiting its change: pending within the window of the page, not after; a read never', () => {
    const fresh = gesture(1, { ts: NOW - PENDING_MS + 1 });
    const old = gesture(0.5, { ts: NOW - PENDING_MS });
    const f = auditFrieze(rows([fresh, old, read(0.9)]), P());
    const st = Object.fromEntries(f.lanes[0].marks.map((m) => [m.key, m.state]));
    expect(st[`g${fresh.id}`]).toBe('pending');
    expect(st[`g${old.id}`]).toBe('none');
    expect(f.lanes[0].marks.filter((m) => m.nature === 'read').map((m) => m.state)).toEqual(['none']);
  });

  test('bounds: a mark at the start is 0, at the end is 1; a row outside is left out and counted', () => {
    const f = auditFrieze(rows([gesture(0), gesture(1, { actor: 'a2' }), gesture(-0.1, { actor: 'a3' }), gesture(1.1, { actor: 'a4' })]), P());
    expect(f.outside).toBe(2);
    expect(f.lanes.map((l) => [l.key, l.marks[0].x])).toEqual([['a2', 1], ['alice', 0]]);
  });

  test('close marks go to three floors; the fourth stays on the floor whose last mark is the farthest', () => {
    const es = [0.1, 0.101, 0.102, 0.103].map((x) => gesture(x));
    const f = auditFrieze(rows(es), P({ near: 0.02 }));
    expect(f.lanes[0].marks.map((m) => m.tier)).toEqual([0, 1, 2, 0]);
    expect(TIERS).toBe(3);
    // far enough: back on the first floor; the closeness is a parameter
    const far = auditFrieze(rows([gesture(0.1), gesture(0.3)]), P({ near: 0.1 }));
    expect(far.lanes[0].marks.map((m) => m.tier)).toEqual([0, 0]);
    const tight = auditFrieze(rows([gesture(0.1), gesture(0.3)]), P({ near: 0.5 }));
    expect(tight.lanes[0].marks.map((m) => m.tier)).toEqual([0, 1]);
  });

  test('10 lines exactly: all kept, nothing folded; 11 lines: the 10 with most entries (then key), the rest counted', () => {
    const mk = (n: number) => rows(Array.from({ length: n }, (_, i) => gesture(0.1 + i / 100, { actor: `u${String(i).padStart(2, '0')}` })));
    const ten = auditFrieze(mk(MAX_LANES), P());
    expect(ten.lanes).toHaveLength(10);
    expect(ten.others).toBeNull();
    const es = [...mk(11), ...rows([gesture(0.7, { actor: 'u10' }), gesture(0.71, { actor: 'u10', nature: 'read' })])];
    const eleven = auditFrieze(es, P());
    expect(eleven.lanes.map((l) => l.key)).toEqual(['u10', 'u00', 'u01', 'u02', 'u03', 'u04', 'u05', 'u06', 'u07', 'u08']);
    expect(eleven.others).toEqual({ lanes: 1, total: 1, counts: { gesture: 1, read: 0, denied: 0, change: 0 } });
    // the same inputs, the same output
    expect(auditFrieze(es, P())).toEqual(eleven);
  });

  test('unread zone: absent without pages left; before the oldest entry read with pages left; the whole axis when nothing is read', () => {
    const rs = rows([gesture(0.4), gesture(0.9)]);
    expect(auditFrieze(rs, P({ more: false })).unread).toBeNull();
    expect(auditFrieze(rs, P({ more: true })).unread).toEqual({ from: 0, to: 0.4 });
    expect(auditFrieze([], P({ more: true })).unread).toEqual({ from: 0, to: 1 });
    // the oldest of a series counts, not only its first line
    const cs = [0.6, 0.3].map((x) => change(x, { action: 'change.replicas_changed', job: 7 }));
    expect(auditFrieze(series(cs, ['x']), P({ more: true })).unread).toEqual({ from: 0, to: 0.3 });
  });

  test('clusters without findings: hatched on the cluster axis, with a line even without entry, first in the order', () => {
    const f = auditFrieze(rows([gesture(0.1), gesture(0.2), gesture(0.3, { target: 'dev/x' })]), P({ axis: 'cluster', noFindings: ['dev', 'ghost'] }));
    expect(f.lanes.map((l) => [l.key, l.hatched, l.total])).toEqual([['dev', true, 1], ['ghost', true, 0], ['prod', false, 2]]);
    // not on the other axes
    expect(auditFrieze(rows([gesture(0.3, { target: 'dev/x' })]), P({ axis: 'object', noFindings: ['dev'] })).lanes[0].hatched).toBe(false);
  });
});
