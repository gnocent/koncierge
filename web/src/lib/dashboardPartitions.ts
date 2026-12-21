// The drawing of a block of the form partitions (one bar per partition of a topic), from what the server answers and the size of
// the body of the block. Pure: no DOM, no clock, no catalogue (the texts are made by the component from `summary`).
import type { DashboardPartitions } from './api/dashboard';

const PAD_X = 6; // left and right of the bars
const TOP = 18; // the room above the bars (the mean's label sits there)
const FOOT = 18; // the identifiers, under the bars
const GAP = 2; // between two bars
const LABEL_MIN_W = 28; // two identifiers need this much between their centres
const MIN_BAR_H = 2; // a partition that weighs something is always seen
const STEPS = [1, 2, 4, 5, 10, 20, 25, 50, 100, 200, 500, 1000];

export type PartitionsSize = { w: number; h: number };

export type PartBar = {
  /** The identifier of the partition (the first of the run when packed). */
  id: number;
  bytes: number;
  under: boolean;
  x: number;
  w: number;
  /** The top of the filled part, and its height. */
  y: number;
  h: number;
};

/** What the foot of the block says: the figures, the component writes the sentence. */
export type PartitionsSummary = {
  /** The bars drawn; each is a partition unless `packed`. */
  count: number;
  /** The length of a run when the partitions are packed. */
  packed: number;
  min: number;
  max: number;
  /** The bars with a replica out of the ISR. */
  under: number;
  /** Exactly one partition: no range, the size alone. */
  single: boolean;
};

export type PartitionsLayout = {
  bars: PartBar[];
  /** The top and the bottom of the bars area. */
  top: number;
  bottom: number;
  /** The y of the mean (dashed line); null when no bar weighs anything. */
  mean: number | null;
  /** The identifiers written under the bars: the x of their centre and their text. */
  ticks: { x: number; label: string }[];
  summary: PartitionsSummary;
  empty: boolean;
};

/** The step between two labelled bars: the smallest of STEPS that leaves LABEL_MIN_W between two centres. */
export function tickStep(pitch: number): number {
  for (const s of STEPS) if (s * pitch >= LABEL_MIN_W) return s;
  return STEPS[STEPS.length - 1];
}

/** The last partition of the run that starts at `id`: the run is `run` long, the last one stops at `last`. */
export function runEnd(id: number, run: number, last?: number): number {
  const end = id + Math.max(1, run) - 1;
  return last === undefined ? end : Math.min(end, last);
}

export function layoutPartitions(data: DashboardPartitions | undefined, size: PartitionsSize): PartitionsLayout {
  const parts = data?.parts ?? [];
  const top = TOP;
  const bottom = Math.max(top + 1, size.h - FOOT);
  const n = parts.length;
  if (n === 0) {
    return { bars: [], top, bottom, mean: null, ticks: [], summary: { count: 0, packed: 0, min: 0, max: 0, under: 0, single: false }, empty: true };
  }
  const area = Math.max(1, size.w - 2 * PAD_X);
  // every bar fits in the area: the pitch is the share of each, the gap a third of it at most
  const pitch = area / n;
  const barW = Math.max(1, pitch - Math.min(GAP, pitch / 3));
  const max = Math.max(...parts.map((p) => p.bytes), data?.mean ?? 0);
  const H = bottom - top;
  const bars: PartBar[] = parts.map((p, i) => {
    const h = max > 0 && p.bytes > 0 ? Math.max(MIN_BAR_H, (p.bytes / max) * H) : 0;
    return { id: p.id, bytes: p.bytes, under: p.under, x: PAD_X + i * pitch, w: barW, y: bottom - h, h };
  });
  const step = tickStep(pitch);
  const ticks = bars.filter((_, i) => i % step === 0).map((b) => ({ x: b.x + b.w / 2, label: String(b.id) }));
  const sizes = parts.map((p) => p.bytes);
  return {
    bars,
    top,
    bottom,
    mean: max > 0 && (data?.mean ?? 0) > 0 ? bottom - ((data?.mean ?? 0) / max) * H : null,
    ticks,
    summary: {
      count: n,
      packed: data?.packed ?? 0,
      min: Math.min(...sizes),
      max: Math.max(...sizes),
      under: parts.filter((p) => p.under).length,
      single: n === 1 && !data?.packed,
    },
    empty: false,
  };
}
