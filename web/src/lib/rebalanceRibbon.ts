// The ribbon of the rebalances of a group (v34, C4a): a pure reading of the events of the period, bounds and clock passed in. Nothing here reads
// the time of the machine and imports nothing that needs the browser, so that a test plays it on fixed dates; the words of a cause come in as a function.
import type { StoredEvent } from './api';

/** The margin of a capture: the length given to a rebalance seen between two captures, or one in progress whose start is not known. */
const UNSEEN_MS = 15_000;

/** Why a rebalance happened, as a class: the colour and the legend of a stroke. */
export type CauseKind = 'first' | 'joined' | 'left' | 'both' | 'moved';

export const CAUSE_KINDS: CauseKind[] = ['joined', 'left', 'both', 'moved', 'first'];

const count = (v: unknown): number => (Array.isArray(v) ? v.length : 0);

/** The rebalances an event list holds: the ones read in the stream when there are some (at their exact time), else the changes of members that two captures saw. */
export function rebalanceEvents(events: StoredEvent[]): StoredEvent[] {
  const exact = events.filter((e) => e.type === 'group_rebalanced' && !e.details.baseline);
  return exact.length ? exact : events.filter((e) => e.type === 'group_members_changed');
}

/** The class of the cause of a rebalance event, by the same rule as `rebalanceCause`. */
export function causeKind(e: StoredEvent): CauseKind {
  const d = e.details;
  if (d.baseline) return 'first';
  const [joined, left] = [count(d.joined), count(d.left)];
  if (joined && left) return 'both';
  if (left) return 'left';
  if (joined) return 'joined';
  return 'moved';
}

export interface Stroke {
  /** The id of the event; absent for the rebalance in progress, which has none yet. */
  id?: number;
  /** Position and width over the period, from 0 to 1 (the part of the stroke outside the period is cut). */
  x: number;
  w: number;
  /** The span in ms; `to` is the clock for a rebalance in progress. */
  from: number;
  to: number;
  kind: CauseKind;
  cause: string;
  open: boolean;
  /** Counts as a rebalance by the rule of the server; a stroke that does not is drawn all the same. */
  counted: boolean;
  /** Read in the stream (the date is exact and the duration known when `durMs` is set), not seen between two captures. */
  exact: boolean;
  durMs?: number;
}

export interface Last {
  from: number;
  to: number;
  /** Unset for a rebalance in progress or one seen between two captures. */
  durMs?: number;
  kind: CauseKind;
  cause: string;
  open: boolean;
  exact: boolean;
}

export interface Ribbon {
  strokes: Stroke[];
  last?: Last;
  /** The number of rebalances of the period, the one in progress included. */
  total: number;
  /** The list holds the most recent ones only: the older ones of the period are not read. */
  cut: boolean;
}

export interface RibbonIn {
  events: StoredEvent[];
  /** The period of the band, in ms. */
  from: number;
  to: number;
  /** The rebalance in progress, as `Group.svelte` says it: `since` is known only when a change of the period says it. */
  open?: { since?: number; cause: string };
  /** The clock: the end of the period for a past date, the time of the reading otherwise. */
  now: number;
  /** The reading hit its limit. */
  cut?: boolean;
  /** The cause of an event in a few words (`rebalanceCause`). */
  causeOf: (e: StoredEvent) => string;
}

/** The strokes of the period, oldest first, and the most recent rebalance. */
export function rebalanceRibbon({ events, from, to, open, now, cut = false, causeOf }: RibbonIn): Ribbon {
  const span = Math.max(to - from, 1);
  const place = (a: number, b: number) => {
    const [lo, hi] = [Math.max(a, from), Math.min(b, to)];
    return hi < lo ? undefined : { x: (lo - from) / span, w: (hi - lo) / span };
  };
  const all: Stroke[] = [];
  for (const e of rebalanceEvents(events)) {
    const end = e.ts_hi;
    const exact = e.type === 'group_rebalanced';
    const dur = typeof e.details.duration_ms === 'number' && e.details.duration_ms > 0 ? e.details.duration_ms : undefined;
    const begin = exact ? end - (dur ?? UNSEEN_MS) : Math.min(e.ts_lo, end - UNSEEN_MS);
    const p = place(begin, end);
    if (p) all.push({ id: e.id, ...p, from: begin, to: end, kind: causeKind(e), cause: causeOf(e), open: false, counted: !exact || e.details.counted === true, exact, durMs: exact ? dur : undefined });
  }
  if (open) {
    const begin = open.since ?? now - UNSEEN_MS;
    const p = place(begin, now);
    if (p) all.push({ ...p, from: begin, to: now, kind: 'moved', cause: open.cause, open: true, counted: true, exact: false });
  }
  all.sort((a, b) => a.from - b.from || a.to - b.to);
  const latest = all.reduce<Stroke | undefined>((m, s) => (!m || s.to > m.to || (s.to === m.to && s.from > m.from) ? s : m), undefined);
  const last: Last | undefined = latest && { from: latest.from, to: latest.to, durMs: latest.durMs, kind: latest.kind, cause: latest.cause, open: latest.open, exact: latest.exact };
  return { strokes: all, last, total: all.filter((s) => s.counted).length, cut };
}
