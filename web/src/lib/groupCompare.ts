// What « Comparer à » and the usual band draw for a whole consumer group, on the columns of the period: the series of each topic put
// on the columns, then summed. A column is known only when every series has it: never 0 for what is not measured. Pure.
import type { CurvePoint } from './api';
import type { Cells, Win } from './fil.ts';
import type { BandHour } from './usualBand.ts';

/** The points of a curve on the columns of the period (their dates already moved onto it): the mean of those whose slice overlaps it. */
export function onColumns(points: CurvePoint[], win: Win): Cells {
  const sorted = [...points].sort((a, b) => a.t - b.t);
  const gaps = sorted.slice(1).map((p, i) => p.t - sorted[i].t).filter((g) => g > 0);
  const slice = gaps.length ? Math.min(...gaps) : 300;
  return Array.from({ length: win.cols }, (_, c) => {
    const from = win.from + c * win.step;
    let sum = 0, n = 0;
    for (const p of sorted) if (p.t < from + win.step && p.t + slice > from) { sum += p.v; n++; }
    return n ? sum / n : null;
  });
}

/** The usual of each column: that of the hour which holds its middle. */
export const bandColumns = (hours: BandHour[], win: Win): Cells =>
  Array.from({ length: win.cols }, (_, c) => {
    const t = win.from + (c + 0.5) * win.step;
    return hours.find((h) => t >= h.from && t < h.to)?.v ?? null;
  });

/** The sum of the series, column by column; null where one of them is unknown, or without any series. */
export const sumCells = (list: Cells[], cols: number): Cells =>
  Array.from({ length: cols }, (_, c) => (list.length && list.every((l) => l[c] !== null) ? list.reduce((a, l) => a + l[c]!, 0) : null));
