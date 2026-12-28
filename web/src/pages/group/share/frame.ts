// The geometry of the drawing of a share group, in px: the day above (produced, acknowledged, what waits), and « now » below, a reservoir a
// partition and under them the members who may read it. Pure: no Svelte, no DOM, no clock. No sentence and no colour: states and raw values.
// Times are in seconds, and a figure that is not measured is null. Who may read what comes from the assignment of the members alone.
import type { GroupDetail, GroupMember } from '../../../lib/api/groups';
import { partitionKey, type Chosen } from '../../../lib/groupChoice.ts';
import { timeAxis, type TimeAxis } from '../../../lib/groupDraw.ts';
import { BAD_MS, LATE_MS } from '../../../lib/groupFacts.ts';
import type { GroupModel } from '../../../lib/groupModel.ts';

export type AgeState = 'bad' | 'warn' | 'ok' | 'unknown';
export const ageState = (age: number | null): AgeState => (age === null ? 'unknown' : age >= BAD_MS / 1000 ? 'bad' : age >= LATE_MS / 1000 ? 'warn' : 'ok');

/** Under these, the reservoirs do not fit and the partitions are drawn as a crowd. A column holds its reservoir and, beside it, what waits
 * and since when; both are narrower on a narrow drawing. */
const COLUMN_MIN = { narrow: 92, wide: 116 };
const LINE_MIN = 22;

export interface Day {
  x0: number;
  x1: number;
  time: TimeAxis;
  /** The y of the top, of the axis between produced and acknowledged, and of the foot of what waits. */
  top: number;
  mid: number;
  wait: number;
  produced: (number | null)[];
  acked: (number | null)[];
  lag: (number | null)[];
  /** The age of the oldest message of each column, s. */
  ages: (number | null)[];
  /** px a unit: a message a second, a message that waits. */
  rateK: number;
  lagK: number;
  /** When the lag that lasts began; null without one or when it began before the period. */
  mark: { t: number; x: number } | null;
}

export interface Tank {
  /** `<topic>/<partition>`, or the topic alone at a date long past. */
  key: string;
  topic: string;
  partition: number | null;
  /** The left of its column, and of the reservoir in it. */
  col: number;
  x: number;
  /** px filled, 0 when nothing waits or nothing is known. */
  level: number;
  lag: number | null;
  age: number | null;
  state: AgeState;
  start: number | null;
  end: number | null;
  leader: number | null;
  rack: string | null;
  produced: number | null;
  /** The members that may read it, by their place in `members`. */
  readers: number[];
  /** The y its line goes down to, at its last reader; null when nobody may read it. */
  drop: number | null;
  chosen: boolean;
}

export interface MemberLine {
  id: string;
  client: string;
  host: string;
  rack: string | null;
  /** The middle of its line. */
  y: number;
  /** How many partitions it may read, of the whole group. */
  reads: number;
}

export interface Now {
  top: number;
  /** The foot of the reservoirs, their height and width, and the width of a column. */
  base: number;
  th: number;
  tw: number;
  cw: number;
  line: number;
  /** The top of the lines of the members. */
  rows: number;
  tanks: Tank[];
  members: MemberLine[];
  /** The box that says there is no member. */
  empty: { x0: number; x1: number; y0: number; y1: number } | null;
}

export interface ShareFrame {
  h: number;
  /** The partitions of the group, whatever is shown. */
  partitions: number;
  day: Day;
  /** Null when the reservoirs do not fit: the crowd is drawn in their place. */
  now: Now | null;
  /** True at a date long past: a reservoir a topic, the lag by partition is not kept. */
  byTopic: boolean;
}

const names = new Intl.Collator(undefined, { numeric: true }).compare;
const most = (l: (number | null)[]) => Math.max(0, ...l.map((v) => v ?? 0));
const assigned = (m: GroupMember) => Object.values(m.assigned ?? {}).reduce((a, l) => a + l.length, 0);

/** The partition to choose when the address chooses none: the oldest, then the most loaded. */
export function oldest(model: GroupModel): Chosen | null {
  const [r] = [...model.rows].sort((a, b) => (b.behind ?? -1) - (a.behind ?? -1) || (b.lag ?? -1) - (a.lag ?? -1));
  return r ? { kind: 'partition', key: partitionKey(r.topic, r.partition) } : null;
}

export function shareFrame({ model, group, w, h, chosen, past, offsetMin }: {
  model: GroupModel;
  group: GroupDetail;
  w: number;
  h: number;
  chosen: Chosen | null;
  /** A past date: the hour of the view ends the axis. */
  past: false | number;
  offsetMin: number | ((t: number) => number);
}): ShareFrame {
  const narrow = w < 1100;
  const tall = Math.min(1.4, Math.max(1, (h / 568) ** 1.25));
  const x0 = narrow ? 176 : 204, x1 = w - (narrow ? 158 : 168);
  const { win, now: at, total } = model;

  // ── the day
  const top = 16, mid = top + 42 * tall, wait = mid + 118 * tall;
  const produced = total.producedCells, acked = total.readCells, lag = total.lagCells;
  const rate = Math.max(most(produced), most(acked)) * 1.06, waiting = most(lag) * 1.08;
  const time = timeAxis({ from: win.from, now: at, short: model.cut || at - win.from < 20 * 3600, past, x0, x1, offsetMin });
  const since = model.spell && model.spell.until === undefined ? model.spell.since : undefined;
  const day: Day = {
    x0, x1, time, top, mid, wait, produced, acked, lag, ages: total.behindCells,
    rateK: rate ? (38 * tall) / rate : 0,
    lagK: waiting ? (62 * tall) / waiting : 0,
    mark: since !== undefined && since >= win.from && since <= at ? { t: since, x: time.x(since) } : null,
  };

  // ── now
  const byTopic = !model.rows.length;
  const items: Omit<Tank, 'col' | 'x' | 'level' | 'state' | 'readers' | 'drop' | 'chosen'>[] = byTopic
    ? [...(group.topics ?? [])].sort((a, b) => names(a.topic, b.topic)).map((t) => ({
      key: t.topic, topic: t.topic, partition: null, lag: t.lag_unreadable ? null : t.lag, age: t.behind === undefined ? null : t.behind / 1000,
      start: null, end: null, leader: null, rack: null, produced: null,
    }))
    : [...model.rows].sort((a, b) => names(a.topic, b.topic) || a.partition - b.partition).map((r) => ({
      key: partitionKey(r.topic, r.partition), topic: r.topic, partition: r.partition, lag: r.lag, age: r.behind, start: null, end: r.end, leader: r.leader, rack: r.rack, produced: r.produced,
    }));
  const starts = new Map((group.positions ?? []).map((p) => [partitionKey(p.topic, p.partition), p.start_offset ?? null]));

  const reading = (m: GroupMember, t: (typeof items)[number]) => (t.partition === null ? !!m.assigned?.[t.topic]?.length : !!m.assigned?.[t.topic]?.includes(t.partition));
  let list = [...(group.group.members ?? [])].sort((a, b) => names(a.client_id, b.client_id) || names(a.id, b.id));
  // Of a filtered part, only the members that read one of the partitions shown.
  if (items.length < group.positions_total) list = list.filter((m) => items.some((t) => reading(m, t)));

  const y0 = wait + 36, foot = h - 42, th = 74 * tall, base = y0 + 28 + th, rows = base + 18;
  const cw = items.length ? (x1 - x0) / items.length : x1 - x0;
  const line = Math.min(42 * tall, (foot - base - 20) / Math.max(1, list.length));
  if (items.length && (cw < COLUMN_MIN[narrow ? 'narrow' : 'wide'] || (list.length > 0 && line < LINE_MIN))) return { h, partitions: total.partitions, day, now: null, byTopic };

  const tw = narrow ? 30 : 44;
  const full = Math.max(1, most(items.map((t) => t.lag)));
  const picked = (t: (typeof items)[number]) =>
    chosen?.kind === 'partition' ? chosen.key === t.key : chosen?.kind === 'topic' ? chosen.key === t.topic : false;
  const tanks: Tank[] = items.map((t, i) => {
    const readers = list.flatMap((m, j) => (reading(m, t) ? [j] : []));
    const col = x0 + cw * i;
    return {
      ...t,
      start: t.partition === null ? null : (starts.get(partitionKey(t.topic, t.partition)) ?? null),
      col,
      x: col + (narrow ? 6 : 10),
      level: t.lag && t.lag > 0 ? Math.max(5, (t.lag / full) * (th - 10)) : 0,
      state: t.lag === 0 ? 'ok' : ageState(t.age),
      readers,
      drop: readers.length ? rows + (Math.max(...readers) + 0.5) * line : null,
      chosen: picked(t),
    };
  });
  const members: MemberLine[] = list.map((m, j) => ({ id: m.id, client: m.client_id, host: m.client_host, rack: m.rack ?? null, y: rows + (j + 0.5) * line, reads: assigned(m) }));

  return {
    h,
    partitions: total.partitions,
    day,
    byTopic,
    now: {
      top: y0, base, th, tw, cw, line, rows, tanks, members,
      empty: group.group.members?.length || group.coord_lost ? null : { x0, x1, y0: rows + 14, y1: foot - 12 },
    },
  };
}
