// The facts of the share of the work that the Members tab of a consumer group draws and says: exchanges, slow members, hot partitions.
// Pure: no Svelte, no DOM. It rests on `memberShare` and `groupModel` and calculates again nothing they give. Times are in seconds.
import type { GroupDetail } from '../../../lib/api/groups.ts';
import { countedTurns } from '../../../lib/countedTurns.ts';
import type { RebalanceEvent } from '../../../lib/groupFacts.ts';
import type { Broker, GroupModel, Member, Row } from '../../../lib/groupModel.ts';
import type { MemberShare, PartitionRef } from '../../../lib/memberShare.ts';

export type Base = 'messages' | 'partitions';
/** KIP-848: a partition awaited by `to`, still held by `from`. */
export interface Move { row: Row; to: Member; from: Member | null }
export interface Work {
  /** null: classic. */
  epoch: number | null;
  gives: Map<string, Row[]>;
  waits: Map<string, Row[]>;
  moves: Move[];
  /** Behind the epoch, and what it must give back is not known. */
  unknown: Set<string>;
  slow: Member[];
  over: Member[];
  heavy: Broker | null;
  hot: Row[];
  uneven: boolean;
  /** Nothing is produced. */
  idle: boolean;
  restless: { n: number; hours: number; left: number; member: Member | null } | null;
  /** Without a reader, and awaited by nobody. */
  orphans: Row[];
  fair: Record<Base, number | null>;
  /** `partitions` when nothing is produced, when a rate is not measured or when the group converges. */
  base: Base;
  /** The partition shown without a choice. */
  shown: Row | null;
}

const OVER = 1.25;
const HOT = 4;
const HEAVY_LEAST = 4;

/** The fewest partitions that carry half of the read rate, when they are few (at most a quarter of them): more members would change
 * nothing for those. null when one rate is not measured or a partition is missing from the reading. */
export function concentration(rows: Pick<Row, 'topic' | 'partition' | 'read'>[], total: number): { parts: Pick<Row, 'topic' | 'partition'>[]; share: number } | null {
  if (rows.length < 4 || rows.length < total || rows.some((r) => r.read === null)) return null;
  const sorted = [...rows].sort((a, b) => b.read! - a.read!);
  const whole = sorted.reduce((s, r) => s + r.read!, 0);
  let sum = 0, k = 0;
  while (whole > 0 && sum * 2 < whole) sum += sorted[k++].read!;
  return k && k <= rows.length / 4 ? { parts: sorted.slice(0, k), share: sum / whole } : null;
}

const ids = (v: unknown): string[] => (Array.isArray(v) ? (v as string[]) : []);

export function arrived(m: Member, events: RebalanceEvent[]): number | null {
  const at = events.filter((e) => e.type === 'group_members_changed' && ids(e.details.joined).includes(m.id)).map((e) => e.ts_hi);
  return at.length ? Math.min(...at) / 1000 : null;
}

function restlessOf(model: GroupModel, group: GroupDetail, events: RebalanceEvent[]): Work['restless'] {
  if (!group.summary.rebalances?.over) return null;
  const all = countedTurns(events);
  if (!all.length) return null;
  const left = all.filter((e) => ids(e.details.left).length);
  const who = new Set(left.flatMap((e) => ids(e.details.left)));
  return {
    n: all.length,
    hours: Math.max(1, Math.round((all[all.length - 1].ts_hi - all[0].ts_hi) / 3_600_000)),
    left: left.length,
    member: who.size === 1 ? (model.members.find((m) => who.has(m.id)) ?? null) : null,
  };
}

export function work({ model, share, group, events }: { model: GroupModel; share: MemberShare; group: GroupDetail; events: RebalanceEvent[] }): Work {
  const { epoch } = share;
  const byKey = new Map(model.rows.map((r) => [r.key, r]));
  const rowsOf = (l: PartitionRef[]) => l.map((p) => byKey.get(`${p.topic}|${p.partition}`)).filter((r): r is Row => !!r);
  const shares = new Map(share.members.map((m) => [m.id, m]));
  const gives = new Map(model.members.map((m) => [m.id, rowsOf(shares.get(m.id)?.toGiveUp ?? [])]));
  const waits = new Map(model.members.map((m) => [m.id, epoch === null ? [] : rowsOf(shares.get(m.id)?.waits ?? [])]));
  const moves: Move[] = model.members.flatMap((to) => waits.get(to.id)!.map((row) => ({ row, to, from: model.members.find((m) => m !== to && gives.get(m.id)!.includes(row)) ?? null })));
  const unknown = new Set(share.members.filter((m) => m.toGiveUp === null).map((m) => m.id));

  const n = model.members.length;
  const produced = model.total.produced;
  const idle = produced === 0;
  const uneven = group.balance?.state === 'unbalanced';
  const fair = { messages: share.members.some((m) => m.produced === null) ? null : share.fair.produced, partitions: share.fair.partitions };
  const measured = fair.messages !== null && model.rows.every((r) => r.member === null || r.produced !== null);
  const converges = epoch !== null && (moves.length > 0 || share.members.some((m) => m.behindEpoch));

  const slow = model.members.filter((m) => shares.get(m.id)?.late === true);
  const over = uneven && fair.messages !== null ? model.members.filter((m) => (shares.get(m.id)?.produced ?? 0) > OVER * fair.messages!) : [];
  const hot = produced ? model.rows.filter((r) => (r.produced ?? 0) > (HOT * produced) / model.rows.length) : [];
  const mean = model.brokers.length ? model.total.partitions / model.brokers.length : 0;
  const heavy = model.brokers.find((b) => b.partitions > HEAVY_LEAST && b.partitions > 2 * mean) ?? null;
  const restless = restlessOf(model, group, events);

  const awaited = new Set(moves.map((m) => m.row));
  const orphans = model.rows.filter((r) => r.member === null && !awaited.has(r));

  const late = model.rows.filter((r) => r.late).sort((a, b) => (b.lag ?? 0) - (a.lag ?? 0));
  const shown = moves[0]?.row ?? late[0] ?? hot[0] ?? restless?.member?.rows[0] ?? model.rows[0] ?? null;

  return {
    epoch, gives, waits, moves, unknown, slow, over, heavy, hot, uneven, idle, restless, orphans, fair,
    base: n && !idle && measured && !converges ? 'messages' : 'partitions',
    shown,
  };
}
