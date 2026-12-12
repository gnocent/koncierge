// The range of the return of an instance. Apart from streams.ts: it needs the formats (and so the preferences), which a pure test of the drawing must not load.
import { duration } from './format';

/** The range of the return of an instance: a duration, or « 18 à 31 min » (the unit said once); `to` is the word between. */
export function backRange(back: { lo_ms: number; hi_ms: number }, to: string): string {
  const lo = duration(back.lo_ms);
  const hi = duration(back.hi_ms);
  if (lo === hi) return lo;
  const unit = [' min', ' s'].find((u) => lo.endsWith(u) && hi.endsWith(u));
  return `${unit ? lo.slice(0, -unit.length) : lo} ${to} ${hi}`;
}
