// The time of the drawing runs at two speeds: what is older than the night that opened holds in a short stretch at the
// left, and is said with its date. Pure: times in ms, `now` given.
const MIN = 60_000;
/** A little before the first cause, so that it does not stand on the edge. */
const LEAD = 4 * MIN;
/** Without a cause, what opened in the last 12 hours is of the night. */
const NIGHT = 12 * 60 * MIN;
const STUB = 58;

export interface Scale {
  x: (at: number) => number;
  /** Where the true time starts, and the pixel there; `split` absent: nothing is older. */
  from: number;
  split?: number;
}

export function scale({ starts, causes, now, x0, x1 }: { starts: number[]; causes: number[]; now: number; x0: number; x1: number }): Scale {
  const first = causes.length ? causes : starts.filter((t) => t >= now - NIGHT);
  const from = Math.min(first.length ? Math.min(...first) - LEAD : now - 60 * MIN, now - 5 * MIN);
  const split = starts.some((t) => t < from) ? x0 + STUB : undefined;
  const left = split ?? x0;
  return { from, split, x: (at) => (at < from ? x0 : left + ((Math.min(at, now) - from) * (x1 - left)) / (now - from)) };
}
