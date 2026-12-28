// The day a disk is full, said outside of a graph that shows it: only within the horizon of the server (`paceHorizonDays`),
// with its year when it is not that of the reading.
import { fullDate, shortDate } from './format.ts';

const HORIZON = 60 * 86_400_000;

/** The date when it is near enough to be said; `now` is the date of the reading. */
export const fullSoon = (at: number | null | undefined, now = Date.now()): number | undefined => (at && at < now + HORIZON ? at : undefined);

const year = (ms: number) => fullDate(ms).match(/\d{4}/)?.[0];

export function fullDay(at: number | null | undefined, now = Date.now()): string | undefined {
  const soon = fullSoon(at, now);
  return soon === undefined ? undefined : year(soon) === year(now) ? shortDate(soon) : fullDate(soon);
}
