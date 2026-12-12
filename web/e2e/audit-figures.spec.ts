import { test, expect } from '@playwright/test';
import { auditFigures } from '../src/lib/auditFigures';
import type { AuditEntry, AuditSummary } from '../src/lib/api/platform';

// v34 E4b.4: the figures of the band of the journal, outside the browser (pure function, nothing read, no clock).
const DAY = 86_400_000;
const FROM = 10 * DAY;
const summary = (o: Partial<AuditSummary> = {}): AuditSummary => ({
  from: FROM,
  to: FROM + 3 * DAY - 1,
  days: 30,
  clamped: false,
  counts: true,
  total: 20,
  natures: { gesture: 10, read: 5, change: 4, denied: 1 },
  families: {},
  actors: [],
  clusters: [],
  width: DAY,
  offset: 0,
  columns: [
    { start: FROM, total: 5, natures: { gesture: 5 } },
    { start: FROM + 2 * DAY, total: 1, natures: { denied: 1 } },
  ],
  retention: { gestures: { days: 365, oldest: FROM - 5 * DAY }, changes: [] },
  ...o,
});
const line = (id: number, o: Partial<AuditEntry> = {}): AuditEntry => ({ id, ts: FROM, actor: 'admin', action: 'topic.create', nature: 'gesture', ...o });
const change = (id: string, o: Partial<AuditEntry> = {}): AuditEntry => ({ id: 0, ts: FROM, actor: '', action: 'topic.config', nature: 'change', change_id: id, ...o });
const base = { show: 'all' as const, changesAsked: true, lines: [] as AuditEntry[] };

test.describe('the figures of the band of the journal', () => {
  test('all the natures counted: the values of the summary, the curve of the refusals and the retention', () => {
    const f = auditFigures({ ...base, summary: summary() });
    expect([f.total, f.actions, f.reads, f.changes, f.denied]).toEqual([20, 10, 5, 4, 1]);
    expect(f.deniedCells).toEqual([0, 0, 1]);
    expect([f.deniedFrom, f.deniedStep]).toEqual([FROM / 1000, DAY / 1000]);
    expect(f.deniedBad).toBe(true);
    expect(f.retention).toEqual({ days: 365, oldest: FROM - 5 * DAY });
  });
  test('no summary, a text search or an entry looked for: nothing is counted, the retention is not known', () => {
    for (const s of [null, summary({ counts: false, no_counts: 'text' })]) {
      const f = auditFigures({ ...base, summary: s });
      expect([f.total, f.actions, f.reads, f.changes, f.denied]).toEqual([null, null, null, null, null]);
      expect(f.deniedBad).toBe(false);
    }
    expect(auditFigures({ ...base, summary: null }).retention).toBeNull();
  });
  test('the changes that the summary did not ask for are a dash, not a zero (an author chosen, an access, « Mes actions »)', () => {
    const f = auditFigures({ ...base, changesAsked: false, summary: summary({ natures: { gesture: 3 }, total: 3 }) });
    expect(f.changes).toBeNull();
    expect(f.actions).toBe(3);
    expect(f.reads).toBe(0);
  });
  test('a cluster whose changes could not be counted leaves them a dash; asked and counted, none is a zero', () => {
    const lost = summary({ natures: { gesture: 3 }, total: 3, missing: ['histoire'] });
    expect(auditFigures({ ...base, summary: lost }).changes).toBeNull();
    expect(auditFigures({ ...base, summary: summary({ natures: { gesture: 3 }, total: 3 }) }).changes).toBe(0);
  });
  test('one nature chosen: the server counts that one only, the others are a dash', () => {
    const f = auditFigures({ ...base, show: 'changes', summary: summary({ natures: { change: 4 }, total: 4 }) });
    expect([f.total, f.actions, f.reads, f.changes, f.denied]).toEqual([null, null, null, 4, null]);
    const d = auditFigures({ ...base, show: 'denied', summary: summary({ natures: { denied: 1 }, total: 1 }) });
    expect(d.denied).toBe(1);
    expect(d.deniedCells).toEqual([0, 0, 1]);
    expect(auditFigures({ ...base, show: 'reads', summary: summary() }).deniedCells).toEqual([]);
  });
  test('the changes without author are counted among the lines read: no gesture and no job that explains them', () => {
    const lines = [line(1), change('a'), change('b', { gesture: 1 }), change('c', { job: 3, job_actor: 'admin' }), change('d')];
    expect(auditFigures({ ...base, summary: summary(), lines }).unexplained).toBe(2);
    expect(auditFigures({ ...base, summary: null }).unexplained).toBe(0);
  });
  test('the columns count in the days of the viewer (the offset), and a day without refusal is a zero', () => {
    const f = auditFigures({ ...base, summary: summary({ offset: 3_600_000, from: FROM - 3_600_000 + 1, to: FROM + DAY, columns: [{ start: FROM - 3_600_000, total: 1, natures: { denied: 1 } }] }) });
    expect(f.deniedCells[0]).toBe(1);
    expect(f.deniedCells.length).toBeGreaterThan(0);
  });
});
