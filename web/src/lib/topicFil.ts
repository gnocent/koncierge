// The model of the first view of a topic (the thread): from the response of the flow route to the series of the strip and the
// readers, with the reader the strip follows. Pure: types only from the api, no rune, no call.
import type { Flow, FlowCurve, FlowNode } from './api/flow';
import type { TopicTimeline } from './api/topics';
import { resample, type Win } from './fil.ts';
import { lagSeconds } from './lagtime.ts';

/** One group reading the topic: its series over the window (null where a column has no measure) and its figures of the moment. */
export interface Reader {
  group: string;
  read: (number | null)[];
  lag: (number | null)[];
  /** Read rate (msg/s) and lag (messages) of the moment: the node of the flow when it carries them, else the last measured column. */
  rateNow: number | null;
  lagNow: number | null;
  /** The lag in seconds: the `delay` of the node, else `lagSeconds`; null when there is neither a delay nor a rate to divide by. */
  lagSecondsNow: number | null;
}

export interface TopicFil {
  from: number;
  step: number;
  cols: number;
  produced: (number | null)[];
  readers: Reader[];
  selected: string | null;
  seriesUnavailable: boolean;
}

const cellsOf = (c: FlowCurve | undefined): (number | null)[] => c?.cells ?? [];
const lastKnown = (cells: (number | null)[]): number | null => {
  for (let i = cells.length - 1; i >= 0; i--) if (cells[i] !== null && cells[i] !== undefined) return cells[i];
  return null;
};
const num = (v: number | undefined | null): number | null => (typeof v === 'number' && Number.isFinite(v) ? v : null);
const byName = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0);
/** Larger first; a missing figure counts as 0. */
const desc = (a: number | null, b: number | null) => (b ?? 0) - (a ?? 0);

function readerOf(flow: Flow, node: FlowNode, ok: boolean): Reader {
  const read = ok ? cellsOf(flow.read_series?.[node.id]) : [];
  const lag = ok ? cellsOf(flow.lag_series?.[node.id]) : [];
  const rateNow = num(node.rate) ?? lastKnown(read);
  const lagNow = num(node.lag) ?? lastKnown(lag);
  // The delay the server gives is the one the state of the group rests on: the same figure as everywhere else, when it is there.
  const lagSecondsNow = num(node.delay) ?? (lagNow === null ? null : lagSeconds(lagNow, rateNow));
  return { group: node.name, read, lag, rateNow, lagNow, lagSecondsNow };
}

/** A lag in messages with no duration to put on it (the group reads nothing): the gravest case, it goes first. */
const stuck = (r: Reader) => r.lagSecondsNow === null && (r.lagNow ?? 0) > 0;

/** Gravest reader first: the ones with a lag in messages and no duration (by messages), then the longest lag in time, then in messages, then the larger read rate, then the name. */
function compare(a: Reader, b: Reader): number {
  const [sa, sb] = [stuck(a), stuck(b)];
  if (sa !== sb) return sa ? -1 : 1;
  if (sa) return desc(a.lagNow, b.lagNow) || byName(a.group, b.group);
  return desc(a.lagSecondsNow, b.lagSecondsNow) || desc(a.lagNow, b.lagNow) || desc(a.rateNow, b.rateNow) || byName(a.group, b.group);
}

/** `wanted` when it is one of the readers, else the first of the order (which is the default choice); null with no reader. */
export function topicFil(flow: Flow, topic: string, wanted?: string | null): TopicFil {
  const unavailable = flow.series_unavailable === true || flow.series_from === undefined || flow.series_step === undefined;
  const readers = (flow.groups ?? []).map((n) => readerOf(flow, n, !unavailable)).sort(compare);
  const produced = unavailable ? [] : cellsOf(flow.produced_series?.[`t:${topic}`]);
  const cols = Math.max(produced.length, ...readers.map((r) => Math.max(r.read.length, r.lag.length)));
  const picked = wanted && readers.some((r) => r.group === wanted) ? wanted : (readers[0]?.group ?? null);
  return { from: flow.series_from ?? 0, step: flow.series_step ?? 0, cols, produced, readers, selected: picked, seriesUnavailable: unavailable };
}

// ---- Partitions (the carpet) ----

/** One partition over the window: its produced rate (msg/s) per column (null where unknown, never 0), its mean and its last measured value. */
export interface PartitionRow { partition: number; cells: (number | null)[]; mean: number | null; now: number | null }
/** A group of partitions of equal rank (ranks `lo` to `hi` included, 1 = the most loaded), with the mean of its members per column. */
export interface PartitionBand { lo: number; hi: number; count: number; cells: (number | null)[]; now: number | null }
export interface Partitions {
  /** Every partition, most loaded first (mean over the window; unknown last; then by number). */
  rows: PartitionRow[];
  /** `bands` replaces the lines beyond `BAND_ABOVE` partitions; null otherwise. */
  bands: PartitionBand[] | null;
  total: number;
  median: number | null;
  /** The partitions that stand out from the median (at least twice it), 3 at most, most loaded first, and their part of the whole throughput (0 to 1). */
  heavy: number[];
  share: number | null;
  /** The most loaded over the median; null with fewer than 2 partitions, or a median of 0. */
  skew: number | null;
}

export const BAND_ABOVE = 60;
export const BANDS = 10;
export const FOLD_READERS = 6;

const meanOf = (cells: (number | null)[]): number | null => {
  let s = 0, n = 0;
  for (const v of cells) if (v !== null) { s += v; n++; }
  return n ? s / n : null;
};
const median = (v: number[]): number | null => {
  if (!v.length) return null;
  const s = [...v].sort((a, b) => a - b), m = s.length >> 1;
  return s.length % 2 ? s[m] : (s[m - 1] + s[m]) / 2;
};

/** From the timeline of the topic (messages per step, -1 when not read): the lines, or the bands beyond 60 partitions. `win` brings the cells onto the columns of the strip. */
export function partitionsOf(tl: TopicTimeline | null | undefined, win?: Win): Partitions {
  const rows: PartitionRow[] = (tl?.items ?? []).map((it) => {
    const rate = it.produced.map((v) => (typeof v === 'number' && v >= 0 && tl!.step > 0 ? v / tl!.step : null));
    const cells = win ? resample(rate, tl!.from / 1000, tl!.step, win) : rate;
    return { partition: it.partition, cells, mean: meanOf(cells), now: lastKnown(cells) };
  });
  rows.sort((a, b) => (b.mean ?? -1) - (a.mean ?? -1) || a.partition - b.partition);
  const means = rows.map((r) => r.mean).filter((v): v is number => v !== null);
  const med = median(means), top = rows[0]?.mean ?? null;
  const total = means.reduce((a, b) => a + b, 0);
  const heavyRows = med === null || rows.length < 2 ? [] : rows.filter((r) => r.mean !== null && r.mean > 0 && r.mean >= 2 * med).slice(0, 3);
  const heavySum = heavyRows.reduce((a, r) => a + (r.mean as number), 0);
  const cols = Math.max(0, ...rows.map((r) => r.cells.length));
  let bands: PartitionBand[] | null = null;
  if (rows.length > BAND_ABOVE) {
    bands = Array.from({ length: BANDS }, (_, k) => {
      const part = rows.slice(Math.floor((k * rows.length) / BANDS), Math.floor(((k + 1) * rows.length) / BANDS));
      const cells = Array.from({ length: cols }, (_, c) => meanOf(part.map((r) => r.cells[c] ?? null)));
      return { lo: Math.floor((k * rows.length) / BANDS) + 1, hi: Math.floor(((k + 1) * rows.length) / BANDS), count: part.length, cells, now: meanOf(part.map((r) => r.now)) };
    });
  }
  return {
    rows, bands, total: rows.length, median: med,
    heavy: heavyRows.map((r) => r.partition),
    share: heavyRows.length && total > 0 ? heavySum / total : null,
    skew: rows.length >= 2 && top !== null && med !== null && med > 0 ? top / med : null,
  };
}

// ---- Readers, folded ----

export interface ReadersFolded {
  /** At most 6 lines, in the order of `topicFil`; the followed reader is always one of them (it takes the place of the last). */
  rows: Reader[];
  /** The ones left out: their count, whether they are all up to date, and the gravest of them when not (the first of the order). */
  others: { count: number; upToDate: boolean; worst: Reader | null };
}

export function foldReaders(fil: TopicFil, max = FOLD_READERS): ReadersFolded {
  const all = fil.readers;
  let rows = all.slice(0, max);
  const sel = all.find((r) => r.group === fil.selected);
  if (sel && !rows.includes(sel)) rows = [...all.slice(0, max - 1), sel];
  const rest = all.filter((r) => !rows.includes(r));
  const behind = rest.find((r) => (r.lagNow ?? 0) > 0 || (r.lagSecondsNow ?? 0) > 0) ?? null;
  return { rows, others: { count: rest.length, upToDate: behind === null, worst: behind } };
}
