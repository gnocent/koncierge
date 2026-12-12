// What the strip of shapes draws (v33, C4a, figure 2): one bar per message, kept in the order of the offsets of each partition, or grouped by date when there are too many.
// Pure: it reads the page already there (the index of the shape of each message, its size, its flags). No value, no text of one.
import type { Message } from '../api/messages';

/** Up to this many partitions and messages a lane is drawn per partition; above, the messages are grouped in the order of their dates. */
export const LANES_MAX = 6;
export const BARS_MAX = 120;
/** The most frequent shapes that get a colour of their own; the others are grey. */
export const COLORED = 6;
const GROUPS = 40;

export type Kind = 'shape' | 'invalid' | 'noValue' | 'noShape';

export interface Bar {
  partition: number;
  offset: number;
  timestamp: number;
  size: number;
  kind: Kind;
  /** Rank of the shape by frequency (0 is the most frequent), or -1 when it is not among the `COLORED` first. Only for kind `shape`. */
  rank: number;
}

export interface Lane {
  partition: number;
  bars: Bar[];
}

export interface Group {
  first: Bar;
  n: number;
  /** How many of its messages are of each colour rank, then invalid, without value (key `invalid`, `noValue`, `grey`). */
  counts: Record<string, number>;
}

export type Strip = { mode: 'lanes'; lanes: Lane[]; maxSize: number } | { mode: 'grouped'; groups: Group[]; size: number; total: number };

export function kindOf(m: Message): Kind {
  if (m.invalid_json) return 'invalid';
  if (m.value_null) return 'noValue';
  return m.shape === undefined ? 'noShape' : 'shape';
}

/** The rank by frequency of each shape of the page (shape index to rank), for the `COLORED` first. */
export function ranks(items: Message[]): Map<number, number> {
  const count = new Map<number, number>();
  for (const m of items) if (kindOf(m) === 'shape') count.set(m.shape!, (count.get(m.shape!) ?? 0) + 1);
  const order = [...count.entries()].sort((a, b) => b[1] - a[1] || a[0] - b[0]).slice(0, COLORED);
  return new Map(order.map(([shape], i) => [shape, i]));
}

/** The height of a bar, from `lo` for the smallest to `hi` for the biggest message, on a logarithmic scale. */
export function barHeight(size: number, maxSize: number, lo: number, hi: number): number {
  if (size <= 0 || maxSize <= 1) return lo;
  return lo + (hi - lo) * Math.min(1, Math.log(size) / Math.log(maxSize));
}

export function strip(items: Message[]): Strip {
  const rank = ranks(items);
  const bars: Bar[] = items.map((m) => ({ partition: m.partition, offset: m.offset, timestamp: m.timestamp, size: m.size ?? 0, kind: kindOf(m), rank: kindOf(m) === 'shape' ? (rank.get(m.shape!) ?? -1) : -1 }));
  const partitions = [...new Set(bars.map((b) => b.partition))].sort((a, b) => a - b);
  if (partitions.length <= LANES_MAX && bars.length <= BARS_MAX) {
    const lanes = partitions.map((partition) => ({ partition, bars: bars.filter((b) => b.partition === partition).sort((a, b) => a.offset - b.offset) }));
    return { mode: 'lanes', lanes, maxSize: Math.max(1, ...bars.map((b) => b.size)) };
  }
  const dated = [...bars].sort((a, b) => a.timestamp - b.timestamp || a.partition - b.partition || a.offset - b.offset);
  const size = Math.ceil(dated.length / GROUPS);
  const groups: Group[] = [];
  for (let i = 0; i < dated.length; i += size) {
    const part = dated.slice(i, i + size);
    const counts: Record<string, number> = {};
    for (const b of part) {
      const k = b.kind === 'shape' ? (b.rank < 0 ? 'grey' : String(b.rank)) : b.kind;
      counts[k] = (counts[k] ?? 0) + 1;
    }
    groups.push({ first: part[0], n: part.length, counts });
  }
  return { mode: 'grouped', groups, size, total: dated.length };
}

/** The fields of the reading, with the share of the messages that have each and the types seen (figure 3). Never a value. */
export interface FieldLine {
  path: string[];
  /** Messages of the sample that have the field, over those that have a shape. */
  have: number;
  total: number;
  /** The genres seen, most frequent first, with the number of messages. */
  types: { genre: string; n: number }[];
  /** In default: absent from some messages, or seen with more than one type. */
  odd: boolean;
}

export function fieldLines(items: Message[], fields: { path: string[]; genre: string }[], shapes: number[][]): FieldLine[] {
  const per = new Map<number, number>();
  for (const m of items) if (kindOf(m) === 'shape') per.set(m.shape!, (per.get(m.shape!) ?? 0) + 1);
  const total = [...per.values()].reduce((a, b) => a + b, 0);
  const by = new Map<string, { path: string[]; have: number; types: Map<string, number> }>();
  for (const [shape, n] of per) {
    for (const i of shapes[shape] ?? []) {
      const f = fields[i];
      if (!f?.path?.length) continue;
      const k = JSON.stringify(f.path);
      const e = by.get(k) ?? { path: f.path, have: 0, types: new Map() };
      e.have += n;
      e.types.set(f.genre, (e.types.get(f.genre) ?? 0) + n);
      by.set(k, e);
    }
  }
  const lines = [...by.values()].map((e) => ({ path: e.path, have: e.have, total, types: [...e.types].map(([genre, n]) => ({ genre, n })).sort((a, b) => b.n - a.n || a.genre.localeCompare(b.genre)), odd: e.have < total || e.types.size > 1 }));
  return lines.sort((a, b) => Number(b.odd) - Number(a.odd) || a.path.join('\u0000').localeCompare(b.path.join('\u0000')));
}
