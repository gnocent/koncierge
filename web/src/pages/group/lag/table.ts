// The lines of the table of the Lag tab: the partitions under the values of the axis and their sums, the columns the case needs, the sort.
// Pure: no Svelte, no DOM. A figure that is not measured stays null. Times are in seconds.
import type { Position, RetentionPartition } from '../../../lib/api/groups';
import type { Cells } from '../../../lib/fil';
import { partitionKey } from '../../../lib/groupChoice.ts';
import { paceOf } from '../../../lib/groupFacts.ts';
import { axisValue, type AxisCode, type AxisKey } from '../../../lib/groupLagChain.ts';
import type { GroupModel, Row } from '../../../lib/groupModel.ts';

export type Col = 'partition' | 'member' | 'machine' | 'broker' | 'commit' | 'start' | 'end' | 'lag' | 'readable' | 'erased' | 'time' | 'rate' | 'trend' | 'day' | 'margin' | 'loss' | 'last';
/** Why there is no time left before a loss. */
export type NoMargin = 'live' | 'past' | 'erased' | 'ageUnknown' | 'none';

/** What the retention does to a partition at its present pace: it has deleted unread messages (lost), will at a date (at, seconds), or will not (none). */
export type Loss = { kind: 'lost' } | { kind: 'none' } | { kind: 'at'; at: number };

/** The loss of a partition, from the corridor of the server; null when nothing is projected (a compacted topic, a short history): not measured, never « none ». */
export function lossOf(p: Omit<RetentionPartition, 'start' | 'end' | 'commit'>): Loss | null {
  if (p.zone === 'overrun') return { kind: 'lost' };
  const date = p.eta || p.eta_late;
  if (date) return { kind: 'at', at: date / 1000 };
  return p.no_overrun ? { kind: 'none' } : null;
}
/** Nearest first: lost, then the date, then none; not measured last (compare). */
const lossValue = (l: Loss | null): number | null => (l === null ? null : l.kind === 'lost' ? -1 : l.kind === 'at' ? l.at : Number.MAX_SAFE_INTEGER);
const nearest = (list: (Loss | null)[]): Loss | null => list.reduce<Loss | null>((a, l) => (lossValue(l) === null ? a : a === null || lossValue(l)! < lossValue(a)! ? l : a), null);

export interface PartLine {
  kind: 'part';
  key: string;
  row: Row;
  /** The start of the log, known when messages were deleted unread. */
  start: number | null;
  margin: number | null;
  open: boolean;
  bytes: boolean;
  why: NoMargin | null;
  /** At the present pace; null: not measured or not asked. */
  loss: Loss | null;
}
export interface HeadLine {
  kind: 'head';
  key: string;
  value: AxisKey;
  rows: Row[];
  late: number;
  past: number;
  /** Partitions with unread messages of an age not known. */
  undated: number;
  members: number;
  racks: string[];
  lag: number | null;
  lost: number | null;
  read: number | null;
  produced: number | null;
  behind: number | null;
  open: boolean;
  margin: number | null;
  /** The least time left is itself a most. */
  marginOpen: boolean;
  /** The nearest loss of its partitions. */
  loss: Loss | null;
  /** The worst age of its partitions, column by column. */
  cells: Cells;
}
/** In a large group, what an opened value does not write. */
export interface MoreLine {
  kind: 'more';
  key: string;
  count: number;
}
export type Line = HeadLine | PartLine | MoreLine;

export interface LagTable {
  lines: Line[];
  columns: Col[];
  /** The top of the one scale of the small bars. */
  most: number;
  /** The greatest rate produced, so that the rates are written alike. */
  rates: number;
}

export interface Options {
  positions: Position[];
  /** The corridor of retention of the group, by partition key (`topic|partition`, as partitionKey): read while the column « loss at this pace » is shown, which is offered live. */
  losses?: ReadonlyMap<string, Loss | null>;
  /** false at a past date: nothing is said of a loss to come. */
  live: boolean;
  sort: Col;
  down: boolean;
  /** Not a large group: the heads closed on their partitions. */
  closed?: ReadonlySet<string>;
  /** A large group: one line a value, one of them opened on its first partitions. */
  crowd?: {
    /** The key of the head opened; undefined: the first; null: none. */
    open?: string | null;
    /** The key of the head whose partitions are all written. */
    all?: string | null;
    /** The columns of a value, which its partitions do not have. */
    cells: Map<AxisKey, Cells>;
  };
}

/** How many partitions an opened value of a large group writes. */
const OPENED = 20;

/** Under this many unread messages a bar does not fill up. */
const FLOOR = 1000;

type Value = number | string | null;
const byName = (a: string, b: string) => a.localeCompare(b, undefined, { numeric: true });
const known = (l: (number | null)[], f: (a: number, b: number) => number) => l.reduce<number | null>((a, v) => (v === null ? a : a === null ? v : f(a, v)), null);
const add = (a: number, b: number) => a + b;
/** What is at fault first: past the end, then late. */
const rank = (r: Row) => (r.past > 0 ? 0 : r.late ? 1 : 2);
/** A position past the end of the log is above every lag: nothing is read there. */
const unread = (past: number, lag: number | null) => (past > 0 ? Number.MAX_SAFE_INTEGER : lag);
const minus = (lag: number | null, lost: number | null) => (lag === null ? null : lag - (lost ?? 0));

const PART: Record<Col, (l: PartLine) => Value> = {
  partition: (l) => `${l.row.topic} ${String(l.row.partition).padStart(7, '0')}`,
  member: (l) => l.row.client,
  machine: (l) => l.row.host,
  broker: (l) => l.row.leader,
  commit: (l) => l.row.commit,
  start: (l) => l.start,
  end: (l) => l.row.end,
  lag: (l) => unread(l.row.past, l.row.lag),
  readable: (l) => minus(l.row.lag, l.row.lost),
  erased: (l) => l.row.lost,
  time: (l) => unread(l.row.past, l.row.behind),
  rate: (l) => l.row.read,
  trend: (l) => net(l.row),
  day: () => null,
  margin: (l) => l.margin,
  loss: (l) => lossValue(l.loss),
  last: (l) => l.row.lastAdvance,
};
const HEAD: Record<Col, (h: HeadLine) => Value> = {
  partition: (h) => String(h.value ?? ''),
  member: (h) => String(h.value ?? ''),
  machine: (h) => String(h.value ?? ''),
  broker: (h) => (typeof h.value === 'number' ? h.value : String(h.value ?? '')),
  commit: () => null,
  start: () => null,
  end: () => null,
  lag: (h) => unread(h.past, h.lag),
  readable: (h) => minus(h.lag, h.lost),
  erased: (h) => h.lost,
  time: (h) => unread(h.past, h.behind),
  rate: (h) => h.read,
  trend: (h) => net(h),
  day: () => null,
  margin: (h) => h.margin,
  loss: (h) => lossValue(h.loss),
  last: (h) => known(h.rows.map((r) => r.lastAdvance), Math.max),
};

/** Read and produced of a value stand side by side: of the same partitions, when both are measured somewhere. */
function rates(rows: Row[]): { read: number | null; produced: number | null } {
  const read = known(rows.map((r) => r.read), add);
  const produced = known(rows.map((r) => r.produced), add);
  return read === null || produced === null ? { read, produced } : (paceOf(rows) ?? { read: null, produced: null });
}

/** A lag that moves by less than 1 % of what is produced is stable. */
export const steady = (net: number, produced: number | null): boolean => Math.abs(net) < Math.max(0.05, (produced ?? 0) / 100);

/** Messages a second the lag gains: produced less read; unknown when a speed is, or past the end where nothing is read. */
export const net = (x: { read: number | null; produced: number | null; past: number }): number | null => (x.past > 0 || x.read === null || x.produced === null ? null : x.produced - x.read);

/** The unknown last, whatever the direction. */
function compare(a: Value, b: Value, down: boolean): number {
  if (a === null || b === null) return a === b ? 0 : a === null ? 1 : -1;
  const c = typeof a === 'string' ? byName(a, String(b)) : a - (b as number);
  return down ? -c : c;
}

export function table(model: GroupModel, axis: AxisCode, { positions, live, sort, down, crowd, closed, losses }: Options): LagTable {
  const at = new Map(positions.map((p) => [partitionKey(p.topic, p.partition), p]));
  const part = (row: Row): PartLine => {
    const key = partitionKey(row.topic, row.partition);
    const p = at.get(key);
    // Where messages are already deleted, 0 is not a time left: the column of the deleted ones says what happened.
    const gone = !!row.lost && p?.retention_left_ms === 0;
    const left = live && !row.past && !gone && p?.retention_left_ms !== undefined && p.retention_left_ms !== null ? p.retention_left_ms / 1000 : null;
    return {
      kind: 'part',
      key,
      row,
      start: row.lost && row.commit !== null ? row.commit + row.lost : null,
      margin: left,
      open: left !== null && !!p?.retention_left_open,
      bytes: left !== null && !!p?.retention_bytes_too,
      loss: losses?.get(key) ?? null,
      why: left !== null ? null : !live ? 'live' : row.past ? 'past' : gone ? 'erased' : row.behind === null ? 'ageUnknown' : 'none',
    };
  };
  const parts = model.rows.map(part);
  const by = new Map<AxisKey, PartLine[]>();
  for (const l of parts) {
    const k = axisValue(axis, l.row);
    by.set(k, [...(by.get(k) ?? []), l]);
  }
  const order = (a: PartLine, b: PartLine) => compare(PART[sort](a), PART[sort](b), down) || rank(a.row) - rank(b.row) || compare(PART.partition(a), PART.partition(b), false);
  // By topic the head says the state of each topic in words: it stays for one partition too.
  const headed = !!crowd || axis === 'topic' || [...by.values()].some((l) => l.length > 1);

  const heads = [...by].map(([value, list]) => {
    const rows = list.map((l) => l.row);
    const width = Math.max(0, ...rows.map((r) => r.behindCells.length));
    const undated = rows.filter((r) => r.undated).length;
    const late = rows.filter((r) => r.late).length;
    const head: HeadLine = {
      kind: 'head',
      key: `head:${value ?? ''}`,
      value,
      rows,
      late,
      undated,
      past: rows.filter((r) => r.past > 0).length,
      members: new Set(rows.map((r) => r.member).filter((m) => m !== null)).size,
      racks: [...new Set(rows.map((r) => (axis === 'broker' || axis === 'broker_rack' ? r.rack : r.hostRack)).filter((v): v is string => v !== null))].sort(byName),
      lag: known(rows.map((r) => r.lag), add),
      lost: known(rows.map((r) => r.lost), add),
      ...rates(rows),
      // With an age not known, what is known is a least, and nothing says the whole is up to date.
      behind: undated && !late ? null : known(rows.map((r) => r.behind), Math.max),
      open: rows.some((r) => r.open) || (undated > 0 && late > 0),
      margin: known(list.map((l) => l.margin), Math.min),
      loss: nearest(list.map((l) => l.loss)),
      marginOpen: list.some((l) => l.open && l.margin === known(list.map((x) => x.margin), Math.min)),
      cells: crowd?.cells.get(value) ?? Array.from({ length: width }, (_, i) => known(rows.map((r) => r.behindCells[i] ?? null), Math.max)),
    };
    return { head, list: list.sort(order) };
  });
  heads.sort((a, b) => compare(HEAD[sort](a.head), HEAD[sort](b.head), down) || (b.head.produced ?? 0) - (a.head.produced ?? 0) || byName(String(a.head.value), String(b.head.value)));
  const open = crowd?.open === undefined ? heads[0]?.head.key : crowd.open;
  const opened = (h: (typeof heads)[number]): Line[] => {
    if (!crowd) return closed?.has(h.head.key) ? [h.head] : [h.head, ...h.list];
    if (h.head.key !== open) return [h.head];
    const shown = crowd.all === h.head.key ? h.list.length : OPENED;
    const more = h.list.length - shown;
    return [h.head, ...h.list.slice(0, shown), ...(more > 0 ? [{ kind: 'more' as const, key: `more:${h.head.key}`, count: more }] : [])];
  };
  const lines: Line[] = headed ? heads.flatMap(opened) : parts.sort(order);

  const lost = model.rows.some((r) => !!r.lost);
  const margin = parts.some((l) => l.margin !== null);
  const need: Partial<Record<Col, boolean>> = {
    member: model.rows.some((r) => r.member !== null),
    // Under the machines, their name is in the head.
    machine: model.rows.some((r) => r.host !== null) && !(headed && axis === 'host'),
    start: lost,
    readable: lost,
    erased: lost,
    // Where messages are already deleted and nothing has a time left, the column would only be dashes.
    margin: margin || !lost,
    last: model.rows.some((r) => r.lastAdvance !== null),
    // Asked for by whoever wants it; it is read only then.
    loss: live,
  };
  const all: Col[] = ['partition', 'member', 'machine', 'broker', 'commit', 'start', 'end', 'lag', 'readable', 'erased', 'time', 'rate', 'trend', 'day', 'margin', 'loss', 'last'];

  return {
    lines,
    columns: all.filter((c) => need[c] ?? true),
    most: Math.max(FLOOR, ...(headed ? heads.map((h) => h.head.lag ?? 0) : parts.map((l) => l.row.lag ?? 0))),
    rates: Math.max(0, ...heads.map((h) => h.head.produced ?? 0)),
  };
}
