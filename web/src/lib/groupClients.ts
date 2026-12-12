// The figures of the clients told new or gone, of the addresses new, and of "held since" (v33, lot B3c, figures 8a and 8e of the mockup).
// Pure: no translation here (the pages say the words), so that the cases are played in Node. Nothing is said that the server did not give,
// and a group not read says so instead of saying "nothing". Never a cause: only what is seen.
import type { GroupClients, GroupHolders, HostRow, PartitionHolder } from './api';

export interface ClientsFigures {
  newNames: string[];
  newTotal: number;
  goneNames: string[];
  goneTotal: number;
  churning: boolean;
  unread: boolean;
  since: number;
  /** The date the new ones will be told from, while it is ahead of now. */
  newFrom?: number;
  /** The date the gone ones will be told from, while it is ahead of now. */
  goneFrom?: number;
  /** Churning: the new names of the last 24 h. */
  new24h?: number;
  /** Unread: the date of the last reading that could read the group. */
  readAt?: number;
  /** When Koncierge started, said with the date the gone ones are told from. */
  started?: number;
  goneMin?: number;
  goneMax?: number;
  /** Nothing to say beyond the notes: no name, not churning, not unread. */
  quiet: boolean;
}

/** What the page of a group says of its clients; undefined when nothing follows the group yet. A group not read tells no name. */
export function clientsFigures(c: GroupClients | undefined, now: number): ClientsFigures | undefined {
  if (!c) return undefined;
  const read = !c.unread;
  const newNames = read && !c.churning ? (c.new ?? []) : [];
  const goneNames = read && !c.churning ? (c.gone ?? []) : [];
  const newTotal = read && !c.churning ? (c.new_total ?? newNames.length) : 0;
  const goneTotal = read && !c.churning ? (c.gone_total ?? goneNames.length) : 0;
  const newFrom = c.ready_ms && c.ready_ms > now ? c.ready_ms : undefined;
  const goneFrom = c.gone_from_ms && c.gone_from_ms > now ? c.gone_from_ms : undefined;
  return { newNames, newTotal, goneNames, goneTotal, churning: !!c.churning, unread: !!c.unread, since: c.since_ms, newFrom, goneFrom,
    new24h: c.churning && c.new_24h ? c.new_24h : undefined, readAt: c.unread && c.read_ms ? c.read_ms : undefined,
    started: goneFrom && c.started_ms ? c.started_ms : undefined, goneMin: c.gone_min_ms || undefined, goneMax: c.gone_max_ms || undefined,
    quiet: !newTotal && !goneTotal && !c.churning && !c.unread && !newFrom && !goneFrom };
}

/** The name the server follows for a client.id (diag.ClientName): Streams thread suffix and UUIDs removed, the number kept. */
/** What the server calls a client with no client.id (the screens say it in their language). */
export const NO_CLIENT_ID = '(sans client.id)';

export function clientName(id: string): string {
  if (!id) return NO_CLIENT_ID;
  const name = id.replace(/-StreamThread-\d+-(restore-)?consumer$/, '');
  return name.replace(/[-_.]?[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}/g, '') || name;
}

/** The names beyond the 20 the server lists: « et 3 autres ». */
export function namesBeyond(names: string[], total: number): number {
  return Math.max(0, total - names.length);
}

/** Fig. 8a, the card of a machine: the first sight of an address told new, or undefined. */
export function hostNewSince(h: Pick<HostRow, 'seen'>): number | undefined {
  return h.seen?.new_since || undefined;
}

export interface MemberHold {
  member: string;
  instance?: string;
  partitions: PartitionHolder[];
  /** The oldest handover of its partitions: the member holds them since then (at least, when `atLeast`). */
  since: number;
  atLeast: boolean;
}

/** Fig. 8e, folded by member: the members that hold most partitions first, their partitions in the order of topic and number. */
export function holdersByMember(h: GroupHolders | undefined): MemberHold[] {
  const by = new Map<string, MemberHold>();
  for (const p of h?.holders ?? []) {
    const key = p.instance || p.member;
    let m = by.get(key);
    if (!m) by.set(key, (m = { member: p.member, instance: p.instance, partitions: [], since: p.since, atLeast: false }));
    m.partitions.push(p);
    m.since = Math.min(m.since, p.since);
    m.atLeast ||= !!p.at_least;
  }
  const out = [...by.values()];
  for (const m of out) m.partitions.sort((a, b) => (a.topic < b.topic ? -1 : a.topic > b.topic ? 1 : a.partition - b.partition));
  return out.sort((a, b) => b.partitions.length - a.partitions.length || (a.member < b.member ? -1 : 1));
}

/** How a partition's date is said: the day of the handover, a lower bound, or around the reading that saw it. */
export function holdKind(p: Pick<PartitionHolder, 'exact' | 'at_least'>): 'since' | 'atLeast' | 'toward' {
  return p.at_least ? 'atLeast' : p.exact ? 'since' : 'toward';
}

/** A partition taken over at the last rebalance the stream told: a delay that is recent is expected on it. */
export function isResumed(p: Pick<PartitionHolder, 'since'>, last: number | undefined): boolean {
  return !!last && p.since === last;
}
