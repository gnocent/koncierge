// The band of Notes (v34, O4.14): the figures of the notes the person may read. Nothing is read here: no clock (the instant is a
// parameter, in Unix seconds like `created` and `updated`), no language, no request.
import type { NoteItem } from './api/flow';

const DAY = 86_400;
/** The days of the period of the band: the notes saved over them, and the bars of the micro-curve. */
export const NOTES_PERIOD_DAYS = 14;
/** « 7 days ago »: what the arrow of the count compares with. */
export const NOTES_TREND_DAYS = 7;

export type NotesTrend = 'up' | 'flat';

export interface NotesFigures {
  count: number;
  /** Up when a note was written since 7 days ago, flat otherwise: the notes that were deleted since are not known. */
  trend: NotesTrend;
  /** The distinct keywords. */
  keywords: number;
  general: number;
  /** The notes about a team, and those about a cluster. */
  team: number;
  cluster: number;
  /** The notes that have no keyword. */
  withoutKeyword: number;
  /** The notes saved over the period, and the bars per day (oldest first, the last one is the day of `now`), from `from`. */
  modified: { count: number; bars: number[]; from: number };
}

/** A note names a team or a cluster, not both; one that names a cluster counts as the cluster's (as `subjectGroups` does). */
export function notesFigures(notes: NoteItem[], now: number): NotesFigures {
  const bars = new Array<number>(NOTES_PERIOD_DAYS).fill(0);
  const from = now - NOTES_PERIOD_DAYS * DAY;
  const old = now - NOTES_TREND_DAYS * DAY;
  const words = new Set<string>();
  let general = 0;
  let team = 0;
  let cluster = 0;
  let withoutKeyword = 0;
  let modified = 0;
  let before = 0;
  for (const n of notes) {
    const own = (n.keywords ?? []).filter((k) => k !== '');
    for (const k of own) words.add(k);
    if (own.length === 0) withoutKeyword++;
    if (n.cluster) cluster++;
    else if (n.team) team++;
    else general++;
    if (n.created <= old) before++;
    if (n.updated > from && n.updated <= now) {
      modified++;
      bars[Math.min(NOTES_PERIOD_DAYS - 1, Math.floor((n.updated - from) / DAY))]++;
    }
  }
  return {
    count: notes.length,
    trend: notes.length > before ? 'up' : 'flat',
    keywords: words.size,
    general,
    team,
    cluster,
    withoutKeyword,
    modified: { count: modified, bars, from },
  };
}
