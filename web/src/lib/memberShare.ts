// What the Members tab of a consumer group says of the share of the work: who holds what, on which machine and rack, the fair share, one verdict.
// Pure: no Svelte, no DOM. No sentence is written here: the verdict is a code, whose sentence is `gmembers.verdict.<code>` in the catalogue, and
// raw values. A figure that is not measured is null, never 0.
import type { GroupDetail, GroupMember, Position } from './api/groups.ts';
import { isLate, LATE_MS } from './groupFacts.ts';

export interface PartitionRef {
  topic: string;
  partition: number;
}

/** What adds up over the partitions of a member, a machine or a rack; msg/s and messages. */
export interface Totals {
  partitions: number;
  produced: number | null;
  read: number | null;
  lag: number | null;
  late: boolean | null;
}

export interface ShareMember extends Totals {
  id: string;
  name: string;
  host: string;
  rack: string | null;
  instanceId?: string;
  /** The figures rest on a page of positions that lacks some of its partitions: the sums are a least. */
  partial: boolean;
  /** KIP-848: its epoch is not that of the assignment. */
  behindEpoch: boolean;
  laggingSince?: number;
  /** null: the group tells no target, or no assignment. */
  target: PartitionRef[] | null;
  assigned: PartitionRef[];
  /** In the target and not yet held. */
  waits: PartitionRef[];
  /** null: it is behind and what it must give back is not known. */
  toGiveUp: PartitionRef[] | null;
}

export interface ShareMachine extends Totals {
  host: string;
  rack: string | null;
  members: ShareMember[];
}

export interface ShareRack {
  /** null: the machines whose members declare no rack. */
  rack: string | null;
  machines: ShareMachine[];
}

/** `n` chooses the `.one`/`.other` form. */
export interface ShareVerdict {
  code: 'noMember' | 'blocking' | 'noneKeeps' | 'someLate' | 'unbalanced' | 'uneven' | 'ok' | 'notMeasured';
  values: Record<string, string | number>;
}

export interface MemberShare {
  /** In the order of their names. */
  members: ShareMember[];
  machines: ShareMachine[];
  racks: ShareRack[];
  /** The group epoch the members are compared with; null for a classic group. */
  epoch: number | null;
  /** The fair share of each member; null without a member, `produced` also when it is not measured. */
  fair: { partitions: number | null; produced: number | null };
  verdict: ShareVerdict;
  /** The members with no partition; `most`: they are the majority although there are partitions. */
  idle: { count: number; names: string[]; most: boolean };
  /** At least one member rests on a page of positions that is not whole. */
  partial: boolean;
}

/** Above this factor of the fair share, a member is said to hold more than its part. */
const OVER = 1.25;
const HEX_ID = /-([0-9a-f]{32}|[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12})$/;

const byName = (a: string, b: string) => a.localeCompare(b, undefined, { numeric: true });
const refs = (of: Record<string, number[]> | undefined): PartitionRef[] => Object.entries(of ?? {}).flatMap(([topic, l]) => l.map((partition) => ({ topic, partition })));
const key = (p: PartitionRef) => `${p.topic}/${p.partition}`;

/** null as soon as one is not known. */
function add(values: (number | null | undefined)[]): number | null {
  let s = 0;
  for (const v of values) {
    if (v === null || v === undefined) return null;
    s += v;
  }
  return s;
}

/** true as soon as one is late; null when none is and one is not known. */
const anyLate = (l: (boolean | null)[]): boolean | null => (l.includes(true) ? true : l.includes(null) ? null : false);

const totals = (l: Totals[]): Totals => ({
  partitions: l.reduce((a, m) => a + m.partitions, 0),
  produced: add(l.map((m) => m.produced)),
  read: add(l.map((m) => m.read)),
  lag: add(l.map((m) => m.lag)),
  late: anyLate(l.map((m) => m.late)),
});

function grouped<T>(l: T[], of: (v: T) => string): Map<string, T[]> {
  const out = new Map<string, T[]>();
  for (const v of l) {
    const k = of(v);
    const g = out.get(k);
    if (g) g.push(v);
    else out.set(k, [v]);
  }
  return out;
}

export function memberShare(d: GroupDetail): MemberShare {
  const epoch = d.group.assignment_epoch ?? d.group.epoch ?? null;
  const loaded = grouped(d.positions ?? [], (p) => p.member ?? '');
  const balance = new Map((d.balance?.members ?? []).map((b) => [b.id, b]));

  function share(m: GroupMember): ShareMember {
    const assigned = refs(m.assigned);
    const held = new Set(assigned.map(key));
    const b = balance.get(m.id);
    const rows: Position[] = loaded.get(m.id) ?? [];
    const partitions = b?.partitions ?? assigned.length;
    const partial = !b && rows.length < partitions;
    // Of a page, nothing loaded is nothing known; no partition is nothing to add.
    const sum = (of: (p: Position) => number | undefined) => (partitions && !rows.length ? null : add(rows.map(of)));
    let late: boolean | null;
    if (b && b.behind_ms !== null && b.behind_ms !== undefined) late = b.behind_ms >= LATE_MS;
    else late = rows.some(isLate) ? true : partitions && (b || partial || rows.some((p) => p.behind === null || p.behind === undefined)) ? null : false;
    const behindEpoch = epoch !== null && m.member_epoch !== undefined && m.member_epoch !== epoch;
    const target = m.target ? refs(m.target) : null;
    return {
      id: m.id,
      name: m.client_id || m.id.replace(HEX_ID, ''),
      host: m.client_host,
      rack: m.rack || null,
      ...(m.instance_id ? { instanceId: m.instance_id } : {}),
      partitions,
      // `rate` of the balance is what there is to read, that is what is produced for the member.
      produced: b ? (b.rate ?? (partitions ? null : 0)) : sum((p) => p.produced),
      read: b ? (b.read ?? null) : sum((p) => p.rate),
      lag: b ? (b.lag ?? null) : sum((p) => p.lag),
      late,
      partial,
      behindEpoch,
      ...(d.lagging?.[m.id] !== undefined ? { laggingSince: d.lagging[m.id] } : {}),
      target,
      assigned,
      waits: (target ?? []).filter((p) => !held.has(key(p))),
      toGiveUp: m.to_give_up ? refs(m.to_give_up) : behindEpoch ? null : [],
    };
  }

  const members = (d.group.members ?? []).map(share).sort((a, b) => byName(a.name, b.name) || byName(a.id, b.id));
  const machines: ShareMachine[] = [...grouped(members, (m) => m.host)]
    .sort(([a], [b]) => byName(a, b))
    .map(([host, l]) => ({ host, rack: l.find((m) => m.rack !== null)?.rack ?? null, members: l, ...totals(l) }));
  const racks: ShareRack[] = [...grouped(machines, (m) => m.rack ?? '')]
    .sort(([a], [b]) => Number(!a) - Number(!b) || byName(a, b))
    .map(([rack, l]) => ({ rack: rack || null, machines: l }));

  const n = members.length;
  const produced = add(members.map((m) => m.produced));
  const fair = {
    partitions: n ? d.positions_total / n : null,
    produced: n ? (d.balance?.fair_rate ?? (produced === null ? null : produced / n)) : null,
  };
  const without = members.filter((m) => !m.partitions);
  const idle = { count: without.length, names: without.map((m) => m.name), most: d.positions_total > 0 && without.length > n / 2 };

  return { members, machines, racks, epoch, fair, verdict: verdict(), idle, partial: members.some((m) => m.partial) };

  function verdict(): ShareVerdict {
    const say = (code: ShareVerdict['code'], values: ShareVerdict['values'] = {}) => ({ code, values });
    // Of a group whose coordinator is lost, Kafka tells no member: that is not "no member".
    if (!n) return say(d.coord_lost ? 'notMeasured' : 'noMember');

    const holder = new Map(members.flatMap((m) => (m.toGiveUp ?? []).map((p) => [key(p), m] as const)));
    for (const to of members) {
      for (const p of to.waits) {
        const from = holder.get(key(p));
        if (from && from !== to) return say('blocking', { from: from.name, to: to.name, partition: p.partition, n: to.waits.filter((w) => holder.has(key(w))).length });
      }
    }

    const holders = members.filter((m) => m.partitions);
    const late = holders.filter((m) => m.late).length;
    if (late && late === holders.length) return say('noneKeeps', { n: late });
    if (late) return say('someLate', { n: late, total: n });

    if (d.balance?.state === 'unbalanced') {
      const share = fair.produced;
      const over = share ? members.filter((m) => (m.produced ?? 0) > OVER * share) : [];
      if (!over.length) return say('uneven');
      const worst = Math.max(...over.map((m) => m.produced!));
      return say('unbalanced', { n: over.length, member: over[0].name, percent: Math.round((100 * (worst - share!)) / share!) });
    }
    if (holders.some((m) => m.late === null)) return say('notMeasured');
    return say('ok');
  }
}
