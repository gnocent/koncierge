// What to read: the four ways, what each writes in the address, and the day of production. Pure: no Svelte, no DOM, no clock.
// A patch always says `wait`: choosing in the panel fills the sentence, « Lire » reads.
import type { TimelineItem } from '../../../lib/api/topics.ts';
import type { Address, Mode } from '../../../lib/messages/address.ts';
import type { Jump } from '../../../lib/messages/jump.ts';

// Those of the address module, which cannot be imported here: it brings the router with it.
const DEFAULT_COUNT = 100;
const MAX_LAST_PARTITIONS = 1000;

export type Patch = Record<string, string | number | null>;

export const MODES: Mode[] = ['last', 'date', 'offset', 'tail'];
export type Shut = 'onePartition' | 'tooMany' | 'subset' | 'past';

/** Why a way is off, or null. */
export function shutOf(mode: Mode, a: Address, partitions: number, past = false): Shut | null {
  if (mode === 'offset') return a.partition === undefined ? 'onePartition' : null;
  if (mode === 'last') return a.partition === undefined && !a.parts && partitions > MAX_LAST_PARTITIONS ? 'tooMany' : null;
  if (mode === 'tail') return past ? 'past' : a.parts ? 'subset' : null;
  return null;
}

export const modeOf = (a: Address): Mode =>
  a.tail ? 'tail' : a.around !== undefined || a.offset !== undefined || a.untilOffset !== undefined ? 'offset' : a.from !== undefined || a.fromSpan !== undefined || a.until !== undefined ? 'date' : 'last';

const CLEARED: Patch = { offset: null, until_offset: null, from: null, until: null, around: null, before: null, after: null, last: null, cursor: null, tail: null, wait: 1 };

/** `end`: the end of the log of the partition chosen, where « Autour d'un offset » starts. */
export function pick(mode: Mode, end?: number): Patch {
  if (mode === 'date') return { ...CLEARED, from: '-PT1H' };
  if (mode === 'offset') return { ...CLEARED, around: Math.max(0, (end ?? 1) - 1) };
  if (mode === 'tail') return { ...CLEARED, tail: 1 };
  return { ...CLEARED };
}

/** A date chosen: reading goes forward from it. */
export const fromDate = (ms: number): Patch => ({ ...CLEARED, from: Math.round(ms) });

export type Window = 'hour' | 'today' | 'yesterday';
export const WINDOWS: Window[] = ['hour', 'today', 'yesterday'];

/** The bounds (ms, the end excluded) of a window, on the clock of the browser or in UTC. */
export function windowOf(w: Window, now: number, utc: boolean): [number, number] {
  if (w === 'hour') {
    const end = Math.floor(now / 1000) * 1000;
    return [end - 3_600_000, end];
  }
  const d = new Date(now);
  const midnight = (n: number) => (utc ? Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate() + n) : new Date(d.getFullYear(), d.getMonth(), d.getDate() + n).getTime());
  return w === 'today' ? [midnight(0), midnight(1)] : [midnight(-1), midnight(0)];
}

export const windowPatch = (from: number, until: number): Patch => ({ ...CLEARED, from, until });

/** Why a forced decoding is off for an account whose key or value is masked: the bytes read without the registry would say what is hidden. */
export function formatShut(format: string, keyMasked: boolean, valueMasked: boolean): 'kafkaMasked' | 'masked' | null {
  if (format === 'kafka') return keyMasked || valueMasked ? 'kafkaMasked' : null;
  return format !== 'auto' && valueMasked ? 'masked' : null;
}

/** What « Aller à » understood; null when there is nothing to write. */
export function jumpPatch(j: Jump): Patch | null {
  if (j.kind === 'around') return { ...CLEARED, partition: j.partition, around: j.offset };
  if (j.kind === 'date') return fromDate(j.ms);
  if (j.kind === 'span') return { ...CLEARED, from: j.span };
  if (j.kind === 'text') return { value: j.text, cursor: null, wait: 1 };
  return null;
}

/** The count of a reading: the last N, or a cap from a date or an offset. */
export function countPatch(mode: Mode, n: number): Patch {
  if (mode === 'last') return { last: n === DEFAULT_COUNT ? null : n, wait: 1 };
  return { limit: n === DEFAULT_COUNT ? null : n, wait: 1 };
}

export interface Day {
  from: number;
  /** ms */
  step: number;
  /** Messages produced by each step; null: not collected, which is not zero. */
  total: (number | null)[];
  produced: number;
}

export function dayOf(t: { from: number; step: number; data_from?: number; items: TimelineItem[] }, partitions?: Set<number>): Day {
  const step = t.step * 1000;
  const items = partitions ? t.items.filter((i) => partitions.has(i.partition)) : t.items;
  const n = Math.max(0, ...items.map((i) => i.produced.length));
  const total = Array.from({ length: n }, (_, k) => {
    if (t.data_from !== undefined && t.from + (k + 1) * step <= t.data_from) return null;
    let sum: number | null = null;
    for (const i of items) {
      const v = i.produced[k] as number | null | undefined;
      if (v !== null && v !== undefined) sum = (sum ?? 0) + v;
    }
    return sum;
  });
  return { from: t.from, step, total, produced: total.reduce<number>((s, v) => s + (v ?? 0), 0) };
}

export const xOf = (d: Day, ms: number, width: number) => Math.min(width, Math.max(0, ((ms - d.from) / (d.step * d.total.length || 1)) * width));

/** The hours under the axis, every four of them, kept off both ends. */
export function hoursOf(d: Day, width: number): { x: number; at: number }[] {
  const every = 4 * 3_600_000;
  const span = d.step * d.total.length;
  const out: { x: number; at: number }[] = [];
  for (let at = Math.ceil(d.from / every) * every; at < d.from + span - every / 3; at += every) {
    const x = xOf(d, at, width);
    if (x > 24 && x < width - 100) out.push({ x, at });
  }
  return out;
}

/** The date under `x`; null on a hole of the collection, where there is nothing to choose. */
export function dateAt(d: Day, x: number, width: number): number | null {
  if (!d.total.length || width <= 0) return null;
  const share = Math.min(1, Math.max(0, x / width));
  const k = Math.min(d.total.length - 1, Math.floor(share * d.total.length));
  return d.total[k] === null ? null : d.from + share * d.step * d.total.length;
}

/** The known runs of the day as areas, and the holes as spans, in a box of `width` by `height`. */
export function shapeOf(d: Day, width: number, height: number): { line: string; area: string }[] & { holes?: [number, number][] } {
  const most = Math.max(1, ...d.total.map((v) => v ?? 0));
  const slot = width / (d.total.length || 1);
  const runs: { line: string; area: string }[] & { holes?: [number, number][] } = [];
  const holes: [number, number][] = [];
  let points: [number, number][] = [];
  // A run reaches the edges of its first and last steps: a run of one step still has a surface.
  const close = () => {
    if (!points.length) return;
    points = [[points[0][0] - slot / 2, points[0][1]], ...points, [points[points.length - 1][0] + slot / 2, points[points.length - 1][1]]];
    const line = `M${points.map(([x, y]) => `${x.toFixed(1)} ${y.toFixed(1)}`).join('L')}`;
    runs.push({ line, area: `${line}L${points[points.length - 1][0].toFixed(1)} ${height}L${points[0][0].toFixed(1)} ${height}Z` });
    points = [];
  };
  d.total.forEach((v, k) => {
    if (v === null) {
      close();
      const last = holes[holes.length - 1];
      if (last && Math.abs(last[1] - k * slot) < 1e-6) last[1] = (k + 1) * slot;
      else holes.push([k * slot, (k + 1) * slot]);
      return;
    }
    points.push([(k + 0.5) * slot, height - (v / most) * (height - 4)]);
  });
  close();
  runs.holes = holes;
  return runs;
}
