// The model of the first view of a broker (the thread), first half: what it writes and reads, the mean of the brokers, its rack.
// Pure: types only from the api, no rune, no call.
import type { Grid } from './api/flow';
import type { Cells } from './fil.ts';
import type { SaturationItem } from './api/home';

export interface BrokerRef { id: number; rack?: string | null }

/** One line of the rack lane: `cells` in bytes per second, `now` its last value that is not null. */
export interface RackRow { id: number; cells: Cells; now: number | null; own: boolean }

export interface BrokerFil {
  from: number;
  step: number;
  cols: number;
  /** Agent (measured) or estimate: the legend says which. */
  measured: boolean;
  written: Cells;
  read: Cells;
  writtenNow: number | null;
  readNow: number | null;
  /** 'unmeasured' when the read is absent for the whole window (a real 0 stays 'ok'). */
  readState: 'ok' | 'unmeasured';
  /** Per column, the mean over the brokers that have a value there; `n` = brokers of the cluster, `valued` = those that have a value in the window. */
  mean: { written: Cells; read: Cells; n: number; valued: number };
  rack: {
    /** 'rack' = the brokers of its rack, 'cluster' = no rack declared, those of the cluster. */
    scope: 'rack' | 'cluster';
    name: string | null;
    alone: boolean;
    /** The broker first, then the busiest of the moment; at most `max` lines, `rest` more are folded. */
    rows: RackRow[];
    rest: number;
    /** The common scale of the lane: the highest cell of the whole rack (folded lines included). */
    max: number;
  };
}

export const lastOf = (cells: Cells): number | null => {
  for (let i = cells.length - 1; i >= 0; i--) { const v = cells[i]; if (v !== null && v !== undefined) return v; }
  return null;
};
const rowOf = (g: Grid | null | undefined, id: number, suffix: string, cols: number): Cells => {
  const cells = g?.rows?.find((r) => r.key === `${id}|${suffix}`)?.cells ?? [];
  return Array.from({ length: cols }, (_, c) => cells[c] ?? null);
};
const meanCells = (cellsOf: Cells[], cols: number): Cells =>
  Array.from({ length: cols }, (_, c) => {
    let s = 0, n = 0;
    for (const cells of cellsOf) { const v = cells[c]; if (v !== null && v !== undefined) { s += v; n++; } }
    return n ? s / n : null;
  });

/**
 * In a cluster with agents, broker by broker: the line measured, else (absent, or null everywhere) the line estimated of the same key.
 * `estimated` lists the brokers whose line was taken from the estimate. Rows other than `<id>|<suffix>` are left as they are.
 */
export function fallbackToEstimate(measured: Grid | null, est: Grid | null, suffix: string): { grid: Grid | null; estimated: number[] } {
  if (!est) return { grid: measured, estimated: [] };
  const base = measured ?? { ...est, rows: [] };
  const rows = [...(base.rows ?? [])];
  const estimated: number[] = [];
  for (const e of est.rows ?? []) {
    if (!e.key.endsWith(`|${suffix}`) || !e.cells.some((v) => v !== null && v !== undefined)) continue;
    const at = rows.findIndex((r) => r.key === e.key);
    if (at >= 0 && rows[at].cells.some((v) => v !== null && v !== undefined)) continue;
    if (at >= 0) rows[at] = e; else rows.push(e);
    estimated.push(Number(e.key.slice(0, e.key.indexOf('|'))));
  }
  return { grid: { ...base, rows }, estimated };
}

/** `written` and `read` are the grids of all the brokers of the cluster (keys `<id>|bytes_in` and `<id>|bytes_out`). */
export function brokerFil(written: Grid | null, read: Grid | null, id: number, brokers: BrokerRef[], measured: boolean, opts: { max?: number } = {}): BrokerFil {
  const max = opts.max ?? 8;
  const g = written ?? read;
  const cols = Math.max(written?.cols ?? 0, read?.cols ?? 0);
  const ids = brokers.map((b) => b.id);
  const w = rowOf(written, id, 'bytes_in', cols);
  const r = rowOf(read, id, 'bytes_out', cols);
  const own = brokers.find((b) => b.id === id);
  const rackName = own?.rack || null;
  const members = rackName ? brokers.filter((b) => b.rack === rackName) : brokers;
  const rows: RackRow[] = members.map((b) => {
    const cells = b.id === id ? w : rowOf(written, b.id, 'bytes_in', cols);
    return { id: b.id, cells, now: lastOf(cells), own: b.id === id };
  });
  if (!own) rows.push({ id, cells: w, now: lastOf(w), own: true });
  const top = Math.max(0, ...rows.flatMap((x) => x.cells.map((v) => v ?? 0)));
  const sorted = [...rows].sort((a, b) => Number(b.own) - Number(a.own) || (a.now === null ? 1 : 0) - (b.now === null ? 1 : 0) || (b.now ?? 0) - (a.now ?? 0) || a.id - b.id);
  return {
    from: g?.from ?? 0, step: g?.step ?? 0, cols, measured,
    written: w, read: r, writtenNow: lastOf(w), readNow: lastOf(r),
    readState: r.some((v) => v !== null) ? 'ok' : 'unmeasured',
    mean: {
      written: meanCells(ids.map((i) => rowOf(written, i, 'bytes_in', cols)), cols), read: meanCells(ids.map((i) => rowOf(read, i, 'bytes_out', cols)), cols), n: brokers.length,
      valued: ids.filter((i) => rowOf(written, i, 'bytes_in', cols).some((v) => v !== null) || rowOf(read, i, 'bytes_out', cols).some((v) => v !== null)).length,
    },
    rack: { scope: rackName ? 'rack' : 'cluster', name: rackName, alone: !!rackName && rows.length === 1, rows: sorted.slice(0, max), rest: Math.max(0, sorted.length - max), max: top },
  };
}

// Second half: the Resources lane and the Reservoir.
const gridRow = (g: Grid | null | undefined, key: string, cols: number): Cells | null => {
  const cells = g?.rows?.find((r) => r.key === key)?.cells;
  return cells ? Array.from({ length: cols }, (_, c) => cells[c] ?? null) : null;
};
/** Column by column sum of the lines; a column where every line is null stays null. */
const sumCells = (lines: Cells[], cols: number): Cells =>
  Array.from({ length: cols }, (_, c) => {
    let s = 0, any = false;
    for (const l of lines) { const v = l[c]; if (v !== null && v !== undefined) { s += v; any = true; } }
    return any ? s : null;
  });
const rowsEnding = (g: Grid | null | undefined, prefix: string, cols: number): Cells[] =>
  (g?.rows ?? []).filter((r) => r.key.startsWith(prefix)).map((r) => gridRow(g, r.key, cols) as Cells);
const median = (cells: Cells): number | null => {
  const v = cells.filter((x): x is number => x !== null && x !== undefined).sort((a, b) => a - b);
  if (!v.length) return null;
  const m = v.length >> 1;
  return v.length % 2 ? v[m] : (v[m - 1] + v[m]) / 2;
};

export interface ResourceRow {
  id: 'cpu' | 'ram' | 'net_in' | 'net_out' | 'requests' | 'queue';
  unit: 'ratio' | 'bytes_per_s' | 'per_s' | 'count';
  cells: Cells;
  now: number | null;
  /** Per column, to tint: value / bad threshold (basis 'threshold') or value / median of the line (basis 'usual'); null when unknown. */
  tone: (number | null)[];
  basis: 'threshold' | 'usual';
  /** Basis 'threshold': the alert level of `tone` (warn threshold / bad threshold; `tone` at 1 is bad); null for the lines judged by their usual. */
  warnLevel: number | null;
}
export interface BrokerResources { state: 'ok' | 'no_agent' | 'empty'; rows: ResourceRow[] }
export interface BrokerResourcesInput {
  host: Grid | null;
  broker: Grid | null;
  machine: string;
  id: number;
  agent: boolean;
  limits: { warn: number; bad: number };
}

export function brokerResources(input: BrokerResourcesInput): BrokerResources {
  if (!input.agent) return { state: 'no_agent', rows: [] };
  const { host, broker, machine, id, limits } = input;
  const cols = Math.max(host?.cols ?? 0, broker?.cols ?? 0);
  const empty: Cells = Array.from({ length: cols }, () => null);
  const one = (g: Grid | null, key: string) => gridRow(g, key, cols) ?? empty;
  const row = (id: ResourceRow['id'], unit: ResourceRow['unit'], cells: Cells): ResourceRow => {
    const threshold = id === 'cpu' || id === 'ram';
    const ref = threshold ? limits.bad : median(cells);
    return { id, unit, cells, now: lastOf(cells), basis: threshold ? 'threshold' : 'usual', warnLevel: threshold && limits.bad ? limits.warn / limits.bad : null,
      tone: cells.map((v) => (v === null || !ref ? null : v / ref)) };
  };
  const rows = [
    row('cpu', 'ratio', one(host, `${machine}|cpu_busy|`)),
    row('ram', 'ratio', one(host, `${machine}|memory_used_ratio|`)),
    row('net_in', 'bytes_per_s', sumCells(rowsEnding(host, `${machine}|net_receive_bytes|`, cols), cols)),
    row('net_out', 'bytes_per_s', sumCells(rowsEnding(host, `${machine}|net_transmit_bytes|`, cols), cols)),
    row('requests', 'per_s', sumCells([one(broker, `${id}|produce_requests`), one(broker, `${id}|fetch_requests`)], cols)),
    row('queue', 'count', one(broker, `${id}|request_queue_size`)),
  ];
  return { state: rows.some((r) => r.now !== null) ? 'ok' : 'empty', rows };
}

export interface BrokerDiskInput {
  disk: Grid | null;
  id: number;
  /** Bytes; -1 or absent = unknown capacity. */
  total?: number | null;
  /** Alert threshold as a share of the capacity. */
  threshold: number;
  item: SaturationItem | null;
  /** False = a past date is looked at: no projection. */
  live: boolean;
  /** Ms, given by the caller. */
  now: number;
  /** The log directories of the broker (`log_dirs` of its detail); only with at least two does the model tell them apart. */
  dirs?: { dir: string; total: number; usable: number; offline?: boolean }[] | null;
}
/** The fill of one log directory (0 to 1). */
export interface DirFill { dir: string; ratio: number; total: number }
export interface BrokerDisk {
  at: number;
  cells: Cells;
  usedNow: number | null;
  total: number | null;
  ratioNow: number | null;
  thresholdBytes: number | null;
  projection: { perDayBytes: number; daysLeft: number | null; fullAt: number | null; thresholdAt: number | null } | null;
  projectionState: 'ok' | 'past' | 'none' | 'short' | 'unknown_capacity';
  /** With at least two log directories read: each one's fill, the fullest first; empty with one (or none). */
  dirs: DirFill[];
  /** The fullest directory (the one the saturation projection and the tone are about); null with fewer than two directories. */
  fullest: DirFill | null;
}

/** The days left, as the interface says them everywhere (`fullDelay`): rounded, never negative. */
export const daysLeftText = (days: number): number => Math.max(0, Math.round(days));

/** The disk is over its alert threshold: the fullest directory when there are several (the sum would hide it), else the level of the broker. */
export function diskOver(d: Pick<BrokerDisk, 'usedNow' | 'thresholdBytes' | 'total' | 'fullest'>): boolean {
  if (d.fullest) return d.total !== null && d.thresholdBytes !== null && d.fullest.ratio > d.thresholdBytes / d.total;
  return d.usedNow !== null && d.thresholdBytes !== null && d.usedNow > d.thresholdBytes;
}

export function brokerDisk(input: BrokerDiskInput): BrokerDisk {
  const { disk, id, item, live, now } = input;
  const cells = gridRow(disk, `${id}`, disk?.cols ?? 0) ?? [];
  const usedNow = lastOf(cells);
  const total = input.total != null && input.total > 0 ? input.total : null;
  const fills: DirFill[] = (input.dirs ?? []).filter((x) => !x.offline && x.total > 0).map((x) => ({ dir: x.dir, ratio: 1 - x.usable / x.total, total: x.total }));
  const several = (input.dirs?.length ?? 0) > 1 && fills.length > 0;
  const dirs = several ? [...fills].sort((a, b) => b.ratio - a.ratio || a.dir.localeCompare(b.dir)) : [];
  const base = { at: now, cells, usedNow, total, ratioNow: total && usedNow !== null ? usedNow / total : null, thresholdBytes: total ? total * input.threshold : null, dirs, fullest: dirs[0] ?? null };
  if (!live) return { ...base, projection: null, projectionState: 'past' };
  if (!total) return { ...base, projection: null, projectionState: 'unknown_capacity' };
  if (!item) return { ...base, projection: null, projectionState: 'none' };
  if (item.status !== 'full_in') return { ...base, projection: null, projectionState: 'short' };
  // `per_day` is the share of the fullest directory gained per day: with several directories its bytes are those of that directory, not of their sum.
  return { ...base, projectionState: 'ok', projection: { perDayBytes: (item.per_day ?? 0) * (base.fullest?.total ?? total), daysLeft: item.days_left ?? null, fullAt: item.full_at ?? null, thresholdAt: item.target_at ?? null } };
}

/** One branch of the ribbon written, opened on the topics of the broker: a topic, or the topics left out (`others`, with their count). */
export interface TopicBranch { topic: string; rate: number; count: number; others: boolean }

export const TOPIC_BRANCHES = 5;

/**
 * The topics that the broker leads, as at most five branches and one more for the rest ("n others"), biggest rate first (ties by name).
 * A topic whose rate is not above 0 is not drawn. `total` is the rate of all the topics led (the rest of the topics read is told by `others`, the count the api
 * left out of its list): the rest is what the five first do not take.
 */
export function topicBranches(topics: { topic: string; rate: number }[] | null | undefined, total = 0, others = 0): TopicBranch[] {
  const all = (topics ?? []).filter((x) => x.rate > 0 && Number.isFinite(x.rate)).sort((a, b) => b.rate - a.rate || a.topic.localeCompare(b.topic));
  if (all.length <= TOPIC_BRANCHES && !(others > 0 && total > 0)) return all.map((x) => ({ topic: x.topic, rate: x.rate, count: 1, others: false }));
  const first = all.slice(0, TOPIC_BRANCHES), rest = all.slice(TOPIC_BRANCHES);
  const shown = first.reduce((n, x) => n + x.rate, 0);
  const count = rest.length + Math.max(0, others);
  const rate = Math.max(total, rest.reduce((n, x) => n + x.rate, 0) + shown) - shown;
  const out: TopicBranch[] = first.map((x) => ({ topic: x.topic, rate: x.rate, count: 1, others: false }));
  if (count > 0 && rate > 0) out.push({ topic: '', rate, count, others: true });
  return out;
}
