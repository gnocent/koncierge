// v34 C1.3: the figures of the band of the Flow screen, from the answer of the API alone (no clock, no store, no format).
import type { Flow, FlowCurve, FlowNode } from './api';

/** A curve of the response, columns of `step` seconds from `from`. */
export interface Serie {
  from: number;
  step: number;
  cells: (number | null)[];
}

export interface FlowFigures {
  /** Producers counted, added up by topic node (one that writes to two topics is counted twice); `approx` when a node was not counted. */
  producers: { n: number; approx: boolean };
  topics: { total: number; unread: number };
  /** The groups of the flow, and those of them with a read in trouble. */
  groups: { total: number; toTreat: number };
  /** msg/s produced into the scope and read from it, each with its curve of the response when every node has one. */
  produced: { rate: number; serie?: Serie };
  read: { rate: number; serie?: Serie };
  /** What the followers copy from the leaders, msg/s; partitions read on a copy of the rack of their reader, deduced. */
  replication: { rate: number; deduced: number; rackAware: boolean };
}

/** The sum of the curves of some nodes, cell by cell; none when a node has no curve (a sum with a hole is not the total). */
export function sumSeries(nodes: FlowNode[], curves: Record<string, FlowCurve> | undefined, from: number | undefined, step: number | undefined): Serie | undefined {
  if (!curves || from === undefined || step === undefined || !nodes.length) return undefined;
  let cells: (number | null)[] | undefined;
  for (const n of nodes) {
    const c = curves[n.id]?.cells;
    if (!c || c.length === 0) return undefined;
    if (!cells) cells = c.slice();
    else {
      if (c.length !== cells.length) return undefined;
      for (let i = 0; i < c.length; i++) cells[i] = cells[i] === null && c[i] === null ? null : (cells[i] ?? 0) + (c[i] ?? 0);
    }
  }
  return cells ? { from, step, cells } : undefined;
}

export function flowFigures(flow: Flow): FlowFigures {
  const producers = flow.producers ?? [];
  const topics = flow.scope?.length ? flow.scope : (flow.topics ?? []);
  const groups = flow.groups ?? [];
  return {
    producers: { n: producers.reduce((n, p) => n + (p.count ?? 0), 0), approx: producers.some((p) => p.uncounted) },
    topics: { total: flow.topics_total, unread: (flow.topics ?? []).filter((n) => n.readers === 0).length },
    groups: { total: flow.groups_total, toTreat: groups.reduce((n, g) => n + g.trouble, 0) },
    produced: { rate: topics.reduce((n, x) => n + x.rate, 0), serie: sumSeries(topics, flow.produced_series, flow.series_from, flow.series_step) },
    read: { rate: groups.reduce((n, g) => n + g.rate, 0), serie: sumSeries(groups, flow.read_series, flow.series_from, flow.series_step) },
    replication: { rate: flow.replication, deduced: flow.copies.rack + flow.copies.rack_any, rackAware: flow.rack_aware },
  };
}
