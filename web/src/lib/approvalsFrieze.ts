// The requests for approval on a frieze of 48 hours (v34, AP-1): one bar for each request, from its asking to its deadline (it waits) or
// to its decision (it is closed), placed on the window that goes from 24 hours before `now` to 24 hours after. Pure, the instant is given:
// the spec reads it with no browser. Only a type is imported.
import type { ApprovalRequest } from './api/actions';

const HOUR = 3_600_000;
/** Each side of the window, in hours: the past and the time to come. */
export const FRIEZE_HOURS = 24;
/** A bar keeps a visible width: at least this much of the window, in %. */
const MIN_WIDTH = 0.6;
/** The urgency of a request that waits, from the time left before it expires. */
export type Urgency = '' | 'warn' | 'bad';

export interface ApprovalBar {
  id: number;
  state: ApprovalRequest['state'];
  destructive: boolean;
  /** The asking, and the end of the bar (the deadline of a request that waits, the decision of a closed one), ms; `end` is `now` when the request has no deadline. */
  start: number;
  end: number;
  /** The request waits (or runs) and has a deadline: the part after now is the time left. */
  open: boolean;
  /** It has no deadline (a request that waits without one): the bar stops at now. */
  noDeadline: boolean;
  /** In % of the window (0 is 24 hours ago, 50 is now, 100 is in 24 hours), cut at the edges. Both 0 when `outside`. */
  left: number;
  width: number;
  /** Where the end falls, in %, clamped; the mark of a decision sits there. */
  endAt: number;
  /** The bar began before the window / goes on past it. */
  cutLeft: boolean;
  cutRight: boolean;
  /** It does not touch the window at all: no bar is drawn. */
  outside: boolean;
  /** Only for a request that waits: under 1 hour left (or past due) is `bad`, under 6 hours `warn`. */
  urgency: Urgency;
}

const clamp = (v: number) => Math.max(0, Math.min(100, v));

export function urgencyOf(r: Pick<ApprovalRequest, 'state' | 'expires'>, now: number): Urgency {
  if (r.state !== 'pending' || !r.expires) return '';
  const left = r.expires - now;
  return left < HOUR ? 'bad' : left < 6 * HOUR ? 'warn' : '';
}

export function approvalsFrieze(requests: ApprovalRequest[] | null | undefined, now: number, hours = FRIEZE_HOURS): ApprovalBar[] {
  const span = 2 * hours * HOUR;
  const from = now - hours * HOUR;
  const x = (ms: number) => clamp(((ms - from) / span) * 100);
  return (requests ?? []).map((r) => {
    const waits = r.state === 'pending' || r.state === 'running';
    const noDeadline = waits && !r.expires;
    const end = waits ? (r.expires || now) : (r.decided ?? r.expires ?? now);
    const start = r.created;
    const outside = end <= from || start >= from + span;
    const a = outside ? 0 : x(start);
    const b = outside ? 0 : x(end);
    const width = outside ? 0 : Math.max(MIN_WIDTH, b - a);
    const left = Math.min(a, 100 - width);
    return {
      id: r.id,
      state: r.state,
      destructive: r.destructive,
      start,
      end,
      open: waits && !noDeadline,
      noDeadline,
      left,
      width,
      endAt: outside ? 0 : b,
      cutLeft: !outside && start < from,
      cutRight: !outside && end > from + span,
      outside,
      urgency: urgencyOf(r, now),
    };
  });
}
