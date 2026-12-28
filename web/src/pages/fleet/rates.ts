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
