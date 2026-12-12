// v34 P6 w5: the comparison by rack and by broker, as pure functions (no clock, no format, no store). The figures of a broker at each
// date are those of the map at that date; what it received, ceded and lost is read in the answer of `api.diff`.
import type { ClusterMap, TopologyDiff } from '../api';
import { eachBroker } from '../eachBroker';

/** What a broker carries at one date. */
export interface BrokerFigure {
  id: number;
  rack: string;
  host: string;
  replicas: number;
  leaders: number;
}

/** The brokers of a map at its date. A lost broker (out of the metadata while replicas still name it) is not there: it is gone. */
export function figuresOf(map: ClusterMap | null | undefined): BrokerFigure[] {
  const out: BrokerFigure[] = [];
  if (map) eachBroker(map, (b, _machine, rack) => void (b.lost || out.push({ id: b.id, rack, host: b.host, replicas: b.replicas, leaders: b.leaders })));
  return out;
}

export interface BrokerLoss {
  replicas: number;
  leaders: number;
  offline: number;
  underMin: number;
}

export interface BrokerChange {
  id: number;
  rack: string;
  host: string;
  /** Absent from a date: null there. */
  before: { replicas: number; leaders: number } | null;
  after: { replicas: number; leaders: number } | null;
  status: 'both' | 'left' | 'joined';
  /** Replicas that reached it, and that left it, between the dates (a replica added or removed with no counterpart counts here too). */
  received: number;
  ceded: number;
  /** What it held when it was lost and what remains of it, for a broker gone. */
  lost: BrokerLoss | null;
}

export interface RackChange {
  rack: string;
  brokers: BrokerChange[];
  before: { replicas: number; leaders: number };
  after: { replicas: number; leaders: number };
}

const sum = (l: { replicas: number; leaders: number }[]) => l.reduce((a, b) => ({ replicas: a.replicas + b.replicas, leaders: a.leaders + b.leaders }), { replicas: 0, leaders: 0 });

/** The racks, their brokers in order of id, and what each broker did between the dates. A broker with no rack is under the empty name. */
export function compareRacks(diff: TopologyDiff, before: BrokerFigure[], after: BrokerFigure[]): RackChange[] {
  const was = new Map(before.map((b) => [b.id, b]));
  const is = new Map(after.map((b) => [b.id, b]));
  const received = new Map<number, number>();
  const ceded = new Map<number, number>();
  for (const m of diff.moves ?? []) {
    if (m.to >= 0) received.set(m.to, (received.get(m.to) ?? 0) + m.count);
    if (m.from >= 0) ceded.set(m.from, (ceded.get(m.from) ?? 0) + m.count);
  }
  const losses = new Map((diff.losses ?? []).map((l) => [l.id, l]));
  const rackOf = new Map<number, string>();
  for (const l of diff.losses ?? []) rackOf.set(l.id, l.rack);
  const ids = [...new Set([...was.keys(), ...is.keys()])];
  const racks = new Map<string, BrokerChange[]>();
  for (const id of ids) {
    const a = was.get(id);
    const b = is.get(id);
    const src = b ?? a!;
    const l = losses.get(id);
    const change: BrokerChange = {
      id,
      rack: src.rack || rackOf.get(id) || '',
      host: src.host,
      before: a ? { replicas: a.replicas, leaders: a.leaders } : null,
      after: b ? { replicas: b.replicas, leaders: b.leaders } : null,
      status: a && b ? 'both' : a ? 'left' : 'joined',
      received: received.get(id) ?? 0,
      ceded: ceded.get(id) ?? 0,
      lost: l ? { replicas: l.replicas, leaders: l.leaders, offline: l.offline, underMin: l.under_min } : null,
    };
    racks.set(change.rack, [...(racks.get(change.rack) ?? []), change]);
  }
  return [...racks.entries()]
    .sort(([x], [y]) => x.localeCompare(y))
    .map(([rack, brokers]) => {
      brokers.sort((x, y) => x.id - y.id);
      return { rack, brokers, before: sum(brokers.flatMap((b) => (b.before ? [b.before] : []))), after: sum(brokers.flatMap((b) => (b.after ? [b.after] : []))) };
    });
}
