// The band of the approvals (v34, E3b.5): the figures of the requests the page has read (all states), nothing read here (the instant is
// given, no clock, no language, no request). A value that has nothing to count is null, never a zero in its place.
import type { ApprovalRequest } from './api/actions';

const HOUR = 3_600_000;
const DAY = 24 * HOUR;
/** The days of the curve of the median delay. */
export const MEDIAN_DAYS = 7;
/** The page the API serves (the `limit` of the reading of all the requests): when it is full, the figures are « of the last N ». */
export const APPROVALS_PAGE = 200;

export interface ApprovalFigures {
  /** Waiting requests the caller may decide. */
  toDecide: number;
  /** The earliest deadline of a waiting request: the time left (negative when past due) and the share of the 24 hours left, 0 to 100; null when none waits with a deadline. */
  next: { id: number; left: number; share: number } | null;
  /** Waiting requests of the caller. */
  mine: number;
  /** The requests decided over the last 24 hours, by issue. */
  decided: { executed: number; refused: number; withdrawn: number; failed: number; total: number };
  /** The median time from the asking to the decision, over 7 days (executed, failed, refused); null when none was decided. Its curve: one cell a day, null for a day without decision. */
  median: number | null;
  medianCells: (number | null)[];
  /** The requests that failed. */
  failed: number;
  /** The page is full: the figures are those of the last `APPROVALS_PAGE` requests. */
  capped: boolean;
}

const median = (v: number[]): number | null => {
  if (!v.length) return null;
  const s = [...v].sort((a, b) => a - b);
  const m = s.length >> 1;
  return s.length % 2 ? s[m] : Math.round((s[m - 1] + s[m]) / 2);
};

export function approvalsFigures(all: ApprovalRequest[] | null, now: number, me?: string): ApprovalFigures {
  const rs = all ?? [];
  const waiting = rs.filter((r) => r.state === 'pending');
  const dated = waiting.filter((r) => r.expires > 0).sort((a, b) => a.expires - b.expires);
  const first = dated[0];
  const decided = { executed: 0, refused: 0, withdrawn: 0, failed: 0, total: 0 };
  const delays: { at: number; ms: number }[] = [];
  for (const r of rs) {
    if (!r.decided) continue;
    if (now - r.decided <= DAY && r.decided <= now && (r.state === 'executed' || r.state === 'refused' || r.state === 'withdrawn' || r.state === 'failed')) {
      decided[r.state]++;
      decided.total++;
    }
    if ((r.state === 'executed' || r.state === 'refused' || r.state === 'failed') && r.decided <= now && now - r.decided < MEDIAN_DAYS * DAY) delays.push({ at: r.decided, ms: Math.max(0, r.decided - r.created) });
  }
  const medianCells = Array.from({ length: MEDIAN_DAYS }, (_, i) => {
    const from = now - (MEDIAN_DAYS - i) * DAY;
    return median(delays.filter((d) => d.at >= from && d.at < from + DAY).map((d) => d.ms));
  });
  return {
    toDecide: waiting.filter((r) => r.can_decide).length,
    next: first ? { id: first.id, left: first.expires - now, share: Math.max(0, Math.min(100, Math.round((100 * (first.expires - now)) / DAY))) } : null,
    mine: me ? waiting.filter((r) => r.author === me).length : 0,
    decided,
    median: median(delays.map((d) => d.ms)),
    medianCells,
    failed: rs.filter((r) => r.state === 'failed').length,
    capped: rs.length >= APPROVALS_PAGE,
  };
}

/** The waiting request with the earliest deadline that the caller may decide (the bar of the screen opens it). */
export const nextToDecide = (all: ApprovalRequest[] | null): ApprovalRequest | undefined =>
  (all ?? []).filter((r) => r.state === 'pending' && r.can_decide).sort((a, b) => (a.expires > 0 ? a.expires : Infinity) - (b.expires > 0 ? b.expires : Infinity))[0];

/** The oldest waiting request of the caller. */
export const oldestOfMine = (all: ApprovalRequest[] | null, me?: string): ApprovalRequest | undefined =>
  me ? (all ?? []).filter((r) => r.state === 'pending' && r.author === me).sort((a, b) => a.created - b.created)[0] : undefined;
