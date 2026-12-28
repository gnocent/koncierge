// The scale of the drawing of the readers of a topic: an age, close together when it is old, open when it is near.
// Ages are in seconds; « now » is at `x1`, the oldest at `x0`. Pure: no Svelte.

const DAY = 86_400;
const STEPS = [10, 60, 600, 3600, 6 * 3600, DAY, 3 * DAY, 7 * DAY, 30 * DAY, 90 * DAY];
// From one mark to the next, and from « now » to the first one, px.
const APART = 30, CLEAR = 90;

export interface ReadScale {
  x: (age: number) => number;
  /** The ages written under the drawing, youngest first; the retention is always one of them. */
  ticks: number[];
  /** The oldest age the drawing holds. */
  span: number;
}

/** `keep`: the retention, null without a limit; `worst`: the oldest unread of the readers, 0 when nothing waits. */
export function readScale({ keep, worst, crowd, x0, x1 }: { keep: number | null; worst: number; crowd: boolean; x0: number; x1: number }): ReadScale {
  // Over a year, the limit is out of sight: it would crush all the rest.
  const limit = keep !== null && keep > 0 && keep <= 365 * DAY ? keep : null;
  const horizon = limit ?? 7 * DAY;
  const span = Math.max(horizon, worst) * (worst > horizon ? 1.06 : 1.02);
  const s0 = crowd ? 20 : worst > DAY ? worst / 9 : worst > 0 ? Math.max(1.5, Math.min(300, worst / 9)) : 300;
  const x = (age: number) => x1 - ((x1 - x0) * Math.log1p(Math.min(Math.max(age, 0), span) / s0)) / Math.log1p(span / s0);
  const ticks = limit === null ? [] : [limit];
  let last: number | null = null;
  for (const s of [...new Set([...STEPS, ...ticks])].sort((a, b) => a - b)) {
    if (s >= span) break;
    const clear = x1 - x(s) >= CLEAR && (last === null || x(last) - x(s) >= APART);
    if (s !== limit) {
      if (!clear || (limit !== null && Math.abs(x(s) - x(limit)) < APART)) continue;
      ticks.push(s);
    }
    last = s;
  }
  return { x, ticks: ticks.sort((a, b) => a - b), span };
}
