// The topology of the consumers (v31, lot B3): what the pages draw of the coordinator, the leader, the share of the load between the
// members and the machines. Pure functions on the answers of the API, no wording (topologyText.ts words them), so that they can be tested
// outside the browser: this file imports types only.
import type { Balance, BalanceMember, BrokerRow, GroupRoles, HostRow, Leader, LeaderReason, MemberTimeouts, NetRow } from './api';

/** The members from which an address is said to be shared: a relay (NAT, proxy, network of pods) hides the machines behind it (the server's diag.SharedHostMembers). */
export const SHARED_HOST_MEMBERS = 20;

/** The machines a sub-network shows before « + N others », in the order of the sort. */
export const CARDS_PER_NET = 12;

// --- the leader --------------------------------------------------------------------------------------------------------

export type LeaderView =
  /** A member computed the assignment. */
  | { kind: 'member'; leader: Leader }
  /** The consumer protocol: the broker computes it, there is no leader (and no duration). */
  | { kind: 'consumer' }
  /** A classic group whose leader is not known, and why. */
  | { kind: 'unknown'; reason: LeaderReason }
  /** A share or streams group: no box at all. */
  | { kind: 'hidden' };

/** What the Leader box of a group says: the member, none (consumer protocol), unknown with its reason, or nothing (share, streams). */
export function leaderView(roles: GroupRoles | undefined): LeaderView {
  if (!roles) return { kind: 'hidden' };
  if (roles.leader) return { kind: 'member', leader: roles.leader };
  switch (roles.leader_reason) {
    case 'consumer':
      return { kind: 'consumer' };
    case 'none':
    case undefined:
      return { kind: 'hidden' };
    default:
      return { kind: 'unknown', reason: roles.leader_reason };
  }
}

/** The time of an assignment beyond which it is underlined (the server's diag.AssignSlowMs). */
export const ASSIGN_SLOW_MS = 10_000;
export const assignSlow = (ms: number): boolean => ms > ASSIGN_SLOW_MS;

/** The time of an assignment: under a second in milliseconds, under 10 s with a decimal, beyond in whole seconds. */
export function assignParts(ms: number): { unit: 'ms' | 's'; value: number } {
  if (ms < 1000) return { unit: 'ms', value: Math.round(ms) };
  if (ms < 10_000) return { unit: 's', value: Math.round(ms / 100) / 10 };
  return { unit: 's', value: Math.round(ms / 1000) };
}

// --- the share of the load between the members --------------------------------------------------------------------------

export interface BalanceBar {
  id: string;
  partitions: number;
  rate?: number;
  x?: number;
  /** The length of its bar, 0 to 100: its rate, or its partitions when the rates are not known. */
  pct: number;
  /** It reads more than its fair share by the threshold of the group (the busiest, when the group is unbalanced). */
  worst: boolean;
}

export interface BalanceFigures {
  unbalanced: boolean;
  /** At least one member has no partition while the group reads some. */
  idle: number;
  /** The rates are known: the bars are rates and a fair share is drawn. */
  measured: boolean;
  members: number;
  /** The partitions the group reads, all members added. */
  partitions: number;
  worst?: BalanceMember;
  fairRate?: number;
  /** Where the dash of the fair share stands on the bars, 0 to 100. */
  fairPct?: number;
  worstX?: number;
  bestX?: number;
  bestApprox: boolean;
  cause?: 'partitions' | 'assignment';
  even?: { partitions: number; members: number[] };
  bars: BalanceBar[];
}

/** The figures a group page and the sentences of the balance stand on; undefined when there is nothing to share (no member, share or manual group). */
export function balanceFigures(b: Balance | undefined): BalanceFigures | undefined {
  if (!b || b.state === 'no_member' || b.state === 'not_applicable' || !b.members?.length) return undefined;
  const members = b.members;
  const measured = b.state !== 'unmeasured' && members.every((m) => m.rate !== undefined);
  const scale = measured ? Math.max(b.fair_rate ?? 0, ...members.map((m) => m.rate ?? 0)) : Math.max(...members.map((m) => m.partitions));
  const pctOf = (v: number) => (scale > 0 ? Math.min(100, (v / scale) * 100) : 0);
  const unbalanced = b.state === 'unbalanced';
  const worst = unbalanced ? members.reduce((a, m) => ((m.x ?? 0) > (a.x ?? 0) ? m : a), members[0]) : undefined;
  return {
    unbalanced,
    idle: b.idle ?? 0,
    measured,
    members: members.length,
    partitions: members.reduce((n, m) => n + m.partitions, 0),
    worst,
    fairRate: b.fair_rate,
    fairPct: measured && b.fair_rate !== undefined ? pctOf(b.fair_rate) : undefined,
    worstX: b.worst_x,
    bestX: b.best_x,
    bestApprox: !!b.best_approx,
    cause: b.cause,
    even: b.even ? { partitions: b.even.partitions, members: b.even.members ?? [] } : undefined,
    bars: members.map((m) => ({ id: m.id, partitions: m.partitions, rate: m.rate, x: m.x, pct: pctOf(measured ? (m.rate ?? 0) : m.partitions), worst: !!worst && m.id === worst.id })),
  };
}

/** What the cell of the table says of a balance: a code and the figure the word carries. */
export function balanceCell(state: string | undefined, worstX?: number, idle?: number): { code: 'balanced' | 'unbalanced' | 'idle' | 'unmeasured' | 'none'; x?: number; idle?: number } {
  switch (state) {
    case 'balanced':
      return { code: 'balanced' };
    case 'unbalanced':
      return { code: 'unbalanced', x: worstX, idle };
    case 'idle':
      return { code: 'idle', idle };
    case 'unmeasured':
      return { code: 'unmeasured' };
    default:
      return { code: 'none' };
  }
}

// --- the delays of a member --------------------------------------------------------------------------------------------

/** The delays of a member worth saying: the ones it declared (0 or absent: not known, not said). */
export function timeoutFigures(tm: MemberTimeouts | undefined): { session?: number; rebalance?: number; sessionHigh: boolean; rebalanceHigh: boolean } | undefined {
  if (!tm) return undefined;
  const session = tm.session_ms && tm.session_ms > 0 ? tm.session_ms : undefined;
  const rebalance = tm.rebalance_ms && tm.rebalance_ms > 0 ? tm.rebalance_ms : undefined;
  if (session === undefined && rebalance === undefined) return undefined;
  return { session, rebalance, sessionHigh: !!tm.session_high, rebalanceHigh: !!tm.rebalance_high };
}

// --- the machines ------------------------------------------------------------------------------------------------------

export interface NetBlock {
  /** The sub-network, null for the addresses that are not IP addresses (« Autres adresses »). */
  net: NetRow | null;
  /** At most `per` machines, in the order of the sort. */
  hosts: HostRow[];
  /** The machines of the sub-network that are not drawn. */
  more: number;
  /** The machines that are not drawn and have nothing to deal with: « à jour ». */
  moreCalm: boolean;
}

const troubled = (h: HostRow) => (h.classes.act ?? 0) + (h.classes.easing ?? 0) > 0;

/**
 * The cards by sub-network: the sub-networks in the order of the first machine of each in the sort (the addresses that are no IP address
 * last), each with its first `per` machines. The sort is the server's: the hosts come in that order.
 */
export function netBlocks(nets: NetRow[], hosts: HostRow[], per = CARDS_PER_NET): NetBlock[] {
  const byNet = new Map<string, HostRow[]>();
  for (const h of hosts) {
    const k = h.net ?? '';
    byNet.set(k, [...(byNet.get(k) ?? []), h]);
  }
  const order = [...byNet.keys()].sort((a, b) => (a === '' ? 1 : b === '' ? -1 : 0));
  const netOf = new Map(nets.map((n) => [n.net, n]));
  return order.map((k) => {
    const all = byNet.get(k) ?? [];
    const rest = all.slice(per);
    return { net: k === '' ? (netOf.get('') ?? null) : (netOf.get(k) ?? null), hosts: all.slice(0, per), more: Math.max(rest.length, (netOf.get(k)?.hosts ?? all.length) - per, 0), moreCalm: rest.every((h) => !troubled(h)) };
  });
}

/** The bars of the cards are to the scale of the cluster: the machine that carries the most members makes the full bar. */
export function barScale(hosts: HostRow[]): { members: number; groups: number; topics: number } {
  return { members: Math.max(1, ...hosts.map((h) => h.members)), groups: Math.max(1, ...hosts.map((h) => h.groups)), topics: Math.max(1, ...hosts.map((h) => h.topics)) };
}

/** The length of a bar, 0 to 100. */
export const barPct = (value: number, max: number): number => (max > 0 ? Math.min(100, Math.max(0, (value / max) * 100)) : 0);

/** The groups of a machine that are to deal with or draining: the two classes of the lag. */
export const classesOf = (c: Record<string, number> | undefined): { act: number; easing: number } => ({ act: c?.act ?? 0, easing: c?.easing ?? 0 });

// --- the brokers -------------------------------------------------------------------------------------------------------

/** The cards a rack shows before folding the others into a line. */
export const BROKERS_PER_RACK = 4;

export interface RackBlock {
  rack: string;
  /** All its brokers, by identifier. */
  brokers: BrokerRow[];
  /** The ones drawn as cards: all of them up to `per`, else the ones with the most to look at. */
  shown: BrokerRow[];
  folded: BrokerRow[];
}

/** What makes a broker worth a card: one set aside, then the groups to deal with that it serves, then the groups it coordinates. */
const weight = (b: BrokerRow): number => (b.unreachable ? 1e9 : 0) + (b.exposed.classes.act ?? 0) * 1e4 + b.coordinated;

/** The brokers by rack (the brokers with no rack last), each rack with its cards and the line of the brokers it folds. */
export function rackBlocks(brokers: BrokerRow[], per = BROKERS_PER_RACK): RackBlock[] {
  const racks = new Map<string, BrokerRow[]>();
  for (const b of brokers) racks.set(b.rack, [...(racks.get(b.rack) ?? []), b]);
  return [...racks.entries()]
    .sort(([a], [b]) => (a === '' ? 1 : b === '' ? -1 : a.localeCompare(b)))
    .map(([rack, list]) => {
      const byId = [...list].sort((a, b) => a.id - b.id);
      const keep = byId.length <= per ? byId : [...byId].sort((a, b) => weight(b) - weight(a) || a.id - b.id).slice(0, per);
      return { rack, brokers: byId, shown: byId.filter((b) => keep.includes(b)), folded: byId.filter((b) => !keep.includes(b)) };
    });
}

/** « 1 à 4 » for identifiers that follow one another, « 1, 3, 4 » otherwise (the word « à » is the caller's). */
export function idRange(ids: number[]): { from: number; to: number } | null {
  const s = [...ids].sort((a, b) => a - b);
  return s.length > 1 && s.every((n, i) => n === s[0] + i) ? { from: s[0], to: s[s.length - 1] } : null;
}

/** The scale of the bars of the brokers: the greatest of each figure. */
export function brokerScale(brokers: BrokerRow[]): { coordinated: number; exposed: number } {
  return { coordinated: Math.max(1, ...brokers.map((b) => b.coordinated)), exposed: Math.max(1, ...brokers.map((b) => b.exposed.groups)) };
}

/** The groups a broker coordinates that are rebalancing (the states of the two protocols). */
export const rebalancingOf = (states: Record<string, number>): number => (states.PreparingRebalance ?? 0) + (states.CompletingRebalance ?? 0) + (states.Assigning ?? 0) + (states.Reconciling ?? 0);

// --- links -------------------------------------------------------------------------------------------------------------

type Keep = (path: string, extra?: Record<string, string | undefined>) => string;

/** The table of the groups, filtered: a machine, a sub-network, a coordinator or the brokers a group is exposed to. */
export const groupsHref = (keep: Keep, base: string, filters: { host?: string; net?: string; coordinator?: number; broker?: string | number[] }): string =>
  keep(`${base}/org`, {
    tab: 'groups',
    as: 'table',
    host: filters.host,
    net: filters.net,
    coordinator: filters.coordinator === undefined ? undefined : String(filters.coordinator),
    broker: Array.isArray(filters.broker) ? filters.broker.join(',') : filters.broker,
  });

/** The topology of the consumers, on one side. */
export const topologyHref = (keep: Keep, base: string, extra: Record<string, string | undefined> = {}): string => keep(`${base}/org`, { tab: 'groups', as: 'topology', ...extra });

/** The page of a broker. */
export const brokerHref = (keep: Keep, base: string, id: number): string => keep(`${base}/b/${id}`);
