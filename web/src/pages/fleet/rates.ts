/** The cells of a rate placed on the axis of the screen. The server cuts `[to − period, to]` in even slots; a reading behind the axis
 *  starts before it: the slots that are not whole on the axis are left out. `start` and `end` are shares of the axis. */
export function onAxis<T>(cells: T[], to: number | undefined, axisEnd: number, period: number): { cells: T[]; from: number; step: number; start: number; end: number } {
  const last = to ?? axisEnd;
  const end = Math.max(axisEnd, last);
  const step = cells.length ? period / cells.length : period;
  const skip = Math.min(cells.length, Math.max(0, Math.ceil((end - period - (last - period)) / step)));
  const from = last - period + skip * step;
  return { cells: cells.slice(skip), from, step, start: (from - (end - period)) / period, end: (last - (end - period)) / period };
}

/** A cluster that has just arrived has no curve yet: it is read (`ok`), its rates are there with nothing in them, and its history began less than 20 minutes ago.
 *  `historyFrom` absent (before the first capture, or history unreadable): no announcement. Only on the 24 h view (`period`). */
export function firstCurve(state: string, rates: { produced: (number | null)[]; read: (number | null)[] } | undefined, historyFrom: number | undefined, now: number, period = 86_400_000): boolean {
  if (state !== 'ok' || !rates || historyFrom === undefined) return false;
  if (period > 86_400_000) return false; // over 7 days the empty calculation is kept for an hour: the announcement would be false
  if (![...rates.produced, ...rates.read].every((v) => v === null)) return false;
  return now - historyFrom < 20 * 60_000;
}
