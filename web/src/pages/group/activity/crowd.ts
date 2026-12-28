// The two bands of Activity for a large consumer group: their heights, the place of each machine and line, and the object under a point.
// Pure: no Svelte, no DOM, no clock. Lengths in px.
import type { CrowdLine } from '../../../lib/groupCrowd.ts';
import { agePaint, strips } from '../../../lib/groupDraw.ts';

/** How many late lines are named, and how many lines at most for the others. */
const NAMED = 5;
const LINES = 40;
const HEAD = 18;
const GAP = 11;

export interface CrowdAsk {
  h: number;
  /** Machines (or members) drawn tall, and as lines. */
  tall: number;
  thin: number;
  equal: boolean;
  /** No member. */
  none: boolean;
  turns: boolean;
  /** One topic only: its strip stands above the members. */
  one: boolean;
  lines: CrowdLine[];
  late: boolean;
}

export interface CrowdBands {
  flux: number;
  machine: number;
  line: number;
  members: number;
  turns: number;
  named: number;
  row: number;
  thin: number;
  /** The band of the lines of topics, families or partitions. */
  topics: number;
}

const sum = (l: CrowdLine[], of: (r: CrowdLine) => number | null) => l.reduce<number | null>((a, r) => (of(r) === null ? a : (a ?? 0) + of(r)!), null);
const highest = (l: (number | null)[]) => l.reduce<number | null>((a, v) => (v === null ? a : Math.max(a ?? 0, v)), null);
const columns = (l: CrowdLine[], of: (r: CrowdLine) => (number | null)[], f: (c: (number | null)[]) => number | null) => of(l[0]).map((_, i) => f(l.map((r) => of(r)[i])));
const added = (c: (number | null)[]) => c.reduce<number | null>((a, v) => (v === null ? a : (a ?? 0) + v), null);

/** At most `n` lines for a list already in order: one line then stands for its neighbours, with their worst age. */
export function folded(rows: CrowdLine[], n = LINES): CrowdLine[] {
  if (rows.length <= n) return rows;
  const by = Math.ceil(rows.length / n);
  return Array.from({ length: Math.ceil(rows.length / by) }, (_, i) => {
    const l = rows.slice(i * by, (i + 1) * by);
    return {
      ...l[0],
      last: l.at(-1)!.last ?? l.at(-1)!.name,
      count: l.reduce((a, r) => a + r.count, 0),
      topics: l.reduce((a, r) => a + r.topics, 0),
      partitions: l.reduce((a, r) => a + r.partitions, 0),
      late: l.reduce((a, r) => a + r.late, 0),
      lag: sum(l, (r) => r.lag),
      produced: sum(l, (r) => r.produced),
      read: sum(l, (r) => r.read),
      behind: highest(l.map((r) => r.behind)),
      open: l.some((r) => r.open),
      cells: columns(l, (r) => r.cells, added),
      behindCells: columns(l, (r) => r.behindCells, highest),
      rows: l.flatMap((r) => r.rows),
    };
  });
}

/** The heights: the lines first, then the flow and the tank share what is left. */
export function crowdBands(a: CrowdAsk): CrowdBands {
  const scale = Math.max(0.85, Math.min(1.5, a.h / 579));
  const room = a.h - 60;
  const turns = a.turns ? 32 : 0;
  const left = room - 3 * GAP - (turns ? turns + GAP : 0) - (a.one ? 31 : 0);
  const late = a.late ? a.lines.filter((r) => r.late && r.count === 1).length : 0;
  // In a short box everything narrows before a line is taken out.
  for (const tight of [1, 0.85, 0.7, 0.55, 0.45]) {
    const s = scale * tight;
    const machine = Math.max(14, a.equal ? Math.max(15.5, Math.min(34, 132 / Math.max(1, a.tall))) * s : (a.tall > 1 ? 36 : 52) * s);
    const line = a.thin ? Math.max(tight < 0.7 ? 0.4 : 0.8, Math.min(5, 44 / a.thin) * s) : 0;
    const members = a.none ? 46 : HEAD + a.tall * (machine + (a.equal ? 1 : 5)) + (a.thin ? a.thin * line + 2 : 0);
    for (let named = Math.min(late, NAMED); named >= 0; named--) {
      const rest = folded(a.lines.slice(named)).length;
      const row = Math.max(17, 24 * s);
      const thin = rest ? Math.max(1.1 * Math.min(1, tight + 0.15), Math.min(3.4, 46 / rest) * s) : 0;
      const topics = a.late
        ? HEAD + named * row + (rest ? rest * thin + 5 : 0)
        : HEAD + Math.max(a.one ? 30 : 60 * tight, Math.min(left - members - HEAD - 118 * s - 84, Math.min(150, a.lines.length * 6) * s));
      const more = left - members - topics;
      const flux = Math.max(70, Math.min(170 * s, Math.max(Math.min(118, more - 72), more * 0.6)));
      const out = { flux, machine, line, members, turns, named, row, thin, topics };
      if (more - flux >= 72 || (tight === 0.45 && named === 0) || (more - flux >= 40 && named <= 2)) return out;
    }
  }
  throw new Error('unreachable');
}

/** The y of each machine drawn tall and of each line under them, from the top of the band. */
export function memberPlaces(b: { tall: number; thin: number; equal: boolean; machine: number; line: number }, y: number): { tall: number[]; thin: number[] } {
  const tall = Array.from({ length: b.tall }, (_, i) => y + HEAD + i * (b.machine + (b.equal ? 1 : 5)));
  const from = y + HEAD + b.tall * (b.machine + (b.equal ? 1 : 5));
  return { tall, thin: Array.from({ length: b.thin }, (_, i) => from + i * b.line) };
}

export interface Place { line: CrowdLine; y: number; h: number }

/** Late: the first ones named, the others a line each. Up to date: each as tall as what is produced for it, the big ones named. */
export function topicPlaces(lines: CrowdLine[], b: CrowdBands, y: number, late: boolean): { named: Place[]; rest: Place[] } {
  let at = y + HEAD;
  if (late) {
    const named = lines.slice(0, b.named).map((line) => ({ line, y: (at += b.row) - b.row, h: b.row }));
    if (named.length) at += 5;
    else at += 2;
    const rest = folded(lines.slice(b.named)).map((line) => ({ line, y: (at += b.thin) - b.thin, h: b.thin }));
    return { named, rest };
  }
  const all = folded(lines);
  const height = b.topics - HEAD;
  const load = all.reduce((a, r) => a + (r.produced ?? 0), 0) || 1;
  // A line is never under 1 px: what that adds is taken from all.
  const wanted = all.map((r) => Math.max(1, (height * (r.produced ?? 0)) / load));
  const k = Math.min(1, height / (wanted.reduce((a, h) => a + h, 0) || 1));
  return { named: [], rest: all.map((line, i) => ({ line, y: (at += wanted[i] * k) - wanted[i] * k, h: wanted[i] * k })) };
}

/** The zone that holds a height. */
export function hit<T extends { y0: number; y1: number }>(zones: T[], y: number): T | null {
  return zones.find((z) => y >= z.y0 && y < z.y1) ?? null;
}

/** The strips of many lines, one path per paint. A line without `cells` is pale all along: there is nothing to read there. */
export function heatPaths(list: { cells: (number | null)[] | null; y: number; h: number }[], x0: number, x1: number, columns: number): { paint: string; d: string }[] {
  const out = new Map<string, string>();
  const r = (n: number) => Math.round(n * 100) / 100;
  for (const { cells, y, h } of list) {
    const paints = cells ? cells.map((v) => agePaint(v)) : Array.from({ length: columns }, () => 'var(--border)');
    for (const p of strips(paints, x0, x1)) out.set(p.paint, `${out.get(p.paint) ?? ''}M${p.x} ${r(y)}h${r(p.w)}v${r(h)}h${r(-p.w)}Z`);
  }
  return [...out].map(([paint, d]) => ({ paint, d }));
}
