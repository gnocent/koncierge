// The drawing of a broker that holds a crowd of topics: a row per family, a square per replica. Pure: no DOM.
import type { ReplicaRow, ReplicaTopic } from '../../../lib/api/home';
import type { Axis } from './address';
import { valueOf } from './frame.ts';

export interface Family {
  name: string;
  topics: number;
  /** A topic whose min.insync.replicas is not read: nothing says it stays writable. */
  unread: boolean;
  leads: ReplicaRow[];
  copies: ReplicaRow[];
  late: number;
  /** The sums that miss a replica not measured. */
  partial: Partial<Record<Axis, true>>;
  size?: number;
  growth?: number;
  produced?: number;
}

/** The sum of the known values, absent when none is. */
const add = (a: number | undefined, b: number | undefined) => (b === undefined ? a : (a ?? 0) + b);

function gather(into: Family, more: Family): Family {
  into.topics += more.topics;
  into.unread ||= more.unread;
  into.leads.push(...more.leads);
  into.copies.push(...more.copies);
  into.late += more.late;
  Object.assign(into.partial, more.partial);
  into.size = add(into.size, more.size);
  into.growth = add(into.growth, more.growth);
  into.produced = add(into.produced, more.produced);
  return into;
}

const none = (name: string): Family => ({ name, topics: 0, unread: false, leads: [], copies: [], late: 0, partial: {} });

/** The families with copies out of the ISR first, then by the measure of the axis (a fall counts as much as a rise), then by their replicas. */
export function familiesOf(topics: ReplicaTopic[], axis: Axis): Family[] {
  const out = new Map<string, Family>();
  for (const t of topics) {
    const f = out.get(t.family) ?? none(t.family);
    out.set(t.family, f);
    f.topics++;
    f.unread ||= t.min_isr === undefined;
    for (const r of t.replicas) {
      (r.role === 'leader' ? f.leads : f.copies).push(r);
      if (r.role === 'out_of_isr') f.late++;
      for (const a of ['size', 'growth', 'produced'] as const) if (valueOf(r, a) === undefined && (a !== 'produced' || r.role === 'leader')) f.partial[a] = true;
      f.size = add(f.size, r.size);
      f.growth = add(f.growth, r.growth);
      if (r.role === 'leader') f.produced = add(f.produced, r.rate);
    }
  }
  const held = (f: Family) => f.leads.length + f.copies.length;
  return [...out.values()].sort((a, b) => b.late - a.late || Math.abs(b[axis] ?? 0) - Math.abs(a[axis] ?? 0) || held(b) - held(a) || a.name.localeCompare(b.name));
}

const ROWS_TOP = 70;
const LEAST = 39;
const REST_LEAST = 50;
const NAMED = 10;
const FEWEST = 6;

export interface CrowdRow {
  family: Family;
  /** The number of families gathered in this row, the last one; absent on a family. */
  rest?: number;
  y: number;
  h: number;
}

/** As many families by name as the height `room` holds, with the largest squares that do; the others in one row. Under squares of 4 px,
 *  one square stands for `per` replicas. `cw` and `lw`: the widths of the copies and of the leaders. */
export function layCrowd(families: Family[], cw: number, lw: number, room: number): { rows: CrowdRow[]; q: number; per: number; bottom: number } {
  const rest = (m: number) => families.slice(m).reduce(gather, none(''));
  const heights = (m: number, q: number, per: number) => {
    const lines = (f: Family) => Math.max(Math.ceil(Math.ceil(f.copies.length / per) / Math.max(1, Math.floor(cw / q))), Math.ceil(Math.ceil(f.leads.length / per) / Math.max(1, Math.floor(lw / q))));
    const hs = families.slice(0, m).map((f) => Math.max(LEAST, lines(f) * q + 9));
    if (families.length > m) hs.push(Math.max(REST_LEAST, lines(rest(m)) * q + 9));
    return hs;
  };
  const sum = (hs: number[]) => hs.reduce((a, h) => a + h, 0);
  const most = Math.min(families.length, NAMED), least = Math.min(families.length, FEWEST);
  let q = 4, m = least, per = 1, found = false;
  for (let size = 10; size >= 4 && !found; size -= 0.25)
    for (let n = most; n >= least && !found; n--) if (sum(heights(n, size, 1)) <= room) [q, m, found] = [size, n, true];
  if (!found) while (per < 1000 && sum(heights(m, q, per)) > room) per++;
  const hs = heights(m, q, per);
  const grow = hs.length ? Math.max(0, room - sum(hs)) / hs.length : 0;
  let y = ROWS_TOP;
  const rows = hs.map((h, i): CrowdRow => {
    const row = i < m ? { family: families[i], y, h: h + grow } : { family: rest(m), rest: families.length - m, y, h: h + grow };
    y += row.h;
    return row;
  });
  return { rows, q, per, bottom: y };
}

export interface Square { r: ReplicaRow; late: boolean; unknown?: true }

/** The squares of one side of a row: the late first, then the heaviest; one for `per` replicas. */
export function squaresOf(list: ReplicaRow[], axis: Axis, per: number): Square[] {
  const late = (r: ReplicaRow) => r.role === 'out_of_isr';
  const sorted = [...list].sort((a, b) => Number(late(b)) - Number(late(a)) || Math.abs(valueOf(b, axis) ?? 0) - Math.abs(valueOf(a, axis) ?? 0));
  const out: Square[] = [];
  for (let i = 0; i < sorted.length; i += per) {
    const unknown = sorted.slice(i, i + per).some((r) => valueOf(r, axis) === undefined);
    out.push({ r: sorted[i], late: late(sorted[i]), ...(unknown ? { unknown } : {}) });
  }
  return out;
}

/** How dark a replica is, from 0.16 to 1: against the 97th of a hundred, so that one giant does not pale all the others. */
export function depthOf(all: ReplicaRow[], axis: Axis): (r: ReplicaRow) => number {
  const values = all.map((r) => Math.abs(valueOf(r, axis) ?? 0)).sort((a, b) => a - b);
  const high = values[Math.floor(values.length * 0.97)] || 1;
  return (r) => 0.16 + 0.84 * Math.sqrt(Math.min(1, Math.abs(valueOf(r, axis) ?? 0) / high));
}

/** The partitions that stopping the broker takes offline or closes to writes, and the fewest copies left to one of them. */
export function outcomeOf(rows: ReplicaRow[]): { offline: number; closed: number; left: number } {
  return rows.reduce((o, r) => ({ offline: o.offline + (r.after === 'offline' ? 1 : 0), closed: o.closed + (r.after === 'closed' ? 1 : 0), left: Math.min(o.left, r.left) }), { offline: 0, closed: 0, left: Infinity });
}
