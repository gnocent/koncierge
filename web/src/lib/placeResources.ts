// The resources of a machine and of a rack, from the `host_metric` grids (keys `hostKey`: `<machine>|<metric>|<item>`). Pure: types
// only from the api, no rune, no wording, no clock. A figure that is not known is null, never 0. A machine with no row is without agent.
import type { Grid } from './api/flow';
import type { Cells } from './fil.ts';
import { lastOf } from './brokerFil.ts';
import type { PlaceFs, PlaceResources } from './placeFilBand.ts';

export type { PlaceFs, PlaceResources };

// Same key as `hostKey` of `lib/metrics` (not imported: that module pulls in the formats, which a pure test cannot load).
const hostKey = (host: string, metric: string, item = ''): string => `${host}|${metric}|${item}`;

const NO_AGENT: PlaceResources = { state: 'no_agent', cpu: null, cpuMax: null, ram: null, netIn: null, netOut: null, cpuCells: null };

const colsOf = (g: Grid | null): number => g?.cols ?? 0;
const padded = (cells: (number | null | undefined)[], cols: number): Cells => Array.from({ length: cols }, (_, c) => cells[c] ?? null);
/** The line of a key, null when the grid has none. */
const lineOf = (g: Grid | null, key: string): Cells | null => {
  const r = g?.rows?.find((x) => x.key === key);
  return r ? padded(r.cells, colsOf(g)) : null;
};
/** Every line whose key starts with `prefix` (the interfaces, the disks of a machine). */
const linesWith = (g: Grid | null, prefix: string): Cells[] => (g?.rows ?? []).filter((r) => r.key.startsWith(prefix)).map((r) => padded(r.cells, colsOf(g)));
/** Column by column sum; a column where every line is null stays null. */
const sumCells = (lines: Cells[], cols: number): Cells =>
  Array.from({ length: cols }, (_, c) => {
    let s = 0, any = false;
    for (const l of lines) { const v = l[c]; if (v !== null) { s += v; any = true; } }
    return any ? s : null;
  });
/** Column by column mean of the lines that know the column. */
const meanCells = (lines: Cells[], cols: number): Cells =>
  Array.from({ length: cols }, (_, c) => {
    let s = 0, n = 0;
    for (const l of lines) { const v = l[c]; if (v !== null) { s += v; n++; } }
    return n ? s / n : null;
  });
const median = (cells: Cells): number | null => {
  const v = cells.filter((x): x is number => x !== null).sort((a, b) => a - b);
  if (!v.length) return null;
  const m = v.length >> 1;
  return v.length % 2 ? v[m] : (v[m - 1] + v[m]) / 2;
};
const hasData = (c: Cells | null): c is Cells => !!c && c.some((v) => v !== null);

/** The resources of a machine: its own CPU and RAM, its interfaces summed. No line with a value = without agent. */
export function machineResources(grid: Grid | null, machine: string): PlaceResources {
  const cols = colsOf(grid);
  const cpu = lineOf(grid, hostKey(machine, 'cpu_busy')), ram = lineOf(grid, hostKey(machine, 'memory_used_ratio'));
  const nic = (metric: string): number | null => { const l = linesWith(grid, `${machine}|${metric}|`); return l.length ? lastOf(sumCells(l, cols)) : null; };
  if (!hasData(cpu) && !hasData(ram) && nic('net_receive_bytes') === null && nic('net_transmit_bytes') === null) return NO_AGENT;
  return { state: 'ok', cpu: cpu ? lastOf(cpu) : null, cpuMax: null, ram: ram ? lastOf(ram) : null, netIn: nic('net_receive_bytes'), netOut: nic('net_transmit_bytes'), cpuCells: hasData(cpu) ? cpu : null };
}

/** The resources of a rack: the mean (`cpu`) and the highest (`cpuMax`) CPU of its machines with an agent; none = without agent. */
export function rackResources(grid: Grid | null, machines: string[]): PlaceResources {
  const lines = machines.map((m) => lineOf(grid, hostKey(m, 'cpu_busy'))).filter(hasData);
  if (!lines.length) return NO_AGENT;
  const nows = lines.map(lastOf).filter((v): v is number => v !== null);
  const cells = meanCells(lines, colsOf(grid));
  return { state: 'ok', cpu: nows.length ? nows.reduce((a, b) => a + b, 0) / nows.length : null, cpuMax: nows.length ? Math.max(...nows) : null, ram: null, netIn: null, netOut: null, cpuCells: cells };
}

export interface PlaceResourceRow {
  id: 'cpu' | 'ram' | 'net_in' | 'net_out' | 'disk_written' | 'disk_read';
  unit: 'ratio' | 'bytes_per_s';
  cells: Cells;
  now: number | null;
  /** Per column, to tint: value / bad threshold (basis 'threshold') or value / median of the line (basis 'usual'); null when unknown. */
  tone: (number | null)[];
  basis: 'threshold' | 'usual';
  /** Basis 'threshold': warn threshold / bad threshold (`tone` at 1 is bad); null for the lines judged by their usual. */
  warnLevel: number | null;
}
export interface PlaceResourceLanes { state: 'ok' | 'no_agent' | 'empty'; rows: PlaceResourceRow[] }

/** The six lines of the lane of a machine: CPU, RAM, network in and out, disk written and read (interfaces and disks summed). */
export function resourceRows(grid: Grid | null, machine: string, limits: { warn: number; bad: number }): PlaceResourceLanes {
  const cols = colsOf(grid);
  const empty: Cells = Array.from({ length: cols }, () => null);
  const sum = (metric: string) => sumCells(linesWith(grid, `${machine}|${metric}|`), cols);
  const row = (id: PlaceResourceRow['id'], unit: PlaceResourceRow['unit'], cells: Cells): PlaceResourceRow => {
    const threshold = id === 'cpu' || id === 'ram';
    const ref = threshold ? limits.bad : median(cells);
    return { id, unit, cells, now: lastOf(cells), basis: threshold ? 'threshold' : 'usual', warnLevel: threshold && limits.bad ? limits.warn / limits.bad : null, tone: cells.map((v) => (v === null || !ref ? null : v / ref)) };
  };
  const rows = [
    row('cpu', 'ratio', lineOf(grid, hostKey(machine, 'cpu_busy')) ?? empty),
    row('ram', 'ratio', lineOf(grid, hostKey(machine, 'memory_used_ratio')) ?? empty),
    row('net_in', 'bytes_per_s', sum('net_receive_bytes')),
    row('net_out', 'bytes_per_s', sum('net_transmit_bytes')),
    row('disk_written', 'bytes_per_s', sum('disk_written_bytes')),
    row('disk_read', 'bytes_per_s', sum('disk_read_bytes')),
  ];
  if (!grid) return { state: 'no_agent', rows: [] };
  return { state: rows.some((r) => r.now !== null) ? 'ok' : 'empty', rows };
}

export interface PlaceFsInput {
  grid: Grid | null;
  machine: string;
  /** The mount points the agent reported (`fs_used_ratio` items). */
  mounts: string[];
  /** Projection of each mount point, read from the saturation (scope `host`); absent = none. */
  projections?: Record<string, { daysLeft: number | null; fullAt: number | null }>;
}
export interface PlaceFsLines { fs: PlaceFs | null; others: { mount: string; usedRatio: number | null }[] }

/** The fullest file system of a machine (its series and projection), and the others by their fill. A mount with no value is left out. */
export function placeFsOf(i: PlaceFsInput): PlaceFsLines {
  const lines = i.mounts.map((mount) => ({ mount, cells: lineOf(i.grid, hostKey(i.machine, 'fs_used_ratio', mount)) ?? [], })).map((l) => ({ ...l, usedRatio: lastOf(l.cells) })).filter((l) => l.usedRatio !== null);
  if (!lines.length) return { fs: null, others: [] };
  // Highest fill first; the mount point breaks a tie so the answer does not depend on the order of the agent.
  lines.sort((a, b) => (b.usedRatio as number) - (a.usedRatio as number) || a.mount.localeCompare(b.mount));
  const [top, ...rest] = lines;
  const p = i.projections?.[top.mount];
  return { fs: { mount: top.mount, usedRatio: top.usedRatio, cells: top.cells, daysLeft: p?.daysLeft ?? null, fullAt: p?.fullAt ?? null }, others: rest.map((l) => ({ mount: l.mount, usedRatio: l.usedRatio })) };
}
