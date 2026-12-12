// The figures of the band of the events (v34): worked out from the groups already read, pure, the bounds given (nothing reads the clock).
// It imports nothing at run time (lib/events pulls the language, which needs the Svelte compiler): the spec reads it with no browser.
import type { EventGroup } from './api';
import { isGap } from './eventsFrieze';

/** How many cells the mini-series over the period have. */
export const FIGURE_CELLS = 24;

export interface EventFigures {
  /** The events the groups sum up (a gap of the log is not an event). */
  events: number;
  severe: number;
  warn: number;
  /** The distinct objects the events are about. */
  objects: number;
  /** The events a rule notified for. */
  notified: number;
  /** The stretches where nothing was seen. */
  gaps: number;
  /** Events, severe ones and warnings by cell of the period, oldest first. */
  series: { events: number[]; severe: number[]; warn: number[] };
}

/** The events of a group a rule notified for: the most that any of its rules says, at most the group's own count. */
const notifiedOf = (g: EventGroup) => Math.min(g.count, Math.max(0, ...(g.notified ?? []).map((n) => n.events ?? g.count)));

export function eventFigures(groups: EventGroup[] | null | undefined, from: number, to: number, cells = FIGURE_CELLS): EventFigures {
  const out: EventFigures = { events: 0, severe: 0, warn: 0, objects: 0, notified: 0, gaps: 0, series: { events: Array(cells).fill(0), severe: Array(cells).fill(0), warn: Array(cells).fill(0) } };
  const subjects = new Set<string>();
  const span = to - from;
  for (const g of groups ?? []) {
    if (isGap(g)) {
      out.gaps++;
      continue;
    }
    out.events += g.count;
    subjects.add(g.subject);
    out.notified += notifiedOf(g);
    if (g.severity === 'severe') out.severe += g.count;
    if (g.severity === 'warn') out.warn += g.count;
    if (span <= 0 || g.ts_hi < from || g.ts_hi > to) continue;
    const i = Math.min(cells - 1, Math.floor(((g.ts_hi - from) / span) * cells));
    out.series.events[i] += g.count;
    if (g.severity === 'severe') out.series.severe[i] += g.count;
    if (g.severity === 'warn') out.series.warn[i] += g.count;
  }
  out.objects = subjects.size;
  return out;
}
