// The geometry of the drawing of the Partitions tab of a topic past thirty partitions, in px: one square a partition by number, the
// brokers in their racks, and the ways of the few partitions told apart. Pure: no Svelte, no DOM, no clock, no sentence, no colour.
import type { PartsBroker, PartsFacts, PartsPartition, WeightKey } from './facts.ts';

export interface GridCell {
  p: PartsPartition;
  x: number;
  y: number;
  /** Null: not measured. */
  value: number | null;
  /** How full its square is painted, 0 to 1: its weight over twice the median. */
  depth: number;
  hot: 'warn' | 'bad' | null;
  chosen: boolean;
  /** Breaks the rule of the racks. */
  broken: boolean;
}

export interface GridBroker {
  b: PartsBroker;
  x: number;
  y: number;
  w: number;
  h: number;
  /** Room for two lines. */
  tall: boolean;
  bar: { x: number; y: number; w: number; copies: number; leads: number };
  /** The partitions told apart that it leads. */
  hot: PartsPartition[];
  /** It holds a copy of a partition whose ways are drawn. */
  tied: boolean;
}

export interface GridRack {
  name: string;
  x: number;
  y: number;
  w: number;
  h: number;
  leads: number;
  brokers: GridBroker[];
}

export interface GridWay {
  partition: number;
  broker: number;
  d: string;
  lead: boolean;
  behind: boolean;
  hot: boolean;
}

export interface GridFrame {
  w: number;
  h: number;
  cols: number;
  cell: { w: number; h: number };
  /** Words in each square, only its number, or neither. */
  told: boolean;
  numbered: boolean;
  /** The first number of each row, when the squares carry none. */
  labels: { y: number; id: number }[];
  /** The right edge of the squares and the left edge of the racks. */
  end: number;
  zx: number;
  cells: GridCell[];
  racks: GridRack[];
  ways: GridWay[];
}

const TOP = 32;
const SQUARE_MIN = 6;
const BOX_MIN = 24;
const colsOf = (k: number) => (k <= 4 ? 2 : 3);
const gapOf = (n: number) => (n > 250 ? 3 : 4);

/** The least height that keeps the squares and the boxes of the brokers readable. */
export function gridMin(facts: PartsFacts): number {
  const n = facts.partitions.length;
  const squares = TOP + 2 + Math.ceil(n / (n > 300 ? 25 : 40)) * (SQUARE_MIN + gapOf(n));
  const racks = TOP + 2 + facts.racks.reduce((a, r) => a + 38 + Math.ceil(r.brokers.length / colsOf(r.brokers.length)) * (BOX_MIN + 6) + 10, 0);
  return Math.max(480, squares, racks);
}

interface Input {
  facts: PartsFacts;
  weight: WeightKey;
  w: number;
  h: number;
  chosen: number | null;
  /** The squares a narrowing keeps; the brokers and their figures stay those of the whole. */
  shown?: PartsPartition[];
}

export function gridFrame({ facts, weight, w, h, chosen, shown = facts.partitions }: Input): GridFrame {
  const n = shown.length;
  const wide = w >= 1000;
  const tiny = n > 300;
  const x0 = tiny ? 44 : 14;
  const wl = Math.round(w * (wide ? 0.5 : 0.47)) - (tiny ? 30 : 0);
  const hl = h - TOP - 2;
  const gap = gapOf(n);
  let cols = 1;
  let best = -Infinity;
  for (let c = 5; c <= 60; c++) {
    const side = Math.min((wl + gap) / c - gap, (hl + gap) / Math.ceil(n / c) - gap, 62);
    if (side > best + 0.01) (best = side), (cols = c);
  }
  if (tiny) cols = wide ? 25 : 20;
  const rows = Math.ceil(n / cols);
  const sh = Math.min(62, (hl + gap) / rows - gap);
  const sw = (wl + gap) / cols - gap;
  const numbered = sw >= String(n).length * 7.2 + 4 && sh >= 15;

  const stands = weight === 'lag' ? (facts.late ?? []) : facts.heavy[weight];
  const median = facts.median[weight] || 1;
  const cells: GridCell[] = shown.map((p, i) => {
    const value = p.weight[weight];
    return {
      p,
      x: x0 + (i % cols) * (sw + gap),
      y: TOP + Math.floor(i / cols) * (sh + gap),
      value,
      depth: value === null ? 0 : weight === 'lag' && value < 100 ? 0.05 : Math.max(0.08, Math.min(1, value / median / 2)),
      hot: !stands.includes(p) ? null : weight === 'lag' && p.late?.level === 'bad' ? 'bad' : 'warn',
      chosen: p.id === chosen,
      broken: facts.broken.includes(p),
    };
  });

  const told = shown.find((p) => p.id === chosen);
  const tied = [...new Set([...stands.slice(0, 3), ...(told ? [told] : [])])];

  const zx = x0 + wl + (wide ? 104 : 72);
  const zw = w - 14 - zx;
  const zh = (hl - 10 * Math.max(0, facts.racks.length - 1)) / Math.max(1, facts.racks.length);
  const peak = Math.max(1, ...facts.brokers.map((b) => b.copies.length));
  const place = new Map<number, { x: number; y: number }>();
  const racks: GridRack[] = facts.racks.map((r, i) => {
    const y = TOP + i * (zh + 10);
    const per = colsOf(r.brokers.length);
    const bw = (zw - 24 - 8 * (per - 1)) / per;
    const lines = Math.ceil(r.brokers.length / per);
    const bh = Math.min(58, (zh - 38 - 6 * (lines - 1)) / lines);
    const brokers = r.brokers.map((b, j) => {
      const x = zx + 14 + (j % per) * (bw + 8);
      const by = y + 31 + Math.floor(j / per) * (bh + 6);
      const tall = bh >= 42;
      place.set(b.id, { x, y: by + bh / 2 });
      const width = tall ? bw - 20 : Math.max(0, bw - 32 - (b.behind.length ? 72 : 34));
      return {
        b,
        x,
        y: by,
        w: bw,
        h: bh,
        tall,
        bar: { x: tall ? x + 10 : x + 32, y: tall ? by + bh - 17 : by + bh / 2 - 4, w: width, copies: (width * b.copies.length) / peak, leads: (width * b.leads.length) / peak },
        hot: stands.filter((p) => !p.off && p.leader === b.id),
        tied: tied.some((p) => p.replicas.includes(b.id)),
      };
    });
    return { name: r.name, x: zx, y, w: zw, h: zh, leads: r.brokers.reduce((a, b) => a + b.leads.length, 0), brokers };
  });

  const at = new Map(cells.map((c) => [c.p.id, c]));
  const xm = x0 + wl + 2;
  const xe = zx + 4;
  const ways: GridWay[] = tied.filter((p) => at.has(p.id)).flatMap((p) =>
    p.replicas.flatMap((broker) => {
      const c = at.get(p.id)!;
      const to = place.get(broker);
      if (!to) return [];
      const y = (c.y + sh / 2).toFixed(1);
      const ty = to.y.toFixed(1);
      const mid = (xm + xe) / 2;
      const d = `M${(c.x + sw / 2).toFixed(1)} ${y}H${xm}C${mid} ${y} ${mid} ${ty} ${xe} ${ty}H${to.x + 4}`;
      return [{ partition: p.id, broker, d, lead: p.leader === broker, behind: p.behind.includes(broker), hot: stands.includes(p) }];
    }),
  );

  return {
    w,
    h,
    cols,
    cell: { w: sw, h: sh },
    told: sw >= 58 && sh >= 42,
    numbered,
    labels: numbered ? [] : Array.from({ length: rows }, (_, i) => ({ y: TOP + i * (sh + gap) + sh / 2, id: shown[i * cols].id })),
    end: x0 + wl,
    zx,
    cells,
    racks,
    ways,
  };
}
