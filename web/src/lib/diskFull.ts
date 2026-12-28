// The day a disk is full, as Health, Activity, the map and the problems all say it: the one date that the server serves.

/** The day (ms) the disk is full: the server's choice of the pace of the last day and of the trend of the week, none picked here. */
export function fullFirst(s?: { full_on?: number }): number | undefined {
  return s?.full_on;
}

/** The share of the disk filled in a day that goes with the date told: the pace of the last day when it gave `full_on`, else that of the week. */
export function fullPace(s: { full_basis?: string; taken_day?: number; per_day?: number }): number | undefined {
  return s.full_basis === 'day' && s.taken_day !== undefined ? s.taken_day : s.per_day;
}

/** The days from `at` (ms, the reading) to that day, 0 when it is past; undefined without a date. */
export function fullDaysLeft(s: { full_on?: number } | undefined, at: number): number | undefined {
  return s?.full_on === undefined ? undefined : Math.max((s.full_on - at) / 86_400_000, 0);
}
