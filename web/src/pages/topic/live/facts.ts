// What the Activity tab of a topic draws and says, out of the answers of the server. Pure: no Svelte, no word, no clock. What is not
// measured is null, never 0 and never « up to date ».
import type { DistAxis, TopicTimeline } from '../../../lib/api/topics';

/** Past SHOWN readers, SHOWN - 1 are drawn and the rest counted; past BAND_ABOVE partitions, BANDS packs of ranks. */
export const SHOWN = 5, BAND_ABOVE = 60, BANDS = 10;
const LATE_MS = 60_000;

export interface ReaderIn {
  group: string;
  members?: number;
  coordination?: string;
  active?: string;
  rate?: number;
  rate_unknown?: boolean;
  /** The rate is a floor. */
  rate_partial?: boolean;
  lag?: number;
  lag_unreadable?: string | boolean;
  /** Seconds. */
  delay?: number;
  behind?: { age?: number; hi?: number; lo?: number; open?: boolean };
  /** Partitions with messages waiting and no known age. */
  undated?: number;
  lost_messages?: number;
}
export interface Reader { group: string; members: number | null; stopped: boolean; late: boolean; age: number | null; ageFloor: boolean; lag: number | null; rate: number | null; floor: boolean; lost: number | null }
export interface Line { partition: number; cells: (number | null)[]; now: number | null }
export interface Band { lo: number; hi: number; cells: (number | null)[]; now: number | null }

const mean = (l: (number | null)[]): number | null => {
  const known = l.filter((v): v is number => v !== null);
  return known.length ? known.reduce((a, b) => a + b, 0) / known.length : null;
};
const desc = (a: number | null, b: number | null) => (b ?? -1) - (a ?? -1);

/** The rate of a node of the flow; its 0 with `rate_partial` is that of nothing measured. */
export const nodeRate = (node?: { rate?: number; rate_partial?: boolean }): number | null => (node?.rate_partial && !node.rate ? null : (node?.rate ?? null));

/** The reason to say a reading failed: the flow, unless it was never read and the readers were (`drawn`: what is read is drawn
 *  then); the readers once read, or old ones would pass for those of now. */
export const failure = (flow: PromiseSettledResult<unknown>, groups: PromiseSettledResult<unknown>, read: boolean, drawn = true): unknown =>
  flow.status === 'rejected' && (drawn || groups.status === 'rejected') ? flow.reason : read && groups.status === 'rejected' ? groups.reason : undefined;

/** The columns of a drawing whose rates were not read: nothing is known in any of them. From and to in ms. */
export const blank = (from: number, to: number, n: number) => ({ cells: Array<number | null>(n).fill(null), from: from / 1000, step: (to - from) / 1000 / n, n });

/** The node the flow must not fold: the consumer group the address names. */
export const keptReader = (lu: string | null): string | undefined => (lu?.startsWith('group:') ? `g:${lu.slice(6)}` : undefined);

/** How long it keeps a message: `forever` without delete or without a limit (compact,delete still erases), ms, or not known. */
export const during = (r?: { verdict: string; set_ms?: number }): 'forever' | number | null =>
  r?.verdict === 'compacted' || r?.verdict === 'unlimited' ? 'forever' : r?.set_ms && r.set_ms > 0 ? r.set_ms : null;

/** `axis`: the produced axis of the distribution; absent (a past date) nobody is named hot. At a past date the last columns say the rate. */
export function partitions(timeline: TopicTimeline | null, now: { id: number; rate?: number }[], axis?: DistAxis, past = false) {
  const rate = new Map(now.map((p) => [p.id, p.rate]));
  const rows: Line[] = (timeline?.items ?? []).map((it) => {
    const cells = it.produced.map((v) => (v >= 0 && timeline!.step > 0 ? v / timeline!.step : null));
    return { partition: it.partition, cells, now: past ? ([...cells.slice(-3)].reverse().find((v) => v !== null) ?? null) : (rate.get(it.partition) ?? null) };
  });
  rows.sort((a, b) => desc(a.now, b.now) || a.partition - b.partition);
  const hot = new Set((axis?.outliers ?? []).map(Number));
  const total = (axis?.values ?? []).reduce((a, v) => a + v.value, 0);
  const share = hot.size && total > 0 ? axis!.values.filter((v) => hot.has(Number(v.id))).reduce((a, v) => a + v.value, 0) / total : null;
  const rest = rows.filter((r) => !hot.has(r.partition));
  let bands: Band[] | null = null;
  if (rows.length > BAND_ABOVE) {
    const cols = Math.max(0, ...rows.map((r) => r.cells.length));
    bands = Array.from({ length: BANDS }, (_, k) => {
      const lo = Math.floor((k * rest.length) / BANDS), pack = rest.slice(lo, Math.floor(((k + 1) * rest.length) / BANDS));
      return { lo: lo + 1, hi: lo + pack.length, cells: Array.from({ length: cols }, (_, c) => mean(pack.map((r) => r.cells[c] ?? null))), now: mean(pack.map((r) => r.now)) };
    }).filter((b) => b.hi >= b.lo);
  }
    // Only a measured axis says whether one partition stands out.
  return { rows, bands, hot: rows.filter((r) => hot.has(r.partition)), share, judged: !!axis && axis.note !== 'unmeasured' };
}

export function reader(g: ReaderIn): Reader {
  const stopped = g.coordination === 'manual' ? g.active === 'inactive' : g.members === 0;
  const lag = g.lag_unreadable ? null : (g.lag ?? null);
  const b = g.behind;
  const known = lag === null ? null : lag === 0 ? 0 : (b?.age ?? b?.hi ?? b?.lo ?? (g.delay === undefined ? null : g.delay * 1000));
  // A floor under a minute does not say whether the reader is late.
  const floor = !!lag && (!!g.undated || !!b?.open);
  const age = floor && known !== null && known < LATE_MS ? null : known;
  return {
    group: g.group, members: g.members ?? null, stopped, late: !!lag && age !== null && age >= LATE_MS, age, ageFloor: floor && age !== null, lag,
    rate: g.rate_unknown ? null : (g.rate ?? null), floor: !!g.rate_partial, lost: g.lost_messages ?? null,
  };
}

/** A stopped reader with something left to read: the one that is spoken of. */
export const halted = (r: Reader) => r.stopped && !!r.lag;

/** The stopped that have a lag first, then the late, both from the oldest, then the greatest readers. */
export function readers(list: ReaderIn[] | null) {
  if (list === null) return null;
  const rank = (r: Reader) => (halted(r) ? 2 : r.late && !r.stopped ? 1 : 0);
  const all = list.map(reader).sort((a, b) => rank(b) - rank(a) || (rank(a) ? desc(a.age, b.age) : 0) || desc(a.rate, b.rate) || a.group.localeCompare(b.group));
  const shown = all.length > SHOWN ? all.slice(0, SHOWN - 1) : all;
  const rest = all.slice(shown.length);
  const known = all.filter((r) => r.rate !== null);
  return {
    all, shown,
    rest: { count: rest.length, late: rest.filter((r) => r.late).length, undated: rest.filter((r) => r.age === null).length },
    /** `atLeast`: a reader is missing from the sum, or counts for less than it reads. */
    read: { total: all.length && !known.length ? null : known.reduce((a, r) => a + r.rate!, 0), atLeast: known.length < all.length || known.some((r) => r.floor) },
  };
}

/** What one copy keeps, out of the curve of the bytes of the topic (every copy); `since`: the date of its first measure, ms. */
export function kept(points: { t: number; v: number | null }[] | null, replication: number) {
  const known = (points ?? []).filter((p): p is { t: number; v: number } => p.v !== null);
  if (!known.length || replication <= 0) return { bytes: null, delta: null, since: null };
  const first = known[0], last = known[known.length - 1];
  return { bytes: last.v / replication, delta: known.length > 1 ? (last.v - first.v) / replication : null, since: first.t };
}

/** The first measure of what is kept, ms, when it starts after the window (a tenth of it); else the window says it. */
export const keptSince = (since: number | null, now: number, period: number): number | undefined => (since !== null && since > now - period + period / 10 ? since : undefined);
