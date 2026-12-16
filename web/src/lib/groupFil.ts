// The model of the first view of a consumer group (the thread): from the flow of the group and its detail to the series drawn. Pure:
// types only from the api, no rune, no call.
import type { Flow, FlowCurve } from './api/flow';
import type { GroupDetail, GroupMember, LagGrid } from './api/groups';
import { resample, type Cells, type Win } from './fil.ts';
import { lagSeconds } from './lagtime.ts';

/** One layer of the produced stack: a topic (`id` = its name) or `'__rest'` (the others, label left empty for the caller to translate). */
export interface GroupFilLayer { id: string; label: string; values: Cells }

export interface GroupFil {
  from: number;
  step: number;
  cols: number;
  /** What the topics read produce: the total of the group, or the series of the selected topic. */
  produced: Cells;
  /** From the bottom to the top: the largest topics read, then the others; empty with one topic read or a topic selected. */
  layers: GroupFilLayer[];
  read: Cells;
  lag: Cells;
  /** The lines shown (`max` at most, the furthest behind first) and the topics folded. */
  topics: string[];
  folded: string[];
  selected: string | null;
  seriesUnavailable: boolean;
}

export const REST = '__rest';
const cellsOf = (c: FlowCurve | undefined): Cells => c?.cells ?? [];
const byName = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0);
const sum = (cells: Cells) => cells.reduce<number>((s, v) => s + (v ?? 0), 0);

export function groupFil(flow: Flow, group: GroupDetail, name: string, opts: { selected?: string | null; max?: number } = {}): GroupFil {
  const max = opts.max ?? 6;
  const unavailable = flow.series_unavailable === true || flow.series_from === undefined || flow.series_step === undefined;
  // The topics read, with the lag and the read rate of the moment of their pair.
  const info = new Map<string, { lag: number; rate: number }>();
  for (const r of group.readings ?? []) info.set(r.topic, { lag: r.lag ?? 0, rate: r.rate ?? 0 });
  for (const t of group.topics ?? []) if (!info.has(t.topic)) info.set(t.topic, { lag: t.lag ?? 0, rate: t.rate ?? 0 });
  const names = [...info.keys()];
  const shown = names
    .sort((a, b) => info.get(b)!.lag - info.get(a)!.lag || info.get(b)!.rate - info.get(a)!.rate || byName(a, b))
    .slice(0, max);
  const folded = names.filter((n) => !shown.includes(n));
  const selected = opts.selected && info.has(opts.selected) ? opts.selected : null;
  const base = { topics: shown, folded, selected, seriesUnavailable: unavailable };
  if (unavailable) return { from: flow.series_from ?? 0, step: flow.series_step ?? 0, cols: 0, produced: [], layers: [], read: [], lag: [], ...base };

  const id = `g:${name}`;
  const read = cellsOf(flow.read_series?.[id]);
  const lag = cellsOf(flow.lag_series?.[id]);
  const total = cellsOf(flow.intake_series?.[id]);
  const per = new Map(names.map((n) => [n, cellsOf(flow.produced_series?.[`t:${n}`])]));
  let produced = total;
  let layers: GroupFilLayer[] = [];
  if (selected) produced = per.get(selected) ?? [];
  else if (names.length > 1) {
    const top = [...names].sort((a, b) => sum(per.get(b)!) - sum(per.get(a)!) || byName(a, b)).slice(0, max);
    // A topic whose series came back capped has no cells: it is no layer, what it produces goes to the rest, so the stack still adds up to the total.
    const drawn = top.filter((n) => per.get(n)!.length);
    layers = drawn.map((n) => ({ id: n, label: n, values: per.get(n)! }));
    if (names.length > max || drawn.length < top.length) {
      const rest = total.map((t, c) => (t === null || t === undefined ? null : Math.max(0, t - drawn.reduce((s, n) => s + (per.get(n)![c] ?? 0), 0))));
      layers.push({ id: REST, label: '', values: rest });
    }
  }
  const cols = Math.max(produced.length, read.length, lag.length, ...layers.map((l) => l.values.length));
  return { from: flow.series_from as number, step: flow.series_step as number, cols, produced, layers, read, lag, ...base };
}

/** The lag of a pair in seconds, column by column: the lag over the rate it is read at (null where either is missing or the rate is not above 0). */
export function lagDurations(lag: Cells, commit: Cells): Cells {
  return lag.map((l, i) => {
    const r = commit[i];
    return l === null || l === undefined || r === null || r === undefined ? null : lagSeconds(l, r);
  });
}

/** The topic of the lanes below the thread: the one selected, else the furthest behind, null without a topic. */
export function laneTopic(gf: GroupFil): string | null {
  return gf.selected ?? gf.topics[0] ?? null;
}

/** A line of a lane: the shape `LaneTapis` draws (`cls` and `sep` are added there by line). */
export interface LaneRow { id: string; label: string; cells: Cells; now: number | null; sep?: boolean }
export interface MemberRow extends LaneRow { host: string; count?: number }

const lastOf = (cells: Cells): number | null => {
  for (let i = cells.length - 1; i >= 0; i--) { const v = cells[i]; if (v !== null && v !== undefined) return v; }
  return null;
};
/** Column by column; a column is null when no series has a value in it. */
const addCells = (series: Cells[], cols: number): Cells =>
  Array.from({ length: cols }, (_, c) => {
    let s = 0, n = 0;
    for (const cells of series) { const v = cells[c]; if (v !== null && v !== undefined) { s += v; n++; } }
    return n ? s : null;
  });

/** The lag per partition on the columns of `win`; `refRate` (msg/s per partition) is the one rate to tint every line with, `rest` is the folded line (times `restCount`). */
export function partitionRows(grid: LagGrid, win: Win): { rows: LaneRow[]; refRate: number | null; restCount: number } {
  const cut = (cells: Cells) => resample(cells, grid.from, grid.step, win);
  const rows: LaneRow[] = (grid.rows ?? []).map((r) => {
    const cells = cut(r.cells);
    return { id: `p${r.partition}`, label: `p${r.partition}`, cells, now: lastOf(cells) };
  });
  if (grid.rest) {
    const cells = cut(grid.rest.cells);
    rows.push({ id: 'rest', label: '', cells, now: lastOf(cells) });
  }
  const refRate = (grid.read_rate ?? 0) > 0 && grid.measured > 0 ? (grid.read_rate as number) / grid.measured : null;
  return { rows, refRate, restCount: grid.rest?.count ?? 0 };
}

export type MemberKind = 'members' | 'machines' | 'one' | 'none' | 'manual';

/** What each member of the group reads of `topic`, per machine; `unassigned` counts the partitions no member holds (those folded in `rest` included). */
export function memberRows(grid: LagGrid, members: GroupMember[] | null, topic: string, win: Win, opts: { manual?: boolean; max?: number } = {}): { rows: MemberRow[]; kind: MemberKind; unassigned: number; foldedMachines: number } {
  const max = opts.max ?? 12;
  const served = grid.rows ?? [];
  const held = new Set<number>();
  for (const m of members ?? []) for (const p of m.assigned?.[topic] ?? []) held.add(p);
  // The rest holds partitions the members mostly hold: count what the topic has, less what the members hold.
  const unassigned = Math.max(0, served.length + (grid.rest?.count ?? 0) - held.size);
  if (opts.manual) return { rows: [], kind: 'manual', unassigned, foldedMachines: 0 };
  if (!members || !members.length) return { rows: [], kind: 'none', unassigned, foldedMachines: 0 };

  const read = new Map(served.map((r) => [r.partition, resample(r.read ?? [], grid.from, grid.step, win)]));
  const list = members.map((m) => {
    const cells = addCells((m.assigned?.[topic] ?? []).map((p) => read.get(p)).filter((c): c is Cells => !!c), win.cols);
    const host = (m.client_host ?? '').replace(/^\//, '');
    return { id: m.id, label: m.client_id || m.id, host, cells, now: lastOf(cells) };
  }).sort((a, b) => byName(a.host, b.host) || byName(a.label, b.label) || byName(a.id, b.id));
  if (list.length === 1) return { rows: list, kind: 'one', unassigned, foldedMachines: 0 };

  if (list.length > max) {
    const byHost = new Map<string, typeof list>();
    for (const r of list) byHost.set(r.host, [...(byHost.get(r.host) ?? []), r]);
    const all: MemberRow[] = [...byHost.entries()].map(([host, rs]) => {
      const cells = addCells(rs.map((r) => r.cells), win.cols);
      return { id: host, label: host, host, cells, now: lastOf(cells), count: rs.length };
    });
    if (all.length <= max) return { rows: all, kind: 'machines', unassigned, foldedMachines: 0 };
    // Beyond `max` machines: the `max - 1` that read the most (unknown last, then by name), the others in one line.
    const ranked = [...all].sort((a, b) => (a.now === null ? 1 : 0) - (b.now === null ? 1 : 0) || (b.now ?? 0) - (a.now ?? 0) || byName(a.host, b.host));
    const kept = ranked.slice(0, max - 1);
    const folded = ranked.slice(max - 1);
    const cells = addCells(folded.map((r) => r.cells), win.cols);
    const nows = folded.map((r) => r.now).filter((v): v is number => v !== null);
    const others: MemberRow = { id: '__others', label: '', host: '', cells, now: nows.length ? nows.reduce((a, b) => a + b, 0) : null, count: folded.reduce((s, r) => s + (r.count ?? 0), 0) };
    return { rows: [...kept, others], kind: 'machines', unassigned, foldedMachines: folded.length };
  }
  const rows: MemberRow[] = list.map((r, i) => ({ ...r, sep: i > 0 && r.host !== list[i - 1].host }));
  return { rows, kind: 'members', unassigned, foldedMachines: 0 };
}

/** The names of the members, cut to what tells them apart: the part they all share goes (« …consumer-1 »), a name several members
 *  bear takes the end of the member's identifier. Names short or already distinct at their start are left as they are. */
export function memberLabels(rows: { id: string; label: string }[]): string[] {
  const labels = rows.map((r) => r.label);
  if (labels.length < 2) return labels;
  if (new Set(labels).size < labels.length) return rows.map((r) => `${r.label} · ${r.id.slice(-4)}`);
  let p = 0;
  while (p < labels[0].length && labels.every((l) => l[p] === labels[0][p])) p++;
  // To the start of the word they part in (« -1 » and « -12 » part in their number).
  while (p > 0 && !'-._'.includes(labels[0][p - 1])) p--;
  // Back to the start of the word the names part in: « enricher-consumer-1 » and « -12 » keep « consumer-… ».
  const cut = Math.max(labels[0].lastIndexOf('-', p - 2), labels[0].lastIndexOf('.', p - 2), labels[0].lastIndexOf('_', p - 2)) + 1;
  return cut >= 8 ? labels.map((l) => `…${l.slice(cut)}`) : labels;
}

/** The gap of the moment between members: the lowest and the highest rate, and their ratio (null when the lowest is 0); null under two known values. */
export function memberSpread(nows: (number | null)[]): { min: number; max: number; ratio: number | null } | null {
  const v = nows.filter((x): x is number => x !== null && x !== undefined && Number.isFinite(x));
  if (v.length < 2) return null;
  const min = Math.min(...v), max = Math.max(...v);
  return { min, max, ratio: min > 0 ? max / min : null };
}

/** What the right column of the partitions says: the line the furthest behind now, and the strongest cell of the window (both above 0, else null). */
export function partitionSide(rows: LaneRow[]): { worst: { label: string; now: number } | null; peak: { label: string; value: number; col: number } | null } {
  let worst: { label: string; now: number } | null = null;
  let peak: { label: string; value: number; col: number } | null = null;
  for (const r of rows) {
    if (r.now !== null && r.now > 0 && (worst === null || r.now > worst.now)) worst = { label: r.label, now: r.now };
    r.cells.forEach((v, col) => {
      if (v !== null && v !== undefined && v > 0 && (peak === null || v > peak.value)) peak = { label: r.label, value: v, col };
    });
  }
  return { worst, peak };
}
