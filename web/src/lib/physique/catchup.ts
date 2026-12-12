// v34 P3a c10: the flow of catching up of a broker (BR-8), as a pure function: what the replicas out of the ISR still have to copy, and from whom,
// and what the reassignments in progress bring in and take out. It is given what `api.brokerInside` already returns; no clock (the instant of the
// reading is a parameter), no format, no read of its own. The text is said by the page.
// Nothing is deduced beyond the reply: the broker on the other side of a reassignment is not named by it, so its ribbon says « origin unknown »
// (or « destination unknown ») instead of inventing a broker. A value computed from others (the end) carries `estimated`, which the drawing marks « ≈ ».
import type { InsideMoves, ReplicaGap } from '../api/home';

/** From a leader to the broker: the replicas it leads that the broker has not yet caught up. */
export interface CatchupLeader {
  leader: number;
  /** Replicas of this leader out of the ISR. */
  partitions: number;
  /** Bytes still missing, summed over the replicas whose gap is read; null when none is. */
  bytes: number | null;
  /** Replicas whose gap is not read (they weigh nothing in the ribbon). */
  unread: number;
  /** Bytes per second by which the gaps close, summed over the replicas that catch up; null when none is measured. */
  rate: number | null;
  /** 0 to 1, against the widest ribbon of the flow (a ribbon with no bytes read is 0: drawn thin). */
  weight: number;
}

/** A reassignment ribbon: `in` comes from a broker the reply does not name, `out` goes to one it does not name. */
export interface CatchupMove {
  direction: 'in' | 'out';
  /** Replicas moved in this direction. */
  replicas: number;
  /** Bytes still to copy; null when a size is not read. */
  bytes: number | null;
  /** Always true today: the reply never names the broker on the other side. */
  otherUnknown: boolean;
  weight: number;
}

export interface Catchup {
  /** Nothing to catch up: no replica out of the ISR and no reassignment in or out. */
  empty: boolean;
  leaders: CatchupLeader[];
  moves: CatchupMove[];
  /** Total bytes per second by which the gaps close (replicas out of the ISR); null when none is measured. */
  rate: number | null;
  /** Bytes per second the incoming reassigned replicas gained; null when not measured. */
  moveRate: number | null;
  /** Replicas out of the ISR whose gap does not close (stalled, measuring, unknown): the end is at least the one given. */
  open: number;
  /** When the gaps are closed (epoch ms), from the reading instant and the longest estimate; null when no replica has one. Always an estimate. */
  endMs: number | null;
  estimated: true;
  /** The end of the job that brings the reassigned replicas (epoch ms), the estimate of the server. */
  jobEndMs: number | null;
  jobId: number | null;
  /** Reassignments started outside Koncierge: no job to link. */
  outside: boolean;
}

const sum = (xs: number[]): number | null => (xs.length ? xs.reduce((a, b) => a + b, 0) : null);

/** `at`: the instant of the reading (epoch ms); `gaps`: `out_of_isr`; `moves`: `moves` of the reply. */
export function catchupFlow(at: number, gaps: ReplicaGap[] = [], moves?: InsideMoves): Catchup {
  const by = new Map<number, ReplicaGap[]>();
  for (const g of gaps) by.set(g.leader, [...(by.get(g.leader) ?? []), g]);
  const leaders: CatchupLeader[] = [...by.entries()]
    .sort((a, b) => a[0] - b[0])
    .map(([leader, list]) => {
      const read = list.filter((g) => g.gap !== undefined).map((g) => g.gap as number);
      const closing = list.filter((g) => g.state === 'catching' && (g.rate ?? 0) > 0).map((g) => g.rate as number);
      return { leader, partitions: list.length, bytes: sum(read), unread: list.length - read.length, rate: sum(closing), weight: 0 };
    });

  const mv: CatchupMove[] = [];
  if (moves) {
    for (const direction of ['in', 'out'] as const) {
      const replicas = moves[direction];
      if (replicas <= 0) continue;
      const items = (moves.items ?? []).filter((m) => m.direction === direction);
      // Per replica when the reply lists them, else the totals (which are those of the incoming replicas only).
      let bytes: number | null = null;
      if (items.length) {
        if (items.every((m) => m.copied >= 0 && m.to_copy >= 0)) bytes = items.reduce((n, m) => n + Math.max(0, m.to_copy - m.copied), 0);
      } else if (direction === 'in' && moves.copied >= 0 && moves.to_copy >= 0) bytes = Math.max(0, moves.to_copy - moves.copied);
      mv.push({ direction, replicas, bytes, otherUnknown: true, weight: 0 });
    }
  }

  // One scale for all the ribbons, so that two of them are compared by the eye.
  const top = Math.max(0, ...leaders.map((l) => l.bytes ?? 0), ...mv.map((m) => m.bytes ?? 0));
  for (const l of leaders) l.weight = top > 0 && l.bytes ? l.bytes / top : 0;
  for (const m of mv) m.weight = top > 0 && m.bytes ? m.bytes / top : 0;

  const etas = gaps.filter((g) => g.eta_seconds !== undefined).map((g) => g.eta_seconds as number);
  return {
    empty: leaders.length === 0 && mv.length === 0,
    leaders,
    moves: mv,
    rate: sum(gaps.filter((g) => g.state === 'catching' && (g.rate ?? 0) > 0).map((g) => g.rate as number)),
    moveRate: moves?.rate !== undefined && moves.rate > 0 ? moves.rate : null,
    open: gaps.filter((g) => g.eta_seconds === undefined).length,
    endMs: etas.length ? at + Math.max(...etas) * 1000 : null,
    estimated: true,
    jobEndMs: moves?.job?.end_ms ?? null,
    jobId: moves?.job?.id ?? null,
    outside: moves?.outside === true,
  };
}
