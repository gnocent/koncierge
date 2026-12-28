// The geometry of « what is kept » on the Configuration tab of a topic, in px: time to the left, place to the right, a row a partition,
// each limit where it cuts; past thirty, the silhouette of them all, the erased early first. Pure: no Svelte, no DOM, no clock, no word.
import type { EffectivePartition } from '../../../lib/api/topics';
import { niceBytes } from '../../../lib/frieze.ts';
import { keptOf, type SettingsFacts } from './facts.ts';

export interface KeptRow {
  id: number;
  y: number;
  /** The thickness of its bars. */
  b: number;
  keptMs: number | null;
  size: number | null;
  /** The size erases it before the time set. */
  early: boolean;
  /** Where its kept time starts; null when it is not drawn. */
  from: number | null;
  /** Where the time set starts, when the partition loses a visible part of it. */
  lost: number | null;
  /** Where its size ends; null when not measured. */
  to: number | null;
}

export interface KeptFrame {
  w: number;
  h: number;
  /** Past thirty partitions. */
  many: boolean;
  left: { a: number; b: number };
  right: { a: number; b: number };
  mid: number;
  top: number;
  end: number;
  /** Compacted only: no time is drawn, the principle of compaction is. */
  principle: boolean;
  /** One per partition up to thirty, none past. */
  rows: KeptRow[];
  /** Past thirty: the three shapes, the erased early alone, how many and where they end. */
  /** `unsized`: the bands of the partitions whose size is not measured, to be hatched. */
  shape: { time: string | null; lost: string | null; size: string; unsized: string; early: number; rest: number; cut: number } | null;
  setX: number | null;
  limitX: number | null;
  /** Where the reader that waits the longest stands on the time. */
  readerX: number | null;
  timeTicks: { x: number; ms: number }[];
  sizeTicks: { x: number; bytes: number }[];
}

const TOP = 44;
const FOOT = 22;
const GAP = 28;
const EDGE = 14;
const HOUR = 3_600_000;
const STEPS = [6 * HOUR, 12 * HOUR, 24 * HOUR, 48 * HOUR, 168 * HOUR, 720 * HOUR];

/** The least height that keeps the rows readable; past thirty there is no row, and the boxes below stay in view. */
export const keptMin = (facts: SettingsFacts) => (facts.many ? 240 : Math.max(240, TOP + FOOT + facts.partitions.length * 14));

const sizeOf = (p: EffectivePartition) => (p.verdict === 'unknown' && p.reason === 'no_size' ? null : p.size);

export function keptFrame({ facts, w, h }: { facts: SettingsFacts; w: number; h: number }): KeptFrame {
  const n = facts.partitions.length;
  const half = Math.round(w * 0.53);
  const left = { a: EDGE, b: half - GAP };
  const right = { a: half + GAP, b: w - EDGE };
  const top = TOP, end = h - FOOT;
  const line = (end - top) / Math.max(1, n);
  const principle = facts.compact && !facts.erase;
  const set = !principle && facts.setMs !== null && facts.setMs > 0 ? facts.setMs : null;
  const limit = facts.limit !== null && facts.limit > 0 ? facts.limit : null;
  const reader = !principle && facts.reader && facts.reader.behind_ms >= 60_000 ? facts.reader.behind_ms : null;
  // A reader far past what is kept is pinned at the edge and does not flatten the rest.
  const reach = Math.max(set ?? 0, set && reader ? Math.min(reader, set * 1.6) : 0, principle ? 0 : (facts.high ?? 0));
  const span = reach * 1.14;
  const big = Math.max(limit ?? 0, ...facts.partitions.map((p) => sizeOf(p) ?? 0)) * 1.14 || 1;
  const xt = (ms: number) => left.b - ((left.b - left.a) * Math.min(ms, span)) / span;
  const xs = (v: number) => right.a + ((right.b - right.a) * v) / big;
  const early = (p: EffectivePartition) => set !== null && p.verdict === 'size' && p.kept_ms !== undefined && p.kept_ms < set;

  const rowOf = (p: EffectivePartition, i: number): KeptRow => {
    const size = sizeOf(p);
    const keptMs = keptOf(p);
    const from = !principle && span && keptMs !== null ? xt(keptMs) : null;
    const hit = early(p);
    return {
      id: p.partition, y: top + (i + 0.5) * line, b: Math.max(4, Math.min(15, line * 0.62)), keptMs, size, early: hit,
      from, lost: hit && from !== null && set! - keptMs! > set! * 0.01 ? xt(set!) : null,
      to: size === null ? null : Math.max(right.a + 1.5, xs(size)),
    };
  };

  let shape: KeptFrame['shape'] = null;
  if (facts.many) {
    const rows = [...facts.partitions]
      .sort((a, b) => Number(early(b)) - Number(early(a)) || b.size - a.size || (a.kept_ms ?? 0) - (b.kept_ms ?? 0) || a.partition - b.partition);
    const steps = (list: EffectivePartition[], x: (p: EffectivePartition) => number) => list.map((p, i) => `H${x(p).toFixed(1)}V${(top + (i + 1) * line).toFixed(2)}`).join('');
    const side = (base: number, x: (p: EffectivePartition) => number) => `M${base} ${top}${steps(rows, x)}H${base}Z`;
    const k = rows.filter(early).length;
    const timed = !principle && span > 0;
    const atTime = (p: EffectivePartition) => {
      const ms = keptOf(p);
      return ms === null ? left.b : xt(ms);
    };
    const unsized = rows.map((p, i) => (sizeOf(p) === null ? `M${right.a} ${(top + i * line).toFixed(2)}H${right.b}v${line.toFixed(2)}H${right.a}Z` : '')).join('');
    shape = {
      time: timed ? side(left.b, atTime) : null,
      lost: timed && k ? `M${xt(set!)} ${top}${steps(rows.slice(0, k), atTime)}H${xt(set!)}Z` : null,
      size: side(right.a, (p) => xs(sizeOf(p) ?? 0)),
      unsized, early: k, rest: n - k, cut: top + k * line,
    };
  }

  // Past the longest step, months by as many as keep eight ticks: a retention may be set in thousands of years.
  const month = STEPS[STEPS.length - 1];
  const step = STEPS.find((s) => span / s <= 8) ?? Math.ceil(span / (8 * month)) * month;
  const timeTicks = principle || !span ? [] : Array.from({ length: Math.floor(span / step) }, (_, i) => ({ ms: (i + 1) * step, x: xt((i + 1) * step) })).filter((tick) => tick.ms < span && tick.x - left.a > 20);
  const unit = niceBytes(big / 2.5);
  const sizeTicks: KeptFrame['sizeTicks'] = [];
  for (let v = unit; v < big * 0.94; v += unit) sizeTicks.push({ x: xs(v), bytes: v });

  return {
    w, h, many: facts.many, left, right, mid: (left.b + right.a) / 2, top, end, principle,
    rows: facts.many ? [] : facts.partitions.map(rowOf),
    shape,
    setX: set === null ? null : xt(set),
    limitX: limit === null ? null : xs(limit),
    readerX: reader === null || !span ? null : xt(reader),
    timeTicks, sizeTicks,
  };
}
