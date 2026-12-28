// The lines, arcs and folded machines of the Before and after screen, from the figures of `/diff`. Pure: no DOM, no clock, no words.
import type { DiffFigure, DiffHeld, DiffMove, DiffPartition, TopologyDiff } from '../../lib/api';

/** Above this many brokers a line is a machine. */
export const CROWD = 24;
/** Above this many unchanged machines in a rack, they make one line. */
const REST = 2;

export interface Line {
  /** `b<id>`, `m<host>`, or `r<rack>` for the unchanged machines of a rack. */
  key: string;
  rack: string;
  host: string;
  brokers: number[];
  /** Null: not there at that date; never 0. */
  was: DiffHeld | null;
  is: DiffHeld | null;
  gone: boolean;
  fresh: boolean;
  /** Some of its brokers are missing from one date: its two sums are not of the same brokers. */
  partial: boolean;
  /** Its values of the second date are old: its source does not answer. */
  mute: boolean;
  /** Something changed on it, or went through it. */
  touched: boolean;
  /** The machines folded into this line. */
  rest?: Line[];
}

export interface Arc {
  from: string;
  to: string;
  count: number;
}

export interface Model {
  crowd: boolean;
  brokers: number;
  racks: { rack: string; lines: Line[] }[];
  /** Replicas and leaders that went from a line to another. */
  moves: Arc[];
  leads: Arc[];
  /** Replicas that no arc shows: between two brokers of one line, added or removed without a counterpart. */
  inside?: number;
  added?: number;
  removed?: number;
}

/** A reading older than this many collections before its date is not the cluster of that date. */
const LATE = 3;

/** The date asked that was not read, and the reading before it; null when both dates were read. */
export function unread(d: Pick<TopologyDiff, 'from_at' | 'to_at' | 'every_ms'>, from: number, to: number): { asked: number; at: number } | null {
  if (!d.every_ms) return null;
  const late = LATE * d.every_ms;
  for (const [asked, at] of [[from, d.from_at], [to, d.to_at]] as const) if (at !== undefined && asked - at > late) return { asked, at };
  return null;
}

export type Measure = keyof DiffHeld;

/** What a measure did; null when the two dates cannot be compared. */
export function delta(line: Line, m: Measure): number | null {
  return line.was && line.is && !line.partial && !line.mute ? line.is[m] - line.was[m] : null;
}

const add = (a: DiffHeld | null, b?: DiffHeld): DiffHeld | null => (b ? { replicas: (a?.replicas ?? 0) + b.replicas, leaders: (a?.leaders ?? 0) + b.leaders } : a);

function lineOf(key: string, figures: DiffFigure[]): Line {
  const none = (side: 'was' | 'is') => figures.every((f) => !f[side]);
  const some = (side: 'was' | 'is') => figures.some((f) => !f[side]);
  return {
    key,
    rack: figures[0].rack,
    host: figures[0].host,
    brokers: figures.map((f) => f.id),
    was: figures.reduce<DiffHeld | null>((a, f) => add(a, f.was), null),
    is: figures.reduce<DiffHeld | null>((a, f) => add(a, f.is), null),
    gone: none('is'),
    fresh: none('was'),
    partial: (some('was') && !none('was')) || (some('is') && !none('is')),
    mute: figures.some((f) => f.stale_since !== undefined),
    touched: false,
  };
}

/** The brokers present at one of the two dates, with what they held then. */
export function sideOf(figures: DiffFigure[], side: 'was' | 'is'): { id: number; rack: string; host: string; replicas: number; leaders: number }[] {
  return figures.flatMap((f) => {
    const held = f[side];
    return held ? [{ id: f.id, rack: f.rack, host: f.host, replicas: held.replicas, leaders: held.leaders }] : [];
  });
}

/** What the lines hold together at both dates. Mute: a source does not answer, so the two sums give no difference. */
/** The replicas a broker received and gave up between the two dates, from the moves between brokers. */
export function exchanged(moves: DiffMove[] | undefined, id: number): { received: number; ceded: number } {
  const sum = (own: (m: DiffMove) => boolean) => (moves ?? []).filter(own).reduce((n, m) => n + m.count, 0);
  return { received: sum((m) => m.to === id), ceded: sum((m) => m.from === id) };
}

export function totals(lines: Line[], m: Measure): { was: number; is: number; mute: boolean } {
  const sum = (side: 'was' | 'is') => lines.reduce((n, l) => n + (l[side]?.[m] ?? 0), 0);
  return { was: sum('was'), is: sum('is'), mute: lines.some((l) => l.mute) };
}

export function model(diff: Pick<TopologyDiff, 'figures' | 'moves' | 'leads'>): Model {
  const crowd = diff.figures.length > CROWD;
  const keyOf = new Map(diff.figures.map((f) => [f.id, crowd ? `m${f.host}` : `b${f.id}`]));
  const grouped = new Map<string, DiffFigure[]>();
  for (const f of [...diff.figures].sort((a, b) => a.id - b.id)) {
    const key = keyOf.get(f.id)!;
    grouped.set(key, [...(grouped.get(key) ?? []), f]);
  }
  // A replica added or removed without a counterpart (-1) has no arc; neither has a move inside one machine.
  const arcs = (moves: DiffMove[] = []): Arc[] => {
    const sum = new Map<string, Arc>();
    for (const m of moves) {
      const from = keyOf.get(m.from);
      const to = keyOf.get(m.to);
      if (!from || !to || from === to) continue;
      const id = JSON.stringify([from, to]);
      sum.set(id, { from, to, count: (sum.get(id)?.count ?? 0) + m.count });
    }
    return [...sum.values()];
  };
  const moves = arcs(diff.moves);
  const leads = arcs(diff.leads);
  const reached = new Set([...(diff.moves ?? []), ...(diff.leads ?? [])].flatMap((a) => [keyOf.get(a.from), keyOf.get(a.to)]));
  const count = (of: (m: DiffMove) => boolean) => (diff.moves ?? []).filter(of).reduce((n, m) => n + m.count, 0);
  const lines = [...grouped].map(([key, figures]) => {
    const l = lineOf(key, figures);
    l.touched = reached.has(key) || l.gone || l.fresh || l.partial || figures.some((f) => f.was?.replicas !== f.is?.replicas || f.was?.leaders !== f.is?.leaders);
    return l;
  });
  const racks = [...new Set(lines.map((l) => l.rack))]
    .sort((a, b) => a.localeCompare(b))
    .map((rack) => {
      const all = lines.filter((l) => l.rack === rack).sort((a, b) => (crowd ? a.host.localeCompare(b.host, undefined, { numeric: true }) : a.brokers[0] - b.brokers[0]));
      const still = crowd ? all.filter((l) => !l.touched && !l.mute) : [];
      if (still.length <= REST) return { rack, lines: all };
      const rest: Line = { ...lineOf(`r${rack}`, diff.figures.filter((f) => still.some((l) => l.brokers.includes(f.id)))), host: '', rest: still };
      return { rack, lines: [...all.filter((l) => !still.includes(l)), rest] };
    });
  const inside = count((m) => m.from >= 0 && m.to >= 0 && keyOf.get(m.from) === keyOf.get(m.to));
  return { crowd, brokers: diff.figures.length, racks, moves, leads, inside, added: count((m) => m.from < 0), removed: count((m) => m.to < 0) };
}

/** How many changes the two dates hold: each partition, broker, topic and consumer group counted by the list that names it. */
export function changes(d: TopologyDiff): number {
  return [d.partitions, d.brokers_left, d.brokers_joined, d.topics_created, d.topics_deleted, d.topic_configs, d.topic_partitions, d.groups_created, d.groups_deleted, d.group_states].reduce((n, l) => n + l.total, 0);
}

export interface Emptied {
  id: number;
  rack: string;
  /** The replicas it held at the first date. */
  replicas: number;
  /** The one broker that took them all; null when they are spread, or some have no counterpart. */
  to: number | null;
}

/** The brokers there at both dates that held replicas and hold none. A mute broker is not judged. */
export function emptied(d: Pick<TopologyDiff, 'figures' | 'moves'>): Emptied[] {
  return d.figures.flatMap((f) => {
    if (!f.was?.replicas || !f.is || f.is.replicas || f.stale_since !== undefined) return [];
    const out = (d.moves ?? []).filter((m) => m.from === f.id);
    const to = out.length === 1 && out[0].to >= 0 && out[0].count === f.was.replicas ? out[0].to : null;
    return [{ id: f.id, rack: f.rack, replicas: f.was.replicas, to }];
  });
}

export type TableSort = 'leader' | 'partition';

/** The rows of the table. By leader, down, those whose leader changed come first; within a group, and by partition, the names decide. */
export function tableRows(items: DiffPartition[], sort: TableSort, down: boolean): DiffPartition[] {
  const byName = (a: DiffPartition, b: DiffPartition) => a.topic.localeCompare(b.topic) || a.partition - b.partition;
  const changed = (p: DiffPartition) => Number(p.leader_from !== p.leader_to);
  return [...items].sort((a, b) => (sort === 'partition' ? byName(a, b) * (down ? -1 : 1) : (changed(b) - changed(a)) * (down ? 1 : -1) || byName(a, b)));
}

/** What changed outside the brokers, counted: the right column of a crowd when nothing is chosen. */
export function outside(d: TopologyDiff): { id: 'created' | 'deleted' | 'settings' | 'bigger' | 'groups'; n: number }[] {
  const all = [
    { id: 'created', n: d.topics_created.total },
    { id: 'deleted', n: d.topics_deleted.total },
    { id: 'settings', n: d.topic_configs.total },
    { id: 'bigger', n: d.topic_partitions.total },
    { id: 'groups', n: d.groups_created.total + d.groups_deleted.total + d.group_states.total },
  ] as const;
  return all.filter((r) => r.id !== 'bigger' || r.n > 0);
}

/** The replicas the other machines of its rack hold on average at the second date; null when it has no neighbour that was read. */
export function neighbourMean(m: Model, host: string): number | null {
  const lines = m.racks.flatMap((r) => r.lines.flatMap((l) => l.rest ?? [l]));
  const rack = lines.find((l) => l.host === host)?.rack;
  const held = lines.filter((l) => l.rack === rack && l.host !== host && l.is && !l.mute).map((l) => l.is!.replicas);
  return held.length ? Math.round(held.reduce((a, b) => a + b, 0) / held.length) : null;
}
