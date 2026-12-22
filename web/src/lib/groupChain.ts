// The chain of a group (v57): machines → members → partitions → leader brokers, width = read rate. Pure, types only (a spec tests it).
import type { Position } from './api/groups';
import { type AxisCtx, axisValueOf, lagTier, partitionLagSeconds } from './groupAxes.ts';

export interface ChainNode {
  key: string;
  label: string;
  /** The read rate, or 1 per partition when no rate is known. */
  value: number;
  /** Machines, members, partitions: the lag step (the highest of their partitions); null when not known. */
  tier?: number | null;
  /** Brokers: index of its rack among the sorted racks, -1 when unknown (colour `--series-(i%8+1)`). */
  rack?: number;
  /** Partitions: the positions behind the node (several when folded). */
  positions?: Position[];
}
export interface ChainLink {
  from: string;
  to: string;
  value: number;
  /** Machine → member and member → partition: the lag step (the highest). */
  tier?: number | null;
  /** Partition → broker: the rack index of the broker. */
  rack?: number;
}
export interface Chain {
  machines: ChainNode[];
  members: ChainNode[];
  partitions: ChainNode[];
  brokers: ChainNode[];
  /** machine → member, member → partition, partition → broker. */
  links: [ChainLink[], ChainLink[], ChainLink[]];
  total: number;
  weighted: boolean;
}

/** Beyond this many partitions, those of one member fold into one node. */
export const CHAIN_FOLD = 60;

const pkey = (p: Position) => `${p.topic}/${p.partition}`;

export function buildChain(positions: Position[], ctx: AxisCtx, opts: { usual?: number | null } = {}): Chain {
  const weighted = positions.some((p) => (p.rate ?? 0) > 0);
  // A group with no member has nothing to chain (the empty state). A stopped partition (a lag, no read) stays: it is the culprit.
  const held = positions.some((p) => !!p.member);
  const used = !held ? [] : weighted ? positions.filter((p) => (p.rate ?? 0) > 0 || (p.lag ?? 0) > 0) : positions;
  const w = (p: Position) => (weighted ? (p.rate ?? 0) : 1);
  const racks = [...new Set(Object.values(ctx.brokers).map((b) => b.rack ?? '').filter(Boolean))].sort();
  const rackOf = (p: Position) => {
    const r = axisValueOf(p, 'broker_rack', ctx);
    return r ? racks.indexOf(r) : -1;
  };
  const host = (p: Position) => axisValueOf(p, 'host', ctx);
  const tierOf = (p: Position) => lagTier(partitionLagSeconds(p.lag ?? 0, opts.usual, positions.length));
  const worst = (a: number | null | undefined, b: number | null) => (a === undefined ? b : a === null ? b : b === null ? a : Math.max(a, b));
  const add = (m: Map<string, ChainNode>, key: string, label: string, v: number, extra: Partial<ChainNode> = {}) => {
    const n = m.get(key) ?? { key, label, value: 0, ...extra };
    n.value += v;
    m.set(key, n);
    return n;
  };
  const machines = new Map<string, ChainNode>(), members = new Map<string, ChainNode>(), brokers = new Map<string, ChainNode>();
  const memberHost = new Map<string, string>(), brokerRack = new Map<string, number>();
  for (const p of used) {
    const mt = tierOf(p);
    const hn = add(machines, host(p), host(p), w(p), { tier: undefined });
    hn.tier = worst(hn.tier, mt);
    const mk = p.member ?? '';
    const mn = add(members, mk, mk, w(p), { tier: undefined });
    mn.tier = worst(mn.tier, mt);
    memberHost.set(mk, host(p));
    const bk = p.leader === undefined ? '' : String(p.leader);
    add(brokers, bk, bk, w(p), { rack: rackOf(p) });
    brokerRack.set(bk, rackOf(p));
  }
  const byValue = (a: ChainNode, b: ChainNode) => b.value - a.value;
  const mach = [...machines.values()].sort(byValue);
  const mi = new Map(mach.map((n, i) => [n.key, i]));
  const mem = [...members.values()].sort((a, b) => mi.get(memberHost.get(a.key)!)! - mi.get(memberHost.get(b.key)!)! || byValue(a, b));
  const ri = (n: ChainNode) => (n.rack! < 0 ? Infinity : n.rack!);
  const brk = [...brokers.values()].sort((a, b) => ri(a) - ri(b) || byValue(a, b));
  const memRank = new Map(mem.map((n, i) => [n.key, i]));

  const fold = used.length > CHAIN_FOLD;
  const parts = new Map<string, ChainNode>();
  const l1 = new Map<string, ChainLink>(), l2 = new Map<string, ChainLink>(), l3 = new Map<string, ChainLink>();
  const link = (m: Map<string, ChainLink>, from: string, to: string, v: number, extra: Partial<ChainLink> = {}) => {
    const k = `${from}\u0000${to}`;
    const l = m.get(k) ?? { from, to, value: 0, ...extra };
    l.value += v;
    m.set(k, l);
    return l;
  };
  for (const p of used) {
    const mk = p.member ?? '', bk = p.leader === undefined ? '' : String(p.leader), t = tierOf(p);
    const key = fold ? `${mk}#fold` : pkey(p);
    const n = add(parts, key, fold ? '' : pkey(p), w(p), { tier: undefined, positions: [] });
    n.tier = worst(n.tier, t);
    n.positions!.push(p);
    const l1k = link(l1, host(p), mk, w(p), { tier: undefined });
    l1k.tier = worst(l1k.tier, t);
    const l = link(l2, mk, key, w(p), { tier: undefined });
    l.tier = worst(l.tier, t);
    link(l3, key, bk, w(p), { rack: brokerRack.get(bk) });
  }
  for (const n of parts.values()) if (fold) n.label = `${n.positions!.length} partitions`;
  const part = [...parts.values()].sort((a, b) => memRank.get(a.positions![0].member ?? '')! - memRank.get(b.positions![0].member ?? '')! || byValue(a, b));
  const total = used.reduce((s, p) => s + w(p), 0);
  return { machines: mach, members: mem, partitions: part, brokers: brk, links: [[...l1.values()], [...l2.values()], [...l3.values()]], total, weighted };
}

export interface ChainSentence {
  k: number;
  parts: { topic: string; partition: number }[];
  /** The share of the read rate they carry, 0..1. */
  share: number;
}

/** The fewest partitions that carry half of the read rate, when they are few (k ≤ a quarter of the partitions, at least 4); null otherwise, or when the figures are partial or filtered. */
export function chainSentence(positions: Position[], flags: { partial?: boolean; filtered?: boolean }): ChainSentence | null {
  if (flags.partial || flags.filtered || positions.length < 4) return null;
  const sorted = positions.filter((p) => (p.rate ?? 0) > 0).sort((a, b) => b.rate! - a.rate!);
  const tot = sorted.reduce((s, p) => s + p.rate!, 0);
  if (tot <= 0) return null;
  let acc = 0, k = 0;
  while (k < sorted.length && acc * 2 < tot) acc += sorted[k++].rate!;
  if (k > positions.length / 4) return null;
  return { k, parts: sorted.slice(0, k).map((p) => ({ topic: p.topic, partition: p.partition })), share: acc / tot };
}
