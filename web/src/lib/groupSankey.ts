// v34 C3a.13: the sankey of a group, as data. From the flow of the group (`members=1`) to three columns: the topics it reads, the group, the machines
// its members run on (members grouped by `host`). A member whose host is not told goes to the machine "unknown", said and never guessed. Pure: it reads
// the response, asks nothing, and a figure the response does not carry stays absent (no zero made up).
import type { Flow, FlowNode, FlowState } from './api';

/** Partitions listed by a machine; the others are counted. */
export const MACHINE_PARTITIONS_MAX = 12;

const RANK: Record<FlowState, number> = { ok: 0, warn: 1, bad: 2 };
const worse = (a: FlowState | undefined, b: FlowState | undefined): FlowState | undefined => (a === undefined || (b !== undefined && RANK[b] > RANK[a]) ? b : a);

export interface SankeyTopic {
  id: string;
  name: string;
  /** Read by the group, msg/s. */
  rate: number;
  lag?: number;
  state?: FlowState;
  /** No ribbon reaches the group from this topic: nobody reads it (the ribbon is not drawn). */
  unread: boolean;
}

export interface SankeyMachine {
  id: string;
  /** The host; undefined for the machine "unknown". */
  host?: string;
  members: string[];
  rate: number;
  lag?: number;
  state?: FlowState;
  /** The partitions its members hold, as topic/partition, at most MACHINE_PARTITIONS_MAX, and how many more there are. */
  partitions: string[];
  more: number;
}

export interface GroupSankey {
  group?: { id: string; name: string; rate: number; lag?: number; state?: FlowState };
  topics: SankeyTopic[];
  machines: SankeyMachine[];
  /** Partitions no member holds (the node of count 0), when there are some. */
  unheld: number;
}

export const UNKNOWN_MACHINE = 'machine:unknown';

export function groupSankey(flow: Flow): GroupSankey {
  const g = flow.groups?.[0];
  const links = flow.links ?? [];
  const members = (flow.members ?? []).filter((m) => m.count > 0);
  const unheld = (flow.members ?? []).filter((m) => m.count === 0).reduce((n, m) => n + (m.partitions ?? 0), 0);
  const topics: SankeyTopic[] = (flow.topics ?? []).map((n: FlowNode) => {
    const read = links.filter((l) => l.kind === 'read' && l.source === n.id);
    return { id: n.id, name: n.name, rate: n.rate, lag: n.lag, state: n.state, unread: read.length === 0 };
  });
  const byHost = new Map<string, FlowNode[]>();
  for (const m of members) {
    const key = m.host?.trim() ? m.host.trim() : '';
    byHost.set(key, [...(byHost.get(key) ?? []), m]);
  }
  const hosts = [...byHost.keys()].filter((h) => h !== '').sort((a, b) => a.localeCompare(b));
  if (byHost.has('')) hosts.push('');
  const machines = hosts.map((h): SankeyMachine => {
    const ms = byHost.get(h) ?? [];
    const all = ms.flatMap((m) => m.assigned ?? []);
    const total = ms.reduce((n, m) => n + (m.partitions ?? (m.assigned ?? []).length), 0);
    const listed = all.slice(0, MACHINE_PARTITIONS_MAX);
    const lags = ms.map((m) => m.lag).filter((v): v is number => v !== undefined);
    return {
      id: h === '' ? UNKNOWN_MACHINE : `machine:${h}`,
      host: h === '' ? undefined : h,
      members: ms.map((m) => m.name),
      rate: ms.reduce((n, m) => n + m.rate, 0),
      lag: lags.length ? lags.reduce((a, b) => a + b, 0) : undefined,
      state: ms.reduce<FlowState | undefined>((s, m) => worse(s, m.state), undefined),
      partitions: listed,
      more: Math.max(0, total - listed.length),
    };
  });
  return { group: g && { id: g.id, name: g.name, rate: g.rate, lag: g.lag, state: g.state }, topics, machines, unheld };
}
