// The chain of the lag of a consumer group, for its tab Lag: one line a partition, tall when late, gathered by the values of an axis, so
// that the late lines meet on what they share. Pure: no Svelte, no DOM. Names are codes: the words come from the catalogue. Heights in px.
import { subnetOf } from './groupAxes.ts';
import type { GroupModel, Row } from './groupModel.ts';

export type AxisCode = 'host' | 'member' | 'client_rack' | 'broker' | 'broker_rack' | 'subnet' | 'topic';
/** What the value of an axis is of: the readers, or the brokers that serve. */
export type Side = 'client' | 'broker';
export type AxisKey = string | number | null;

const AXES: { code: AxisCode; side: Side; of: (r: Row) => AxisKey }[] = [
  { code: 'host', side: 'client', of: (r) => r.host },
  { code: 'member', side: 'client', of: (r) => r.member },
  { code: 'client_rack', side: 'client', of: (r) => r.hostRack },
  { code: 'broker', side: 'broker', of: (r) => r.leader },
  { code: 'broker_rack', side: 'broker', of: (r) => r.rack },
  { code: 'subnet', side: 'client', of: (r) => subnetOf(r.host ?? undefined) || null },
  { code: 'topic', side: 'client', of: (r) => r.topic },
];
const axisOf = (code: AxisCode) => AXES.find((a) => a.code === code)!;
/** What a row is under an axis; null: it has no value on it. */
export const axisValue = (code: AxisCode, r: Row): AxisKey => axisOf(code).of(r);
const count = (rows: Row[], of: (r: Row) => AxisKey) => new Set(rows.map(of).filter((v) => v !== null)).size;

export interface LagAxis {
  code: AxisCode;
  values: number;
  /** The values that hold a late partition. */
  late: number;
  unusable: boolean;
  /** An axis of the readers of a manual group: Kafka does not know who reads. */
  unknown?: boolean;
}

/** Every axis with what it already answers; by topic only up to 4 of them. */
export function axes(model: GroupModel): LagAxis[] {
  const late = model.rows.filter((r) => r.late);
  return AXES.filter((a) => a.code !== 'topic' || model.topics.length <= 4).map((a) => {
    if (model.manual && a.side === 'client' && a.code !== 'topic') return { code: a.code, values: 0, late: 0, unusable: true, unknown: true };
    const values = count(model.rows, a.of);
    return { code: a.code, values, late: count(late, a.of), unusable: values < 2 };
  });
}

/** The late partitions meet on fewer values than there are, and than there are late partitions: only then is a value at fault. */
export function explains(model: GroupModel, axis: AxisCode): boolean {
  const { of } = axisOf(axis);
  const lines = model.rows.filter((r) => r.late);
  const late = count(lines, of);
  return late > 0 && late < count(model.rows, of) && late < lines.length;
}

export interface ChainLine {
  row: Row;
  y: number;
  h: number;
  /** The thickness of its ribbon: what is produced into the partition. */
  w: number;
}

export interface ChainValue {
  /** null: the partitions that have no value on the axis (no reader, no rack, no leader). */
  key: AxisKey;
  y0: number;
  y1: number;
  lines: ChainLine[];
  late: number;
  lag: number | null;
  read: number | null;
  produced: number | null;
}

export interface LagChain {
  axis: AxisCode;
  side: Side;
  /** A value of the axis, a member, is at fault. */
  guilty: boolean;
  guiltyMember: boolean;
  values: ChainValue[];
  /** The height of a late line, of another; `named`: the latter is tall enough to be written on. */
  lateH: number;
  calmH: number;
  named: boolean;
  /** The foot of the last line. */
  bottom: number;
}

/** What stays under the lines: the hours; the legend is in the card. */
const FOOT = 28;
const LATE_MIN = 23;
const RIBBON_MIN = 1.2;

const byName = (a: string, b: string) => a.localeCompare(b, undefined, { numeric: true });
const total = (rows: Row[], of: (r: Row) => number | null): number | null => {
  const l = rows.map(of).filter((v): v is number => v !== null);
  return l.length ? l.reduce((a, v) => a + v, 0) : null;
};
const rank = (r: Row) => (r.late ? 0 : r.past > 0 ? 1 : 2);
const lineOrder = (a: Row, b: Row) => rank(a) - rank(b) || byName(a.client ?? '', b.client ?? '') || byName(a.member ?? '', b.member ?? '') || byName(a.topic, b.topic) || a.partition - b.partition;

/** The lines of an axis in a drawing of `h` px whose first line starts at `top`. */
export function chain(model: GroupModel, axis: AxisCode, h: number, top: number): LagChain {
  const { of, side } = axisOf(axis);
  const by = new Map<AxisKey, Row[]>();
  for (const r of model.rows) {
    const k = of(r);
    by.set(k, [...(by.get(k) ?? []), r]);
  }
  // The values that carry the lag first, then the largest.
  const groups = [...by.entries()]
    .map(([key, rows]) => ({ key, rows: rows.sort(lineOrder), lag: total(rows, (r) => r.lag), read: total(rows, (r) => r.read), produced: total(rows, (r) => r.produced) }))
    .sort((a, b) => (b.lag ?? -1) - (a.lag ?? -1) || b.rows.length - a.rows.length || (b.produced ?? 0) - (a.produced ?? 0) || Number(a.key === null) - Number(b.key === null) || byName(String(a.key), String(b.key)));

  const nLate = model.rows.filter((r) => r.late).length;
  const nCalm = model.rows.length - nLate;
  const many = groups.length > 6;
  const tall = Math.min(1.5, h / 535);
  const span = Math.max(0, h - FOOT - top);
  // Many values: the gaps never take more than a quarter of the height.
  const gap = groups.length > 1 ? Math.min(!nCalm ? 4 : many ? 5 : 10, span / (4 * (groups.length - 1))) : 0;
  const room = Math.max(0, span - gap * Math.max(0, groups.length - 1) - (nCalm ? 14 : 0));
  let calmH = nCalm ? Math.min(23 * tall, Math.max(7, (room - nLate * (many ? 78 : 84) * tall) / nCalm)) : 0;
  if (nCalm && nLate && room - nCalm * calmH < LATE_MIN * nLate) calmH = Math.max(Math.min(2, calmH), (room - LATE_MIN * nLate) / nCalm);
  let lateH = nLate ? Math.max(0, Math.min(86 * tall, (room - nCalm * calmH) / nLate)) : 0;
  if (!nLate && nCalm) calmH = Math.min(23 * tall, room / nCalm);
  const over = nLate * lateH + nCalm * calmH;
  if (over > room) [lateH, calmH] = [(lateH * room) / over, (calmH * room) / over];

  const most = (rows: Row[]) => Math.max(0, ...rows.map((r) => r.produced ?? 0));
  const all = total(model.rows, (r) => r.produced) ?? 0;
  const fit = Math.min((190 * tall) / all, nLate ? (lateH * 0.42) / most(model.rows.filter((r) => r.late)) : (calmH * 0.86) / most(model.rows));
  const k = Number.isFinite(fit) ? fit : 0;

  let y = top;
  const values: ChainValue[] = groups.map((g, i) => {
    if (i) y += gap;
    const y0 = y;
    const lines = g.rows.map((row) => {
      const line = { row, y, h: row.late ? lateH : calmH, w: Math.max(RIBBON_MIN, (row.produced ?? 0) * k) };
      y += line.h;
      return line;
    });
    return { key: g.key, y0, y1: y, lines, late: g.rows.filter((r) => r.late).length, lag: g.lag, read: g.read, produced: g.produced };
  });

  return { axis, side, guilty: explains(model, axis), guiltyMember: explains(model, 'member'), values, lateH, calmH, named: calmH >= 16, bottom: y };
}
