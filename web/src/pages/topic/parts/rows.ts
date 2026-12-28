// The geometry of the drawing of the Partitions tab of a topic up to thirty partitions, in px: one line a partition with its weight, its
// copies on the brokers of their racks, and under them what each broker holds. Pure: no Svelte, no DOM, no clock, no sentence, no colour.
import { overShare, type PartsBroker, type PartsFacts, type PartsPartition, type WeightKey } from './facts.ts';

export interface RowsCopy {
  broker: number;
  x: number;
  lead: boolean;
  behind: boolean;
  coming: boolean;
  /** Leader that is not the preferred replica. */
  away: boolean;
  preferred: boolean;
}

export interface Row {
  p: PartsPartition;
  y: number;
  /** Null: not measured. */
  value: number | null;
  /** The length of its bar, px. */
  len: number;
  hot: 'warn' | 'bad' | null;
  chosen: boolean;
  /** The centre of the leader; null when offline. */
  lead: number | null;
  /** The thickness of what is written into it. */
  ribbon: number;
  copies: RowsCopy[];
}

export interface RowsRack {
  name: string;
  x: number;
  w: number;
  copies: number;
}

export interface RowsBroker {
  b: PartsBroker;
  x: number;
  /** Heights of its copies and of the leaders among them, px. */
  copies: number;
  leads: number;
  heavy: boolean;
}

export interface RowsFrame {
  w: number;
  h: number;
  x: { p: number; a: number; v: number; z: number; b: number };
  /** The height of a line, and that of a copy and its width. */
  line: number;
  copy: { w: number; h: number };
  bar: number;
  top: number;
  end: number;
  racks: RowsRack[];
  rows: Row[];
  /** Where the median of the drawn weight stands; null when it is not drawn. */
  median: number | null;
  brokers: RowsBroker[];
  brokerBase: number;
  brokerWidth: number;
  /** The width of a column of broker. */
  column: number;
  /** The broker that stands out and how many times its share it holds, to say under the columns; null when none. */
  uneven: { id: number; times: number } | null;
}

const GAP = 12;
const COLUMN_MIN = 22;
const ROW_MIN = 16;
const TOP = 50;
const FOOTER = 74;
const BROKER_H = 36;
/** The least width of a group of brokers: its picture and « Perdus ». */
const NAME = 74;

const columnsAt = (w: number) => (w >= 1000 ? { p: 14, a: 62, v: 330, z: 372 } : { p: 14, a: 62, v: 282, z: 318 });

/** The least height and width that keep the lines and the columns readable. */
export function rowsMin(facts: PartsFacts, lines = facts.partitions.length): { w: number; h: number } {
  const cols = Math.max(1, facts.brokers.length);
  return { w: Math.max(900, 318 + cols * COLUMN_MIN + GAP * Math.max(0, facts.racks.length - 1) + 14), h: TOP + FOOTER + lines * ROW_MIN };
}

interface Input {
  facts: PartsFacts;
  weight: WeightKey;
  w: number;
  h: number;
  chosen: number | null;
  /** The lines a filter keeps; the brokers, the median and the scales stay those of the whole. */
  shown?: PartsPartition[];
}

export function rowsFrame({ facts, weight, w, h, chosen, shown = facts.partitions }: Input): RowsFrame {
  const x = { ...columnsAt(w), b: w - 14 };
  const n = facts.partitions.length;
  const line = Math.min(58, (h - FOOTER - TOP) / Math.max(1, shown.length));
  const cols = Math.max(1, facts.brokers.length);
  // A group of one or two brokers beside larger ones keeps the room of its name.
  const room = x.b - x.z - GAP * Math.max(0, facts.racks.length - 1);
  const tight = facts.racks.filter((r) => (room / cols) * r.brokers.length < NAME);
  const wide = tight.length < facts.racks.length ? tight : [];
  const rest = (room - NAME * wide.length) / Math.max(1, cols - wide.reduce((n, r) => n + r.brokers.length, 0));
  const columnOf = (r: { brokers: unknown[] }) => (wide.includes(r as (typeof wide)[number]) ? NAME / Math.max(1, r.brokers.length) : rest);
  const column = Math.min(rest, ...wide.map(columnOf));

  const at = new Map<number, number>();
  let left = x.z;
  const racks = facts.racks.map((r) => {
    const own = columnOf(r), width = own * r.brokers.length;
    r.brokers.forEach((b, i) => at.set(b.id, left + own * (i + 0.5)));
    const rack = { name: r.name, x: left, w: width, copies: r.brokers.reduce((a, b) => a + b.copies.length, 0) };
    left += width + GAP;
    return rack;
  });

  const most = Math.max(...facts.partitions.map((p) => p.weight[weight] ?? 0), 0);
  // What is left of its column once the figure is written, « 5 038 non lus » being the longest, and a margin.
  const length = x.v - x.a - (weight === 'lag' ? 128 : w >= 1000 ? 112 : 96);
  const rateOf = (p: PartsPartition) => p.rate ?? p.weight.produced ?? 0;
  const busiest = Math.max(...facts.partitions.map(rateOf), 0);
  const high = Math.max(6, Math.min(24, line - 4));
  const copy = { w: Math.max(4, Math.min(column - 6, high * 1.5, 36)), h: high };

  const rows: Row[] = shown.map((p, i) => {
    const value = p.weight[weight];
    const hot = weight === 'lag' ? (p.late ? (p.late.level === 'bad' ? 'bad' : 'warn') : null) : facts.heavy[weight].includes(p) ? 'warn' : null;
    return {
      p,
      y: TOP + (i + 0.5) * line,
      value,
      len: value && most ? Math.max(2, (length * value) / most) : 0,
      hot,
      chosen: p.id === chosen,
      lead: p.off ? null : (at.get(p.leader) ?? null),
      ribbon: Math.max(1.4, busiest ? Math.min(line * 0.5, 13) * Math.sqrt(rateOf(p) / busiest) : 0),
      copies: p.replicas.map((id) => ({
        broker: id,
        x: at.get(id)!,
        lead: p.leader === id,
        behind: p.behind.includes(id),
        coming: !!p.adding?.includes(id),
        away: p.leader === id && p.away,
        preferred: p.preferred === id,
      })),
    };
  });

  const reference = facts.median[weight];
  const median = n > 2 && reference !== null && most && reference / most > 0.12 ? x.a + (length * reference) / most : null;

  const fair = facts.copies / cols;
  const peak = Math.max(fair, ...facts.brokers.map((b) => b.copies.length), 1);
  const brokers = facts.brokers.map((b) => ({
    b,
    x: at.get(b.id)!,
    copies: (BROKER_H * b.copies.length) / peak,
    leads: (BROKER_H * b.leads.length) / peak,
    heavy: facts.heavyBrokers.includes(b.id),
  }));
  // Which brokers stand out is the server's to say; here, by how much: the greater of its copies and its leaders over an equal share.
  const over = facts.brokers
    .filter((b) => facts.heavyBrokers.includes(b.id))
    .map((b) => ({ id: b.id, times: overShare(facts, b) }))
    .sort((a, b) => b.times - a.times);

  return {
    w,
    h,
    x,
    line,
    copy,
    bar: Math.max(5, Math.min(16, line * 0.46)),
    top: TOP,
    end: TOP + shown.length * line,
    racks,
    rows,
    median,
    brokers,
    brokerBase: h - 24,
    brokerWidth: Math.max(4, Math.min(26, column - 8)),
    column,
    uneven: over[0] ?? null,
  };
}
