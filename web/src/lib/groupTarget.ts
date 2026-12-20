// The convergence of a group of the consumer protocol (Kafka 4.x, KIP-848): what each member holds against the target the group has decided
// for it. Pure: no store, so that `node --test` loads it. A classic or a share group has no target: nothing to show (null).
import type { GroupDetail, GroupMember } from './api/groups.ts';

/** Past this many cells, a row of cells becomes a bar in three segments. */
export const MAX_CELLS = 48;

/** `kept`: reported held (`assigned`); `give`: held but to hand back (`to_give_up`); `await`: in the target, not reported held yet. */
export type CellKind = 'kept' | 'give' | 'await';

export interface TargetCell {
  topic: string;
  partition: number;
  kind: CellKind;
}

export interface MemberTargetModel {
  id: string;
  /** The number of its token, from 1, the same in the drawing and on its card. */
  token: number;
  epoch: number | undefined;
  /** The epoch of the group less its own, never under 0; 0 for a member that left (negative epoch). */
  epochBehind: number;
  /** Negative epoch: `left` (-1) the member left the group; `static` (-2) a static member keeps its place until the session timeout. */
  gone: 'left' | 'static' | undefined;
  /** The epoch it sits at on the rail: its own, capped at the target epoch; the target epoch for a member that left or has none. */
  railEpoch: number;
  cells: TargetCell[];
  /** The cells by topic, topics in name order, partitions in order. */
  byTopic: { topic: string; cells: TargetCell[] }[];
  kept: number;
  give: number;
  await: number;
  /** What it holds now (kept + give). */
  held: number;
  /** Behind the epoch of the target (a member that only awaits, or that left, is not behind). */
  behind: boolean;
  /** Behind, and what it must give back is not known (the field `to_give_up` is absent: Koncierge started during the move). */
  giveUnknown: boolean;
  /** Its target is empty and it holds something: it must hand back all it holds. */
  giveAll: boolean;
  /** It holds nothing yet. */
  empty: boolean;
  /** More cells than `MAX_CELLS`: the segments stand for the row. */
  bar: boolean;
  /** The ids of the members that still hold what it awaits. */
  waitingOn: string[];
}

export interface GroupTargetModel {
  /** The epoch of the target assignment (that of the group while the broker does not say it). */
  epoch: number;
  members: MemberTargetModel[];
  /** The members that are not behind. */
  converged: number;
  /** Every member is converged. */
  stable: boolean;
  /** The members behind, the furthest from the epoch first. */
  behind: MemberTargetModel[];
}

const keyOf = (t: string, p: number) => `${t}\u0000${p}`;

// `assigned` is what a member behind keeps, `giveUp` what it must hand back (to_give_up), `target` what it must end up with.
function cellsOf(held: Record<string, number[]>, giveUp: Record<string, number[]> | undefined, target: Record<string, number[]> | undefined): TargetCell[] {
  const cells: TargetCell[] = [];
  const seen = new Set<string>();
  const add = (map: Record<string, number[]> | undefined, kind: CellKind) => {
    for (const [t, ps] of Object.entries(map ?? {}))
      for (const p of ps) {
        if (seen.has(keyOf(t, p))) continue;
        seen.add(keyOf(t, p));
        cells.push({ topic: t, partition: p, kind });
      }
  };
  add(held, 'kept');
  add(giveUp, 'give');
  add(target, 'await');
  return cells.sort((a, b) => (a.topic < b.topic ? -1 : a.topic > b.topic ? 1 : a.partition - b.partition));
}

/** The convergence of a consumer-protocol group; null for the others (classic, share) and for a group without member. */
export function groupTarget(group: Pick<GroupDetail['group'], 'type' | 'epoch' | 'assignment_epoch'> & { members: GroupMember[] | null }): GroupTargetModel | null {
  if (group.type !== 'consumer' || !group.members?.length) return null;
  // Members converge to the epoch of the target assignment; it stays under the epoch of the group while the target is not computed again.
  const epoch = group.assignment_epoch ?? group.epoch ?? 0;
  const ordered = [...group.members].sort((a, b) => a.client_id.localeCompare(b.client_id, undefined, { numeric: true }) || a.id.localeCompare(b.id));
  const members: MemberTargetModel[] = ordered.map((m, i) => {
    const gone = m.member_epoch === undefined || m.member_epoch >= 0 ? undefined : m.member_epoch === -2 ? 'static' : 'left';
    const epochBehind = m.member_epoch === undefined || gone ? 0 : Math.max(0, epoch - m.member_epoch);
    const cells = cellsOf(m.assigned ?? {}, epochBehind > 0 ? m.to_give_up : undefined, m.target);
    const count = (k: CellKind) => cells.filter((c) => c.kind === k).length;
    const kept = count('kept');
    const give = count('give');
    const wait = count('await');
    const topics = [...new Set(cells.map((c) => c.topic))].sort();
    return {
      id: m.id,
      token: i + 1,
      epoch: m.member_epoch,
      epochBehind,
      gone,
      railEpoch: m.member_epoch === undefined || gone ? epoch : Math.min(m.member_epoch, epoch),
      cells,
      byTopic: topics.map((topic) => ({ topic, cells: cells.filter((c) => c.topic === topic) })),
      kept,
      give,
      await: wait,
      held: kept + give,
      behind: epochBehind > 0,
      giveUnknown: epochBehind > 0 && m.to_give_up === undefined,
      giveAll: give > 0 && kept === 0 && m.target !== undefined && Object.values(m.target).every((ps) => ps.length === 0),
      empty: kept + give === 0,
      bar: cells.length > MAX_CELLS,
      waitingOn: [],
    };
  });
  // Who still holds what a member awaits: the members whose cell on the same partition is to give.
  for (const m of members) {
    const waits = m.cells.filter((c) => c.kind === 'await');
    if (!waits.length) continue;
    m.waitingOn = members.filter((o) => o !== m && o.cells.some((c) => c.kind === 'give' && waits.some((w) => w.topic === c.topic && w.partition === c.partition))).map((o) => o.id);
  }
  const behind = members.filter((m) => m.behind).sort((a, b) => b.epochBehind - a.epochBehind || b.give - a.give);
  return { epoch, members, converged: members.length - behind.length, stable: behind.length === 0, behind };
}
