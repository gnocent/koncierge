// The silences on a frieze of 7 days (v34, AL-7): one line for each silence (object, reason, start, end), placed on the window that ends at
// `now`. Pure, the instant is given: the spec reads it with no browser. Only a type is imported.
import type { AlertSilence } from './api/alerts';

const DAY = 86_400_000;
/** The days of the frieze. */
export const SILENCE_DAYS = 7;
/** A silence keeps a visible width: at least this much of the frieze, in %. */
const MIN_WIDTH = 0.6;

export interface SilenceLine {
  id: number;
  /** The object it silences; empty for the whole cluster. */
  object: string;
  reason: string;
  author: string;
  /** The start and the end, ms. */
  start: number;
  end: number;
  /** In % of the window (0 is 7 days ago, 100 is now), cut at the edges. Both 0 when `outside`. */
  left: number;
  width: number;
  /** It began before the window: cut on the left. */
  cutLeft: boolean;
  /** It is not over at `now`: it goes on past the right edge. */
  running: boolean;
  /** It is over at `now`. */
  ended: boolean;
  /** It does not touch the window at all (over before it, or not begun): no segment is drawn. */
  outside: boolean;
}

const clamp = (v: number) => Math.max(0, Math.min(100, v));

export function silencesFrieze(silences: AlertSilence[] | null | undefined, now: number, days = SILENCE_DAYS): SilenceLine[] {
  const span = days * DAY;
  const from = now - span;
  const x = (ms: number) => clamp(((ms - from) / span) * 100);
  return (silences ?? [])
    .map((s) => {
      const start = s.created;
      const end = s.until;
      const outside = end <= from || start >= now;
      const from0 = outside ? 0 : x(start);
      const right = outside ? 0 : x(end);
      // A very short silence keeps its visible width; against the right edge it is drawn back, not cut.
      const width = outside ? 0 : Math.max(MIN_WIDTH, right - from0);
      const left = Math.min(from0, 100 - width);
      return {
        id: s.id,
        object: s.object ?? '',
        reason: s.reason ?? '',
        author: s.author,
        start,
        end,
        left,
        width,
        cutLeft: !outside && start < from,
        running: end > now,
        ended: end <= now,
        outside,
      };
    })
    .sort((a, b) => b.end - a.end || a.id - b.id);
}
