// The band of the journal (v34, E4b.4): the figures of the entries that the filters list, as the summary of the server counts them and as
// the lines read show them. Nothing is read here (no clock, no language, no request, no import that draws): a figure that is not counted
// is null (a dash on the screen), never a zero in its place.
import type { AuditEntry, AuditSummary } from './api/platform';

type Show = 'all' | 'actions' | 'reads' | 'changes' | 'denied';

export interface AuditFigureInput {
  /** The counts under the filters; null when they are not read (failed, not yet, `entry=`). */
  summary: AuditSummary | null;
  /** The nature chosen: with another nature than « all » the server counts that one only. */
  show: Show;
  /** The summary was asked for the changes of the collection (the `changes` of the query): not for an author chosen, an access, « Mes actions ». */
  changesAsked: boolean;
  /** The lines read (the gestures and the changes of the pages loaded). */
  lines: AuditEntry[];
}

export interface AuditFigures {
  /** The entries counted, by nature; null where the server did not count it. */
  total: number | null;
  actions: number | null;
  reads: number | null;
  changes: number | null;
  denied: number | null;
  /** Among the lines read, the changes that no gesture and no job of Koncierge explains (the server does not count them). */
  unexplained: number;
  /** The curve of the refusals: one cell per column of the summary, and the start of the first one and the width, in seconds. */
  deniedCells: (number | null)[];
  deniedFrom: number;
  deniedStep: number;
  /** Refusals counted: the level is « bad » (null: none). */
  deniedBad: boolean;
  /** The days that the journal keeps its gestures, and the date of the oldest; null while the summary is not known. */
  retention: { days: number; oldest?: number } | null;
}

export function auditFigures(i: AuditFigureInput): AuditFigures {
  const s = i.summary && i.summary.counts ? i.summary : null;
  // A nature that the server did not ask for is not counted: its absence in `natures` is not a zero.
  const one = (show: Show, key: string): number | null => {
    if (!s) return null;
    if (i.show !== 'all') return i.show === show ? s.total : null;
    if (key === 'change' && (!i.changesAsked || ((s.missing ?? []).length > 0 && !(key in s.natures)))) return null;
    return s.natures[key] ?? 0;
  };
  const cells: (number | null)[] = [];
  let first = 0;
  let step = 0;
  if (s && s.width > 0 && (i.show === 'all' || i.show === 'denied')) {
    const off = s.offset ?? 0;
    const by = new Map(s.columns.map((c) => [c.start, c]));
    step = s.width;
    if (s.zone) {
      // Days of 23 or 25 hours: the cells are read at the middle of the day, so that the date under the pointer is the right one.
      first = (s.columns[0]?.start ?? s.from) + (s.width >= 86_400_000 ? s.width / 2 : 0);
      for (const c of s.columns.slice(0, 800)) cells.push(c.natures.denied ?? 0);
    } else {
      first = Math.floor((s.from + off) / s.width) * s.width - off;
      for (let start = first; start <= s.to && cells.length < 800; start += s.width) cells.push(by.get(start)?.natures.denied ?? 0);
    }
  }
  const denied = one('denied', 'denied');
  return {
    total: s ? (i.show === 'all' ? s.total : null) : null,
    actions: one('actions', 'gesture'),
    reads: one('reads', 'read'),
    changes: one('changes', 'change'),
    denied,
    unexplained: i.lines.filter((e) => !!e.change_id && !e.gesture && !e.job_actor).length,
    deniedCells: cells,
    deniedFrom: first / 1000,
    deniedStep: step / 1000,
    deniedBad: (denied ?? 0) > 0,
    retention: i.summary ? { days: i.summary.retention.gestures.days, oldest: i.summary.retention.gestures.oldest } : null,
  };
}
