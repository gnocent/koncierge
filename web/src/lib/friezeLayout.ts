// The heights of a frieze whose bands say the least and the most they take, and the scale of one of its lines. Pure: no Svelte, no DOM.
import type { Cells } from './fil.ts';
import { mirror } from './frieze.ts';

export interface LaneSize { min: number; most: number; /** Highest value above the axis plus highest below: read when the band is `common`. */ span?: number }
export interface BandSize { min: number; most: number; /** Its lines share one scale. */ common?: boolean; lanes?: LaneSize[] }
/** `band`: the sum of the lines when there are some; `k`: pixels of one unit, when the scale is common. */
export interface BandHeight { band: number; lanes: number[]; k?: number }

/** The pixels a line keeps free around its curves. */
export const LANE_PAD = 6;

/** The least first; then the lines, and the bands after the first one, grow together up to their most; the first band without lines (the
 *  flow) takes what is left. `min` and `most` of a band with lines are not read. */
export function heights(bands: readonly BandSize[], room: number): BandHeight[] {
  const flow = bands.findIndex((b) => !b.lanes?.length);
  const items = bands.flatMap((b, i) => (b.lanes?.length ? b.lanes : [b]).map((q) => ({ band: i, h: q.min, most: Math.max(q.min, q.most) })));
  let left = room - items.reduce((a, q) => a + q.h, 0);
  for (let open = items.filter((q) => q.band !== flow && q.h < q.most); open.length && left > 0.01; open = open.filter((q) => q.most - q.h > 0.01)) {
    const share = left / open.length;
    for (const q of open) {
      const more = Math.min(share, q.most - q.h);
      q.h += more;
      left -= more;
    }
  }
  const spare = items.find((q) => q.band === flow);
  if (spare) spare.h += Math.max(0, left);
  return bands.map((b, i) => {
    const mine = items.filter((q) => q.band === i).map((q) => q.h);
    const band = mine.reduce((a, v) => a + v, 0);
    if (!b.lanes?.length) return { band, lanes: [] };
    if (!b.common || !b.lanes.some((l) => l.span)) return { band, lanes: mine };
    // The one `k` under which the lines, each as high as its own span asks, fill what they were given together.
    const at = (k: number) => b.lanes!.map((l) => Math.max(l.min, (l.span ?? 0) * k + LANE_PAD));
    let lo = 0, hi = band / Math.max(...b.lanes.map((l) => l.span ?? 0));
    for (let n = 0; n < 50; n++) {
      const k = (lo + hi) / 2;
      if (at(k).reduce((a, v) => a + v, 0) > band) hi = k;
      else lo = k;
    }
    return { band, lanes: at(lo), k: lo };
  });
}

const top = (l: Cells) => l.reduce<number>((a, v) => Math.max(a, v ?? 0), 0);

/** Two series added column by column; unknown where the first is. */
export const stacked = (a: Cells, b?: Cells): Cells => (b ? a.map((v, i) => (v === null || v === undefined ? null : v + (b[i] ?? 0))) : a);

/** The `span` of a line in a section on a common scale. */
export const lineSpan = (up: Cells = [], low: Cells = [], over?: Cells) => (top(stacked(up, over)) + top(low)) * 1.05;

export interface LineSeries { up?: Cells; low?: Cells; over?: Cells; usualUp?: Cells; usualLow?: Cells; wanted?: Cells; k?: number; /** The period compared: one thin line on the same scale. */ past?: Cells }

/** Where zero stands in a line of height `h` at `y`, and the pixels of one unit: the levels and the peak of a line are placed with it. */
export function lineScale(y: number, h: number, q: LineSeries): { k: number; base: number } {
  const { up = [], low = [], usualUp = [], usualLow = [], past = [] } = q;
  const pad = LANE_PAD / 2;
  if (q.wanted) return { k: (h - LANE_PAD) / (Math.max(1, top(q.wanted), top(low), top(usualUp)) * 1.06), base: y + h - pad };
  const all = stacked(up, q.over);
  if (q.k !== undefined) return { k: q.k, base: y + h / 2 + ((top(all) - top(low)) * q.k) / 2 };
  const m = mirror(y + pad, h - LANE_PAD, [...all, ...usualUp, ...past], [...low, ...usualLow]);
  return { k: m.k, base: m.up };
}

/** The marks that carry `fold`, of the same nature (gestures among themselves, operations among themselves) and starting under `gap` px
 *  of one another, become one, from the first start to the last end; only the latest group is named (a mark alone keeps its own words),
 *  and only when no other mark has words. Every group says in its bubble (`tip`) its count and the words of each of its marks; a mark
 *  alone says its own. The others are returned as they are. */
export function foldMarks<M extends { at: number; to?: number; words?: string; tip?: string; kind?: 'gesture' | 'operation'; fold?: (count: number) => string }>(marks: M[], x: (at: number) => number, gap = 14): M[] {
  const groups: M[][] = [];
  const open = new Map<string, M[]>();
  for (const m of marks.filter((q) => q.fold).sort((p, q) => p.at - q.at)) {
    const last = open.get(m.kind ?? '');
    if (last && x(m.at) - x(last.at(-1)!.at) < gap) last.push(m);
    else {
      const g = [m];
      groups.push(g);
      open.set(m.kind ?? '', g);
    }
  }
  const plain = marks.filter((q) => !q.fold);
  const named = !plain.some((q) => q.words);
  return [
    ...plain,
    ...groups.map((g, i) => {
      const ends = g.flatMap((m) => (m.to === undefined ? [] : [m.to]));
      const tip = g.length === 1 ? g[0].words : [g[0].fold!(g.length), ...g.map((m) => m.words ?? '')].filter(Boolean).join('\n');
      return { ...g[0], to: ends.length ? Math.max(...ends) : undefined, tip, words: g.length === 1 && g[0].words ? g[0].words : named && i === groups.length - 1 ? g[0].fold!(g.length) : undefined };
    }),
  ];
}

/** Where a text `wide` px long, ending at `right` or before, stands clear of the vertical lines at `xs`. */
export function clearOf(right: number, wide: number, xs: number[]): number {
  let end = right;
  for (const x of [...xs].sort((p, q) => q - p)) if (x > end - wide - 4 && x < end + 4) end = x - 8;
  return end;
}
