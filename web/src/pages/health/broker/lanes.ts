// What the bands of the Health of a broker draw on one scale of time, every series put on the same columns.
// Pure: no Svelte, no DOM, no clock. Times are in ms.
import type { Grid } from '../../../lib/api/flow.ts';
import type { BrokerChange, NeighbourColumn, Neighbours } from '../../../lib/api/health.ts';

export type Cells = (number | null)[];

export interface Span { from: number; step: number; n: number }

export interface Raw {
  /** One of the series could not be read again: the one before is drawn. */
  failed?: boolean;
  unread?: boolean;
  from: number;
  to: number;
  /** The columns the period was read in. */
  cols: number;
  /** null: not read. */
  neighbours: Neighbours | null;
  /** `broker_est`, `broker_replicas`, `broker_leaders`, `broker_metric`, `host_metric`, `broker_disk_ratio`, `broker_out_of_isr`. */
  est: Grid | null;
  replicas: Grid | null;
  leaders: Grid | null;
  own: Grid | null;
  host: Grid | null;
  ratio: Grid | null;
  isr: Grid | null;
  /** What its journal tells of the period; null: not read. */
  changes?: BrokerChange[] | null;
}

/** The point of now of a row; null when the server has none. */
function nowOf(g: Grid | null, key: string): number | null {
  const row = g?.rows.find((r) => r.key === key);
  return row?.now !== undefined ? row.now : (row?.cells.filter((v) => v !== null).at(-1) ?? null);
}

/** The cells of a row of a grid, on the columns of the screen: the one that holds the middle of each. `live`: the period ends now. */
export function on(g: Grid | null, key: string, { from, step, n }: Span, live = false): Cells {
  const row = g?.rows.find((r) => r.key === key);
  const cells = row?.cells;
  const out = Array.from({ length: n }, (_, i) => (g && cells ? (cells[Math.floor(((from + (i + 0.5) * step) / 1000 - g.from) / g.step)] ?? null) : null));
  // A slice that has just begun has no measure before the next collection: the last one stands, as the server says it of now. In the past, an empty slice is a hole.
  if (live && n > 1 && out[n - 1] === null && out[n - 2] !== null && typeof row?.now === 'number') out[n - 1] = row.now;
  return out;
}

/** The column that stands for the last one: the one before while nobody is measured in it (it has just begun, 0 being a measure), else itself. */
export function lastRead(list: NeighbourColumn[] | undefined, n: number): number {
  const last = list?.[n - 1];
  return last && list[n - 2] && last.own === null && last.cluster_median === null && last.cluster_sum === null ? n - 2 : n - 1;
}

export function series(r: Raw, id: number, machine: string, n = r.cols, live = false) {
  const span: Span = { from: r.from, step: (r.to - r.from) / n, n };
  const near = r.neighbours;
  const column = (list: NeighbourColumn[] | undefined, pick: (c: NeighbourColumn) => number | null | undefined): Cells => Array.from({ length: n }, (_, i) => (list?.[i] ? (pick(list[i]) ?? null) : null));
  // A last column that nobody is measured in has just begun: the one before stands. Where the others are measured and not this broker, it stays empty.
  const way = (raw: NeighbourColumn[] | undefined) => {
    const list = raw && live ? [...raw.slice(0, n - 1), raw[lastRead(raw, n)]] : raw;
    return {
      own: column(list, (c) => c.own),
      lo: column(list, (c) => c.rack?.min),
      mid: column(list, (c) => c.rack?.median),
      hi: column(list, (c) => c.rack?.max),
      // No part of a sum that lacks a broker.
      share: column(list, (c) => (c.own === null || !c.cluster_sum || c.cluster_missing ? null : c.own / c.cluster_sum)),
    };
  };
  const machineCpu = on(r.host, `${machine}|cpu_busy|`, span, live);
  const ownCpu = on(r.own, `${id}|process_cpu`, span, live);
  const ownRead = ownCpu.some((v) => v !== null);
  return {
    ...span,
    written: way(near?.written),
    read: way(near?.read),
    sameRack: near?.scope === 'rack',
    estimated: !!near?.estimated,
    copied: on(r.est, `${id}|bytes_replicated`, span, live),
    served: on(r.est, `${id}|bytes_served`, span, live),
    // The point of now of the server: a value of hours ago is not the current one. Without a point of now in the answer, the last measured column.
    copiedNow: nowOf(r.est, `${id}|bytes_replicated`),
    servedNow: nowOf(r.est, `${id}|bytes_served`),
    isr: on(r.isr, String(id), span, live),
    replicas: on(r.replicas, String(id), span, live),
    leaders: on(r.leaders, String(id), span, live),
    // The processor is that of the broker's own process, as the value said beside it; where its agent says none, that of its machine.
    cpu: ownRead ? ownCpu : machineCpu,
    cpuOfMachine: !ownRead && machineCpu.some((v) => v !== null),
    mem: on(r.host, `${machine}|memory_used_ratio|`, span, live),
    disk: on(r.ratio, String(id), span, live),
  };
}

export type Series = ReturnType<typeof series>;
