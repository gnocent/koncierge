// The columns of the line "Gestes" of the journal, stacked by nature, as the summary of the audit counts them (GET /audit/summary). Pure.
import { slotsOf } from './audit.ts';
import type { AuditQuery, AuditSummary } from './api/platform.ts';

export type NatureId = 'gesture' | 'read' | 'change' | 'denied';

/** From the bottom of a column up; the colour of each is that of its chip under the drawing. */
export const STACK: { id: NatureId; color: string }[] = [
  { id: 'gesture', color: 'var(--gesture)' },
  { id: 'read', color: 'var(--series-1)' },
  { id: 'change', color: 'var(--muted)' },
  { id: 'denied', color: 'var(--bad)' },
];
export const NATURE_COLOR = Object.fromEntries(STACK.map((s) => [s.id, s.color])) as Record<NatureId, string>;
/** The chip of the foot (`show=`) to the nature it counts. */
export const SHOW_NATURE: Record<string, NatureId> = { actions: 'gesture', reads: 'read', changes: 'change', denied: 'denied' };

/** The hour of the most refusals is written from this many of them in one column. */
export const PEAK_FROM = 5;

export interface StackWords {
  /** The start of a column, as the title of its bubble. */
  when: (ms: number, daily: boolean) => string;
  /** The moment written beside the peak: the hour, or the day for columns of a day. */
  at: (ms: number, daily: boolean) => string;
  /** « 3 refus », « 1 geste ». */
  nature: (id: NatureId, n: number) => string;
  /** « 14 refus vers 02:30 ». */
  peak: (n: number, when: string) => string;
}

export interface StackColumn {
  from: number;
  to: number;
  total: number;
  parts: { id: NatureId; n: number }[];
  title: string;
}
export interface Stack {
  columns: StackColumn[];
  /** The column with the most refusals, when it has `PEAK_FROM` of them. */
  peak?: { from: number; to: number; text: string };
}

/** `null` when the summary counts nothing by hour or day (a text search, changes no gesture explains) or has no entry. */
export function stackOf(s: AuditSummary, words: StackWords): Stack | null {
  if (!s.counts || s.total <= 0) return null;
  const daily = s.width >= 86_400_000;
  const columns: StackColumn[] = [];
  for (const slot of slotsOf(s)) {
    const parts = STACK.map(({ id }) => ({ id, n: slot.natures[id] ?? 0 })).filter((p) => p.n > 0);
    if (!parts.length) continue;
    const total = parts.reduce((n, p) => n + p.n, 0);
    const from = Math.max(slot.start, s.from);
    const title = `${words.when(slot.start, daily)} : ${parts.map((p) => words.nature(p.id, p.n)).join(', ')}`;
    columns.push({ from, to: Math.min(slot.start + s.width, s.to), total, parts, title });
  }
  if (!columns.length) return null;
  let worst: StackColumn | undefined;
  let most = PEAK_FROM - 1;
  for (const c of columns) {
    const n = c.parts.find((p) => p.id === 'denied')?.n ?? 0;
    if (n > most) ((worst = c), (most = n));
  }
  const peak = worst && { from: worst.from, to: worst.to, text: words.peak(most, words.at(worst.from + (worst.to - worst.from) / 2, daily)) };
  return { columns, peak };
}

/** The words of the stack, from the translator and the formats of the screen. */
export function stackWords(w: { t: (k: 'aub.stack.peak', p: { n: number; when: string }) => string; tn: (k: `aub.stack.${NatureId}`, n: number) => string; time: (ms: number) => string; date: (ms: number) => string }): StackWords {
  return {
    when: (ms, daily) => (daily ? w.date(ms) : `${w.date(ms)} ${w.time(ms)}`),
    at: (ms, daily) => (daily ? w.date(ms) : w.time(ms)),
    nature: (id, n) => w.tn(`aub.stack.${id}`, n),
    peak: (n, when) => w.t('aub.stack.peak', { n, when }),
  };
}

/** The summary of the entries a journal lists: under the filters of its address, with the changes that the collection saw. */
export function summaryQueryOf(filters: string, range: { from: number; to: number }, cluster?: string): AuditQuery {
  return { ...JSON.parse(filters), ...range, ...(cluster ? { cluster: [cluster] } : {}), changes: true };
}
