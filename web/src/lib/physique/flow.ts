import type { Flow, FlowLink, FlowNode, FlowState } from '../api/flow';

// v34 P1 a17: the columns of "Qui écrit, qui lit entre les racks" (S-4) of the home, from the answer of `flow?view=physical&replication=1`.
// Pure functions: no date, no request, no rune. Producers write into the brokers (what the leaders of their topics take in), the brokers sit
// by rack, readers read from them; the ribbons of replication join a broker (a rack, at the level of the cluster) to the one copying from it.
// A producer → broker ribbon is the share of the topic's rate that the broker leads; a replication ribbon is deduced from the placement
// (`approx`), never measured. All the ribbons, in the three columns, share one scale: the widest is 1. A ribbon with no known rate stays
// drawn, thin and marked `unmeasured`: no rate is invented for it.

export type RackFlowKind = 'producers' | 'rack' | 'broker' | 'reader';

/** A broker as the map knows it: used to set the brokers by rack (the racks of the cluster level carry no list of their brokers). */
export interface RackBroker {
  id: number;
  rack?: string | null;
}

export interface RackFlowNode {
  id: string;
  kind: RackFlowKind;
  name: string;
  /** msg/s: produced (producers), taken in (rack, broker) or read (reader). */
  rate: number;
  /** A rack or a broker: what it copies from the leaders, msg/s. */
  replication?: number;
  state?: FlowState;
  /** A broker: the rack it sits in, '' when it has none. A rack: its own name. */
  rack?: string;
  /** A rack of the cluster level: its brokers, when the caller gave them. */
  brokers?: number[];
  /** The broker id, for a broker node. */
  broker?: number;
  node: FlowNode;
}

export interface RackFlowLink {
  source: string;
  target: string;
  kind: 'produced' | 'read' | 'replica';
  rate: number;
  /** The width of the ribbon, 0 to 1 against the widest of the three columns. */
  weight: number;
  /** Deduced from the placement (replication) or estimated (a share group): not a measure. */
  approx: boolean;
  /** A replication ribbon whose topics have no known rate: drawn thin, rate 0 and not a stopped flow. */
  unmeasured: boolean;
  /** Replication: copies counted, and those out of the ISR. */
  partitions: number;
  outOfSync: number;
  state: FlowState | '';
  /** Nothing flows through it (and it is not an unmeasured one). */
  stopped: boolean;
}

/** The brokers of one rack, in the order of the column. `name` is '' for the brokers without a rack. */
export interface RackGroup {
  name: string;
  ids: string[];
}

export interface RackFlowColumns {
  producers: RackFlowNode[];
  /** Racks (cluster level) or brokers (zoom), by rack then by id; the brokers without a rack come last. */
  middle: RackFlowNode[];
  readers: RackFlowNode[];
  links: RackFlowLink[];
  /** The middle column is made of brokers: the cluster seen from one rack, or one broker. */
  zoomed: boolean;
  racks: RackGroup[];
  /** The rate of the widest ribbon: what a weight of 1 is. */
  scale: number;
  /** Some ribbons of replication are unmeasured. */
  hasUnmeasured: boolean;
}

const num = (s: string): number => Number(s.replace(/^\D+/, ''));
const byName = (a: RackFlowNode, b: RackFlowNode) => a.name.localeCompare(b.name, 'en', { numeric: true });
const nodeOf = (n: FlowNode, kind: RackFlowKind, extra: Partial<RackFlowNode> = {}): RackFlowNode => ({
  id: n.id,
  kind,
  name: n.name,
  rate: n.rate,
  replication: n.replication,
  state: n.state,
  node: n,
  ...extra,
});

/**
 * The columns of S-4 of the answer of the physical view, or null when there is nothing to draw (not a physical answer, no link, or no broker
 * in the middle). `brokers` (the map's) places the brokers under their racks.
 */
export function rackFlowColumns(flow: Flow | null | undefined, brokers: RackBroker[] = []): RackFlowColumns | null {
  if (!flow || flow.view !== 'physical') return null;
  const links = flow.links ?? [];
  const mids = flow.brokers ?? [];
  if (!links.length || !mids.length) return null;
  const rackOf = new Map(brokers.map((b) => [b.id, b.rack ?? '']));
  const zoomed = mids.some((n) => n.kind === 'broker');

  const middle = mids
    .filter((n) => n.kind === 'rack' || n.kind === 'broker')
    .map((n) => {
      if (n.kind === 'broker') {
        const id = num(n.id);
        return nodeOf(n, 'broker', { broker: id, rack: rackOf.get(id) ?? '' });
      }
      const ids = brokers.filter((b) => (b.rack ?? '') === n.name).map((b) => b.id).sort((a, b) => a - b);
      return nodeOf(n, 'rack', { rack: n.name, brokers: ids });
    })
    .sort((a, b) => {
      // No rack last; then by rack, then by broker id.
      const ra = a.rack ?? '';
      const rb = b.rack ?? '';
      if ((ra === '') !== (rb === '')) return ra === '' ? 1 : -1;
      return ra.localeCompare(rb, 'en', { numeric: true }) || (a.broker ?? 0) - (b.broker ?? 0) || byName(a, b);
    });
  const midIds = new Set(middle.map((n) => n.id));
  const racks: RackGroup[] = [];
  for (const n of middle) {
    const name = n.rack ?? '';
    const last = racks[racks.length - 1];
    if (last && last.name === name) last.ids.push(n.id);
    else racks.push({ name, ids: [n.id] });
  }

  const readers = (flow.groups ?? []).map((n) => nodeOf(n, 'reader')).sort(byName);
  const readerIds = new Set(readers.map((n) => n.id));

  // A producer feeds a topic node; what the brokers lead of that topic (the `leader` links) is what it puts into each broker.
  const producerOf = new Map<string, FlowNode>();
  const producerTo = new Map<string, string>();
  for (const p of flow.producers ?? []) producerOf.set(p.id, p);
  for (const l of links) if (l.kind === 'produced' && producerOf.has(l.source)) producerTo.set(l.target, l.source);

  const out: Omit<RackFlowLink, 'weight'>[] = [];
  const base = (l: FlowLink, kind: RackFlowLink['kind'], rate: number): Omit<RackFlowLink, 'weight'> => ({
    source: l.source,
    target: l.target,
    kind,
    rate,
    approx: !!l.approx,
    unmeasured: false,
    partitions: 0,
    outOfSync: 0,
    state: l.state,
    stopped: rate <= 0,
  });
  const fed = new Map<string, Omit<RackFlowLink, 'weight'>>();
  for (const l of links) {
    if (l.kind === 'leader') {
      const p = producerTo.get(l.source);
      if (!p || !midIds.has(l.target)) continue;
      const key = `${p}>${l.target}`;
      const had = fed.get(key);
      if (had) had.rate += l.rate;
      else fed.set(key, { ...base(l, 'produced', l.rate), source: p });
    } else if (l.kind === 'read') {
      if (midIds.has(l.source) && readerIds.has(l.target)) out.push(base(l, 'read', l.rate));
    } else if (l.kind === 'replica') {
      if (!midIds.has(l.source) || !midIds.has(l.target)) continue;
      const r = l.replica;
      const unmeasured = !!r?.unmeasured && l.rate <= 0;
      out.push({ ...base(l, 'replica', unmeasured ? 0 : l.rate), approx: true, unmeasured, stopped: !unmeasured && l.rate <= 0, partitions: r?.partitions ?? 0, outOfSync: r?.out_of_sync ?? 0 });
    }
  }
  for (const l of fed.values()) {
    l.stopped = l.rate <= 0;
    out.push(l);
  }

  const used = new Set(out.flatMap((l) => [l.source, l.target]));
  const producers = [...producerOf.values()].filter((p) => used.has(p.id)).map((n) => nodeOf(n, 'producers')).sort(byName);
  const kept = out;
  if (!kept.length) return null;
  const scale = Math.max(0, ...kept.map((l) => l.rate));
  return {
    producers,
    middle,
    readers,
    links: kept.map((l) => ({ ...l, weight: scale > 0 ? l.rate / scale : 0 })),
    zoomed,
    racks,
    scale,
    hasUnmeasured: kept.some((l) => l.unmeasured),
  };
}

export const rackLinkKey = (l: Pick<RackFlowLink, 'source' | 'target'>): string => `${l.source}>${l.target}`;

// v34 P2 b13: the columns of "Ce qui passe par le broker" (S-3), the local sankey of the fiche of a broker. Built on `rackFlowColumns` (same
// ribbons, same rules), from an answer of the physical view whose middle stage is made of brokers and which carries the replication
// (`flow?view=physical&replication=1&broker=N`). Left: the producers (what the broker leads of their topics) and the neighbours that copy
// into it (replication in, deduced `approx`); middle: the broker; right: the groups that read from it and the neighbours that copy from it
// (replication out, deduced). One scale for the whole figure: the widest ribbon touching the broker is 1.

export interface BrokerFlowColumns {
  self: RackFlowNode;
  /** Left: the producers of the topics the broker leads. */
  producers: RackFlowNode[];
  /** Left: the brokers it copies from, by id. */
  inbound: RackFlowNode[];
  /** Right: the groups that read from it. */
  readers: RackFlowNode[];
  /** Right: the brokers that copy from it, by id. */
  outbound: RackFlowNode[];
  /** Only the ribbons that touch the broker, weighed against the widest of them. */
  links: RackFlowLink[];
  scale: number;
  hasUnmeasured: boolean;
}

/**
 * The columns of S-3 for one broker, or null: not a physical answer, a middle stage by rack (the answer is not at the level of the brokers),
 * the broker absent from it, or nothing flowing through it. `brokers` (the map's) is only used to place the neighbours by rack.
 */
export function brokerFlowColumns(flow: Flow | null | undefined, broker: number, brokers: RackBroker[] = []): BrokerFlowColumns | null {
  const cols = rackFlowColumns(flow, brokers);
  if (!cols || !cols.zoomed) return null;
  const self = cols.middle.find((n) => n.broker === broker);
  if (!self) return null;
  const mine = cols.links.filter((l) => l.source === self.id || l.target === self.id);
  if (!mine.length) return null;
  const scale = Math.max(0, ...mine.map((l) => l.rate));
  const links = mine.map((l) => ({ ...l, weight: scale > 0 ? l.rate / scale : 0 }));
  const pick = (ids: Set<string>, from: RackFlowNode[]) => from.filter((n) => ids.has(n.id));
  const into = (k: RackFlowLink['kind']) => new Set(links.filter((l) => l.kind === k && l.target === self.id).map((l) => l.source));
  const outOf = (k: RackFlowLink['kind']) => new Set(links.filter((l) => l.kind === k && l.source === self.id).map((l) => l.target));
  return {
    self,
    producers: pick(into('produced'), cols.producers),
    inbound: pick(into('replica'), cols.middle),
    readers: pick(outOf('read'), cols.readers),
    outbound: pick(outOf('replica'), cols.middle),
    links,
    scale,
    hasUnmeasured: links.some((l) => l.unmeasured),
  };
}
