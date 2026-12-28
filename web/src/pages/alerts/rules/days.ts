// The alerts that opened each of the last days of a shipped rule, as bars. Pure: the server gives the counts, oldest first, today last.
const DAY = 86_400_000;

export interface DayBar {
  /** Any moment of the day, in ms. */
  at: number;
  n: number;
  /** The height, in 0..1 of the busiest day; a day with alerts is never flat. */
  h: number;
}

/** One bar a day; `null` when the rule rang on none of them (the total says it), or when the counts were not served. */
export function dayBars(days: number[] | undefined, now: number): DayBar[] | null {
  if (!days?.length || !days.some((n) => n > 0)) return null;
  const peak = Math.max(...days);
  return days.map((n, i) => ({ at: now - (days.length - 1 - i) * DAY, n, h: n > 0 ? Math.max(0.12, n / peak) : 0 }));
}
