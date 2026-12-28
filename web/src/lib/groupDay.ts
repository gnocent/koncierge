// The day of a consumer group, for its tab Activity: what happened (the last lag, the rebalances, who is not read) and the height of each
// band of the drawing. Pure: no Svelte, no DOM, no clock. No sentence is written here. Times are in seconds, heights in px.
import type { Cells } from './fil.ts';
import { countedTurns } from './countedTurns.ts';
import { stoppedTime } from './groupStops.ts';
import type { RebalanceEvent } from './groupFacts.ts';
import type { GroupModel, Row } from './groupModel.ts';

export interface Turn {
  at: number;
  durationMs: number | null;
  /** The duration is a lower bound: the server saw the rebalance end only after the end of what it read. */
  bound: boolean;
  joined: string[];
  left: string[];
}

/** One line for the late partitions of a member or of a machine; `none`: of those no member reads. */
export interface Owner {
  kind: 'member' | 'host' | 'none';
  key: string;
  label: string;
  rows: Row[];
  lag: number | null;
  /** Produced less read, msg/s: positive when the lag rises. */
  pace: number | null;
  lagCells: Cells;
}

export interface DayStory {
  /** The last lag: `peak` its worst age, `most` its greatest number of messages. */
  spell: { since?: number; until?: number; open: boolean; peak: number | null; most: number | null } | null;
  /** The late partitions, the most left to read first. */
  late: Row[];
  calm: Row[];
  owners: Owner[];
  /** `owners` when nearly all the partitions are late, and as much: one line each says it. */
  fold: Owner[] | null;
  turns: Turn[];
  /** The share of the window the rebalances took, 0 to 1. */
  busy: number;
  /** `busy` is a floor: a duration is a lower bound or missing. */
  busyAtLeast: boolean;
  /** How many of the rebalances count (the server's rule): all of them are drawn. */
  counted: number;
  restless: boolean;
  /** No member reads them (in a group that has members). */
  alone: Row[];
  /** Committed past the end of the log. */
  past: Row[];
  /** Where the mark of the beginning stands; null when the beginning is not known. */
  mark: number | null;
}

/** The age under which a column of the worst age is up to date, s. */
const ON_TIME = 60;

const known = (l: (number | null)[]) => l.filter((v): v is number => v !== null);
const total = (l: (number | null)[]) => (known(l).length ? known(l).reduce((a, v) => a + v, 0) : null);
const highest = (l: (number | null)[]) => (known(l).length ? Math.max(...known(l)) : null);
const ids = (v: unknown): string[] => (Array.isArray(v) ? (v as string[]) : []);

function spellOf({ spell, total: all }: GroupModel): DayStory['spell'] {
  if (!spell) return null;
  const behind = all.behindCells;
  let last = behind.length - 1;
  while (last >= 0 && (behind[last] ?? 0) < ON_TIME) last--;
  let first = last;
  while (first > 0 && !(behind[first - 1] !== null && behind[first - 1]! < ON_TIME)) first--;
  const of = (cells: Cells) => (last < 0 ? null : highest(cells.slice(first, last + 1)));
  return { ...spell, peak: of(behind), most: of(all.lagCells) };
}

function owner(kind: Owner['kind'], key: string, label: string, rows: Row[], cols: number): Owner {
  const read = total(rows.map((r) => r.read));
  const produced = total(rows.map((r) => r.produced));
  return {
    kind, key, label, rows,
    lag: total(rows.map((r) => r.lag)),
    pace: read === null || produced === null ? null : produced - read,
    lagCells: Array.from({ length: cols }, (_, i) => total(rows.map((r) => r.lagCells[i] ?? null))),
  };
}

export function story(model: GroupModel, events: RebalanceEvent[]): DayStory {
  const { rows, members, machines, win, now } = model;
  const late = rows.filter((r) => r.late).sort((a, b) => (b.lag ?? 0) - (b.lost ?? 0) - ((a.lag ?? 0) - (a.lost ?? 0)));
  const peak = (r: Row) => highest(r.lagCells) ?? r.lag ?? 0;
  const calm = rows.filter((r) => !r.late).sort((a, b) => Number(b.past > 0) - Number(a.past > 0) || peak(b) - peak(a) || a.partition - b.partition);
  const alone = members.length ? rows.filter((r) => !r.member) : [];

  const cols = win.cols;
  // The one reader of a manual group has no name: no line by reader, the lines that do not fit are left out.
  const owners = model.manual
    ? []
    : members.length > 6
      ? machines.map((m) => owner('host', m.host, m.host, m.rows.filter((r) => r.late), cols))
      : members.map((m) => owner('member', m.id, m.label, m.rows.filter((r) => r.late), cols));
  const unread = alone.filter((r) => r.late);
  if (unread.length && !model.manual) owners.push(owner('none', '', '', unread, cols));
  const held = owners.filter((o) => o.rows.length);
  const ages = late.map((r) => r.behind ?? 0);
  const alike = !model.crowd && held.length > 0 && late.length > 6 && late.length >= 0.8 * rows.length && Math.max(...ages) < 1.5 * Math.min(...ages);

  const turns = events
    .filter((e) => e.type === 'group_rebalanced' && !e.details.baseline && e.ts_hi / 1000 >= win.from)
    .sort((a, b) => a.ts_hi - b.ts_hi)
    .map((e) => ({ at: e.ts_hi / 1000, durationMs: typeof e.details.duration_ms === 'number' ? e.details.duration_ms : null, bound: e.details.duration_bound !== false, joined: ids(e.details.joined), left: ids(e.details.left) }));

  const stopped = stoppedTime(turns.map((e) => ({ durationMs: e.durationMs, durationBound: e.bound })));
  const counted = countedTurns(events.filter((e) => e.ts_hi / 1000 >= win.from)).length;

  return {
    spell: spellOf(model),
    late,
    calm,
    owners: held,
    fold: alike ? held : null,
    turns,
    busy: stopped.ms / 1000 / (now - win.from),
    busyAtLeast: stopped.atLeast,
    counted,
    restless: model.restless && counted > 0,
    alone,
    past: rows.filter((r) => r.past > 0),
    mark: model.spell?.since ?? null,
  };
}

export interface DayLayout {
  /** Height of the flow: produced above, read below. */
  flux: number;
  /** A topic line, and how many. */
  topic: number;
  topics: number;
  /** A machine line, and how many. */
  machine: number;
  machines: number;
  /** A late line, and how many: partitions, or `owners` when `folded`. */
  late: number;
  nLate: number;
  folded: boolean;
  /** A line up to date, and how many. */
  calm: number;
  nCalm: number;
  /** The band of the rebalances; 0 without one. */
  turns: number;
  /** The band of what is not read. */
  tank: number;
  /** The bands and the gaps between them, from `TOP`. */
  height: number;
  /** False: lines are left out for want of room (the counts above are those that hold). */
  fits: boolean;
}

/** Where the first band starts, and what stays under the last one. */
export const TOP = 32;
const FOOT = 28;
/** The drawing of reference (900 px of screen, the legend is under it): the bands grow up to what it holds, the lines grow with a taller one. */
export const REFERENCE = 579;
const HELD = REFERENCE - FOOT - TOP;
/** How far each band gives way before anything is folded or left out; a machine line already is at what its members ask. */
const LEAST = { tank: 56, calm: 2.3, turns: 22, flux: 84 };

/** The height of each band in a drawing of `h` px: each has what it needs, then what is left goes to those that gain from it. */
export function layout(model: GroupModel, s: DayStory, h: number): DayLayout {
  const room = h - FOOT - TOP;
  const lag = model.total.late > 0 || !!s.spell;
  const most = Math.max(1, ...model.machines.map((m) => m.members.length));
  const folded = s.fold !== null;
  const L: DayLayout = {
    flux: 114,
    topic: 20,
    topics: model.topics.length,
    machine: Math.max(35, most * 17 + 1),
    machines: model.machines.length,
    late: folded ? 31 : s.late.length ? 23 : 0,
    nLate: folded ? s.owners.length : s.late.length,
    folded,
    calm: s.calm.length ? (s.calm.length > 24 ? 2.3 : 4) : 0,
    nCalm: s.calm.length,
    turns: s.turns.length ? 32 : 0,
    tank: 74,
    height: 0,
    fits: true,
  };
  const used = () =>
    L.flux + L.topics * (L.topic + 4) - 4 + (L.machines ? 18 + L.machines * (L.machine + 5) - 5 + (s.alone.length ? 17 : 0) : 46) + (L.folded ? 18 : 0) + (L.turns ? L.turns + 11 : 0) +
    L.nLate * L.late + (L.nLate && L.nCalm ? 5 : 0) + L.nCalm * L.calm + L.tank + 4 * 11;

  // Too much for the height: the bands give way first, then the late lines are folded, then lines are left out.
  for (const key of ['tank', 'calm', 'turns', 'flux'] as const) {
    const excess = used() - room;
    if (excess > 0 && L[key] > LEAST[key]) L[key] = Math.max(LEAST[key], L[key] - excess / (key === 'calm' ? L.nCalm : 1));
  }
  while (used() > room) {
    if (!L.folded && s.owners.length && s.owners.length < L.nLate) Object.assign(L, { folded: true, late: 31, nLate: s.owners.length });
    else {
      if (L.nLate > 1) L.nLate--;
      else if (L.machine > 35) L.machine--;
      else if (L.machines > 1) L.machines--;
      else if (L.nCalm > 0) L.nCalm--;
      else if (L.topics > 1) L.topics--;
      else break;
      L.fits = false;
    }
  }

  const bound = Math.min(room, HELD);
  const caps: ['calm' | 'late' | 'flux' | 'machine' | 'tank', number, number][] = [
    ['calm', L.nCalm > 24 ? 2.4 : 19, 0.5],
    ['late', 44, 0.5],
    ['flux', lag ? 160 : 190, 1],
    ['machine', most * 24 + (lag ? 16 : 40), 0.6],
    ['tank', lag ? 130 : 80, 0.6],
  ];
  for (let go = true; go; ) {
    go = false;
    for (const [key, cap, by] of caps) {
      const was = L[key];
      if (!was || was + by > cap) continue;
      L[key] = was + by;
      if (used() > bound) L[key] = was;
      else go = true;
    }
  }

  // On a taller screen: the lines first, then what is left to the flow, half of it when the tank has something to show.
  const tall = Math.min(1.5, h / REFERENCE);
  if (tall > 1) {
    const lines = L.machines * L.machine + L.nLate * L.late + L.nCalm * L.calm + L.turns;
    const by = Math.max(1, Math.min(tall, 1 + (room - used()) / lines));
    for (const key of ['machine', 'late', 'calm', 'turns'] as const) L[key] *= by;
    L.flux += Math.max(0, room - used()) / (lag ? 2 : 1);
  }
  L.height = used();
  return L;
}
