// The strands of one family: one out of its bar per consumer group, the others counted. A strand is as thick as the share of what
// enters that its group reads: full for a group that keeps up, thin for a slow one; no scale is shared between families. Pure: geometry only.
import type { FamilyReader } from './top.ts';

/** The age from which a reader is drawn late, in seconds. */
const LATE_S = 300;
/** The thickest stream, and the thinnest that is still seen. */
const THINNEST = 1.6;

export interface Box {
  x1: number;
  /** The right edge of the bar. */
  b1: number;
  y: number;
  h: number;
  /** The room kept for the names of the groups; 0: none is written. */
  named: number;
}

/** What `rate` is of the `entry` that goes in, as a thickness; the thinnest that is seen when something is read. */
export function thickness(rate: number, entry: number, thickest: number): number {
  return rate > 0 && entry > 0 ? Math.max(THINNEST, thickest * Math.min(1, rate / entry)) : 0;
}

/** `unmeasured`: its rate is not known. `read`: a group that reads; `idle`: it has members and reads nothing; `stopped`: nobody reads in it. */
export type StrandKind = 'read' | 'idle' | 'stopped' | 'unmeasured';

export interface Strand {
  reader: FamilyReader;
  kind: StrandKind;
  late: boolean;
  d: string;
  width: number;
  /** The mark at the end of the strand, by its centre. */
  y: number;
}

export interface Streams {
  strands: Strand[];
  /** The marks are squares of side `size` centred on `x`. */
  mark: { x: number; size: number };
  rest: { count: number; y: number } | null;
  /** Nobody reads the family: a stub that ends on a bar. */
  none: { x0: number; x1: number; y: number } | null;
}

const n1 = (v: number) => Math.round(v * 10) / 10;
const curve = (x0: number, y0: number, x1: number, y1: number, mid: number) => `M${n1(x0)} ${n1(y0)}C${n1(mid)} ${n1(y0)} ${n1(mid)} ${n1(y1)} ${n1(x1)} ${n1(y1)}`;

/** `total` is the number of consumer groups of the family, `readers` those the server names. */
export function streams(family: { rate?: number; groups: number; readers?: FamilyReader[] }, box: Box): Streams {
  const { x1, b1, y, h, named } = box;
  const all = family.readers ?? [];
  // A stopped group does not count while one still reads.
  const live = all.filter((r) => !r.stopped);
  const readers = live.length ? live : all;
  const total = Math.max(readers.length, family.groups - (all.length - readers.length));
  const lines = named ? 5 : 6;
  const shown = readers.slice(0, total > lines ? lines - 1 : lines);
  const others = total - shown.length;
  const rows = shown.length + (others ? 1 : 0);

  const centre = y + h / 2;
  const gap = Math.min(named ? 30 : 13, h / Math.max(1, rows));
  const end = named ? x1 - named : x1 - 8;
  const thickest = Math.min(h, named ? 26 : gap * 0.92);
  const entry = Math.max(family.rate ?? 0, ...all.map((r) => r.rate ?? 0));
  const widths = shown.map((r) => (r.stopped ? 0 : thickness(r.rate ?? 0, entry, thickest)));
  const together = widths.reduce((a, v) => a + v, 0);
  const squeeze = Math.min(1, (h * 0.8) / Math.max(1, together));
  const first = centre - ((rows - 1) * gap) / 2;
  const mid = (b1 + end) / 2;
  let from = centre - (together * squeeze) / 2;

  const strands = shown.map((reader, i): Strand => {
    const w = widths[i] * squeeze;
    const at = first + i * gap;
    const late = !!reader.stopped || (reader.age_s ?? 0) >= LATE_S;
    const source = from + w / 2;
    from += w;
    if (reader.stopped) return { reader, kind: 'stopped', late, d: curve(b1 + 2, centre, end - 6, at, mid), width: 1.4, y: at };
    if (reader.rate === undefined) return { reader, kind: 'unmeasured', late, d: curve(b1, centre, end - 5, at, mid), width: Math.min(7, gap * 0.8), y: at };
    if (!w) return { reader, kind: 'idle', late, d: curve(b1, centre, end - 5, at, mid), width: 1.2, y: at };
    return { reader, kind: 'read', late, d: curve(b1, source, end - 5, at, mid), width: w, y: at };
  });

  return {
    strands,
    mark: { x: end, size: Math.max(0, Math.min(10, gap - 1.5)) },
    rest: others ? { count: others, y: first + shown.length * gap } : null,
    none: total ? null : { x0: b1 + 2, x1: Math.min(end, b1 + 34), y: centre },
  };
}
