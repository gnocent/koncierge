// When the replicas out of the ISR of a host were at their most, and whether they came back. Pure; times in ms.
export interface IsrPeak {
  /** The most at once, and the start of the first column that had it. */
  max: number;
  at: number;
  /** The start of the first column measured at 0 after the peak; null while none is. */
  back: number | null;
}

/** `sums`: the replicas out of the ISR of the brokers of the host, column by column (null = not measured). Null when nothing was out of it. */
export function isrPeak(sums: (number | null)[], from: number, step: number): IsrPeak | null {
  const col = (c: number) => (from + c * step) * 1000;
  let max = 0, at = -1;
  sums.forEach((v, c) => {
    if (v !== null && v > max) { max = v; at = c; }
  });
  if (at < 0) return null;
  const back = sums.findIndex((v, c) => c > at && v === 0);
  return { max, at: col(at), back: back < 0 ? null : col(back) };
}
