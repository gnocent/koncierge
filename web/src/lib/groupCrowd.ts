// What the drawings of a large consumer group share: who is named, and the lines of the partitions, topics or families.
// Pure: no Svelte, no DOM, no clock. No sentence is written here. A figure that is not known is null, never 0.
import type { LagGridAll, LagLine } from './api/groups.ts';
import type { GroupModel, Machine, Member, Row, Sums } from './groupModel.ts';

/** How many machines are drawn tall among many, and how many may all be at one height. */
const TALL = 3;
const EQUAL = 12;
/** Past this, topics lose their common beginning. */
const FEW = 8;

export interface CrowdStory {
  /** A single machine is kept: its members take the place of the machines. */
  alone: boolean;
  equal: boolean;
  tall: (Machine | Member)[];
  /** The others, the worst age of the period first, then the most read. */
  thin: (Machine | Member)[];
  /** null at a past date: the rows do not say which are late. */
  topicsLate: number | null;
}

const worst = (w: Machine | Member) => w.behindCells.reduce<number>((a, v) => Math.max(a, v ?? 0), 0);

export function crowdStory(model: GroupModel): CrowdStory {
  const alone = model.machines.length === 1;
  const who: (Machine | Member)[] = alone ? model.members : model.machines;
  const late = who.filter((w) => w.late).sort((a, b) => (b.lag ?? -1) - (a.lag ?? -1));
  const busy = who.filter((w) => w.partitions);
  const equal = who.length <= EQUAL && (alone || (!late.length && busy.length === who.length) || late.length === who.length);
  const tall = equal ? who : (late.length ? late : busy.length < who.length ? busy : []).slice(0, TALL);
  const thin = who.filter((w) => !tall.includes(w)).sort((a, b) => worst(b) - worst(a) || (b.read ?? -1) - (a.read ?? -1));
  return { alone, equal, tall, thin, topicsLate: model.past ? null : new Set(model.rows.filter((r) => r.late).map((r) => r.topic)).size };
}

export interface CrowdLine {
  key: string;
  /** The key without the common beginning. */
  name: string;
  /** A folded line runs from `key` to `last`. */
  last: string | undefined;
  count: number;
  topics: number;
  partitions: number;
  late: number;
  lag: number | null;
  produced: number | null;
  read: number | null;
  behind: number | null;
  open: boolean;
  /** Messages not read, column by column. */
  cells: (number | null)[];
  behindCells: (number | null)[];
  /** Its partitions; none for a folded line. */
  rows: Row[];
}

export interface CrowdLines {
  by: LagGridAll['lines']['by'];
  /** The beginning that all the names share, written once. */
  stem: string;
  rows: CrowdLine[];
}

/** The beginning that every name shares, up to its last separator; empty for a single name. */
export function common(names: string[]): string {
  let p = names[0] ?? '';
  for (const n of names) while (!n.startsWith(p)) p = p.slice(0, -1);
  return names.length > 1 ? p.slice(0, Math.max(p.lastIndexOf('.'), p.lastIndexOf('-'), p.lastIndexOf('_')) + 1) : '';
}

/** The last column known. */
function last(c: (number | null)[]): number | null {
  for (let i = c.length - 1; i >= 0; i--) if (c[i] !== null) return c[i];
  return null;
}

function sum(rows: Row[], of: (r: Row) => number | null, f = (a: number, b: number) => a + b): number | null {
  let out: number | null = null;
  for (const r of rows) {
    const v = of(r);
    if (v !== null) out = out === null ? v : f(out, v);
  }
  return out;
}

/** A part held by the grids has no reading of its own: the lines are the columns of its topics, or of its partitions for one topic. */
function ownLines(model: GroupModel): CrowdLines {
  const one = model.topics.length === 1;
  const names = model.topics.map((t) => t.name);
  const stem = one || names.length <= FEW ? '' : common(names);
  const line = (key: string, s: Sums, rows: Row[]): CrowdLine => ({
    key, name: key.slice(stem.length), last: undefined, count: 1, topics: 1, partitions: rows.length,
    late: s.late, lag: s.lag, produced: s.produced, read: s.read, behind: s.behind, open: s.open,
    cells: s.lagCells, behindCells: s.behindCells, rows,
  });
  const rows = one
    ? model.rows.map((r) => line(String(r.partition), { ...r, rows: [r], partitions: 1, late: r.late ? 1 : 0, undated: r.undated ? 1 : 0 }, [r]))
    : model.topics.map((t) => line(t.name, t, t.rows));
  rows.sort((a, b) => Number(!!b.late) - Number(!!a.late) || (a.late ? (b.lag ?? 0) - (a.lag ?? 0) : 0) || (b.produced ?? -1) - (a.produced ?? -1));
  return { by: one ? 'partition' : 'topic', stem, rows };
}

/** `served`: null for a part that the grids hold. */
export function crowdLines(model: GroupModel, served: LagGridAll | null): CrowdLines {
  if (!served) return ownLines(model);
  const { by, rows: lines } = served.lines;
  const families = new Map(model.topics.map((t) => [t.name, t.family]));
  const keyOf = (r: Row) => (by === 'partition' ? String(r.partition) : by === 'topic' ? r.topic : families.get(r.topic));
  const held = new Map<string, Row[]>();
  for (const r of model.rows) {
    const key = keyOf(r);
    if (!key) continue;
    const l = held.get(key);
    if (l) l.push(r);
    else held.set(key, [r]);
  }
  const stem = by === 'partition' || (by === 'topic' && served.topics <= FEW) ? '' : common(lines.flatMap((l) => (l.last === undefined ? [l.key] : [l.key, l.last])));
  const skip = served.hours - model.win.cols;

  const line = (l: LagLine): CrowdLine => {
    const rows = l.count ? [] : (held.get(l.key) ?? []);
    // Without all of its positions at hand, a sum of them would be partial: the server has counted them all. At a past date
    // they say neither their age nor their rates.
    const own = !model.past && rows.length >= l.partitions;
    return {
      key: l.key,
      name: l.key.slice(stem.length),
      last: l.last?.slice(stem.length),
      count: l.count ?? 1,
      topics: l.topics ?? 1,
      partitions: l.partitions,
      late: own ? rows.filter((r) => r.late).length : l.late,
      lag: own ? sum(rows, (r) => r.lag) : l.now,
      produced: own ? sum(rows, (r) => r.produced) : last(l.produced),
      read: own ? sum(rows, (r) => r.read) : last(l.read),
      behind: own ? sum(rows, (r) => r.behind, Math.max) : last(l.behind),
      open: own ? rows.some((r) => r.open) : !!l.open,
      cells: l.lag.slice(skip),
      behindCells: l.behind.slice(skip),
      rows,
    };
  };
  return { by, stem, rows: lines.map(line) };
}
