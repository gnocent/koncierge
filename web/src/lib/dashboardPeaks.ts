// What the form `peaks` says of its rows: the slot where each one is at its highest, the order they are drawn in and the sentence over
// them. Pure, so that a unit test loads it.
import { medianOf } from './dashboardTimeRows.ts';

/** The gap to the median, in share of it, under which a row has no peak worth an hour. */
const FLAT = 0.2;

/** `peak` has a highest slot, `col` (the latest of equal ones); `flat` stays within 20 % of its median; `none` has fewer than two measures. */
export type Peak = { state: 'peak'; col: number; v: number } | { state: 'flat' | 'none' };

export function peakOf(cells: (number | null)[]): Peak {
  const known = cells.filter((v): v is number => v !== null);
  if (known.length < 2) return { state: 'none' };
  const mid = medianOf(known)!;
  const max = Math.max(...known);
  const spread = Math.max(max - mid, mid - Math.min(...known));
  if (!spread || spread < FLAT * Math.abs(mid)) return { state: 'flat' };
  return { state: 'peak', col: cells.lastIndexOf(max), v: max };
}

const PLACE = { peak: 0, flat: 1, none: 2 };

/** The rank of each row: the earliest peak first, then the flat rows, then those with nothing to say; equal ones keep their order. */
export function peakRanks(peaks: Peak[]): number[] {
  const at = (p: Peak) => (p.state === 'peak' ? p.col : 0);
  const sorted = peaks.map((p, i) => ({ p, i })).sort((a, b) => PLACE[a.p.state] - PLACE[b.p.state] || at(a.p) - at(b.p) || a.i - b.i);
  const ranks = new Array<number>(peaks.length);
  sorted.forEach((s, rank) => (ranks[s.i] = rank));
  return ranks;
}

export type PeakSummary = { kind: 'around'; n: number; of: number; col: number } | { kind: 'spread'; from: number; to: number };

/** `around`: half of the peaks or more (two at least, when there are several) fall in three slots that follow each other, `col` the
 *  middle one of them; else the first and the last peak. Nothing when no row has a peak. */
export function peakSummary(peaks: Peak[]): PeakSummary | undefined {
  const cols = peaks.flatMap((p) => (p.state === 'peak' ? [p.col] : [])).sort((a, b) => a - b);
  if (!cols.length) return undefined;
  let best: number[] = [];
  for (const start of cols) {
    const inside = cols.filter((c) => c >= start && c <= start + 2);
    if (inside.length > best.length) best = inside;
  }
  const n = best.length;
  if (2 * n >= cols.length && (n > 1 || cols.length === 1)) return { kind: 'around', n, of: cols.length, col: best[Math.floor((n - 1) / 2)] };
  return { kind: 'spread', from: cols[0], to: cols[cols.length - 1] };
}

/** The hour a slot stands for, taken at its middle: «19 h», «19:00» in English; the minutes when the slots are shorter than an hour
 *  («19:42»); the day too when the window is longer than a day («mer. 19 h»), with its date beyond a week («mer. 16, 19 h»). */
export function peakTime(from: number, step: number, col: number, cols: number, lang: 'fr' | 'en', timeZone?: string): string {
  const fine = step < 3600;
  const at = new Date((from + col * step + (fine ? 0 : step / 2)) * 1000);
  const said = (o: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat(lang === 'fr' ? 'fr-FR' : 'en-GB', { ...o, timeZone }).format(at);
  const clock = said({ hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
  const hour = fine ? clock : lang === 'fr' ? `${Number(clock.slice(0, 2))} h` : `${clock.slice(0, 2)}:00`;
  const span = cols * step;
  if (span <= 86_400) return hour;
  return span <= 7 * 86_400 ? `${said({ weekday: 'short' })} ${hour}` : `${said({ weekday: 'short', day: 'numeric' })}, ${hour}`;
}
